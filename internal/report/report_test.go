package report

import (
	"archive/zip"
	"bytes"
	"database/sql"
	"encoding/csv"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"app/db"
	"app/internal/auth"
)

const testSecret = "0123456789abcdef0123456789abcdef"

// Nama produk berbahaya: diawali rumus dan memuat karakter khusus XML.
const evilName = `=1+1<&>"x"`

type env struct {
	t    *testing.T
	conn *sql.DB
	mux  *http.ServeMux
	tok  map[string]string
	n    int // pencacah nomor transaksi
}

// Hash kata sandi sengaja lambat, jadi akun dibuat lewat alur auth sungguhan hanya sekali per proses test;
// env berikutnya memasukkan baris yang sama lewat SQL (ID deterministik: owner=1, kepala=2, kasir=3, kasirb=4).
type seedData struct{ hash, tok map[string]string }

var (
	seedOnce sync.Once
	seed     seedData
	staff    = []auth.NewUser{
		{Username: "owner", Name: "Owner", Role: auth.RoleOwner, Password: "owner-pass-1"},
		{Username: "kepala", Name: "Kepala", Role: auth.RoleKepalaToko, Password: "kepala-pass-1", BranchID: 1},
		{Username: "kasir", Name: "Kasir", Role: auth.RoleKasir, Password: "kasir-pass-1", BranchID: 1},
		{Username: "kasirb", Name: "Kasir B", Role: auth.RoleKasir, Password: "kasir-pass-2", BranchID: 2},
	}
)

func newBase(t *testing.T) (*env, *auth.Service) {
	t.Helper()
	conn, err := db.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	if err := db.Migrate(conn); err != nil {
		t.Fatal(err)
	}
	asvc, err := auth.NewService(auth.NewStore(conn), testSecret)
	if err != nil {
		t.Fatal(err)
	}
	e := &env{t: t, conn: conn, mux: http.NewServeMux(), tok: map[string]string{}}
	authH := auth.NewHandler(asvc)
	authH.Register(e.mux)
	NewHandler(NewService(NewStore(conn)), authH).Register(e.mux)
	e.insert(`INSERT INTO cabang (kode, nama) VALUES ('A', 'Toko Utama')`)
	e.insert(`INSERT INTO cabang (kode, nama) VALUES ('B', 'Cabang B')`)
	return e, asvc
}

func loadSeed(t *testing.T) seedData {
	t.Helper()
	seedOnce.Do(func() {
		e, asvc := newBase(t)
		seed = seedData{hash: map[string]string{}, tok: map[string]string{}}
		for _, u := range staff {
			if _, err := asvc.CreateUser(u); err != nil {
				t.Fatal(err)
			}
			rec := e.do("POST", "/api/auth/login", "", map[string]string{"username": u.Username, "password": u.Password})
			if rec.Code != http.StatusOK {
				t.Fatalf("login %s: %d %s", u.Username, rec.Code, rec.Body)
			}
			var out struct{ Token string }
			_ = json.Unmarshal(rec.Body.Bytes(), &out)
			seed.tok[u.Username] = out.Token
			var h string
			if err := e.conn.QueryRow(`SELECT sandi_hash FROM pengguna WHERE username = ?`, u.Username).Scan(&h); err != nil {
				t.Fatal(err)
			}
			seed.hash[u.Username] = h
		}
	})
	if len(seed.tok) != len(staff) {
		t.Fatal("seed pengguna gagal dibuat")
	}
	return seed
}

func (e *env) insert(q string, args ...any) int64 {
	e.t.Helper()
	res, err := e.conn.Exec(q, args...)
	if err != nil {
		e.t.Fatalf("%s: %v", q, err)
	}
	id, _ := res.LastInsertId()
	return id
}

func (e *env) do(method, path, token string, body any) *httptest.ResponseRecorder {
	e.t.Helper()
	var buf bytes.Buffer
	if body != nil {
		_ = json.NewEncoder(&buf).Encode(body)
	}
	req := httptest.NewRequest(method, path, &buf)
	req.RemoteAddr = "192.0.2.1:4000"
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	e.mux.ServeHTTP(rec, req)
	return rec
}

