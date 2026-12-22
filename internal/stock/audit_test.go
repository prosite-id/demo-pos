package stock

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"testing"
)

type logRow struct {
	Branch   sql.NullInt64
	User     string
	Entity   string
	EntityID int64
	Detail   map[string]any
}

// logs mengembalikan seluruh baris log_aktivitas beraksi aksi (urut id) beserta nama pengguna pelakunya.
func (e *env) logs(aksi string) []logRow {
	e.t.Helper()
	rows, err := e.conn.Query(`SELECT l.cabang_id, u.username, l.entitas, l.entitas_id, l.rincian
		FROM log_aktivitas l JOIN pengguna u ON u.id = l.pengguna_id WHERE l.aksi = ? ORDER BY l.id`, aksi)
	if err != nil {
		e.t.Fatal(err)
	}
	defer rows.Close()
	var out []logRow
	for rows.Next() {
		var r logRow
		var detail string
		if err := rows.Scan(&r.Branch, &r.User, &r.Entity, &r.EntityID, &detail); err != nil {
			e.t.Fatal(err)
		}
		if err := json.Unmarshal([]byte(detail), &r.Detail); err != nil {
			e.t.Fatalf("rincian bukan JSON: %v: %s", err, detail)
		}
		out = append(out, r)
	}
	return out
}

func TestPenerimaanDanPerubahanHargaBeliDicatat(t *testing.T) {
	e := newEnv(t)
	rec := e.as("kepala", "POST", "/api/stock/receipts", m{"reference": "SJ-1", "supplier_id": e.sup, "items": []m{
		{"product_id": e.kopi, "quantity": 10, "unit_cost": 9500}, // harga beli naik dari 9000
		{"product_id": e.teh, "quantity": 5, "unit_cost": 2000},   // harga beli tetap
	}})
	e.want(rec, http.StatusCreated)
	rc := decodeAs[Receipt](t, rec)

	got := e.logs("stok.penerimaan")
	if len(got) != 1 {
		t.Fatalf("log penerimaan: %d baris", len(got))
	}
	l := got[0]
	if l.User != "kepala" || l.Branch.Int64 != 1 || l.Entity != "penerimaan" || l.EntityID != rc.ID ||
		l.Detail["nomor"] != rc.Number || l.Detail["reference"] != "SJ-1" || len(l.Detail["items"].([]any)) != 2 {
		t.Fatalf("log penerimaan: %+v", l)
	}
	if it := l.Detail["items"].([]any)[0].(map[string]any); it["product_id"] != float64(e.kopi) || it["unit_cost"] != float64(9500) || it["previous_cost"] != float64(9000) {
		t.Fatalf("item log: %+v", it)
	}

	// Hanya kopi yang harganya berubah, jadi hanya satu entri harga.ubah.
	price := e.logs("harga.ubah")
	if len(price) != 1 {
		t.Fatalf("log harga: %d baris", len(price))
	}
	p := price[0]
	buy := p.Detail["harga_beli"].(map[string]any)
	if p.User != "kepala" || p.Entity != "produk" || p.EntityID != e.kopi || p.Detail["sumber"] != "penerimaan" ||
		p.Detail["nomor"] != rc.Number || buy["lama"] != float64(9000) || buy["baru"] != float64(9500) {
		t.Fatalf("log harga: %+v", p)
	}
	if _, ok := p.Detail["harga_jual"]; ok {
		t.Fatalf("harga jual tidak berubah, tidak boleh ada di log: %+v", p.Detail)
	}
}

func TestPenerimaanGagalTidakMencatatLog(t *testing.T) {
	e := newEnv(t)
	e.want(e.as("kepala", "POST", "/api/stock/receipts", m{"items": []m{
		{"product_id": e.kopi, "quantity": 10, "unit_cost": 9500},
		{"product_id": e.off, "quantity": 1, "unit_cost": 1},
	}}), http.StatusUnprocessableEntity)
	if n := e.count(`SELECT COUNT(*) FROM log_aktivitas`); n != 0 {
		t.Fatalf("penerimaan yang dibatalkan meninggalkan %d log", n)
	}
	if e.cost(e.kopi) != 9000 {
		t.Fatal("harga beli berubah padahal penerimaan dibatalkan")
	}
}

func TestOpnameDicatat(t *testing.T) {
	e := newEnv(t)
	e.insert(`INSERT INTO stok (cabang_id, produk_id, jumlah) VALUES (1, ?, 10)`, e.kopi)
	e.want(e.as("kepala", "POST", "/api/stock/opnames", m{"items": []m{
		{"product_id": e.kopi, "physical_quantity": 4},
		{"product_id": e.teh, "physical_quantity": 0}, // cocok dengan sistem (0): tetap tercatat sebagai opname
	}}), http.StatusCreated)

	got := e.logs("stok.opname")
	if len(got) != 2 {
		t.Fatalf("log opname: %d baris", len(got))
	}
	l := got[0]
	if l.User != "kepala" || l.Branch.Int64 != 1 || l.Entity != "stok_opname" || l.Detail["product_id"] != float64(e.kopi) ||
		l.Detail["jumlah_sistem"] != float64(10) || l.Detail["jumlah_fisik"] != float64(4) || l.Detail["selisih"] != float64(-6) {
		t.Fatalf("log opname kopi: %+v", l)
	}
	if got[1].Detail["selisih"] != float64(0) {
		t.Fatalf("log opname teh: %+v", got[1])
	}
}

func TestTransferDicatatDanGagalTidakMencatat(t *testing.T) {
	e := newEnv(t)
	e.insert(`INSERT INTO stok (cabang_id, produk_id, jumlah) VALUES (1, ?, 10)`, e.kopi)

	// Stok teh tidak cukup: seluruh transfer dibatalkan, termasuk log.
	e.want(e.as("kepala", "POST", "/api/stock/transfers", transferBody(2, tline(e.kopi, 4), tline(e.teh, 5))), http.StatusConflict)
	if n := e.count(`SELECT COUNT(*) FROM log_aktivitas`); n != 0 {
		t.Fatalf("transfer yang dibatalkan meninggalkan %d log", n)
	}

	rec := e.as("kepala", "POST", "/api/stock/transfers", transferBody(2, tline(e.kopi, 4)))
	e.want(rec, http.StatusCreated)
	tr := decodeAs[Transfer](t, rec)
	got := e.logs("stok.transfer")
	if len(got) != 1 {
		t.Fatalf("log transfer: %d baris", len(got))
	}
	l := got[0]
	items := l.Detail["items"].([]any)
	if l.User != "kepala" || l.Branch.Int64 != 1 || l.Entity != "transfer_cabang" || l.EntityID != tr.ID || l.Detail["nomor"] != tr.Number ||
		l.Detail["dari_cabang_id"] != float64(1) || l.Detail["ke_cabang_id"] != float64(2) || len(items) != 1 ||
		items[0].(map[string]any)["quantity"] != float64(4) {
		t.Fatalf("log transfer: %+v", l)
	}
}
