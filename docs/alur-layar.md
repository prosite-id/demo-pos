# Alur & 22 layar POS Modern (fase 1, web responsif)

Antarmuka ada di `app/index.html` (jalankan `npm start`, buka `/`). Layar Masuk, Buka Shift, Penjualan, Pembayaran, Struk, Transaksi Ditahan, Riwayat Transaksi, Void/Refund, Tutup Shift, Pengaturan (pengguna, cabang, mesin kasir), Master Produk, Form Produk & Harga, Stok & Peringatan, Penerimaan Barang, Stok Opname, Transfer Stok, Pembelian (PO), Buat PO, dan Supplier, Promo & Diskon, dan Laporan & Ekspor sudah terhubung ke API (`/api/auth/*`, `/api/shifts*`, `/api/sales*`, `/api/users*`, `/api/branches*`, `/api/products*`, `/api/stock/*`, `/api/suppliers*`, `/api/purchases*`, `/api/promos*`, `/api/reports/*`); layar lain masih mockup. Penjualan mencari produk (`GET /api/products`) atau memindai barcode persis (`GET /api/products/barcode/{code}`), menyimpan keranjang di klien, lalu **Bayar** (`POST /api/sales`) atau **Tahan** (`POST /api/sales/hold`). Harga tidak dikirim: server memakai harga master dan menghitung total serta kembalian. Pembayaran satu metode per transaksi (tunai, QRIS, atau transfer; QRIS/transfer wajib nomor referensi), lalu Struk menampilkan hasil dari server dengan lebar 58/80 mm. Transaksi Ditahan (`GET /api/sales/held`) hanya bisa dibayar (`POST /api/sales/{id}/pay`): server belum punya endpoint untuk mengubah isi atau membatalkan transaksi ditahan, dan catatan teks tidak disimpan. Riwayat Transaksi (`GET /api/sales`, dibatasi server menurut peran: Kasir miliknya, Kepala Toko cabangnya, Owner semua) menyaring status dan membuka struk dari `GET /api/sales/{id}`; daftar dari server tidak memuat metode bayar, jadi tidak ada kolom metode maupun pencarian invoice. Void/Refund hanya diajukan Kasir untuk transaksi selesai di shift yang masih terbuka: supervisor (Kepala Toko cabang yang sama) mengetik nama pengguna dan PIN 6-8 digit (atau kata sandi) di perangkat kasir, klien meminta token sekali pakai (`POST /api/auth/supervisor-approval`, berlaku 2 menit) lalu memprosesnya (`POST /api/sales/{id}/void` atau `/refund`, dengan alasan). Server belum punya antrean pengajuan, jadi layar Kepala Toko hanya berisi penjelasan. Aturan formulir ada di `app/reversals.mjs`. Stok tidak tampil di kasir karena hak `stock.view` bukan milik Kasir. Stok & Peringatan (`GET /api/branches/{id}/stock`) menampilkan stok, minimum, dan status per produk dengan pencarian, filter "di bawah minimum", dan halaman; Kepala Toko hanya melihat cabangnya, Owner memilih cabang. Kartu ringkasan hanya memuat total produk aktif dan jumlah di bawah minimum (server belum punya data "menipis" maupun nilai persediaan). Penerimaan Barang (`POST /api/stock/receipts`, Kepala Toko) memilih barang lewat pencarian atau scan, mengisi jumlah dan harga beli (awalnya harga beli master) serta nomor surat jalan opsional; server menambah stok dan memperbarui harga beli. Penerimaan bisa dari PO: pilihan "Dari PO" berisi PO berstatus dipesan di cabang Kepala Toko (atau tombol "Terima barang" di daftar PO); barang, sisa pesanan, dan harga PO terisi otomatis, jumlah boleh sebagian (kosong atau 0 = belum datang) dan tidak boleh melebihi sisa, lalu dikirim ke `POST /api/purchases/{id}/receipts` (PO menjadi diterima setelah seluruh barang datang). Tanggal terima tidak ada karena server mencatat waktu sendiri. Pembelian (`GET /api/purchases`, dibatasi server: Kepala Toko cabangnya, Owner semua cabang dengan penyaring cabang) menyaring status dan halaman, membuka rincian (`GET /api/purchases/{id}`), mengirim draf (`/send`), dan membatalkan (`/cancel`; server menolak bila sebagian sudah diterima). Buat PO (`POST /api/purchases`) memilih supplier aktif dan barang lewat pencarian atau scan (harga beli awal = harga beli master); **Simpan Draf** atau **Kirim PO** (`send: true`, langsung dipesan); Owner memilih cabang, Kepala Toko memakai cabangnya. Usulan otomatis barang di bawah minimum belum ada: server belum punya endpoint usulan dan data stok tidak memuat harga beli. Supplier (`GET/POST/PATCH /api/suppliers*`) berisi nama, telepon, dan alamat dengan tambah, ubah, serta aktif/nonaktif; kolom tempo bayar dan jenis barang pada mockup dihapus karena server tidak menyimpannya. Aturan formulir ada di `app/purchase.mjs`. Laporan & Ekspor (`GET /api/reports/sales`, Owner saja karena memuat HPP) memilih periode (awal bulan sampai hari ini), cabang (atau semua), dan pengelompokan per hari, cabang, atau produk; layar menampilkan kartu omzet bersih, HPP, laba kotor (dengan margin), dan jumlah transaksi, tabel rincian dengan baris total, serta tombol **Ekspor Excel/CSV** (`GET /api/reports/sales/export?format=xlsx|csv`, diunduh sebagai `laporan-penjualan-{dari}_{sampai}.{format}`). Rentang maksimal 366 hari dan hanya transaksi selesai yang dihitung (ditahan, void, dan refund tidak). Server memotong hari menurut UTC (07.00 WIB), jadi transaksi dini hari WIB masuk ke hari sebelumnya; pada pengelompokan per produk, jumlah transaksi per baris menghitung transaksi yang memuat produk itu sehingga bisa melebihi total. Aturan formulir ada di `app/report.mjs`. Stok Opname (`POST /api/stock/opnames`, Kepala Toko) menampilkan stok sistem, menerima hasil hitung fisik per barang (kolom kosong tidak diubah, isian bertahan antarhalaman) dan menghitung selisih langsung; kolom catatan selisih dihapus karena server tidak menyimpannya. Transfer Stok (`POST /api/stock/transfers`, Kepala Toko) memindahkan stok dari cabang akun ke cabang tujuan: barang dicari atau di-scan dari stok cabang sendiri (`GET /api/branches/{id}/stock`), jumlah tidak boleh melebihi stok, dan server langsung mengurangi stok asal serta menambah stok tujuan (tidak ada status "dikirim/diterima"). Server belum punya endpoint daftar cabang tujuan untuk Kepala Toko (`GET /api/branches` hanya memuat cabangnya sendiri), jadi bila daftar tujuan kosong layar memakai isian ID cabang tujuan. Aturan formulir ada di `app/stock.mjs` dan `app/transfer.mjs`. Aturan keranjang dan pembayaran ada di `app/sales.mjs`. Buka Shift memilih mesin kasir aktif di cabang kasir dan mengisi modal awal (`POST /api/shifts`); Tutup Shift menampilkan kas yang seharusnya ada di laci (`GET /api/shifts/current`), selisih dihitung langsung saat kasir mengetik, lalu `POST /api/shifts/{id}/close`. Server tidak menyimpan catatan shift maupun rincian QRIS/transfer, jadi kolom itu tidak ada di layar. Aturan formulir shift ada di `app/shifts.mjs`. Stok minimum diatur per cabang dari Form Produk (`PUT /api/branches/{id}/stock/{product_id}/minimum`); aturan formulir produk ada di `app/products.mjs`. Peran mengikuti akun yang masuk, dan menu serta tombol menyesuaikan batas wewenang (hak akses sebenarnya ditegakkan server). Agar `npm start` bisa menjangkau server Go, isi `API_PROXY_URL` (lihat `.env.example`). Daftar layar, peran, dan alur dimodelkan di `app/screens.mjs`; klien API di `app/api.mjs`.

