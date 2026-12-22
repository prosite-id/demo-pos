package auth

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const testSecret = "0123456789abcdef0123456789abcdef"

func init() { pbkdf2Iterations = 1000 }

type env struct {
	t   *testing.T
	svc *Service
	mux *http.ServeMux
	now time.Time
}

func newEnv(t *testing.T) *env {
	t.Helper()
	store, err := NewStore("")
	if err != nil {
		t.Fatal(err)
	}
	svc, err := NewService(store, testSecret)
	if err != nil {
		t.Fatal(err)
	}
	e := &env{t: t, svc: svc, mux: http.NewServeMux(), now: time.Date(2026, 1, 1, 8, 0, 0, 0, time.UTC)}
	svc.now = func() time.Time { return e.now }
	NewHandler(svc).Register(e.mux)
	for _, u := range []NewUser{
		{Username: "owner", Name: "Owner", Role: RoleOwner, Password: "owner-pass-1"},
		{Username: "kepala", Name: "Kepala", Role: RoleKepalaToko, Password: "kepala-pass-1", PIN: "123456", BranchID: "utama"},
		{Username: "kasir", Name: "Kasir", Role: RoleKasir, Password: "kasir-pass-1", BranchID: "utama"},
	} {
		if _, err := svc.CreateUser(u); err != nil {
			t.Fatal(err)
		}
	}
	return e
}

func (e *env) do(method, path, token string, body any) *httptest.ResponseRecorder {
	e.t.Helper()
	var buf bytes.Buffer
	if body != nil {
		_ = json.NewEncoder(&buf).Encode(body)
	}
	req := httptest.NewRequest(method, path, &buf)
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
	// Vektor uji RFC 7914 (PBKDF2-HMAC-SHA256, c=1, 32 byte pertama).
	got := pbkdf2([]byte("passwd"), []byte("salt"), 1)
	if hexs := bytesHex(got); hexs != "55ac046e56e3089fec1691c22544b605f94185216dde0465e68b9d57c20dacbc" {
		t.Fatalf("pbkdf2 salah: %s", hexs)
	}
}

func bytesHex(b []byte) string {
	const d = "0123456789abcdef"
	out := make([]byte, 0, len(b)*2)
	for _, c := range b {
		out = append(out, d[c>>4], d[c&15])
	}
	return string(out)
}

func TestLoginAndMe(t *testing.T) {
	e := newEnv(t)
	rec := e.do("POST", "/api/auth/login", "", map[string]string{"username": "Kasir", "password": "salah"})
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("password salah: %d", rec.Code)
	}
	rec = e.do("POST", "/api/auth/login", "", map[string]string{"username": "tidakada", "password": "x"})
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("user tak ada: %d", rec.Code)
	}
	tok := e.login("kasir", "kasir-pass-1")
	rec = e.do("GET", "/api/auth/me", tok, nil)
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "hash") {
		t.Fatalf("me: %d %s", rec.Code, rec.Body)
	}
	if !strings.Contains(rec.Body.String(), `"sale.create"`) || strings.Contains(rec.Body.String(), `"price.manage"`) {
		t.Fatalf("permissions kasir salah: %s", rec.Body)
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
	// Ubah payload token tanpa tanda tangan sah.
	_, sig, _ := strings.Cut(tok, ".")
	forged, _ := e.svc.sign(claims{Typ: tokenAccess, Sub: "x", Exp: e.now.Add(time.Hour).Unix()})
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

	if rec := e.do("GET", "/api/users", kasir, nil); rec.Code != http.StatusForbidden {
		t.Errorf("kasir list users: %d", rec.Code)
	}
	if rec := e.do("GET", "/api/users", kepala, nil); rec.Code != http.StatusForbidden {
		t.Errorf("kepala list users: %d", rec.Code)
	}
	rec := e.do("GET", "/api/users", owner, nil)
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "password_hash") {
		t.Errorf("owner list users: %d %s", rec.Code, rec.Body)
	}
	if rec := e.do("POST", "/api/auth/supervisor-approval", kepala, map[string]string{}); rec.Code != http.StatusForbidden {
		t.Errorf("kepala ajukan approval: %d", rec.Code)
	}
}

func TestCreateAndDeactivateUser(t *testing.T) {
	e := newEnv(t)
	owner := e.login("owner", "owner-pass-1")
	rec := e.do("POST", "/api/users", owner, NewUser{Username: "kasir2", Name: "Kasir Dua", Role: RoleKasir, Password: "password-ok"})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	var created UserView
	_ = json.Unmarshal(rec.Body.Bytes(), &created)

	for name, in := range map[string]NewUser{
		"duplikat":        {Username: "KASIR2", Name: "x", Role: RoleKasir, Password: "password-ok"},
		"peran salah":     {Username: "abc", Name: "x", Role: "admin", Password: "password-ok"},
		"sandi pendek":    {Username: "abc", Name: "x", Role: RoleKasir, Password: "123"},
		"pin utk kasir":   {Username: "abc", Name: "x", Role: RoleKasir, Password: "password-ok", PIN: "1234"},
		"pin bukan angka": {Username: "abc", Name: "x", Role: RoleKepalaToko, Password: "password-ok", PIN: "12ab"},
	} {
		rec := e.do("POST", "/api/users", owner, in)
		if rec.Code != http.StatusBadRequest && rec.Code != http.StatusConflict {
			t.Errorf("%s: %d", name, rec.Code)
		}
	}

	tok := e.login("kasir2", "password-ok")
	if rec := e.do("POST", "/api/users/"+created.ID+"/deactivate", owner, nil); rec.Code != http.StatusNoContent {
		t.Fatalf("deactivate: %d", rec.Code)
	}
	if rec := e.do("GET", "/api/auth/me", tok, nil); rec.Code != http.StatusUnauthorized {
		t.Errorf("token akun nonaktif: %d", rec.Code)
	}
	if rec := e.do("POST", "/api/auth/login", "", map[string]string{"username": "kasir2", "password": "password-ok"}); rec.Code != http.StatusUnauthorized {
		t.Errorf("login akun nonaktif: %d", rec.Code)
	}
	me, _ := e.svc.store.ByUsername("owner")
	if rec := e.do("POST", "/api/users/"+me.ID+"/deactivate", owner, nil); rec.Code != http.StatusBadRequest {
		t.Errorf("nonaktifkan diri sendiri: %d", rec.Code)
	}
}

