// Package sale mengelola transaksi penjualan, transaksi ditahan (hold), dan pembayarannya
// (tabel transaksi, transaksi_item, pembayaran) beserta pengurangan stok cabang.
package sale

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"

	"app/internal/audit"
	"app/internal/promo"
)

var (
	ErrNotFound           = errors.New("transaksi tidak ditemukan")
	ErrNoOpenShift        = errors.New("tidak ada shift terbuka")
	ErrNotOwner           = errors.New("transaksi ini milik kasir lain")
	ErrNotHeld            = errors.New("transaksi tidak berstatus ditahan")
	ErrProductUnavailable = errors.New("produk tidak ditemukan atau tidak aktif")
	ErrNotCompleted       = errors.New("transaksi tidak berstatus selesai")
	ErrShiftClosed        = errors.New("shift transaksi sudah ditutup; void/refund hanya untuk shift terbuka")
)

// Status transaksi (nilai kolom transaksi.status).
const (
	StatusHeld      = "ditahan"
	StatusCompleted = "selesai"
	StatusVoid      = "void"
	StatusRefund    = "refund"
)

// Item adalah baris transaksi. Harga beli (HPP) disimpan di basis data tetapi tidak pernah dikirim ke klien.
type Item struct {
	ProductID int64  `json:"product_id"`
	SKU       string `json:"sku"`
	Name      string `json:"name"`
	Quantity  int64  `json:"quantity"`
	UnitPrice int64  `json:"unit_price"`
	Discount  int64  `json:"discount"`
	LineTotal int64  `json:"line_total"`
}

// Sale adalah satu transaksi. Uang dalam rupiah bulat. Payments untuk tunai berisi nominal bersih
// (setelah kembalian); Change hanya terisi pada respons yang baru melunasi transaksi.
type Sale struct {
	ID        int64     `json:"id"`
	Number    string    `json:"number"`
	BranchID  int64     `json:"branch_id"`
	ShiftID   int64     `json:"shift_id"`
	CashierID int64     `json:"cashier_id"`
	Status    string    `json:"status"`
	Subtotal  int64     `json:"subtotal"`
	Discount  int64     `json:"discount"`
	Total     int64     `json:"total"`
	CreatedAt string    `json:"created_at"`
	Items     []Item    `json:"items,omitempty"`
	Payments  []Payment `json:"payments,omitempty"`
	Change    *int64    `json:"change,omitempty"`
}

// ListFilter menyaring riwayat. Nol/kosong = tidak disaring.
type ListFilter struct {
	BranchID, CashierID int64
	Status              string
	Limit, Offset       int
}

// Store menyimpan transaksi (skema di db/migrations).
type Store struct{ db *sql.DB }

func NewStore(conn *sql.DB) *Store { return &Store{db: conn} }

type queryer interface {
	QueryRow(string, ...any) *sql.Row
	Query(string, ...any) (*sql.Rows, error)
}

type scanner interface{ Scan(...any) error }

const saleCols = `t.id, t.nomor, t.cabang_id, t.shift_id, t.kasir_id, t.status, t.subtotal, t.diskon, t.total, t.dibuat_pada`

func scanSale(r scanner) (Sale, error) {
	var s Sale
	err := r.Scan(&s.ID, &s.Number, &s.BranchID, &s.ShiftID, &s.CashierID, &s.Status, &s.Subtotal, &s.Discount, &s.Total, &s.CreatedAt)
	return s, err
}

// Sale mengembalikan satu transaksi lengkap dengan item dan pembayarannya.
func (s *Store) Sale(id int64) (Sale, error) { return s.sale(s.db, id) }

