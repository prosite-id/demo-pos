package product

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync"
	"testing"

	"app/db"
	"app/internal/auth"
)

const testSecret = "0123456789abcdef0123456789abcdef"

type env struct {
	t    *testing.T
	conn *sql.DB
	mux  *http.ServeMux
	cabA int64
	cabB int64
	tok  map[string]string // username -> token akses
}

// Hash kata sandi sengaja lambat, jadi akun dibuat lewat alur auth sungguhan hanya sekali per proses test.
// Env berikutnya memasukkan baris pengguna yang sama lewat SQL; ID-nya deterministik di basis data baru
// (cabang A=1, B=2; owner=1, kepala=2, kasir=3), sehingga token yang sama tetap sah.
type seedData struct {
	hash map[string]string // username -> sandi_hash
	tok  map[string]string // username -> token akses
}

var (
	seedOnce sync.Once
	seed     seedData
	staff    = []auth.NewUser{
		{Username: "owner", Name: "Owner", Role: auth.RoleOwner, Password: "owner-pass-1"},
		{Username: "kepala", Name: "Kepala", Role: auth.RoleKepalaToko, Password: "kepala-pass-1", BranchID: 1},
		{Username: "kasir", Name: "Kasir", Role: auth.RoleKasir, Password: "kasir-pass-1", BranchID: 1},
	}
)

// newBase menyiapkan basis data, rute, dan dua cabang (A, B) tanpa pengguna.
func newBase(t *testing.T) (*env, *auth.Service) {
	t.Helper()
	conn, err := db.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	if err := db.Migrate(conn); err != nil {
		t.Fatal(err)
	}
	asvc, err := auth.NewService(auth.NewStore(conn), testSecret)
	if err != nil {
		t.Fatal(err)
	}
	e := &env{t: t, conn: conn, mux: http.NewServeMux(), tok: map[string]string{}}
	authH := auth.NewHandler(asvc)
	authH.Register(e.mux)
	NewHandler(NewService(NewStore(conn)), authH).Register(e.mux)

	e.cabA = e.insert(`INSERT INTO cabang (kode, nama) VALUES ('A', 'Toko Utama')`)
	e.cabB = e.insert(`INSERT INTO cabang (kode, nama) VALUES ('B', 'Cabang B')`)
	if e.cabA != 1 || e.cabB != 2 {
		t.Fatalf("ID cabang tidak deterministik: %d, %d", e.cabA, e.cabB)
	}
	return e, asvc
}

func loadSeed(t *testing.T) seedData {
	t.Helper()
	seedOnce.Do(func() {
		e, asvc := newBase(t)
		seed = seedData{hash: map[string]string{}, tok: map[string]string{}}
		for _, u := range staff {
			if _, err := asvc.CreateUser(u); err != nil {
				t.Fatal(err)
			}
			rec := e.do("POST", "/api/auth/login", "", map[string]string{"username": u.Username, "password": u.Password})
			if rec.Code != http.StatusOK {
				t.Fatalf("login %s: %d %s", u.Username, rec.Code, rec.Body)
			}
			var out struct{ Token string }
			_ = json.Unmarshal(rec.Body.Bytes(), &out)
			seed.tok[u.Username] = out.Token
			var h string
			if err := e.conn.QueryRow(`SELECT sandi_hash FROM pengguna WHERE username = ?`, u.Username).Scan(&h); err != nil {
				t.Fatal(err)
			}
			seed.hash[u.Username] = h
		}
	})
	if len(seed.tok) != len(staff) {
		t.Fatal("seed pengguna gagal dibuat")
	}
	return seed
}

func newEnv(t *testing.T) *env {
	t.Helper()
	s := loadSeed(t)
	e, _ := newBase(t)
	for i, u := range staff {
		var branch any
		if u.BranchID != 0 {
			branch = u.BranchID
		}
		id := e.insert(`INSERT INTO pengguna (cabang_id, nama, username, sandi_hash, peran) VALUES (?, ?, ?, ?, ?)`,
			branch, u.Name, u.Username, s.hash[u.Username], string(u.Role))
		if id != int64(i+1) {
			t.Fatalf("ID pengguna %s tidak deterministik: %d", u.Username, id)
		}
	}
	e.tok = s.tok
	return e
}

func (e *env) insert(q string, args ...any) int64 {
	e.t.Helper()
	res, err := e.conn.Exec(q, args...)
	if err != nil {
		e.t.Fatalf("%s: %v", q, err)
	}
	id, _ := res.LastInsertId()
	return id
}

