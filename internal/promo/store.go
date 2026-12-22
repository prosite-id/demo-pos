// Package promo mengelola promo/diskon otomatis (tabel promo) dan menghitung potongannya per baris
// penjualan. Promo hanya dikelola Owner; kasir tidak pernah mengisi diskon sendiri.
package promo

import (
	"database/sql"
	"errors"
	"time"
)

var ErrNotFound = errors.New("promo tidak ditemukan")

// Jenis promo (nilai kolom promo.jenis).
const (
	TypePercent = "persen"  // nilai = persen potongan dari nilai baris (1-100)
	TypeNominal = "nominal" // nilai = rupiah potongan per satuan barang
)

// Promo adalah satu aturan diskon. ProductID nil = semua produk; BranchID nil = semua cabang.
// Periode StartDate-EndDate (YYYY-MM-DD, WIB) berlaku inklusif.
type Promo struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	Type      string `json:"type"`
	Value     int64  `json:"value"`
	ProductID *int64 `json:"product_id"`
	BranchID  *int64 `json:"branch_id"`
	StartDate string `json:"start_date"`
	EndDate   string `json:"end_date"`
	Active    bool   `json:"active"`
}

// ListFilter membatasi daftar promo. RunningOn (YYYY-MM-DD) tidak kosong = hanya promo aktif yang
// periodenya mencakup tanggal itu. BranchID > 0 = hanya promo untuk semua cabang atau cabang itu.
type ListFilter struct {
	RunningOn     string
	BranchID      int64
	Limit, Offset int
}

var wib = time.FixedZone("WIB", 7*60*60)

// Today adalah tanggal hari ini menurut WIB (YYYY-MM-DD), patokan periode promo.
func Today() string { return time.Now().In(wib).Format("2006-01-02") }

// Store menyimpan promo (skema di db/migrations).
type Store struct{ db *sql.DB }

func NewStore(conn *sql.DB) *Store { return &Store{db: conn} }

type scanner interface{ Scan(...any) error }

const cols = `id, nama, jenis, nilai, produk_id, cabang_id, mulai, selesai, aktif`

func scanPromo(r scanner) (Promo, error) {
	var p Promo
	var product, branch sql.NullInt64
	var active int
	err := r.Scan(&p.ID, &p.Name, &p.Type, &p.Value, &product, &branch, &p.StartDate, &p.EndDate, &active)
	if product.Valid {
		p.ProductID = &product.Int64
	}
	if branch.Valid {
		p.BranchID = &branch.Int64
	}
	p.Active = active == 1
	return p, err
}

// List mengembalikan satu halaman promo (terbaru dulu) beserta jumlah total yang cocok.
func (s *Store) List(f ListFilter) ([]Promo, int, error) {
	where, args := ` WHERE 1 = 1`, []any{}
	if f.RunningOn != "" {
		where += ` AND aktif = 1 AND mulai <= ? AND selesai >= ?`
		args = append(args, f.RunningOn, f.RunningOn)
	}
	if f.BranchID > 0 {
		where += ` AND (cabang_id IS NULL OR cabang_id = ?)`
		args = append(args, f.BranchID)
	}
	var total int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM promo`+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := s.db.Query(`SELECT `+cols+` FROM promo`+where+` ORDER BY id DESC LIMIT ? OFFSET ?`,
		append(args, f.Limit, f.Offset)...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []Promo{}
	for rows.Next() {
		p, err := scanPromo(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, p)
	}
	return out, total, rows.Err()
}

func (s *Store) Get(id int64) (Promo, error) {
	p, err := scanPromo(s.db.QueryRow(`SELECT `+cols+` FROM promo WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return Promo{}, ErrNotFound
	}
	return p, err
}

func (s *Store) exists(table string, id int64) (bool, error) {
	var one int
	err := s.db.QueryRow(`SELECT 1 FROM `+table+` WHERE id = ?`, id).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

// ProductExists dan BranchExists dipakai service untuk menolak rujukan yang tidak ada dengan pesan jelas.
func (s *Store) ProductExists(id int64) (bool, error) { return s.exists("produk", id) }
func (s *Store) BranchExists(id int64) (bool, error)  { return s.exists("cabang", id) }

func (s *Store) Create(p Promo) (Promo, error) {
	res, err := s.db.Exec(`INSERT INTO promo (nama, jenis, nilai, produk_id, cabang_id, mulai, selesai)
		VALUES (?, ?, ?, ?, ?, ?, ?)`, p.Name, p.Type, p.Value, p.ProductID, p.BranchID, p.StartDate, p.EndDate)
	if err != nil {
		return Promo{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return Promo{}, err
	}
	return s.Get(id)
}

// Update menimpa nama, jenis, nilai, dan periode. Cakupan produk/cabang tidak berubah.
func (s *Store) Update(p Promo) (Promo, error) {
	res, err := s.db.Exec(`UPDATE promo SET nama = ?, jenis = ?, nilai = ?, mulai = ?, selesai = ? WHERE id = ?`,
		p.Name, p.Type, p.Value, p.StartDate, p.EndDate, p.ID)
	if err != nil {
		return Promo{}, err
	}
	if n, err := res.RowsAffected(); err != nil {
		return Promo{}, err
	} else if n == 0 {
		return Promo{}, ErrNotFound
	}
	return s.Get(p.ID)
}

// SetActive mengaktifkan/menonaktifkan promo. Promo tidak dihapus agar riwayat tetap utuh.
func (s *Store) SetActive(id int64, active bool) error {
	res, err := s.db.Exec(`UPDATE promo SET aktif = ? WHERE id = ?`, active, id)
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
