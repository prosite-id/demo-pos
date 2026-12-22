package auth

import (
	"database/sql"
	"errors"
	"strings"
)

var (
	ErrUsernameTaken    = errors.New("username sudah dipakai")
	ErrUserNotFound     = errors.New("pengguna tidak ditemukan")
	ErrLastOwner        = errors.New("harus tersisa minimal satu Owner aktif")
	ErrBranchNotFound   = errors.New("cabang tidak ditemukan")
	ErrTransaksiInvalid = errors.New("transaksi tidak ditemukan atau tidak bisa di-void/refund")
)

// User adalah akun staf pada tabel pengguna. Hash tidak pernah dikirim lewat API (lihat UserView).
type User struct {
	ID           int64
	Username     string
	Name         string
	Role         Role
	BranchID     int64 // 0 = tanpa cabang (Owner)
	PasswordHash string
	PINHash      string
	Active       bool
	TokenVer     int64
}

// Store menyimpan pengguna di tabel pengguna (skema di db/migrations).
type Store struct{ db *sql.DB }

func NewStore(conn *sql.DB) *Store { return &Store{db: conn} }

const userCols = `id, COALESCE(cabang_id, 0), nama, username, sandi_hash, COALESCE(pin_hash, ''), peran, aktif, token_versi`

type scanner interface{ Scan(...any) error }

func scanUser(s scanner) (User, error) {
	var u User
	var role string
	var active int
	err := s.Scan(&u.ID, &u.BranchID, &u.Name, &u.Username, &u.PasswordHash, &u.PINHash, &role, &active, &u.TokenVer)
	u.Role, u.Active = Role(role), active == 1
	return u, err
}

func nullInt(v int64) any {
	if v == 0 {
		return nil
	}
	return v
}

func nullStr(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// Create menambah pengguna baru; ID dibuat oleh basis data.
func (s *Store) Create(u User) (User, error) {
	if u.BranchID != 0 {
		if ok, err := s.branchExists(s.db, u.BranchID); err != nil {
			return User{}, err
		} else if !ok {
			return User{}, ErrBranchNotFound
		}
	}
	res, err := s.db.Exec(
		`INSERT INTO pengguna (cabang_id, nama, username, sandi_hash, pin_hash, peran, aktif) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		nullInt(u.BranchID), u.Name, u.Username, u.PasswordHash, nullStr(u.PINHash), string(u.Role), boolInt(u.Active))
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE constraint failed: pengguna.username") {
			return User{}, ErrUsernameTaken
		}
		return User{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return User{}, err
	}
	u.ID = id
	return u, nil
}

func (s *Store) ByID(id int64) (User, bool) {
	u, err := scanUser(s.db.QueryRow(`SELECT `+userCols+` FROM pengguna WHERE id = ?`, id))
	return u, err == nil
}

func (s *Store) ByUsername(name string) (User, bool) {
	u, err := scanUser(s.db.QueryRow(`SELECT `+userCols+` FROM pengguna WHERE username = ?`, normUsername(name)))
	return u, err == nil
}

func (s *Store) List() ([]User, error) {
	rows, err := s.db.Query(`SELECT ` + userCols + ` FROM pengguna ORDER BY username`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []User
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

type queryer interface {
	QueryRow(string, ...any) *sql.Row
}

func (s *Store) branchExists(q queryer, id int64) (bool, error) {
	var n int
	err := q.QueryRow(`SELECT COUNT(*) FROM cabang WHERE id = ? AND aktif = 1`, id).Scan(&n)
	return n == 1, err
}

// Update mengubah profil pengguna (nama, peran, cabang, status aktif) dalam satu transaksi.
// Hasil akhir yang tidak menyisakan Owner aktif ditolak dengan ErrLastOwner.
func (s *Store) Update(id int64, mutate func(*User) error) (User, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return User{}, err
	}
	defer tx.Rollback()
	u, err := scanUser(tx.QueryRow(`SELECT `+userCols+` FROM pengguna WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, ErrUserNotFound
	} else if err != nil {
		return User{}, err
	}
	before := u
	if err := mutate(&u); err != nil {
		return User{}, err
	}
	// Cabang hanya diperiksa bila diganti: akun di cabang yang sudah ditutup tetap harus bisa dicabut aksesnya.
	if u.BranchID != 0 && u.BranchID != before.BranchID {
		if ok, err := s.branchExists(tx, u.BranchID); err != nil {
			return User{}, err
		} else if !ok {
			return User{}, ErrBranchNotFound
		}
	}
	if before.Role == RoleOwner && before.Active && (u.Role != RoleOwner || !u.Active) {
		var others int
		if err := tx.QueryRow(`SELECT COUNT(*) FROM pengguna WHERE peran = 'owner' AND aktif = 1 AND id <> ?`, id).Scan(&others); err != nil {
			return User{}, err
		}
		if others == 0 {
			return User{}, ErrLastOwner
		}
	}
	if u.TokenVer == before.TokenVer && (!u.Active && before.Active || u.PasswordHash != before.PasswordHash) {
		u.TokenVer++
	}
	_, err = tx.Exec(
		`UPDATE pengguna SET cabang_id = ?, nama = ?, sandi_hash = ?, pin_hash = ?, peran = ?, aktif = ?, token_versi = ? WHERE id = ?`,
		nullInt(u.BranchID), u.Name, u.PasswordHash, nullStr(u.PINHash), string(u.Role), boolInt(u.Active), u.TokenVer, id)
	if err != nil {
		return User{}, err
	}
	return u, tx.Commit()
}

// ReplaceHash mengganti hash kata sandi (atau PIN) tanpa mencabut token, hanya bila hash lama masih sama.
// Dipakai untuk menaikkan iterasi hash saat login berhasil.
func (s *Store) ReplaceHash(id int64, pin bool, old, replacement string) error {
	col := "sandi_hash"
	if pin {
		col = "pin_hash"
	}
	_, err := s.db.Exec(`UPDATE pengguna SET `+col+` = ? WHERE id = ? AND `+col+` = ?`, replacement, id, old)
	return err
}

// TransaksiInfo mengembalikan cabang dan status transaksi; ok=false bila tidak ada.
func (s *Store) TransaksiInfo(id int64) (branchID int64, status string, ok bool, err error) {
	err = s.db.QueryRow(`SELECT cabang_id, status FROM transaksi WHERE id = ?`, id).Scan(&branchID, &status)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, "", false, nil
	}
	return branchID, status, err == nil, err
}

// ConsumeApproval menandai jti sebagai terpakai. Mengembalikan false bila sudah pernah dipakai.
func (s *Store) ConsumeApproval(jti string, exp, now int64) (bool, error) {
	if _, err := s.db.Exec(`DELETE FROM approval_terpakai WHERE kedaluwarsa < ?`, now); err != nil {
		return false, err
	}
	res, err := s.db.Exec(`INSERT OR IGNORE INTO approval_terpakai (jti, kedaluwarsa) VALUES (?, ?)`, jti, exp)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}
