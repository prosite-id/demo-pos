package auth

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"sync"
	"time"
)

var (
	ErrInvalidCredentials = errors.New("username atau kredensial salah")
	ErrLocked             = errors.New("terlalu banyak percobaan gagal, coba lagi nanti")
	ErrInvalidToken       = errors.New("token tidak valid atau kedaluwarsa")
	ErrSelfDeactivate     = errors.New("tidak bisa menonaktifkan akun sendiri")
)

// ValidationError dikembalikan untuk input yang tidak sah (HTTP 400).
type ValidationError string

func (e ValidationError) Error() string { return string(e) }

const (
	tokenAccess   = "access"
	tokenApproval = "approval"

	AccessTTL   = 12 * time.Hour  // satu hari kerja/shift
	ApprovalTTL = 2 * time.Minute // persetujuan void/refund berlaku singkat

	maxFailures = 5
	lockoutTime = 5 * time.Minute

	MinSecretLen   = 32
	minPasswordLen = 8
)

var (
	usernameRe = regexp.MustCompile(`^[a-z0-9._-]{3,32}$`)
	pinRe      = regexp.MustCompile(`^[0-9]{4,8}$`)
)

// Aksi yang bisa disetujui supervisor.
const (
	ActionVoid   = "void"
	ActionRefund = "refund"
)

type claims struct {
	Typ string `json:"typ"`
	Sub string `json:"sub"`           // pengguna yang dikenali token
	Req string `json:"req,omitempty"` // approval: kasir yang mengajukan
	Act string `json:"act,omitempty"` // approval: void/refund
	Exp int64  `json:"exp"`
}

type failure struct {
	count int
	until time.Time
}

// Service memegang logika autentikasi dan otorisasi.
type Service struct {
	store     *Store
	secret    []byte
	now       func() time.Time
	dummyHash string // dipakai agar waktu respons sama untuk akun yang tidak ada

	mu       sync.Mutex
	failures map[string]*failure
}

func NewService(store *Store, secret string) (*Service, error) {
	if len(secret) < MinSecretLen {
		return nil, errors.New("AUTH_SECRET minimal 32 karakter")
	}
	dummy, err := hashSecret("dummy")
	if err != nil {
		return nil, err
	}
	return &Service{
		store:     store,
		secret:    []byte(secret),
		now:       time.Now,
		dummyHash: dummy,
		failures:  map[string]*failure{},
	}, nil
}

// NewUser adalah input pembuatan akun.
type NewUser struct {
	Username string `json:"username"`
	Name     string `json:"name"`
	Role     Role   `json:"role"`
	BranchID string `json:"branch_id"`
	Password string `json:"password"`
	PIN      string `json:"pin"`
}

func (s *Service) CreateUser(in NewUser) (User, error) {
	username := normUsername(in.Username)
	switch {
	case !usernameRe.MatchString(username):
		return User{}, ValidationError("username 3-32 karakter: huruf kecil, angka, titik, garis bawah, atau strip")
	case strings.TrimSpace(in.Name) == "":
		return User{}, ValidationError("nama wajib diisi")
	case !in.Role.Valid():
		return User{}, ValidationError("peran harus kasir, kepala_toko, atau owner")
	case len(in.Password) < minPasswordLen:
		return User{}, ValidationError("kata sandi minimal 8 karakter")
	}
	u := User{
		Username: username,
		Name:     strings.TrimSpace(in.Name),
		Role:     in.Role,
		BranchID: strings.TrimSpace(in.BranchID),
		Active:   true,
	}
	if in.PIN != "" {
		if !in.Role.Can(PermVoidApprove) {
			return User{}, ValidationError("PIN hanya untuk peran yang dapat menyetujui void/refund")
		}
		if !pinRe.MatchString(in.PIN) {
			return User{}, ValidationError("PIN harus 4-8 digit angka")
		}
		h, err := hashSecret(in.PIN)
		if err != nil {
			return User{}, err
		}
		u.PINHash = h
	}
	h, err := hashSecret(in.Password)
	if err != nil {
		return User{}, err
	}
	u.PasswordHash = h
	return s.store.Create(u)
}

// EnsureOwner membuat akun Owner awal bila username itu belum ada (bootstrap dari environment).
func (s *Service) EnsureOwner(username, password string) error {
	if _, ok := s.store.ByUsername(username); ok {
		return nil
	}
	_, err := s.CreateUser(NewUser{Username: username, Name: "Owner", Role: RoleOwner, Password: password})
	return err
}

func (s *Service) DeactivateUser(actor User, id string) error {
	if actor.ID == id {
		return ErrSelfDeactivate
	}
	return s.store.Deactivate(id)
}

func (s *Service) ListUsers() []User { return s.store.List() }