func (e *env) get(user, path string) *httptest.ResponseRecorder {
	e.t.Helper()
	return e.do("GET", path, e.tok[user], nil)
}

func (e *env) want(rec *httptest.ResponseRecorder, code int) *httptest.ResponseRecorder {
	e.t.Helper()
	if rec.Code != code {
		e.t.Fatalf("status %d, diharapkan %d: %s", rec.Code, code, rec.Body)
	}
	return rec
}

// sale mencatat satu transaksi beserta itemnya. Tiap item: {produk, jumlah, diskon}; harga jual dan harga beli
// diambil dari produk. Transaksi ditulis langsung lewat SQL agar waktu dan status bisa ditentukan.
type line struct{ product, qty, discount int64 }

func (e *env) sale(branch, shift, cashier int64, status, at string, lines ...line) {
	e.t.Helper()
	var sub, disc int64
	type priced struct {
		line
		sell, buy int64
	}
	var ps []priced
	for _, l := range lines {
		var sell, buy int64
		if err := e.conn.QueryRow(`SELECT harga_jual, harga_beli FROM produk WHERE id = ?`, l.product).Scan(&sell, &buy); err != nil {
			e.t.Fatal(err)
		}
		ps = append(ps, priced{l, sell, buy})
		sub += sell * l.qty
		disc += l.discount
	}
	id := e.insert(`INSERT INTO transaksi (nomor, cabang_id, shift_id, kasir_id, status, subtotal, diskon, total, dibuat_pada)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`, fmt.Sprintf("TRX-%d", e.nextN()), branch, shift, cashier, status, sub, disc, sub-disc, at)
	for _, p := range ps {
		e.insert(`INSERT INTO transaksi_item (transaksi_id, produk_id, jumlah, harga_jual, harga_beli, diskon) VALUES (?, ?, ?, ?, ?, ?)`,
			id, p.product, p.qty, p.sell, p.buy, p.discount)
	}
}

func (e *env) nextN() int { e.n++; return e.n }

// newEnv menyiapkan: kopi (beli 9000, jual 15000), teh (3000/5000), evil (1000/2000); transaksi:
//
//	T1 A 12-01 10:00 selesai  kopi×2 diskon 3000    → kotor 30000, HPP 18000
//	T2 A 12-01 23:59:59 selesai teh×3 + kopi×1       → kotor 30000, HPP 18000
//	T3 A 12-02 00:00:00 selesai kopi×1               → kotor 15000, HPP 9000
//	T4 B 12-01 12:00 selesai  evil×5                 → kotor 10000, HPP 5000
//	dikecualikan: void, refund, ditahan (12-01) dan selesai 11-30 23:59:59 serta 12-03 00:00:00.
func newEnv(t *testing.T) *env {
	t.Helper()
	s := loadSeed(t)
	e, _ := newBase(t)
	for i, u := range staff {
		var branch any
		if u.BranchID != 0 {
			branch = u.BranchID
		}
		if id := e.insert(`INSERT INTO pengguna (cabang_id, nama, username, sandi_hash, peran) VALUES (?, ?, ?, ?, ?)`,
			branch, u.Name, u.Username, s.hash[u.Username], string(u.Role)); id != int64(i+1) {
			t.Fatalf("ID pengguna %s tidak deterministik: %d", u.Username, id)
		}
	}
	e.tok = s.tok
	kopi := e.insert(`INSERT INTO produk (sku, nama, harga_beli, harga_jual) VALUES ('KOPI', 'Kopi', 9000, 15000)`)
	teh := e.insert(`INSERT INTO produk (sku, nama, harga_beli, harga_jual) VALUES ('TEH', 'Teh', 3000, 5000)`)
	evil := e.insert(`INSERT INTO produk (sku, nama, harga_beli, harga_jual) VALUES ('EVIL', ?, 1000, 2000)`, evilName)
	shiftA := e.insert(`INSERT INTO shift (cabang_id, kasir_id) VALUES (1, 3)`)
	shiftB := e.insert(`INSERT INTO shift (cabang_id, kasir_id) VALUES (2, 4)`)

	e.sale(1, shiftA, 3, "selesai", "2026-12-01T10:00:00Z", line{kopi, 2, 3000})
	e.sale(1, shiftA, 3, "selesai", "2026-12-01T23:59:59Z", line{teh, 3, 0}, line{kopi, 1, 0})
	e.sale(1, shiftA, 3, "selesai", "2026-12-02T00:00:00Z", line{kopi, 1, 0})
	e.sale(2, shiftB, 4, "selesai", "2026-12-01T12:00:00Z", line{evil, 5, 0})
	e.sale(1, shiftA, 3, "void", "2026-12-01T11:00:00Z", line{kopi, 10, 0})
	e.sale(1, shiftA, 3, "refund", "2026-12-01T11:30:00Z", line{kopi, 10, 0})
	e.sale(1, shiftA, 3, "ditahan", "2026-12-01T11:40:00Z", line{kopi, 10, 0})
	e.sale(1, shiftA, 3, "selesai", "2026-11-30T23:59:59Z", line{kopi, 10, 0})
	e.sale(1, shiftA, 3, "selesai", "2026-12-03T00:00:00Z", line{kopi, 10, 0})
	return e
}

