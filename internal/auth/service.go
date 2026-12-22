package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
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

	// Batas percobaan sebelum terkunci.
	maxUserFailures = 5   // per (username, IP) dan per (pemohon, supervisor); kunci eskalatif
	maxIPFailures   = 100 // kegagalan login per IP (penyemprotan username); kunci tetap 5 menit

	MinSecretLen   = 32
	minPasswordLen = 8
	maxPasswordLen = 128
	maxUsernameLen = 32
	maxNameLen     = 200
)

var (
	usernameRe = regexp.MustCompile(`^[a-z0-9._-]{3,32}$`)
	pinRe      = regexp.MustCompile(`^[0-9]{6,8}$`)
)

// Aksi yang bisa disetujui supervisor.
const (
	ActionVoid   = "void"
	ActionRefund = "refund"
)

const statusTransaksiSelesai = "selesai"

type claims struct {
	Typ string `json:"typ"`
	Sub int64  `json:"sub"`           // pengguna yang dikenali token
	Ver int64  `json:"ver,omitempty"` // akses: versi token pengguna saat terbit
	Req int64  `json:"req,omitempty"` // approval: kasir yang mengajukan
	Act string `json:"act,omitempty"` // approval: void/refund
	Ref int64  `json:"ref,omitempty"` // approval: ID transaksi
	Jti string `json:"jti,omitempty"` // approval: ID sekali pakai
	Exp int64  `json:"exp"`
}

// LockedError dikembalikan saat percobaan ditolak karena kunci; RetryAfter = sisa waktu kunci.
type LockedError struct{ RetryAfter time.Duration }

func (e *LockedError) Error() string        { return ErrLocked.Error() }
func (e *LockedError) Is(target error) bool { return target == ErrLocked }

// Service memegang logika autentikasi dan otorisasi.
type Service struct {
	store     *Store
	secret    []byte
	now       func() time.Time
	dummyHash string // dipakai agar waktu respons sama untuk akun yang tidak ada
	lim       *limiter
	ipHeader  string // header IP klien dari reverse proxy tepercaya; kosong = pakai alamat koneksi
}

// SetClientIPHeader menetapkan header (mis. X-Forwarded-For atau X-Real-IP) yang diisi reverse proxy
// tepercaya sebagai sumber IP klien untuk pembatasan percobaan. Aktifkan HANYA bila server tidak bisa
// dijangkau langsung tanpa proxy itu, karena nilai header dipercaya apa adanya (entri terakhir untuk XFF).
func (s *Service) SetClientIPHeader(name string) { s.ipHeader = name }

func NewService(store *Store, secret string) (*Service, error) {
	if len(secret) < MinSecretLen {
		return nil, errors.New("AUTH_SECRET minimal 32 karakter")
	}
	dummy, err := hashSecret("dummy")
	if err != nil {
		return nil, err
	}
	s := &Service{store: store, secret: []byte(secret), now: time.Now, dummyHash: dummy}
	s.lim = newLimiter(func() time.Time { return s.now() })
	return s, nil
}

// NewUser adalah input pembuatan akun. Kasir dan Kepala Toko wajib punya BranchID; Owner tidak.
type NewUser struct {
	Username string `json:"username"`
	Name     string `json:"name"`
	Role     Role   `json:"role"`
	BranchID int64  `json:"branch_id"`
	Password string `json:"password"`
	PIN      string `json:"pin"`
}

func validName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > maxNameLen {
		return "", ValidationError("nama wajib diisi, maksimal 200 karakter")
	}
	return name, nil
}

func validPassword(p string) error {
	if len(p) < minPasswordLen || len(p) > maxPasswordLen {
		return ValidationError("kata sandi 8-128 karakter")
	}
	return nil
}

func validPIN(role Role, pin string) error {
	if !role.Can(PermVoidApprove) {
		return ValidationError("PIN hanya untuk peran yang dapat menyetujui void/refund")
	}
	if !pinRe.MatchString(pin) {
		return ValidationError("PIN harus 6-8 digit angka")
	}
	return nil
}

