package stock

import (
	"net/http"
	"testing"
)

func tline(product, qty int64) m { return m{"product_id": product, "quantity": qty} }

func transferBody(to int64, items ...m) m { return m{"to_branch_id": to, "items": items} }

func TestTransferHakAkses(t *testing.T) {
	e := newEnv(t)
	e.insert(`INSERT INTO stok (cabang_id, produk_id, jumlah) VALUES (1, ?, 10)`, e.kopi)
	body := transferBody(2, tline(e.kopi, 1))
	for _, u := range []string{"kasir", "owner"} {
		e.want(e.as(u, "POST", "/api/stock/transfers", body), http.StatusForbidden)
	}
	e.want(e.do("POST", "/api/stock/transfers", "", body), http.StatusUnauthorized)
	e.want(e.as("kasir", "GET", "/api/stock/transfers", nil), http.StatusForbidden)
	e.want(e.as("kasir", "GET", "/api/stock/transfers/1", nil), http.StatusForbidden)
	e.want(e.as("kepala", "GET", "/api/stock/transfers", nil), http.StatusOK)
	e.want(e.as("owner", "GET", "/api/stock/transfers", nil), http.StatusOK)
	if e.count(`SELECT COUNT(*) FROM transfer_cabang`)+e.count(`SELECT COUNT(*) FROM mutasi_stok`) != 0 || e.stock(1, e.kopi) != 10 {
		t.Fatal("permintaan ditolak tidak boleh mengubah data")
	}
}

func TestTransferMemindahkanStok(t *testing.T) {
	e := newEnv(t)
	e.insert(`INSERT INTO stok (cabang_id, produk_id, jumlah) VALUES (1, ?, 10)`, e.kopi)
	e.insert(`INSERT INTO stok (cabang_id, produk_id, jumlah) VALUES (1, ?, 5)`, e.teh)
	e.insert(`INSERT INTO stok (cabang_id, produk_id, jumlah) VALUES (2, ?, 3)`, e.kopi)

	rec := e.as("kepala", "POST", "/api/stock/transfers", transferBody(2, tline(e.kopi, 4), tline(e.teh, 5)))
	e.want(rec, http.StatusCreated)
	tr := decodeAs[Transfer](t, rec)
	if tr.Number != "TF-1-000001" || tr.FromBranchID != 1 || tr.ToBranchID != 2 || tr.UserID != 2 || len(tr.Items) != 2 {
		t.Fatalf("transfer: %+v", tr)
	}
	if it := tr.Items[0]; it.ProductID != e.kopi || it.Quantity != 4 || it.SKU != "KOPI" {
		t.Fatalf("item kopi: %+v", it)
	}
	// Stok asal berkurang (boleh tepat 0), tujuan bertambah, baris stok tujuan dibuat bila belum ada.
	if e.stock(1, e.kopi) != 6 || e.stock(1, e.teh) != 0 || e.stock(2, e.kopi) != 7 || e.stock(2, e.teh) != 5 {
		t.Fatalf("stok A kopi=%d teh=%d, B kopi=%d teh=%d", e.stock(1, e.kopi), e.stock(1, e.teh), e.stock(2, e.kopi), e.stock(2, e.teh))
	}
	if n := e.count(`SELECT jumlah FROM mutasi_stok WHERE jenis = 'transfer_keluar' AND cabang_id = 1 AND produk_id = ? AND referensi = 'TF-1-000001' AND pengguna_id = 2`, e.kopi); n != -4 {
		t.Fatalf("mutasi keluar = %d, diharapkan -4", n)
	}
	if n := e.count(`SELECT jumlah FROM mutasi_stok WHERE jenis = 'transfer_masuk' AND cabang_id = 2 AND produk_id = ? AND referensi = 'TF-1-000001'`, e.kopi); n != 4 {
		t.Fatalf("mutasi masuk = %d, diharapkan 4", n)
	}
	if n := e.count(`SELECT COUNT(*) FROM transfer_stok WHERE transfer_id = ? AND dari_cabang_id = 1 AND ke_cabang_id = 2 AND pengguna_id = 2`, tr.ID); n != 2 {
		t.Fatalf("baris transfer_stok = %d, diharapkan 2", n)
	}

	// Detail dan daftar: kedua cabang melihatnya, cabang ketiga tidak.
	e.insert(`INSERT INTO cabang (kode, nama) VALUES ('C', 'Cabang C')`)
	got := decodeAs[Transfer](t, e.as("kepalab", "GET", "/api/stock/transfers/"+id64(tr.ID), nil))
	if got.Number != tr.Number || len(got.Items) != 2 {
		t.Fatalf("detail: %+v", got)
	}
	e.want(e.as("kepala", "GET", "/api/stock/transfers/"+id64(tr.ID), nil), http.StatusOK)
	e.want(e.as("owner", "GET", "/api/stock/transfers/"+id64(tr.ID), nil), http.StatusOK)
	e.want(e.as("kepala", "GET", "/api/stock/transfers/999", nil), http.StatusNotFound)
	e.want(e.as("kepala", "GET", "/api/stock/transfers/abc", nil), http.StatusBadRequest)
	type list struct {
		Items []Transfer
		Total int
	}
	for _, u := range []string{"kepala", "kepalab", "owner"} {
		if l := decodeAs[list](t, e.as(u, "GET", "/api/stock/transfers", nil)); l.Total != 1 || len(l.Items) != 1 || len(l.Items[0].Items) != 0 {
			t.Fatalf("%s: %+v", u, l)
		}
	}
	if l := decodeAs[list](t, e.as("owner", "GET", "/api/stock/transfers?branch_id=3", nil)); l.Total != 0 {
		t.Fatalf("owner cabang C: %+v", l)
	}
	e.want(e.as("owner", "GET", "/api/stock/transfers?branch_id=x", nil), http.StatusBadRequest)
}

