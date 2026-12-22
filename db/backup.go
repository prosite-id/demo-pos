package db

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"time"
)

const (
	prefixBackup = "pos-"
	formatWaktu  = "20060102T150405Z"
)

// polaBackup sengaja ketat: pemangkasan hanya boleh menyentuh berkas yang dibuat oleh Backup.
var polaBackup = regexp.MustCompile(`^pos-\d{8}T\d{6}Z\.db$`)

// Backup menyalin basis data yang sedang berjalan ke dir sebagai pos-<waktu UTC>.db dan
// mengembalikan path berkas hasilnya. Salinan dibuat dengan VACUUM INTO (konsisten walau ada
// penulisan bersamaan, termasuk pada mode WAL), diperiksa dengan integrity_check, lalu dipindah
// ke nama akhir sehingga berkas setengah jadi tidak pernah terlihat sebagai backup valid.
// Backup berisi hash sandi dan data keuangan, jadi izinnya 0600 dan direktorinya 0700.
func Backup(ctx context.Context, conn *sql.DB, dir string, sekarang time.Time) (string, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	akhir := filepath.Join(dir, prefixBackup+sekarang.UTC().Format(formatWaktu)+".db")
	if _, err := os.Stat(akhir); err == nil {
		return "", fmt.Errorf("backup %s sudah ada", akhir)
	}
	sementara := akhir + ".tmp"
	os.Remove(sementara)
	if _, err := conn.ExecContext(ctx, `VACUUM INTO ?`, sementara); err != nil {
		os.Remove(sementara)
		return "", fmt.Errorf("salin basis data: %w", err)
	}
	if err := os.Chmod(sementara, 0o600); err != nil {
		os.Remove(sementara)
		return "", err
	}
	if err := periksaBerkas(ctx, sementara); err != nil {
		os.Remove(sementara)
		return "", err
	}
	if err := os.Rename(sementara, akhir); err != nil {
		os.Remove(sementara)
		return "", err
	}
	return akhir, nil
}

// periksaBerkas membuka salinan dan memastikan strukturnya utuh.
func periksaBerkas(ctx context.Context, path string) error {
	salinan, err := Open(path)
	if err != nil {
		return fmt.Errorf("buka salinan: %w", err)
	}
	defer salinan.Close()
	var hasil string
	if err := salinan.QueryRowContext(ctx, `PRAGMA integrity_check`).Scan(&hasil); err != nil {
		return fmt.Errorf("periksa salinan: %w", err)
	}
	if hasil != "ok" {
		return fmt.Errorf("salinan rusak: %s", hasil)
	}
	return nil
}

// PangkasBackup menyisakan simpan backup terbaru di dir dan menghapus sisanya. Berkas yang
// namanya bukan hasil Backup tidak disentuh. Mengembalikan jumlah berkas yang dihapus.
func PangkasBackup(dir string, simpan int) (int, error) {
	if simpan < 1 {
		return 0, fmt.Errorf("jumlah backup yang disimpan harus minimal 1, dapat %d", simpan)
	}
	entri, err := os.ReadDir(dir)
	if err != nil {
		return 0, err
	}
	var nama []string
	for _, e := range entri {
		if e.Type().IsRegular() && polaBackup.MatchString(e.Name()) {
			nama = append(nama, e.Name())
		}
	}
	// Nama memuat waktu UTC berformat tetap, jadi urutan nama = urutan waktu.
	sort.Sort(sort.Reverse(sort.StringSlice(nama)))
	dihapus := 0
	for _, n := range nama[min(simpan, len(nama)):] {
		if err := os.Remove(filepath.Join(dir, n)); err != nil {
			return dihapus, err
		}
		dihapus++
	}
	return dihapus, nil
}

// JalankanBackup membuat backup segera lalu setiap interval sampai ctx selesai, dan memangkas
// ke simpan berkas terbaru setelah tiap backup berhasil. Kegagalan hanya dilaporkan lewat logf
// agar layanan kasir tidak ikut berhenti.
func JalankanBackup(ctx context.Context, conn *sql.DB, dir string, interval time.Duration, simpan int, logf func(string, ...any)) {
	sekali := func() {
		path, err := Backup(ctx, conn, dir, time.Now())
		if err != nil {
			logf("backup gagal: %v", err)
			return
		}
		logf("backup dibuat: %s", path)
		if n, err := PangkasBackup(dir, simpan); err != nil {
			logf("pangkas backup gagal: %v", err)
		} else if n > 0 {
			logf("backup lama dihapus: %d berkas", n)
		}
	}
	sekali()
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			sekali()
		}
	}
}
