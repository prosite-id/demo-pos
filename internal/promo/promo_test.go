package promo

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
	kopi int64
}

// Hash kata sandi sengaja lambat, jadi akun dibuat lewat alur auth sungguhan hanya sekali per proses test.
// Env berikutnya memasukkan baris pengguna yang sama lewat SQL; ID deterministik (cabang A=1, B=2;
// owner=1, kepala=2, kasir=3, kasirb=4), sehingga token yang sama tetap sah.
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
		{Username: "kasirb", Name: "Kasir B", Role: auth.RoleKasir, Password: "kasir-pass-2", BranchID: 2},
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

func decodeAs[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatalf("json: %v: %s", err, rec.Body)
	}
	return v
}

type m = map[string]any

type page struct {
	Items []Promo `json:"items"`
	Total int     `json:"total"`
}

func path(id int64, suffix string) string { return "/api/promos/" + strconv.FormatInt(id, 10) + suffix }

// valid adalah isi pembuatan promo yang sah; override menimpa field tertentu.
func valid(override m) m {
	b := m{"name": "Promo Akhir Tahun", "type": "persen", "value": 5, "start_date": "2026-12-01", "end_date": "2026-12-31"}
	for k, v := range override {
		b[k] = v
	}
	return b
}

func (e *env) newPromo(body m) Promo {
	e.t.Helper()
	rec := e.as("owner", "POST", "/api/promos", body)
	e.want(rec, http.StatusCreated)
	return decodeAs[Promo](e.t, rec)
}

func TestHakAkses(t *testing.T) {
	e := newEnv(t)
	p := e.newPromo(valid(nil))
	calls := []struct{ method, path string }{
		{"GET", "/api/promos"}, {"POST", "/api/promos"}, {"GET", path(p.ID, "")}, {"PATCH", path(p.ID, "")},
		{"POST", path(p.ID, "/activate")}, {"POST", path(p.ID, "/deactivate")},
	}
	for _, c := range append(calls, struct{ method, path string }{"GET", "/api/promos/active"}) {
		if rec := e.do(c.method, c.path, "", "{}"); rec.Code != http.StatusUnauthorized {
			t.Errorf("%s %s tanpa token: %d", c.method, c.path, rec.Code)
		}
	}
	// Hanya Owner yang mengelola promo; Kasir dan Kepala Toko tidak.
	for _, u := range []string{"kasir", "kepala"} {
		for _, c := range calls {
			if rec := e.as(u, c.method, c.path, "{}"); rec.Code != http.StatusForbidden {
				t.Errorf("%s %s oleh %s: %d, diharapkan 403", c.method, c.path, u, rec.Code)
			}
		}
		e.want(e.as(u, "GET", "/api/promos/active", nil), http.StatusOK)
	}
	if n := e.count(`SELECT COUNT(*) FROM promo`); n != 1 {
		t.Errorf("jumlah promo %d, diharapkan 1 (tidak ada yang lolos dari 403)", n)
	}
}

func (e *env) count(q string, args ...any) int64 {
	e.t.Helper()
	var n int64
	if err := e.conn.QueryRow(q, args...).Scan(&n); err != nil {
		e.t.Fatal(err)
	}
	return n
}

func TestBuatPromo(t *testing.T) {
	e := newEnv(t)
	p := e.newPromo(valid(m{"name": "  Diskon Kopi  ", "type": "nominal", "value": 2500, "product_id": e.kopi, "branch_id": 1}))
	if p.ID == 0 || p.Name != "Diskon Kopi" || p.Type != "nominal" || p.Value != 2500 || !p.Active ||
		p.ProductID == nil || *p.ProductID != e.kopi || p.BranchID == nil || *p.BranchID != 1 ||
		p.StartDate != "2026-12-01" || p.EndDate != "2026-12-31" {
		t.Fatalf("promo: %+v", p)
	}
	semua := e.newPromo(valid(nil))
	if semua.ProductID != nil || semua.BranchID != nil {
		t.Fatalf("promo tanpa cakupan harus berlaku untuk semua: %+v", semua)
	}
	got := decodeAs[Promo](t, e.as("owner", "GET", path(p.ID, ""), nil))
	if got.ID != p.ID || got.Name != "Diskon Kopi" || got.Type != "nominal" || got.Value != 2500 {
		t.Fatalf("GET: %+v", got)
	}
	list := decodeAs[page](t, e.as("owner", "GET", "/api/promos", nil))
	if list.Total != 2 || len(list.Items) != 2 || list.Items[0].ID != semua.ID {
		t.Fatalf("daftar (terbaru dulu): %+v", list)
	}
	one := decodeAs[page](t, e.as("owner", "GET", "/api/promos?limit=1&offset=1", nil))
	if one.Total != 2 || len(one.Items) != 1 || one.Items[0].ID != p.ID {
		t.Fatalf("paging: %+v", one)
	}
}

