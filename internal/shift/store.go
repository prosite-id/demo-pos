// Package shift mengelola buka/tutup shift kasir (tabel shift).
package shift

import (
	"database/sql"
	"errors"
	"strings"

	"app/internal/branch"
)

var (
	ErrNotFound         = errors.New("shift tidak ditemukan")
	ErrNoOpenShift      = errors.New("tidak ada shift terbuka")
	ErrRegisterNotFound = branch.ErrRegisterNotFound
	ErrRegisterInactive = errors.New("mesin kasir atau cabangnya tidak aktif")
	ErrCashierBusy      = errors.New("kasir sudah punya shift terbuka")
	ErrRegisterBusy     = errors.New("mesin kasir sedang dipakai shift lain")
	ErrAlreadyClosed    = errors.New("shift sudah ditutup")
	ErrHeldSales        = errors.New("masih ada transaksi ditahan di shift ini")
	ErrNotOwner         = errors.New("shift ini milik kasir lain")
)

// Shift adalah satu sesi kerja kasir pada satu mesin. Uang dalam rupiah (bilangan bulat).
// ExpectedCash = kas awal + pembayaran tunai transaksi selesai; Difference = kas akhir - ExpectedCash.
type Shift struct {
	ID           int64   `json:"id"`
	BranchID     int64   `json:"branch_id"`
	RegisterID   *int64  `json:"register_id"`
	CashierID    int64   `json:"cashier_id"`
	OpeningCash  int64   `json:"opening_cash"`
	ClosingCash  *int64  `json:"closing_cash"`
	ExpectedCash int64   `json:"expected_cash"`
	Difference   *int64  `json:"difference"`
	OpenedAt     string  `json:"opened_at"`
	ClosedAt     *string `json:"closed_at"`
}

// Store menyimpan shift (skema di db/migrations).
type Store struct{ db *sql.DB }

func NewStore(conn *sql.DB) *Store { return &Store{db: conn} }

const shiftCols = `s.id, s.cabang_id, s.mesin_kasir_id, s.kasir_id, s.kas_awal, s.kas_akhir, s.dibuka_pada, s.ditutup_pada,
	s.kas_awal + COALESCE((SELECT SUM(p.nominal) FROM pembayaran p JOIN transaksi t ON t.id = p.transaksi_id
		WHERE t.shift_id = s.id AND t.status = 'selesai' AND p.metode = 'tunai'), 0)`

type scanner interface{ Scan(...any) error }

func scanShift(r scanner) (Shift, error) {
	var s Shift
	var register, closing sql.NullInt64
	var closedAt sql.NullString
	err := r.Scan(&s.ID, &s.BranchID, &register, &s.CashierID, &s.OpeningCash, &closing, &s.OpenedAt, &closedAt, &s.ExpectedCash)
	if err != nil {
		return Shift{}, err
	}
	if register.Valid {
		s.RegisterID = &register.Int64
	}
	if closedAt.Valid {
		s.ClosedAt = &closedAt.String
	}
	if closing.Valid {
		s.ClosingCash = &closing.Int64
		d := closing.Int64 - s.ExpectedCash
		s.Difference = &d
	}
	return s, nil
}

func isUnique(err error, col string) bool {
	return err != nil && strings.Contains(err.Error(), "UNIQUE constraint failed: "+col)
}

type queryer interface {
	QueryRow(string, ...any) *sql.Row
}

// Shift mengembalikan satu shift menurut id.
func (s *Store) Shift(id int64) (Shift, error) { return s.shift(s.db, id) }

func (s *Store) shift(q queryer, id int64) (Shift, error) {
	sh, err := scanShift(q.QueryRow(`SELECT `+shiftCols+` FROM shift s WHERE s.id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return Shift{}, ErrNotFound
	}
	return sh, err
}

// Current mengembalikan shift terbuka milik kasir, atau ErrNoOpenShift.
func (s *Store) Current(cashierID int64) (Shift, error) {
	sh, err := scanShift(s.db.QueryRow(`SELECT `+shiftCols+` FROM shift s WHERE s.kasir_id = ? AND s.ditutup_pada IS NULL`, cashierID))
	if errors.Is(err, sql.ErrNoRows) {
		return Shift{}, ErrNoOpenShift
	}
	return sh, err
}

// Open membuka shift kasir pada mesin di cabang kasir. Syarat mesin dan cabang aktif dicek di INSERT yang
// sama agar atomik; batas satu shift terbuka per kasir dan per mesin dijaga indeks unik.
func (s *Store) Open(cashierID, branchID, registerID, openingCash int64) (Shift, error) {
	res, err := s.db.Exec(`INSERT INTO shift (cabang_id, kasir_id, mesin_kasir_id, kas_awal)
		SELECT m.cabang_id, ?, m.id, ? FROM mesin_kasir m JOIN cabang c ON c.id = m.cabang_id
		WHERE m.id = ? AND m.cabang_id = ? AND m.aktif = 1 AND c.aktif = 1`, cashierID, openingCash, registerID, branchID)
	switch {
	case isUnique(err, "shift.kasir_id"):
		return Shift{}, ErrCashierBusy
	case isUnique(err, "shift.mesin_kasir_id"):
		return Shift{}, ErrRegisterBusy
	case err != nil:
		return Shift{}, err
	}
	if n, err := res.RowsAffected(); err != nil {
		return Shift{}, err
	} else if n == 0 {
		return Shift{}, s.registerUnavailable(registerID, branchID)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return Shift{}, err
	}
	return s.Shift(id)
}

// registerUnavailable menjelaskan kenapa mesin tidak bisa dipakai. Mesin cabang lain disamarkan sebagai tidak ada.
func (s *Store) registerUnavailable(registerID, branchID int64) error {
	var cabang int64
	err := s.db.QueryRow(`SELECT cabang_id FROM mesin_kasir WHERE id = ?`, registerID).Scan(&cabang)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && cabang != branchID) {
		return ErrRegisterNotFound
	}
	if err != nil {
		return err
	}
	return ErrRegisterInactive
}

// Close menutup shift milik kasir dengan kas akhir hasil hitung. Penutupan (termasuk syarat tanpa transaksi
// ditahan) dan penghitungan kas yang diharapkan terjadi dalam satu transaksi basis data.
func (s *Store) Close(id, cashierID, closingCash int64) (Shift, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return Shift{}, err
	}
	defer tx.Rollback()
	res, err := tx.Exec(`UPDATE shift SET kas_akhir = ?, ditutup_pada = strftime('%Y-%m-%dT%H:%M:%SZ', 'now')
		WHERE id = ? AND kasir_id = ? AND ditutup_pada IS NULL
		AND NOT EXISTS (SELECT 1 FROM transaksi WHERE shift_id = shift.id AND status = 'ditahan')`, closingCash, id, cashierID)
	if err != nil {
		return Shift{}, err
	}
	if n, err := res.RowsAffected(); err != nil {
		return Shift{}, err
	} else if n == 0 {
		return Shift{}, s.closeRefused(tx, id, cashierID)
	}
	sh, err := s.shift(tx, id)
	if err != nil {
		return Shift{}, err
	}
	return sh, tx.Commit()
}

func (s *Store) closeRefused(q queryer, id, cashierID int64) error {
	var owner int64
	var closed sql.NullString
	err := q.QueryRow(`SELECT kasir_id, ditutup_pada FROM shift WHERE id = ?`, id).Scan(&owner, &closed)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return ErrNotFound
	case err != nil:
		return err
	case owner != cashierID:
		return ErrNotOwner
	case closed.Valid:
		return ErrAlreadyClosed
	}
	return ErrHeldSales
}