| No | Layar | Peran |
|----|-------|-------|
| 1 | Masuk | semua |
| 2 | Buka Shift | Kasir |
| 3 | Penjualan (scan/cari, keranjang) | Kasir |
| 4 | Pembayaran (tunai, QRIS, transfer; nominal + no. referensi) | Kasir |
| 5 | Struk (58/80 mm) | semua |
| 6 | Transaksi Ditahan | Kasir |
| 7 | Riwayat Transaksi | semua |
| 8 | Tutup Shift | Kasir |
| 9 | Void / Refund (PIN supervisor) | Kasir (ajukan), Kepala Toko (setujui) |
| 10 | Stok & Peringatan Minimum | Kepala Toko, Owner |
| 11 | Penerimaan Barang | Kepala Toko |
| 12 | Stok Opname | Kepala Toko |
| 13 | Transfer Stok Antar Cabang | Kepala Toko |
| 14 | Pembelian (daftar PO) | Kepala Toko, Owner |
| 15 | Buat PO | Kepala Toko, Owner |
| 16 | Supplier | Kepala Toko, Owner |
| 17 | Dashboard Semua Cabang | Owner |
| 18 | Master Produk | Owner |
| 19 | Form Produk & Harga | Owner |
| 20 | Promo & Diskon | Owner |
| 21 | Laporan & Ekspor (omzet, HPP, laba kotor; Excel/CSV) | Owner |
| 22 | Pengaturan | Owner |

```mermaid
flowchart LR
  L[1 Masuk] --> BS[2 Buka Shift] --> P[3 Penjualan] --> B[4 Pembayaran] --> S[5 Struk] --> P
  P --> H[6 Ditahan] --> P
  P --> TS[8 Tutup Shift] --> L
  R[7 Riwayat] --> S
  R --> V[9 Void/Refund]
  L --> ST[10 Stok] --> PB[11 Penerimaan] & OP[12 Opname] & TR[13 Transfer] & PO[15 Buat PO]
  PO --> PL[14 Pembelian] --> PB
  L --> D[17 Dashboard] --> LP[21 Laporan]
  D --> MP[18 Master Produk] --> FP[19 Form Produk]
  MP --> PR[20 Promo]
```

Asumsi yang perlu dikonfirmasi klien: PO/Supplier dapat dibuka Kepala Toko dan Owner; Owner hanya melihat Stok, tidak mengubahnya.
