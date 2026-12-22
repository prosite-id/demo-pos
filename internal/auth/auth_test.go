package auth

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"app/db"
)

const testSecret = "0123456789abcdef0123456789abcdef"

func init() { pbkdf2Iterations = 1000 }

type env struct {
	t    *testing.T
	conn *sql.DB
	svc  *Service
	mux  *http.ServeMux
	now  time.Time
	ip   string
	cabA int64 // cabang utama
	cabB int64
	trxA int64 // transaksi selesai di cabang A
	trxB int64 // transaksi selesai di cabang B
	hold int64 // transaksi ditahan di cabang A
}

func newEnv(t *testing.T) *env {
	t.Helper()
	conn, err := db.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	if err := db.Migrate(conn); err != nil {
		t.Fatal(err)
	}
	svc, err := NewService(NewStore(conn), testSecret)
	if err != nil {
		t.Fatal(err)
	}
	e := &env{t: t, conn: conn, svc: svc, mux: http.NewServeMux(), ip: "192.0.2.1",
		now: time.Date(2026, 1, 1, 8, 0, 0, 0, time.UTC)}
	svc.now = func() time.Time { return e.now }
	NewHandler(svc).Register(e.mux)

	e.cabA = e.insert(`INSERT INTO cabang (kode, nama) VALUES ('A', 'Toko Utama')`)
	e.cabB = e.insert(`INSERT INTO cabang (kode, nama) VALUES ('B', 'Cabang B')`)
	for _, u := range []NewUser{
		{Username: "owner", Name: "Owner", Role: RoleOwner, Password: "owner-pass-1"},
		{Username: "kepala", Name: "Kepala", Role: RoleKepalaToko, Password: "kepala-pass-1", PIN: "123456", BranchID: e.cabA},
		{Username: "kepalab", Name: "Kepala B", Role: RoleKepalaToko, Password: "kepalab-pass-1", PIN: "654321", BranchID: e.cabB},
		{Username: "kasir", Name: "Kasir", Role: RoleKasir, Password: "kasir-pass-1", BranchID: e.cabA},
		{Username: "kasir2", Name: "Kasir Dua", Role: RoleKasir, Password: "kasir2-pass-1", BranchID: e.cabA},
	} {
		if _, err := svc.CreateUser(u); err != nil {
			t.Fatal(err)
		}
	}
	e.trxA = e.transaksi("kasir", e.cabA, "A-1", "selesai")
	e.hold = e.transaksi("kasir", e.cabA, "A-2", "ditahan")
	e.trxB = e.transaksi("kepalab", e.cabB, "B-1", "selesai")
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

func (e *env) transaksi(username string, cabang int64, nomor, status string) int64 {
	u, _ := e.svc.store.ByUsername(username)
	shift := e.insert(`INSERT INTO shift (cabang_id, kasir_id) VALUES (?, ?)`, cabang, u.ID)
	trx := e.insert(`INSERT INTO transaksi (nomor, cabang_id, shift_id, kasir_id, status) VALUES (?, ?, ?, ?, ?)`, nomor, cabang, shift, u.ID, status)
	// Tutup shift agar kasir yang sama bisa punya shift berikutnya (indeks shift terbuka unik).
	e.insert(`UPDATE shift SET ditutup_pada = '2026-01-01T00:00:00Z' WHERE id = ?`, shift)
	return trx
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
	req.RemoteAddr = e.ip + ":4000"
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	e.mux.ServeHTTP(rec, req)
	return rec
}

func (e *env) login(username, password string) string {
	e.t.Helper()
	rec := e.do("POST", "/api/auth/login", "", map[string]string{"username": username, "password": password})
	if rec.Code != http.StatusOK {
		e.t.Fatalf("login %s: %d %s", username, rec.Code, rec.Body)
	}
	var out struct{ Token string }
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return out.Token
}

func (e *env) user(name string) User {
	u, ok := e.svc.store.ByUsername(name)
	if !ok {
		e.t.Fatalf("user %s tidak ada", name)
	}
	return u
}

func idPath(id int64, suffix string) string {
	return "/api/users/" + strconv.FormatInt(id, 10) + suffix
}

func TestRolePermissions(t *testing.T) {
	cases := []struct {
		role Role
		perm Permission
		want bool
	}{
		{RoleKasir, PermSaleCreate, true},
		{RoleKasir, PermShiftOpen, true},
		{RoleKasir, PermSaleHold, true},
		{RoleKasir, PermVoidRequest, true},
		{RoleKasir, PermVoidApprove, false},
		{RoleKasir, PermPriceManage, false},
		{RoleKasir, PermStockReceive, false},
		{RoleKepalaToko, PermStockOpname, true},
		{RoleKepalaToko, PermStockTransfer, true},
		{RoleKepalaToko, PermVoidApprove, true},
		{RoleKepalaToko, PermSaleCreate, false},
		{RoleKepalaToko, PermPriceManage, false},
		{RoleKepalaToko, PermReportView, false},
		{RoleOwner, PermDashboard, true},
		{RoleOwner, PermProductManage, true},
		{RoleOwner, PermReportView, true},
		{RoleOwner, PermStockReceive, false},
		{RoleOwner, PermSaleCreate, false},
	}
	for _, c := range cases {
		if got := c.role.Can(c.perm); got != c.want {
			t.Errorf("%s %s = %v, want %v", c.role, c.perm, got, c.want)
		}
	}
	if Role("hacker").Valid() || Role("hacker").Can(PermSaleCreate) {
		t.Error("peran tak dikenal tidak boleh sah")
	}
}

func TestPasswordHash(t *testing.T) {
	h, err := hashSecret("rahasia123")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(h, "rahasia123") || !checkSecret("rahasia123", h) || checkSecret("salah", h) {
		t.Fatal("hash/verifikasi salah")
	}
	// Vektor uji PBKDF2-HMAC-SHA256 (c=1, 32 byte pertama).
	got := pbkdf2([]byte("passwd"), []byte("salt"), 1)
	want := []byte{0x55, 0xac, 0x04, 0x6e, 0x56, 0xe3, 0x08, 0x9f, 0xec, 0x16, 0x91, 0xc2, 0x25, 0x44, 0xb6, 0x05,
		0xf9, 0x41, 0x85, 0x21, 0x6d, 0xde, 0x04, 0x65, 0xe6, 0x8b, 0x9d, 0x57, 0xc2, 0x0d, 0xac, 0xbc}
	if !bytes.Equal(got, want) {
		t.Fatalf("pbkdf2 salah: %x", got)
	}
}

func TestLoginAndMe(t *testing.T) {
	e := newEnv(t)
	for _, c := range []map[string]string{
		{"username": "Kasir", "password": "salah"},
		{"username": "tidakada", "password": "x"},
		{"username": strings.Repeat("a", 5000), "password": "x"},
		{"username": "kasir", "password": strings.Repeat("a", 5000)},
	} {
		if rec := e.do("POST", "/api/auth/login", "", c); rec.Code != http.StatusUnauthorized {
			t.Fatalf("login gagal harus 401: %d", rec.Code)
		}
	}
	tok := e.login("KASIR", "kasir-pass-1")
	rec := e.do("GET", "/api/auth/me", tok, nil)
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "hash") {
		t.Fatalf("me: %d %s", rec.Code, rec.Body)
	}
	if !strings.Contains(rec.Body.String(), `"sale.create"`) || strings.Contains(rec.Body.String(), `"price.manage"`) {
		t.Fatalf("permissions kasir salah: %s", rec.Body)
	}
}

