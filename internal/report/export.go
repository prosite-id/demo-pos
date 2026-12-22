package report

import (
	"archive/zip"
	"bytes"
	"encoding/csv"
	"encoding/xml"
	"strconv"
	"strings"
)

// Format ekspor.
const (
	FormatCSV  = "csv"
	FormatXLSX = "xlsx"
)

const utf8BOM = "\xef\xbb\xbf"

// cell adalah satu sel ekspor: angka (rupiah/jumlah) atau teks.
type cell struct {
	text  string
	num   int64
	isNum bool
}

func text(s string) cell { return cell{text: s} }
func num(n int64) cell   { return cell{num: n, isNum: true} }

// table menyusun judul kolom, baris data, dan baris total dari laporan.
func (r Report) table() [][]cell {
	var head []string
	switch r.GroupBy {
	case GroupBranch:
		head = []string{"Cabang"}
	case GroupProduct:
		head = []string{"SKU", "Produk"}
	default:
		head = []string{"Tanggal"}
	}
	head = append(head, "Transaksi", "Penjualan Kotor", "Diskon", "Omzet Bersih", "HPP", "Laba Kotor")
	header := make([]cell, len(head))
	for i, h := range head {
		header[i] = text(h)
	}
	line := func(label []cell, x Row) []cell {
		return append(label, num(x.Transactions), num(x.GrossSales), num(x.Discount), num(x.NetSales), num(x.COGS), num(x.GrossProfit))
	}
	out := [][]cell{header}
	for _, x := range r.Rows {
		label := []cell{text(x.Label)}
		if r.GroupBy == GroupProduct {
			label = []cell{text(x.Key), text(x.Label)}
		}
		out = append(out, line(label, x))
	}
	total := []cell{text("Total")}
	if r.GroupBy == GroupProduct {
		total = append(total, text(""))
	}
	return append(out, line(total, r.Totals))
}

// safeText menetralkan sel teks yang diawali karakter rumus agar tidak dijalankan spreadsheet
// (CSV/formula injection pada nama produk atau cabang). Angka tidak lewat sini.
func safeText(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}

// CSV menulis laporan sebagai CSV UTF-8 dengan BOM agar Excel membaca huruf non-ASCII dengan benar.
func (r Report) CSV() ([]byte, error) {
	var buf bytes.Buffer
	buf.WriteString(utf8BOM)
	w := csv.NewWriter(&buf)
	for _, row := range r.table() {
		rec := make([]string, len(row))
		for i, c := range row {
			if c.isNum {
				rec[i] = strconv.FormatInt(c.num, 10)
			} else {
				rec[i] = safeText(c.text)
			}
		}
		if err := w.Write(rec); err != nil {
			return nil, err
		}
	}
	w.Flush()
	return buf.Bytes(), w.Error()
}

// XLSX menulis laporan sebagai berkas Excel (satu lembar). Teks disimpan sebagai inline string,
// bukan rumus, jadi tidak ada risiko formula injection.
func (r Report) XLSX() ([]byte, error) {
	var sheet bytes.Buffer
	sheet.WriteString(xml.Header)
	sheet.WriteString(`<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData>`)
	for ri, row := range r.table() {
		sheet.WriteString(`<row r="` + strconv.Itoa(ri+1) + `">`)
		for ci, c := range row {
			ref := string(rune('A'+ci)) + strconv.Itoa(ri+1)
			if c.isNum {
				sheet.WriteString(`<c r="` + ref + `"><v>` + strconv.FormatInt(c.num, 10) + `</v></c>`)
				continue
			}
			sheet.WriteString(`<c r="` + ref + `" t="inlineStr"><is><t xml:space="preserve">`)
			if err := xml.EscapeText(&sheet, []byte(c.text)); err != nil {
				return nil, err
			}
			sheet.WriteString(`</t></is></c>`)
		}
		sheet.WriteString(`</row>`)
	}
	sheet.WriteString(`</sheetData></worksheet>`)

	parts := []struct{ name, body string }{
		{"[Content_Types].xml", xml.Header + `<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">` +
			`<Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>` +
			`<Default Extension="xml" ContentType="application/xml"/>` +
			`<Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/>` +
			`<Override PartName="/xl/worksheets/sheet1.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"/></Types>`},
		{"_rels/.rels", xml.Header + `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">` +
			`<Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="xl/workbook.xml"/></Relationships>`},
		{"xl/workbook.xml", xml.Header + `<workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" ` +
			`xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships">` +
			`<sheets><sheet name="Laporan" sheetId="1" r:id="rId1"/></sheets></workbook>`},
		{"xl/_rels/workbook.xml.rels", xml.Header + `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">` +
			`<Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet1.xml"/></Relationships>`},
		{"xl/worksheets/sheet1.xml", sheet.String()},
	}
	var out bytes.Buffer
	zw := zip.NewWriter(&out)
	for _, p := range parts {
		f, err := zw.Create(p.name)
		if err != nil {
			return nil, err
		}
		if _, err := f.Write([]byte(p.body)); err != nil {
			return nil, err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}
