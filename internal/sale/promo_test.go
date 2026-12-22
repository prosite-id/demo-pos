package sale

import (
	"net/http"
	"testing"

	"app/internal/promo"
)

const (
	dulu     = "2000-01-01"
	nanti    = "2999-12-31"
	kemarin1 = "2000-12-31"
)

// newPromo menyimpan promo langsung ke basis data; product/branch 0 = semua.
func (e *env) newPromo(kind string, value, product, branch int64, mulai, selesai string, aktif int) int64 {
	e.t.Helper()
	var p, b any
	if product != 0 {
		p = product
	}
	if branch != 0 {
		b = branch
	}
	return e.insert(`INSERT INTO promo (nama, jenis, nilai, produk_id, cabang_id, mulai, selesai, aktif)
		VALUES ('P', ?, ?, ?, ?, ?, ?, ?)`, kind, value, p, b, mulai, selesai, aktif)
}

func (e *env) sell(user string, lines []m, pays ...m) Sale {
	e.t.Helper()
	rec := e.as(user, "POST", "/api/sales", m{"items": lines, "payments": pays})
	e.want(rec, http.StatusCreated)
	return decodeAs[Sale](e.t, rec)
}

func TestDiskonPromoPersenPadaProduk(t *testing.T) {
	e := newEnv(t)
	e.openShift("kasir", e.reg)
	e.newPromo("persen", 10, e.kopi, 0, dulu, nanti, 1)

	// Kopi 2 x 15.000 = 30.000, diskon 10% = 3.000; teh tidak kena promo.
	sl := e.sell("kasir", items(e.kopi, 2, e.teh, 1), cash(50000))
	if sl.Subtotal != 35000 || sl.Discount != 3000 || sl.Total != 32000 {
		t.Fatalf("total: %+v", sl)
	}
	if sl.Change == nil || *sl.Change != 18000 {
		t.Fatalf("kembalian dihitung dari total setelah diskon: %v", sl.Change)
	}
	if len(sl.Payments) != 1 || sl.Payments[0].Amount != 32000 {
		t.Fatalf("pembayaran: %+v", sl.Payments)
	}
	for _, it := range sl.Items {
		want := int64(0)
		if it.ProductID == e.kopi {
			want = 3000
		}
		if it.Discount != want || it.LineTotal != it.Quantity*it.UnitPrice-want {
			t.Errorf("item %d: %+v", it.ProductID, it)
		}
	}
	// Riwayat dan baca ulang memberi angka yang sama.
	if got := decodeAs[Sale](t, e.as("kasir", "GET", "/api/sales/"+id64(sl.ID), nil)); got.Discount != 3000 || got.Total != 32000 {
		t.Errorf("baca ulang: %+v", got)
	}
}

func TestDiskonPromoNominalPerSatuanDibatasiHarga(t *testing.T) {
	e := newEnv(t)
	e.openShift("kasir", e.reg)
	e.newPromo("nominal", 2500, e.kopi, 0, dulu, nanti, 1)
	e.newPromo("nominal", 9000, e.teh, 0, dulu, nanti, 1) // melebihi harga teh Rp5.000

	sl := e.sell("kasir", items(e.kopi, 2, e.teh, 3), cash(100000))
	// Kopi: 2 x 2.500 = 5.000. Teh: potongan dibatasi Rp5.000 per satuan x 3 = 15.000 (gratis).
	if sl.Subtotal != 15000*2+5000*3 || sl.Discount != 5000+15000 || sl.Total != 45000-20000 {
		t.Fatalf("total: %+v", sl)
	}
}

func TestPromoSemuaProdukDanTidakDitumpuk(t *testing.T) {
	e := newEnv(t)
	e.openShift("kasir", e.reg)
	e.newPromo("persen", 5, 0, 0, dulu, nanti, 1)         // semua produk: 5%
	e.newPromo("persen", 10, e.kopi, 0, dulu, nanti, 1)   // kopi: 10% (lebih besar dari 5%)
	e.newPromo("nominal", 100, e.kopi, 0, dulu, nanti, 1) // kopi: Rp100 (lebih kecil)

	sl := e.sell("kasir", items(e.kopi, 1, e.teh, 2), cash(50000))
	// Kopi: terbaik 10% = 1.500 (bukan 5%+10%+100). Teh 2 x 5.000: 5% = 500.
	if sl.Subtotal != 25000 || sl.Discount != 2000 || sl.Total != 23000 {
		t.Fatalf("total: %+v", sl)
	}
}

