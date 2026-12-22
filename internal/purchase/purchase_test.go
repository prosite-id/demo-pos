package purchase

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
	"app/internal/stock"
)

const testSecret = "0123456789abcdef0123456789abcdef"

type env struct {
	t    *testing.T
	conn *sql.DB
	mux  *http.ServeMux
	tok  map[string]string // username -> token akses
	kopi int64             // beli Rp9.000
	teh  int64             // beli Rp2.000
	off  int64             // produk nonaktif
	sup  int64             // supplier aktif
}

// Hash kata sandi sengaja lambat, jadi akun dibuat lewat alur auth sungguhan hanya sekali per proses test.
// Env berikutnya memasukkan baris pengguna yang sama lewat SQL; ID deterministik (cabang A=1, B=2;
// owner=1, kepala=2, kasir=3, kepalab=4), sehingga token yang sama tetap sah.
type seedData struct {
	hash map[string]string
	tok  map[string]string
}

var (
	seedOnce sync.Once
	seed     seedData
	staff    = []auth.NewUser{
		{Username: "owner", Name: "Owner", Role: auth.RoleOwner, Password: "owner-pass-1"},
		{Username: "kepala", Name: "Kepala", Role: auth.RoleKepalaToko, Password: "kepala-pass-1", PIN: "123456", BranchID: 1},
		{Username: "kasir", Name: "Kasir", Role: auth.RoleKasir, Password: "kasir-pass-1", BranchID: 1},
		{Username: "kepalab", Name: "Kepala B", Role: auth.RoleKepalaToko, Password: "kepala-pass-2", PIN: "654321", BranchID: 2},
	}
)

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

	e.insert(`INSERT INTO cabang (kode, nama) VALUES ('A', 'Toko Utama')`)
	e.insert(`INSERT INTO cabang (kode, nama) VALUES ('B', 'Cabang B')`)
	e.kopi = e.insert(`INSERT INTO produk (sku, nama, harga_beli, harga_jual) VALUES ('KOPI', 'Kopi', 9000, 15000)`)
	e.teh = e.insert(`INSERT INTO produk (sku, nama, harga_beli, harga_jual) VALUES ('TEH', 'Teh', 2000, 5000)`)
	e.off = e.insert(`INSERT INTO produk (sku, nama, harga_jual, aktif) VALUES ('OFF', 'Nonaktif', 1000, 0)`)
	e.sup = e.insert(`INSERT INTO supplier (nama) VALUES ('PT Sumber')`)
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

func (e *env) count(q string, args ...any) int64 {
	e.t.Helper()
	var n int64
	if err := e.conn.QueryRow(q, args...).Scan(&n); err != nil {
		e.t.Fatal(err)
	}
	return n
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

func decodeAs[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatalf("json: %v: %s", err, rec.Body)
	}
	return v
}

func id64(id int64) string { return strconv.FormatInt(id, 10) }

type m = map[string]any

func (e *env) stock(branch, product int64) int64 {
	e.t.Helper()
	var n sql.NullInt64
	if err := e.conn.QueryRow(`SELECT jumlah FROM stok WHERE cabang_id = ? AND produk_id = ?`, branch, product).Scan(&n); err != nil && err != sql.ErrNoRows {
		e.t.Fatal(err)
	}
	return n.Int64
}

func (e *env) cost(product int64) int64 {
	return e.count(`SELECT harga_beli FROM produk WHERE id = ?`, product)
}

func (e *env) status(po int64) string {
	e.t.Helper()
	var s string
	if err := e.conn.QueryRow(`SELECT status FROM pembelian WHERE id = ?`, po).Scan(&s); err != nil {
		e.t.Fatal(err)
	}
	return s
}

func line(product, qty, cost int64) m {
	return m{"product_id": product, "quantity": qty, "unit_cost": cost}
}

// newPO membuat PO dari Kepala Toko cabang A berisi 10 kopi @9.500 dan 5 teh @2.000; send menentukan status awal.
func (e *env) newPO(send bool) Purchase {
	e.t.Helper()
	rec := e.as("kepala", "POST", "/api/purchases", m{
		"supplier_id": e.sup, "send": send,
		"items": []m{line(e.kopi, 10, 9500), line(e.teh, 5, 2000)},
	})
	e.want(rec, http.StatusCreated)
	return decodeAs[Purchase](e.t, rec)
}

