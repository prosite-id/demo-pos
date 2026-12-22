package product

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

const maxIssues = 100

// Kolom lembar impor. Judul kolom tidak peka huruf besar/kecil; spasi dianggap garis bawah.
var importColumns = []string{"sku", "barcode", "nama", "satuan", "kategori", "harga_beli", "harga_jual", "stok_awal", "stok_minimum"}

var (
	// Hanya ".0" tunggal yang boleh menyusul: "15.000" di Indonesia berarti lima belas ribu, bukan 15.
	wholeNumberRe = regexp.MustCompile(`^[0-9]{1,15}(\.0)?$`)
	scientificRe  = regexp.MustCompile(`^[0-9]+(\.[0-9]+)?[eE][+-]?[0-9]+$`)
)

// ImportIssue adalah satu temuan pada baris lembar kerja (Row = nomor baris di Excel; 0 = tingkat berkas).
type ImportIssue struct {
	Row     int    `json:"row"`
	Field   string `json:"field,omitempty"`
	Message string `json:"message"`
}

// ImportResult adalah hasil impor. Bila Errors tidak kosong, tidak ada yang disimpan. DryRun = hanya
// pemeriksaan: hitungannya sama dengan impor sungguhan tetapi tidak ada yang disimpan.
type ImportResult struct {
	DryRun       bool          `json:"dry_run"`
	Created      int           `json:"created"`       // produk baru
	Existing     int           `json:"existing"`      // SKU sudah ada: data master tidak diubah
	StockSet     int           `json:"stock_set"`     // baris stok awal yang diterapkan
	StockSkipped int           `json:"stock_skipped"` // stok awal dilewati karena produk sudah punya riwayat stok
	MinimumSet   int           `json:"minimum_set"`
	Warnings     []ImportIssue `json:"warnings"`
	Errors       []ImportIssue `json:"errors"`
}

func (r *ImportResult) fail(row int, field, msg string) {
	if len(r.Errors) < maxIssues {
		r.Errors = append(r.Errors, ImportIssue{Row: row, Field: field, Message: msg})
	}
}

func (r *ImportResult) warn(row int, field, msg string) {
	if len(r.Warnings) < maxIssues {
		r.Warnings = append(r.Warnings, ImportIssue{Row: row, Field: field, Message: msg})
	}
}

// importRow adalah satu baris lembar yang sudah tervalidasi. Stock/Minimum nil = kolom kosong.
type importRow struct {
	Row     int
	Product NewProduct
	HasCost bool // kolom harga_beli diisi
	Stock   *int64
	Minimum *int64
}

// ImportOptions mengatur satu impor. BranchID wajib bila lembar memuat kolom stok.
type ImportOptions struct {
	BranchID int64
	UserID   int64
	DryRun   bool
}

// Import membaca berkas Excel/CSV data (produk, harga, dan stok awal) lalu menyimpannya dalam satu transaksi:
// bila ada baris yang salah, tidak ada yang disimpan. Produk dicocokkan lewat SKU; SKU yang sudah ada tidak
// diubah datanya, hanya stok awal/minimumnya (stok awal hanya diterapkan pada produk yang belum punya
// riwayat stok di cabang itu, sehingga mengulang impor yang sama tidak menggandakan stok).
func (s *Service) Import(data []byte, opt ImportOptions) (ImportResult, error) {
	res := ImportResult{DryRun: opt.DryRun, Warnings: []ImportIssue{}, Errors: []ImportIssue{}}
	rows, err := readSheet(data)
	if err != nil {
		return res, err
	}
	if len(rows) == 0 {
		return res, ValidationError("berkas kosong: baris pertama harus berisi judul kolom")
	}
	cols, hasStock := headerColumns(rows[0], &res)
	if len(res.Errors) > 0 {
		return res, nil
	}
	if len(rows) == 1 {
		return res, ValidationError("berkas tidak berisi data produk")
	}
	if hasStock && opt.BranchID <= 0 {
		return res, ValidationError("branch_id wajib diisi bila lembar memuat kolom stok_awal atau stok_minimum")
	}
	if !hasStock {
		opt.BranchID = 0
	}

	parsed := make([]importRow, 0, len(rows)-1)
	skus, barcodes := map[string]int{}, map[string]int{}
	for _, r := range rows[1:] {
		ir, ok := parseImportRow(r, cols, &res)
		if !ok {
			continue
		}
		if first, dup := skus[ir.Product.SKU]; dup {
			res.fail(r.Num, "sku", fmt.Sprintf("SKU %s dobel dengan baris %d", ir.Product.SKU, first))
			continue
		}
		skus[ir.Product.SKU] = r.Num
		if b := ir.Product.Barcode; b != "" {
			if first, dup := barcodes[b]; dup {
				res.fail(r.Num, "barcode", fmt.Sprintf("barcode %s dobel dengan baris %d", b, first))
				continue
			}
			barcodes[b] = r.Num
		}
		parsed = append(parsed, ir)
	}
	if len(res.Errors) > 0 {
		return res, nil
	}
	return s.store.ApplyImport(parsed, opt, res)
}

