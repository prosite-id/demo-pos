package db

import (
	"database/sql"
	"testing"
)

func bukaTest(t *testing.T) *sql.DB {
	t.Helper()
	conn, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	if err := Migrate(conn); err != nil {
		t.Fatal(err)
	}
	return conn
}

func mustExec(t *testing.T, conn *sql.DB, q string, args ...any) {
	t.Helper()
	if _, err := conn.Exec(q, args...); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
}

func TestMigrateIdempoten(t *testing.T) {
	conn := bukaTest(t)
	if err := Migrate(conn); err != nil {
		t.Fatalf("migrasi kedua gagal: %v", err)
	}
	var n int
	if err := conn.QueryRow(`SELECT COUNT(*) FROM schema_migrations`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("schema_migrations berisi %d baris, diharapkan 1", n)
	}
}

func TestTabelUtamaAda(t *testing.T) {
	conn := bukaTest(t)
	for _, tbl := range []string{
		"cabang", "pengguna", "produk", "stok", "mutasi_stok", "supplier", "pembelian",
		"pembelian_item", "shift", "transaksi", "transaksi_item", "pembayaran",
		"void_refund", "stok_opname", "transfer_stok", "promo",
	} {
		var n int
		if err := conn.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name=?`, tbl).Scan(&n); err != nil || n != 1 {
			t.Errorf("tabel %s tidak ada (err=%v)", tbl, err)
		}
	}
}

func TestStokPerCabang(t *testing.T) {
	conn := bukaTest(t)
	mustExec(t, conn, `INSERT INTO cabang (id, kode, nama) VALUES (1, 'UTM', 'Toko Utama'), (2, 'CB2', 'Cabang 2')`)
	mustExec(t, conn, `INSERT INTO produk (id, sku, nama) VALUES (1, 'SKU1', 'Kopi')`)
	mustExec(t, conn, `INSERT INTO stok (cabang_id, produk_id, jumlah, stok_minimum) VALUES (1, 1, 10, 5), (2, 1, 3, 5)`)
	if _, err := conn.Exec(`INSERT INTO stok (cabang_id, produk_id) VALUES (1, 1)`); err == nil {
		t.Fatal("stok ganda untuk cabang+produk yang sama seharusnya ditolak")
	}
	var menipis int
	if err := conn.QueryRow(`SELECT COUNT(*) FROM stok WHERE jumlah < stok_minimum`).Scan(&menipis); err != nil {
		t.Fatal(err)
	}
	if menipis != 1 {
		t.Fatalf("stok menipis = %d, diharapkan 1", menipis)
	}
}

func TestForeignKeyAktif(t *testing.T) {
	conn := bukaTest(t)
	if _, err := conn.Exec(`INSERT INTO stok (cabang_id, produk_id) VALUES (99, 99)`); err == nil {
		t.Fatal("foreign key seharusnya ditolak")
	}
}

func TestBatasPeranDanPembayaran(t *testing.T) {
	conn := bukaTest(t)
	mustExec(t, conn, `INSERT INTO cabang (id, kode, nama) VALUES (1, 'UTM', 'Toko Utama')`)
	mustExec(t, conn, `INSERT INTO pengguna (nama, username, sandi_hash, peran) VALUES ('Owner', 'owner', 'x', 'owner')`)

	if _, err := conn.Exec(`INSERT INTO pengguna (nama, username, sandi_hash, peran) VALUES ('K', 'k', 'x', 'kasir')`); err == nil {
		t.Error("kasir tanpa cabang seharusnya ditolak")
	}
	if _, err := conn.Exec(`INSERT INTO pengguna (cabang_id, nama, username, sandi_hash, peran) VALUES (1, 'X', 'x', 'x', 'admin')`); err == nil {
		t.Error("peran tidak dikenal seharusnya ditolak")
	}

	mustExec(t, conn, `INSERT INTO pengguna (id, cabang_id, nama, username, sandi_hash, peran) VALUES (10, 1, 'Kasir', 'kasir', 'x', 'kasir')`)
	mustExec(t, conn, `INSERT INTO shift (id, cabang_id, kasir_id) VALUES (1, 1, 10)`)
	if _, err := conn.Exec(`INSERT INTO shift (cabang_id, kasir_id) VALUES (1, 10)`); err == nil {
		t.Error("shift terbuka kedua untuk kasir yang sama seharusnya ditolak")
	}
	mustExec(t, conn, `INSERT INTO transaksi (id, nomor, cabang_id, shift_id, kasir_id) VALUES (1, 'T1', 1, 1, 10)`)
	mustExec(t, conn, `INSERT INTO pembayaran (transaksi_id, metode, nominal, referensi) VALUES (1, 'qris', 1000, 'REF1')`)
	if _, err := conn.Exec(`INSERT INTO pembayaran (transaksi_id, metode, nominal) VALUES (1, 'kartu', 1000)`); err == nil {
		t.Error("metode pembayaran di luar tunai/qris/transfer seharusnya ditolak")
	}
}

func TestTransferHarusAntarCabangBerbeda(t *testing.T) {
	conn := bukaTest(t)
	mustExec(t, conn, `INSERT INTO cabang (id, kode, nama) VALUES (1, 'UTM', 'Toko Utama')`)
	mustExec(t, conn, `INSERT INTO produk (id, sku, nama) VALUES (1, 'SKU1', 'Kopi')`)
	if _, err := conn.Exec(`INSERT INTO transfer_stok (dari_cabang_id, ke_cabang_id, produk_id, jumlah) VALUES (1, 1, 1, 1)`); err == nil {
		t.Fatal("transfer ke cabang yang sama seharusnya ditolak")
	}
}