func TestRequestBodyStrict(t *testing.T) {
	e := newEnv(t)
	login := `{"username":"kasir","password":"kasir-pass-1"}`
	if rec := e.do("POST", "/api/auth/login", "", login); rec.Code != http.StatusOK {
		t.Fatalf("baseline: %d", rec.Code)
	}
	for name, body := range map[string]string{
		"data tambahan":   login + `{"x":1}`,
		"field asing":     `{"username":"kasir","password":"kasir-pass-1","x":1}`,
		"terlalu besar":   `{"username":"kasir","password":"` + strings.Repeat("a", 1<<15) + `"}`,
		"bukan json":      `halo`,
		"sampah di akhir": login + ` sampah`,
	} {
		if rec := e.do("POST", "/api/auth/login", "", body); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: %d", name, rec.Code)
		}
	}
}

func TestTokenRejection(t *testing.T) {
	e := newEnv(t)
	if rec := e.do("GET", "/api/auth/me", "", nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("tanpa token: %d", rec.Code)
	}
	if rec := e.do("GET", "/api/auth/me", "abc.def", nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("token palsu: %d", rec.Code)
	}
	tok := e.login("kasir", "kasir-pass-1")
	_, sig, _ := strings.Cut(tok, ".")
	forged, _ := e.svc.sign(claims{Typ: tokenAccess, Sub: 1, Exp: e.now.Add(time.Hour).Unix()})
	body, _, _ := strings.Cut(forged, ".")
	if rec := e.do("GET", "/api/auth/me", body+"."+sig, nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("token dipalsukan: %d", rec.Code)
	}
	e.now = e.now.Add(AccessTTL + time.Second)
	if rec := e.do("GET", "/api/auth/me", tok, nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("token kedaluwarsa: %d", rec.Code)
	}
}

func TestRoleEnforcementOnEndpoints(t *testing.T) {
	e := newEnv(t)
	kasir := e.login("kasir", "kasir-pass-1")
	kepala := e.login("kepala", "kepala-pass-1")
	owner := e.login("owner", "owner-pass-1")
	kasirID := strconv.FormatInt(e.user("kasir").ID, 10)

	for _, ep := range []struct{ method, path string }{
		{"GET", "/api/users"}, {"POST", "/api/users"}, {"PATCH", "/api/users/" + kasirID},
		{"POST", "/api/users/" + kasirID + "/deactivate"}, {"POST", "/api/users/" + kasirID + "/activate"},
		{"POST", "/api/users/" + kasirID + "/credentials"}, {"POST", "/api/users/" + kasirID + "/unlock"},
	} {
		for name, tok := range map[string]string{"kasir": kasir, "kepala": kepala} {
			if rec := e.do(ep.method, ep.path, tok, `{}`); rec.Code != http.StatusForbidden {
				t.Errorf("%s %s %s: %d", name, ep.method, ep.path, rec.Code)
			}
		}
	}
	rec := e.do("GET", "/api/users", owner, nil)
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "hash") {
		t.Errorf("owner list users: %d %s", rec.Code, rec.Body)
	}
	if rec := e.do("POST", "/api/auth/supervisor-approval", kepala, `{}`); rec.Code != http.StatusForbidden {
		t.Errorf("kepala ajukan approval: %d", rec.Code)
	}
}