// headerColumns memetakan nama kolom ke indeksnya; judul tak dikenal, dobel, atau kolom wajib yang hilang
// dicatat sebagai galat. hasStock = ada kolom stok_awal atau stok_minimum.
func headerColumns(head sheetRow, res *ImportResult) (map[string]int, bool) {
	known := map[string]bool{}
	for _, c := range importColumns {
		known[c] = true
	}
	cols := map[string]int{}
	for i, raw := range head.Cells {
		name := strings.ReplaceAll(strings.ToLower(raw), " ", "_")
		switch {
		case name == "":
		case !known[name]:
			res.fail(head.Num, raw, "judul kolom tidak dikenal; kolom yang dipakai: "+strings.Join(importColumns, ", "))
		default:
			if _, dup := cols[name]; dup {
				res.fail(head.Num, name, "judul kolom dobel")
			}
			cols[name] = i
		}
	}
	for _, need := range []string{"sku", "nama", "harga_jual"} {
		if _, ok := cols[need]; !ok {
			res.fail(head.Num, need, "kolom wajib tidak ada")
		}
	}
	_, a := cols["stok_awal"]
	_, m := cols["stok_minimum"]
	return cols, a || m
}

func parseImportRow(r sheetRow, cols map[string]int, res *ImportResult) (importRow, bool) {
	get := func(name string) string {
		if i, ok := cols[name]; ok && i < len(r.Cells) {
			return r.Cells[i]
		}
		return ""
	}
	before := len(res.Errors)
	fail := func(field string, err error) { res.fail(r.Num, field, err.Error()) }
	ir := importRow{Row: r.Num}

	// SKU dan barcode berupa teks; sel angka yang ditulis Excel dalam notasi ilmiah tidak bisa dipercaya.
	for _, f := range []string{"sku", "barcode"} {
		if scientificRe.MatchString(get(f)) {
			res.fail(r.Num, f, "terbaca sebagai angka notasi ilmiah; format kolom sebagai Teks lalu isi ulang")
		}
	}
	var err error
	if ir.Product.SKU, err = validSKU(get("sku")); err != nil {
		fail("sku", err)
	}
	if ir.Product.Barcode, err = validBarcode(get("barcode")); err != nil {
		fail("barcode", err)
	}
	if ir.Product.Name, err = validName(get("nama")); err != nil {
		fail("nama", err)
	}
	ir.Product.Unit = get("satuan")
	if ir.Product.Unit == "" {
		ir.Product.Unit = defaultUnit
	}
	if ir.Product.Unit, err = validUnit(ir.Product.Unit); err != nil {
		fail("satuan", err)
	}
	if ir.Product.Category, err = validCategory(get("kategori")); err != nil {
		fail("kategori", err)
	}

	if v := get("harga_beli"); v != "" {
		ir.HasCost = true
		if ir.Product.PurchasePrice, err = wholeNumber("harga_beli", v, maxPrice); err != nil {
			fail("harga_beli", err)
		}
	}
	if v := get("harga_jual"); v == "" {
		res.fail(r.Num, "harga_jual", "harga_jual wajib diisi")
	} else if ir.Product.SellingPrice, err = wholeNumber("harga_jual", v, maxPrice); err != nil {
		fail("harga_jual", err)
	}
	for _, c := range []struct {
		name string
		max  int64
		dst  **int64
	}{{"stok_awal", maxQuantityImport, &ir.Stock}, {"stok_minimum", maxMinimum, &ir.Minimum}} {
		v := get(c.name)
		if v == "" {
			continue
		}
		n, err := wholeNumber(c.name, v, c.max)
		if err != nil {
			fail(c.name, err)
			continue
		}
		*c.dst = &n
	}
	return ir, len(res.Errors) == before
}

// maxQuantityImport sama dengan batas jumlah per baris pada penerimaan barang dan opname.
const maxQuantityImport = 1_000_000

// wholeNumber membaca bilangan bulat 0..max; "15000" dan "15000.0" diterima (bukan "15.000"), format lain (pemisah ribuan,
// "Rp", desimal, notasi ilmiah) ditolak agar tidak salah baca nominal.
func wholeNumber(label, v string, max int64) (int64, error) {
	if !wholeNumberRe.MatchString(v) {
		return 0, ValidationError(label + " harus bilangan bulat tanpa titik ribuan atau simbol, mis. 15000")
	}
	n, err := strconv.ParseInt(strings.SplitN(v, ".", 2)[0], 10, 64)
	if err != nil || n < 0 || n > max {
		return 0, ValidationError(fmt.Sprintf("%s harus 0 sampai %d", label, max))
	}
	return n, nil
}