func TestHakAkses(t *testing.T) {
	e := newEnv(t)
	po := e.newPO(true)
	path := "/api/purchases/" + id64(po.ID)
	rb := m{"items": []m{{"product_id": e.kopi, "quantity": 1}}}
	for _, p := range []string{"/api/suppliers", "/api/purchases", path} {
		e.want(e.as("kasir", "GET", p, nil), http.StatusForbidden)
		e.want(e.do("GET", p, "", nil), http.StatusUnauthorized)
	}
	e.want(e.as("kasir", "POST", "/api/suppliers", m{"name": "X"}), http.StatusForbidden)
	e.want(e.as("kasir", "POST", "/api/purchases", m{"supplier_id": e.sup, "items": []m{line(e.kopi, 1, 1)}}), http.StatusForbidden)
	e.want(e.as("kasir", "POST", path+"/receipts", rb), http.StatusForbidden)
	// Owner mengelola PO tetapi tidak mengubah stok (asumsi di docs/alur-layar.md).
	e.want(e.as("owner", "POST", path+"/receipts", rb), http.StatusForbidden)
	for _, u := range []string{"owner", "kepala"} {
		e.want(e.as(u, "GET", "/api/suppliers", nil), http.StatusOK)
		e.want(e.as(u, "GET", "/api/purchases", nil), http.StatusOK)
		e.want(e.as(u, "GET", path, nil), http.StatusOK)
	}
	if n := e.count(`SELECT COUNT(*) FROM penerimaan`); n != 0 {
		t.Fatalf("permintaan ditolak tidak boleh menulis penerimaan, ada %d baris", n)
	}
}

func TestSupplierCRUD(t *testing.T) {
	e := newEnv(t)
	rec := e.as("kepala", "POST", "/api/suppliers", m{"name": "  CV Minuman Jaya ", "phone": "0813", "address": "Jl. Mawar"})
	e.want(rec, http.StatusCreated)
	sp := decodeAs[Supplier](t, rec)
	if sp.Name != "CV Minuman Jaya" || sp.Phone != "0813" || sp.Address != "Jl. Mawar" || !sp.Active || sp.ID == 0 {
		t.Fatalf("supplier: %+v", sp)
	}
	path := "/api/suppliers/" + id64(sp.ID)
	e.want(e.as("owner", "GET", path, nil), http.StatusOK)

	got := decodeAs[Supplier](t, e.as("owner", "PATCH", path, m{"phone": "0899", "active": false}))
	if got.Phone != "0899" || got.Active || got.Name != "CV Minuman Jaya" || got.Address != "Jl. Mawar" {
		t.Fatalf("setelah patch: %+v", got)
	}

	list := decodeAs[struct {
		Items []Supplier
		Total int
	}](t, e.as("kepala", "GET", "/api/suppliers?active=true", nil))
	if list.Total != 1 || list.Items[0].ID != e.sup {
		t.Fatalf("filter aktif: %+v", list)
	}
	list = decodeAs[struct {
		Items []Supplier
		Total int
	}](t, e.as("kepala", "GET", "/api/suppliers?q=minuman", nil))
	if list.Total != 1 || list.Items[0].ID != sp.ID {
		t.Fatalf("pencarian: %+v", list)
	}
	list = decodeAs[struct {
		Items []Supplier
		Total int
	}](t, e.as("kepala", "GET", "/api/suppliers?q=%25", nil))
	if list.Total != 0 {
		t.Fatalf("%% harus dianggap huruf biasa: %+v", list)
	}

	for name, tc := range map[string]struct {
		method, path string
		body         any
		code         int
	}{
		"nama kosong":       {"POST", "/api/suppliers", m{"name": "  "}, 400},
		"tanpa nama":        {"POST", "/api/suppliers", m{"phone": "1"}, 400},
		"telepon panjang":   {"POST", "/api/suppliers", m{"name": "X", "phone": string(make([]rune, 31))}, 400},
		"field asing":       {"POST", "/api/suppliers", m{"name": "X", "foo": 1}, 400},
		"patch kosong":      {"PATCH", path, m{}, 400},
		"patch nama kosong": {"PATCH", path, m{"name": ""}, 400},
		"patch tak ada":     {"PATCH", "/api/suppliers/999", m{"name": "X"}, 404},
		"get tak ada":       {"GET", "/api/suppliers/999", nil, 404},
		"id tidak valid":    {"GET", "/api/suppliers/abc", nil, 400},
		"active tak valid":  {"GET", "/api/suppliers?active=ya", nil, 400},
	} {
		if rec := e.as("kepala", tc.method, tc.path, tc.body); rec.Code != tc.code {
			t.Errorf("%s: status %d, diharapkan %d: %s", name, rec.Code, tc.code, rec.Body)
		}
	}
}