func TestCreateUserValidation(t *testing.T) {
	e := newEnv(t)
	owner := e.login("owner", "owner-pass-1")
	ok := NewUser{Username: "kasir3", Name: "Kasir Tiga", Role: RoleKasir, Password: "password-ok", BranchID: e.cabA}
	if rec := e.do("POST", "/api/users", owner, ok); rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	bad := map[string]func(*NewUser){
		"duplikat":                 func(u *NewUser) { u.Username = "KASIR3" },
		"peran salah":              func(u *NewUser) { u.Username = "abc"; u.Role = "admin" },
		"sandi pendek":             func(u *NewUser) { u.Username = "abc"; u.Password = "123" },
		"sandi terlalu panjang":    func(u *NewUser) { u.Username = "abc"; u.Password = strings.Repeat("a", 129) },
		"pin utk kasir":            func(u *NewUser) { u.Username = "abc"; u.PIN = "123456" },
		"pin 4 digit":              func(u *NewUser) { u.Username = "abc"; u.Role = RoleKepalaToko; u.PIN = "1234" },
		"pin bukan angka":          func(u *NewUser) { u.Username = "abc"; u.Role = RoleKepalaToko; u.PIN = "12ab56" },
		"kasir tanpa cabang":       func(u *NewUser) { u.Username = "abc"; u.BranchID = 0 },
		"kepala tanpa cabang":      func(u *NewUser) { u.Username = "abc"; u.Role = RoleKepalaToko; u.BranchID = 0 },
		"cabang tak ada":           func(u *NewUser) { u.Username = "abc"; u.BranchID = 9999 },
		"owner dengan cabang":      func(u *NewUser) { u.Username = "abc"; u.Role = RoleOwner; u.BranchID = e.cabA },
		"nama terlalu panjang":     func(u *NewUser) { u.Username = "abc"; u.Name = strings.Repeat("x", 201) },
		"username terlalu panjang": func(u *NewUser) { u.Username = strings.Repeat("a", 33) },
	}
	for name, mutate := range bad {
		in := ok
		mutate(&in)
		rec := e.do("POST", "/api/users", owner, in)
		if rec.Code != http.StatusBadRequest && rec.Code != http.StatusConflict {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}
}

func TestUserLifecycle(t *testing.T) {
	e := newEnv(t)
	owner := e.login("owner", "owner-pass-1")
	kasir := e.user("kasir")
	tok := e.login("kasir", "kasir-pass-1")

	// Nonaktifkan: token dan login langsung gagal; aktifkan kembali: login bisa lagi.
	if rec := e.do("POST", idPath(kasir.ID, "/deactivate"), owner, nil); rec.Code != http.StatusNoContent {
		t.Fatalf("deactivate: %d", rec.Code)
	}
	if rec := e.do("GET", "/api/auth/me", tok, nil); rec.Code != http.StatusUnauthorized {
		t.Errorf("token akun nonaktif: %d", rec.Code)
	}
	if rec := e.do("POST", "/api/auth/login", "", map[string]string{"username": "kasir", "password": "kasir-pass-1"}); rec.Code != http.StatusUnauthorized {
		t.Errorf("login akun nonaktif: %d", rec.Code)
	}
	if rec := e.do("POST", idPath(kasir.ID, "/activate"), owner, nil); rec.Code != http.StatusNoContent {
		t.Fatalf("activate: %d", rec.Code)
	}
	if rec := e.do("GET", "/api/auth/me", tok, nil); rec.Code != http.StatusUnauthorized {
		t.Errorf("token lama tidak boleh hidup lagi setelah aktivasi ulang: %d", rec.Code)
	}
	tok = e.login("kasir", "kasir-pass-1")

	// Logout mencabut token.
	if rec := e.do("POST", "/api/auth/logout", tok, nil); rec.Code != http.StatusNoContent {
		t.Fatalf("logout: %d", rec.Code)
	}
	if rec := e.do("GET", "/api/auth/me", tok, nil); rec.Code != http.StatusUnauthorized {
		t.Errorf("token setelah logout: %d", rec.Code)
	}

	// Ganti sandi sendiri: sandi lama wajib benar, token lama dicabut.
	tok = e.login("kasir", "kasir-pass-1")
	if rec := e.do("POST", "/api/auth/password", tok, map[string]string{"current_password": "salah", "new_password": "sandi-baru-1"}); rec.Code != http.StatusUnauthorized {
		t.Errorf("sandi lama salah: %d", rec.Code)
	}
	if rec := e.do("POST", "/api/auth/password", tok, map[string]string{"current_password": "kasir-pass-1", "new_password": "pendek"}); rec.Code != http.StatusBadRequest {
		t.Errorf("sandi baru pendek: %d", rec.Code)
	}
	if rec := e.do("POST", "/api/auth/password", tok, map[string]string{"current_password": "kasir-pass-1", "new_password": "sandi-baru-1"}); rec.Code != http.StatusNoContent {
		t.Fatalf("ganti sandi: %d", rec.Code)
	}
	if rec := e.do("GET", "/api/auth/me", tok, nil); rec.Code != http.StatusUnauthorized {
		t.Errorf("token setelah ganti sandi: %d", rec.Code)
	}
	e.login("kasir", "sandi-baru-1")

	// Reset kredensial oleh Owner; PIN hanya untuk peran penyetuju.
	if rec := e.do("POST", idPath(kasir.ID, "/credentials"), owner, map[string]string{"password": "reset-sandi-1"}); rec.Code != http.StatusNoContent {
		t.Fatalf("reset: %d", rec.Code)
	}
	e.login("kasir", "reset-sandi-1")
	if rec := e.do("POST", idPath(kasir.ID, "/credentials"), owner, map[string]string{"pin": "123456"}); rec.Code != http.StatusBadRequest {
		t.Errorf("PIN untuk kasir: %d", rec.Code)
	}
	if rec := e.do("POST", idPath(kasir.ID, "/credentials"), owner, map[string]string{}); rec.Code != http.StatusBadRequest {
		t.Errorf("reset kosong: %d", rec.Code)
	}
	if rec := e.do("POST", idPath(99999, "/credentials"), owner, map[string]string{"password": "reset-sandi-1"}); rec.Code != http.StatusNotFound {
		t.Errorf("reset user tak ada: %d", rec.Code)
	}

	// Ubah peran/cabang: kepala -> kasir menghapus PIN-nya; owner -> kasir butuh cabang.
	kepala := e.user("kepala")
	rec := e.do("PATCH", idPath(kepala.ID, ""), owner, map[string]any{"role": "kasir"})
	if rec.Code != http.StatusOK || e.user("kepala").Role != RoleKasir || e.user("kepala").PINHash != "" {
		t.Fatalf("ubah peran: %d %s", rec.Code, rec.Body)
	}
	if rec := e.do("PATCH", idPath(kepala.ID, ""), owner, map[string]any{"branch_id": e.cabB}); rec.Code != http.StatusOK || e.user("kepala").BranchID != e.cabB {
		t.Errorf("pindah cabang: %d", rec.Code)
	}
	if rec := e.do("PATCH", idPath(kepala.ID, ""), owner, map[string]any{"role": "bos"}); rec.Code != http.StatusBadRequest {
		t.Errorf("peran salah: %d", rec.Code)
	}
	if rec := e.do("PATCH", idPath(kepala.ID, ""), owner, map[string]any{"branch_id": 9999}); rec.Code != http.StatusBadRequest {
		t.Errorf("cabang tak ada: %d", rec.Code)
	}
	if rec := e.do("PATCH", idPath(kepala.ID, ""), owner, map[string]any{"role": "owner", "branch_id": e.cabA}); rec.Code != http.StatusBadRequest {
		t.Errorf("owner dengan cabang: %d", rec.Code)
	}
	// Promosi ke Owner melepas cabang.
	if rec := e.do("PATCH", idPath(kepala.ID, ""), owner, map[string]any{"role": "owner"}); rec.Code != http.StatusOK || e.user("kepala").BranchID != 0 {
		t.Errorf("promosi owner: %d", rec.Code)
	}
}

func TestLastOwnerAndSelfProtection(t *testing.T) {
	e := newEnv(t)
	owner := e.login("owner", "owner-pass-1")
	me := e.user("owner")
	if rec := e.do("POST", idPath(me.ID, "/deactivate"), owner, nil); rec.Code != http.StatusBadRequest {
		t.Errorf("nonaktifkan diri sendiri: %d", rec.Code)
	}
	if rec := e.do("PATCH", idPath(me.ID, ""), owner, map[string]any{"role": "kasir", "branch_id": e.cabA}); rec.Code != http.StatusConflict {
		t.Errorf("turunkan Owner terakhir: %d", rec.Code)
	}
	if e.user("owner").Role != RoleOwner {
		t.Error("peran Owner terakhir tidak boleh berubah")
	}

	// Dengan Owner kedua, Owner pertama bisa dinonaktifkan oleh Owner kedua, tetapi bukan sebaliknya.
	if err := e.svc.EnsureOwner("owner2", "owner2-pass-1"); err != nil {
		t.Fatal(err)
	}
	owner2 := e.login("owner2", "owner2-pass-1")
	if rec := e.do("POST", idPath(me.ID, "/deactivate"), owner2, nil); rec.Code != http.StatusNoContent {
		t.Fatalf("nonaktifkan owner lain: %d", rec.Code)
	}
	if rec := e.do("PATCH", idPath(e.user("owner2").ID, ""), owner2, map[string]any{"role": "kasir", "branch_id": e.cabA}); rec.Code != http.StatusConflict {
		t.Errorf("Owner aktif terakhir: %d", rec.Code)
	}
	if rec := e.do("POST", idPath(me.ID, "/deactivate"), owner2, nil); rec.Code != http.StatusNoContent {
		t.Errorf("menonaktifkan akun yang sudah nonaktif: %d", rec.Code)
	}
}

func TestLoginLockoutIsPerSource(t *testing.T) {
	e := newEnv(t)
	attacker := func() {
		e.do("POST", "/api/auth/login", "", map[string]string{"username": "owner", "password": "salah"})
	}
	for i := 0; i < maxUserFailures; i++ {
		attacker()
	}
	if rec := e.do("POST", "/api/auth/login", "", map[string]string{"username": "owner", "password": "owner-pass-1"}); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("penyerang harus terkunci: %d", rec.Code)
	}
	// Owner sah dari IP lain tidak terdampak.
	e.ip = "198.51.100.7"
	e.login("owner", "owner-pass-1")
	// Penyerang kembali setelah kunci habis.
	e.ip = "192.0.2.1"
	e.now = e.now.Add(baseLockout + time.Second)
	e.login("owner", "owner-pass-1")
}

