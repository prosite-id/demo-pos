// Package stock mengelola barang masuk (penerimaan), stok opname, dan peringatan stok minimum
// (tabel penerimaan, penerimaan_item, stok_opname, stok, dan mutasi_stok).
package stock

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"

	"app/internal/audit"
)

var (
	ErrNotFound            = errors.New("data tidak ditemukan")
	ErrProductUnavailable  = errors.New("produk tidak ditemukan atau tidak aktif")
	ErrProductNotFound     = errors.New("produk tidak ditemukan")
	ErrSupplierUnavailable = errors.New("supplier tidak ditemukan atau tidak aktif")
)

// ReceiptItem adalah satu baris penerimaan. PreviousCost = harga beli master sebelum penerimaan ini.
type ReceiptItem struct {
	ProductID    int64  `json:"product_id"`
	SKU          string `json:"sku"`
	Name         string `json:"name"`
	Quantity     int64  `json:"quantity"`
	UnitCost     int64  `json:"unit_cost"`
	PreviousCost int64  `json:"previous_cost"`
	LineTotal    int64  `json:"line_total"`
}

// Receipt adalah satu penerimaan barang di sebuah cabang. Total = jumlah seluruh LineTotal.
type Receipt struct {
	ID         int64         `json:"id"`
	Number     string        `json:"number"`
	BranchID   int64         `json:"branch_id"`
	SupplierID *int64        `json:"supplier_id"`
	Reference  string        `json:"reference"`
	UserID     int64         `json:"user_id"`
	Total      int64         `json:"total"`
	CreatedAt  string        `json:"created_at"`
	Items      []ReceiptItem `json:"items,omitempty"`
}

// Opname adalah hasil hitung fisik satu produk. Difference = fisik - sistem (negatif = barang hilang/selisih kurang).
// Low = stok setelah opname berada di bawah batas minimum cabang.
type Opname struct {
	ID               int64  `json:"id"`
	BranchID         int64  `json:"branch_id"`
	ProductID        int64  `json:"product_id"`
	SKU              string `json:"sku"`
	Name             string `json:"name"`
	SystemQuantity   int64  `json:"system_quantity"`
	PhysicalQuantity int64  `json:"physical_quantity"`
	Difference       int64  `json:"difference"`
	Low              bool   `json:"low"`
	UserID           int64  `json:"user_id"`
	CreatedAt        string `json:"created_at"`
}

// Alert adalah produk aktif yang stoknya di bawah batas minimum di satu cabang aktif. Shortage = minimum - stok.
type Alert struct {
	BranchID   int64  `json:"branch_id"`
	BranchName string `json:"branch_name"`
	ProductID  int64  `json:"product_id"`
	SKU        string `json:"sku"`
	Name       string `json:"name"`
	Unit       string `json:"unit"`
	Quantity   int64  `json:"quantity"`
	Minimum    int64  `json:"minimum"`
	Shortage   int64  `json:"shortage"`
}

// Page membatasi daftar; BranchID nol = semua cabang.
type Page struct {
	BranchID, ProductID int64
	Limit, Offset       int
}

// Line adalah baris penerimaan tervalidasi; OpnameLine adalah hitung fisik tervalidasi.
type (
	Line       struct{ ProductID, Quantity, UnitCost int64 }
	OpnameLine struct{ ProductID, Physical int64 }
)

// Store menyimpan penerimaan dan opname (skema di db/migrations).
type Store struct{ db *sql.DB }

func NewStore(conn *sql.DB) *Store { return &Store{db: conn} }

type queryer interface {
	QueryRow(string, ...any) *sql.Row
	Query(string, ...any) (*sql.Rows, error)
}

