package product

import (
	"archive/zip"
	"bytes"
	"encoding/csv"
	"encoding/xml"
	"errors"
	"io"
	"path"
	"strconv"
	"strings"
)

const (
	maxImportBytes = 5 << 20  // ukuran berkas unggahan
	maxEntryBytes  = 32 << 20 // hasil dekompresi satu bagian xlsx; menahan zip bomb
	maxImportRows  = 5000
	maxImportCols  = 30
)

// sheetRow adalah satu baris lembar kerja. Num = nomor baris seperti yang dilihat pengguna di Excel.
type sheetRow struct {
	Num   int
	Cells []string
}

var errBadSheet = ValidationError("berkas tidak bisa dibaca: unggah .xlsx atau .csv yang valid")

// readSheet membaca lembar pertama berkas Excel (.xlsx) atau CSV; format dikenali dari isinya.
// Baris kosong dilewati dan semua sel dipangkas spasinya.
func readSheet(data []byte) ([]sheetRow, error) {
	var rows []sheetRow
	var err error
	if bytes.HasPrefix(data, []byte("PK\x03\x04")) {
		rows, err = readXLSX(data)
	} else {
		rows, err = readCSV(data)
	}
	if err != nil {
		return nil, err
	}
	out := rows[:0]
	for _, r := range rows {
		if !blankRow(r.Cells) {
			out = append(out, r)
		}
	}
	if len(out) > maxImportRows+1 {
		return nil, ValidationError("maksimal 5000 baris produk per impor")
	}
	return out, nil
}

func blankRow(cells []string) bool {
	for _, c := range cells {
		if c != "" {
			return false
		}
	}
	return true
}

func readCSV(data []byte) ([]sheetRow, error) {
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	r := csv.NewReader(bytes.NewReader(data))
	r.FieldsPerRecord = -1
	r.LazyQuotes = true
	// Excel berbahasa Indonesia mengekspor CSV dengan titik koma.
	first, _, _ := bytes.Cut(data, []byte("\n"))
	if bytes.Contains(first, []byte(";")) && !bytes.Contains(first, []byte(",")) {
		r.Comma = ';'
	}
	var rows []sheetRow
	for n := 1; ; n++ {
		rec, err := r.Read()
		if errors.Is(err, io.EOF) {
			return rows, nil
		}
		if err != nil {
			return nil, errBadSheet
		}
		if len(rec) > maxImportCols {
			// Sel di luar batas hanya ditolak bila terisi.
			if !blankRow(trimAll(rec[maxImportCols:])) {
				return nil, ValidationError("terlalu banyak kolom")
			}
			rec = rec[:maxImportCols]
		}
		rows = append(rows, sheetRow{Num: n, Cells: trimAll(rec)})
		if len(rows) > 4*maxImportRows {
			return nil, ValidationError("maksimal 5000 baris produk per impor")
		}
	}
}

func trimAll(cells []string) []string {
	out := make([]string, len(cells))
	for i, c := range cells {
		out[i] = strings.TrimSpace(c)
	}
	return out
}

// Struktur XML minimal xlsx (SpreadsheetML).
type (
	xWorkbook struct {
		Sheets []struct {
			RID string `xml:"http://schemas.openxmlformats.org/officeDocument/2006/relationships id,attr"`
		} `xml:"sheets>sheet"`
	}
	xRels struct {
		Rels []struct {
			ID     string `xml:"Id,attr"`
			Target string `xml:"Target,attr"`
		} `xml:"Relationship"`
	}
	xText struct {
		T []string `xml:"t"`
		R []struct {
			T string `xml:"t"`
		} `xml:"r"`
	}
	xSharedStrings struct {
		SI []xText `xml:"si"`
	}
	xCell struct {
		Ref string `xml:"r,attr"`
		T   string `xml:"t,attr"`
		V   string `xml:"v"`
		IS  xText  `xml:"is"`
	}
	xWorksheet struct {
		Rows []struct {
			R     int     `xml:"r,attr"`
			Cells []xCell `xml:"c"`
		} `xml:"sheetData>row"`
	}
)

func (t xText) String() string {
	var b strings.Builder
	for _, s := range t.T {
		b.WriteString(s)
	}
	for _, r := range t.R {
		b.WriteString(r.T)
	}
	return b.String()
}

