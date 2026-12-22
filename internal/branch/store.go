// Package branch mengelola cabang dan mesin kasir (tabel cabang dan mesin_kasir).
package branch

import (
	"database/sql"
	"errors"
	"strings"
)

var (
	ErrNotFound         = errors.New("cabang tidak ditemukan")
	ErrRegisterNotFound = errors.New("mesin kasir tidak ditemukan")
	ErrCodeTaken        = errors.New("kode sudah dipakai")
	ErrLastBranch       = errors.New("harus tersisa minimal satu cabang aktif")
	ErrOpenShift        = errors.New("cabang masih punya shift yang terbuka")
	ErrBranchInactive   = errors.New("cabang tidak aktif")
)

// Branch adalah satu cabang toko.
type Branch struct {
	ID      int64  `json:"id"`
	Code    string `json:"code"`
	Name    string `json:"name"`
	Address string `json:"address"`
	Active  bool   `json:"active"`
}

// Register adalah satu mesin kasir milik sebuah cabang.
type Register struct {
	ID       int64  `json:"id"`
	BranchID int64  `json:"branch_id"`
	Code     string `json:"code"`
	Name     string `json:"name"`
	Active   bool   `json:"active"`
}

// Store menyimpan cabang dan mesin kasir (skema di db/migrations).
type Store struct{ db *sql.DB }

func NewStore(conn *sql.DB) *Store { return &Store{db: conn} }

const (
	branchCols   = `id, kode, nama, alamat, aktif`
	registerCols = `id, cabang_id, kode, nama, aktif`
)

type scanner interface{ Scan(...any) error }

func scanBranch(s scanner) (Branch, error) {
	var b Branch
	var active int
	err := s.Scan(&b.ID, &b.Code, &b.Name, &b.Address, &active)
	b.Active = active == 1
	return b, err
}

func scanRegister(s scanner) (Register, error) {
	var r Register
	var active int
	err := s.Scan(&r.ID, &r.BranchID, &r.Code, &r.Name, &active)
	r.Active = active == 1
	return r, err
}

// isCodeTaken mengenali pelanggaran UNIQUE pada kode cabang atau kode mesin per cabang.
func isCodeTaken(err error) bool {
	if err == nil {
		return false
	}
	m := err.Error()
	return strings.Contains(m, "UNIQUE constraint failed: cabang.kode") ||
		strings.Contains(m, "UNIQUE constraint failed: mesin_kasir.cabang_id, mesin_kasir.kode")
}

