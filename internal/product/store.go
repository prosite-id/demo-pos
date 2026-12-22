// Package product mengelola master produk (barcode, harga) dan stok minimum per cabang
// (tabel produk dan stok).
package product

import (
	"database/sql"
	"errors"
	"strings"

	"app/internal/audit"
)

var (
	ErrNotFound       = errors.New("produk tidak ditemukan")
	ErrBranchNotFound = errors.New("cabang tidak ditemukan")
	ErrSKUTaken       = errors.New("SKU sudah dipakai")
	ErrBarcodeTaken   = errors.New("barcode sudah dipakai")
)

// Product adalah satu produk di master. Harga dalam rupiah bulat. PurchasePrice (harga beli) tidak
// ikut di JSON: handler hanya menampilkannya ke peran yang berhak.
type Product struct {
	ID            int64  `json:"id"`
	SKU           string `json:"sku"`
	Barcode       string `json:"barcode"` // kosong = tanpa barcode
	Name          string `json:"name"`
	Unit          string `json:"unit"`
	Category      string `json:"category"`
	PurchasePrice int64  `json:"-"`
	SellingPrice  int64  `json:"selling_price"`
	Active        bool   `json:"active"`
}

// StockItem adalah posisi stok sebuah produk di satu cabang. Low = stok di bawah batas minimum.
type StockItem struct {
	ProductID int64  `json:"product_id"`
	SKU       string `json:"sku"`
	Barcode   string `json:"barcode"`
	Name      string `json:"name"`
	Unit      string `json:"unit"`
	Category  string `json:"category"`
	Quantity  int64  `json:"quantity"`
	Minimum   int64  `json:"minimum"`
	Low       bool   `json:"low"`
}

// ListFilter menyaring dan membatasi daftar produk atau stok.
type ListFilter struct {
	Query           string // cocok sebagian dengan nama, SKU, atau barcode
	Category        string // cocok persis; kosong = semua
	IncludeInactive bool   // hanya untuk daftar produk
	LowOnly         bool   // hanya untuk daftar stok
	Limit, Offset   int
}

// Store menyimpan produk dan stok minimum (skema di db/migrations).
type Store struct{ db *sql.DB }

func NewStore(conn *sql.DB) *Store { return &Store{db: conn} }

const productCols = `id, sku, COALESCE(barcode, ''), nama, satuan, kategori, harga_beli, harga_jual, aktif`

type scanner interface{ Scan(...any) error }

func scanProduct(s scanner) (Product, error) {
	var p Product
	var active int
	err := s.Scan(&p.ID, &p.SKU, &p.Barcode, &p.Name, &p.Unit, &p.Category, &p.PurchasePrice, &p.SellingPrice, &active)
	p.Active = active == 1
	return p, err
}

// uniqueError memetakan pelanggaran UNIQUE pada SKU atau barcode ke galat domain.
func uniqueError(err error) error {
	if err == nil {
		return nil
	}
	m := err.Error()
	switch {
	case strings.Contains(m, "UNIQUE constraint failed: produk.sku"):
		return ErrSKUTaken
	case strings.Contains(m, "UNIQUE constraint failed: produk.barcode"):
		return ErrBarcodeTaken
	}
	return err
}

var likeEscaper = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

// searchClause menghasilkan syarat pencarian teks atas kolom nama, SKU, dan barcode produk beralias p.
func searchClause(q string) (string, []any) {
	if q == "" {
		return "", nil
	}
	pat := "%" + likeEscaper.Replace(q) + "%"
	return ` AND (p.nama LIKE ? ESCAPE '\' OR p.sku LIKE ? ESCAPE '\' OR p.barcode LIKE ? ESCAPE '\')`, []any{pat, pat, pat}
}

