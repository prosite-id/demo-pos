package branch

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

// Hash kata sandi sengaja lambat (600k iterasi), jadi akun dibuat lewat alur auth sungguhan hanya sekali
// per proses test. Env berikutnya memasukkan baris pengguna yang sama lewat SQL; ID-nya deterministik di
// basis data baru (cabang A=1, B=2; owner=1, kepala=2, kasir=3), sehingga token yang sama tetap sah.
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

func path(id int64, suffix string) string { return strconv.FormatInt(id, 10) + suffix }

func decodeAs[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatalf("json: %v: %s", err, rec.Body)
	}
	return v
}

func TestHakAkses(t *testing.T) {
	e := newEnv(t)
	writes := []struct{ method, path string }{
		{"POST", "/api/branches"},
		{"PATCH", "/api/branches/" + path(e.cabA, "")},
		{"POST", "/api/branches/" + path(e.cabA, "/activate")},
		{"POST", "/api/branches/" + path(e.cabA, "/deactivate")},
		{"POST", "/api/branches/" + path(e.cabA, "/registers")},
		{"PATCH", "/api/registers/1"},
		{"POST", "/api/registers/1/activate"},
		{"POST", "/api/registers/1/deactivate"},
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
	for _, p := range []string{"/api/branches", "/api/branches/1", "/api/branches/1/registers", "/api/registers/1"} {
		if rec := e.do("GET", p, "", nil); rec.Code != http.StatusUnauthorized {
			t.Errorf("GET %s tanpa token: %d", p, rec.Code)
		}
	}
}

func TestBacaDibatasiCabang(t *testing.T) {
	e := newEnv(t)
	regB := e.insert(`INSERT INTO mesin_kasir (cabang_id, kode, nama) VALUES (?, 'K1', 'Kasir 1')`, e.cabB)

	list := decodeAs[[]Branch](t, e.as("owner", "GET", "/api/branches", nil))
	if len(list) != 2 {
		t.Fatalf("owner harus melihat semua cabang: %+v", list)
	}
	for _, u := range []string{"kasir", "kepala"} {
		rec := e.as(u, "GET", "/api/branches", nil)
		e.want(rec, 200)
		if l := decodeAs[[]Branch](t, rec); len(l) != 1 || l[0].ID != e.cabA {
			t.Fatalf("%s hanya boleh melihat cabangnya: %+v", u, l)
		}
		e.want(e.as(u, "GET", "/api/branches/"+path(e.cabA, ""), nil), 200)
		e.want(e.as(u, "GET", "/api/branches/"+path(e.cabB, ""), nil), 403)
		e.want(e.as(u, "GET", "/api/branches/"+path(e.cabB, "/registers"), nil), 403)
		e.want(e.as(u, "GET", "/api/registers/"+path(regB, ""), nil), 403)
	}
	e.want(e.as("owner", "GET", "/api/registers/"+path(regB, ""), nil), 200)
	e.want(e.as("owner", "GET", "/api/branches/999", nil), 404)
	e.want(e.as("owner", "GET", "/api/branches/999/registers", nil), 404)
	e.want(e.as("owner", "GET", "/api/registers/999", nil), 404)
	e.want(e.as("owner", "GET", "/api/branches/abc", nil), 400)
	e.want(e.as("owner", "GET", "/api/branches/0", nil), 400)
}

func TestKelolaCabang(t *testing.T) {
	e := newEnv(t)
	rec := e.as("owner", "POST", "/api/branches", map[string]string{"code": " cb3 ", "name": " Cabang Tiga ", "address": " Jl. Baru 1 "})
	e.want(rec, 201)
	b := decodeAs[Branch](t, rec)
	if b.Code != "CB3" || b.Name != "Cabang Tiga" || b.Address != "Jl. Baru 1" || !b.Active || b.ID == 0 {
		t.Fatalf("cabang salah: %+v", b)
	}

	// Kode ganda (tak peka huruf besar/kecil) -> 409.
	e.want(e.as("owner", "POST", "/api/branches", map[string]string{"code": "cb3", "name": "Lain"}), 409)

	bad := []any{
		map[string]string{"code": "", "name": "X"},
		map[string]string{"code": "pakai spasi", "name": "X"},
		map[string]string{"code": strings.Repeat("A", 21), "name": "X"},
		map[string]string{"code": "OK", "name": "  "},
		map[string]string{"code": "OK", "name": strings.Repeat("n", 201)},
		map[string]string{"code": "OK", "name": "a\x00b"},
		map[string]string{"code": "OK", "name": "X", "address": strings.Repeat("a", 501)},
		map[string]any{"code": "OK", "name": "X", "active": false}, // field asing
		`{"code":"OK","name":"X"} {}`,
		`bukan json`,
	}
	for i, body := range bad {
		if rec := e.as("owner", "POST", "/api/branches", body); rec.Code != 400 {
			t.Errorf("input buruk #%d: %d %s", i, rec.Code, rec.Body)
		}
	}

	rec = e.as("owner", "PATCH", "/api/branches/"+path(b.ID, ""), map[string]string{"name": "Cabang Tiga Baru"})
	e.want(rec, 200)
	if got := decodeAs[Branch](t, rec); got.Name != "Cabang Tiga Baru" || got.Address != "Jl. Baru 1" || got.Code != "CB3" {
		t.Fatalf("patch parsial salah: %+v", got)
	}
	rec = e.as("owner", "PATCH", "/api/branches/"+path(b.ID, ""), map[string]string{"address": ""})
	e.want(rec, 200)
	if got := decodeAs[Branch](t, rec); got.Address != "" || got.Name != "Cabang Tiga Baru" {
		t.Fatalf("alamat harus bisa dikosongkan: %+v", got)
	}
	e.want(e.as("owner", "PATCH", "/api/branches/"+path(b.ID, ""), "{}"), 400)
	e.want(e.as("owner", "PATCH", "/api/branches/"+path(b.ID, ""), map[string]string{"code": "ZZ"}), 400) // kode tak bisa diganti
	e.want(e.as("owner", "PATCH", "/api/branches/999", map[string]string{"name": "X"}), 404)
}

func TestNonaktifkanCabang(t *testing.T) {
	e := newEnv(t)
	var kasir int64
	if err := e.conn.QueryRow(`SELECT id FROM pengguna WHERE username = 'kasir'`).Scan(&kasir); err != nil {
		t.Fatal(err)
	}

	// Shift terbuka menahan penonaktifan cabang A.
	shift := e.insert(`INSERT INTO shift (cabang_id, kasir_id) VALUES (?, ?)`, e.cabA, kasir)
	e.want(e.as("owner", "POST", "/api/branches/"+path(e.cabA, "/deactivate"), nil), 409)
	e.insert(`UPDATE shift SET ditutup_pada = '2026-01-01T00:00:00Z' WHERE id = ?`, shift)

	e.want(e.as("owner", "POST", "/api/branches/"+path(e.cabA, "/deactivate"), nil), 204)
	e.want(e.as("owner", "POST", "/api/branches/"+path(e.cabA, "/deactivate"), nil), 204) // idempoten

	// Cabang aktif terakhir tidak boleh dinonaktifkan.
	e.want(e.as("owner", "POST", "/api/branches/"+path(e.cabB, "/deactivate"), nil), 409)
	if b := decodeAs[Branch](t, e.as("owner", "GET", "/api/branches/"+path(e.cabB, ""), nil)); !b.Active {
		t.Fatal("cabang terakhir harus tetap aktif")
	}

	e.want(e.as("owner", "POST", "/api/branches/"+path(e.cabA, "/activate"), nil), 204)
	if b := decodeAs[Branch](t, e.as("owner", "GET", "/api/branches/"+path(e.cabA, ""), nil)); !b.Active {
		t.Fatal("cabang harus aktif kembali")
	}
	e.want(e.as("owner", "POST", "/api/branches/999/deactivate", nil), 404)
	e.want(e.as("owner", "POST", "/api/branches/999/activate", nil), 404)
}

func TestKelolaMesinKasir(t *testing.T) {
	e := newEnv(t)
	base := "/api/branches/" + path(e.cabA, "/registers")

	rec := e.as("owner", "POST", base, map[string]string{"code": "pos-1", "name": " Kasir Depan "})
	e.want(rec, 201)
	r1 := decodeAs[Register](t, rec)
	if r1.Code != "POS-1" || r1.Name != "Kasir Depan" || r1.BranchID != e.cabA || !r1.Active {
		t.Fatalf("mesin salah: %+v", r1)
	}
	e.want(e.as("owner", "POST", base, map[string]string{"code": "POS-1", "name": "Dobel"}), 409)
	// Kode yang sama boleh di cabang lain.
	e.want(e.as("owner", "POST", "/api/branches/"+path(e.cabB, "/registers"), map[string]string{"code": "POS-1", "name": "B"}), 201)
	e.want(e.as("owner", "POST", base, map[string]string{"code": "POS-2", "name": "Belakang"}), 201)

	for i, body := range []any{
		map[string]string{"code": "", "name": "X"},
		map[string]string{"code": "a b", "name": "X"},
		map[string]string{"code": "OK", "name": ""},
		map[string]any{"code": "OK", "name": "X", "branch_id": 2},
	} {
		if rec := e.as("owner", "POST", base, body); rec.Code != 400 {
			t.Errorf("input buruk #%d: %d %s", i, rec.Code, rec.Body)
		}
	}
	e.want(e.as("owner", "POST", "/api/branches/999/registers", map[string]string{"code": "X", "name": "X"}), 404)

	// Kasir/kepala toko cabang itu boleh melihat daftar mesin.
	for _, u := range []string{"kasir", "kepala"} {
		rec := e.as(u, "GET", base, nil)
		e.want(rec, 200)
		if l := decodeAs[[]Register](t, rec); len(l) != 2 || l[0].Code != "POS-1" || l[1].Code != "POS-2" {
			t.Fatalf("daftar mesin salah untuk %s: %+v", u, l)
		}
	}

	regPath := "/api/registers/" + path(r1.ID, "")
	rec = e.as("owner", "PATCH", regPath, map[string]string{"name": "Kasir Utama"})
	e.want(rec, 200)
	if got := decodeAs[Register](t, rec); got.Name != "Kasir Utama" || got.Code != "POS-1" {
		t.Fatalf("patch mesin salah: %+v", got)
	}
	e.want(e.as("owner", "PATCH", regPath, "{}"), 400)
	e.want(e.as("owner", "PATCH", regPath, map[string]string{"code": "Z"}), 400)
	e.want(e.as("owner", "PATCH", "/api/registers/999", map[string]string{"name": "X"}), 404)

	e.want(e.as("owner", "POST", regPath+"/deactivate", nil), 204)
	if got := decodeAs[Register](t, e.as("owner", "GET", regPath, nil)); got.Active {
		t.Fatal("mesin harus nonaktif")
	}
	e.want(e.as("owner", "POST", regPath+"/activate", nil), 204)
	e.want(e.as("owner", "POST", "/api/registers/999/activate", nil), 404)
	e.want(e.as("owner", "POST", "/api/registers/999/deactivate", nil), 404)
}

func TestMesinDiCabangNonaktif(t *testing.T) {
	e := newEnv(t)
	reg := e.insert(`INSERT INTO mesin_kasir (cabang_id, kode, nama) VALUES (?, 'K1', 'Kasir 1')`, e.cabB)
	e.want(e.as("owner", "POST", "/api/branches/"+path(e.cabB, "/deactivate"), nil), 204)

	e.want(e.as("owner", "POST", "/api/branches/"+path(e.cabB, "/registers"), map[string]string{"code": "K2", "name": "Baru"}), 409)
	e.want(e.as("owner", "POST", "/api/registers/"+path(reg, "/deactivate"), nil), 204)
	e.want(e.as("owner", "POST", "/api/registers/"+path(reg, "/activate"), nil), 409)

	e.want(e.as("owner", "POST", "/api/branches/"+path(e.cabB, "/activate"), nil), 204)
	e.want(e.as("owner", "POST", "/api/registers/"+path(reg, "/activate"), nil), 204)
}