func TestLoginLockout(t *testing.T) {
	e := newEnv(t)
	for i := 0; i < maxFailures; i++ {
		e.do("POST", "/api/auth/login", "", map[string]string{"username": "kasir", "password": "salah"})
	}
	rec := e.do("POST", "/api/auth/login", "", map[string]string{"username": "kasir", "password": "kasir-pass-1"})
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("harus terkunci: %d", rec.Code)
	}
	e.now = e.now.Add(lockoutTime + time.Second)
	e.login("kasir", "kasir-pass-1")
}

func TestSupervisorApproval(t *testing.T) {
	e := newEnv(t)
	kasir := e.login("kasir", "kasir-pass-1")
	approve := func(body map[string]string) *httptest.ResponseRecorder {
		return e.do("POST", "/api/auth/supervisor-approval", kasir, body)
	}

	rec := approve(map[string]string{"supervisor": "kepala", "pin": "123456", "action": "void"})
	if rec.Code != http.StatusOK {
		t.Fatalf("PIN benar: %d %s", rec.Code, rec.Body)
	}
	var out struct {
		Token string `json:"approval_token"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	requester, _ := e.svc.store.ByUsername("kasir")
	if sup, err := e.svc.VerifyApproval(out.Token, requester, ActionVoid); err != nil || sup.Username != "kepala" {
		t.Fatalf("verify: %v", err)
	}
	if _, err := e.svc.VerifyApproval(out.Token, requester, ActionRefund); err == nil {
		t.Error("token void tidak boleh dipakai untuk refund")
	}
	other, _ := e.svc.store.ByUsername("owner")
	if _, err := e.svc.VerifyApproval(out.Token, other, ActionVoid); err == nil {
		t.Error("token terikat kasir pemohon")
	}
	if _, err := e.svc.Authenticate(out.Token); err == nil {
		t.Error("token approval tidak boleh jadi token akses")
	}
	e.now = e.now.Add(ApprovalTTL + time.Second)
	if _, err := e.svc.VerifyApproval(out.Token, requester, ActionVoid); err == nil {
		t.Error("approval harus kedaluwarsa")
	}

	if rec := approve(map[string]string{"supervisor": "kepala", "password": "kepala-pass-1", "action": "refund"}); rec.Code != http.StatusOK {
		t.Errorf("akun supervisor: %d", rec.Code)
	}
	if rec := approve(map[string]string{"supervisor": "kepala", "pin": "000000", "action": "void"}); rec.Code != http.StatusUnauthorized {
		t.Errorf("PIN salah: %d", rec.Code)
	}
	// Kasir bukan supervisor, dan Owner tidak berwenang menyetujui.
	if rec := approve(map[string]string{"supervisor": "kasir", "password": "kasir-pass-1", "action": "void"}); rec.Code != http.StatusUnauthorized {
		t.Errorf("kasir jadi supervisor: %d", rec.Code)
	}
	if rec := approve(map[string]string{"supervisor": "owner", "password": "owner-pass-1", "action": "void"}); rec.Code != http.StatusUnauthorized {
		t.Errorf("owner approve: %d", rec.Code)
	}
	if rec := approve(map[string]string{"supervisor": "kepala", "action": "void"}); rec.Code != http.StatusBadRequest {
		t.Errorf("tanpa kredensial: %d", rec.Code)
	}
	if rec := approve(map[string]string{"supervisor": "kepala", "pin": "123456", "action": "hapus"}); rec.Code != http.StatusBadRequest {
		t.Errorf("aksi salah: %d", rec.Code)
	}
}

func TestApprovalPINBruteForceLocked(t *testing.T) {
	e := newEnv(t)
	kasir := e.login("kasir", "kasir-pass-1")
	for i := 0; i < maxFailures; i++ {
		e.do("POST", "/api/auth/supervisor-approval", kasir, map[string]string{"supervisor": "kepala", "pin": "111111", "action": "void"})
	}
	rec := e.do("POST", "/api/auth/supervisor-approval", kasir, map[string]string{"supervisor": "kepala", "pin": "123456", "action": "void"})
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("harus terkunci: %d", rec.Code)
	}
}

func TestStorePersistence(t *testing.T) {
	path := filepath.Join(t.TempDir(), "users.json")
	s1, err := NewStore(path)
	if err != nil {
		t.Fatal(err)
	}
	svc, _ := NewService(s1, testSecret)
	if err := svc.EnsureOwner("owner", "owner-pass-1"); err != nil {
		t.Fatal(err)
	}
	s2, err := NewStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := s2.ByUsername("owner"); !ok {
		t.Fatal("pengguna harus tersimpan")
	}
	svc2, _ := NewService(s2, testSecret)
	if err := svc2.EnsureOwner("owner", "lain-lain-123"); err != nil {
		t.Fatalf("EnsureOwner harus idempoten: %v", err)
	}
}

func TestSecretTooShort(t *testing.T) {
	store, _ := NewStore("")
	if _, err := NewService(store, "pendek"); err == nil {
		t.Fatal("secret pendek harus ditolak")
	}
}