func validBranch(role Role, branchID int64) error {
	switch {
	case branchID < 0:
		return ValidationError("branch_id tidak valid")
	case role == RoleOwner && branchID != 0:
		return ValidationError("Owner tidak terikat cabang")
	case role != RoleOwner && branchID == 0:
		return ValidationError("branch_id wajib untuk kasir dan kepala_toko")
	}
	return nil
}

func (s *Service) CreateUser(in NewUser) (User, error) {
	username := normUsername(in.Username)
	if !usernameRe.MatchString(username) {
		return User{}, ValidationError("username 3-32 karakter: huruf kecil, angka, titik, garis bawah, atau strip")
	}
	name, err := validName(in.Name)
	if err != nil {
		return User{}, err
	}
	if !in.Role.Valid() {
		return User{}, ValidationError("peran harus kasir, kepala_toko, atau owner")
	}
	if err := validBranch(in.Role, in.BranchID); err != nil {
		return User{}, err
	}
	if err := validPassword(in.Password); err != nil {
		return User{}, err
	}
	u := User{Username: username, Name: name, Role: in.Role, BranchID: in.BranchID, Active: true}
	if in.PIN != "" {
		if err := validPIN(in.Role, in.PIN); err != nil {
			return User{}, err
		}
		if u.PINHash, err = hashSecret(in.PIN); err != nil {
			return User{}, err
		}
	}
	if u.PasswordHash, err = hashSecret(in.Password); err != nil {
		return User{}, err
	}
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

func (s *Service) ListUsers() ([]User, error) { return s.store.List() }

// UserPatch adalah perubahan parsial profil; field nil tidak diubah.
type UserPatch struct {
	Name     *string `json:"name"`
	Role     *Role   `json:"role"`
	BranchID *int64  `json:"branch_id"`
}

func (s *Service) UpdateUser(id int64, p UserPatch) (User, error) {
	return s.store.Update(id, func(u *User) error {
		if p.Name != nil {
			name, err := validName(*p.Name)
			if err != nil {
				return err
			}
			u.Name = name
		}
		if p.Role != nil {
			if !p.Role.Valid() {
				return ValidationError("peran harus kasir, kepala_toko, atau owner")
			}
			u.Role = *p.Role
		}
		if p.BranchID != nil {
			u.BranchID = *p.BranchID
		} else if u.Role == RoleOwner {
			u.BranchID = 0
		}
		if err := validBranch(u.Role, u.BranchID); err != nil {
			return err
		}
		if !u.Role.Can(PermVoidApprove) {
			u.PINHash = "" // PIN tidak berlaku lagi untuk peran ini
		}
		return nil
	})
}

func (s *Service) SetActive(actor User, id int64, active bool) error {
	if !active && actor.ID == id {
		return ErrSelfDeactivate
	}
	_, err := s.store.Update(id, func(u *User) error { u.Active = active; return nil })
	return err
}

// ResetCredentials mengganti kata sandi dan/atau PIN (oleh Owner), mencabut token lama bila sandi berubah,
// dan membuka kunci percobaan gagal akun itu.
func (s *Service) ResetCredentials(id int64, password, pin string) error {
	if password == "" && pin == "" {
		return ValidationError("isi password dan/atau pin")
	}
	if password != "" {
		if err := validPassword(password); err != nil {
			return err
		}
	}
	u, err := s.store.Update(id, func(u *User) error {
		if pin != "" {
			if err := validPIN(u.Role, pin); err != nil {
				return err
			}
			h, err := hashSecret(pin)
			if err != nil {
				return err
			}
			u.PINHash = h
		}
		if password != "" {
			h, err := hashSecret(password)
			if err != nil {
				return err
			}
			u.PasswordHash = h
		}
		return nil
	})
	if err == nil {
		s.lim.clearUser(u.Username)
	}
	return err
}

// Unlock membuka kunci percobaan gagal akun tanpa mengubah kredensial.
func (s *Service) Unlock(id int64) error {
	u, ok := s.store.ByID(id)
	if !ok {
		return ErrUserNotFound
	}
	s.lim.clearUser(u.Username)
	return nil
}

// ChangePassword mengganti kata sandi sendiri; semua token lama (termasuk yang dipakai) dicabut.
func (s *Service) ChangePassword(u User, current, next string) error {
	if err := validPassword(next); err != nil {
		return err
	}
	key := "pwd|" + u.Username
	if d := s.lim.reserve(key, maxUserFailures); d > 0 {
		return &LockedError{d}
	}
	if len(current) > maxPasswordLen || !checkSecret(current, u.PasswordHash) {
		return ErrInvalidCredentials
	}
	s.lim.reset(key)
	h, err := hashSecret(next)
	if err != nil {
		return err
	}
	_, err = s.store.Update(u.ID, func(x *User) error { x.PasswordHash = h; return nil })
	return err
}

// Logout mencabut semua token akses milik pengguna.
func (s *Service) Logout(u User) error {
	_, err := s.store.Update(u.ID, func(x *User) error { x.TokenVer++; return nil })
	return err
}

// UnlockIP membuka kunci login sebuah IP (jalur pemulihan oleh Owner yang sudah punya sesi).
func (s *Service) UnlockIP(ip string) { s.lim.clearIP(ip) }

// rehash menaikkan iterasi hash lama setelah verifikasi berhasil; gagal menulis tidak menggagalkan login.
func (s *Service) rehash(u User, pin bool, secret string) {
	old := u.PasswordHash
	if pin {
		old = u.PINHash
	}
	if !needsRehash(old) {
		return
	}
	if h, err := hashSecret(secret); err == nil {
		_ = s.store.ReplaceHash(u.ID, pin, old, h)
	}
}

// Login memverifikasi username + kata sandi dan menerbitkan token akses. ip dipakai untuk pembatasan
// percobaan per sumber, sehingga penyerang tidak bisa mengunci akun orang lain dari IP berbeda.
// Percobaan per (username, IP) dicadangkan secara atomik sebelum hashing yang lambat; kegagalan per IP
// dihitung terpisah dengan ambang lebih longgar dan kunci tetap 5 menit, dan login sukses mereset keduanya.
func (s *Service) Login(username, password, ip string) (string, time.Time, User, error) {
	username = normUsername(username)
	if len(username) > maxUsernameLen || len(password) > maxPasswordLen {
		return "", time.Time{}, User{}, ErrInvalidCredentials
	}
	keyUser, keyIP := "login|"+username+"|"+ip, "loginip|"+ip
	if d := s.lim.remaining(keyIP); d > 0 {
		return "", time.Time{}, User{}, &LockedError{d}
	}
	if d := s.lim.reserve(keyUser, maxUserFailures); d > 0 {
		return "", time.Time{}, User{}, &LockedError{d}
	}
	u, ok := s.store.ByUsername(username)
	hash := s.dummyHash
	if ok {
		hash = u.PasswordHash
	}
	if !checkSecret(password, hash) || !ok || !u.Active {
		s.lim.failFlat(keyIP, maxIPFailures)
		return "", time.Time{}, User{}, ErrInvalidCredentials
	}
	s.lim.reset(keyUser)
	s.lim.reset(keyIP)
	s.rehash(u, false, password)
	exp := s.now().Add(AccessTTL)
	tok, err := s.sign(claims{Typ: tokenAccess, Sub: u.ID, Ver: u.TokenVer, Exp: exp.Unix()})
	return tok, exp, u, err
}

// Authenticate mengubah token akses menjadi pengguna aktif. Peran dibaca dari basis data, bukan dari token,
// sehingga perubahan/penonaktifan akun, logout, dan reset sandi langsung berlaku.
func (s *Service) Authenticate(token string) (User, error) {
	c, err := s.verify(token, tokenAccess)
	if err != nil {
		return User{}, err
	}
	u, ok := s.store.ByID(c.Sub)
	if !ok || !u.Active || u.TokenVer != c.Ver {
		return User{}, ErrInvalidToken
	}
	return u, nil
}

// Approve memverifikasi supervisor (Kepala Toko) lewat PIN atau kata sandi dan menerbitkan token
// persetujuan sekali pakai yang terikat pada kasir pemohon, aksi, dan transaksi tertentu.
// Transaksi harus berstatus selesai dan berasal dari cabang kasir; supervisor harus dari cabang itu juga.
// Percobaan gagal dihitung per (pemohon, supervisor) sehingga satu kasir tidak bisa mengunci jalur
// persetujuan kasir lain.
func (s *Service) Approve(requester User, supervisor, pin, password, action string, transaksiID int64) (string, time.Time, error) {
	supervisor = normUsername(supervisor)
	if action != ActionVoid && action != ActionRefund {
		return "", time.Time{}, ValidationError("action harus void atau refund")
	}
	if transaksiID <= 0 {
		return "", time.Time{}, ValidationError("transaksi_id wajib diisi")
	}
	if (pin == "") == (password == "") {
		return "", time.Time{}, ValidationError("isi salah satu: pin atau password supervisor")
	}
	if len(supervisor) > maxUsernameLen || len(pin) > 8 || len(password) > maxPasswordLen {
		return "", time.Time{}, ValidationError("input terlalu panjang")
	}
	// Pemohon yang terkunci ditolak sebelum menyentuh basis data.
	key := "approve|" + strconv.FormatInt(requester.ID, 10) + "|" + supervisor
	if d := s.lim.remaining(key); d > 0 {
		return "", time.Time{}, &LockedError{d}
	}
	branch, status, found, err := s.store.TransaksiInfo(transaksiID)
	if err != nil {
		return "", time.Time{}, err
	}
	if !found || branch != requester.BranchID || status != statusTransaksiSelesai {
		return "", time.Time{}, ErrTransaksiInvalid
	}
	if d := s.lim.reserve(key, maxUserFailures); d > 0 { // atomik, sebelum hashing yang lambat
		return "", time.Time{}, &LockedError{d}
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
		hash, ok = s.dummyHash, false
	}
	valid := checkSecret(secret, hash) && ok && sup.Active &&
		sup.Role.Can(PermVoidApprove) && sup.ID != requester.ID && sup.BranchID == branch
	if !valid {
		return "", time.Time{}, ErrInvalidCredentials
	}
	s.lim.reset(key)
	s.rehash(sup, pin != "", secret)
	jti, err := newJTI()
	if err != nil {
		return "", time.Time{}, err
	}
	exp := s.now().Add(ApprovalTTL)
	tok, err := s.sign(claims{Typ: tokenApproval, Sub: sup.ID, Req: requester.ID, Act: action, Ref: transaksiID, Jti: jti, Exp: exp.Unix()})
	return tok, exp, err
}

// ConsumeApproval dipakai endpoint void/refund: memverifikasi token persetujuan untuk kasir, aksi, dan
// transaksi itu, lalu menghabiskannya (sekali pakai). Mengembalikan supervisor yang menyetujui.
func (s *Service) ConsumeApproval(token string, requester User, action string, transaksiID int64) (User, error) {
	c, err := s.verify(token, tokenApproval)
	if err != nil || c.Req != requester.ID || c.Act != action || c.Ref != transaksiID {
		return User{}, ErrInvalidToken
	}
	sup, ok := s.store.ByID(c.Sub)
	if !ok || !sup.Active || !sup.Role.Can(PermVoidApprove) || sup.BranchID != requester.BranchID {
		return User{}, ErrInvalidToken
	}
	fresh, err := s.store.ConsumeApproval(c.Jti, c.Exp, s.now().Unix())
	if err != nil {
		return User{}, err
	}
	if !fresh {
		return User{}, ErrInvalidToken
	}
	return sup, nil
}

func newJTI() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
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

func normUsername(name string) string { return strings.ToLower(strings.TrimSpace(name)) }
