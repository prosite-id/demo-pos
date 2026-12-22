package auth

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"sort"
	"strings"
	"sync"
)

var (
	ErrUsernameTaken = errors.New("username sudah dipakai")
	ErrUserNotFound  = errors.New("pengguna tidak ditemukan")
)

// User adalah akun staf. Hash tersimpan di berkas JSON tetapi tidak pernah dikirim lewat API (lihat UserView).
type User struct {
	ID           string `json:"id"`
	Username     string `json:"username"`
	Name         string `json:"name"`
	Role         Role   `json:"role"`
	BranchID     string `json:"branch_id,omitempty"`
	PasswordHash string `json:"password_hash"`
	PINHash      string `json:"pin_hash,omitempty"`
	Active       bool   `json:"active"`
}

// Store menyimpan pengguna di memori; bila path diisi, setiap perubahan ditulis ke berkas JSON.
type Store struct {
	mu    sync.RWMutex
	users map[string]User
	path  string
}

// NewStore membuka store. path kosong berarti hanya memori.
func NewStore(path string) (*Store, error) {
	s := &Store{users: map[string]User{}, path: path}
	if path == "" {
		return s, nil
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	var list []User
	if err := json.Unmarshal(data, &list); err != nil {
		return nil, err
	}
	for _, u := range list {
		s.users[u.ID] = u
	}
	return s, nil
}

func normUsername(name string) string { return strings.ToLower(strings.TrimSpace(name)) }

func newID() (string, error) {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// Create menambah pengguna baru; ID dibuat di sini.
func (s *Store) Create(u User) (User, error) {
	u.Username = normUsername(u.Username)
	id, err := newID()
	if err != nil {
		return User{}, err
	}
	u.ID = id
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, other := range s.users {
		if other.Username == u.Username {
			return User{}, ErrUsernameTaken
		}
	}
	s.users[u.ID] = u
	if err := s.saveLocked(); err != nil {
		delete(s.users, u.ID)
		return User{}, err
	}
	return u, nil
}

func (s *Store) ByID(id string) (User, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	u, ok := s.users[id]
	return u, ok
}

func (s *Store) ByUsername(name string) (User, bool) {
	name = normUsername(name)
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, u := range s.users {
		if u.Username == name {
			return u, true
		}
	}
	return User{}, false
}

func (s *Store) List() []User {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]User, 0, len(s.users))
	for _, u := range s.users {
		out = append(out, u)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Username < out[j].Username })
	return out
}

// Deactivate menonaktifkan akun; token yang sudah terbit ikut tidak berlaku.
func (s *Store) Deactivate(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	u, ok := s.users[id]
	if !ok {
		return ErrUserNotFound
	}
	u.Active = false
	s.users[id] = u
	return s.saveLocked()
}

func (s *Store) saveLocked() error {
	if s.path == "" {
		return nil
	}
	list := make([]User, 0, len(s.users))
	for _, u := range s.users {
		list = append(list, u)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Username < list[j].Username })
	data, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}
