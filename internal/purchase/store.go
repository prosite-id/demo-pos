// Package purchase mengelola supplier, PO (pembelian) sederhana, dan penerimaan barang dari PO
// (tabel supplier, pembelian, pembelian_item, penerimaan, penerimaan_item, stok, dan mutasi_stok).
package purchase

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"

	"app/internal/audit"
	"app/internal/stock"
)

var (
	ErrNotFound            = errors.New("data tidak ditemukan")
	ErrProductUnavailable  = errors.New("produk tidak ditemukan atau tidak aktif")
	ErrSupplierUnavailable = errors.New("supplier tidak ditemukan atau tidak aktif")
	ErrBranchUnavailable   = errors.New("cabang tidak ditemukan atau tidak aktif")
	ErrBadState            = errors.New("status PO tidak mengizinkan tindakan ini")
	ErrOverReceived        = errors.New("jumlah diterima melebihi sisa pesanan")
)

// Status PO (kolom pembelian.status).
const (
	StatusDraft     = "draf"
	StatusOrdered   = "dipesan"
	StatusReceived  = "diterima"
	StatusCancelled = "dibatalkan"
)

// Supplier adalah pemasok; data bersama untuk semua cabang.
type Supplier struct {
	ID      int64  `json:"id"`
	Name    string `json:"name"`
	Phone   string `json:"phone"`
	Address string `json:"address"`
	Active  bool   `json:"active"`
}

// PurchaseItem adalah satu baris PO. Received = jumlah yang sudah diterima dari baris ini.
type PurchaseItem struct {
	ProductID int64  `json:"product_id"`
	SKU       string `json:"sku"`
	Name      string `json:"name"`
	Quantity  int64  `json:"quantity"`
	Received  int64  `json:"received"`
	UnitCost  int64  `json:"unit_cost"`
	LineTotal int64  `json:"line_total"`
}

// Purchase adalah satu PO untuk sebuah cabang. Total = jumlah seluruh LineTotal (harga pesanan).
type Purchase struct {
	ID           int64          `json:"id"`
	Number       string         `json:"number"`
	BranchID     int64          `json:"branch_id"`
	SupplierID   int64          `json:"supplier_id"`
	SupplierName string         `json:"supplier_name"`
	Status       string         `json:"status"`
	UserID       int64          `json:"user_id"`
	Total        int64          `json:"total"`
	CreatedAt    string         `json:"created_at"`
	Items        []PurchaseItem `json:"items,omitempty"`
}

// Page membatasi daftar; nilai nol/kosong berarti tidak disaring.
type Page struct {
	BranchID, SupplierID int64
	Status, Query        string
	Active               *bool
	Limit, Offset        int
}

// Line adalah baris PO tervalidasi. ReceiveLine adalah baris penerimaan PO tervalidasi; UnitCost nil = harga PO.
type (
	Line        struct{ ProductID, Quantity, UnitCost int64 }
	ReceiveLine struct {
		ProductID, Quantity int64
		UnitCost            *int64
	}
)

// Store menyimpan supplier dan PO (skema di db/migrations).
type Store struct{ db *sql.DB }

func NewStore(conn *sql.DB) *Store { return &Store{db: conn} }

type queryer interface {
	QueryRow(string, ...any) *sql.Row
	Query(string, ...any) (*sql.Rows, error)
}

type scanner interface{ Scan(...any) error }

func tempNumber() (string, error) {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return "tmp-" + hex.EncodeToString(b[:]), nil
}

func scanSupplier(r scanner) (Supplier, error) {
	var s Supplier
	err := r.Scan(&s.ID, &s.Name, &s.Phone, &s.Address, &s.Active)
	return s, err
}

const supplierCols = `id, nama, telepon, alamat, aktif`