func decodeReport(t *testing.T, rec *httptest.ResponseRecorder) Report {
	t.Helper()
	var r Report
	if err := json.Unmarshal(rec.Body.Bytes(), &r); err != nil {
		t.Fatalf("json: %v: %s", err, rec.Body)
	}
	return r
}

func row(key string, tx, gross, disc, net, cogs, profit int64) Row {
	return Row{Key: key, Transactions: tx, GrossSales: gross, Discount: disc, NetSales: net, COGS: cogs, GrossProfit: profit}
}

// sameRow membandingkan angka dan kunci (label diperiksa terpisah).
func sameRow(t *testing.T, name string, got, want Row) {
	t.Helper()
	got.Label = ""
	if got != want {
		t.Errorf("%s: %+v, diharapkan %+v", name, got, want)
	}
}

const paths = "/api/reports/sales"

func TestAksesHanyaOwner(t *testing.T) {
	e := newEnv(t)
	for _, p := range []string{paths, paths + "/export"} {
		q := p + "?from=2026-12-01&to=2026-12-02"
		e.want(e.do("GET", q, "", nil), http.StatusUnauthorized)
		e.want(e.get("kasir", q), http.StatusForbidden)
		e.want(e.get("kepala", q), http.StatusForbidden)
		e.want(e.get("owner", q), http.StatusOK)
	}
}

func TestLaporanHarian(t *testing.T) {
	e := newEnv(t)
	r := decodeReport(t, e.want(e.get("owner", paths+"?from=2026-12-01&to=2026-12-02"), http.StatusOK))
	if r.GroupBy != GroupDay || r.From != "2026-12-01" || r.To != "2026-12-02" {
		t.Fatalf("metadata: %+v", r)
	}
	// Hanya transaksi selesai dalam rentang; void/refund/ditahan dan di luar rentang tidak dihitung.
	sameRow(t, "total", r.Totals, row("", 4, 85000, 3000, 82000, 50000, 32000))
	if len(r.Rows) != 2 {
		t.Fatalf("baris: %+v", r.Rows)
	}
	sameRow(t, "12-01", r.Rows[0], row("2026-12-01", 3, 70000, 3000, 67000, 41000, 26000))
	sameRow(t, "12-02", r.Rows[1], row("2026-12-02", 1, 15000, 0, 15000, 9000, 6000))
	if r.Rows[0].Label != "2026-12-01" {
		t.Errorf("label: %q", r.Rows[0].Label)
	}
}