func TestLoginLockoutEscalatesAndOwnerCanUnlock(t *testing.T) {
	e := newEnv(t)
	fails := func() {
		for i := 0; i < maxUserFailures; i++ {
			e.do("POST", "/api/auth/login", "", map[string]string{"username": "kasir", "password": "salah"})
		}
	}
	good := map[string]string{"username": "kasir", "password": "kasir-pass-1"}
	fails()
	e.now = e.now.Add(baseLockout + time.Second)
	fails() // kunci kedua = 2x lebih lama
	if rec := e.do("POST", "/api/auth/login", "", good); rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") != "600" {
		t.Fatalf("Retry-After harus sesuai kunci eskalatif: %d %q", rec.Code, rec.Header().Get("Retry-After"))
	}
	e.now = e.now.Add(baseLockout + time.Second)
	if rec := e.do("POST", "/api/auth/login", "", good); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("kunci kedua harus lebih lama dari 5 menit: %d", rec.Code)
	}
	// Jalur pemulihan: Owner membuka kunci.
	e.ip = "198.51.100.7"
	owner := e.login("owner", "owner-pass-1")
	if rec := e.do("POST", idPath(e.user("kasir").ID, "/unlock"), owner, nil); rec.Code != http.StatusNoContent {
		t.Fatalf("unlock: %d", rec.Code)
	}
	e.ip = "192.0.2.1"
	if rec := e.do("POST", "/api/auth/login", "", good); rec.Code != http.StatusOK {
		t.Errorf("setelah unlock: %d", rec.Code)
	}
	if rec := e.do("POST", idPath(99999, "/unlock"), owner, nil); rec.Code != http.StatusNotFound {
		t.Errorf("unlock user tak ada: %d", rec.Code)
	}
}

