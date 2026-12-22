# Deployment & Backup (POS Modern API)

Server Go + SQLite satu berkas, dijalankan sebagai satu container di satu VPS. Cukup untuk toko
utama (fase 1); SQLite WAL hanya mendukung **satu instance** server, jadi jangan menjalankan
dua container pada volume data yang sama.

## Menjalankan

```sh
cp .env.example .env     # isi AUTH_SECRET (>= 32 karakter acak), akun Owner awal
docker compose up -d --build
curl http://127.0.0.1:8080/healthz   # -> ok
```

- Data: volume `pos-data` (`/data/pos.db`). Backup: volume `pos-backup` (`/backup`).
- Port hanya terbuka di loopback. Pasang reverse proxy HTTPS di depannya (token login tidak
  boleh lewat HTTP polos). Contoh Caddy (sertifikat otomatis):

  ```
  pos.contoh.id {
      reverse_proxy 127.0.0.1:8080
  }
  ```

  Bila memakai header IP klien dari proxy, isi `AUTH_CLIENT_IP_HEADER` (lihat `.env.example`)
  hanya jika server tidak bisa dijangkau tanpa melewati proxy itu.
- Pembaruan: `git pull && docker compose up -d --build`. Migrasi skema berjalan otomatis saat
  start. `docker stop` mengirim SIGTERM; server menunggu permintaan berjalan (maks. 20 dtk)
  sebelum menutup basis data.
- Frontend (website responsif) dihosting terpisah dan meneruskan `/api/*` ke server ini.

## Backup

Server membuat backup otomatis bila `BACKUP_DIR` terisi (sudah `/backup` di Docker):

- Sekali saat start, lalu tiap `BACKUP_INTERVAL_HOURS` jam (bawaan 24).
- Berkas `pos-<UTC>.db`, mis. `pos-20261222T030405Z.db`; dibuat dengan `VACUUM INTO` sehingga
  konsisten walau kasir sedang bertransaksi, lalu diperiksa `PRAGMA integrity_check`.
- Hanya `BACKUP_KEEP` backup terbaru yang disimpan (bawaan 14). Berkas lain tidak dihapus.
- Izin berkas 0600. Backup berisi hash sandi dan data keuangan: perlakukan sebagai rahasia.
- Kegagalan backup hanya muncul di log (`docker compose logs api | grep backup`); pantau log itu.

**Backup di volume yang sama dengan data tidak melindungi dari kegagalan disk/VPS.** Salin
backup ke luar server, mis. cron harian di host:

```sh
docker run --rm -v demo-pos_pos-backup:/backup:ro -v /mnt/offsite:/out alpine \
  sh -c 'cp -u /backup/pos-*.db /out/'
```

(nama volume = `<nama-folder>_pos-backup`; cek dengan `docker volume ls`). Enkripsi salinan
offsite bila disimpan di layanan pihak ketiga.

## Restore

```sh
docker compose stop api
# ganti berkas data dengan backup terpilih (hapus sisa WAL lama agar tidak tercampur)
docker run --rm -v demo-pos_pos-data:/data -v demo-pos_pos-backup:/backup:ro alpine sh -c \
  'rm -f /data/pos.db-wal /data/pos.db-shm && cp /backup/pos-20261222T030405Z.db /data/pos.db && chown 10001:10001 /data/pos.db'
docker compose start api
```

Server memigrasi skema yang tertinggal saat start. Uji prosedur ini di mesin lain sebelum
go-live dan ulangi berkala; backup yang belum pernah di-restore belum terbukti.
Data setelah waktu backup terakhir hilang (RPO = interval backup); turunkan
`BACKUP_INTERVAL_HOURS` bila perlu.
