package report

import (
	"errors"
	"time"
)

// ValidationError dikembalikan untuk input yang tidak sah (HTTP 400).
type ValidationError string

func (e ValidationError) Error() string { return string(e) }

var ErrBranchNotFound = errors.New("cabang tidak ditemukan")

const (
	dateLayout = "2006-01-02"
	maxDays    = 366 // batas rentang agar satu permintaan tidak memindai seluruh riwayat
)

// Service memegang validasi parameter; agregasi ada di Store.
type Service struct{ store *Store }

func NewService(store *Store) *Service { return &Service{store: store} }

// Query adalah parameter laporan. From dan To berformat YYYY-MM-DD (tanggal UTC, keduanya inklusif).
// BranchID 0 = semua cabang. GroupBy kosong = day.
type Query struct {
	From, To string
	BranchID int64
	GroupBy  string
}

// Report adalah hasil laporan: total seluruh rentang dan rincian per kelompok.
type Report struct {
	From     string `json:"from"`
	To       string `json:"to"`
	BranchID int64  `json:"branch_id,omitempty"`
	GroupBy  string `json:"group_by"`
	Totals   Row    `json:"totals"`
	Rows     []Row  `json:"rows"`
}

func parseDate(label, s string) (time.Time, error) {
	t, err := time.Parse(dateLayout, s)
	if err != nil || t.Format(dateLayout) != s {
		return time.Time{}, ValidationError(label + " wajib diisi dengan format YYYY-MM-DD")
	}
	return t, nil
}

// Sales menyusun laporan penjualan untuk rentang tanggal.
func (s *Service) Sales(q Query) (Report, error) {
	if q.GroupBy == "" {
		q.GroupBy = GroupDay
	}
	if _, ok := groupSQL[q.GroupBy]; !ok {
		return Report{}, ValidationError("group_by harus day, branch, atau product")
	}
	from, err := parseDate("from", q.From)
	if err != nil {
		return Report{}, err
	}
	to, err := parseDate("to", q.To)
	if err != nil {
		return Report{}, err
	}
	if to.Before(from) {
		return Report{}, ValidationError("to tidak boleh sebelum from")
	}
	if to.Sub(from) >= maxDays*24*time.Hour {
		return Report{}, ValidationError("rentang tanggal maksimal 366 hari")
	}
	end := to.AddDate(0, 0, 1)
	if q.BranchID != 0 {
		var n int
		if err := s.store.db.QueryRow(`SELECT COUNT(*) FROM cabang WHERE id = ?`, q.BranchID).Scan(&n); err != nil {
			return Report{}, err
		}
		if n == 0 {
			return Report{}, ErrBranchNotFound
		}
	}
	totals, err := s.store.Totals(from, end, q.BranchID)
	if err != nil {
		return Report{}, err
	}
	rows, err := s.store.Grouped(q.GroupBy, from, end, q.BranchID)
	if err != nil {
		return Report{}, err
	}
	return Report{From: q.From, To: q.To, BranchID: q.BranchID, GroupBy: q.GroupBy, Totals: totals, Rows: rows}, nil
}
