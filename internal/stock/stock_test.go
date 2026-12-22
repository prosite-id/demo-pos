package stock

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

func receiptBody(items ...m) m { return m{"items": items} }

func line(product, qty, cost int64) m {
	return m{"product_id": product, "quantity": qty, "unit_cost": cost}
}

func TestHakAkses(t *testing.T) {
	e := newEnv(t)
	rb := receiptBody(line(e.kopi, 1, 1000))
	ob := m{"items": []m{{"product_id": e.kopi, "physical_quantity": 1}}}
	for _, u := range []string{"kasir", "owner"} {
		e.want(e.as(u, "POST", "/api/stock/receipts", rb), http.StatusForbidden)
		e.want(e.as(u, "POST", "/api/stock/opnames", ob), http.StatusForbidden)
	}
	e.want(e.as("kasir", "GET", "/api/stock/alerts", nil), http.StatusForbidden)
	e.want(e.as("kasir", "GET", "/api/stock/receipts", nil), http.StatusForbidden)
	e.want(e.as("kasir", "GET", "/api/stock/opnames", nil), http.StatusForbidden)
	e.want(e.do("POST", "/api/stock/receipts", "", rb), http.StatusUnauthorized)
	for _, p := range []string{"/api/stock/alerts", "/api/stock/receipts", "/api/stock/opnames"} {
		e.want(e.as("owner", "GET", p, nil), http.StatusOK)
		e.want(e.as("kepala", "GET", p, nil), http.StatusOK)
	}
	if n := e.count(`SELECT COUNT(*) FROM penerimaan`) + e.count(`SELECT COUNT(*) FROM stok_opname`); n != 0 {
		t.Fatalf("permintaan ditolak tidak boleh menulis data, ada %d baris", n)
	}
}

func TestPenerimaanMenambahStokDanHargaBeli(t *testing.T) {
	e := newEnv(t)
	e.insert(`INSERT INTO stok (cabang_id, produk_id, jumlah) VALUES (1, ?, 4)`, e.kopi)

	rec := e.as("kepala", "POST", "/api/stock/receipts", m{
		"supplier_id": e.sup, "reference": " SJ-001 ",
		"items": []m{
			{"product_id": e.kopi, "quantity": 10, "unit_cost": 9500},
			{"product_id": e.teh, "quantity": 5, "unit_cost": 2000},
		},
	})
	e.want(rec, http.StatusCreated)
	rc := decodeAs[Receipt](t, rec)
	if rc.Number != "BM-1-000001" || rc.BranchID != 1 || rc.UserID != 2 || rc.Reference != "SJ-001" ||
		rc.SupplierID == nil || *rc.SupplierID != e.sup {
		t.Fatalf("penerimaan: %+v", rc)
	}
	if rc.Total != 10*9500+5*2000 || len(rc.Items) != 2 {
		t.Fatalf("total/item: %+v", rc)
	}
	if it := rc.Items[0]; it.ProductID != e.kopi || it.UnitCost != 9500 || it.PreviousCost != 9000 || it.LineTotal != 95000 {
		t.Fatalf("item kopi: %+v", it)
	}
	if got := e.stock(1, e.kopi); got != 14 {
		t.Fatalf("stok kopi = %d, diharapkan 14", got)
	}
	if got := e.stock(1, e.teh); got != 5 {
		t.Fatalf("stok teh = %d, diharapkan 5", got)
	}
	if e.stock(2, e.kopi) != 0 {
		t.Fatal("stok cabang lain tidak boleh berubah")
	}
	if e.cost(e.kopi) != 9500 {
		t.Fatalf("harga beli kopi = %d, diharapkan 9500", e.cost(e.kopi))
	}
	if n := e.count(`SELECT COUNT(*) FROM mutasi_stok WHERE jenis = 'penerimaan' AND referensi = 'BM-1-000001' AND pengguna_id = 2`); n != 2 {
		t.Fatalf("mutasi penerimaan = %d, diharapkan 2", n)
	}
	if n := e.count(`SELECT jumlah FROM mutasi_stok WHERE produk_id = ?`, e.kopi); n != 10 {
		t.Fatalf("mutasi kopi = %d, diharapkan 10", n)
	}

	got := e.as("kepala", "GET", "/api/stock/receipts/"+id64(rc.ID), nil)
	e.want(got, http.StatusOK)
	if r2 := decodeAs[Receipt](t, got); len(r2.Items) != 2 || r2.Total != rc.Total {
		t.Fatalf("detail: %+v", r2)
	}
}