func (s *Store) sale(q queryer, id int64) (Sale, error) {
	sl, err := scanSale(q.QueryRow(`SELECT `+saleCols+` FROM transaksi t WHERE t.id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return Sale{}, ErrNotFound
	}
	if err != nil {
		return Sale{}, err
	}
	return sl, s.details(q, &sl)
}

func (s *Store) details(q queryer, sl *Sale) error {
	rows, err := q.Query(`SELECT i.produk_id, p.sku, p.nama, i.jumlah, i.harga_jual, i.diskon
		FROM transaksi_item i JOIN produk p ON p.id = i.produk_id WHERE i.transaksi_id = ? ORDER BY i.id`, sl.ID)
	if err != nil {
		return err
	}
	for rows.Next() {
		var it Item
		if err := rows.Scan(&it.ProductID, &it.SKU, &it.Name, &it.Quantity, &it.UnitPrice, &it.Discount); err != nil {
			rows.Close()
			return err
		}
		it.LineTotal = it.Quantity*it.UnitPrice - it.Discount
		sl.Items = append(sl.Items, it)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()

	rows, err = q.Query(`SELECT metode, nominal, referensi FROM pembayaran WHERE transaksi_id = ? ORDER BY id`, sl.ID)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var p Payment
		if err := rows.Scan(&p.Method, &p.Amount, &p.Reference); err != nil {
			return err
		}
		sl.Payments = append(sl.Payments, p)
	}
	return rows.Err()
}

// List mengembalikan satu halaman transaksi (terbaru dulu) tanpa rincian item, beserta jumlah total.
func (s *Store) List(f ListFilter) ([]Sale, int, error) {
	where, args := ` WHERE 1 = 1`, []any{}
	if f.BranchID != 0 {
		where += ` AND t.cabang_id = ?`
		args = append(args, f.BranchID)
	}
	if f.CashierID != 0 {
		where += ` AND t.kasir_id = ?`
		args = append(args, f.CashierID)
	}
	if f.Status != "" {
		where += ` AND t.status = ?`
		args = append(args, f.Status)
	}
	var total int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM transaksi t`+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := s.db.Query(`SELECT `+saleCols+` FROM transaksi t`+where+` ORDER BY t.id DESC LIMIT ? OFFSET ?`,
		append(args, f.Limit, f.Offset)...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []Sale{}
	for rows.Next() {
		sl, err := scanSale(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, sl)
	}
	return out, total, rows.Err()
}

// Held mengembalikan transaksi ditahan milik kasir (terbaru dulu), lengkap dengan itemnya.
func (s *Store) Held(cashierID int64) ([]Sale, error) {
	list, _, err := s.List(ListFilter{CashierID: cashierID, Status: StatusHeld, Limit: maxItems})
	if err != nil {
		return nil, err
	}
	for i := range list {
		if err := s.details(s.db, &list[i]); err != nil {
			return nil, err
		}
	}
	return list, nil
}

// Sell mencatat penjualan lunas dalam satu transaksi basis data: header, item, pembayaran, dan stok.
// Pernyataan pertama adalah penulisan agar kunci tulis diambil di awal (tanpa SQLITE_BUSY saat upgrade).
func (s *Store) Sell(cashierID int64, lines []Line, pays []Payment) (Sale, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return Sale{}, err
	}
	defer tx.Rollback()
	id, err := openSale(tx, cashierID, StatusCompleted)
	if err != nil {
		return Sale{}, err
	}
	total, err := addItems(tx, id, lines)
	if err != nil {
		return Sale{}, err
	}
	change, err := finish(tx, id, total, pays)
	if err != nil {
		return Sale{}, err
	}
	return s.committed(tx, id, &change)
}

// Hold menahan keranjang (status ditahan). Tidak ada pembayaran dan stok belum berkurang.
func (s *Store) Hold(cashierID int64, lines []Line) (Sale, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return Sale{}, err
	}
	defer tx.Rollback()
	id, err := openSale(tx, cashierID, StatusHeld)
	if err != nil {
		return Sale{}, err
	}
	if _, err := addItems(tx, id, lines); err != nil {
		return Sale{}, err
	}
	return s.committed(tx, id, nil)
}

// Pay melunasi transaksi ditahan milik kasir selama shiftnya masih terbuka. Harga item tetap harga saat ditahan.
func (s *Store) Pay(id, cashierID int64, pays []Payment) (Sale, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return Sale{}, err
	}
	defer tx.Rollback()
	res, err := tx.Exec(`UPDATE transaksi SET status = ? WHERE id = ? AND kasir_id = ? AND status = ?
		AND EXISTS (SELECT 1 FROM shift s WHERE s.id = transaksi.shift_id AND s.ditutup_pada IS NULL)`,
		StatusCompleted, id, cashierID, StatusHeld)
	if err != nil {
		return Sale{}, err
	}
	if n, err := res.RowsAffected(); err != nil {
		return Sale{}, err
	} else if n == 0 {
		return Sale{}, payRefused(tx, id, cashierID)
	}
	var total int64
	if err := tx.QueryRow(`SELECT total FROM transaksi WHERE id = ?`, id).Scan(&total); err != nil {
		return Sale{}, err
	}
	change, err := finish(tx, id, total, pays)
	if err != nil {
		return Sale{}, err
	}
	return s.committed(tx, id, &change)
}

