package sale

import (
	"net/http"
	"testing"

	"app/internal/shift"
)

// sellOne menjual 2 kopi (Rp30.000, tunai pas) sebagai kasir dan mengembalikan transaksinya.
func (e *env) sellOne(user string) Sale {
	e.t.Helper()
	rec := e.as(user, "POST", "/api/sales", m{"items": items(e.kopi, 2), "payments": []m{cash(30000)}})
	e.want(rec, http.StatusCreated)
	return decodeAs[Sale](e.t, rec)
}

// approval meminta token persetujuan ke Kepala Toko (lewat kata sandi) atas nama user.
func (e *env) approval(user, action string, id int64) string {
	e.t.Helper()
	rec := e.as(user, "POST", "/api/auth/supervisor-approval",
		m{"supervisor": "kepala", "password": "kepala-pass-1", "action": action, "transaksi_id": id})
	e.want(rec, http.StatusOK)
	return decodeAs[struct {
		Token string `json:"approval_token"`
	}](e.t, rec).Token
}

func (e *env) statusOf(id int64) string {
	e.t.Helper()
	var s string
	if err := e.conn.QueryRow(`SELECT status FROM transaksi WHERE id = ?`, id).Scan(&s); err != nil {
		e.t.Fatal(err)
	}
	return s
}

func reversePath(id int64, action string) string { return "/api/sales/" + id64(id) + "/" + action }

func TestVoidDenganPersetujuanSupervisor(t *testing.T) {
	e := newEnv(t)
	sh := e.openShift("kasir", e.reg)
	sl := e.sellOne("kasir")
	if e.stock(1, e.kopi) != -2 {
		t.Fatalf("stok sebelum void: %d", e.stock(1, e.kopi))
	}
	tok := e.approval("kasir", "void", sl.ID)

	rec := e.as("kasir", "POST", reversePath(sl.ID, "void"), m{"approval_token": tok, "reason": "  salah input  "})
	e.want(rec, http.StatusOK)
	got := decodeAs[Sale](t, rec)
	if got.Status != StatusVoid || got.ID != sl.ID || got.Total != 30000 || len(got.Items) != 1 {
		t.Fatalf("hasil void: %+v", got)
	}
	if e.statusOf(sl.ID) != StatusVoid {
		t.Error("status tidak tersimpan")
	}
	if e.stock(1, e.kopi) != 0 {
		t.Errorf("stok setelah void %d, diharapkan 0", e.stock(1, e.kopi))
	}
	if n := e.count(`SELECT COUNT(*) FROM mutasi_stok WHERE jenis = 'refund' AND referensi = ? AND jumlah = 2 AND pengguna_id = 3`, sl.Number); n != 1 {
		t.Errorf("mutasi pengembalian stok: %d", n)
	}
	// Jejak audit: pengaju kasir (3), penyetuju kepala toko (2), alasan sudah dirapikan.
	if n := e.count(`SELECT COUNT(*) FROM void_refund WHERE transaksi_id = ? AND jenis = 'void'
		AND diajukan_oleh = 3 AND disetujui_oleh = 2 AND alasan = 'salah input'`, sl.ID); n != 1 {
		t.Errorf("catatan void_refund: %d", n)
	}
	// Kas shift yang diharapkan tidak lagi memuat penjualan yang dibatalkan.
	cur := decodeAs[shift.Shift](t, e.as("kasir", "GET", "/api/shifts/"+id64(sh.ID), nil))
	if cur.ExpectedCash != 100000 {
		t.Errorf("kas diharapkan %d, diharapkan 100000", cur.ExpectedCash)
	}

	// Token sekali pakai, dan transaksi tidak bisa dibatalkan dua kali.
	e.want(e.as("kasir", "POST", reversePath(sl.ID, "void"), m{"approval_token": tok, "reason": "ulang"}), http.StatusConflict)
	if e.stock(1, e.kopi) != 0 || e.count(`SELECT COUNT(*) FROM void_refund`) != 1 {
		t.Fatal("void ganda mengubah data")
	}
}

func TestRefundDenganPersetujuanSupervisor(t *testing.T) {
	e := newEnv(t)
	e.openShift("kasir", e.reg)
	sl := e.sellOne("kasir")
	tok := e.approval("kasir", "refund", sl.ID)

	rec := e.as("kasir", "POST", reversePath(sl.ID, "refund"), m{"approval_token": tok, "reason": "barang rusak"})
	e.want(rec, http.StatusOK)
	if got := decodeAs[Sale](t, rec); got.Status != StatusRefund {
		t.Fatalf("status %q", got.Status)
	}
	if e.stock(1, e.kopi) != 0 {
		t.Errorf("stok setelah refund %d", e.stock(1, e.kopi))
	}
	if e.count(`SELECT COUNT(*) FROM void_refund WHERE jenis = 'refund' AND disetujui_oleh = 2`) != 1 {
		t.Error("catatan refund tidak ada")
	}
}