func TestTransferKepalaCabangLainTidakBolehMelihat(t *testing.T) {
	e := newEnv(t)
	e.insert(`INSERT INTO cabang (kode, nama) VALUES ('C', 'Cabang C')`)
	e.insert(`INSERT INTO stok (cabang_id, produk_id, jumlah) VALUES (1, ?, 10)`, e.kopi)
	e.want(e.as("kepala", "POST", "/api/stock/transfers", transferBody(3, tline(e.kopi, 2))), http.StatusCreated)
	// Kepala cabang B bukan asal maupun tujuan.
	e.want(e.as("kepalab", "GET", "/api/stock/transfers/1", nil), http.StatusForbidden)
	if l := decodeAs[struct{ Total int }](t, e.as("kepalab", "GET", "/api/stock/transfers", nil)); l.Total != 0 {
		t.Fatalf("kepala B melihat %d transfer", l.Total)
	}
}

func TestTransferSelaluDariCabangSendiri(t *testing.T) {
	e := newEnv(t)
	e.insert(`INSERT INTO stok (cabang_id, produk_id, jumlah) VALUES (1, ?, 10)`, e.kopi)
	e.insert(`INSERT INTO stok (cabang_id, produk_id, jumlah) VALUES (2, ?, 10)`, e.kopi)
	// Cabang asal tidak bisa dikirim klien.
	e.want(e.as("kepalab", "POST", "/api/stock/transfers", m{"from_branch_id": 1, "to_branch_id": 2, "items": []m{tline(e.kopi, 1)}}), http.StatusBadRequest)
	e.want(e.as("kepalab", "POST", "/api/stock/transfers", transferBody(1, tline(e.kopi, 3))), http.StatusCreated)
	if e.stock(2, e.kopi) != 7 || e.stock(1, e.kopi) != 13 {
		t.Fatalf("stok B=%d A=%d", e.stock(2, e.kopi), e.stock(1, e.kopi))
	}
}

func TestTransferValidasi(t *testing.T) {
	e := newEnv(t)
	e.insert(`INSERT INTO stok (cabang_id, produk_id, jumlah) VALUES (1, ?, 10)`, e.kopi)
	bad := map[string]m{
		"tanpa tujuan":     {"items": []m{tline(e.kopi, 1)}},
		"tujuan nol":       transferBody(0, tline(e.kopi, 1)),
		"tujuan negatif":   transferBody(-1, tline(e.kopi, 1)),
		"tujuan sama":      transferBody(1, tline(e.kopi, 1)),
		"tanpa item":       transferBody(2),
		"produk kosong":    transferBody(2, m{"quantity": 1}),
		"jumlah kosong":    transferBody(2, m{"product_id": e.kopi}),
		"jumlah nol":       transferBody(2, tline(e.kopi, 0)),
		"jumlah negatif":   transferBody(2, tline(e.kopi, -1)),
		"jumlah kebesaran": transferBody(2, tline(e.kopi, 1_000_001)),
		"produk dobel":     transferBody(2, tline(e.kopi, 1), tline(e.kopi, 2)),
		"field asing":      {"to_branch_id": 2, "items": []m{tline(e.kopi, 1)}, "note": "x"},
	}
	for name, body := range bad {
		if rec := e.as("kepala", "POST", "/api/stock/transfers", body); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: status %d, diharapkan 400: %s", name, rec.Code, rec.Body)
		}
	}
	e.insert(`INSERT INTO cabang (kode, nama, aktif) VALUES ('X', 'Tutup', 0)`)
	unprocessable := map[string]m{
		"tujuan tidak ada":     transferBody(99, tline(e.kopi, 1)),
		"tujuan nonaktif":      transferBody(3, tline(e.kopi, 1)),
		"produk tidak ada":     transferBody(2, tline(9999, 1)),
		"produk nonaktif":      transferBody(2, tline(e.off, 1)),
		"baris sah lalu gagal": transferBody(2, tline(e.kopi, 1), tline(9999, 1)),
	}
	for name, body := range unprocessable {
		if rec := e.as("kepala", "POST", "/api/stock/transfers", body); rec.Code != http.StatusUnprocessableEntity {
			t.Errorf("%s: status %d, diharapkan 422: %s", name, rec.Code, rec.Body)
		}
	}
	assertNoTransfer(e, t)
	if e.stock(1, e.kopi) != 10 {
		t.Fatalf("stok asal berubah oleh permintaan yang ditolak: %d", e.stock(1, e.kopi))
	}
}