func (e *env) spray(n int) {
	for i := 0; i < n; i++ {
		e.do("POST", "/api/auth/login", "", map[string]string{"username": "user" + strconv.Itoa(i), "password": "salah"})
	}
}

func TestIPLockoutIsFlatAndLooser(t *testing.T) {
	e := newEnv(t)
	good := map[string]string{"username": "kasir", "password": "kasir-pass-1"}
	// Salah ketik staf di toko ber-NAT jauh di bawah ambang IP tidak mengunci siapa pun.
	e.spray(maxUserFailures * 3)
	if rec := e.do("POST", "/api/auth/login", "", good); rec.Code != http.StatusOK {
		t.Fatalf("di bawah ambang IP: %d", rec.Code)
	}
	// Login sukses mereset hitungan IP: 99 + sukses + 99 kegagalan tetap tidak terkunci.
	e.spray(maxIPFailures - 1)
	e.login("kasir", "kasir-pass-1")
	e.spray(maxIPFailures - 1)
	if rec := e.do("POST", "/api/auth/login", "", good); rec.Code != http.StatusOK {
		t.Fatalf("hitungan IP harus direset oleh login sukses: %d", rec.Code)
	}

	// Penyemprot melewati ambang: IP terkunci 5 menit tetap (tidak eskalatif).
	for round := 0; round < 2; round++ {
		e.spray(maxIPFailures)
		rec := e.do("POST", "/api/auth/login", "", good)
		if rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") != strconv.Itoa(int(baseLockout.Seconds())) {
			t.Fatalf("putaran %d: %d Retry-After=%q", round, rec.Code, rec.Header().Get("Retry-After"))
		}
		e.now = e.now.Add(baseLockout + time.Second)
	}
	e.login("kasir", "kasir-pass-1")
	e.ip = "198.51.100.7"
	e.login("kasir", "kasir-pass-1")
}

func TestOwnerCanUnlockIP(t *testing.T) {
	e := newEnv(t)
	e.ip = "198.51.100.7"
	owner := e.login("owner", "owner-pass-1")
	e.ip = "192.0.2.1"
	e.spray(maxIPFailures)
	good := map[string]string{"username": "kasir", "password": "kasir-pass-1"}
	if rec := e.do("POST", "/api/auth/login", "", good); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("harus terkunci: %d", rec.Code)
	}
	if rec := e.do("POST", "/api/auth/unlock-ip", owner, map[string]string{"ip": "bukan-ip"}); rec.Code != http.StatusBadRequest {
		t.Errorf("ip tidak valid: %d", rec.Code)
	}
	if rec := e.do("POST", "/api/auth/unlock-ip", owner, map[string]string{"ip": "192.0.2.1"}); rec.Code != http.StatusNoContent {
		t.Fatalf("unlock-ip: %d", rec.Code)
	}
	if rec := e.do("POST", "/api/auth/login", "", good); rec.Code != http.StatusOK {
		t.Errorf("setelah unlock-ip: %d", rec.Code)
	}
	// Hanya Owner (hak user.manage) yang boleh.
	kasirTok := e.login("kasir", "kasir-pass-1")
	if rec := e.do("POST", "/api/auth/unlock-ip", kasirTok, map[string]string{"ip": "192.0.2.1"}); rec.Code != http.StatusForbidden {
		t.Errorf("kasir unlock-ip: %d", rec.Code)
	}
}

