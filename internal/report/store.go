// Package report menyusun laporan omzet, HPP, dan laba kotor dari transaksi selesai, serta
// mengekspornya ke CSV dan Excel (xlsx). Hanya Owner yang boleh membukanya (report.view).
package report

import (
	"database/sql"
	"time"
)

// Pengelompokan baris laporan.
const (
	GroupDay     = "day"
	GroupBranch  = "branch"
	GroupProduct = "product"
)

// Row adalah satu baris laporan (atau total). Uang dalam rupiah bulat.
// GrossSales = jumlah × harga jual; NetSales = GrossSales − Discount (omzet bersih);
// COGS (HPP) = jumlah × harga beli yang disalin saat transaksi; GrossProfit = NetSales − COGS.
type Row struct {
	Key          string `json:"key"`
	Label        string `json:"label"`
	Transactions int64  `json:"transactions"`
	GrossSales   int64  `json:"gross_sales"`
	Discount     int64  `json:"discount"`
	NetSales     int64  `json:"net_sales"`
	COGS         int64  `json:"cogs"`
	GrossProfit  int64  `json:"gross_profit"`
}

// Store membaca agregat dari tabel transaksi dan transaksi_item.
type Store struct{ db *sql.DB }

func NewStore(conn *sql.DB) *Store { return &Store{db: conn} }

// groupSQL memetakan pengelompokan ke ekspresi kunci, label, dan join tambahan. Nilai ini konstanta
// internal (tidak pernah berasal dari input), jadi aman disambung ke SQL.
var groupSQL = map[string]struct{ key, label, join string }{
	GroupDay:     {`substr(t.dibuat_pada, 1, 10)`, `substr(t.dibuat_pada, 1, 10)`, ``},
	GroupBranch:  {`CAST(t.cabang_id AS TEXT)`, `c.nama`, ` JOIN cabang c ON c.id = t.cabang_id`},
	GroupProduct: {`p.sku`, `p.nama`, ` JOIN produk p ON p.id = i.produk_id`},
}

const aggregates = `COUNT(DISTINCT t.id), COALESCE(SUM(i.jumlah * i.harga_jual), 0),
	COALESCE(SUM(i.diskon), 0), COALESCE(SUM(i.jumlah * i.harga_beli), 0)`

const baseFrom = ` FROM transaksi t JOIN transaksi_item i ON i.transaksi_id = t.id`

// where menyaring transaksi selesai pada [from, to) menurut waktu UTC (kolom dibuat_pada). Transaksi
// ditahan, void, dan refund tidak dihitung.
func where(from, to time.Time, branchID int64) (string, []any) {
	w := ` WHERE t.status = 'selesai' AND t.dibuat_pada >= ? AND t.dibuat_pada < ?`
	args := []any{from.Format(time.RFC3339), to.Format(time.RFC3339)}
	if branchID != 0 {
		w += ` AND t.cabang_id = ?`
		args = append(args, branchID)
	}
	return w, args
}

func finish(r *Row) {
	r.NetSales = r.GrossSales - r.Discount
	r.GrossProfit = r.NetSales - r.COGS
}

// Totals menjumlahkan seluruh transaksi pada rentang (jumlah transaksi dihitung unik).
func (s *Store) Totals(from, to time.Time, branchID int64) (Row, error) {
	w, args := where(from, to, branchID)
	var r Row
	err := s.db.QueryRow(`SELECT `+aggregates+baseFrom+w, args...).Scan(&r.Transactions, &r.GrossSales, &r.Discount, &r.COGS)
	finish(&r)
	return r, err
}

// Grouped mengembalikan baris per hari, cabang, atau produk (urut menurut kunci).
func (s *Store) Grouped(group string, from, to time.Time, branchID int64) ([]Row, error) {
	g := groupSQL[group]
	w, args := where(from, to, branchID)
	rows, err := s.db.Query(`SELECT `+g.key+`, `+g.label+`, `+aggregates+baseFrom+g.join+w+
		` GROUP BY `+g.key+` ORDER BY `+g.key, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Row{}
	for rows.Next() {
		var r Row
		if err := rows.Scan(&r.Key, &r.Label, &r.Transactions, &r.GrossSales, &r.Discount, &r.COGS); err != nil {
			return nil, err
		}
		finish(&r)
		out = append(out, r)
	}
	return out, rows.Err()
}
