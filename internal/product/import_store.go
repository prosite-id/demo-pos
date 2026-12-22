package product

import (
	"database/sql"
	"errors"
	"fmt"

	"app/internal/audit"
)

// importRef adalah referensi mutasi stok untuk stok awal hasil impor.
const importRef = "IMPOR-AWAL"

// ApplyImport menulis baris impor dalam satu transaksi. Galat baris (barcode dipakai produk lain) dikumpulkan
// di res.Errors dan membatalkan seluruh impor, begitu juga dry run: transaksi di-rollback, jalur kodenya sama
// dengan impor sungguhan sehingga hitungan pratinjau identik. Pernyataan pertama adalah penulisan agar kunci
// tulis diambil di awal.
func (s *Store) ApplyImport(rows []importRow, opt ImportOptions, res ImportResult) (ImportResult, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return res, err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`UPDATE cabang SET id = id WHERE id = ?`, opt.BranchID); err != nil {
		return res, err
	}
	if opt.BranchID != 0 {
		var one int
		if err := tx.QueryRow(`SELECT 1 FROM cabang WHERE id = ?`, opt.BranchID).Scan(&one); errors.Is(err, sql.ErrNoRows) {
			return res, ErrBranchNotFound
		} else if err != nil {
			return res, err
		}
	}
	for _, r := range rows {
		if err := applyImportRow(tx, r, opt, &res); err != nil {
			return res, err
		}
	}
	if len(res.Errors) > 0 || opt.DryRun {
		return res, nil
	}
	if err := audit.Record(tx, audit.Entry{Action: audit.ActionImport, BranchID: opt.BranchID, UserID: opt.UserID,
		Entity: audit.EntityProduct, Detail: audit.ImportDetail{Created: res.Created, Existing: res.Existing,
			StockSet: res.StockSet, StockSkipped: res.StockSkipped}}); err != nil {
		return res, err
	}
	return res, tx.Commit()
}

func applyImportRow(tx *sql.Tx, r importRow, opt ImportOptions, res *ImportResult) error {
	p := r.Product
	var id int64
	cur, err := scanProduct(tx.QueryRow(`SELECT `+productCols+` FROM produk WHERE sku = ?`, p.SKU))
	switch {
	case err == nil:
		id = cur.ID
		res.Existing++
		if cur.Name != p.Name || cur.Barcode != p.Barcode || cur.Unit != p.Unit || cur.Category != p.Category ||
			cur.SellingPrice != p.SellingPrice || (r.HasCost && cur.PurchasePrice != p.PurchasePrice) {
			res.warn(r.Row, "sku", "SKU "+p.SKU+" sudah ada: data produk tidak diubah (ubah lewat master produk)")
		}
	case errors.Is(err, sql.ErrNoRows):
		var owner string
		if p.Barcode != "" {
			if err := tx.QueryRow(`SELECT sku FROM produk WHERE barcode = ?`, p.Barcode).Scan(&owner); err == nil {
				res.fail(r.Row, "barcode", "barcode "+p.Barcode+" sudah dipakai produk "+owner)
				return nil
			} else if !errors.Is(err, sql.ErrNoRows) {
				return err
			}
		}
		out, err := tx.Exec(`INSERT INTO produk (sku, barcode, nama, satuan, kategori, harga_beli, harga_jual)
			VALUES (?, ?, ?, ?, ?, ?, ?)`, p.SKU, nullable(p.Barcode), p.Name, p.Unit, p.Category, p.PurchasePrice, p.SellingPrice)
		if err != nil {
			return uniqueError(err)
		}
		if id, err = out.LastInsertId(); err != nil {
			return err
		}
		res.Created++
	default:
		return err
	}
	if opt.BranchID == 0 || (r.Stock == nil && r.Minimum == nil) {
		return nil
	}
	return applyImportStock(tx, id, r, opt, res)
}

// applyImportStock mengisi stok awal dan/atau stok minimum produk di cabang impor. Stok awal hanya masuk
// bila produk belum punya riwayat mutasi di cabang itu; selain itu dilewati dengan peringatan.
func applyImportStock(tx *sql.Tx, productID int64, r importRow, opt ImportOptions, res *ImportResult) error {
	if _, err := tx.Exec(`INSERT INTO stok (cabang_id, produk_id) VALUES (?, ?) ON CONFLICT DO NOTHING`,
		opt.BranchID, productID); err != nil {
		return err
	}
	if r.Minimum != nil {
		if _, err := tx.Exec(`UPDATE stok SET stok_minimum = ? WHERE cabang_id = ? AND produk_id = ?`,
			*r.Minimum, opt.BranchID, productID); err != nil {
			return err
		}
		res.MinimumSet++
	}
	if r.Stock == nil || *r.Stock == 0 {
		return nil
	}
	var moves int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM mutasi_stok WHERE cabang_id = ? AND produk_id = ?`,
		opt.BranchID, productID).Scan(&moves); err != nil {
		return err
	}
	if moves > 0 {
		res.StockSkipped++
		res.warn(r.Row, "stok_awal", fmt.Sprintf("stok awal %s dilewati: produk sudah punya riwayat stok di cabang ini", r.Product.SKU))
		return nil
	}
	if _, err := tx.Exec(`UPDATE stok SET jumlah = ? WHERE cabang_id = ? AND produk_id = ?`,
		*r.Stock, opt.BranchID, productID); err != nil {
		return err
	}
	if _, err := tx.Exec(`INSERT INTO mutasi_stok (cabang_id, produk_id, jenis, jumlah, referensi, pengguna_id)
		VALUES (?, ?, 'penerimaan', ?, ?, ?)`, opt.BranchID, productID, *r.Stock, importRef, opt.UserID); err != nil {
		return err
	}
	res.StockSet++
	return nil
}