func TestValidasiPembuatan(t *testing.T) {
	e := newEnv(t)
	bad := map[string]any{
		"nama kosong":           valid(m{"name": "   "}),
		"nama terlalu panjang":  valid(m{"name": string(bytes.Repeat([]byte("a"), 201))}),
		"nama berisi kontrol":   valid(m{"name": "a\nb"}),
		"jenis asing":           valid(m{"type": "bogo"}),
		"persen 0":              valid(m{"value": 0}),
		"persen 101":            valid(m{"value": 101}),
		"nominal negatif":       valid(m{"type": "nominal", "value": -1}),
		"nominal terlalu besar": valid(m{"type": "nominal", "value": 10_000_000_001}),
		"nilai pecahan":         `{"name":"P","type":"persen","value":2.5,"start_date":"2026-12-01","end_date":"2026-12-31"}`,
		"tanggal bukan format":  valid(m{"start_date": "01-12-2026"}),
		"tanggal tidak ada":     valid(m{"end_date": "2026-02-30"}),
		"tanggal tanpa nol":     valid(m{"start_date": "2026-1-5"}),
		"selesai sebelum mulai": valid(m{"start_date": "2026-12-31", "end_date": "2026-12-01"}),
		"tanggal kosong":        valid(m{"end_date": ""}),
		"produk tak ada":        valid(m{"product_id": 999}),
		"cabang tak ada":        valid(m{"branch_id": 999}),
		"field asing":           valid(m{"active": false}),
		"bukan JSON":            "bukan json",
		"data setelah objek":    `{"name":"P","type":"persen","value":5,"start_date":"2026-12-01","end_date":"2026-12-31"}{}`,
	}
	for name, body := range bad {
		if rec := e.as("owner", "POST", "/api/promos", body); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: %d, diharapkan 400: %s", name, rec.Code, rec.Body)
		}
	}
	if n := e.count(`SELECT COUNT(*) FROM promo`); n != 0 {
		t.Errorf("promo tidak sah tersimpan: %d", n)
	}
	// Batas yang sah: persen 100, mulai = selesai.
	e.newPromo(valid(m{"value": 100, "start_date": "2026-12-25", "end_date": "2026-12-25"}))
}

func TestUbahPromo(t *testing.T) {
	e := newEnv(t)
	p := e.newPromo(valid(m{"product_id": e.kopi, "branch_id": 2}))

	rec := e.as("owner", "PATCH", path(p.ID, ""), m{"name": "Promo Natal", "value": 10, "end_date": "2027-01-05"})
	e.want(rec, http.StatusOK)
	got := decodeAs[Promo](t, rec)
	if got.Name != "Promo Natal" || got.Value != 10 || got.EndDate != "2027-01-05" || got.StartDate != "2026-12-01" || got.Type != "persen" {
		t.Fatalf("hasil patch: %+v", got)
	}
	if got.ProductID == nil || *got.ProductID != e.kopi || got.BranchID == nil || *got.BranchID != 2 {
		t.Fatalf("cakupan berubah: %+v", got)
	}

	bad := map[string]any{
		"kosong":                m{},
		"nilai persen > 100":    m{"value": 150},
		"tanggal salah":         m{"start_date": "besok"},
		"selesai sebelum mulai": m{"end_date": "2026-11-30"},
		"jenis asing":           m{"type": "x"},
		"cakupan produk":        m{"product_id": 2},
		"cakupan cabang":        m{"branch_id": 1},
	}
	for name, body := range bad {
		if rec := e.as("owner", "PATCH", path(p.ID, ""), body); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: %d, diharapkan 400: %s", name, rec.Code, rec.Body)
		}
	}
	// Hasil gabungan patch divalidasi utuh: nominal 5000 sah, tetapi mengembalikan jenis ke persen tidak.
	e.want(e.as("owner", "PATCH", path(p.ID, ""), m{"type": "nominal", "value": 5000}), http.StatusOK)
	e.want(e.as("owner", "PATCH", path(p.ID, ""), m{"type": "persen"}), http.StatusBadRequest)
	if now := decodeAs[Promo](t, e.as("owner", "GET", path(p.ID, ""), nil)); now.Type != "nominal" || now.Value != 5000 {
		t.Fatalf("patch gagal tidak boleh mengubah data: %+v", now)
	}
	e.want(e.as("owner", "PATCH", path(999, ""), m{"name": "x"}), http.StatusNotFound)
	e.want(e.as("owner", "PATCH", "/api/promos/abc", m{"name": "x"}), http.StatusBadRequest)
}

func TestAktifkanNonaktifkan(t *testing.T) {
	e := newEnv(t)
	p := e.newPromo(valid(nil))
	e.want(e.as("owner", "POST", path(p.ID, "/deactivate"), nil), http.StatusNoContent)
	if got := decodeAs[Promo](t, e.as("owner", "GET", path(p.ID, ""), nil)); got.Active {
		t.Fatalf("masih aktif: %+v", got)
	}
	e.want(e.as("owner", "POST", path(p.ID, "/activate"), nil), http.StatusNoContent)
	if got := decodeAs[Promo](t, e.as("owner", "GET", path(p.ID, ""), nil)); !got.Active {
		t.Fatalf("tidak aktif: %+v", got)
	}
	e.want(e.as("owner", "POST", path(999, "/activate"), nil), http.StatusNotFound)
	e.want(e.as("owner", "POST", path(0, "/deactivate"), nil), http.StatusBadRequest)
}