func TestPenerimaanTanpaSupplier(t *testing.T) {
	e := newEnv(t)
	rec := e.as("kepala", "POST", "/api/stock/receipts", receiptBody(line(e.teh, 3, 0)))
	e.want(rec, http.StatusCreated)
	if rc := decodeAs[Receipt](t, rec); rc.SupplierID != nil {
		t.Fatalf("supplier_id seharusnya null: %+v", rc)
	}
	if e.cost(e.teh) != 0 {
		t.Fatal("harga beli 0 sah dan harus diterapkan")
	}
}

func TestPenerimaanValidasi(t *testing.T) {
	e := newEnv(t)
	inactive := e.insert(`INSERT INTO supplier (nama, aktif) VALUES ('Tutup', 0)`)
	bad := map[string]m{
		"tanpa item":        {"items": []m{}},
		"produk kosong":     receiptBody(m{"quantity": 1, "unit_cost": 1}),
		"jumlah nol":        receiptBody(line(e.kopi, 0, 1)),
		"jumlah negatif":    receiptBody(line(e.kopi, -1, 1)),
		"jumlah kebesaran":  receiptBody(line(e.kopi, 1_000_001, 1)),
		"harga negatif":     receiptBody(line(e.kopi, 1, -1)),
		"harga kebesaran":   receiptBody(line(e.kopi, 1, 1_000_000_001)),
		"harga kosong":      receiptBody(m{"product_id": e.kopi, "quantity": 1}),
		"produk dobel":      receiptBody(line(e.kopi, 1, 1), line(e.kopi, 2, 2)),
		"supplier negatif":  {"supplier_id": -1, "items": []m{line(e.kopi, 1, 1)}},
		"referensi panjang": {"reference": string(bytes.Repeat([]byte("x"), 101)), "items": []m{line(e.kopi, 1, 1)}},
		"field asing":       {"items": []m{line(e.kopi, 1, 1)}, "branch_id": 2},
	}
	for name, body := range bad {
		if rec := e.as("kepala", "POST", "/api/stock/receipts", body); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: status %d, diharapkan 400: %s", name, rec.Code, rec.Body)
		}
	}
	unprocessable := map[string]m{
		"produk tidak ada":     receiptBody(line(9999, 1, 1)),
		"produk nonaktif":      receiptBody(line(e.off, 1, 1)),
		"supplier tidak ada":   {"supplier_id": 9999, "items": []m{line(e.kopi, 1, 1)}},
		"supplier nonaktif":    {"supplier_id": inactive, "items": []m{line(e.kopi, 1, 1)}},
		"baris sah lalu gagal": receiptBody(line(e.kopi, 5, 7000), line(9999, 1, 1)),
	}
	for name, body := range unprocessable {
		if rec := e.as("kepala", "POST", "/api/stock/receipts", body); rec.Code != http.StatusUnprocessableEntity {
			t.Errorf("%s: status %d, diharapkan 422: %s", name, rec.Code, rec.Body)
		}
	}
	// Semua penolakan harus atomik: tidak ada penerimaan, stok, mutasi, atau perubahan harga yang tersisa.
	if n := e.count(`SELECT COUNT(*) FROM penerimaan`) + e.count(`SELECT COUNT(*) FROM stok`) + e.count(`SELECT COUNT(*) FROM mutasi_stok`); n != 0 {
		t.Fatalf("ada %d baris tersisa dari permintaan yang ditolak", n)
	}
	if e.cost(e.kopi) != 9000 {
		t.Fatalf("harga beli berubah oleh permintaan yang ditolak: %d", e.cost(e.kopi))
	}
}