// Receive mencatat penerimaan dalam satu transaksi basis data: header, item, stok cabang, mutasi 'penerimaan',
// dan harga beli master produk (diperbarui ke harga penerimaan ini). Pernyataan pertama adalah penulisan agar
// kunci tulis diambil di awal (tanpa SQLITE_BUSY saat upgrade).
func (s *Store) Receive(branchID, userID int64, supplierID *int64, reference string, lines []Line) (Receipt, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return Receipt{}, err
	}
	defer tx.Rollback()

	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return Receipt{}, err
	}
	res, err := tx.Exec(`INSERT INTO penerimaan (nomor, cabang_id, referensi, pengguna_id) VALUES (?, ?, ?, ?)`,
		"tmp-"+hex.EncodeToString(b[:]), branchID, reference, userID)
	if err != nil {
		return Receipt{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return Receipt{}, err
	}
	if _, err := tx.Exec(`UPDATE penerimaan SET nomor = printf('BM-%d-%06d', cabang_id, id) WHERE id = ?`, id); err != nil {
		return Receipt{}, err
	}
	if supplierID != nil {
		res, err := tx.Exec(`UPDATE penerimaan SET supplier_id = ? WHERE id = ?
			AND EXISTS (SELECT 1 FROM supplier WHERE id = ? AND aktif = 1)`, *supplierID, id, *supplierID)
		if err != nil {
			return Receipt{}, err
		}
		if n, err := res.RowsAffected(); err != nil {
			return Receipt{}, err
		} else if n == 0 {
			return Receipt{}, ErrSupplierUnavailable
		}
	}
	logged := make([]audit.ReceiptItem, 0, len(lines))
	for _, l := range lines {
		var previous int64
		err := tx.QueryRow(`SELECT harga_beli FROM produk WHERE id = ? AND aktif = 1`, l.ProductID).Scan(&previous)
		if errors.Is(err, sql.ErrNoRows) {
			return Receipt{}, fmt.Errorf("%w: id %d", ErrProductUnavailable, l.ProductID)
		}
		if err != nil {
			return Receipt{}, err
		}
		if _, err := tx.Exec(`INSERT INTO penerimaan_item (penerimaan_id, produk_id, jumlah, harga_beli, harga_beli_lama)
			VALUES (?, ?, ?, ?, ?)`, id, l.ProductID, l.Quantity, l.UnitCost, previous); err != nil {
			return Receipt{}, err
		}
		if _, err := tx.Exec(`UPDATE produk SET harga_beli = ? WHERE id = ?`, l.UnitCost, l.ProductID); err != nil {
			return Receipt{}, err
		}
		if _, err := tx.Exec(`INSERT INTO stok (cabang_id, produk_id, jumlah) VALUES (?, ?, ?)
			ON CONFLICT (cabang_id, produk_id) DO UPDATE SET jumlah = stok.jumlah + excluded.jumlah`,
			branchID, l.ProductID, l.Quantity); err != nil {
			return Receipt{}, err
		}
		if _, err := tx.Exec(`INSERT INTO mutasi_stok (cabang_id, produk_id, jenis, jumlah, referensi, pengguna_id)
			SELECT cabang_id, ?, 'penerimaan', ?, nomor, pengguna_id FROM penerimaan WHERE id = ?`,
			l.ProductID, l.Quantity, id); err != nil {
			return Receipt{}, err
		}
		logged = append(logged, audit.ReceiptItem{ProductID: l.ProductID, Quantity: l.Quantity, UnitCost: l.UnitCost, PreviousCost: previous})
	}
	rc, err := receipt(tx, id)
	if err != nil {
		return Receipt{}, err
	}
	if err := audit.RecordReceipt(tx, branchID, userID, id, audit.ReceiptDetail{
		Number: rc.Number, SupplierID: rc.SupplierID, Reference: rc.Reference, Items: logged}); err != nil {
		return Receipt{}, err
	}
	return rc, tx.Commit()
}

const receiptCols = `r.id, r.nomor, r.cabang_id, r.supplier_id, r.referensi, r.pengguna_id, r.dibuat_pada,
	COALESCE((SELECT SUM(i.jumlah * i.harga_beli) FROM penerimaan_item i WHERE i.penerimaan_id = r.id), 0)`

type scanner interface{ Scan(...any) error }

func scanReceipt(r scanner) (Receipt, error) {
	var rc Receipt
	var supplier sql.NullInt64
	err := r.Scan(&rc.ID, &rc.Number, &rc.BranchID, &supplier, &rc.Reference, &rc.UserID, &rc.CreatedAt, &rc.Total)
	if supplier.Valid {
		rc.SupplierID = &supplier.Int64
	}
	return rc, err
}