// Branches mengembalikan semua cabang (urut kode), atau hanya cabang onlyID bila onlyID != 0.
func (s *Store) Branches(onlyID int64) ([]Branch, error) {
	rows, err := s.db.Query(`SELECT `+branchCols+` FROM cabang WHERE (? = 0 OR id = ?) ORDER BY kode`, onlyID, onlyID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Branch{}
	for rows.Next() {
		b, err := scanBranch(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

func (s *Store) Branch(id int64) (Branch, error) {
	b, err := scanBranch(s.db.QueryRow(`SELECT `+branchCols+` FROM cabang WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return Branch{}, ErrNotFound
	}
	return b, err
}

func (s *Store) CreateBranch(b Branch) (Branch, error) {
	res, err := s.db.Exec(`INSERT INTO cabang (kode, nama, alamat) VALUES (?, ?, ?)`, b.Code, b.Name, b.Address)
	if err != nil {
		if isCodeTaken(err) {
			return Branch{}, ErrCodeTaken
		}
		return Branch{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return Branch{}, err
	}
	return s.Branch(id)
}

// UpdateBranch mengubah nama dan/atau alamat dalam satu pernyataan; argumen nil tidak mengubah kolomnya.
func (s *Store) UpdateBranch(id int64, name, address *string) (Branch, error) {
	res, err := s.db.Exec(`UPDATE cabang SET nama = COALESCE(?, nama), alamat = COALESCE(?, alamat) WHERE id = ?`, name, address, id)
	if err != nil {
		return Branch{}, err
	}
	if n, err := res.RowsAffected(); err != nil {
		return Branch{}, err
	} else if n == 0 {
		return Branch{}, ErrNotFound
	}
	return s.Branch(id)
}

// SetBranchActive mengaktifkan/menonaktifkan cabang. Penonaktifan ditolak bila itu cabang aktif terakhir
// atau masih ada shift terbuka; syaratnya dicek di pernyataan UPDATE yang sama agar atomik.
func (s *Store) SetBranchActive(id int64, active bool) error {
	if active {
		res, err := s.db.Exec(`UPDATE cabang SET aktif = 1 WHERE id = ?`, id)
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil {
			return err
		} else if n == 0 {
			return ErrNotFound
		}
		return nil
	}
	res, err := s.db.Exec(`UPDATE cabang SET aktif = 0 WHERE id = ? AND aktif = 1
		AND EXISTS (SELECT 1 FROM cabang WHERE aktif = 1 AND id <> ?)
		AND NOT EXISTS (SELECT 1 FROM shift WHERE cabang_id = ? AND ditutup_pada IS NULL)`, id, id, id)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n == 1 {
		return err
	}
	b, err := s.Branch(id)
	if err != nil {
		return err
	}
	if !b.Active {
		return nil // sudah nonaktif
	}
	var open int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM shift WHERE cabang_id = ? AND ditutup_pada IS NULL`, id).Scan(&open); err != nil {
		return err
	}
	if open > 0 {
		return ErrOpenShift
	}
	return ErrLastBranch
}

// Registers mengembalikan mesin kasir sebuah cabang (urut kode); ErrNotFound bila cabangnya tidak ada.
func (s *Store) Registers(branchID int64) ([]Register, error) {
	if _, err := s.Branch(branchID); err != nil {
		return nil, err
	}
	rows, err := s.db.Query(`SELECT `+registerCols+` FROM mesin_kasir WHERE cabang_id = ? ORDER BY kode`, branchID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Register{}
	for rows.Next() {
		r, err := scanRegister(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Store) Register(id int64) (Register, error) {
	r, err := scanRegister(s.db.QueryRow(`SELECT `+registerCols+` FROM mesin_kasir WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return Register{}, ErrRegisterNotFound
	}
	return r, err
}

// CreateRegister menambah mesin pada cabang aktif; syarat cabang aktif dicek di INSERT yang sama.
func (s *Store) CreateRegister(branchID int64, code, name string) (Register, error) {
	res, err := s.db.Exec(`INSERT INTO mesin_kasir (cabang_id, kode, nama)
		SELECT id, ?, ? FROM cabang WHERE id = ? AND aktif = 1`, code, name, branchID)
	if err != nil {
		if isCodeTaken(err) {
			return Register{}, ErrCodeTaken
		}
		return Register{}, err
	}
	if n, err := res.RowsAffected(); err != nil {
		return Register{}, err
	} else if n == 0 {
		return Register{}, s.branchUnavailable(branchID)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return Register{}, err
	}
	return s.Register(id)
}

// branchUnavailable menjelaskan kenapa cabang tidak bisa dipakai: tidak ada atau nonaktif.
func (s *Store) branchUnavailable(branchID int64) error {
	if _, err := s.Branch(branchID); err != nil {
		return err
	}
	return ErrBranchInactive
}

func (s *Store) UpdateRegister(id int64, name string) (Register, error) {
	res, err := s.db.Exec(`UPDATE mesin_kasir SET nama = ? WHERE id = ?`, name, id)
	if err != nil {
		return Register{}, err
	}
	if n, err := res.RowsAffected(); err != nil {
		return Register{}, err
	} else if n == 0 {
		return Register{}, ErrRegisterNotFound
	}
	return s.Register(id)
}

// SetRegisterActive mengaktifkan/menonaktifkan mesin. Mengaktifkan hanya boleh di cabang yang aktif.
func (s *Store) SetRegisterActive(id int64, active bool) error {
	q, args := `UPDATE mesin_kasir SET aktif = 0 WHERE id = ?`, []any{id}
	if active {
		q = `UPDATE mesin_kasir SET aktif = 1 WHERE id = ? AND cabang_id IN (SELECT id FROM cabang WHERE aktif = 1)`
	}
	res, err := s.db.Exec(q, args...)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n == 1 {
		return err
	}
	if _, err := s.Register(id); err != nil {
		return err
	}
	return ErrBranchInactive
}