func (e *env) do(method, path, token string, body any) *httptest.ResponseRecorder {
	e.t.Helper()
	var buf bytes.Buffer
	if s, ok := body.(string); ok {
		buf.WriteString(s)
	} else if body != nil {
		_ = json.NewEncoder(&buf).Encode(body)
	}
	req := httptest.NewRequest(method, path, &buf)
	req.RemoteAddr = "192.0.2.1:4000"
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	e.mux.ServeHTTP(rec, req)
	return rec
}

func (e *env) as(user, method, path string, body any) *httptest.ResponseRecorder {
	e.t.Helper()
	return e.do(method, path, e.tok[user], body)
}

func (e *env) want(rec *httptest.ResponseRecorder, code int) {
	e.t.Helper()
	if rec.Code != code {
		e.t.Fatalf("status %d, diharapkan %d: %s", rec.Code, code, rec.Body)
	}
}

func id(n int64) string { return strconv.FormatInt(n, 10) }

func decodeAs[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatalf("json: %v: %s", err, rec.Body)
	}
	return v
}

// view adalah bentuk JSON produk yang diterima klien; PurchasePrice nil = harga beli disembunyikan.
type view struct {
	Product
	PurchasePrice *int64 `json:"purchase_price"`
}

type page[T any] struct {
	Items []T `json:"items"`
	Total int `json:"total"`
}

func (e *env) newProduct(body map[string]any) view {
	e.t.Helper()
	rec := e.as("owner", "POST", "/api/products", body)
	e.want(rec, http.StatusCreated)
	return decodeAs[view](e.t, rec)
}

func TestHakAkses(t *testing.T) {
	e := newEnv(t)
	writes := []struct{ method, path string }{
		{"POST", "/api/products"},
		{"PATCH", "/api/products/1"},
		{"POST", "/api/products/1/activate"},
		{"POST", "/api/products/1/deactivate"},
		{"PUT", "/api/branches/1/stock/1/minimum"},
	}
	for _, w := range writes {
		if rec := e.do(w.method, w.path, "", "{}"); rec.Code != http.StatusUnauthorized {
			t.Errorf("%s %s tanpa token: %d", w.method, w.path, rec.Code)
		}
		for _, u := range []string{"kasir", "kepala"} {
			if rec := e.as(u, w.method, w.path, "{}"); rec.Code != http.StatusForbidden {
				t.Errorf("%s %s oleh %s: %d, diharapkan 403", w.method, w.path, u, rec.Code)
			}
		}
	}
	for _, p := range []string{"/api/products", "/api/products/1", "/api/products/barcode/1", "/api/branches/1/stock"} {
		if rec := e.do("GET", p, "", nil); rec.Code != http.StatusUnauthorized {
			t.Errorf("GET %s tanpa token: %d", p, rec.Code)
		}
	}
	if rec := e.as("kasir", "GET", "/api/branches/1/stock", nil); rec.Code != http.StatusForbidden {
		t.Errorf("kasir tanpa stock.view membaca stok: %d, diharapkan 403", rec.Code)
	}
}

func TestBuatProduk(t *testing.T) {
	e := newEnv(t)
	p := e.newProduct(map[string]any{
		"sku": " kop-001 ", "barcode": "8991234567890", "name": " Kopi Susu ", "category": "Kopi",
		"purchase_price": 12000, "selling_price": 24000,
	})
	if p.SKU != "KOP-001" || p.Name != "Kopi Susu" || p.Barcode != "8991234567890" || p.Unit != "pcs" ||
		p.SellingPrice != 24000 || !p.Active || p.Category != "Kopi" {
		t.Fatalf("produk tidak sesuai: %+v", p)
	}
	if p.PurchasePrice == nil || *p.PurchasePrice != 12000 {
		t.Fatalf("owner harus melihat harga beli: %+v", p.PurchasePrice)
	}

	// Tanpa barcode: boleh lebih dari satu produk (NULL tidak bentrok).
	a := e.newProduct(map[string]any{"sku": "NB-1", "name": "Tanpa Barcode 1", "unit": "porsi"})
	b := e.newProduct(map[string]any{"sku": "NB-2", "name": "Tanpa Barcode 2", "barcode": ""})
	if a.Barcode != "" || b.Barcode != "" || a.Unit != "porsi" {
		t.Fatalf("barcode kosong/satuan salah: %+v %+v", a, b)
	}
}