func TestBuatPO(t *testing.T) {
	e := newEnv(t)
	po := e.newPO(false)
	if po.Number != "PO-1-000001" || po.BranchID != 1 || po.UserID != 2 || po.Status != StatusDraft ||
		po.SupplierID != e.sup || po.SupplierName != "PT Sumber" {
		t.Fatalf("PO: %+v", po)
	}
	if po.Total != 10*9500+5*2000 || len(po.Items) != 2 {
		t.Fatalf("total/item: %+v", po)
	}
	if it := po.Items[0]; it.ProductID != e.kopi || it.Quantity != 10 || it.Received != 0 || it.UnitCost != 9500 || it.LineTotal != 95000 || it.SKU != "KOPI" {
		t.Fatalf("item kopi: %+v", it)
	}
	if e.cost(e.kopi) != 9000 || e.stock(1, e.kopi) != 0 {
		t.Fatal("membuat PO tidak boleh mengubah harga beli atau stok")
	}
	if sent := e.newPO(true); sent.Status != StatusOrdered || sent.Number != "PO-1-000002" {
		t.Fatalf("PO langsung dikirim: %+v", sent)
	}

	// Kepala Toko cabang B hanya melihat PO cabangnya; Owner melihat semua.
	list := func(user, q string) (out struct {
		Items []Purchase
		Total int
	}) {
		rec := e.as(user, "GET", "/api/purchases"+q, nil)
		e.want(rec, http.StatusOK)
		return decodeAs[struct {
			Items []Purchase
			Total int
		}](t, rec)
	}
	if l := list("kepalab", ""); l.Total != 0 || len(l.Items) != 0 {
		t.Fatalf("cabang B: %+v", l)
	}
	if l := list("kepalab", "?branch_id=1"); l.Total != 0 {
		t.Fatalf("branch_id harus diabaikan untuk Kepala Toko: %+v", l)
	}
	if l := list("owner", ""); l.Total != 2 || l.Items[0].Number != "PO-1-000002" || len(l.Items[0].Items) != 0 || l.Items[0].Total != 95000+10000 {
		t.Fatalf("owner: %+v", l)
	}
	if l := list("owner", "?status=draf"); l.Total != 1 || l.Items[0].ID != po.ID {
		t.Fatalf("filter status: %+v", l)
	}
	if l := list("owner", "?branch_id=2"); l.Total != 0 {
		t.Fatalf("filter cabang: %+v", l)
	}
	e.want(e.as("kepalab", "GET", "/api/purchases/"+id64(po.ID), nil), http.StatusForbidden)
	e.want(e.as("kepala", "GET", "/api/purchases/999", nil), http.StatusNotFound)
	e.want(e.as("kepala", "GET", "/api/purchases?status=lain", nil), http.StatusBadRequest)
	e.want(e.as("kepala", "GET", "/api/purchases?limit=0", nil), http.StatusBadRequest)
}

func TestBuatPOOwnerWajibCabang(t *testing.T) {
	e := newEnv(t)
	items := []m{line(e.kopi, 2, 9000)}
	e.want(e.as("owner", "POST", "/api/purchases", m{"supplier_id": e.sup, "items": items}), http.StatusBadRequest)
	rec := e.as("owner", "POST", "/api/purchases", m{"supplier_id": e.sup, "branch_id": 2, "items": items})
	e.want(rec, http.StatusCreated)
	if po := decodeAs[Purchase](t, rec); po.BranchID != 2 || po.Number != "PO-2-000001" || po.UserID != 1 {
		t.Fatalf("PO owner: %+v", po)
	}
	e.want(e.as("owner", "POST", "/api/purchases", m{"supplier_id": e.sup, "branch_id": 99, "items": items}), http.StatusUnprocessableEntity)
	e.insert(`UPDATE cabang SET aktif = 0 WHERE id = 2`)
	e.want(e.as("owner", "POST", "/api/purchases", m{"supplier_id": e.sup, "branch_id": 2, "items": items}), http.StatusUnprocessableEntity)
	// Kepala Toko tidak boleh membuat PO untuk cabang lain.
	e.want(e.as("kepala", "POST", "/api/purchases", m{"supplier_id": e.sup, "branch_id": 2, "items": items}), http.StatusForbidden)
	e.want(e.as("kepala", "POST", "/api/purchases", m{"supplier_id": e.sup, "branch_id": 1, "items": items}), http.StatusCreated)
}