func TestClientIPHeaderPolicy(t *testing.T) {
	e := newEnv(t)
	e.ip = "10.0.0.1" // alamat reverse proxy
	req := func(xff, user, pass string) int {
		body, _ := json.Marshal(map[string]string{"username": user, "password": pass})
		r := httptest.NewRequest("POST", "/api/auth/login", bytes.NewReader(body))
		r.RemoteAddr = e.ip + ":4000"
		if xff != "" {
			r.Header.Set("X-Forwarded-For", xff)
		}
		rec := httptest.NewRecorder()
		e.mux.ServeHTTP(rec, r)
		return rec.Code
	}
	// Tanpa konfigurasi header diabaikan (tidak bisa dipalsukan): semua klien berbagi IP proxy.
	for i := 0; i < maxUserFailures; i++ {
		req("203.0.113.9", "owner", "salah")
	}
	if code := req("203.0.113.10", "owner", "owner-pass-1"); code != http.StatusTooManyRequests {
		t.Fatalf("header harus diabaikan bila tidak dikonfigurasi: %d", code)
	}

	// Dengan header tepercaya, tiap klien di balik proxy punya kunci sendiri (entri terakhir XFF dipakai).
	e.svc.SetClientIPHeader("X-Forwarded-For")
	for i := 0; i < maxUserFailures; i++ {
		req("1.2.3.4, 203.0.113.9", "kepala", "salah")
	}
	if code := req("1.2.3.4, 203.0.113.9", "kepala", "kepala-pass-1"); code != http.StatusTooManyRequests {
		t.Errorf("klien penyerang harus terkunci: %d", code)
	}
	if code := req("203.0.113.10", "kepala", "kepala-pass-1"); code != http.StatusOK {
		t.Errorf("klien lain di balik proxy tidak boleh terdampak: %d", code)
	}
	// Header bukan IP sah -> kembali ke alamat koneksi.
	if code := req("bukan-ip", "kasir", "kasir-pass-1"); code != http.StatusOK {
		t.Errorf("header rusak: %d", code)
	}
}

func TestLimiterBoundedAndSwept(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	l := newLimiter(func() time.Time { return now })

	l.reserve("login|terkunci|ip", 1)
	if l.remaining("login|terkunci|ip") <= 0 {
		t.Fatal("harus terkunci")
	}
	for i := 0; i < maxLimitKeys+500; i++ {
		l.reserve("login|u"+strconv.Itoa(i)+"|ip", maxUserFailures)
	}
	if len(l.m) > maxLimitKeys {
		t.Fatalf("map tumbuh tanpa batas: %d", len(l.m))
	}
	if l.remaining("login|terkunci|ip") <= 0 {
		t.Fatal("entri terkunci tidak boleh diusir oleh kunci baru")
	}

	now = now.Add(forgetAfter + 2*time.Hour)
	l.reserve("login|baru|ip", maxUserFailures)
	if len(l.m) != 1 {
		t.Fatalf("entri kedaluwarsa harus disapu, tersisa %d", len(l.m))
	}
}

func TestLimiterConcurrent(t *testing.T) {
	l := newLimiter(time.Now)
	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 500; i++ {
				key := "login|u" + strconv.Itoa(i%50) + "|ip"
				l.reserve(key, 3)
				l.remaining(key)
				l.failFlat("loginip|ip", 1000)
				if i%97 == 0 {
					l.reset(key)
					l.clearUser("u1")
					l.clearIP("ip")
				}
			}
		}()
	}
	wg.Wait()
}

// Permintaan paralel tidak boleh melewati batas percobaan: reservasi dicatat sebelum hashing.
func TestLoginAttemptsReservedAtomically(t *testing.T) {
	e := newEnv(t)
	const workers = 30
	var wg sync.WaitGroup
	var mu sync.Mutex
	verified, locked := 0, 0
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _, _, err := e.svc.Login("kasir", "salah", "192.0.2.50")
			mu.Lock()
			defer mu.Unlock()
			switch {
			case errors.Is(err, ErrInvalidCredentials):
				verified++
			case errors.Is(err, ErrLocked):
				locked++
			}
		}()
	}
	wg.Wait()
	if verified != maxUserFailures || locked != workers-maxUserFailures {
		t.Fatalf("diverifikasi %d (batas %d), ditolak kunci %d", verified, maxUserFailures, locked)
	}
}

func TestPasswordRehashOnLogin(t *testing.T) {
	e := newEnv(t)
	old := pbkdf2Iterations
	pbkdf2Iterations = 500
	if _, err := e.svc.CreateUser(NewUser{Username: "lawas", Name: "Lama", Role: RoleKepalaToko, BranchID: e.cabA, Password: "sandi-lawas-1", PIN: "112233"}); err != nil {
		t.Fatal(err)
	}
	pbkdf2Iterations = old
	if !needsRehash(e.user("lawas").PasswordHash) || !needsRehash(e.user("lawas").PINHash) {
		t.Fatal("hash lama harus ditandai perlu di-hash ulang")
	}

	tok := e.login("lawas", "sandi-lawas-1")
	u := e.user("lawas")
	if needsRehash(u.PasswordHash) || !checkSecret("sandi-lawas-1", u.PasswordHash) {
		t.Fatal("kata sandi harus di-hash ulang dengan iterasi baru")
	}
	if rec := e.do("GET", "/api/auth/me", tok, nil); rec.Code != http.StatusOK {
		t.Errorf("rehash tidak boleh mencabut token: %d", rec.Code)
	}

	kasir := e.login("kasir", "kasir-pass-1")
	e.approvalToken(kasir, "lawas", "112233", "void", e.trxA)
	if u := e.user("lawas"); needsRehash(u.PINHash) || !checkSecret("112233", u.PINHash) {
		t.Fatal("PIN harus di-hash ulang setelah approval berhasil")
	}
}

