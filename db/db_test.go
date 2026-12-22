package db

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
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
	if n != 9 {
		t.Fatalf("schema_migrations berisi %d baris, diharapkan 9", n)
	}
}

func TestLogAktivitasHanyaBertambah(t *testing.T) {
	conn := bukaTest(t)
	siapkanDuaCabang(t, conn)
	mustExec(t, conn, `INSERT INTO log_aktivitas (id, aksi, cabang_id, pengguna_id, entitas, entitas_id, rincian)
		VALUES (1, 'stok.opname', 1, 11, 'stok_opname', 1, '{"selisih":-2}')`)
	mustExec(t, conn, `INSERT INTO log_aktivitas (aksi, pengguna_id, entitas, entitas_id) VALUES ('harga.ubah', 30, 'produk', 1)`)

	tolak(t, conn, "ubah log", `UPDATE log_aktivitas SET aksi = 'stok.transfer' WHERE id = 1`)
	tolak(t, conn, "hapus log", `DELETE FROM log_aktivitas WHERE id = 1`)
	tolak(t, conn, "rincian bukan JSON", `INSERT INTO log_aktivitas (aksi, pengguna_id, entitas, entitas_id, rincian) VALUES ('a', 30, 'produk', 1, 'bukan json')`)
	tolak(t, conn, "pengguna tidak ada", `INSERT INTO log_aktivitas (aksi, pengguna_id, entitas, entitas_id) VALUES ('a', 99, 'produk', 1)`)
	var n int
	if err := conn.QueryRow(`SELECT COUNT(*) FROM log_aktivitas`).Scan(&n); err != nil || n != 2 {
		t.Fatalf("log harus tetap 2 baris: n=%d err=%v", n, err)
	}
}