func TestValidasiPO(t *testing.T) {
	e := newEnv(t)
	inactive := e.insert(`INSERT INTO supplier (nama, aktif) VALUES ('Mati', 0)`)
	ok := []m{line(e.kopi, 1, 100)}
	for name, tc := range map[string]struct {
		body m
		code int
	}{
		"tanpa supplier":      {m{"items": ok}, 400},
		"supplier nol":        {m{"supplier_id": 0, "items": ok}, 400},
		"tanpa item":          {m{"supplier_id": e.sup, "items": []m{}}, 400},
		"produk ganda":        {m{"supplier_id": e.sup, "items": []m{line(e.kopi, 1, 1), line(e.kopi, 2, 1)}}, 400},
		"tanpa product_id":    {m{"supplier_id": e.sup, "items": []m{{"quantity": 1, "unit_cost": 1}}}, 400},
		"qty nol":             {m{"supplier_id": e.sup, "items": []m{line(e.kopi, 0, 1)}}, 400},
		"qty terlalu besar":   {m{"supplier_id": e.sup, "items": []m{line(e.kopi, 1_000_001, 1)}}, 400},
		"harga negatif":       {m{"supplier_id": e.sup, "items": []m{line(e.kopi, 1, -1)}}, 400},
		"harga terlalu besar": {m{"supplier_id": e.sup, "items": []m{line(e.kopi, 1, 1_000_000_001)}}, 400},
		"tanpa harga":         {m{"supplier_id": e.sup, "items": []m{{"product_id": e.kopi, "quantity": 1}}}, 400},
		"qty pecahan":         {m{"supplier_id": e.sup, "items": []m{{"product_id": e.kopi, "quantity": 1.5, "unit_cost": 1}}}, 400},
		"field asing":         {m{"supplier_id": e.sup, "items": ok, "status": "diterima"}, 400},
		"supplier tak ada":    {m{"supplier_id": 999, "items": ok}, 422},
		"supplier nonaktif":   {m{"supplier_id": inactive, "items": ok}, 422},
		"produk tak ada":      {m{"supplier_id": e.sup, "items": []m{line(999, 1, 1)}}, 422},
		"produk nonaktif":     {m{"supplier_id": e.sup, "items": []m{line(e.kopi, 1, 1), line(e.off, 1, 1)}}, 422},
	} {
		if rec := e.as("kepala", "POST", "/api/purchases", tc.body); rec.Code != tc.code {
			t.Errorf("%s: status %d, diharapkan %d: %s", name, rec.Code, tc.code, rec.Body)
		}
	}
	if n := e.count(`SELECT COUNT(*) FROM pembelian`) + e.count(`SELECT COUNT(*) FROM pembelian_item`); n != 0 {
		t.Fatalf("PO gagal tidak boleh meninggalkan data (rollback), ada %d baris", n)
	}
}

func TestKirimDanBatalkan(t *testing.T) {
	e := newEnv(t)
	po := e.newPO(false)
	path := "/api/purchases/" + id64(po.ID)

	e.want(e.as("kepalab", "POST", path+"/send", nil), http.StatusForbidden)
	rec := e.as("kepala", "POST", path+"/send", nil)
	e.want(rec, http.StatusOK)
	if got := decodeAs[Purchase](t, rec); got.Status != StatusOrdered || len(got.Items) != 2 {
		t.Fatalf("setelah kirim: %+v", got)
	}
	e.want(e.as("kepala", "POST", path+"/send", nil), http.StatusConflict)

	// PO dipesan yang belum menerima barang boleh dibatalkan, Owner pun boleh.
	e.want(e.as("owner", "POST", path+"/cancel", nil), http.StatusOK)
	if e.status(po.ID) != StatusCancelled {
		t.Fatalf("status = %s", e.status(po.ID))
	}
	e.want(e.as("kepala", "POST", path+"/cancel", nil), http.StatusConflict)
	e.want(e.as("kepala", "POST", path+"/send", nil), http.StatusConflict)
	e.want(e.as("kepala", "POST", path+"/receipts", m{"items": []m{{"product_id": e.kopi, "quantity": 1}}}), http.StatusConflict)
	e.want(e.as("kepala", "POST", "/api/purchases/999/cancel", nil), http.StatusNotFound)
	e.want(e.as("kasir", "POST", path+"/cancel", nil), http.StatusForbidden)

	// Draf juga bisa dibatalkan.
	d := e.newPO(false)
	e.want(e.as("kepala", "POST", "/api/purchases/"+id64(d.ID)+"/cancel", nil), http.StatusOK)
}

