package shift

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
	t     *testing.T
	conn  *sql.DB
	mux   *http.ServeMux
	tok   map[string]string // username -> token akses
	regA  int64             // mesin di cabang 1
	regA2 int64             // mesin kedua di cabang 1
	regB  int64             // mesin di cabang 2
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

	e.insert(`INSERT INTO cabang (kode, nama) VALUES ('A', 'Toko Utama')`)
	e.insert(`INSERT INTO cabang (kode, nama) VALUES ('B', 'Cabang B')`)
	e.regA = e.insert(`INSERT INTO mesin_kasir (cabang_id, kode, nama) VALUES (1, 'K1', 'Kasir 1')`)
	e.regA2 = e.insert(`INSERT INTO mesin_kasir (cabang_id, kode, nama) VALUES (1, 'K2', 'Kasir 2')`)
	e.regB = e.insert(`INSERT INTO mesin_kasir (cabang_id, kode, nama) VALUES (2, 'K1', 'Kasir B1')`)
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

func id64(id int64) string { return strconv.FormatInt(id, 10) }

// openShift membuka shift untuk user pada mesin dengan kas awal 100000 dan mengembalikan id-nya.
func (e *env) openShift(user string, register int64) Shift {
	e.t.Helper()
	rec := e.as(user, "POST", "/api/shifts", map[string]any{"register_id": register, "opening_cash": 100000})
	e.want(rec, http.StatusCreated)
	return decodeAs[Shift](e.t, rec)
}

func TestHakAkses(t *testing.T) {
	e := newEnv(t)
	sh := e.openShift("kasir", e.regA)
	closePath := "/api/shifts/" + id64(sh.ID) + "/close"
	for _, c := range []struct{ method, path string }{
		{"POST", "/api/shifts"}, {"GET", "/api/shifts/current"}, {"POST", closePath}, {"GET", "/api/shifts/" + id64(sh.ID)},
	} {
		if rec := e.do(c.method, c.path, "", "{}"); rec.Code != http.StatusUnauthorized {
			t.Errorf("%s %s tanpa token: %d", c.method, c.path, rec.Code)
		}
	}
	// Hanya Kasir yang boleh buka/tutup shift.
	for _, u := range []string{"kepala", "owner"} {
		for _, c := range []struct{ method, path string }{{"POST", "/api/shifts"}, {"GET", "/api/shifts/current"}, {"POST", closePath}} {
			if rec := e.as(u, c.method, c.path, "{}"); rec.Code != http.StatusForbidden {
				t.Errorf("%s %s oleh %s: %d, diharapkan 403", c.method, c.path, u, rec.Code)
			}
		}
	}
}

func TestBukaShift(t *testing.T) {
	e := newEnv(t)
	sh := e.openShift("kasir", e.regA)
	if sh.BranchID != 1 || sh.CashierID != 3 || sh.RegisterID == nil || *sh.RegisterID != e.regA ||
		sh.OpeningCash != 100000 || sh.ExpectedCash != 100000 || sh.ClosedAt != nil || sh.ClosingCash != nil || sh.Difference != nil {
		t.Fatalf("shift baru tidak sesuai: %+v", sh)
	}
	cur := e.as("kasir", "GET", "/api/shifts/current", nil)
	e.want(cur, http.StatusOK)
	if got := decodeAs[Shift](t, cur); got.ID != sh.ID {
		t.Errorf("current: id %d, diharapkan %d", got.ID, sh.ID)
	}
	e.want(e.as("kasir2", "GET", "/api/shifts/current", nil), http.StatusNotFound)

	// Kas awal 0 sah.
	e.want(e.as("kasir2", "POST", "/api/shifts", map[string]any{"register_id": e.regA2, "opening_cash": 0}), http.StatusCreated)
}