func payRefused(q queryer, id, cashierID int64) error {
	var owner int64
	var status string
	err := q.QueryRow(`SELECT kasir_id, status FROM transaksi WHERE id = ?`, id).Scan(&owner, &status)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return ErrNotFound
	case err != nil:
		return err
	case owner != cashierID:
		return ErrNotOwner
	case status != StatusHeld:
		return ErrNotHeld
	}
	return ErrNoOpenShift
}

// Reversible memeriksa (tanpa mengubah apa pun) bahwa transaksi boleh di-void/refund oleh kasir:
// milik kasir itu, berstatus selesai, dan shiftnya masih terbuka. Kas shift yang diharapkan dihitung dari
// transaksi selesai, jadi shift yang sudah ditutup tidak boleh berubah selisihnya.
func (s *Store) Reversible(id, cashierID int64) error { return reversible(s.db, id, cashierID) }

func reversible(q queryer, id, cashierID int64) error {
	var owner int64
	var status string
	var open bool
	err := q.QueryRow(`SELECT t.kasir_id, t.status, sh.ditutup_pada IS NULL
		FROM transaksi t JOIN shift sh ON sh.id = t.shift_id WHERE t.id = ?`, id).Scan(&owner, &status, &open)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return ErrNotFound
	case err != nil:
		return err
	case owner != cashierID:
		return ErrNotOwner
	case status != StatusCompleted:
		return ErrNotCompleted
	case !open:
		return ErrShiftClosed
	}
	return nil
}

