package product

import (
	"encoding/json"
	"net/http"
	"testing"
)

// priceLogs mengembalikan rincian log harga.ubah (urut id) beserta nama pengguna pelakunya.
func (e *env) priceLogs() (details []map[string]any, users []string) {
	e.t.Helper()
	rows, err := e.conn.Query(`SELECT u.username, l.rincian FROM log_aktivitas l JOIN pengguna u ON u.id = l.pengguna_id
		WHERE l.aksi = 'harga.ubah' AND l.entitas = 'produk' AND l.cabang_id IS NULL ORDER BY l.id`)
	if err != nil {
		e.t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var user, raw string
		if err := rows.Scan(&user, &raw); err != nil {
			e.t.Fatal(err)
		}
		var d map[string]any
		if err := json.Unmarshal([]byte(raw), &d); err != nil {
			e.t.Fatal(err)
		}
		details, users = append(details, d), append(users, user)
	}
	return details, users
}

func (e *env) logCount() int {
	e.t.Helper()
	var n int
	if err := e.conn.QueryRow(`SELECT COUNT(*) FROM log_aktivitas`).Scan(&n); err != nil {
		e.t.Fatal(err)
	}
	return n
}

func TestPerubahanHargaDicatat(t *testing.T) {
	e := newEnv(t)
	p := e.newProduct(map[string]any{"sku": "A1", "barcode": "111", "name": "Satu", "purchase_price": 100, "selling_price": 200})
	path := "/api/products/" + id(p.ID)

	// Ubah non-harga, atau kirim harga yang sama, bukan perubahan harga: tidak dicatat.
	e.want(e.as("owner", "PATCH", path, map[string]any{"name": "Satu Baru"}), http.StatusOK)
	e.want(e.as("owner", "PATCH", path, map[string]any{"selling_price": 200, "purchase_price": 100}), http.StatusOK)
	if n := e.logCount(); n != 0 {
		t.Fatalf("perubahan tanpa harga baru mencatat %d log", n)
	}

	e.want(e.as("owner", "PATCH", path, map[string]any{"selling_price": 250}), http.StatusOK)
	e.want(e.as("owner", "PATCH", path, map[string]any{"purchase_price": 0, "selling_price": 300, "name": "Satu Lagi"}), http.StatusOK)
	details, users := e.priceLogs()
	if len(details) != 2 || users[0] != "owner" || users[1] != "owner" {
		t.Fatalf("log harga: %v oleh %v", details, users)
	}
	first := details[0]
	sell := first["harga_jual"].(map[string]any)
	if first["sumber"] != "master" || sell["lama"] != float64(200) || sell["baru"] != float64(250) {
		t.Fatalf("log pertama: %v", first)
	}
	if _, ok := first["harga_beli"]; ok {
		t.Fatalf("harga beli tidak berubah, tidak boleh ada di log: %v", first)
	}
	second := details[1]
	buy, sell := second["harga_beli"].(map[string]any), second["harga_jual"].(map[string]any)
	if buy["lama"] != float64(100) || buy["baru"] != float64(0) || sell["lama"] != float64(250) || sell["baru"] != float64(300) {
		t.Fatalf("log kedua: %v", second)
	}
}

func TestPerubahanHargaGagalTidakMencatatLog(t *testing.T) {
	e := newEnv(t)
	p := e.newProduct(map[string]any{"sku": "A1", "barcode": "111", "name": "Satu", "purchase_price": 100, "selling_price": 200})
	e.newProduct(map[string]any{"sku": "A2", "barcode": "222", "name": "Dua"})

	// Barcode bentrok menggagalkan seluruh patch, termasuk harga dan lognya.
	e.want(e.as("owner", "PATCH", "/api/products/"+id(p.ID), map[string]any{"barcode": "222", "selling_price": 999}), http.StatusConflict)
	e.want(e.as("owner", "PATCH", "/api/products/9999", map[string]any{"selling_price": 999}), http.StatusNotFound)
	e.want(e.as("owner", "PATCH", "/api/products/"+id(p.ID), map[string]any{"selling_price": -1}), http.StatusBadRequest)
	if n := e.logCount(); n != 0 {
		t.Fatalf("patch yang gagal meninggalkan %d log", n)
	}
	got := decodeAs[view](t, e.as("owner", "GET", "/api/products/"+id(p.ID), nil))
	if got.SellingPrice != 200 {
		t.Fatalf("harga jual berubah padahal patch gagal: %d", got.SellingPrice)
	}
}