func TestTerimaPOPenuh(t *testing.T) {
	e := newEnv(t)
	e.insert(`INSERT INTO stok (cabang_id, produk_id, jumlah) VALUES (1, ?, 4)`, e.kopi)
	po := e.newPO(true)
	path := "/api/purchases/" + id64(po.ID)

	rec := e.as("kepala", "POST", path+"/receipts", m{"reference": " SJ-77 ", "items": []m{
		{"product_id": e.kopi, "quantity": 10}, // harga PO 9.500
		{"product_id": e.teh, "quantity": 5, "unit_cost": 2200},
	}})
	e.want(rec, http.StatusCreated)
	rc := decodeAs[stock.Receipt](t, rec)
	if rc.Number != "BM-1-000001" || rc.BranchID != 1 || rc.UserID != 2 || rc.Reference != "SJ-77" ||
		rc.SupplierID == nil || *rc.SupplierID != e.sup {
		t.Fatalf("penerimaan: %+v", rc)
	}
	if rc.Total != 10*9500+5*2200 || len(rc.Items) != 2 {
		t.Fatalf("total/item: %+v", rc)
	}
	if it := rc.Items[0]; it.ProductID != e.kopi || it.UnitCost != 9500 || it.PreviousCost != 9000 {
		t.Fatalf("item kopi: %+v", it)
	}
	if e.stock(1, e.kopi) != 14 || e.stock(1, e.teh) != 5 || e.stock(2, e.kopi) != 0 {
		t.Fatalf("stok kopi=%d teh=%d", e.stock(1, e.kopi), e.stock(1, e.teh))
	}
	if e.cost(e.kopi) != 9500 || e.cost(e.teh) != 2200 {
		t.Fatalf("harga beli kopi=%d teh=%d", e.cost(e.kopi), e.cost(e.teh))
	}
	if n := e.count(`SELECT COUNT(*) FROM mutasi_stok WHERE jenis = 'penerimaan' AND referensi = 'BM-1-000001' AND pengguna_id = 2`); n != 2 {
		t.Fatalf("mutasi penerimaan = %d, diharapkan 2", n)
	}
	if e.status(po.ID) != StatusReceived {
		t.Fatalf("status PO = %s, diharapkan diterima", e.status(po.ID))
	}
	if n := e.count(`SELECT COUNT(*) FROM penerimaan WHERE pembelian_id = ?`, po.ID); n != 1 {
		t.Fatalf("penerimaan tertaut PO = %d", n)
	}
	got := decodeAs[Purchase](t, e.as("kepala", "GET", path, nil))
	if got.Items[0].Received != 10 || got.Items[1].Received != 5 || got.Total != po.Total {
		t.Fatalf("PO setelah diterima: %+v", got)
	}

	// PO selesai tidak bisa diterima atau dibatalkan lagi.
	e.want(e.as("kepala", "POST", path+"/receipts", m{"items": []m{{"product_id": e.kopi, "quantity": 1}}}), http.StatusConflict)
	e.want(e.as("kepala", "POST", path+"/cancel", nil), http.StatusConflict)
}