func TestLaporanPerCabangDanProduk(t *testing.T) {
	e := newEnv(t)
	one := decodeReport(t, e.want(e.get("owner", paths+"?from=2026-12-01&to=2026-12-01&branch_id=1"), http.StatusOK))
	sameRow(t, "cabang 1", one.Totals, row("", 2, 60000, 3000, 57000, 36000, 21000))
	if one.BranchID != 1 {
		t.Errorf("branch_id: %d", one.BranchID)
	}

	br := decodeReport(t, e.want(e.get("owner", paths+"?from=2026-12-01&to=2026-12-02&group_by=branch"), http.StatusOK))
	if len(br.Rows) != 2 || br.Rows[0].Label != "Toko Utama" || br.Rows[1].Label != "Cabang B" {
		t.Fatalf("per cabang: %+v", br.Rows)
	}
	sameRow(t, "A", br.Rows[0], row("1", 3, 75000, 3000, 72000, 45000, 27000))
	sameRow(t, "B", br.Rows[1], row("2", 1, 10000, 0, 10000, 5000, 5000))

	pr := decodeReport(t, e.want(e.get("owner", paths+"?from=2026-12-01&to=2026-12-02&group_by=product"), http.StatusOK))
	if len(pr.Rows) != 3 {
		t.Fatalf("per produk: %+v", pr.Rows)
	}
	// Urut menurut SKU: EVIL, KOPI, TEH. Jumlah transaksi per produk tidak aditif; total tetap 4.
	sameRow(t, "EVIL", pr.Rows[0], row("EVIL", 1, 10000, 0, 10000, 5000, 5000))
	sameRow(t, "KOPI", pr.Rows[1], row("KOPI", 3, 60000, 3000, 57000, 36000, 21000))
	sameRow(t, "TEH", pr.Rows[2], row("TEH", 1, 15000, 0, 15000, 9000, 6000))
	if pr.Totals.Transactions != 4 {
		t.Errorf("total transaksi unik: %d", pr.Totals.Transactions)
	}
}

func TestLaporanKosong(t *testing.T) {
	e := newEnv(t)
	rec := e.want(e.get("owner", paths+"?from=2025-01-01&to=2025-01-31"), http.StatusOK)
	if !strings.Contains(rec.Body.String(), `"rows":[]`) {
		t.Errorf("rows harus [] bukan null: %s", rec.Body)
	}
	sameRow(t, "total", decodeReport(t, rec).Totals, row("", 0, 0, 0, 0, 0, 0))
}

func TestValidasi(t *testing.T) {
	e := newEnv(t)
	for _, q := range []string{
		"", "?from=2026-12-01", "?to=2026-12-01", "?from=2026-12-1&to=2026-12-02", "?from=2026-02-30&to=2026-03-01",
		"?from=abc&to=2026-12-02", "?from=2026-12-02&to=2026-12-01",
		"?from=2025-12-01&to=2026-12-02", // 367 hari
		"?from=2026-12-01&to=2026-12-02&group_by=kasir", "?from=2026-12-01&to=2026-12-02&branch_id=abc",
		"?from=2026-12-01&to=2026-12-02&branch_id=0", "?from=2026-12-01&to=2026-12-02&branch_id=-1",
	} {
		for _, p := range []string{paths, paths + "/export"} {
			if rec := e.get("owner", p+q); rec.Code != http.StatusBadRequest {
				t.Errorf("%s%s: status %d, diharapkan 400: %s", p, q, rec.Code, rec.Body)
			}
		}
	}
	// 366 hari tepat masih sah.
	e.want(e.get("owner", paths+"?from=2025-12-02&to=2026-12-02"), http.StatusOK)
	e.want(e.get("owner", paths+"?from=2026-12-01&to=2026-12-02&branch_id=99"), http.StatusNotFound)
	e.want(e.get("owner", paths+"/export?from=2026-12-01&to=2026-12-02&format=pdf"), http.StatusBadRequest)
}

