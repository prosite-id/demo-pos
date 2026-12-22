package db

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func bukaBerkasTest(t *testing.T) (*sql.DB, string) {
	t.Helper()
	conn, err := Open(filepath.Join(t.TempDir(), "pos.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	if err := Migrate(conn); err != nil {
		t.Fatal(err)
	}
	return conn, filepath.Join(t.TempDir(), "backup")
}

func TestBackupBisaDibukaDanBerisiData(t *testing.T) {
	conn, dir := bukaBerkasTest(t)
	mustExec(t, conn, `INSERT INTO cabang (id, kode, nama) VALUES (1, 'UTM', 'Toko Utama')`)

	waktu := time.Date(2026, 12, 22, 3, 4, 5, 0, time.UTC)
	path, err := Backup(context.Background(), conn, dir, waktu)
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(path) != "pos-20261222T030405Z.db" {
		t.Fatalf("nama backup = %s", filepath.Base(path))
	}
	if st, err := os.Stat(path); err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("izin backup harus 0600: %v %v", st, err)
	}
	if st, err := os.Stat(dir); err != nil || st.Mode().Perm() != 0o700 {
		t.Fatalf("izin direktori backup harus 0700: %v %v", st, err)
	}
	if sisa, _ := filepath.Glob(filepath.Join(dir, "*.tmp")); len(sisa) != 0 {
		t.Fatalf("berkas sementara tertinggal: %v", sisa)
	}

	// Data yang ditulis setelah backup tidak boleh muncul di salinan.
	mustExec(t, conn, `INSERT INTO cabang (id, kode, nama) VALUES (2, 'CB2', 'Cabang 2')`)

	salinan, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer salinan.Close()
	var n int
	if err := salinan.QueryRow(`SELECT COUNT(*) FROM cabang`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("salinan berisi %d cabang, diharapkan 1 (err=%v)", n, err)
	}
	if err := salinan.QueryRow(`SELECT COUNT(*) FROM schema_migrations`).Scan(&n); err != nil || n != 9 {
		t.Fatalf("salinan harus memuat schema_migrations: n=%d err=%v", n, err)
	}
	// Salinan harus bisa dimigrasi ulang tanpa efek (dipakai saat restore).
	if err := Migrate(salinan); err != nil {
		t.Fatal(err)
	}
}

func TestBackupMenolakNamaYangSudahAda(t *testing.T) {
	conn, dir := bukaBerkasTest(t)
	waktu := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	if _, err := Backup(context.Background(), conn, dir, waktu); err != nil {
		t.Fatal(err)
	}
	if _, err := Backup(context.Background(), conn, dir, waktu); err == nil {
		t.Fatal("backup pada detik yang sama tidak boleh menimpa backup sebelumnya")
	}
}

func TestPangkasBackupHanyaMenyentuhBerkasBackup(t *testing.T) {
	dir := t.TempDir()
	for _, n := range []string{
		"pos-20260101T000000Z.db", "pos-20260102T000000Z.db", "pos-20260103T000000Z.db", "pos-20260104T000000Z.db",
		"catatan.txt", "pos.db", "pos-bukan-backup.db",
	} {
		if err := os.WriteFile(filepath.Join(dir, n), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	n, err := PangkasBackup(dir, 2)
	if err != nil || n != 2 {
		t.Fatalf("dihapus=%d err=%v, diharapkan 2", n, err)
	}
	for n, ada := range map[string]bool{
		"pos-20260101T000000Z.db": false, "pos-20260102T000000Z.db": false,
		"pos-20260103T000000Z.db": true, "pos-20260104T000000Z.db": true,
		"catatan.txt": true, "pos.db": true, "pos-bukan-backup.db": true,
	} {
		if _, err := os.Stat(filepath.Join(dir, n)); (err == nil) != ada {
			t.Errorf("%s: ada=%v, diharapkan %v", n, err == nil, ada)
		}
	}
	if _, err := PangkasBackup(dir, 0); err == nil {
		t.Fatal("simpan < 1 harus ditolak agar tidak menghapus semua backup")
	}
}

func TestJalankanBackupMembuatLaluBerhentiSaatKonteksSelesai(t *testing.T) {
	conn, dir := bukaBerkasTest(t)
	ctx, batal := context.WithCancel(context.Background())
	selesai := make(chan struct{})
	var log []string
	go func() {
		defer close(selesai)
		JalankanBackup(ctx, conn, dir, time.Hour, 3, func(f string, a ...any) { log = append(log, f) })
	}()
	// Backup pertama dibuat segera, tanpa menunggu interval.
	for i := 0; i < 100; i++ {
		if b, _ := filepath.Glob(filepath.Join(dir, "pos-*.db")); len(b) == 1 {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	batal()
	select {
	case <-selesai:
	case <-time.After(5 * time.Second):
		t.Fatal("JalankanBackup tidak berhenti setelah konteks selesai")
	}
	if b, _ := filepath.Glob(filepath.Join(dir, "pos-*.db")); len(b) != 1 {
		t.Fatalf("diharapkan 1 backup, dapat %v (log=%s)", b, strings.Join(log, "; "))
	}
}