func TestTabelUtamaAda(t *testing.T) {
	conn := bukaTest(t)
	for _, tbl := range []string{
		"cabang", "pengguna", "produk", "stok", "mutasi_stok", "supplier", "pembelian",
		"pembelian_item", "shift", "transaksi", "transaksi_item", "pembayaran",
		"void_refund", "stok_opname", "transfer_stok", "promo",
		"mesin_kasir", "penerimaan", "penerimaan_item", "transfer_cabang",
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

// siapkanDuaCabang mengisi cabang 1 (kasir 10, kepala toko 11, shift 1) dan cabang 2 (kasir 20, kepala toko 21), plus owner 30.
func siapkanDuaCabang(t *testing.T, conn *sql.DB) {
	t.Helper()
	mustExec(t, conn, `INSERT INTO cabang (id, kode, nama) VALUES (1, 'UTM', 'Toko Utama'), (2, 'CB2', 'Cabang 2')`)
	mustExec(t, conn, `INSERT INTO pengguna (id, cabang_id, nama, username, sandi_hash, peran) VALUES
		(10, 1, 'Kasir 1', 'k1', 'x', 'kasir'), (11, 1, 'KT 1', 'kt1', 'x', 'kepala_toko'),
		(20, 2, 'Kasir 2', 'k2', 'x', 'kasir'), (21, 2, 'KT 2', 'kt2', 'x', 'kepala_toko')`)
	mustExec(t, conn, `INSERT INTO pengguna (id, nama, username, sandi_hash, peran) VALUES (30, 'Owner', 'owner', 'x', 'owner')`)
	mustExec(t, conn, `INSERT INTO produk (id, sku, nama) VALUES (1, 'SKU1', 'Kopi')`)
	mustExec(t, conn, `INSERT INTO supplier (id, nama) VALUES (1, 'Sup')`)
	mustExec(t, conn, `INSERT INTO shift (id, cabang_id, kasir_id) VALUES (1, 1, 10)`)
}

func tolak(t *testing.T, conn *sql.DB, pesan, q string, args ...any) {
	t.Helper()
	if _, err := conn.Exec(q, args...); err == nil {
		t.Errorf("seharusnya ditolak: %s", pesan)
	}
}

func TestIntegritasLintasCabang(t *testing.T) {
	conn := bukaTest(t)
	siapkanDuaCabang(t, conn)

	tolak(t, conn, "shift cabang 2 untuk kasir cabang 1", `INSERT INTO shift (cabang_id, kasir_id) VALUES (2, 10)`)
	tolak(t, conn, "transaksi cabang 2 memakai shift cabang 1",
		`INSERT INTO transaksi (nomor, cabang_id, shift_id, kasir_id) VALUES ('T1', 2, 1, 20)`)
	tolak(t, conn, "transaksi cabang 1 dengan kasir cabang 2",
		`INSERT INTO transaksi (nomor, cabang_id, shift_id, kasir_id) VALUES ('T2', 1, 1, 20)`)
	mustExec(t, conn, `INSERT INTO transaksi (nomor, cabang_id, shift_id, kasir_id) VALUES ('T3', 1, 1, 10)`)

	tolak(t, conn, "pembelian cabang 2 oleh pengguna cabang 1",
		`INSERT INTO pembelian (nomor, cabang_id, supplier_id, dibuat_oleh) VALUES ('P1', 2, 1, 11)`)
	mustExec(t, conn, `INSERT INTO pembelian (nomor, cabang_id, supplier_id, dibuat_oleh) VALUES ('P2', 2, 1, 21)`)
	mustExec(t, conn, `INSERT INTO pembelian (nomor, cabang_id, supplier_id, dibuat_oleh) VALUES ('P3', 2, 1, 30)`) // owner boleh
	tolak(t, conn, "ubah pembelian ke pengguna cabang lain", `UPDATE pembelian SET dibuat_oleh = 11 WHERE nomor = 'P2'`)

	tolak(t, conn, "opname cabang 2 oleh pengguna cabang 1",
		`INSERT INTO stok_opname (cabang_id, produk_id, jumlah_sistem, jumlah_fisik, pengguna_id) VALUES (2, 1, 5, 5, 11)`)
	mustExec(t, conn, `INSERT INTO stok_opname (cabang_id, produk_id, jumlah_sistem, jumlah_fisik, pengguna_id) VALUES (2, 1, 5, 5, 21)`)

	tolak(t, conn, "mutasi cabang 2 oleh pengguna cabang 1",
		`INSERT INTO mutasi_stok (cabang_id, produk_id, jenis, jumlah, pengguna_id) VALUES (2, 1, 'opname', 1, 11)`)
	mustExec(t, conn, `INSERT INTO mutasi_stok (cabang_id, produk_id, jenis, jumlah, pengguna_id) VALUES (2, 1, 'opname', 1, 21)`)
	tolak(t, conn, "ubah mutasi ke pengguna cabang lain", `UPDATE mutasi_stok SET pengguna_id = 11`)
}

func TestVoidRefundPeranDanCabang(t *testing.T) {
	conn := bukaTest(t)
	siapkanDuaCabang(t, conn)
	mustExec(t, conn, `INSERT INTO transaksi (id, nomor, cabang_id, shift_id, kasir_id) VALUES (1, 'T1', 1, 1, 10)`)

	tolak(t, conn, "pengaju = penyetuju",
		`INSERT INTO void_refund (transaksi_id, jenis, diajukan_oleh, disetujui_oleh) VALUES (1, 'void', 11, 11)`)
	tolak(t, conn, "penyetuju kasir",
		`INSERT INTO void_refund (transaksi_id, jenis, diajukan_oleh, disetujui_oleh) VALUES (1, 'void', 10, 10)`)
	tolak(t, conn, "penyetuju kepala toko cabang lain",
		`INSERT INTO void_refund (transaksi_id, jenis, diajukan_oleh, disetujui_oleh) VALUES (1, 'void', 10, 21)`)
	tolak(t, conn, "pengaju dari cabang lain",
		`INSERT INTO void_refund (transaksi_id, jenis, diajukan_oleh) VALUES (1, 'void', 20)`)

	mustExec(t, conn, `INSERT INTO void_refund (id, transaksi_id, jenis, diajukan_oleh) VALUES (1, 1, 'void', 10)`)
	tolak(t, conn, "setujui oleh kepala toko cabang lain", `UPDATE void_refund SET disetujui_oleh = 21 WHERE id = 1`)
	mustExec(t, conn, `UPDATE void_refund SET disetujui_oleh = 11 WHERE id = 1`)
}

func TestBatasData(t *testing.T) {
	conn := bukaTest(t)
	siapkanDuaCabang(t, conn)

	tolak(t, conn, "total != subtotal - diskon",
		`INSERT INTO transaksi (nomor, cabang_id, shift_id, kasir_id, subtotal, diskon, total) VALUES ('A', 1, 1, 10, 1000, 100, 1000)`)
	mustExec(t, conn, `INSERT INTO transaksi (nomor, cabang_id, shift_id, kasir_id, subtotal, diskon, total) VALUES ('B', 1, 1, 10, 1000, 100, 900)`)

	tolak(t, conn, "promo selesai sebelum mulai",
		`INSERT INTO promo (nama, jenis, nilai, mulai, selesai) VALUES ('P', 'nominal', 100, '2026-02-01', '2026-01-01')`)
	tolak(t, conn, "promo persen > 100",
		`INSERT INTO promo (nama, jenis, nilai, mulai, selesai) VALUES ('P', 'persen', 101, '2026-01-01', '2026-02-01')`)
	mustExec(t, conn, `INSERT INTO promo (nama, jenis, nilai, mulai, selesai) VALUES ('P', 'persen', 100, '2026-01-01', '2026-01-01')`)

	tolak(t, conn, "nama produk terlalu panjang", `INSERT INTO produk (sku, nama) VALUES ('X', ?)`, strings.Repeat("a", 201))
	tolak(t, conn, "referensi pembayaran terlalu panjang",
		`INSERT INTO pembayaran (transaksi_id, metode, nominal, referensi) VALUES (1, 'qris', 100, ?)`, strings.Repeat("r", 101))

	// stok.jumlah sengaja boleh negatif (lihat komentar di migrasi).
	mustExec(t, conn, `INSERT INTO stok (cabang_id, produk_id, jumlah) VALUES (1, 1, -2)`)
}

func TestDataKeuanganTidakBisaDihapus(t *testing.T) {
	conn := bukaTest(t)
	siapkanDuaCabang(t, conn)
	mustExec(t, conn, `INSERT INTO transaksi (id, nomor, cabang_id, shift_id, kasir_id, subtotal, total) VALUES (1, 'T1', 1, 1, 10, 100, 100)`)
	mustExec(t, conn, `INSERT INTO transaksi_item (transaksi_id, produk_id, jumlah, harga_jual, harga_beli) VALUES (1, 1, 1, 100, 60)`)
	mustExec(t, conn, `INSERT INTO pembayaran (transaksi_id, metode, nominal) VALUES (1, 'tunai', 100)`)

	tolak(t, conn, "hapus transaksi yang punya item dan pembayaran", `DELETE FROM transaksi WHERE id = 1`)
	var n int
	if err := conn.QueryRow(`SELECT COUNT(*) FROM pembayaran`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("pembayaran harus tetap ada: n=%d err=%v", n, err)
	}
}

func TestPragmaBerlakuDiSetiapKoneksiBerkas(t *testing.T) {
	conn, err := Open(filepath.Join(t.TempDir(), "pos.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if err := Migrate(conn); err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	// Dua koneksi dipegang bersamaan sehingga pool pasti membuka koneksi baru.
	var koneksi []*sql.Conn
	for i := 0; i < 3; i++ {
		c, err := conn.Conn(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		koneksi = append(koneksi, c)
	}
	for i, c := range koneksi {
		var fk, busy int
		var mode string
		if err := c.QueryRowContext(ctx, `PRAGMA foreign_keys`).Scan(&fk); err != nil || fk != 1 {
			t.Errorf("koneksi %d: foreign_keys=%d err=%v", i, fk, err)
		}
		if err := c.QueryRowContext(ctx, `PRAGMA busy_timeout`).Scan(&busy); err != nil || busy != 5000 {
			t.Errorf("koneksi %d: busy_timeout=%d err=%v", i, busy, err)
		}
		if err := c.QueryRowContext(ctx, `PRAGMA journal_mode`).Scan(&mode); err != nil || mode != "wal" {
			t.Errorf("koneksi %d: journal_mode=%q err=%v", i, mode, err)
		}
		if _, err := c.ExecContext(ctx, `INSERT INTO stok (cabang_id, produk_id) VALUES (99, 99)`); err == nil {
			t.Errorf("koneksi %d: foreign key seharusnya ditolak", i)
		}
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