// Akun di cabang yang sudah ditutup harus tetap bisa dicabut aksesnya.
func TestAccessRevocationWorksForClosedBranch(t *testing.T) {
	e := newEnv(t)
	owner := e.login("owner", "owner-pass-1")
	kasir := e.user("kasir")
	tok := e.login("kasir", "kasir-pass-1")
	kasir2 := e.login("kasir2", "kasir2-pass-1")
	e.insert(`UPDATE cabang SET aktif = 0 WHERE id = ?`, e.cabA)

	if rec := e.do("POST", "/api/auth/logout", kasir2, nil); rec.Code != http.StatusNoContent {
		t.Errorf("logout cabang nonaktif: %d", rec.Code)
	}
	tok2 := e.login("kasir2", "kasir2-pass-1")
	if rec := e.do("POST", "/api/auth/password", tok2, map[string]string{"current_password": "kasir2-pass-1", "new_password": "sandi-baru-22"}); rec.Code != http.StatusNoContent {
		t.Errorf("ganti sandi cabang nonaktif: %d", rec.Code)
	}
	if rec := e.do("POST", idPath(kasir.ID, "/credentials"), owner, map[string]string{"password": "reset-sandi-9"}); rec.Code != http.StatusNoContent {
		t.Errorf("reset kredensial cabang nonaktif: %d", rec.Code)
	}
	if rec := e.do("POST", idPath(kasir.ID, "/deactivate"), owner, nil); rec.Code != http.StatusNoContent {
		t.Fatalf("nonaktifkan cabang nonaktif: %d", rec.Code)
	}
	if rec := e.do("GET", "/api/auth/me", tok, nil); rec.Code != http.StatusUnauthorized {
		t.Errorf("akun nonaktif harus tercabut: %d", rec.Code)
	}
	// Memindahkan pengguna KE cabang nonaktif tetap ditolak.
	if rec := e.do("PATCH", idPath(e.user("kasir2").ID, ""), owner, map[string]any{"branch_id": e.cabB}); rec.Code != http.StatusOK {
		t.Errorf("pindah ke cabang aktif: %d", rec.Code)
	}
	if rec := e.do("PATCH", idPath(e.user("kasir2").ID, ""), owner, map[string]any{"branch_id": e.cabA}); rec.Code != http.StatusBadRequest {
		t.Errorf("pindah ke cabang nonaktif: %d", rec.Code)
	}
}

func TestLockedApprovalSkipsDatabase(t *testing.T) {
	e := newEnv(t)
	kasir := e.login("kasir", "kasir-pass-1")
	for i := 0; i < maxUserFailures; i++ {
		e.approve(kasir, "kepala", "pin", "111111", "void", e.trxA)
	}
	// ID transaksi tidak ada: pemohon terkunci harus mendapat 429 (kunci diperiksa sebelum kueri), bukan 404.
	rec := e.approve(kasir, "kepala", "pin", "123456", "void", 987654)
	if rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") == "" {
		t.Fatalf("harus 429 dengan Retry-After: %d", rec.Code)
	}
}

func (e *env) approve(token, supervisor, secretField, secret, action string, trx int64) *httptest.ResponseRecorder {
	body := map[string]any{"supervisor": supervisor, "action": action, "transaksi_id": trx}
	if secretField != "" {
		body[secretField] = secret
	}
	return e.do("POST", "/api/auth/supervisor-approval", token, body)
}