// Reverse mengubah transaksi selesai milik kasir menjadi status (void atau refund) dalam satu transaksi
// basis data: status, catatan void_refund (pengaju kasir, penyetuju supervisor), dan stok yang kembali
// ke cabang. Pengembalian stok dicatat sebagai mutasi 'refund' (jenis void belum ada di skema mutasi).
func (s *Store) Reverse(id, cashierID int64, status, reason string, supervisorID int64) (Sale, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return Sale{}, err
	}
	defer tx.Rollback()
	res, err := tx.Exec(`UPDATE transaksi SET status = ? WHERE id = ? AND kasir_id = ? AND status = ?
		AND EXISTS (SELECT 1 FROM shift s WHERE s.id = transaksi.shift_id AND s.ditutup_pada IS NULL)`,
		status, id, cashierID, StatusCompleted)
	if err != nil {
		return Sale{}, err
	}
	if n, err := res.RowsAffected(); err != nil {
		return Sale{}, err
	} else if n == 0 {
		if err := reversible(tx, id, cashierID); err != nil {
			return Sale{}, err
		}
		return Sale{}, ErrNotCompleted
	}
	if _, err := tx.Exec(`INSERT INTO void_refund (transaksi_id, jenis, alasan, diajukan_oleh, disetujui_oleh)
		VALUES (?, ?, ?, ?, ?)`, id, status, reason, cashierID, supervisorID); err != nil {
		return Sale{}, err
	}
	if _, err := tx.Exec(`INSERT INTO stok (cabang_id, produk_id, jumlah)
		SELECT t.cabang_id, i.produk_id, i.jumlah FROM transaksi_item i JOIN transaksi t ON t.id = i.transaksi_id
		WHERE t.id = ? ON CONFLICT (cabang_id, produk_id) DO UPDATE SET jumlah = stok.jumlah + excluded.jumlah`, id); err != nil {
		return Sale{}, err
	}
	if _, err := tx.Exec(`INSERT INTO mutasi_stok (cabang_id, produk_id, jenis, jumlah, referensi, pengguna_id)
		SELECT t.cabang_id, i.produk_id, 'refund', i.jumlah, t.nomor, ?
		FROM transaksi_item i JOIN transaksi t ON t.id = i.transaksi_id WHERE t.id = ?`, cashierID, id); err != nil {
		return Sale{}, err
	}
	action := audit.ActionVoid
	if status == StatusRefund {
		action = audit.ActionRefund
	}
	d := audit.ReverseDetail{Reason: reason, ApprovedBy: supervisorID}
	var branchID int64
	if err := tx.QueryRow(`SELECT cabang_id, nomor, total FROM transaksi WHERE id = ?`, id).Scan(&branchID, &d.Number, &d.Total); err != nil {
		return Sale{}, err
	}
	if err := audit.Record(tx, audit.Entry{Action: action, BranchID: branchID, UserID: cashierID,
		Entity: audit.EntitySale, EntityID: id, Detail: d}); err != nil {
		return Sale{}, err
	}
	return s.committed(tx, id, nil)
}

func (s *Store) committed(tx *sql.Tx, id int64, change *int64) (Sale, error) {
	sl, err := s.sale(tx, id)
	if err != nil {
		return Sale{}, err
	}
	if err := tx.Commit(); err != nil {
		return Sale{}, err
	}
	sl.Change = change
	return sl, nil
}

// openSale membuat header transaksi di shift terbuka kasir (cabang dan shift diturunkan dari shift itu),
// lalu memberi nomor TRX-<cabang>-<id>. Nomor sementara acak menjaga UNIQUE sebelum id diketahui.
func openSale(tx *sql.Tx, cashierID int64, status string) (int64, error) {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return 0, err
	}
	res, err := tx.Exec(`INSERT INTO transaksi (nomor, cabang_id, shift_id, kasir_id, status)
		SELECT ?, s.cabang_id, s.id, s.kasir_id, ? FROM shift s WHERE s.kasir_id = ? AND s.ditutup_pada IS NULL`,
		"tmp-"+hex.EncodeToString(b[:]), status, cashierID)
	if err != nil {
		return 0, err
	}
	if n, err := res.RowsAffected(); err != nil {
		return 0, err
	} else if n == 0 {
		return 0, ErrNoOpenShift
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, err
	}
	_, err = tx.Exec(`UPDATE transaksi SET nomor = printf('TRX-%d-%06d', cabang_id, id) WHERE id = ?`, id)
	return id, err
}

// lineDiscount mencari potongan promo terbaik untuk satu baris: promo aktif yang periodenya mencakup hari ini
// dan berlaku untuk produk (atau semua produk) serta cabang transaksi (atau semua cabang). Promo tidak
// ditumpuk; yang dipakai adalah yang potongannya terbesar.
func lineDiscount(tx *sql.Tx, branchID, productID, price, quantity int64, today string) (int64, error) {
	rows, err := tx.Query(`SELECT jenis, nilai FROM promo WHERE aktif = 1 AND mulai <= ? AND selesai >= ?
		AND (produk_id IS NULL OR produk_id = ?) AND (cabang_id IS NULL OR cabang_id = ?)`, today, today, productID, branchID)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	var best int64
	for rows.Next() {
		var kind string
		var value int64
		if err := rows.Scan(&kind, &value); err != nil {
			return 0, err
		}
		best = max(best, promo.LineDiscount(kind, value, price, quantity))
	}
	return best, rows.Err()
}