// Receipt mengembalikan satu penerimaan lengkap dengan itemnya.
func (s *Store) Receipt(id int64) (Receipt, error) { return receipt(s.db, id) }

func receipt(q queryer, id int64) (Receipt, error) {
	rc, err := scanReceipt(q.QueryRow(`SELECT `+receiptCols+` FROM penerimaan r WHERE r.id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return Receipt{}, ErrNotFound
	}
	if err != nil {
		return Receipt{}, err
	}
	rows, err := q.Query(`SELECT i.produk_id, p.sku, p.nama, i.jumlah, i.harga_beli, i.harga_beli_lama
		FROM penerimaan_item i JOIN produk p ON p.id = i.produk_id WHERE i.penerimaan_id = ? ORDER BY i.id`, id)
	if err != nil {
		return Receipt{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var it ReceiptItem
		if err := rows.Scan(&it.ProductID, &it.SKU, &it.Name, &it.Quantity, &it.UnitCost, &it.PreviousCost); err != nil {
			return Receipt{}, err
		}
		it.LineTotal = it.Quantity * it.UnitCost
		rc.Items = append(rc.Items, it)
	}
	return rc, rows.Err()
}

// Receipts mengembalikan satu halaman penerimaan (terbaru dulu) tanpa rincian item, beserta jumlah total.
func (s *Store) Receipts(p Page) ([]Receipt, int, error) {
	where, args := ` WHERE 1 = 1`, []any{}
	if p.BranchID != 0 {
		where += ` AND r.cabang_id = ?`
		args = append(args, p.BranchID)
	}
	var total int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM penerimaan r`+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := s.db.Query(`SELECT `+receiptCols+` FROM penerimaan r`+where+` ORDER BY r.id DESC LIMIT ? OFFSET ?`,
		append(args, p.Limit, p.Offset)...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []Receipt{}
	for rows.Next() {
		rc, err := scanReceipt(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, rc)
	}
	return out, total, rows.Err()
}

const opnameSelect = `SELECT o.id, o.cabang_id, o.produk_id, p.sku, p.nama, o.jumlah_sistem, o.jumlah_fisik,
	o.jumlah_fisik < COALESCE((SELECT stok_minimum FROM stok WHERE cabang_id = o.cabang_id AND produk_id = o.produk_id), 0),
	COALESCE(o.pengguna_id, 0), o.dibuat_pada
	FROM stok_opname o JOIN produk p ON p.id = o.produk_id`

func scanOpname(r scanner) (Opname, error) {
	var o Opname
	err := r.Scan(&o.ID, &o.BranchID, &o.ProductID, &o.SKU, &o.Name, &o.SystemQuantity, &o.PhysicalQuantity, &o.Low, &o.UserID, &o.CreatedAt)
	o.Difference = o.PhysicalQuantity - o.SystemQuantity
	return o, err
}

// CountStock mencatat hasil hitung fisik dalam satu transaksi basis data. Untuk tiap produk: baris stok_opname
// (jumlah sistem diambil atomik pada pernyataan yang sama), stok cabang diset ke jumlah fisik, dan selisihnya
// (bila ada) dicatat sebagai mutasi 'opname'. Pernyataan pertama adalah penulisan (lihat Receive).
func (s *Store) CountStock(branchID, userID int64, lines []OpnameLine) ([]Opname, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	out := make([]Opname, 0, len(lines))
	for _, l := range lines {
		res, err := tx.Exec(`INSERT INTO stok_opname (cabang_id, produk_id, jumlah_sistem, jumlah_fisik, pengguna_id)
			SELECT ?, p.id, COALESCE((SELECT jumlah FROM stok WHERE cabang_id = ? AND produk_id = p.id), 0), ?, ?
			FROM produk p WHERE p.id = ?`, branchID, branchID, l.Physical, userID, l.ProductID)
		if err != nil {
			return nil, err
		}
		if n, err := res.RowsAffected(); err != nil {
			return nil, err
		} else if n == 0 {
			return nil, fmt.Errorf("%w: id %d", ErrProductNotFound, l.ProductID)
		}
		id, err := res.LastInsertId()
		if err != nil {
			return nil, err
		}
		if _, err := tx.Exec(`INSERT INTO stok (cabang_id, produk_id, jumlah) VALUES (?, ?, ?)
			ON CONFLICT (cabang_id, produk_id) DO UPDATE SET jumlah = excluded.jumlah`,
			branchID, l.ProductID, l.Physical); err != nil {
			return nil, err
		}
		if _, err := tx.Exec(`INSERT INTO mutasi_stok (cabang_id, produk_id, jenis, jumlah, referensi, pengguna_id)
			SELECT cabang_id, produk_id, 'opname', jumlah_fisik - jumlah_sistem, printf('OPN-%d', id), pengguna_id
			FROM stok_opname WHERE id = ? AND jumlah_fisik <> jumlah_sistem`, id); err != nil {
			return nil, err
		}
		o, err := scanOpname(tx.QueryRow(opnameSelect+` WHERE o.id = ?`, id))
		if err != nil {
			return nil, err
		}
		if err := audit.Record(tx, audit.Entry{Action: audit.ActionOpname, BranchID: branchID, UserID: userID,
			Entity: audit.EntityOpname, EntityID: id, Detail: audit.OpnameDetail{
				ProductID: o.ProductID, System: o.SystemQuantity, Physical: o.PhysicalQuantity, Difference: o.Difference}}); err != nil {
			return nil, err
		}
		out = append(out, o)
	}
	return out, tx.Commit()
}

// Opnames mengembalikan satu halaman riwayat opname (terbaru dulu), dapat disaring per cabang dan produk.
func (s *Store) Opnames(p Page) ([]Opname, int, error) {
	where, args := ` WHERE 1 = 1`, []any{}
	if p.BranchID != 0 {
		where += ` AND o.cabang_id = ?`
		args = append(args, p.BranchID)
	}
	if p.ProductID != 0 {
		where += ` AND o.produk_id = ?`
		args = append(args, p.ProductID)
	}
	var total int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM stok_opname o`+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := s.db.Query(opnameSelect+where+` ORDER BY o.id DESC LIMIT ? OFFSET ?`, append(args, p.Limit, p.Offset)...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []Opname{}
	for rows.Next() {
		o, err := scanOpname(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, o)
	}
	return out, total, rows.Err()
}

// Alerts mengembalikan satu halaman produk aktif yang stoknya di bawah batas minimum di cabang aktif,
// yang paling kritis (kekurangan terbesar) lebih dulu. Stok negatif dengan minimum 0 juga dihitung menipis.
func (s *Store) Alerts(p Page) ([]Alert, int, error) {
	from := ` FROM stok s JOIN produk p ON p.id = s.produk_id JOIN cabang c ON c.id = s.cabang_id
		WHERE p.aktif = 1 AND c.aktif = 1 AND s.jumlah < s.stok_minimum`
	args := []any{}
	if p.BranchID != 0 {
		from += ` AND s.cabang_id = ?`
		args = append(args, p.BranchID)
	}
	var total int
	if err := s.db.QueryRow(`SELECT COUNT(*)`+from, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := s.db.Query(`SELECT s.cabang_id, c.nama, p.id, p.sku, p.nama, p.satuan, s.jumlah, s.stok_minimum,
		s.stok_minimum - s.jumlah`+from+` ORDER BY s.stok_minimum - s.jumlah DESC, c.id, p.nama, p.id LIMIT ? OFFSET ?`,
		append(args, p.Limit, p.Offset)...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []Alert{}
	for rows.Next() {
		var a Alert
		if err := rows.Scan(&a.BranchID, &a.BranchName, &a.ProductID, &a.SKU, &a.Name, &a.Unit, &a.Quantity, &a.Minimum, &a.Shortage); err != nil {
			return nil, 0, err
		}
		out = append(out, a)
	}
	return out, total, rows.Err()
}