func TestPenerimaanSelaluDiCabangSendiri(t *testing.T) {
	e := newEnv(t)
	// branch_id dari klien ditolak sebagai field asing; cabang selalu dari akun.
	e.want(e.as("kepalab", "POST", "/api/stock/receipts", receiptBody(line(e.kopi, 7, 8000))), http.StatusCreated)
	if e.stock(2, e.kopi) != 7 || e.stock(1, e.kopi) != 0 {
		t.Fatalf("stok cabang B=%d A=%d", e.stock(2, e.kopi), e.stock(1, e.kopi))
	}
	// Kepala cabang A tidak melihat penerimaan cabang B (daftar maupun detail), Owner melihat semuanya.
	e.want(e.as("kepala", "POST", "/api/stock/receipts", receiptBody(line(e.teh, 1, 1))), http.StatusCreated)
	list := decodeAs[struct {
		Items []Receipt
		Total int
	}](t, e.as("kepala", "GET", "/api/stock/receipts?branch_id=2", nil))
	if list.Total != 1 || len(list.Items) != 1 || list.Items[0].BranchID != 1 {
		t.Fatalf("kepala cabang A: %+v", list)
	}
	e.want(e.as("kepala", "GET", "/api/stock/receipts/1", nil), http.StatusForbidden)
	e.want(e.as("kepalab", "GET", "/api/stock/receipts/1", nil), http.StatusOK)
	e.want(e.as("kepala", "GET", "/api/stock/receipts/999", nil), http.StatusNotFound)
	e.want(e.as("kepala", "GET", "/api/stock/receipts/abc", nil), http.StatusBadRequest)
	all := decodeAs[struct{ Total int }](t, e.as("owner", "GET", "/api/stock/receipts", nil))
	one := decodeAs[struct{ Total int }](t, e.as("owner", "GET", "/api/stock/receipts?branch_id=2", nil))
	if all.Total != 2 || one.Total != 1 {
		t.Fatalf("owner: semua=%d cabang B=%d", all.Total, one.Total)
	}
	e.want(e.as("owner", "GET", "/api/stock/receipts?branch_id=x", nil), http.StatusBadRequest)
	e.want(e.as("owner", "GET", "/api/stock/receipts?limit=0", nil), http.StatusBadRequest)
	e.want(e.as("owner", "GET", "/api/stock/receipts?offset=-1", nil), http.StatusBadRequest)
}

func TestOpnameMenyetelStokDanMencatatSelisih(t *testing.T) {
	e := newEnv(t)
	e.insert(`INSERT INTO stok (cabang_id, produk_id, jumlah, stok_minimum) VALUES (1, ?, 10, 5)`, e.kopi)
	e.insert(`INSERT INTO stok (cabang_id, produk_id, jumlah) VALUES (1, ?, -3)`, e.teh)

	rec := e.as("kepala", "POST", "/api/stock/opnames", m{"items": []m{
		{"product_id": e.kopi, "physical_quantity": 4},
		{"product_id": e.teh, "physical_quantity": 0},
	}})
	e.want(rec, http.StatusCreated)
	out := decodeAs[struct{ Items []Opname }](t, rec)
	if len(out.Items) != 2 {
		t.Fatalf("items: %+v", out.Items)
	}
	k, te := out.Items[0], out.Items[1]
	if k.ProductID != e.kopi || k.SystemQuantity != 10 || k.PhysicalQuantity != 4 || k.Difference != -6 || !k.Low || k.UserID != 2 || k.BranchID != 1 {
		t.Fatalf("opname kopi: %+v", k)
	}
	if te.SystemQuantity != -3 || te.PhysicalQuantity != 0 || te.Difference != 3 || te.Low {
		t.Fatalf("opname teh: %+v", te)
	}
	if e.stock(1, e.kopi) != 4 || e.stock(1, e.teh) != 0 {
		t.Fatalf("stok kopi=%d teh=%d", e.stock(1, e.kopi), e.stock(1, e.teh))
	}
	if n := e.count(`SELECT jumlah FROM mutasi_stok WHERE jenis = 'opname' AND produk_id = ?`, e.kopi); n != -6 {
		t.Fatalf("mutasi opname kopi = %d, diharapkan -6", n)
	}
	// Opname tidak mengubah batas minimum.
	if n := e.count(`SELECT stok_minimum FROM stok WHERE cabang_id = 1 AND produk_id = ?`, e.kopi); n != 5 {
		t.Fatalf("stok_minimum = %d, diharapkan 5", n)
	}

	// Hitung ulang yang cocok dengan stok sistem tetap tercatat sebagai riwayat, tanpa mutasi.
	e.want(e.as("kepala", "POST", "/api/stock/opnames", m{"items": []m{{"product_id": e.kopi, "physical_quantity": 4}}}), http.StatusCreated)
	if n := e.count(`SELECT COUNT(*) FROM stok_opname WHERE produk_id = ?`, e.kopi); n != 2 {
		t.Fatalf("baris opname kopi = %d, diharapkan 2", n)
	}
	if n := e.count(`SELECT COUNT(*) FROM mutasi_stok WHERE jenis = 'opname' AND produk_id = ?`, e.kopi); n != 1 {
		t.Fatalf("mutasi opname kopi = %d, diharapkan tetap 1", n)
	}

	// Produk tanpa baris stok: dibuat dengan jumlah fisik, selisih = fisik.
	e.want(e.as("kepalab", "POST", "/api/stock/opnames", m{"items": []m{{"product_id": e.kopi, "physical_quantity": 8}}}), http.StatusCreated)
	if e.stock(2, e.kopi) != 8 || e.stock(1, e.kopi) != 4 {
		t.Fatalf("stok B=%d A=%d", e.stock(2, e.kopi), e.stock(1, e.kopi))
	}

	list := decodeAs[struct {
		Items []Opname
		Total int
	}](t, e.as("kepala", "GET", "/api/stock/opnames?product_id="+id64(e.kopi), nil))
	if list.Total != 2 || len(list.Items) != 2 || list.Items[0].ID < list.Items[1].ID {
		t.Fatalf("riwayat cabang A kopi: %+v", list)
	}
	e.want(e.as("kepala", "GET", "/api/stock/opnames?product_id=x", nil), http.StatusBadRequest)
	if all := decodeAs[struct{ Total int }](t, e.as("owner", "GET", "/api/stock/opnames", nil)); all.Total != 4 {
		t.Fatalf("owner melihat %d baris opname, diharapkan 4", all.Total)
	}
}