func readXLSX(data []byte) ([]sheetRow, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, errBadSheet
	}
	files := make(map[string]*zip.File, len(zr.File))
	for _, f := range zr.File {
		files[f.Name] = f
	}
	sheetPath, err := firstSheetPath(files)
	if err != nil {
		return nil, err
	}
	var shared []string
	if f := files["xl/sharedStrings.xml"]; f != nil {
		var ss xSharedStrings
		if err := decodeZipXML(f, &ss); err != nil {
			return nil, err
		}
		for _, si := range ss.SI {
			shared = append(shared, si.String())
		}
	}
	f := files[sheetPath]
	if f == nil {
		return nil, errBadSheet
	}
	var ws xWorksheet
	if err := decodeZipXML(f, &ws); err != nil {
		return nil, err
	}
	var rows []sheetRow
	for i, xr := range ws.Rows {
		num := xr.R
		if num <= 0 {
			num = i + 1
		}
		cells := make([]string, 0, 16)
		for _, c := range xr.Cells {
			col, ok := columnIndex(c.Ref)
			if !ok {
				return nil, errBadSheet
			}
			val, err := cellValue(c, shared)
			if err != nil {
				return nil, err
			}
			if col >= maxImportCols {
				if val != "" {
					return nil, ValidationError("terlalu banyak kolom")
				}
				continue
			}
			for len(cells) <= col {
				cells = append(cells, "")
			}
			cells[col] = val
		}
		rows = append(rows, sheetRow{Num: num, Cells: cells})
		if len(rows) > 4*maxImportRows {
			return nil, ValidationError("maksimal 5000 baris produk per impor")
		}
	}
	return rows, nil
}

// firstSheetPath mencari berkas XML lembar pertama lewat workbook.xml dan relasinya.
func firstSheetPath(files map[string]*zip.File) (string, error) {
	wbf, relf := files["xl/workbook.xml"], files["xl/_rels/workbook.xml.rels"]
	if wbf == nil || relf == nil {
		return "", errBadSheet
	}
	var wb xWorkbook
	var rels xRels
	if err := decodeZipXML(wbf, &wb); err != nil {
		return "", err
	}
	if err := decodeZipXML(relf, &rels); err != nil {
		return "", err
	}
	if len(wb.Sheets) == 0 {
		return "", errBadSheet
	}
	for _, r := range rels.Rels {
		if r.ID != wb.Sheets[0].RID {
			continue
		}
		if strings.HasPrefix(r.Target, "/") {
			return strings.TrimPrefix(path.Clean(r.Target), "/"), nil
		}
		return path.Join("xl", r.Target), nil
	}
	return "", errBadSheet
}

func decodeZipXML(f *zip.File, v any) error {
	rc, err := f.Open()
	if err != nil {
		return errBadSheet
	}
	defer rc.Close()
	lr := &io.LimitedReader{R: rc, N: maxEntryBytes + 1}
	if err := xml.NewDecoder(lr).Decode(v); err != nil || lr.N <= 0 {
		return errBadSheet
	}
	return nil
}

// columnIndex mengubah referensi sel ("C12") menjadi indeks kolom berbasis nol (2).
func columnIndex(ref string) (int, bool) {
	n, i := 0, 0
	for ; i < len(ref) && ref[i] >= 'A' && ref[i] <= 'Z'; i++ {
		n = n*26 + int(ref[i]-'A') + 1
		if n > 1000 {
			return 0, false
		}
	}
	if i == 0 {
		return 0, false
	}
	return n - 1, true
}

func cellValue(c xCell, shared []string) (string, error) {
	switch c.T {
	case "s":
		i, err := strconv.Atoi(strings.TrimSpace(c.V))
		if err != nil || i < 0 || i >= len(shared) {
			return "", errBadSheet
		}
		return strings.TrimSpace(shared[i]), nil
	case "inlineStr":
		return strings.TrimSpace(c.IS.String()), nil
	case "e":
		return "", ValidationError("sel berisi galat Excel (mis. #REF!) di " + c.Ref)
	}
	return strings.TrimSpace(c.V), nil
}
