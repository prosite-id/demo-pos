package product

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
)

// makeXLSX membuat berkas .xlsx minimal. Nilai string disimpan sebagai shared string, int sebagai sel angka,
// dan string berawalan "inline:" sebagai inlineStr. sheetFile = nama berkas lembar pertama di dalam zip.
func makeXLSX(t *testing.T, sheetFile string, rows [][]any) []byte {
	t.Helper()
	var shared []string
	var sheet strings.Builder
	sheet.WriteString(`<?xml version="1.0"?><worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData>`)
	for i, row := range rows {
		fmt.Fprintf(&sheet, `<row r="%d">`, i+1)
		for j, v := range row {
			ref := string(rune('A'+j)) + strconv.Itoa(i+1)
			switch x := v.(type) {
			case nil:
			case int:
				fmt.Fprintf(&sheet, `<c r="%s"><v>%d</v></c>`, ref, x)
			case string:
				if s, ok := strings.CutPrefix(x, "inline:"); ok {
					fmt.Fprintf(&sheet, `<c r="%s" t="inlineStr"><is><t>%s</t></is></c>`, ref, xmlEscape(s))
					continue
				}
				fmt.Fprintf(&sheet, `<c r="%s" t="s"><v>%d</v></c>`, ref, len(shared))
				shared = append(shared, x)
			}
		}
		sheet.WriteString(`</row>`)
	}
	sheet.WriteString(`</sheetData></worksheet>`)

	var ss strings.Builder
	ss.WriteString(`<?xml version="1.0"?><sst xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">`)
	for _, s := range shared {
		ss.WriteString(`<si><t>` + xmlEscape(s) + `</t></si>`)
	}
	ss.WriteString(`</sst>`)

	files := map[string]string{
		"xl/workbook.xml": `<?xml version="1.0"?><workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" ` +
			`xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><sheets>` +
			`<sheet name="Produk" sheetId="1" r:id="rId7"/><sheet name="Lain" sheetId="2" r:id="rId8"/></sheets></workbook>`,
		"xl/_rels/workbook.xml.rels": `<?xml version="1.0"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">` +
			`<Relationship Id="rId7" Target="worksheets/` + sheetFile + `"/><Relationship Id="rId8" Target="worksheets/lain.xml"/></Relationships>`,
		"xl/sharedStrings.xml":       ss.String(),
		"xl/worksheets/" + sheetFile: sheet.String(),
		"xl/worksheets/lain.xml":     `<?xml version="1.0"?><worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData><row r="1"><c r="A1"><v>999</v></c></row></sheetData></worksheet>`,
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write([]byte(body))
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func xmlEscape(s string) string {
	var b bytes.Buffer
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}

func (e *env) upload(user, path string, file []byte) *httptest.ResponseRecorder {
	e.t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, _ := mw.CreateFormFile("file", "produk.xlsx")
	_, _ = fw.Write(file)
	_ = mw.Close()
	req := httptest.NewRequest("POST", path, &buf)
	req.RemoteAddr = "192.0.2.1:4000"
	req.Header.Set("Content-Type", mw.FormDataContentType())
	if tok := e.tok[user]; tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	rec := httptest.NewRecorder()
	e.mux.ServeHTTP(rec, req)
	return rec
}

var importHead = []any{"SKU", "Barcode", "Nama", "Satuan", "Kategori", "Harga Beli", "Harga Jual", "Stok Awal", "Stok Minimum"}

func goodRows() [][]any {
	return [][]any{
		importHead,
		{"kopi-01", "8991111", "Kopi Bubuk 200g", "pak", "Minuman", 12000, 15000, 40, 10},
		{"TEH-01", nil, "inline:Teh Celup", nil, "Minuman", "9000", 12000, 25, nil},
		{nil, nil, nil, nil, nil, nil, nil, nil, nil}, // baris kosong dilewati
		{"GULA-1", "8992222", "Gula 1kg", "kg", nil, 13000, 16000, 0, 5},
	}
}

func (e *env) count(q string, args ...any) int {
	e.t.Helper()
	var n int
	if err := e.conn.QueryRow(q, args...).Scan(&n); err != nil {
		e.t.Fatal(err)
	}
	return n
}

func TestImportXLSXMembuatProdukDanStokAwal(t *testing.T) {
	e := newEnv(t)
	rec := e.upload("owner", "/api/products/import?branch_id="+id(e.cabA), makeXLSX(t, "sheet2.xml", goodRows()))
	e.want(rec, http.StatusOK)
	res := decodeAs[ImportResult](t, rec)
	if res.DryRun || res.Created != 3 || res.Existing != 0 || res.StockSet != 2 || res.MinimumSet != 2 || len(res.Errors) != 0 {
		t.Fatalf("hasil tak terduga: %+v", res)
	}

	var sku, unit, cat string
	var buy, sell int64
	if err := e.conn.QueryRow(`SELECT sku, satuan, kategori, harga_beli, harga_jual FROM produk WHERE barcode = '8991111'`).
		Scan(&sku, &unit, &cat, &buy, &sell); err != nil {
		t.Fatal(err)
	}
	if sku != "KOPI-01" || unit != "pak" || cat != "Minuman" || buy != 12000 || sell != 15000 {
		t.Fatalf("produk salah: %s %s %s %d %d", sku, unit, cat, buy, sell)
	}
	// Barcode kosong disimpan NULL (UNIQUE tidak boleh bentrok antar produk tanpa barcode).
	if n := e.count(`SELECT COUNT(*) FROM produk WHERE barcode IS NULL`); n != 1 {
		t.Fatalf("produk tanpa barcode = %d", n)
	}
	if n := e.count(`SELECT jumlah FROM stok s JOIN produk p ON p.id = s.produk_id WHERE p.sku = 'KOPI-01' AND s.cabang_id = ?`, e.cabA); n != 40 {
		t.Fatalf("stok kopi = %d", n)
	}
	if n := e.count(`SELECT stok_minimum FROM stok s JOIN produk p ON p.id = s.produk_id WHERE p.sku = 'KOPI-01'`); n != 10 {
		t.Fatalf("minimum kopi = %d", n)
	}
	if n := e.count(`SELECT COUNT(*) FROM mutasi_stok WHERE referensi = ? AND jenis = 'penerimaan' AND pengguna_id = 1`, importRef); n != 2 {
		t.Fatalf("mutasi stok awal = %d", n)
	}
	if n := e.count(`SELECT COUNT(*) FROM log_aktivitas WHERE aksi = 'produk.impor' AND cabang_id = ? AND pengguna_id = 1`, e.cabA); n != 1 {
		t.Fatalf("log impor = %d", n)
	}

	// Stok terlihat di API stok cabang; kasir sudah bisa mencari produk lewat barcode.
	st := decodeAs[page[StockItem]](t, e.as("kepala", "GET", "/api/branches/"+id(e.cabA)+"/stock", nil))
	if st.Total != 3 {
		t.Fatalf("total stok = %d", st.Total)
	}
	e.want(e.as("kasir", "GET", "/api/products/barcode/8991111", nil), http.StatusOK)
}

func TestImportDryRunTidakMenyimpan(t *testing.T) {
	e := newEnv(t)
	file := makeXLSX(t, "sheet1.xml", goodRows())
	rec := e.upload("owner", "/api/products/import?dry_run=true&branch_id="+id(e.cabA), file)
	e.want(rec, http.StatusOK)
	dry := decodeAs[ImportResult](t, rec)
	if !dry.DryRun || dry.Created != 3 || dry.StockSet != 2 {
		t.Fatalf("hasil dry run: %+v", dry)
	}
	if n := e.count(`SELECT COUNT(*) FROM produk`) + e.count(`SELECT COUNT(*) FROM stok`) +
		e.count(`SELECT COUNT(*) FROM mutasi_stok`) + e.count(`SELECT COUNT(*) FROM log_aktivitas`); n != 0 {
		t.Fatalf("dry run menulis %d baris", n)
	}
	real := decodeAs[ImportResult](t, e.upload("owner", "/api/products/import?branch_id="+id(e.cabA), file))
	if real.Created != dry.Created || real.StockSet != dry.StockSet || real.MinimumSet != dry.MinimumSet {
		t.Fatalf("dry run %+v != impor %+v", dry, real)
	}
}

func TestImportUlangTidakMenggandakanStok(t *testing.T) {
	e := newEnv(t)
	file := makeXLSX(t, "sheet1.xml", goodRows())
	e.want(e.upload("owner", "/api/products/import?branch_id="+id(e.cabA), file), http.StatusOK)

	rec := e.upload("owner", "/api/products/import?branch_id="+id(e.cabA), file)
	e.want(rec, http.StatusOK)
	res := decodeAs[ImportResult](t, rec)
	if res.Created != 0 || res.Existing != 3 || res.StockSet != 0 || res.StockSkipped != 2 {
		t.Fatalf("impor ulang: %+v", res)
	}
	if n := e.count(`SELECT jumlah FROM stok s JOIN produk p ON p.id = s.produk_id WHERE p.sku = 'TEH-01'`); n != 25 {
		t.Fatalf("stok teh = %d", n)
	}
	if n := e.count(`SELECT COUNT(*) FROM produk`); n != 3 {
		t.Fatalf("produk = %d", n)
	}
}

func TestImportProdukSudahAdaTidakDiubah(t *testing.T) {
	e := newEnv(t)
	e.newProduct(map[string]any{"sku": "KOPI-01", "name": "Kopi Lama", "purchase_price": 1000, "selling_price": 2000})
	rows := [][]any{importHead, {"KOPI-01", nil, "Kopi Baru", nil, nil, 5000, 9000, 7, nil}}
	rec := e.upload("owner", "/api/products/import?branch_id="+id(e.cabA), makeXLSX(t, "sheet1.xml", rows))
	e.want(rec, http.StatusOK)
	res := decodeAs[ImportResult](t, rec)
	if res.Existing != 1 || res.Created != 0 || res.StockSet != 1 || len(res.Warnings) != 1 {
		t.Fatalf("hasil: %+v", res)
	}
	var name string
	var sell int64
	if err := e.conn.QueryRow(`SELECT nama, harga_jual FROM produk WHERE sku = 'KOPI-01'`).Scan(&name, &sell); err != nil {
		t.Fatal(err)
	}
	if name != "Kopi Lama" || sell != 2000 {
		t.Fatalf("master berubah: %s %d", name, sell)
	}
}

func TestImportBarisSalahMembatalkanSemua(t *testing.T) {
	e := newEnv(t)
	e.newProduct(map[string]any{"sku": "ADA-1", "barcode": "8990000", "name": "Sudah Ada", "selling_price": 1000})
	rows := [][]any{
		importHead,
		{"OK-1", nil, "Baik", nil, nil, 1000, 2000, 5, nil},            // baris 2: benar
		{"BAD-1", nil, "Harga Titik", nil, nil, nil, "15.000", 1, nil}, // baris 3: pemisah ribuan
		{"OK-1", nil, "Dobel SKU", nil, nil, nil, 2000, 1, nil},        // baris 4: SKU dobel
		{"BAD-3", nil, "", nil, nil, nil, 2000, 1, nil},                // baris 5: nama kosong
		{"BAD-4", nil, "Stok Negatif", nil, nil, nil, 2000, "-3", nil}, // baris 6
	}
	rec := e.upload("owner", "/api/products/import?branch_id="+id(e.cabA), makeXLSX(t, "sheet1.xml", rows))
	e.want(rec, http.StatusUnprocessableEntity)
	res := decodeAs[ImportResult](t, rec)
	got := map[int]string{}
	for _, is := range res.Errors {
		got[is.Row] = is.Field
	}
	want := map[int]string{3: "harga_jual", 4: "sku", 5: "nama", 6: "stok_awal"}
	if len(got) != len(want) {
		t.Fatalf("galat = %+v", res.Errors)
	}
	for row, field := range want {
		if got[row] != field {
			t.Fatalf("baris %d: field %q, diharapkan %q (%+v)", row, got[row], field, res.Errors)
		}
	}
	if n := e.count(`SELECT COUNT(*) FROM produk`); n != 1 {
		t.Fatalf("produk = %d, impor harus batal total", n)
	}
	if n := e.count(`SELECT COUNT(*) FROM log_aktivitas WHERE aksi = 'produk.impor'`); n != 0 {
		t.Fatal("impor gagal tidak boleh dicatat")
	}
}

func TestImportBarcodeBentrokDenganProdukDiDatabaseBatalTotal(t *testing.T) {
	e := newEnv(t)
	e.newProduct(map[string]any{"sku": "ADA-1", "barcode": "8990000", "name": "Sudah Ada", "selling_price": 1000})
	rows := [][]any{
		{"sku", "nama", "harga_jual", "barcode"},
		{"BARU-1", "Baru Satu", 1000, nil},
		{"BARU-2", "Baru Dua", 1000, "8990000"},
	}
	rec := e.upload("owner", "/api/products/import", makeXLSX(t, "sheet1.xml", rows))
	e.want(rec, http.StatusUnprocessableEntity)
	if n := e.count(`SELECT COUNT(*) FROM produk`); n != 1 {
		t.Fatalf("produk = %d: BARU-1 tidak boleh tersimpan", n)
	}
}

func TestImportJudulKolom(t *testing.T) {
	e := newEnv(t)
	for name, rows := range map[string][][]any{
		"tak dikenal":  {{"sku", "nama", "harga_jual", "stok_awl"}, {"A", "A", 1, 1}},
		"wajib hilang": {{"sku", "nama"}, {"A", "A"}},
		"dobel":        {{"sku", "nama", "harga_jual", "SKU"}, {"A", "A", 1, "B"}},
		"tanpa baris":  {{"sku", "nama", "harga_jual"}},
	} {
		rec := e.upload("owner", "/api/products/import", makeXLSX(t, "sheet1.xml", rows))
		if rec.Code != http.StatusUnprocessableEntity && rec.Code != http.StatusBadRequest {
			t.Fatalf("%s: status %d: %s", name, rec.Code, rec.Body)
		}
	}
	if n := e.count(`SELECT COUNT(*) FROM produk`); n != 0 {
		t.Fatalf("produk = %d", n)
	}
}

func TestImportTanpaKolomStokTidakButuhCabang(t *testing.T) {
	e := newEnv(t)
	rows := [][]any{{"sku", "nama", "harga_jual"}, {"A-1", "Satu", 1000}}
	rec := e.upload("owner", "/api/products/import", makeXLSX(t, "sheet1.xml", rows))
	e.want(rec, http.StatusOK)
	if n := e.count(`SELECT COUNT(*) FROM stok`); n != 0 {
		t.Fatalf("stok = %d", n)
	}
}

func TestImportCabang(t *testing.T) {
	e := newEnv(t)
	file := makeXLSX(t, "sheet1.xml", goodRows())
	e.want(e.upload("owner", "/api/products/import", file), http.StatusBadRequest)               // kolom stok, tanpa cabang
	e.want(e.upload("owner", "/api/products/import?branch_id=abc", file), http.StatusBadRequest) // bukan angka
	e.want(e.upload("owner", "/api/products/import?branch_id=99", file), http.StatusNotFound)    // cabang tak ada
	if n := e.count(`SELECT COUNT(*) FROM produk`); n != 0 {
		t.Fatalf("produk = %d", n)
	}
}

func TestImportHakAkses(t *testing.T) {
	e := newEnv(t)
	file := makeXLSX(t, "sheet1.xml", goodRows())
	path := "/api/products/import?branch_id=" + id(e.cabA)
	e.want(e.upload("", path, file), http.StatusUnauthorized)
	e.want(e.upload("kasir", path, file), http.StatusForbidden)
	e.want(e.upload("kepala", path, file), http.StatusForbidden)
	if n := e.count(`SELECT COUNT(*) FROM produk`); n != 0 {
		t.Fatalf("produk = %d", n)
	}
}

func TestImportCSV(t *testing.T) {
	e := newEnv(t)
	csv := "\xef\xbb\xbfsku;nama;harga_jual;harga_beli;stok_awal\r\n" +
		"CSV-1;\"Susu; Kental\";18000;15000;12\r\n\r\n" +
		"CSV-2;Roti;5000;;\r\n"
	rec := e.upload("owner", "/api/products/import?branch_id="+id(e.cabA), []byte(csv))
	e.want(rec, http.StatusOK)
	res := decodeAs[ImportResult](t, rec)
	if res.Created != 2 || res.StockSet != 1 {
		t.Fatalf("hasil: %+v", res)
	}
	var name string
	if err := e.conn.QueryRow(`SELECT nama FROM produk WHERE sku = 'CSV-1'`).Scan(&name); err != nil || name != "Susu; Kental" {
		t.Fatalf("nama = %q, %v", name, err)
	}
}

func TestImportBerkasRusakAtauTerlaluBesar(t *testing.T) {
	e := newEnv(t)
	e.want(e.upload("owner", "/api/products/import", []byte("PK\x03\x04bukan zip")), http.StatusBadRequest)
	e.want(e.upload("owner", "/api/products/import", []byte("")), http.StatusBadRequest)
	e.want(e.upload("owner", "/api/products/import", bytes.Repeat([]byte("a"), maxImportBytes+10)), http.StatusRequestEntityTooLarge)

	// Bukan multipart.
	e.want(e.as("owner", "POST", "/api/products/import", "sku,nama,harga_jual\nA,B,1\n"), http.StatusBadRequest)
}

func TestImportBatasBaris(t *testing.T) {
	e := newEnv(t)
	var b strings.Builder
	b.WriteString("sku,nama,harga_jual\n")
	for i := 0; i < maxImportRows+1; i++ {
		fmt.Fprintf(&b, "S%d,Produk %d,1000\n", i, i)
	}
	e.want(e.upload("owner", "/api/products/import", []byte(b.String())), http.StatusBadRequest)
	if n := e.count(`SELECT COUNT(*) FROM produk`); n != 0 {
		t.Fatalf("produk = %d", n)
	}
}

func TestImportNotasiIlmiahDitolak(t *testing.T) {
	e := newEnv(t)
	rows := [][]any{{"sku", "barcode", "nama", "harga_jual"}, {"A-1", "inline:8.99111E+12", "Satu", 1000}}
	rec := e.upload("owner", "/api/products/import", makeXLSX(t, "sheet1.xml", rows))
	e.want(rec, http.StatusUnprocessableEntity)
	if !strings.Contains(rec.Body.String(), "notasi ilmiah") {
		t.Fatalf("pesan: %s", rec.Body)
	}
}

func TestImportBukanXLSXLembarPertama(t *testing.T) {
	// Lembar pertama dipilih lewat workbook.xml, bukan menurut nama berkas: lembar "Lain" tidak dipakai.
	rows, err := readSheet(makeXLSX(t, "sheet9.xml", [][]any{{"a", "b"}, {1, "c"}}))
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 || rows[1].Cells[0] != "1" || rows[1].Cells[1] != "c" {
		t.Fatalf("baris: %+v", rows)
	}
}