func TestBuatProdukDitolak(t *testing.T) {
	e := newEnv(t)
	e.newProduct(map[string]any{"sku": "A1", "barcode": "111", "name": "Satu"})
	for name, tc := range map[string]struct {
		body map[string]any
		code int
	}{
		"sku kosong":           {map[string]any{"name": "X"}, 400},
		"sku berisi spasi":     {map[string]any{"sku": "A B", "name": "X"}, 400},
		"nama kosong":          {map[string]any{"sku": "B1", "name": "  "}, 400},
		"nama terlalu panjang": {map[string]any{"sku": "B1", "name": string(bytes.Repeat([]byte("x"), 201))}, 400},
		"barcode tidak sah":    {map[string]any{"sku": "B1", "name": "X", "barcode": "12 34"}, 400},
		"harga negatif":        {map[string]any{"sku": "B1", "name": "X", "selling_price": -1}, 400},
		"harga beli negatif":   {map[string]any{"sku": "B1", "name": "X", "purchase_price": -5}, 400},
		"harga terlalu besar":  {map[string]any{"sku": "B1", "name": "X", "selling_price": int64(1) << 50}, 400},
		"harga pecahan":        {map[string]any{"sku": "B1", "name": "X", "selling_price": 10.5}, 400},
		"field asing":          {map[string]any{"sku": "B1", "name": "X", "stock": 5}, 400},
		"kategori panjang":     {map[string]any{"sku": "B1", "name": "X", "category": string(bytes.Repeat([]byte("k"), 51))}, 400},
		"satuan panjang":       {map[string]any{"sku": "B1", "name": "X", "unit": string(bytes.Repeat([]byte("u"), 21))}, 400},
		"sku ganda":            {map[string]any{"sku": "a1", "name": "X"}, 409},
		"barcode ganda":        {map[string]any{"sku": "B1", "name": "X", "barcode": "111"}, 409},
	} {
		if rec := e.as("owner", "POST", "/api/products", tc.body); rec.Code != tc.code {
			t.Errorf("%s: status %d, diharapkan %d: %s", name, rec.Code, tc.code, rec.Body)
		}
	}
	e.want(e.as("owner", "POST", "/api/products", "{bukan json"), http.StatusBadRequest)
	e.want(e.as("owner", "POST", "/api/products", `{"sku":"Z","name":"Z"} {"x":1}`), http.StatusBadRequest)
	var n int
	_ = e.conn.QueryRow(`SELECT COUNT(*) FROM produk`).Scan(&n)
	if n != 1 {
		t.Fatalf("permintaan ditolak tidak boleh menyimpan produk: %d baris", n)
	}
}

func TestUbahProduk(t *testing.T) {
	e := newEnv(t)
	p := e.newProduct(map[string]any{"sku": "A1", "barcode": "111", "name": "Satu", "purchase_price": 100, "selling_price": 200})
	e.newProduct(map[string]any{"sku": "A2", "barcode": "222", "name": "Dua"})
	path := "/api/products/" + id(p.ID)

	// Hanya field yang dikirim yang berubah.
	rec := e.as("owner", "PATCH", path, map[string]any{"selling_price": 250})
	e.want(rec, http.StatusOK)
	got := decodeAs[view](t, rec)
	if got.SellingPrice != 250 || got.PurchasePrice == nil || *got.PurchasePrice != 100 || got.Name != "Satu" || got.Barcode != "111" {
		t.Fatalf("patch harga jual mengubah field lain: %+v", got)
	}
	got = decodeAs[view](t, e.as("owner", "PATCH", path, map[string]any{"name": " Satu Baru ", "unit": "kg", "category": "Baru", "purchase_price": 0}))
	if got.Name != "Satu Baru" || got.Unit != "kg" || got.Category != "Baru" || *got.PurchasePrice != 0 || got.SellingPrice != 250 {
		t.Fatalf("patch beberapa field: %+v", got)
	}

	// Barcode: ganti, bentrok, hapus.
	got = decodeAs[view](t, e.as("owner", "PATCH", path, map[string]any{"barcode": "999"}))
	if got.Barcode != "999" {
		t.Fatalf("barcode tidak berubah: %+v", got)
	}
	e.want(e.as("owner", "PATCH", path, map[string]any{"barcode": "222"}), http.StatusConflict)
	got = decodeAs[view](t, e.as("owner", "PATCH", path, map[string]any{"barcode": ""}))
	if got.Barcode != "" {
		t.Fatalf("barcode tidak terhapus: %+v", got)
	}
	e.want(e.as("owner", "GET", "/api/products/barcode/999", nil), http.StatusNotFound)

	// Penolakan.
	for name, body := range map[string]any{
		"kosong":        map[string]any{},
		"harga negatif": map[string]any{"selling_price": -1},
		"nama kosong":   map[string]any{"name": ""},
		"sku diganti":   map[string]any{"sku": "ZZ"},
		"barcode jelek": map[string]any{"barcode": "a b"},
	} {
		e.want2(name, e.as("owner", "PATCH", path, body), http.StatusBadRequest)
	}
	e.want(e.as("owner", "PATCH", "/api/products/9999", map[string]any{"name": "X"}), http.StatusNotFound)
	e.want(e.as("owner", "PATCH", "/api/products/abc", map[string]any{"name": "X"}), http.StatusBadRequest)
}