func TestTerimaPOBertahap(t *testing.T) {
	e := newEnv(t)
	po := e.newPO(true)
	path := "/api/purchases/" + id64(po.ID)

	e.want(e.as("kepala", "POST", path+"/receipts", m{"items": []m{{"product_id": e.kopi, "quantity": 4}}}), http.StatusCreated)
	if e.status(po.ID) != StatusOrdered || e.stock(1, e.kopi) != 4 {
		t.Fatalf("setelah sebagian: status=%s stok=%d", e.status(po.ID), e.stock(1, e.kopi))
	}
	if n := e.count(`SELECT referensi = 'PO-1-000001' FROM penerimaan WHERE id = 1`); n != 1 {
		t.Fatal("referensi kosong harus memakai nomor PO")
	}
	// PO yang sudah menerima sebagian tidak boleh dibatalkan (stok sudah masuk).
	e.want(e.as("kepala", "POST", path+"/cancel", nil), http.StatusConflict)

	// Melebihi sisa pesanan ditolak dan tidak mengubah apa pun (termasuk baris yang valid dalam request yang sama).
	rec := e.as("kepala", "POST", path+"/receipts", m{"items": []m{
		{"product_id": e.teh, "quantity": 5},
		{"product_id": e.kopi, "quantity": 7},
	}})
	e.want(rec, http.StatusConflict)
	if e.stock(1, e.teh) != 0 || e.stock(1, e.kopi) != 4 || e.count(`SELECT COUNT(*) FROM penerimaan`) != 1 {
		t.Fatal("penerimaan gagal harus rollback penuh")
	}

	e.want(e.as("kepala", "POST", path+"/receipts", m{"items": []m{
		{"product_id": e.kopi, "quantity": 6},
		{"product_id": e.teh, "quantity": 5},
	}}), http.StatusCreated)
	if e.status(po.ID) != StatusReceived || e.stock(1, e.kopi) != 10 {
		t.Fatalf("setelah lengkap: status=%s stok=%d", e.status(po.ID), e.stock(1, e.kopi))
	}
}

func TestTerimaPOValidasi(t *testing.T) {
	e := newEnv(t)
	po := e.newPO(true)
	draft := e.newPO(false)
	path := "/api/purchases/" + id64(po.ID) + "/receipts"
	item := func(p, q int64) m { return m{"product_id": p, "quantity": q} }
	for name, tc := range map[string]struct {
		path string
		user string
		body m
		code int
	}{
		"tanpa item":         {path, "kepala", m{"items": []m{}}, 400},
		"produk bukan di PO": {path, "kepala", m{"items": []m{item(e.off, 1)}}, 400},
		"produk ganda":       {path, "kepala", m{"items": []m{item(e.kopi, 1), item(e.kopi, 1)}}, 400},
		"qty nol":            {path, "kepala", m{"items": []m{item(e.kopi, 0)}}, 400},
		"harga negatif":      {path, "kepala", m{"items": []m{{"product_id": e.kopi, "quantity": 1, "unit_cost": -1}}}, 400},
		"referensi panjang":  {path, "kepala", m{"reference": string(bytes.Repeat([]byte("x"), 101)), "items": []m{item(e.kopi, 1)}}, 400},
		"field asing":        {path, "kepala", m{"items": []m{item(e.kopi, 1)}, "branch_id": 2}, 400},
		"melebihi pesanan":   {path, "kepala", m{"items": []m{item(e.kopi, 11)}}, 409},
		"PO masih draf":      {"/api/purchases/" + id64(draft.ID) + "/receipts", "kepala", m{"items": []m{item(e.kopi, 1)}}, 409},
		"PO tidak ada":       {"/api/purchases/999/receipts", "kepala", m{"items": []m{item(e.kopi, 1)}}, 404},
		"cabang lain":        {path, "kepalab", m{"items": []m{item(e.kopi, 1)}}, 403},
	} {
		if rec := e.as(tc.user, "POST", tc.path, tc.body); rec.Code != tc.code {
			t.Errorf("%s: status %d, diharapkan %d: %s", name, rec.Code, tc.code, rec.Body)
		}
	}
	// Produk dinonaktifkan setelah PO dibuat: penerimaan ditolak dan tidak mengubah apa pun.
	e.insert(`UPDATE produk SET aktif = 0 WHERE id = ?`, e.teh)
	e.want(e.as("kepala", "POST", path, m{"items": []m{item(e.kopi, 1), item(e.teh, 1)}}), http.StatusUnprocessableEntity)
	if e.count(`SELECT COUNT(*) FROM penerimaan`) != 0 || e.stock(1, e.kopi) != 0 || e.cost(e.kopi) != 9000 {
		t.Fatal("penerimaan gagal tidak boleh meninggalkan data")
	}
}

func TestMigrasiPenerimaanTanpaPOTetapJalan(t *testing.T) {
	e := newEnv(t)
	e.insert(`INSERT INTO penerimaan (nomor, cabang_id, pengguna_id) VALUES ('BM-1-000001', 1, 2)`)
	if n := e.count(`SELECT COUNT(*) FROM penerimaan WHERE pembelian_id IS NULL`); n != 1 {
		t.Fatalf("penerimaan tanpa PO = %d", n)
	}
}