// Products mengembalikan satu halaman produk (urut nama) beserta jumlah total yang cocok.
func (s *Store) Products(f ListFilter) ([]Product, int, error) {
	where, args := ` WHERE 1 = 1`, []any{}
	if !f.IncludeInactive {
		where += ` AND p.aktif = 1`
	}
	if f.Category != "" {
		where += ` AND p.kategori = ?`
		args = append(args, f.Category)
	}
	clause, qargs := searchClause(f.Query)
	where += clause
	args = append(args, qargs...)

	var total int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM produk p`+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := s.db.Query(`SELECT `+productCols+` FROM produk p`+where+` ORDER BY p.nama, p.id LIMIT ? OFFSET ?`,
		append(args, f.Limit, f.Offset)...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []Product{}
	for rows.Next() {
		p, err := scanProduct(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, p)
	}
	return out, total, rows.Err()
}

func (s *Store) Product(id int64) (Product, error) {
	p, err := scanProduct(s.db.QueryRow(`SELECT `+productCols+` FROM produk WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return Product{}, ErrNotFound
	}
	return p, err
}

// ByBarcode mencari produk aktif menurut barcode persis (untuk scan di kasir).
func (s *Store) ByBarcode(code string) (Product, error) {
	p, err := scanProduct(s.db.QueryRow(`SELECT `+productCols+` FROM produk WHERE barcode = ? AND aktif = 1`, code))
	if errors.Is(err, sql.ErrNoRows) {
		return Product{}, ErrNotFound
	}
	return p, err
}