func (e *env) approvalToken(token, supervisor, pin, action string, trx int64) string {
	e.t.Helper()
	rec := e.approve(token, supervisor, "pin", pin, action, trx)
	if rec.Code != http.StatusOK {
		e.t.Fatalf("approval: %d %s", rec.Code, rec.Body)
	}
	var out struct {
		Token string `json:"approval_token"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return out.Token
}

func TestSupervisorApprovalTokenBinding(t *testing.T) {
	e := newEnv(t)
	kasirTok := e.login("kasir", "kasir-pass-1")
	kasir := e.user("kasir")

	tok := e.approvalToken(kasirTok, "kepala", "123456", "void", e.trxA)
	if _, err := e.svc.ConsumeApproval(tok, kasir, ActionRefund, e.trxA); err == nil {
		t.Error("token void tidak boleh dipakai untuk refund")
	}
	if _, err := e.svc.ConsumeApproval(tok, kasir, ActionVoid, e.trxB); err == nil {
		t.Error("token terikat pada transaksi tertentu")
	}
	if _, err := e.svc.ConsumeApproval(tok, e.user("kasir2"), ActionVoid, e.trxA); err == nil {
		t.Error("token terikat pada kasir pemohon")
	}
	if _, err := e.svc.Authenticate(tok); err == nil {
		t.Error("token approval tidak boleh jadi token akses")
	}
	sup, err := e.svc.ConsumeApproval(tok, kasir, ActionVoid, e.trxA)
	if err != nil || sup.Username != "kepala" {
		t.Fatalf("consume: %v", err)
	}
	if _, err := e.svc.ConsumeApproval(tok, kasir, ActionVoid, e.trxA); err == nil {
		t.Fatal("token approval harus sekali pakai")
	}

	// Kedaluwarsa.
	tok = e.approvalToken(kasirTok, "kepala", "123456", "refund", e.trxA)
	e.now = e.now.Add(ApprovalTTL + time.Second)
	if _, err := e.svc.ConsumeApproval(tok, kasir, ActionRefund, e.trxA); err == nil {
		t.Error("approval harus kedaluwarsa")
	}

	// Supervisor dinonaktifkan sebelum token dipakai.
	kasirTok = e.login("kasir", "kasir-pass-1")
	tok = e.approvalToken(kasirTok, "kepala", "123456", "void", e.trxA)
	if err := e.svc.SetActive(e.user("owner"), e.user("kepala").ID, false); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.ConsumeApproval(tok, kasir, ActionVoid, e.trxA); err == nil {
		t.Error("supervisor nonaktif tidak boleh lagi menyetujui")
	}
}

func TestConsumeApprovalConcurrentOnlyOnce(t *testing.T) {
	e := newEnv(t)
	kasirTok := e.login("kasir", "kasir-pass-1")
	tok := e.approvalToken(kasirTok, "kepala", "123456", "void", e.trxA)
	kasir := e.user("kasir")
	var wg sync.WaitGroup
	var mu sync.Mutex
	okCount := 0
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := e.svc.ConsumeApproval(tok, kasir, ActionVoid, e.trxA); err == nil {
				mu.Lock()
				okCount++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if okCount != 1 {
		t.Fatalf("token dipakai %d kali, harus tepat 1", okCount)
	}
}

func TestSupervisorApprovalRules(t *testing.T) {
	e := newEnv(t)
	kasir := e.login("kasir", "kasir-pass-1")

	if rec := e.approve(kasir, "kepala", "password", "kepala-pass-1", "refund", e.trxA); rec.Code != http.StatusOK {
		t.Errorf("akun supervisor: %d %s", rec.Code, rec.Body)
	}
	if rec := e.approve(kasir, "kepala", "pin", "000000", "void", e.trxA); rec.Code != http.StatusUnauthorized {
		t.Errorf("PIN salah: %d", rec.Code)
	}
	if rec := e.approve(kasir, "kasir2", "password", "kasir2-pass-1", "void", e.trxA); rec.Code != http.StatusUnauthorized {
		t.Errorf("kasir jadi supervisor: %d", rec.Code)
	}
	if rec := e.approve(kasir, "owner", "password", "owner-pass-1", "void", e.trxA); rec.Code != http.StatusUnauthorized {
		t.Errorf("owner approve: %d", rec.Code)
	}
	// Supervisor cabang lain tidak sah walau kredensialnya benar.
	if rec := e.approve(kasir, "kepalab", "pin", "654321", "void", e.trxA); rec.Code != http.StatusUnauthorized {
		t.Errorf("supervisor cabang lain: %d", rec.Code)
	}
	// Transaksi cabang lain, tidak ada, atau belum selesai ditolak tanpa membocorkan bedanya.
	for name, trx := range map[string]int64{"cabang lain": e.trxB, "tidak ada": 987654, "ditahan": e.hold} {
		if rec := e.approve(kasir, "kepala", "pin", "123456", "void", trx); rec.Code != http.StatusNotFound {
			t.Errorf("transaksi %s: %d", name, rec.Code)
		}
	}
	for name, body := range map[string]map[string]any{
		"tanpa kredensial": {"supervisor": "kepala", "action": "void", "transaksi_id": e.trxA},
		"dua kredensial":   {"supervisor": "kepala", "pin": "123456", "password": "kepala-pass-1", "action": "void", "transaksi_id": e.trxA},
		"aksi salah":       {"supervisor": "kepala", "pin": "123456", "action": "hapus", "transaksi_id": e.trxA},
		"tanpa transaksi":  {"supervisor": "kepala", "pin": "123456", "action": "void"},
		"input panjang":    {"supervisor": strings.Repeat("a", 500), "pin": "123456", "action": "void", "transaksi_id": e.trxA},
	} {
		if rec := e.do("POST", "/api/auth/supervisor-approval", kasir, body); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: %d", name, rec.Code)
		}
	}
}

func TestApprovalLockoutIsPerRequester(t *testing.T) {
	e := newEnv(t)
	kasir := e.login("kasir", "kasir-pass-1")
	kasir2 := e.login("kasir2", "kasir2-pass-1")
	for i := 0; i < maxUserFailures; i++ {
		e.approve(kasir, "kepala", "pin", "111111", "void", e.trxA)
	}
	if rec := e.approve(kasir, "kepala", "pin", "123456", "void", e.trxA); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("pemohon penebak harus terkunci: %d", rec.Code)
	}
	// Kasir lain tetap dapat meminta persetujuan: jalur void/refund tidak bisa dimatikan satu kasir.
	if rec := e.approve(kasir2, "kepala", "pin", "123456", "void", e.trxA); rec.Code != http.StatusOK {
		t.Errorf("kasir lain: %d %s", rec.Code, rec.Body)
	}
	// Setelah Owner membuka kunci, kasir pertama bisa lagi.
	owner := e.login("owner", "owner-pass-1")
	if rec := e.do("POST", idPath(e.user("kepala").ID, "/unlock"), owner, nil); rec.Code != http.StatusNoContent {
		t.Fatal("unlock")
	}
	if rec := e.approve(kasir, "kepala", "pin", "123456", "void", e.trxA); rec.Code != http.StatusOK {
		t.Errorf("setelah unlock: %d", rec.Code)
	}
}

func TestSecretTooShort(t *testing.T) {
	conn, err := db.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if _, err := NewService(NewStore(conn), "pendek"); err == nil {
		t.Fatal("secret pendek harus ditolak")
	}
}

func TestEnsureOwnerIdempotent(t *testing.T) {
	e := newEnv(t)
	if err := e.svc.EnsureOwner("owner", "lain-lain-123"); err != nil {
		t.Fatalf("EnsureOwner harus idempoten: %v", err)
	}
	e.login("owner", "owner-pass-1") // sandi lama tidak ditimpa
}
