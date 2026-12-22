# UAT & Go-Live Toko Utama (POS Modern, fase 1)

Panduan uji penerimaan pengguna (UAT) dan pendampingan go-live di toko utama, sebelum cabang baru
dibuka. Sisi server (backup, restore, hosting) ada di `docs/deployment.md`. Skenario di bawah
dijalankan di aplikasi web sungguhan memakai server Go, bukan server tiruan; cakupan otomatis
(`npm test`) tetap berlaku sebagai pagar, tetapi tidak menggantikan UAT oleh pengguna toko.

## Persiapan

- Siapkan satu akun per peran (Kasir, Kepala Toko, Owner) di Pengaturan, satu mesin kasir aktif, dan
  data produk + stok awal hasil impor Excel. Jangan memakai akun bersama; log aktivitas mencatat nama akun.
- Perangkat uji: PC kasir (dengan printer thermal 58 mm dan/atau 80 mm) dan satu tablet/HP untuk Owner.
- Penguji: kasir, kepala toko, dan owner sungguhan; pendamping hanya mengamati dan mencatat.
- Fase 1 hanya memakai metode bayar tunai, QRIS, dan transfer. Kartu/QRIS lewat EDC dicatat manual
  (nominal + nomor referensi). Marketplace dan e-Faktur di luar lingkup; jangan dicatat sebagai cacat.

## Skenario UAT

Kolom **Layar** memakai nomor layar di `docs/alur-layar.md`. Id skenario: `K` = Kasir, `H` = Kepala
Toko, `O` = Owner, `X` = lintas peran.

### Kasir

| Id | Layar | Langkah | Hasil yang diharapkan |
|----|-------|---------|-----------------------|
| UAT-K-01 | 1, 2 | Masuk sebagai Kasir, pilih mesin kasir, isi modal awal, mulai shift. | Masuk ke Penjualan; modal awal tercatat; salah kata sandi ditolak dengan pesan jelas. |
| UAT-K-02 | 3 | Scan barcode barang, cari barang dengan nama, ubah jumlah. | Barcode dikenal masuk keranjang; barcode asing tidak membuat baris; total mengikuti harga master. |
| UAT-K-03 | 3, 4, 5 | Bayar tunai dengan uang lebih. | Kembalian benar; struk tampil; stok barang berkurang (cek oleh Kepala Toko di Stok). |
| UAT-K-04 | 4, 5 | Bayar QRIS dan transfer, sekali tanpa nomor referensi. | Tanpa referensi ditolak; dengan referensi tercatat di struk. |
| UAT-K-05 | 5 | Cetak struk pada kertas 58 mm lalu 80 mm. | Lebar sesuai kertas, tidak terpotong, hanya struk yang tercetak. |
| UAT-K-06 | 3, 6 | Tahan transaksi, layani pelanggan lain, lalu bayar transaksi ditahan. | Transaksi ditahan muncul dan bisa dibayar. Catatan: isinya belum bisa diubah atau dibatalkan (batasan server). |
| UAT-K-07 | 7, 9 | Dari Riwayat, ajukan void untuk transaksi selesai; supervisor mengetik nama pengguna dan PIN di perangkat kasir. | PIN salah ditolak tanpa mengakhiri sesi; PIN benar membuat transaksi void dan stok kembali. |
| UAT-K-08 | 3, 8 | Tutup shift dengan menghitung uang di laci. | Kas seharusnya tampil; selisih dihitung saat mengetik; sesi berakhir setelah Keluar. |
| UAT-K-09 | 3 | Periksa bahwa Kasir tidak punya cara mengubah harga atau menghapus transaksi. | Tidak ada kolom harga dan tombol hapus; menu hanya layar Kasir. |

### Kepala Toko

| Id | Layar | Langkah | Hasil yang diharapkan |
|----|-------|---------|-----------------------|
| UAT-H-01 | 1, 10 | Masuk, buka Stok & Peringatan, filter "di bawah minimum". | Hanya stok cabangnya; barang di bawah minimum ditandai. |
| UAT-H-02 | 11 | Terima barang dengan surat jalan; ubah harga beli. | Stok bertambah dan harga beli master ikut diperbarui. |
| UAT-H-03 | 14, 15, 16, 11 | Tambah supplier, buat PO, kirim, terima sebagian lalu sisanya. | Jumlah tidak boleh melebihi sisa pesanan; PO jadi diterima setelah semua barang datang. |
| UAT-H-04 | 12 | Stok opname: isi hasil hitung fisik sebagian barang. | Selisih tampil langsung; barang yang tidak dihitung tidak berubah. |
| UAT-H-05 | 13 | Transfer stok ke cabang lain. | Jumlah tidak boleh melebihi stok; stok asal berkurang. Bila daftar tujuan kosong, isi ID cabang tujuan (batasan server). |
| UAT-H-06 | 9 | Buka layar Void/Refund. | Hanya penjelasan; persetujuan dilakukan dengan PIN di perangkat kasir. |
| UAT-H-07 | 17, 18, 21 | Coba buka Dashboard, Master Produk, Laporan. | Ditolak; tidak ada di menu. |