func TestPromoDiluarSyaratTidakBerlaku(t *testing.T) {
	e := newEnv(t)
	e.openShift("kasir", e.reg)
	e.newPromo("persen", 50, e.kopi, 0, dulu, kemarin1, 1)      // kedaluwarsa
	e.newPromo("persen", 50, e.kopi, 0, "2998-01-01", nanti, 1) // belum mulai
	e.newPromo("persen", 50, e.kopi, 0, dulu, nanti, 0)         // dinonaktifkan
	e.newPromo("persen", 50, e.kopi, 2, dulu, nanti, 1)         // cabang lain
	e.newPromo("persen", 50, e.teh, 0, dulu, nanti, 1)          // produk lain

	sl := e.sell("kasir", items(e.kopi, 1), cash(15000))
	if sl.Discount != 0 || sl.Total != 15000 {
		t.Fatalf("tidak boleh ada diskon: %+v", sl)
	}
}

func TestPromoBatasTanggalInklusifDanCabang(t *testing.T) {
	e := newEnv(t)
	e.openShift("kasir", e.reg)
	e.openShift("kasirb", e.regB)
	today := promo.Today()
	e.newPromo("persen", 20, e.kopi, 1, today, today, 1) // hanya cabang 1, hanya hari ini

	sl := e.sell("kasir", items(e.kopi, 1), cash(15000))
	if sl.Discount != 3000 || sl.Total != 12000 {
		t.Fatalf("cabang 1 hari ini: %+v", sl)
	}
	slB := e.sell("kasirb", items(e.kopi, 1), cash(15000))
	if slB.Discount != 0 || slB.Total != 15000 {
		t.Fatalf("cabang 2 tidak berhak: %+v", slB)
	}
}

func TestPromoPadaTransaksiDitahanTetapSaatDibayar(t *testing.T) {
	e := newEnv(t)
	e.openShift("kasir", e.reg)
	promoID := e.newPromo("persen", 10, e.kopi, 0, dulu, nanti, 1)

	rec := e.as("kasir", "POST", "/api/sales/hold", m{"items": items(e.kopi, 2)})
	e.want(rec, http.StatusCreated)
	held := decodeAs[Sale](t, rec)
	if held.Subtotal != 30000 || held.Discount != 3000 || held.Total != 27000 {
		t.Fatalf("ditahan: %+v", held)
	}

	// Promo dicabut sebelum dibayar: harga dan diskon tetap seperti saat ditahan.
	e.insert(`UPDATE promo SET aktif = 0 WHERE id = ?`, promoID)
	rec = e.as("kasir", "POST", "/api/sales/"+id64(held.ID)+"/pay", m{"payments": []m{cash(27000)}})
	e.want(rec, http.StatusOK)
	paid := decodeAs[Sale](t, rec)
	if paid.Status != StatusCompleted || paid.Discount != 3000 || paid.Total != 27000 || paid.Change == nil || *paid.Change != 0 {
		t.Fatalf("dibayar: %+v", paid)
	}
	// Membayar sebesar subtotal (tanpa diskon) tidak cocok untuk transaksi lain: kurang bayar tetap ditolak.
	rec = e.as("kasir", "POST", "/api/sales/hold", m{"items": items(e.kopi, 2)})
	e.want(rec, http.StatusCreated)
	h2 := decodeAs[Sale](t, rec)
	e.want(e.as("kasir", "POST", "/api/sales/"+id64(h2.ID)+"/pay", m{"payments": []m{cash(h2.Total - 1)}}), http.StatusBadRequest)
}

func TestDiskonTidakBisaDikirimKlien(t *testing.T) {
	e := newEnv(t)
	e.openShift("kasir", e.reg)
	rec := e.as("kasir", "POST", "/api/sales", m{"items": []m{{"product_id": e.kopi, "quantity": 1, "discount": 5000}}, "payments": []m{cash(15000)}})
	e.want(rec, http.StatusBadRequest)
	rec = e.as("kasir", "POST", "/api/sales", m{"items": items(e.kopi, 1), "payments": []m{cash(15000)}, "promo_id": 1})
	e.want(rec, http.StatusBadRequest)
}

func TestPromoMenutupTotalSehinggaNonTunaiTepat(t *testing.T) {
	e := newEnv(t)
	e.openShift("kasir", e.reg)
	e.newPromo("persen", 100, e.teh, 0, dulu, nanti, 1)

	// Teh gratis (diskon 100%): yang harus dibayar hanya kopi, dan non-tunai harus pas dengan total setelah diskon.
	sl := e.sell("kasir", items(e.kopi, 1, e.teh, 1), qris(15000, "R1"))
	if sl.Subtotal != 20000 || sl.Discount != 5000 || sl.Total != 15000 {
		t.Fatalf("total: %+v", sl)
	}
}