func TestOpnameValidasiAtomik(t *testing.T) {
	e := newEnv(t)
	e.insert(`INSERT INTO stok (cabang_id, produk_id, jumlah) VALUES (1, ?, 10)`, e.kopi)
	bad := map[string]m{
		"tanpa item":      {"items": []m{}},
		"fisik kosong":    {"items": []m{{"product_id": e.kopi}}},
		"fisik negatif":   {"items": []m{{"product_id": e.kopi, "physical_quantity": -1}}},
		"fisik kebesaran": {"items": []m{{"product_id": e.kopi, "physical_quantity": 1_000_001}}},
		"produk kosong":   {"items": []m{{"physical_quantity": 1}}},
		"produk dobel": {"items": []m{
			{"product_id": e.kopi, "physical_quantity": 1}, {"product_id": e.kopi, "physical_quantity": 2}}},
		"field asing": {"items": []m{{"product_id": e.kopi, "physical_quantity": 1}}, "branch_id": 2},
	}
	for name, body := range bad {
		if rec := e.as("kepala", "POST", "/api/stock/opnames", body); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: status %d, diharapkan 400: %s", name, rec.Code, rec.Body)
		}
	}
	rec := e.as("kepala", "POST", "/api/stock/opnames", m{"items": []m{
		{"product_id": e.kopi, "physical_quantity": 1}, {"product_id": 9999, "physical_quantity": 1}}})
	e.want(rec, http.StatusUnprocessableEntity)
	if e.stock(1, e.kopi) != 10 || e.count(`SELECT COUNT(*) FROM stok_opname`) != 0 || e.count(`SELECT COUNT(*) FROM mutasi_stok`) != 0 {
		t.Fatal("opname yang ditolak harus dibatalkan seluruhnya")
	}
	// Produk nonaktif tetap boleh dihitung: barangnya masih ada secara fisik.
	e.want(e.as("kepala", "POST", "/api/stock/opnames", m{"items": []m{{"product_id": e.off, "physical_quantity": 2}}}), http.StatusCreated)
}

