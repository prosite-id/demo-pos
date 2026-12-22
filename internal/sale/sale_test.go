package sale

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"

	"app/db"
	"app/internal/auth"
	"app/internal/shift"
)

const testSecret = "0123456789abcdef0123456789abcdef"

type env struct {
	t    *testing.T
	conn *sql.DB
	mux  *http.ServeMux
	tok  map[string]string // username -> token akses
	reg  int64             // mesin di cabang 1
	reg2 int64             // mesin kedua di cabang 1
	regB int64             // mesin di cabang 2
	kopi int64             // produk Rp15.000, beli Rp9.000
	teh  int64             // produk Rp5.000, beli Rp2.000
	off  int64             // produk nonaktif
}

// Hash kata sandi sengaja lambat, jadi akun dibuat lewat alur auth sungguhan hanya sekali per proses test.
// Env berikutnya memasukkan baris pengguna yang sama lewat SQL; ID deterministik (cabang A=1, B=2;
// owner=1, kepala=2, kasir=3, kasir2=4, kasirb=5), sehingga token yang sama tetap sah.
type seedData struct {
	hash map[string]string
	tok  map[string]string
}

var (
	seedOnce sync.Once
	seed     seedData
	staff    = []auth.NewUser{
		{Username: "owner", Name: "Owner", Role: auth.RoleOwner, Password: "owner-pass-1"},
		{Username: "kepala", Name: "Kepala", Role: auth.RoleKepalaToko, Password: "kepala-pass-1", BranchID: 1},
		{Username: "kasir", Name: "Kasir", Role: auth.RoleKasir, Password: "kasir-pass-1", BranchID: 1},
		{Username: "kasir2", Name: "Kasir Dua", Role: auth.RoleKasir, Password: "kasir-pass-2", BranchID: 1},
		{Username: "kasirb", Name: "Kasir B", Role: auth.RoleKasir, Password: "kasir-pass-3", BranchID: 2},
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
	shift.NewHandler(shift.NewService(shift.NewStore(conn)), authH).Register(e.mux)

	e.insert(`INSERT INTO cabang (kode, nama) VALUES ('A', 'Toko Utama')`)
	e.insert(`INSERT INTO cabang (kode, nama) VALUES ('B', 'Cabang B')`)
	e.reg = e.insert(`INSERT INTO mesin_kasir (cabang_id, kode, nama) VALUES (1, 'K1', 'Kasir 1')`)
	e.reg2 = e.insert(`INSERT INTO mesin_kasir (cabang_id, kode, nama) VALUES (1, 'K2', 'Kasir 2')`)
	e.regB = e.insert(`INSERT INTO mesin_kasir (cabang_id, kode, nama) VALUES (2, 'K1', 'Kasir B1')`)
	e.kopi = e.insert(`INSERT INTO produk (sku, nama, harga_beli, harga_jual) VALUES ('KOPI', 'Kopi', 9000, 15000)`)
	e.teh = e.insert(`INSERT INTO produk (sku, nama, harga_beli, harga_jual) VALUES ('TEH', 'Teh', 2000, 5000)`)
	e.off = e.insert(`INSERT INTO produk (sku, nama, harga_jual, aktif) VALUES ('OFF', 'Nonaktif', 1000, 0)`)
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

func (e *env) openShift(user string, register int64) shift.Shift {
	e.t.Helper()
	rec := e.as(user, "POST", "/api/shifts", map[string]any{"register_id": register, "opening_cash": 100000})
	e.want(rec, http.StatusCreated)
	return decodeAs[shift.Shift](e.t, rec)
}

type m = map[string]any

func items(pairs ...int64) []m {
	var out []m
	for i := 0; i < len(pairs); i += 2 {
		out = append(out, m{"product_id": pairs[i], "quantity": pairs[i+1]})
	}
	return out
}

func cash(n int64) m             { return m{"method": "tunai", "amount": n} }
func qris(n int64, ref string) m { return m{"method": "qris", "amount": n, "reference": ref} }

func (e *env) stock(branch, product int64) int64 {
	e.t.Helper()
	var n sql.NullInt64
	if err := e.conn.QueryRow(`SELECT jumlah FROM stok WHERE cabang_id = ? AND produk_id = ?`, branch, product).Scan(&n); err != nil && err != sql.ErrNoRows {
		e.t.Fatal(err)
	}
	return n.Int64
}

func TestHakAkses(t *testing.T) {
	e := newEnv(t)
	e.openShift("kasir", e.reg)
	calls := []struct{ method, path string }{
		{"POST", "/api/sales"}, {"POST", "/api/sales/hold"}, {"GET", "/api/sales/held"},
		{"POST", "/api/sales/1/pay"}, {"GET", "/api/sales/1"}, {"GET", "/api/sales"},
	}
	for _, c := range calls {
		if rec := e.do(c.method, c.path, "", "{}"); rec.Code != http.StatusUnauthorized {
			t.Errorf("%s %s tanpa token: %d", c.method, c.path, rec.Code)
		}
	}
	// Kepala Toko dan Owner tidak boleh menjual, menahan, atau melunasi; riwayat boleh dibuka.
	for _, u := range []string{"kepala", "owner"} {
		for _, c := range calls[:4] {
			if rec := e.as(u, c.method, c.path, "{}"); rec.Code != http.StatusForbidden {
				t.Errorf("%s %s oleh %s: %d, diharapkan 403", c.method, c.path, u, rec.Code)
			}
		}
		e.want(e.as(u, "GET", "/api/sales", nil), http.StatusOK)
	}
}

func TestJualTunaiDenganKembalian(t *testing.T) {
	e := newEnv(t)
	sh := e.openShift("kasir", e.reg)
	rec := e.as("kasir", "POST", "/api/sales", m{"items": items(e.kopi, 2, e.teh, 1), "payments": []m{cash(50000)}})
	e.want(rec, http.StatusCreated)
	if strings.Contains(rec.Body.String(), "harga_beli") || strings.Contains(rec.Body.String(), "cost") {
		t.Fatalf("harga beli bocor ke klien: %s", rec.Body)
	}
	sl := decodeAs[Sale](t, rec)
	if sl.Status != StatusCompleted || sl.Subtotal != 35000 || sl.Total != 35000 || sl.Discount != 0 {
		t.Fatalf("total salah: %+v", sl)
	}
	if sl.Change == nil || *sl.Change != 15000 {
		t.Fatalf("kembalian: %v", sl.Change)
	}
	if sl.Number != "TRX-1-"+leftPad(sl.ID) || sl.BranchID != 1 || sl.ShiftID != sh.ID || sl.CashierID != 3 {
		t.Fatalf("header salah: %+v", sl)
	}
	if len(sl.Items) != 2 || len(sl.Payments) != 1 || sl.Payments[0].Amount != 35000 {
		t.Fatalf("item/pembayaran: %+v", sl)
	}
	if got := e.stock(1, e.kopi); got != -2 {
		t.Errorf("stok kopi %d, diharapkan -2", got)
	}
	if got := e.stock(1, e.teh); got != -1 {
		t.Errorf("stok teh %d, diharapkan -1", got)
	}
	if n := e.count(`SELECT COUNT(*) FROM mutasi_stok WHERE jenis = 'penjualan' AND referensi = ? AND jumlah < 0 AND pengguna_id = 3`, sl.Number); n != 2 {
		t.Errorf("mutasi stok: %d", n)
	}
	// HPP tersalin ke baris transaksi.
	if n := e.count(`SELECT harga_beli FROM transaksi_item WHERE produk_id = ?`, e.kopi); n != 9000 {
		t.Errorf("harga beli tersalin: %d", n)
	}
	// Kas laci yang diharapkan = kas awal + tunai bersih (tanpa kembalian).
	cur := decodeAs[shift.Shift](t, e.as("kasir", "GET", "/api/shifts/current", nil))
	if cur.ExpectedCash != 100000+35000 {
		t.Errorf("expected_cash %d", cur.ExpectedCash)
	}
}

func leftPad(id int64) string {
	s := id64(id)
	return strings.Repeat("0", 6-len(s)) + s
}

func TestJualCampuranTunaiDanQRIS(t *testing.T) {
	e := newEnv(t)
	e.openShift("kasir", e.reg)
	rec := e.as("kasir", "POST", "/api/sales", m{"items": items(e.kopi, 2), "payments": []m{cash(10000), qris(25000, " EDC-77 ")}})
	e.want(rec, http.StatusCreated)
	sl := decodeAs[Sale](t, rec)
	if sl.Total != 30000 || *sl.Change != 5000 || len(sl.Payments) != 2 {
		t.Fatalf("%+v", sl)
	}
	if sl.Payments[0].Amount != 5000 || sl.Payments[1].Amount != 25000 || sl.Payments[1].Reference != "EDC-77" {
		t.Fatalf("nominal tersimpan: %+v", sl.Payments)
	}
	// QRIS pas tanpa tunai.
	e.want(e.as("kasir", "POST", "/api/sales", m{"items": items(e.teh, 1), "payments": []m{qris(5000, "X1")}}), http.StatusCreated)
	e.want(e.as("kasir", "POST", "/api/sales", m{"items": items(e.teh, 1), "payments": []m{{"method": "transfer", "amount": 5000, "reference": "BCA-1"}}}), http.StatusCreated)
}

func TestValidasiPenjualan(t *testing.T) {
	e := newEnv(t)
	e.openShift("kasir", e.reg)
	ok := items(e.kopi, 1)
	for name, body := range map[string]any{
		"tanpa item":            m{"items": []m{}, "payments": []m{cash(1000)}},
		"qty nol":               m{"items": items(e.kopi, 0), "payments": []m{cash(15000)}},
		"qty terlalu besar":     m{"items": items(e.kopi, 10001), "payments": []m{cash(1)}},
		"qty gabungan besar":    m{"items": items(e.kopi, 6000, e.kopi, 6000), "payments": []m{cash(1)}},
		"produk tak valid":      m{"items": items(0, 1), "payments": []m{cash(1)}},
		"harga dari klien":      m{"items": []m{{"product_id": e.kopi, "quantity": 1, "unit_price": 1}}, "payments": []m{cash(15000)}},
		"field asing":           m{"items": ok, "payments": []m{cash(15000)}, "discount": 5000},
		"tanpa pembayaran":      m{"items": ok},
		"tunai kurang":          m{"items": ok, "payments": []m{cash(14999)}},
		"metode tak dikenal":    m{"items": ok, "payments": []m{{"method": "kartu", "amount": 15000}}},
		"metode ganda":          m{"items": ok, "payments": []m{cash(10000), cash(5000)}},
		"qris tanpa referensi":  m{"items": ok, "payments": []m{{"method": "qris", "amount": 15000}}},
		"referensi kepanjangan": m{"items": ok, "payments": []m{qris(15000, strings.Repeat("x", 101))}},
		"nominal nol":           m{"items": ok, "payments": []m{cash(0)}},
		"non-tunai berlebih":    m{"items": ok, "payments": []m{qris(16000, "R")}},
		"tunai tak perlu":       m{"items": ok, "payments": []m{qris(15000, "R"), cash(1000)}},
		"non-tunai kurang":      m{"items": ok, "payments": []m{qris(10000, "R")}},
		"json rusak":            "{",
		"data tambahan":         `{"items":[{"product_id":1,"quantity":1}],"payments":[]} {}`,
	} {
		if rec := e.as("kasir", "POST", "/api/sales", body); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: status %d: %s", name, rec.Code, rec.Body)
		}
	}
	if n := e.count(`SELECT COUNT(*) FROM transaksi`); n != 0 {
		t.Fatalf("input tak sah meninggalkan %d transaksi", n)
	}
	if n := e.count(`SELECT COUNT(*) FROM stok`); n != 0 {
		t.Fatalf("input tak sah mengubah stok")
	}
}

func TestProdukTakTersediaMembatalkanSemua(t *testing.T) {
	e := newEnv(t)
	e.openShift("kasir", e.reg)
	for _, bad := range []int64{e.off, 9999} {
		rec := e.as("kasir", "POST", "/api/sales", m{"items": items(e.kopi, 1, bad, 1), "payments": []m{cash(100000)}})
		e.want(rec, http.StatusUnprocessableEntity)
	}
	e.want(e.as("kasir", "POST", "/api/sales/hold", m{"items": items(e.kopi, 1, e.off, 1)}), http.StatusUnprocessableEntity)
	if e.count(`SELECT COUNT(*) FROM transaksi`) != 0 || e.count(`SELECT COUNT(*) FROM transaksi_item`) != 0 ||
		e.count(`SELECT COUNT(*) FROM stok`) != 0 || e.count(`SELECT COUNT(*) FROM pembayaran`) != 0 {
		t.Fatal("rollback tidak bersih")
	}
}

func TestTanpaShiftTerbuka(t *testing.T) {
	e := newEnv(t)
	e.want(e.as("kasir", "POST", "/api/sales", m{"items": items(e.kopi, 1), "payments": []m{cash(15000)}}), http.StatusConflict)
	e.want(e.as("kasir", "POST", "/api/sales/hold", m{"items": items(e.kopi, 1)}), http.StatusConflict)
	// Setelah shift ditutup, penjualan juga ditolak.
	sh := e.openShift("kasir", e.reg)
	e.want(e.as("kasir", "POST", "/api/shifts/"+id64(sh.ID)+"/close", m{"closing_cash": 100000}), http.StatusOK)
	e.want(e.as("kasir", "POST", "/api/sales", m{"items": items(e.kopi, 1), "payments": []m{cash(15000)}}), http.StatusConflict)
	if e.count(`SELECT COUNT(*) FROM transaksi`) != 0 {
		t.Fatal("transaksi tersimpan tanpa shift")
	}
}

func TestGabungBarisProdukSama(t *testing.T) {
	e := newEnv(t)
	e.openShift("kasir", e.reg)
	rec := e.as("kasir", "POST", "/api/sales", m{"items": items(e.teh, 1, e.teh, 2), "payments": []m{cash(15000)}})
	e.want(rec, http.StatusCreated)
	sl := decodeAs[Sale](t, rec)
	if len(sl.Items) != 1 || sl.Items[0].Quantity != 3 || sl.Items[0].LineTotal != 15000 || *sl.Change != 0 {
		t.Fatalf("%+v", sl)
	}
}

func TestHoldLanjutBayarDanTutupShift(t *testing.T) {
	e := newEnv(t)
	sh := e.openShift("kasir", e.reg)
	rec := e.as("kasir", "POST", "/api/sales/hold", m{"items": items(e.kopi, 2)})
	e.want(rec, http.StatusCreated)
	held := decodeAs[Sale](t, rec)
	if held.Status != StatusHeld || held.Total != 30000 || len(held.Payments) != 0 || held.Change != nil {
		t.Fatalf("%+v", held)
	}
	if e.stock(1, e.kopi) != 0 || e.count(`SELECT COUNT(*) FROM mutasi_stok`) != 0 {
		t.Fatal("hold tidak boleh mengurangi stok")
	}
	// Harga master berubah setelah ditahan: harga saat ditahan tetap berlaku.
	e.insert(`UPDATE produk SET harga_jual = 99000 WHERE id = ?`, e.kopi)

	list := decodeAs[struct{ Items []Sale }](t, e.as("kasir", "GET", "/api/sales/held", nil))
	if len(list.Items) != 1 || list.Items[0].ID != held.ID || len(list.Items[0].Items) != 1 {
		t.Fatalf("daftar ditahan: %+v", list)
	}
	// Shift tidak bisa ditutup selama ada transaksi ditahan.
	e.want(e.as("kasir", "POST", "/api/shifts/"+id64(sh.ID)+"/close", m{"closing_cash": 100000}), http.StatusConflict)

	payPath := "/api/sales/" + id64(held.ID) + "/pay"
	e.want(e.as("kasir", "POST", payPath, m{"payments": []m{cash(29999)}}), http.StatusBadRequest)
	if e.count(`SELECT COUNT(*) FROM transaksi WHERE status = 'ditahan'`) != 1 || e.count(`SELECT COUNT(*) FROM pembayaran`) != 0 {
		t.Fatal("gagal bayar harus meninggalkan transaksi tetap ditahan")
	}
	rec = e.as("kasir", "POST", payPath, m{"payments": []m{cash(40000)}})
	e.want(rec, http.StatusOK)
	paid := decodeAs[Sale](t, rec)
	if paid.Status != StatusCompleted || paid.Number != held.Number || paid.Total != 30000 || *paid.Change != 10000 {
		t.Fatalf("%+v", paid)
	}
	if e.stock(1, e.kopi) != -2 {
		t.Errorf("stok setelah dibayar: %d", e.stock(1, e.kopi))
	}
	// Tidak bisa dibayar dua kali.
	e.want(e.as("kasir", "POST", payPath, m{"payments": []m{cash(40000)}}), http.StatusConflict)
	if e.stock(1, e.kopi) != -2 || e.count(`SELECT COUNT(*) FROM pembayaran`) != 1 {
		t.Fatal("pembayaran ganda mengubah data")
	}
	list = decodeAs[struct{ Items []Sale }](t, e.as("kasir", "GET", "/api/sales/held", nil))
	if len(list.Items) != 0 {
		t.Fatalf("masih ada yang ditahan: %+v", list)
	}
	e.want(e.as("kasir", "POST", "/api/shifts/"+id64(sh.ID)+"/close", m{"closing_cash": 130000}), http.StatusOK)
}

func TestBayarTahananOrangLainDanTakAda(t *testing.T) {
	e := newEnv(t)
	e.openShift("kasir", e.reg)
	e.openShift("kasir2", e.reg2)
	held := decodeAs[Sale](t, e.as("kasir", "POST", "/api/sales/hold", m{"items": items(e.teh, 1)}))
	pay := m{"payments": []m{cash(5000)}}
	e.want(e.as("kasir2", "POST", "/api/sales/"+id64(held.ID)+"/pay", pay), http.StatusForbidden)
	e.want(e.as("kasir", "POST", "/api/sales/9999/pay", pay), http.StatusNotFound)
	e.want(e.as("kasir", "POST", "/api/sales/abc/pay", pay), http.StatusBadRequest)
	// Daftar ditahan hanya milik sendiri.
	list := decodeAs[struct{ Items []Sale }](t, e.as("kasir2", "GET", "/api/sales/held", nil))
	if len(list.Items) != 0 {
		t.Fatalf("kasir2 melihat tahanan kasir: %+v", list)
	}
}

func TestRiwayatDanCakupanPeran(t *testing.T) {
	e := newEnv(t)
	e.openShift("kasir", e.reg)
	e.openShift("kasir2", e.reg2)
	e.openShift("kasirb", e.regB)
	sell := func(user string) Sale {
		rec := e.as(user, "POST", "/api/sales", m{"items": items(e.teh, 1), "payments": []m{cash(5000)}})
		e.want(rec, http.StatusCreated)
		return decodeAs[Sale](t, rec)
	}
	a, a2, b := sell("kasir"), sell("kasir2"), sell("kasirb")
	if b.BranchID != 2 || e.stock(2, e.teh) != -1 || e.stock(1, e.teh) != -2 {
		t.Fatalf("stok harus per cabang: %+v", b)
	}
	if b.Number == a.Number {
		t.Fatal("nomor harus unik")
	}
	path := func(s Sale) string { return "/api/sales/" + id64(s.ID) }

	e.want(e.as("kasir", "GET", path(a), nil), http.StatusOK)
	e.want(e.as("kasir", "GET", path(a2), nil), http.StatusForbidden) // kasir lain, cabang sama
	e.want(e.as("kasir", "GET", path(b), nil), http.StatusForbidden)
	e.want(e.as("kepala", "GET", path(a2), nil), http.StatusOK)
	e.want(e.as("kepala", "GET", path(b), nil), http.StatusForbidden) // cabang lain
	e.want(e.as("owner", "GET", path(b), nil), http.StatusOK)
	e.want(e.as("owner", "GET", "/api/sales/9999", nil), http.StatusNotFound)

	type page struct {
		Items []Sale
		Total int
	}
	ids := func(user, q string) page {
		rec := e.as(user, "GET", "/api/sales"+q, nil)
		e.want(rec, http.StatusOK)
		return decodeAs[page](t, rec)
	}
	if p := ids("kasir", ""); p.Total != 1 || p.Items[0].ID != a.ID {
		t.Errorf("kasir: %+v", p)
	}
	if p := ids("kepala", ""); p.Total != 2 || p.Items[0].ID != a2.ID {
		t.Errorf("kepala (terbaru dulu): %+v", p)
	}
	// Kepala Toko tidak bisa melebarkan cakupan lewat branch_id.
	if p := ids("kepala", "?branch_id=2"); p.Total != 2 {
		t.Errorf("kepala branch_id: %+v", p)
	}
	if p := ids("owner", ""); p.Total != 3 {
		t.Errorf("owner: %+v", p)
	}
	if p := ids("owner", "?branch_id=2"); p.Total != 1 || p.Items[0].ID != b.ID {
		t.Errorf("owner cabang 2: %+v", p)
	}
	if p := ids("owner", "?limit=1&offset=1"); p.Total != 3 || len(p.Items) != 1 || p.Items[0].ID != a2.ID {
		t.Errorf("paginasi: %+v", p)
	}
	if p := ids("owner", "?status=ditahan"); p.Total != 0 || p.Items == nil {
		t.Errorf("filter status: %+v", p)
	}
	for _, q := range []string{"?status=x", "?limit=0", "?limit=201", "?offset=-1", "?branch_id=abc", "?branch_id=0"} {
		e.want(e.as("owner", "GET", "/api/sales"+q, nil), http.StatusBadRequest)
	}
}

func TestSettle(t *testing.T) {
	cashP := func(n int64) Payment { return Payment{Method: MethodCash, Amount: n} }
	qrisP := func(n int64) Payment { return Payment{Method: MethodQRIS, Amount: n, Reference: "r"} }
	for _, c := range []struct {
		name   string
		total  int64
		pays   []Payment
		change int64
		stored []int64
		bad    bool
	}{
		{"pas", 100, []Payment{cashP(100)}, 0, []int64{100}, false},
		{"kembalian", 100, []Payment{cashP(150)}, 50, []int64{100}, false},
		{"campur", 100, []Payment{qrisP(60), cashP(100)}, 60, []int64{60, 40}, false},
		{"non-tunai pas", 100, []Payment{qrisP(100)}, 0, []int64{100}, false},
		{"total nol tanpa bayar", 0, nil, 0, nil, false},
		{"total nol dengan tunai", 0, []Payment{cashP(1)}, 0, nil, true},
		{"kurang", 100, []Payment{cashP(99)}, 0, nil, true},
		{"tanpa bayar", 100, nil, 0, nil, true},
		{"non-tunai lebih", 100, []Payment{qrisP(101)}, 0, nil, true},
		{"tunai berlebih setelah non-tunai pas", 100, []Payment{qrisP(100), cashP(5)}, 0, nil, true},
	} {
		stored, change, err := settle(c.total, c.pays)
		if (err != nil) != c.bad {
			t.Errorf("%s: err=%v", c.name, err)
			continue
		}
		if c.bad {
			continue
		}
		if change != c.change || len(stored) != len(c.stored) {
			t.Errorf("%s: change=%d stored=%v", c.name, change, stored)
			continue
		}
		for i, p := range stored {
			if p.Amount != c.stored[i] {
				t.Errorf("%s: nominal[%d]=%d, diharapkan %d", c.name, i, p.Amount, c.stored[i])
			}
		}
	}
}