// nullable mengubah string kosong menjadi NULL (barcode opsional).
func nullable(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func (s *Store) CreateProduct(p Product) (Product, error) {
	res, err := s.db.Exec(`INSERT INTO produk (sku, barcode, nama, satuan, kategori, harga_beli, harga_jual)
		VALUES (?, ?, ?, ?, ?, ?, ?)`, p.SKU, nullable(p.Barcode), p.Name, p.Unit, p.Category, p.PurchasePrice, p.SellingPrice)
	if err != nil {
		return Product{}, uniqueError(err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return Product{}, err
	}
	return s.Product(id)
}

// storePatch adalah perubahan parsial yang sudah tervalidasi; pointer nil = kolom tidak diubah.
// Barcode dibedakan lewat SetBarcode karena string kosong berarti "hapus barcode".
type storePatch struct {
	Name          *string
	Unit          *string
	Category      *string
	PurchasePrice *int64
	SellingPrice  *int64
	SetBarcode    bool
	Barcode       string
}

// UpdateProduct mengubah kolom yang diisi dalam satu transaksi basis data. Bila harga berubah, perubahan itu
// (harga lama dan baru, pelaku userID) dicatat ke log aktivitas dalam transaksi yang sama. Pernyataan pertama
// adalah penulisan (kunci tulis diambil di awal, tanpa SQLITE_BUSY saat upgrade) sekaligus pemeriksaan produk ada.
func (s *Store) UpdateProduct(id, userID int64, p storePatch) (Product, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return Product{}, err
	}
	defer tx.Rollback()
	res, err := tx.Exec(`UPDATE produk SET id = id WHERE id = ?`, id)
	if err != nil {
		return Product{}, err
	}
	if n, err := res.RowsAffected(); err != nil {
		return Product{}, err
	} else if n == 0 {
		return Product{}, ErrNotFound
	}
	var oldBuy, oldSell int64
	if err := tx.QueryRow(`SELECT harga_beli, harga_jual FROM produk WHERE id = ?`, id).Scan(&oldBuy, &oldSell); err != nil {
		return Product{}, err
	}
	if _, err := tx.Exec(`UPDATE produk SET nama = COALESCE(?, nama), satuan = COALESCE(?, satuan),
		kategori = COALESCE(?, kategori), harga_beli = COALESCE(?, harga_beli), harga_jual = COALESCE(?, harga_jual),
		barcode = CASE WHEN ? THEN ? ELSE barcode END WHERE id = ?`,
		p.Name, p.Unit, p.Category, p.PurchasePrice, p.SellingPrice, p.SetBarcode, nullable(p.Barcode), id); err != nil {
		return Product{}, uniqueError(err)
	}
	updated, err := scanProduct(tx.QueryRow(`SELECT `+productCols+` FROM produk WHERE id = ?`, id))
	if err != nil {
		return Product{}, err
	}
	pd := audit.PriceDetail{Source: "master",
		PurchasePrice: audit.Diff(oldBuy, updated.PurchasePrice), SellingPrice: audit.Diff(oldSell, updated.SellingPrice)}
	if pd.Changed() {
		if err := audit.Record(tx, audit.Entry{Action: audit.ActionPrice, UserID: userID,
			Entity: audit.EntityProduct, EntityID: id, Detail: pd}); err != nil {
			return Product{}, err
		}
	}
	return updated, tx.Commit()
}

// SetActive mengaktifkan/menonaktifkan produk. Produk tidak pernah dihapus karena dipakai riwayat transaksi.
func (s *Store) SetActive(id int64, active bool) error {
	res, err := s.db.Exec(`UPDATE produk SET aktif = ? WHERE id = ?`, active, id)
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

const stockSelect = `SELECT p.id, p.sku, COALESCE(p.barcode, ''), p.nama, p.satuan, p.kategori,
	COALESCE(s.jumlah, 0), COALESCE(s.stok_minimum, 0)
	FROM produk p LEFT JOIN stok s ON s.produk_id = p.id AND s.cabang_id = ?`

func scanStock(r scanner) (StockItem, error) {
	var it StockItem
	err := r.Scan(&it.ProductID, &it.SKU, &it.Barcode, &it.Name, &it.Unit, &it.Category, &it.Quantity, &it.Minimum)
	it.Low = it.Quantity < it.Minimum
	return it, err
}

func (s *Store) branchExists(branchID int64) error {
	var one int
	err := s.db.QueryRow(`SELECT 1 FROM cabang WHERE id = ?`, branchID).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrBranchNotFound
	}
	return err
}

// Stock mengembalikan satu halaman stok produk aktif di sebuah cabang (urut nama) beserta jumlah total
// yang cocok. Produk tanpa baris stok dihitung jumlah 0 dan minimum 0.
func (s *Store) Stock(branchID int64, f ListFilter) ([]StockItem, int, error) {
	if err := s.branchExists(branchID); err != nil {
		return nil, 0, err
	}
	where, args := ` WHERE p.aktif = 1`, []any{branchID}
	if f.LowOnly {
		where += ` AND COALESCE(s.jumlah, 0) < COALESCE(s.stok_minimum, 0)`
	}
	if f.Category != "" {
		where += ` AND p.kategori = ?`
		args = append(args, f.Category)
	}
	clause, qargs := searchClause(f.Query)
	where += clause
	args = append(args, qargs...)

	var total int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM produk p LEFT JOIN stok s ON s.produk_id = p.id AND s.cabang_id = ?`+where,
		args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := s.db.Query(stockSelect+where+` ORDER BY p.nama, p.id LIMIT ? OFFSET ?`, append(args, f.Limit, f.Offset)...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []StockItem{}
	for rows.Next() {
		it, err := scanStock(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, it)
	}
	return out, total, rows.Err()
}

// SetMinimum menetapkan batas stok minimum produk di satu cabang (membuat baris stok bila belum ada;
// jumlah stok yang sudah ada tidak berubah). Cabang dan produk dicek di pernyataan yang sama.
func (s *Store) SetMinimum(branchID, productID, minimum int64) (StockItem, error) {
	res, err := s.db.Exec(`INSERT INTO stok (cabang_id, produk_id, stok_minimum)
		SELECT c.id, p.id, ? FROM cabang c, produk p WHERE c.id = ? AND p.id = ?
		ON CONFLICT (cabang_id, produk_id) DO UPDATE SET stok_minimum = excluded.stok_minimum`, minimum, branchID, productID)
	if err != nil {
		return StockItem{}, err
	}
	if n, err := res.RowsAffected(); err != nil {
		return StockItem{}, err
	} else if n == 0 {
		if err := s.branchExists(branchID); err != nil {
			return StockItem{}, err
		}
		return StockItem{}, ErrNotFound
	}
	return scanStock(s.db.QueryRow(stockSelect+` WHERE p.id = ?`, branchID, productID))
}