func (e *env) want2(name string, rec *httptest.ResponseRecorder, code int) {
	e.t.Helper()
	if rec.Code != code {
		e.t.Errorf("%s: status %d, diharapkan %d: %s", name, rec.Code, code, rec.Body)
	}
}

func TestHargaBeliTersembunyiUntukKasir(t *testing.T) {
	e := newEnv(t)
	p := e.newProduct(map[string]any{"sku": "A1", "barcode": "111", "name": "Satu", "purchase_price": 100, "selling_price": 200})
	for _, tc := range []struct {
		user    string
		visible bool
	}{{"owner", true}, {"kepala", true}, {"kasir", false}} {
		for _, path := range []string{"/api/products/" + id(p.ID), "/api/products/barcode/111"} {
			rec := e.as(tc.user, "GET", path, nil)
			e.want(rec, http.StatusOK)
			if got := decodeAs[view](t, rec); got.SellingPrice != 200 || (got.PurchasePrice != nil) != tc.visible {
				t.Errorf("%s %s: %+v", tc.user, path, got)
			}
		}
		list := decodeAs[page[view]](t, e.as(tc.user, "GET", "/api/products", nil))
		if len(list.Items) != 1 || (list.Items[0].PurchasePrice != nil) != tc.visible {
			t.Errorf("daftar untuk %s: %+v", tc.user, list)
		}
	}
	if raw := e.as("kasir", "GET", "/api/products/"+id(p.ID), nil).Body.String(); bytes.Contains([]byte(raw), []byte("purchase_price")) {
		t.Errorf("kasir menerima kunci purchase_price: %s", raw)
	}
}

func TestCariDanScanBarcode(t *testing.T) {
	e := newEnv(t)
	kopi := e.newProduct(map[string]any{"sku": "KOP-001", "barcode": "8990001", "name": "Kopi Susu", "category": "Kopi"})
	e.newProduct(map[string]any{"sku": "KOP-002", "name": "Americano", "category": "Kopi"})
	e.newProduct(map[string]any{"sku": "NON-001", "name": "Matcha 100% Murni", "category": "Non-Kopi"})
	e.newProduct(map[string]any{"sku": "NON-002", "name": "Matcha Biasa", "category": "Non-Kopi"})

	count := func(user, query string) int {
		rec := e.as(user, "GET", "/api/products"+query, nil)
		e.want(rec, http.StatusOK)
		return len(decodeAs[page[view]](t, rec).Items)
	}
	for query, want := range map[string]int{
		"": 4, "?q=kopi": 1, "?q=kop": 2, "?q=KOP-002": 1, "?q=8990001": 1, "?q=matcha": 2, "?category=Kopi": 2,
		"?category=Kopi&q=susu": 1, "?q=100%25": 1, "?q=%25": 1, "?q=Matcha%25Murni": 0, "?q=_": 0, "?q=tidakada": 0, "?limit=2": 2,
	} {
		if got := count("kasir", query); got != want {
			t.Errorf("GET /api/products%s: %d produk, diharapkan %d", query, got, want)
		}
	}
	paged := decodeAs[page[view]](t, e.as("kasir", "GET", "/api/products?limit=3&offset=3", nil))
	if len(paged.Items) != 1 || paged.Total != 4 {
		t.Errorf("halaman terakhir: %d item dari total %d", len(paged.Items), paged.Total)
	}
	for _, q := range []string{"?limit=0", "?limit=201", "?limit=x", "?offset=-1", "?offset=x"} {
		e.want(e.as("kasir", "GET", "/api/products"+q, nil), http.StatusBadRequest)
	}

	rec := e.as("kasir", "GET", "/api/products/barcode/8990001", nil)
	e.want(rec, http.StatusOK)
	if got := decodeAs[view](t, rec); got.ID != kopi.ID {
		t.Fatalf("scan salah produk: %+v", got)
	}
	e.want(e.as("kasir", "GET", "/api/products/barcode/0000", nil), http.StatusNotFound)
	e.want(e.as("kasir", "GET", "/api/products/barcode/8990001%27%20OR%20%271%27=%271", nil), http.StatusNotFound)
}