func TestBukaShiftDitolak(t *testing.T) {
	e := newEnv(t)
	e.openShift("kasir", e.regA)
	open := func(user string, body any) int { return e.as(user, "POST", "/api/shifts", body).Code }

	for name, body := range map[string]any{
		"tanpa isi":              "",
		"bukan json":             "{",
		"tanpa mesin":            map[string]any{"opening_cash": 0},
		"mesin nol":              map[string]any{"register_id": 0, "opening_cash": 0},
		"tanpa kas awal":         map[string]any{"register_id": e.regA2},
		"kas awal negatif":       map[string]any{"register_id": e.regA2, "opening_cash": -1},
		"kas awal terlalu besar": map[string]any{"register_id": e.regA2, "opening_cash": maxCash + 1},
		"kas awal pecahan":       `{"register_id":` + id64(e.regA2) + `,"opening_cash":1.5}`,
		"field asing":            `{"register_id":` + id64(e.regA2) + `,"opening_cash":0,"x":1}`,
	} {
		if code := open("kasir2", body); code != http.StatusBadRequest {
			t.Errorf("%s: %d, diharapkan 400", name, code)
		}
	}
	// Kasir yang sama tidak boleh punya dua shift terbuka.
	if code := open("kasir", map[string]any{"register_id": e.regA2, "opening_cash": 0}); code != http.StatusConflict {
		t.Errorf("shift ganda satu kasir: %d, diharapkan 409", code)
	}
	// Mesin yang sedang dipakai tidak boleh dipakai kasir lain.
	if code := open("kasir2", map[string]any{"register_id": e.regA, "opening_cash": 0}); code != http.StatusConflict {
		t.Errorf("mesin sedang dipakai: %d, diharapkan 409", code)
	}
	// Mesin tidak ada atau milik cabang lain: 404 yang sama.
	for _, reg := range []int64{9999, e.regB} {
		if code := open("kasir2", map[string]any{"register_id": reg, "opening_cash": 0}); code != http.StatusNotFound {
			t.Errorf("mesin %d: %d, diharapkan 404", reg, code)
		}
	}
	// Mesin nonaktif dan cabang nonaktif.
	e.insert(`UPDATE mesin_kasir SET aktif = 0 WHERE id = ?`, e.regA2)
	if code := open("kasir2", map[string]any{"register_id": e.regA2, "opening_cash": 0}); code != http.StatusConflict {
		t.Errorf("mesin nonaktif: %d, diharapkan 409", code)
	}
	e.insert(`UPDATE cabang SET aktif = 0 WHERE id = 2`)
	if code := open("kasirb", map[string]any{"register_id": e.regB, "opening_cash": 0}); code != http.StatusConflict {
		t.Errorf("cabang nonaktif: %d, diharapkan 409", code)
	}
}

func TestMesinTerbukaLagiSetelahTutup(t *testing.T) {
	e := newEnv(t)
	sh := e.openShift("kasir", e.regA)
	e.want(e.as("kasir", "POST", "/api/shifts/"+id64(sh.ID)+"/close", map[string]any{"closing_cash": 100000}), http.StatusOK)
	e.want(e.as("kasir", "GET", "/api/shifts/current", nil), http.StatusNotFound)
	// Kasir lain boleh memakai mesin yang sama, dan kasir yang sama boleh buka shift baru.
	e.openShift("kasir2", e.regA)
	e.want(e.as("kasir", "POST", "/api/shifts", map[string]any{"register_id": e.regA2, "opening_cash": 0}), http.StatusCreated)
}

// jual mencatat transaksi dengan satu pembayaran pada shift (kasir 3, cabang 1).
func (e *env) jual(shiftID int64, nomor, status, metode string, nominal int64) {
	e.t.Helper()
	tid := e.insert(`INSERT INTO transaksi (nomor, cabang_id, shift_id, kasir_id, status, subtotal, total) VALUES (?, 1, ?, 3, ?, ?, ?)`,
		nomor, shiftID, status, nominal, nominal)
	if status != "ditahan" {
		e.insert(`INSERT INTO pembayaran (transaksi_id, metode, nominal) VALUES (?, ?, ?)`, tid, metode, nominal)
	}
}