func TestPromoBerjalan(t *testing.T) {
	e := newEnv(t)
	today := Today()
	semua := e.newPromo(valid(m{"name": "Semua", "start_date": "2000-01-01", "end_date": "2999-12-31"}))
	hariIni := e.newPromo(valid(m{"name": "Hari ini saja", "start_date": today, "end_date": today}))
	cabA := e.newPromo(valid(m{"name": "Cabang A", "branch_id": 1, "start_date": "2000-01-01", "end_date": "2999-12-31"}))
	cabB := e.newPromo(valid(m{"name": "Cabang B", "branch_id": 2, "start_date": "2000-01-01", "end_date": "2999-12-31"}))
	e.newPromo(valid(m{"name": "Kedaluwarsa", "start_date": "2000-01-01", "end_date": "2000-12-31"}))
	e.newPromo(valid(m{"name": "Belum mulai", "start_date": "2998-01-01", "end_date": "2999-01-01"}))
	mati := e.newPromo(valid(m{"name": "Dinonaktifkan", "start_date": "2000-01-01", "end_date": "2999-12-31"}))
	e.want(e.as("owner", "POST", path(mati.ID, "/deactivate"), nil), http.StatusNoContent)

	ids := func(rec *httptest.ResponseRecorder) map[int64]bool {
		e.t.Helper()
		e.want(rec, http.StatusOK)
		pg := decodeAs[page](e.t, rec)
		out := map[int64]bool{}
		for _, p := range pg.Items {
			out[p.ID] = true
		}
		if pg.Total != len(out) {
			e.t.Fatalf("total %d != item %d", pg.Total, len(out))
		}
		return out
	}
	check := func(who string, got map[int64]bool, want ...Promo) {
		t.Helper()
		if len(got) != len(want) {
			t.Fatalf("%s: %v, diharapkan %d promo", who, got, len(want))
		}
		for _, p := range want {
			if !got[p.ID] {
				t.Fatalf("%s: promo %q tidak ada di %v", who, p.Name, got)
			}
		}
	}
	// Kasir/Kepala Toko cabang A: promo semua cabang + cabang A saja; tanggal inklusif; yang mati/kedaluwarsa tidak.
	check("kasir", ids(e.as("kasir", "GET", "/api/promos/active", nil)), semua, hariIni, cabA)
	check("kepala", ids(e.as("kepala", "GET", "/api/promos/active", nil)), semua, hariIni, cabA)
	check("kasirb", ids(e.as("kasirb", "GET", "/api/promos/active", nil)), semua, hariIni, cabB)
	// Owner: semua yang berjalan, atau satu cabang lewat branch_id.
	check("owner", ids(e.as("owner", "GET", "/api/promos/active", nil)), semua, hariIni, cabA, cabB)
	check("owner cabang 2", ids(e.as("owner", "GET", "/api/promos/active?branch_id=2", nil)), semua, hariIni, cabB)
	// Kasir tidak bisa mengintip cabang lain lewat query.
	check("kasir branch_id", ids(e.as("kasir", "GET", "/api/promos/active?branch_id=2", nil)), semua, hariIni, cabA)
	for _, q := range []string{"?branch_id=x", "?branch_id=0", "?limit=0", "?limit=201", "?offset=-1"} {
		if rec := e.as("owner", "GET", "/api/promos/active"+q, nil); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: %d, diharapkan 400", q, rec.Code)
		}
	}
	// Daftar kelola Owner tetap memuat semuanya, termasuk yang mati dan kedaluwarsa.
	if pg := decodeAs[page](t, e.as("owner", "GET", "/api/promos", nil)); pg.Total != 7 {
		t.Errorf("daftar kelola: %d", pg.Total)
	}
}

func TestLineDiscount(t *testing.T) {
	cases := []struct {
		name                 string
		kind                 string
		value, price, qty, w int64
	}{
		{"persen bulat", TypePercent, 10, 15000, 2, 3000},
		{"persen dibulatkan ke atas", TypePercent, 5, 10010, 1, 501},  // 500,5
		{"persen dibulatkan ke bawah", TypePercent, 5, 10009, 1, 500}, // 500,45
		{"persen 100", TypePercent, 100, 7000, 3, 21000},
		{"nominal per satuan", TypeNominal, 2500, 15000, 2, 5000},
		{"nominal dibatasi harga satuan", TypeNominal, 9000, 5000, 3, 15000},
		{"harga nol", TypeNominal, 1000, 0, 5, 0},
		{"jenis asing", "bogo", 10, 1000, 1, 0},
		{"nilai baris di luar batas", TypePercent, 100, 1_000_000_000_000_000, 2, 0},
	}
	for _, c := range cases {
		if got := LineDiscount(c.kind, c.value, c.price, c.qty); got != c.w {
			t.Errorf("%s: %d, diharapkan %d", c.name, got, c.w)
		}
	}
}