func TestPeringatanStokMinimum(t *testing.T) {
	e := newEnv(t)
	e.insert(`INSERT INTO stok (cabang_id, produk_id, jumlah, stok_minimum) VALUES (1, ?, 3, 10)`, e.kopi) // kurang 7
	e.insert(`INSERT INTO stok (cabang_id, produk_id, jumlah, stok_minimum) VALUES (1, ?, 10, 10)`, e.teh) // pas: aman
	e.insert(`INSERT INTO stok (cabang_id, produk_id, jumlah, stok_minimum) VALUES (2, ?, -2, 4)`, e.teh)  // kurang 6
	e.insert(`INSERT INTO stok (cabang_id, produk_id, jumlah, stok_minimum) VALUES (2, ?, 0, 5)`, e.off)   // nonaktif: diabaikan
	e.insert(`INSERT INTO stok (cabang_id, produk_id, jumlah) VALUES (2, ?, -1)`, e.kopi)                  // minimum 0, negatif

	type resp struct {
		Items []Alert
		Total int
	}
	a := decodeAs[resp](t, e.as("kepala", "GET", "/api/stock/alerts", nil))
	if a.Total != 1 || len(a.Items) != 1 {
		t.Fatalf("kepala A: %+v", a)
	}
	if it := a.Items[0]; it.BranchID != 1 || it.BranchName != "Toko Utama" || it.ProductID != e.kopi ||
		it.Quantity != 3 || it.Minimum != 10 || it.Shortage != 7 || it.SKU != "KOPI" || it.Unit != "pcs" {
		t.Fatalf("alert: %+v", it)
	}
	// branch_id dari Kepala Toko diabaikan: cakupannya tetap cabangnya.
	if b := decodeAs[resp](t, e.as("kepala", "GET", "/api/stock/alerts?branch_id=2", nil)); b.Total != 1 || b.Items[0].BranchID != 1 {
		t.Fatalf("kepala A dengan branch_id=2: %+v", b)
	}

	all := decodeAs[resp](t, e.as("owner", "GET", "/api/stock/alerts", nil))
	if all.Total != 3 || len(all.Items) != 3 {
		t.Fatalf("owner semua: %+v", all)
	}
	if all.Items[0].Shortage != 7 || all.Items[1].Shortage != 6 || all.Items[2].Shortage != 1 {
		t.Fatalf("urutan harus paling kritis dulu: %+v", all.Items)
	}
	if b := decodeAs[resp](t, e.as("owner", "GET", "/api/stock/alerts?branch_id=2", nil)); b.Total != 2 {
		t.Fatalf("owner cabang B: %+v", b)
	}
	if p := decodeAs[resp](t, e.as("owner", "GET", "/api/stock/alerts?limit=1&offset=1", nil)); p.Total != 3 || len(p.Items) != 1 || p.Items[0].Shortage != 6 {
		t.Fatalf("halaman: %+v", p)
	}

	// Cabang nonaktif tidak lagi diperingatkan.
	e.insert(`UPDATE cabang SET aktif = 0 WHERE id = 2`)
	if x := decodeAs[resp](t, e.as("owner", "GET", "/api/stock/alerts", nil)); x.Total != 1 {
		t.Fatalf("cabang nonaktif: %+v", x)
	}
}

func TestPenerimaanDanOpnameMengubahPeringatan(t *testing.T) {
	e := newEnv(t)
	e.insert(`INSERT INTO stok (cabang_id, produk_id, jumlah, stok_minimum) VALUES (1, ?, 2, 10)`, e.kopi)
	count := func() int {
		return decodeAs[struct{ Total int }](t, e.as("kepala", "GET", "/api/stock/alerts", nil)).Total
	}
	if count() != 1 {
		t.Fatal("seharusnya ada satu peringatan")
	}
	e.want(e.as("kepala", "POST", "/api/stock/receipts", receiptBody(line(e.kopi, 8, 9000))), http.StatusCreated)
	if count() != 0 {
		t.Fatal("penerimaan hingga mencapai minimum harus menghapus peringatan")
	}
	rec := e.as("kepala", "POST", "/api/stock/opnames", m{"items": []m{{"product_id": e.kopi, "physical_quantity": 9}}})
	e.want(rec, http.StatusCreated)
	if count() != 1 {
		t.Fatal("opname yang menemukan stok kurang harus memunculkan peringatan")
	}
}