func TestReverseButuhPersetujuanYangCocok(t *testing.T) {
	e := newEnv(t)
	e.openShift("kasir", e.reg)
	sl := e.sellOne("kasir")
	other := e.sellOne("kasir")
	path := reversePath(sl.ID, "void")
	unchanged := func(why string) {
		t.Helper()
		if e.statusOf(sl.ID) != StatusCompleted || e.stock(1, e.kopi) != -4 || e.count(`SELECT COUNT(*) FROM void_refund`) != 0 {
			t.Fatalf("%s: data berubah", why)
		}
	}

	e.want(e.as("kasir", "POST", path, m{"reason": "x"}), http.StatusBadRequest)                            // tanpa token
	e.want(e.as("kasir", "POST", path, m{"approval_token": "ngawur", "reason": "x"}), http.StatusForbidden) // token palsu
	unchanged("token palsu")

	// Token untuk aksi lain, transaksi lain, atau kasir lain ditolak.
	refundTok := e.approval("kasir", "refund", sl.ID)
	e.want(e.as("kasir", "POST", path, m{"approval_token": refundTok, "reason": "x"}), http.StatusForbidden)
	otherTok := e.approval("kasir", "void", other.ID)
	e.want(e.as("kasir", "POST", path, m{"approval_token": otherTok, "reason": "x"}), http.StatusForbidden)
	e.openShift("kasir2", e.reg2)
	tok := e.approval("kasir", "void", sl.ID)
	e.want(e.as("kasir2", "POST", path, m{"approval_token": tok, "reason": "x"}), http.StatusForbidden)
	unchanged("token tidak cocok")

	// Alasan wajib dan dibatasi 500 karakter; token tidak terbuang oleh input yang ditolak.
	e.want(e.as("kasir", "POST", path, m{"approval_token": tok, "reason": "   "}), http.StatusBadRequest)
	long := make([]byte, 501)
	for i := range long {
		long[i] = 'a'
	}
	e.want(e.as("kasir", "POST", path, m{"approval_token": tok, "reason": string(long)}), http.StatusBadRequest)
	e.want(e.as("kasir", "POST", path, "{}"), http.StatusBadRequest)
	e.want(e.as("kasir", "POST", path, m{"approval_token": tok, "reason": "x", "extra": 1}), http.StatusBadRequest)
	unchanged("input ditolak")
	e.want(e.as("kasir", "POST", path, m{"approval_token": tok, "reason": "salah scan"}), http.StatusOK)
}

func TestReverseHanyaTransaksiSendiriDiShiftTerbuka(t *testing.T) {
	e := newEnv(t)
	sh := e.openShift("kasir", e.reg)
	e.openShift("kasir2", e.reg2)
	sl := e.sellOne("kasir")

	// Kasir lain di cabang yang sama boleh meminta token, tetapi tidak boleh membatalkan transaksi ini
	// dan tokennya tidak terpakai.
	tok2 := e.approval("kasir2", "void", sl.ID)
	e.want(e.as("kasir2", "POST", reversePath(sl.ID, "void"), m{"approval_token": tok2, "reason": "x"}), http.StatusForbidden)
	if e.count(`SELECT COUNT(*) FROM approval_terpakai`) != 0 {
		t.Error("token terpakai walau transaksi milik kasir lain")
	}

	// Setelah shift ditutup, transaksinya tidak bisa lagi dibatalkan (kas shift sudah final).
	tok := e.approval("kasir", "void", sl.ID)
	e.want(e.as("kasir", "POST", "/api/shifts/"+id64(sh.ID)+"/close", m{"closing_cash": 130000}), http.StatusOK)
	e.want(e.as("kasir", "POST", reversePath(sl.ID, "void"), m{"approval_token": tok, "reason": "x"}), http.StatusConflict)
	if e.statusOf(sl.ID) != StatusCompleted || e.stock(1, e.kopi) != -2 || e.count(`SELECT COUNT(*) FROM approval_terpakai`) != 0 {
		t.Fatal("transaksi di shift tertutup berubah")
	}

	e.want(e.as("kasir", "POST", reversePath(99999, "void"), m{"approval_token": tok, "reason": "x"}), http.StatusNotFound)
	e.want(e.as("kasir", "POST", "/api/sales/abc/void", m{"approval_token": tok, "reason": "x"}), http.StatusBadRequest)
}

func TestReverseTransaksiDitahanDitolak(t *testing.T) {
	e := newEnv(t)
	e.openShift("kasir", e.reg)
	rec := e.as("kasir", "POST", "/api/sales/hold", m{"items": items(e.kopi, 1)})
	e.want(rec, http.StatusCreated)
	held := decodeAs[Sale](t, rec)
	e.want(e.as("kasir", "POST", reversePath(held.ID, "void"), m{"approval_token": "x", "reason": "x"}), http.StatusConflict)
	e.want(e.as("kasir", "POST", reversePath(held.ID, "refund"), m{"approval_token": "x", "reason": "x"}), http.StatusConflict)
	if e.statusOf(held.ID) != StatusHeld {
		t.Fatal("transaksi ditahan berubah")
	}
}

func TestReverseHakAkses(t *testing.T) {
	e := newEnv(t)
	e.openShift("kasir", e.reg)
	sl := e.sellOne("kasir")
	for _, action := range []string{"void", "refund"} {
		path := reversePath(sl.ID, action)
		if rec := e.do("POST", path, "", "{}"); rec.Code != http.StatusUnauthorized {
			t.Errorf("%s tanpa token: %d", action, rec.Code)
		}
		// Kepala Toko dan Owner menyetujui lewat token, bukan memanggil endpoint ini sendiri.
		for _, u := range []string{"kepala", "owner"} {
			if rec := e.as(u, "POST", path, m{"approval_token": "x", "reason": "x"}); rec.Code != http.StatusForbidden {
				t.Errorf("%s oleh %s: %d, diharapkan 403", action, u, rec.Code)
			}
		}
	}
	if e.statusOf(sl.ID) != StatusCompleted {
		t.Fatal("transaksi berubah")
	}
}