// Login memverifikasi username + kata sandi dan menerbitkan token akses.
func (s *Service) Login(username, password string) (string, time.Time, User, error) {
	key := "login:" + normUsername(username)
	if s.locked(key) {
		return "", time.Time{}, User{}, ErrLocked
	}
	u, ok := s.store.ByUsername(username)
	hash := s.dummyHash
	if ok {
		hash = u.PasswordHash
	}
	if !checkSecret(password, hash) || !ok || !u.Active {
		s.fail(key)
		return "", time.Time{}, User{}, ErrInvalidCredentials
	}
	s.reset(key)
	exp := s.now().Add(AccessTTL)
	tok, err := s.sign(claims{Typ: tokenAccess, Sub: u.ID, Exp: exp.Unix()})
	return tok, exp, u, err
}

// Authenticate mengubah token akses menjadi pengguna aktif. Peran dibaca dari store, bukan dari token,
// sehingga perubahan/penonaktifan akun langsung berlaku.
func (s *Service) Authenticate(token string) (User, error) {
	c, err := s.verify(token, tokenAccess)
	if err != nil {
		return User{}, err
	}
	u, ok := s.store.ByID(c.Sub)
	if !ok || !u.Active {
		return User{}, ErrInvalidToken
	}
	return u, nil
}

// Approve memverifikasi supervisor (Kepala Toko) lewat PIN atau kata sandi dan menerbitkan token
// persetujuan singkat yang terikat pada kasir pemohon dan aksinya. Bila pin kosong dipakai password.
func (s *Service) Approve(requester User, supervisor, pin, password, action string) (string, time.Time, error) {
	if action != ActionVoid && action != ActionRefund {
		return "", time.Time{}, ValidationError("action harus void atau refund")
	}
	if (pin == "") == (password == "") {
		return "", time.Time{}, ValidationError("isi salah satu: pin atau password supervisor")
	}
	key := "approve:" + normUsername(supervisor)
	if s.locked(key) {
		return "", time.Time{}, ErrLocked
	}
	sup, ok := s.store.ByUsername(supervisor)
	hash, secret := s.dummyHash, pin+password
	if ok {
		hash = sup.PasswordHash
		if pin != "" {
			hash = sup.PINHash
		}
	}
	if hash == "" {
		hash = s.dummyHash
		ok = false
	}
	valid := checkSecret(secret, hash) && ok && sup.Active &&
		sup.Role.Can(PermVoidApprove) && sup.ID != requester.ID &&
		(sup.BranchID == "" || requester.BranchID == "" || sup.BranchID == requester.BranchID)
	if !valid {
		s.fail(key)
		return "", time.Time{}, ErrInvalidCredentials
	}
	s.reset(key)
	exp := s.now().Add(ApprovalTTL)
	tok, err := s.sign(claims{Typ: tokenApproval, Sub: sup.ID, Req: requester.ID, Act: action, Exp: exp.Unix()})
	return tok, exp, err
}

// VerifyApproval dipakai endpoint void/refund: mengembalikan supervisor bila token sah untuk
// kasir dan aksi tersebut dan supervisor masih aktif berwenang.
func (s *Service) VerifyApproval(token string, requester User, action string) (User, error) {
	c, err := s.verify(token, tokenApproval)
	if err != nil || c.Req != requester.ID || c.Act != action {
		return User{}, ErrInvalidToken
	}
	sup, ok := s.store.ByID(c.Sub)
	if !ok || !sup.Active || !sup.Role.Can(PermVoidApprove) {
		return User{}, ErrInvalidToken
	}
	return sup, nil
}

func (s *Service) sign(c claims) (string, error) {
	payload, err := json.Marshal(c)
	if err != nil {
		return "", err
	}
	body := base64.RawURLEncoding.EncodeToString(payload)
	return body + "." + base64.RawURLEncoding.EncodeToString(s.mac(body)), nil
}

func (s *Service) verify(token, typ string) (claims, error) {
	body, sig, ok := strings.Cut(token, ".")
	if !ok {
		return claims{}, ErrInvalidToken
	}
	got, err := base64.RawURLEncoding.DecodeString(sig)
	if err != nil || !hmac.Equal(got, s.mac(body)) {
		return claims{}, ErrInvalidToken
	}
	raw, err := base64.RawURLEncoding.DecodeString(body)
	if err != nil {
		return claims{}, ErrInvalidToken
	}
	var c claims
	if err := json.Unmarshal(raw, &c); err != nil || c.Typ != typ || s.now().Unix() >= c.Exp {
		return claims{}, ErrInvalidToken
	}
	return c, nil
}

func (s *Service) mac(body string) []byte {
	m := hmac.New(sha256.New, s.secret)
	m.Write([]byte(body))
	return m.Sum(nil)
}

func (s *Service) locked(key string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	f := s.failures[key]
	return f != nil && s.now().Before(f.until)
}

func (s *Service) fail(key string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f := s.failures[key]
	if f == nil {
		f = &failure{}
		s.failures[key] = f
	}
	f.count++
	if f.count >= maxFailures {
		f.until = s.now().Add(lockoutTime)
		f.count = 0
	}
}

func (s *Service) reset(key string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.failures, key)
}