func TestNonaktifkanProduk(t *testing.T) {
	e := newEnv(t)
	p := e.newProduct(map[string]any{"sku": "A1", "barcode": "111", "name": "Satu"})
	path := "/api/products/" + id(p.ID)
	e.want(e.as("owner", "POST", path+"/deactivate", nil), http.StatusNoContent)

	// Kasir tidak melihat produk nonaktif (daftar, detail, scan), dan tidak bisa meminta include_inactive.
	e.want(e.as("kasir", "GET", path, nil), http.StatusNotFound)
	e.want(e.as("kasir", "GET", "/api/products/barcode/111", nil), http.StatusNotFound)
	if n := len(decodeAs[page[view]](t, e.as("kasir", "GET", "/api/products?include_inactive=true", nil)).Items); n != 0 {
		t.Errorf("kasir melihat %d produk nonaktif", n)
	}
	// Owner masih bisa melihat dan mengaktifkannya lagi; barcode nonaktif tidak bisa discan.
	if n := len(decodeAs[page[view]](t, e.as("owner", "GET", "/api/products", nil)).Items); n != 0 {
		t.Errorf("daftar bawaan memuat %d produk nonaktif", n)
	}
	if n := len(decodeAs[page[view]](t, e.as("owner", "GET", "/api/products?include_inactive=true", nil)).Items); n != 1 {
		t.Errorf("include_inactive memuat %d produk, diharapkan 1", n)
	}
	if got := decodeAs[view](t, e.as("owner", "GET", path, nil)); got.Active {
		t.Errorf("produk masih aktif: %+v", got)
	}
	e.want(e.as("owner", "POST", path+"/activate", nil), http.StatusNoContent)
	e.want(e.as("kasir", "GET", "/api/products/barcode/111", nil), http.StatusOK)
	e.want(e.as("owner", "POST", "/api/products/9999/deactivate", nil), http.StatusNotFound)
}

func TestStokMinimum(t *testing.T) {
	e := newEnv(t)
	kopi := e.newProduct(map[string]any{"sku": "KOP-001", "name": "Kopi"})
	teh := e.newProduct(map[string]any{"sku": "TEH-001", "name": "Teh"})

	setMin := func(user string, branch, product int64, body any) *httptest.ResponseRecorder {
		return e.as(user, "PUT", "/api/branches/"+id(branch)+"/stock/"+id(product)+"/minimum", body)
	}
	// Membuat baris stok baru (jumlah 0) dan memperbarui yang sudah ada tanpa mengubah jumlahnya.
	rec := setMin("owner", e.cabA, kopi.ID, map[string]any{"minimum": 10})
	e.want(rec, http.StatusOK)
	if it := decodeAs[StockItem](t, rec); it.Minimum != 10 || it.Quantity != 0 || !it.Low || it.ProductID != kopi.ID {
		t.Fatalf("minimum baru: %+v", it)
	}
	e.insert(`INSERT INTO stok (cabang_id, produk_id, jumlah, stok_minimum) VALUES (?, ?, 5, 5)`, e.cabA, teh.ID)
	rec = setMin("owner", e.cabA, teh.ID, map[string]any{"minimum": 3})
	e.want(rec, http.StatusOK)
	if it := decodeAs[StockItem](t, rec); it.Minimum != 3 || it.Quantity != 5 || it.Low {
		t.Fatalf("minimum diperbarui: %+v", it)
	}
	// Minimum berlaku per cabang.
	e.want(setMin("owner", e.cabB, kopi.ID, map[string]any{"minimum": 2}), http.StatusOK)

	// Penolakan.
	for name, c := range map[string]struct {
		branch, product int64
		body            any
		code            int
	}{
		"negatif":        {e.cabA, kopi.ID, map[string]any{"minimum": -1}, 400},
		"terlalu besar":  {e.cabA, kopi.ID, map[string]any{"minimum": 1_000_001}, 400},
		"tanpa nilai":    {e.cabA, kopi.ID, map[string]any{}, 400},
		"pecahan":        {e.cabA, kopi.ID, `{"minimum": 1.5}`, 400},
		"produk tak ada": {e.cabA, 9999, map[string]any{"minimum": 1}, 404},
		"cabang tak ada": {9999, kopi.ID, map[string]any{"minimum": 1}, 404},
	} {
		e.want2(name, setMin("owner", c.branch, c.product, c.body), c.code)
	}
	var n int
	_ = e.conn.QueryRow(`SELECT stok_minimum FROM stok WHERE cabang_id = ? AND produk_id = ?`, e.cabA, kopi.ID).Scan(&n)
	if n != 10 {
		t.Fatalf("minimum berubah oleh permintaan ditolak: %d", n)
	}
}