// addItems menyimpan baris dengan harga jual dan harga beli master saat ini serta diskon promo yang berlaku
// (harga dan diskon tetap seperti saat dicatat/ditahan), lalu mengisi subtotal, diskon, dan total.
func addItems(tx *sql.Tx, id int64, lines []Line) (int64, error) {
	var branchID int64
	if err := tx.QueryRow(`SELECT cabang_id FROM transaksi WHERE id = ?`, id).Scan(&branchID); err != nil {
		return 0, err
	}
	today := promo.Today()
	var subtotal, discount int64
	for _, l := range lines {
		var price, cost int64
		err := tx.QueryRow(`SELECT harga_jual, harga_beli FROM produk WHERE id = ? AND aktif = 1`, l.ProductID).Scan(&price, &cost)
		if errors.Is(err, sql.ErrNoRows) {
			return 0, fmt.Errorf("%w: id %d", ErrProductUnavailable, l.ProductID)
		}
		if err != nil {
			return 0, err
		}
		if price > maxAmount/l.Quantity || subtotal > maxAmount-price*l.Quantity {
			return 0, ValidationError("total transaksi terlalu besar")
		}
		off, err := lineDiscount(tx, branchID, l.ProductID, price, l.Quantity, today)
		if err != nil {
			return 0, err
		}
		if _, err := tx.Exec(`INSERT INTO transaksi_item (transaksi_id, produk_id, jumlah, harga_jual, harga_beli, diskon)
			VALUES (?, ?, ?, ?, ?, ?)`, id, l.ProductID, l.Quantity, price, cost, off); err != nil {
			return 0, err
		}
		subtotal += price * l.Quantity
		discount += off
	}
	total := subtotal - discount
	_, err := tx.Exec(`UPDATE transaksi SET subtotal = ?, diskon = ?, total = ? WHERE id = ?`, subtotal, discount, total, id)
	return total, err
}

// finish mencocokkan pembayaran dengan total, menyimpannya, dan mengurangi stok cabang transaksi.
// Stok boleh menjadi negatif (penjualan tidak diblokir; selisih dikoreksi lewat stok opname).
// Pergerakan stok penjualan bernilai negatif pada mutasi_stok.
func finish(tx *sql.Tx, id, total int64, pays []Payment) (int64, error) {
	stored, change, err := settle(total, pays)
	if err != nil {
		return 0, err
	}
	for _, p := range stored {
		if _, err := tx.Exec(`INSERT INTO pembayaran (transaksi_id, metode, nominal, referensi) VALUES (?, ?, ?, ?)`,
			id, p.Method, p.Amount, p.Reference); err != nil {
			return 0, err
		}
	}
	if _, err := tx.Exec(`INSERT INTO stok (cabang_id, produk_id, jumlah)
		SELECT t.cabang_id, i.produk_id, -i.jumlah FROM transaksi_item i JOIN transaksi t ON t.id = i.transaksi_id
		WHERE t.id = ? ON CONFLICT (cabang_id, produk_id) DO UPDATE SET jumlah = stok.jumlah + excluded.jumlah`, id); err != nil {
		return 0, err
	}
	_, err = tx.Exec(`INSERT INTO mutasi_stok (cabang_id, produk_id, jenis, jumlah, referensi, pengguna_id)
		SELECT t.cabang_id, i.produk_id, 'penjualan', -i.jumlah, t.nomor, t.kasir_id
		FROM transaksi_item i JOIN transaksi t ON t.id = i.transaksi_id WHERE t.id = ?`, id)
	return change, err
}