func TestTransferStokTidakCukup(t *testing.T) {
	e := newEnv(t)
	e.insert(`INSERT INTO stok (cabang_id, produk_id, jumlah) VALUES (1, ?, 5)`, e.kopi)
	e.insert(`INSERT INTO stok (cabang_id, produk_id, jumlah) VALUES (1, ?, -2)`, e.teh) // stok sistem negatif
	cases := map[string]m{
		"melebihi stok":        transferBody(2, tline(e.kopi, 6)),
		"stok negatif":         transferBody(2, tline(e.teh, 1)),
		"baris sah lalu gagal": transferBody(2, tline(e.kopi, 5), tline(e.teh, 1)),
	}
	for name, body := range cases {
		if rec := e.as("kepala", "POST", "/api/stock/transfers", body); rec.Code != http.StatusConflict {
			t.Errorf("%s: status %d, diharapkan 409: %s", name, rec.Code, rec.Body)
		}
	}
	// Produk aktif tanpa baris stok di cabang asal juga tidak punya stok untuk dikirim.
	baru := e.insert(`INSERT INTO produk (sku, nama, harga_jual) VALUES ('BARU', 'Baru', 1000)`)
	e.want(e.as("kepala", "POST", "/api/stock/transfers", transferBody(2, tline(baru, 1))), http.StatusConflict)

	assertNoTransfer(e, t)
	if e.stock(1, e.kopi) != 5 || e.stock(1, e.teh) != -2 || e.stock(2, e.kopi) != 0 {
		t.Fatalf("stok berubah: A kopi=%d teh=%d, B kopi=%d", e.stock(1, e.kopi), e.stock(1, e.teh), e.stock(2, e.kopi))
	}
	// Tepat sebesar stok diperbolehkan.
	e.want(e.as("kepala", "POST", "/api/stock/transfers", transferBody(2, tline(e.kopi, 5))), http.StatusCreated)
	if e.stock(1, e.kopi) != 0 || e.stock(2, e.kopi) != 5 {
		t.Fatalf("stok A=%d B=%d", e.stock(1, e.kopi), e.stock(2, e.kopi))
	}
}

func TestTransferTidakMengubahStokMinimumTujuan(t *testing.T) {
	e := newEnv(t)
	e.insert(`INSERT INTO stok (cabang_id, produk_id, jumlah, stok_minimum) VALUES (1, ?, 10, 8)`, e.kopi)
	e.insert(`INSERT INTO stok (cabang_id, produk_id, jumlah, stok_minimum) VALUES (2, ?, 1, 6)`, e.kopi)
	e.want(e.as("kepala", "POST", "/api/stock/transfers", transferBody(2, tline(e.kopi, 5))), http.StatusCreated)
	if e.count(`SELECT stok_minimum FROM stok WHERE cabang_id = 1 AND produk_id = ?`, e.kopi) != 8 ||
		e.count(`SELECT stok_minimum FROM stok WHERE cabang_id = 2 AND produk_id = ?`, e.kopi) != 6 {
		t.Fatal("transfer tidak boleh mengubah stok_minimum")
	}
	// Stok asal jadi 5 < 8: peringatan muncul untuk cabang asal; tujuan jadi 6 = minimum: aman.
	a := decodeAs[struct{ Total int }](t, e.as("owner", "GET", "/api/stock/alerts", nil))
	if a.Total != 1 {
		t.Fatalf("peringatan = %d, diharapkan 1", a.Total)
	}
}

func assertNoTransfer(e *env, t *testing.T) {
	t.Helper()
	if n := e.count(`SELECT COUNT(*) FROM transfer_cabang`) + e.count(`SELECT COUNT(*) FROM transfer_stok`) + e.count(`SELECT COUNT(*) FROM mutasi_stok`); n != 0 {
		t.Fatalf("ada %d baris tersisa dari permintaan yang ditolak", n)
	}
}
