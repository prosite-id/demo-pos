package sale

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"testing"
)

type reverseLog struct {
	Action, User, Entity string
	Branch               sql.NullInt64
	EntityID             int64
	Detail               map[string]any
}

func (e *env) reverseLogs() []reverseLog {
	e.t.Helper()
	rows, err := e.conn.Query(`SELECT l.aksi, l.cabang_id, u.username, l.entitas, l.entitas_id, l.rincian
		FROM log_aktivitas l JOIN pengguna u ON u.id = l.pengguna_id ORDER BY l.id`)
	if err != nil {
		e.t.Fatal(err)
	}
	defer rows.Close()
	var out []reverseLog
	for rows.Next() {
		var l reverseLog
		var raw string
		if err := rows.Scan(&l.Action, &l.Branch, &l.User, &l.Entity, &l.EntityID, &raw); err != nil {
			e.t.Fatal(err)
		}
		if err := json.Unmarshal([]byte(raw), &l.Detail); err != nil {
			e.t.Fatal(err)
		}
		out = append(out, l)
	}
	return out
}

func TestVoidDanRefundDicatatDiLogAktivitas(t *testing.T) {
	e := newEnv(t)
	e.openShift("kasir", e.reg)
	voided, refunded := e.sellOne("kasir"), e.sellOne("kasir")

	// Permintaan yang ditolak (alasan kosong) tidak meninggalkan log.
	tok := e.approval("kasir", "void", voided.ID)
	e.want(e.as("kasir", "POST", reversePath(voided.ID, "void"), m{"approval_token": tok, "reason": " "}), http.StatusBadRequest)
	if got := e.reverseLogs(); len(got) != 0 {
		t.Fatalf("permintaan ditolak mencatat log: %+v", got)
	}

	e.want(e.as("kasir", "POST", reversePath(voided.ID, "void"), m{"approval_token": tok, "reason": "  salah input "}), http.StatusOK)
	tok = e.approval("kasir", "refund", refunded.ID)
	e.want(e.as("kasir", "POST", reversePath(refunded.ID, "refund"), m{"approval_token": tok, "reason": "barang rusak"}), http.StatusOK)

	got := e.reverseLogs()
	if len(got) != 2 {
		t.Fatalf("log: %+v", got)
	}
	for i, want := range []struct {
		action, reason string
		sale           Sale
	}{{"transaksi.void", "salah input", voided}, {"transaksi.refund", "barang rusak", refunded}} {
		l := got[i]
		// Pelaku = kasir pengaju; penyetuju (kepala toko, id 2) ada di rincian.
		if l.Action != want.action || l.User != "kasir" || l.Branch.Int64 != 1 || l.Entity != "transaksi" || l.EntityID != want.sale.ID ||
			l.Detail["nomor"] != want.sale.Number || l.Detail["alasan"] != want.reason ||
			l.Detail["disetujui_oleh"] != float64(2) || l.Detail["total"] != float64(30000) {
			t.Fatalf("log %d: %+v", i, l)
		}
	}

	// Pembatalan ganda ditolak dan tidak menambah log.
	e.want(e.as("kasir", "POST", reversePath(voided.ID, "void"), m{"approval_token": tok, "reason": "ulang"}), http.StatusConflict)
	if n := len(e.reverseLogs()); n != 2 {
		t.Fatalf("log setelah pembatalan ganda: %d", n)
	}
}