func TestDaftarStokDanPeringatan(t *testing.T) {
	e := newEnv(t)
	kopi := e.newProduct(map[string]any{"sku": "KOP-001", "name": "Kopi", "category": "Minuman"})
	teh := e.newProduct(map[string]any{"sku": "TEH-001", "name": "Teh", "category": "Minuman"})
	roti := e.newProduct(map[string]any{"sku": "ROT-001", "name": "Roti", "category": "Makanan"})
	mati := e.newProduct(map[string]any{"sku": "OFF-001", "name": "Nonaktif"})
	e.want(e.as("owner", "POST", "/api/products/"+id(mati.ID)+"/deactivate", nil), http.StatusNoContent)
	for _, r := range []struct{ prod, qty, min int64 }{
		{kopi.ID, 3, 10},  // di bawah minimum
		{teh.ID, 10, 10},  // tepat di minimum: belum peringatan
		{roti.ID, -2, 0},  // stok negatif (penjualan saat stok belum akurat) tetap diperingatkan
		{mati.ID, 0, 100}, // nonaktif: tidak ditampilkan
	} {
		e.insert(`INSERT INTO stok (cabang_id, produk_id, jumlah, stok_minimum) VALUES (?, ?, ?, ?)`, e.cabA, r.prod, r.qty, r.min)
	}
	list := func(user string, branch int64, query string) page[StockItem] {
		rec := e.as(user, "GET", "/api/branches/"+id(branch)+"/stock"+query, nil)
		e.want(rec, http.StatusOK)
		return decodeAs[page[StockItem]](t, rec)
	}
	names := func(p page[StockItem]) string {
		s := ""
		for _, it := range p.Items {
			s += it.Name + ","
		}
		return s
	}

	if got := names(list("kepala", e.cabA, "")); got != "Kopi,Roti,Teh," {
		t.Errorf("semua stok cabang A: %s", got)
	}
	low := list("kepala", e.cabA, "?low=true")
	if got := names(low); got != "Kopi,Roti," || low.Total != 2 || !low.Items[0].Low {
		t.Errorf("peringatan stok menipis: %s total %d", got, low.Total)
	}
	if got := names(list("owner", e.cabA, "?category=Makanan")); got != "Roti," {
		t.Errorf("filter kategori: %s", got)
	}
	if got := names(list("owner", e.cabA, "?q=teh")); got != "Teh," {
		t.Errorf("cari stok: %s", got)
	}
	if p := list("owner", e.cabA, "?limit=1&offset=1"); names(p) != "Roti," || p.Total != 3 {
		t.Errorf("halaman stok: %s total %d", names(p), p.Total)
	}
	// Cabang B belum punya baris stok: produk aktif tampil dengan jumlah 0 dan minimum 0, tanpa peringatan.
	b := list("owner", e.cabB, "")
	if len(b.Items) != 3 || b.Items[0].Quantity != 0 || b.Items[0].Minimum != 0 || b.Items[0].Low {
		t.Errorf("stok cabang B: %+v", b.Items)
	}
	if got := list("owner", e.cabB, "?low=true"); got.Total != 0 {
		t.Errorf("cabang B tidak punya peringatan: %+v", got)
	}

	// Pembatasan cabang: Kepala Toko cabang A tidak boleh melihat cabang B; cabang tak ada = 404.
	e.want(e.as("kepala", "GET", "/api/branches/"+id(e.cabB)+"/stock", nil), http.StatusForbidden)
	e.want(e.as("owner", "GET", "/api/branches/9999/stock", nil), http.StatusNotFound)
	e.want(e.as("owner", "GET", "/api/branches/abc/stock", nil), http.StatusBadRequest)
	e.want(e.as("owner", "GET", "/api/branches/1/stock?limit=0", nil), http.StatusBadRequest)
}