func (s *Store) CreateSupplier(name, phone, address string) (Supplier, error) {
	res, err := s.db.Exec(`INSERT INTO supplier (nama, telepon, alamat) VALUES (?, ?, ?)`, name, phone, address)
	if err != nil {
		return Supplier{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return Supplier{}, err
	}
	return s.Supplier(id)
}

func (s *Store) Supplier(id int64) (Supplier, error) {
	sp, err := scanSupplier(s.db.QueryRow(`SELECT `+supplierCols+` FROM supplier WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return Supplier{}, ErrNotFound
	}
	return sp, err
}

// SupplierPatch berisi kolom yang diubah; nil = tidak diubah.
type SupplierPatch struct {
	Name, Phone, Address *string
	Active               *bool
}

func (s *Store) UpdateSupplier(id int64, p SupplierPatch) (Supplier, error) {
	res, err := s.db.Exec(`UPDATE supplier SET nama = COALESCE(?, nama), telepon = COALESCE(?, telepon),
		alamat = COALESCE(?, alamat), aktif = COALESCE(?, aktif) WHERE id = ?`, p.Name, p.Phone, p.Address, p.Active, id)
	if err != nil {
		return Supplier{}, err
	}
	if n, err := res.RowsAffected(); err != nil {
		return Supplier{}, err
	} else if n == 0 {
		return Supplier{}, ErrNotFound
	}
	return s.Supplier(id)
}

// likeEscaper menetralkan karakter khusus LIKE pada kata kunci pencarian.
var likeEscaper = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

// Suppliers mengembalikan satu halaman supplier (urut nama), dapat dicari per nama dan disaring status aktif.
func (s *Store) Suppliers(p Page) ([]Supplier, int, error) {
	where, args := ` WHERE 1 = 1`, []any{}
	if p.Query != "" {
		where += ` AND nama LIKE ? ESCAPE '\'`
		args = append(args, "%"+likeEscaper.Replace(p.Query)+"%")
	}
	if p.Active != nil {
		where += ` AND aktif = ?`
		args = append(args, *p.Active)
	}
	var total int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM supplier`+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := s.db.Query(`SELECT `+supplierCols+` FROM supplier`+where+` ORDER BY nama, id LIMIT ? OFFSET ?`,
		append(args, p.Limit, p.Offset)...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []Supplier{}
	for rows.Next() {
		sp, err := scanSupplier(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, sp)
	}
	return out, total, rows.Err()
}

// Create menyimpan PO baru berstatus status (draf atau dipesan) dalam satu transaksi. Nomor 'PO-<cabang>-<id>'.
func (s *Store) Create(branchID, userID, supplierID int64, status string, lines []Line) (Purchase, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return Purchase{}, err
	}
	defer tx.Rollback()

	tmp, err := tempNumber()
	if err != nil {
		return Purchase{}, err
	}
	res, err := tx.Exec(`INSERT INTO pembelian (nomor, cabang_id, supplier_id, status, dibuat_oleh)
		SELECT ?, c.id, s.id, ?, ? FROM cabang c, supplier s
		WHERE c.id = ? AND c.aktif = 1 AND s.id = ? AND s.aktif = 1`, tmp, status, userID, branchID, supplierID)
	if err != nil {
		return Purchase{}, err
	}
	if n, err := res.RowsAffected(); err != nil {
		return Purchase{}, err
	} else if n == 0 {
		var ok bool
		if err := tx.QueryRow(`SELECT EXISTS (SELECT 1 FROM supplier WHERE id = ? AND aktif = 1)`, supplierID).Scan(&ok); err != nil {
			return Purchase{}, err
		}
		if !ok {
			return Purchase{}, ErrSupplierUnavailable
		}
		return Purchase{}, ErrBranchUnavailable
	}
	id, err := res.LastInsertId()
	if err != nil {
		return Purchase{}, err
	}
	if _, err := tx.Exec(`UPDATE pembelian SET nomor = printf('PO-%d-%06d', cabang_id, id) WHERE id = ?`, id); err != nil {
		return Purchase{}, err
	}
	for _, l := range lines {
		res, err := tx.Exec(`INSERT INTO pembelian_item (pembelian_id, produk_id, jumlah, harga_beli)
			SELECT ?, id, ?, ? FROM produk WHERE id = ? AND aktif = 1`, id, l.Quantity, l.UnitCost, l.ProductID)
		if err != nil {
			return Purchase{}, err
		}
		if n, err := res.RowsAffected(); err != nil {
			return Purchase{}, err
		} else if n == 0 {
			return Purchase{}, fmt.Errorf("%w: id %d", ErrProductUnavailable, l.ProductID)
		}
	}
	p, err := purchase(tx, id)
	if err != nil {
		return Purchase{}, err
	}
	return p, tx.Commit()
}

const purchaseCols = `p.id, p.nomor, p.cabang_id, p.supplier_id, s.nama, p.status, COALESCE(p.dibuat_oleh, 0), p.dibuat_pada,
	COALESCE((SELECT SUM(i.jumlah * i.harga_beli) FROM pembelian_item i WHERE i.pembelian_id = p.id), 0)`

const purchaseFrom = ` FROM pembelian p JOIN supplier s ON s.id = p.supplier_id`

func scanPurchase(r scanner) (Purchase, error) {
	var p Purchase
	err := r.Scan(&p.ID, &p.Number, &p.BranchID, &p.SupplierID, &p.SupplierName, &p.Status, &p.UserID, &p.CreatedAt, &p.Total)
	return p, err
}

// Purchase mengembalikan satu PO lengkap dengan barisnya.
func (s *Store) Purchase(id int64) (Purchase, error) { return purchase(s.db, id) }

func purchase(q queryer, id int64) (Purchase, error) {
	p, err := scanPurchase(q.QueryRow(`SELECT `+purchaseCols+purchaseFrom+` WHERE p.id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return Purchase{}, ErrNotFound
	}
	if err != nil {
		return Purchase{}, err
	}
	rows, err := q.Query(`SELECT i.produk_id, pr.sku, pr.nama, i.jumlah, i.jumlah_diterima, i.harga_beli
		FROM pembelian_item i JOIN produk pr ON pr.id = i.produk_id WHERE i.pembelian_id = ? ORDER BY i.id`, id)
	if err != nil {
		return Purchase{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var it PurchaseItem
		if err := rows.Scan(&it.ProductID, &it.SKU, &it.Name, &it.Quantity, &it.Received, &it.UnitCost); err != nil {
			return Purchase{}, err
		}
		it.LineTotal = it.Quantity * it.UnitCost
		p.Items = append(p.Items, it)
	}
	return p, rows.Err()
}

// Purchases mengembalikan satu halaman PO (terbaru dulu) tanpa baris, disaring cabang/supplier/status.
func (s *Store) Purchases(p Page) ([]Purchase, int, error) {
	where, args := ` WHERE 1 = 1`, []any{}
	if p.BranchID != 0 {
		where += ` AND p.cabang_id = ?`
		args = append(args, p.BranchID)
	}
	if p.SupplierID != 0 {
		where += ` AND p.supplier_id = ?`
		args = append(args, p.SupplierID)
	}
	if p.Status != "" {
		where += ` AND p.status = ?`
		args = append(args, p.Status)
	}
	var total int
	if err := s.db.QueryRow(`SELECT COUNT(*)`+purchaseFrom+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := s.db.Query(`SELECT `+purchaseCols+purchaseFrom+where+` ORDER BY p.id DESC LIMIT ? OFFSET ?`,
		append(args, p.Limit, p.Offset)...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []Purchase{}
	for rows.Next() {
		p, err := scanPurchase(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, p)
	}
	return out, total, rows.Err()
}

// Send mengubah draf menjadi dipesan; Cancel membatalkan draf atau PO dipesan yang belum menerima barang sama sekali.
func (s *Store) Send(id int64) (Purchase, error) {
	return s.transition(id, StatusOrdered, `status = 'draf'`)
}

func (s *Store) Cancel(id int64) (Purchase, error) {
	return s.transition(id, StatusCancelled, `status = 'draf' OR (status = 'dipesan' AND NOT EXISTS
		(SELECT 1 FROM pembelian_item WHERE pembelian_id = pembelian.id AND jumlah_diterima > 0))`)
}

// transition mengubah status secara atomik hanya bila syarat from terpenuhi; selain itu ErrNotFound/ErrBadState.
func (s *Store) transition(id int64, to, from string) (Purchase, error) {
	res, err := s.db.Exec(`UPDATE pembelian SET status = ? WHERE id = ? AND (`+from+`)`, to, id)
	if err != nil {
		return Purchase{}, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return Purchase{}, err
	}
	if n == 0 {
		if _, err := s.Purchase(id); err != nil {
			return Purchase{}, err
		}
		return Purchase{}, ErrBadState
	}
	return s.Purchase(id)
}

// Receive mencatat penerimaan barang dari PO dipesan milik cabang branchID dalam satu transaksi basis data:
// header penerimaan (tertaut ke PO dan supplier-nya), item, jumlah_diterima PO, stok cabang, mutasi 'penerimaan',
// dan harga beli master produk. PO menjadi 'diterima' bila semua barisnya sudah lengkap. Pernyataan pertama
// adalah penulisan agar kunci tulis diambil di awal dan status PO tidak berubah selama transaksi berjalan.
func (s *Store) Receive(id, branchID, userID int64, reference string, lines []ReceiveLine) (stock.Receipt, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return stock.Receipt{}, err
	}
	defer tx.Rollback()

	res, err := tx.Exec(`UPDATE pembelian SET status = status WHERE id = ? AND cabang_id = ? AND status = 'dipesan'`, id, branchID)
	if err != nil {
		return stock.Receipt{}, err
	}
	if n, err := res.RowsAffected(); err != nil {
		return stock.Receipt{}, err
	} else if n == 0 {
		if _, err := purchase(tx, id); err != nil {
			return stock.Receipt{}, err
		}
		return stock.Receipt{}, ErrBadState
	}
	tmp, err := tempNumber()
	if err != nil {
		return stock.Receipt{}, err
	}
	res, err = tx.Exec(`INSERT INTO penerimaan (nomor, cabang_id, supplier_id, referensi, pengguna_id, pembelian_id)
		SELECT ?, cabang_id, supplier_id, COALESCE(NULLIF(?, ''), nomor), ?, id FROM pembelian WHERE id = ?`,
		tmp, reference, userID, id)
	if err != nil {
		return stock.Receipt{}, err
	}
	rid, err := res.LastInsertId()
	if err != nil {
		return stock.Receipt{}, err
	}
	if _, err := tx.Exec(`UPDATE penerimaan SET nomor = printf('BM-%d-%06d', cabang_id, id) WHERE id = ?`, rid); err != nil {
		return stock.Receipt{}, err
	}
	logged := make([]audit.ReceiptItem, 0, len(lines))
	for _, l := range lines {
		var ordered, received, price int64
		err := tx.QueryRow(`SELECT jumlah, jumlah_diterima, harga_beli FROM pembelian_item
			WHERE pembelian_id = ? AND produk_id = ?`, id, l.ProductID).Scan(&ordered, &received, &price)
		if errors.Is(err, sql.ErrNoRows) {
			return stock.Receipt{}, ValidationError(fmt.Sprintf("produk id %d tidak ada di PO ini", l.ProductID))
		}
		if err != nil {
			return stock.Receipt{}, err
		}
		if l.Quantity > ordered-received {
			return stock.Receipt{}, fmt.Errorf("%w: produk id %d, sisa %d", ErrOverReceived, l.ProductID, ordered-received)
		}
		cost := price
		if l.UnitCost != nil {
			cost = *l.UnitCost
		}
		var previous int64
		err = tx.QueryRow(`SELECT harga_beli FROM produk WHERE id = ? AND aktif = 1`, l.ProductID).Scan(&previous)
		if errors.Is(err, sql.ErrNoRows) {
			return stock.Receipt{}, fmt.Errorf("%w: id %d", ErrProductUnavailable, l.ProductID)
		}
		if err != nil {
			return stock.Receipt{}, err
		}
		if _, err := tx.Exec(`INSERT INTO penerimaan_item (penerimaan_id, produk_id, jumlah, harga_beli, harga_beli_lama)
			VALUES (?, ?, ?, ?, ?)`, rid, l.ProductID, l.Quantity, cost, previous); err != nil {
			return stock.Receipt{}, err
		}
		if _, err := tx.Exec(`UPDATE pembelian_item SET jumlah_diterima = jumlah_diterima + ?
			WHERE pembelian_id = ? AND produk_id = ?`, l.Quantity, id, l.ProductID); err != nil {
			return stock.Receipt{}, err
		}
		if _, err := tx.Exec(`UPDATE produk SET harga_beli = ? WHERE id = ?`, cost, l.ProductID); err != nil {
			return stock.Receipt{}, err
		}
		if _, err := tx.Exec(`INSERT INTO stok (cabang_id, produk_id, jumlah) VALUES (?, ?, ?)
			ON CONFLICT (cabang_id, produk_id) DO UPDATE SET jumlah = stok.jumlah + excluded.jumlah`,
			branchID, l.ProductID, l.Quantity); err != nil {
			return stock.Receipt{}, err
		}
		if _, err := tx.Exec(`INSERT INTO mutasi_stok (cabang_id, produk_id, jenis, jumlah, referensi, pengguna_id)
			SELECT cabang_id, ?, 'penerimaan', ?, nomor, pengguna_id FROM penerimaan WHERE id = ?`,
			l.ProductID, l.Quantity, rid); err != nil {
			return stock.Receipt{}, err
		}
		logged = append(logged, audit.ReceiptItem{ProductID: l.ProductID, Quantity: l.Quantity, UnitCost: cost, PreviousCost: previous})
	}
	if _, err := tx.Exec(`UPDATE pembelian SET status = 'diterima' WHERE id = ? AND NOT EXISTS
		(SELECT 1 FROM pembelian_item WHERE pembelian_id = ? AND jumlah_diterima < jumlah)`, id, id); err != nil {
		return stock.Receipt{}, err
	}
	detail := audit.ReceiptDetail{PurchaseID: &id, Items: logged}
	var supplier sql.NullInt64
	if err := tx.QueryRow(`SELECT nomor, supplier_id, referensi FROM penerimaan WHERE id = ?`, rid).
		Scan(&detail.Number, &supplier, &detail.Reference); err != nil {
		return stock.Receipt{}, err
	}
	if supplier.Valid {
		detail.SupplierID = &supplier.Int64
	}
	if err := audit.RecordReceipt(tx, branchID, userID, rid, detail); err != nil {
		return stock.Receipt{}, err
	}
	if err := tx.Commit(); err != nil {
		return stock.Receipt{}, err
	}
	return stock.NewStore(s.db).Receipt(rid)
}