func TestEksporCSV(t *testing.T) {
	e := newEnv(t)
	rec := e.want(e.get("owner", paths+"/export?from=2026-12-01&to=2026-12-02&group_by=product"), http.StatusOK)
	if ct := rec.Header().Get("Content-Type"); ct != "text/csv; charset=utf-8" {
		t.Errorf("content-type: %q", ct)
	}
	if cd := rec.Header().Get("Content-Disposition"); cd != `attachment; filename="laporan-penjualan-2026-12-01_2026-12-02.csv"` {
		t.Errorf("content-disposition: %q", cd)
	}
	body := rec.Body.Bytes()
	if !bytes.HasPrefix(body, []byte(utf8BOM)) {
		t.Error("CSV harus diawali BOM UTF-8")
	}
	recs, err := csv.NewReader(bytes.NewReader(bytes.TrimPrefix(body, []byte(utf8BOM)))).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	want := [][]string{
		{"SKU", "Produk", "Transaksi", "Penjualan Kotor", "Diskon", "Omzet Bersih", "HPP", "Laba Kotor"},
		{"EVIL", "'" + evilName, "1", "10000", "0", "10000", "5000", "5000"},
		{"KOPI", "Kopi", "3", "60000", "3000", "57000", "36000", "21000"},
		{"TEH", "Teh", "1", "15000", "0", "15000", "9000", "6000"},
		{"Total", "", "4", "85000", "3000", "82000", "50000", "32000"},
	}
	if len(recs) != len(want) {
		t.Fatalf("baris CSV: %q", recs)
	}
	for i := range want {
		if strings.Join(recs[i], "|") != strings.Join(want[i], "|") {
			t.Errorf("baris %d: %q, diharapkan %q", i, recs[i], want[i])
		}
	}
}

func TestEksporXLSX(t *testing.T) {
	e := newEnv(t)
	rec := e.want(e.get("owner", paths+"/export?from=2026-12-01&to=2026-12-02&group_by=product&format=xlsx"), http.StatusOK)
	if ct := rec.Header().Get("Content-Type"); ct != "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet" {
		t.Errorf("content-type: %q", ct)
	}
	if cd := rec.Header().Get("Content-Disposition"); !strings.HasSuffix(cd, `.xlsx"`) {
		t.Errorf("content-disposition: %q", cd)
	}
	zr, err := zip.NewReader(bytes.NewReader(rec.Body.Bytes()), int64(rec.Body.Len()))
	if err != nil {
		t.Fatalf("bukan zip sah: %v", err)
	}
	files := map[string]string{}
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(rc)
		rc.Close()
		files[f.Name] = string(b)
		// Setiap bagian harus XML yang well-formed.
		dec := xml.NewDecoder(strings.NewReader(string(b)))
		for {
			if _, err := dec.Token(); err == io.EOF {
				break
			} else if err != nil {
				t.Fatalf("%s: XML tidak sah: %v", f.Name, err)
			}
		}
	}
	for _, name := range []string{"[Content_Types].xml", "_rels/.rels", "xl/workbook.xml", "xl/_rels/workbook.xml.rels", "xl/worksheets/sheet1.xml"} {
		if files[name] == "" {
			t.Errorf("bagian %s tidak ada", name)
		}
	}
	sheet := files["xl/worksheets/sheet1.xml"]
	for _, frag := range []string{
		`<c r="A1" t="inlineStr"><is><t xml:space="preserve">SKU</t></is></c>`,
		`<c r="C3"><v>3</v></c>`, `<c r="H3"><v>21000</v></c>`, `<c r="H5"><v>32000</v></c>`,
		`=1+1&lt;&amp;&gt;&#34;x&#34;`, // nama produk disimpan sebagai teks ber-escape, bukan rumus
	} {
		if !strings.Contains(sheet, frag) {
			t.Errorf("sheet tidak memuat %q:\n%s", frag, sheet)
		}
	}
	if strings.Contains(sheet, "<f>") {
		t.Error("sheet tidak boleh memuat rumus")
	}
}

func TestSafeText(t *testing.T) {
	for in, want := range map[string]string{
		"": "", "Kopi": "Kopi", "=SUM(A1)": "'=SUM(A1)", "+1": "'+1", "-1": "'-1", "@x": "'@x", "\tx": "'\tx", "a=b": "a=b",
	} {
		if got := safeText(in); got != want {
			t.Errorf("safeText(%q) = %q, diharapkan %q", in, got, want)
		}
	}
}