### Owner

| Id | Layar | Langkah | Hasil yang diharapkan |
|----|-------|---------|-----------------------|
| UAT-O-01 | 17 | Buka Dashboard di tablet/HP. | Kartu omzet, transaksi, laba kotor, stok minimum, dan omzet per cabang terbaca; bagian yang gagal tampil "—", bukan nol. |
| UAT-O-02 | 18, 19 | Tambah produk, ubah harga jual dan stok minimum per cabang. | Perubahan tampil di Penjualan; harga lama pada struk lama tetap. |
| UAT-O-03 | 20 | Buat promo/diskon dan coba di kasir. | Diskon masuk ke total dan struk. |
| UAT-O-04 | 21 | Laporan bulan berjalan, tiap pengelompokan; ekspor Excel dan CSV. | Omzet bersih, HPP, laba kotor cocok dengan hitungan manual; berkas terunduh dan terbuka di Excel. |
| UAT-O-05 | 22 | Tambah pengguna, ubah peran, nonaktifkan pengguna. | Perubahan berlaku; pengguna nonaktif tidak bisa masuk. |
| UAT-O-06 | 14, 15 | Lihat PO semua cabang dan buat PO. | Owner memilih cabang; daftar menyaring cabang. |

### Lintas peran

| Id | Layar | Langkah | Hasil yang diharapkan |
|----|-------|---------|-----------------------|
| UAT-X-01 | 1, 7 | Satu hari penuh: shift, penjualan nyata, void, tutup shift, laporan Owner. | Omzet laporan = jumlah transaksi selesai; transaksi void tidak dihitung. |
| UAT-X-02 | 1 | Biarkan sesi habis atau tutup tab, lalu buka lagi. | Kembali ke layar Masuk; tidak ada data tersisa di layar. |
| UAT-X-03 | 5, 7 | Buka ulang struk dari Riwayat pada hari berikutnya. | Isi sama dengan saat transaksi. |

Temuan tambahan yang diketahui (bukan cacat baru): hari laporan dan Dashboard mengikuti UTC sehingga
transaksi sebelum 07.00 WIB masuk hari sebelumnya; server belum punya antrean pengajuan void/refund.

## Kriteria lulus UAT

- Semua skenario di atas dijalankan oleh pengguna toko dan dicatat lulus/gagal.
- Tidak ada cacat **tinggi** terbuka (salah hitung uang atau stok, data hilang, hak akses bocor).
- Cacat **sedang** punya cara kerja sementara yang disepakati dan jadwal perbaikan.
- Pemilik toko menandatangani hasil UAT (nama, tanggal) sebelum go-live.

Format catatan cacat: id, skenario, langkah, hasil nyata, tingkat (tinggi/sedang/rendah), pelapor, status.

## Daftar periksa go-live

Sebelum hari pertama:

- [ ] UAT lulus dan ditandatangani.
- [ ] Domain HTTPS aktif, `/healthz` menjawab `ok`, `AUTH_SECRET` diisi nilai acak (bukan contoh).
- [ ] Backup otomatis berjalan, salinan offsite ada, dan **restore sudah diuji di mesin lain**.
- [ ] Data produk dan stok awal sudah dicocokkan dengan hasil hitung fisik toko (opname awal).
- [ ] Akun Kasir, Kepala Toko, Owner dibuat; PIN supervisor diatur; akun awal bawaan diganti.
- [ ] Printer thermal diuji pada ukuran kertas yang dipakai; cadangan kertas tersedia.
- [ ] Kasir dan Kepala Toko dilatih memakai skenario K dan H; panduan satu halaman ditempel di kasir.
- [ ] Prosedur darurat dicetak: bila aplikasi tidak bisa dibuka, catat transaksi manual di buku dan
      input setelah pulih; hubungi pendamping.

Hari go-live dan pendampingan:

- Pendamping hadir di toko saat buka, jam ramai, dan tutup shift pada hari pertama.
- Hari 1-3: cocokkan kas laci dan omzet laporan dengan catatan manual tiap malam.
- Minggu pertama: tinjau cacat harian; periksa log backup (`docker compose logs api`).
- Akhir minggu pertama: rapat tinjauan dengan Owner; putuskan siap atau tidaknya cabang baru.
- Rencana mundur: bila ada cacat tinggi yang tidak bisa diatasi hari itu, toko kembali ke pencatatan
  manual dan data dipulihkan dari backup terakhir (lihat `docs/deployment.md`).