func TestTutupShiftHitungSelisih(t *testing.T) {
	e := newEnv(t)
	sh := e.openShift("kasir", e.regA)
	e.jual(sh.ID, "T1", "selesai", "tunai", 50000)
	e.jual(sh.ID, "T2", "selesai", "tunai", 25000)
	e.jual(sh.ID, "T3", "selesai", "qris", 70000) // bukan tunai
	e.jual(sh.ID, "T4", "void", "tunai", 99000)   // dibatalkan
	path := "/api/shifts/" + id64(sh.ID)

	// Kas diharapkan tampil sebelum ditutup.
	cur := decodeAs[Shift](t, e.as("kasir", "GET", "/api/shifts/current", nil))
	if cur.ExpectedCash != 175000 {
		t.Errorf("expected_cash saat berjalan %d, diharapkan 175000", cur.ExpectedCash)
	}

	rec := e.as("kasir", "POST", path+"/close", map[string]any{"closing_cash": 170000})
	e.want(rec, http.StatusOK)
	got := decodeAs[Shift](t, rec)
	if got.ClosedAt == nil || got.ClosingCash == nil || *got.ClosingCash != 170000 ||
		got.ExpectedCash != 175000 || got.Difference == nil || *got.Difference != -5000 {
		t.Fatalf("hasil tutup tidak sesuai: %+v", got)
	}
	// Data tersimpan.
	e.want(e.as("kasir", "GET", path, nil), http.StatusOK)
	// Tutup ulang ditolak dan tidak mengubah kas akhir.
	e.want(e.as("kasir", "POST", path+"/close", map[string]any{"closing_cash": 1}), http.StatusConflict)
	var akhir int64
	if err := e.conn.QueryRow(`SELECT kas_akhir FROM shift WHERE id = ?`, sh.ID).Scan(&akhir); err != nil || akhir != 170000 {
		t.Errorf("kas_akhir %d (err %v), diharapkan 170000", akhir, err)
	}
}

func TestTutupShiftDitolak(t *testing.T) {
	e := newEnv(t)
	sh := e.openShift("kasir", e.regA)
	path := "/api/shifts/" + id64(sh.ID) + "/close"

	for name, body := range map[string]any{
		"tanpa kas akhir": "{}", "negatif": map[string]any{"closing_cash": -1},
		"terlalu besar": map[string]any{"closing_cash": maxCash + 1}, "field asing": `{"closing_cash":0,"x":1}`,
	} {
		if rec := e.as("kasir", "POST", path, body); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: %d, diharapkan 400", name, rec.Code)
		}
	}
	e.want(e.as("kasir", "POST", "/api/shifts/abc/close", map[string]any{"closing_cash": 0}), http.StatusBadRequest)
	e.want(e.as("kasir", "POST", "/api/shifts/9999/close", map[string]any{"closing_cash": 0}), http.StatusNotFound)
	// Kasir lain (bahkan satu cabang) tidak boleh menutup shift orang.
	e.want(e.as("kasir2", "POST", path, map[string]any{"closing_cash": 0}), http.StatusForbidden)
	e.want(e.as("kasirb", "POST", path, map[string]any{"closing_cash": 0}), http.StatusForbidden)

	// Transaksi ditahan menghalangi penutupan sampai selesai/dibatalkan.
	e.jual(sh.ID, "T1", "ditahan", "tunai", 10000)
	e.want(e.as("kasir", "POST", path, map[string]any{"closing_cash": 100000}), http.StatusConflict)
	e.insert(`UPDATE transaksi SET status = 'void' WHERE nomor = 'T1'`)
	e.want(e.as("kasir", "POST", path, map[string]any{"closing_cash": 100000}), http.StatusOK)
}

func TestLihatShift(t *testing.T) {
	e := newEnv(t)
	sh := e.openShift("kasir", e.regA)
	path := "/api/shifts/" + id64(sh.ID)
	for user, want := range map[string]int{
		"kasir": http.StatusOK, "kepala": http.StatusOK, "owner": http.StatusOK,
		"kasir2": http.StatusForbidden, "kasirb": http.StatusForbidden,
	} {
		if rec := e.as(user, "GET", path, nil); rec.Code != want {
			t.Errorf("GET shift oleh %s: %d, diharapkan %d", user, rec.Code, want)
		}
	}
	e.want(e.as("owner", "GET", "/api/shifts/9999", nil), http.StatusNotFound)
	e.want(e.as("owner", "GET", "/api/shifts/0", nil), http.StatusBadRequest)

	// Kepala Toko cabang lain tidak boleh melihat.
	e.insert(`UPDATE pengguna SET cabang_id = 2 WHERE username = 'kepala'`)
	e.want(e.as("kepala", "GET", path, nil), http.StatusForbidden)
}
