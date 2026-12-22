-- Skema multi-cabang POS Modern (fase 1). Uang disimpan sebagai bilangan bulat rupiah.

CREATE TABLE cabang (
    id         INTEGER PRIMARY KEY,
    kode       TEXT NOT NULL UNIQUE,
    nama       TEXT NOT NULL,
    alamat     TEXT NOT NULL DEFAULT '',
    aktif      INTEGER NOT NULL DEFAULT 1 CHECK (aktif IN (0, 1)),
    dibuat_pada TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now'))
);

-- Peran: kasir, kepala_toko, owner. Owner tidak terikat cabang (cabang_id NULL).
CREATE TABLE pengguna (
    id         INTEGER PRIMARY KEY,
    cabang_id  INTEGER REFERENCES cabang(id),
    nama       TEXT NOT NULL,
    username   TEXT NOT NULL UNIQUE,
    sandi_hash TEXT NOT NULL,
    pin_hash   TEXT,
    peran      TEXT NOT NULL CHECK (peran IN ('kasir', 'kepala_toko', 'owner')),
    aktif      INTEGER NOT NULL DEFAULT 1 CHECK (aktif IN (0, 1)),
    CHECK (peran = 'owner' OR cabang_id IS NOT NULL)
);

CREATE TABLE produk (
    id         INTEGER PRIMARY KEY,
    sku        TEXT NOT NULL UNIQUE,
    barcode    TEXT UNIQUE,
    nama       TEXT NOT NULL,
    satuan     TEXT NOT NULL DEFAULT 'pcs',
    harga_beli INTEGER NOT NULL DEFAULT 0 CHECK (harga_beli >= 0),
    harga_jual INTEGER NOT NULL DEFAULT 0 CHECK (harga_jual >= 0),
    aktif      INTEGER NOT NULL DEFAULT 1 CHECK (aktif IN (0, 1))
);
CREATE INDEX idx_produk_nama ON produk(nama);

-- Stok per cabang; stok_minimum dipakai untuk peringatan stok menipis.
CREATE TABLE stok (
    cabang_id    INTEGER NOT NULL REFERENCES cabang(id),
    produk_id    INTEGER NOT NULL REFERENCES produk(id),
    jumlah       INTEGER NOT NULL DEFAULT 0,
    stok_minimum INTEGER NOT NULL DEFAULT 0 CHECK (stok_minimum >= 0),
    PRIMARY KEY (cabang_id, produk_id)
);

-- Riwayat pergerakan stok (penjualan, penerimaan, opname, transfer, void/refund).
CREATE TABLE mutasi_stok (
    id          INTEGER PRIMARY KEY,
    cabang_id   INTEGER NOT NULL REFERENCES cabang(id),
    produk_id   INTEGER NOT NULL REFERENCES produk(id),
    jenis       TEXT NOT NULL CHECK (jenis IN
                  ('penjualan', 'penerimaan', 'opname', 'transfer_keluar', 'transfer_masuk', 'refund')),
    jumlah      INTEGER NOT NULL,
    referensi   TEXT NOT NULL DEFAULT '',
    pengguna_id INTEGER REFERENCES pengguna(id),
    dibuat_pada TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now'))
);
CREATE INDEX idx_mutasi_stok_cabang_produk ON mutasi_stok(cabang_id, produk_id);

CREATE TABLE supplier (
    id      INTEGER PRIMARY KEY,
    nama    TEXT NOT NULL,
    telepon TEXT NOT NULL DEFAULT '',
    alamat  TEXT NOT NULL DEFAULT '',
    aktif   INTEGER NOT NULL DEFAULT 1 CHECK (aktif IN (0, 1))
);

CREATE TABLE pembelian (
    id          INTEGER PRIMARY KEY,
    nomor       TEXT NOT NULL UNIQUE,
    cabang_id   INTEGER NOT NULL REFERENCES cabang(id),
    supplier_id INTEGER NOT NULL REFERENCES supplier(id),
    status      TEXT NOT NULL DEFAULT 'draf' CHECK (status IN ('draf', 'dipesan', 'diterima', 'dibatalkan')),
    dibuat_oleh INTEGER REFERENCES pengguna(id),
    dibuat_pada TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now'))
);

CREATE TABLE pembelian_item (
    id            INTEGER PRIMARY KEY,
    pembelian_id  INTEGER NOT NULL REFERENCES pembelian(id) ON DELETE CASCADE,
    produk_id     INTEGER NOT NULL REFERENCES produk(id),
    jumlah        INTEGER NOT NULL CHECK (jumlah > 0),
    jumlah_diterima INTEGER NOT NULL DEFAULT 0 CHECK (jumlah_diterima >= 0),
    harga_beli    INTEGER NOT NULL CHECK (harga_beli >= 0)
);

CREATE TABLE shift (
    id            INTEGER PRIMARY KEY,
    cabang_id     INTEGER NOT NULL REFERENCES cabang(id),
    kasir_id      INTEGER NOT NULL REFERENCES pengguna(id),
    kas_awal      INTEGER NOT NULL DEFAULT 0 CHECK (kas_awal >= 0),
    kas_akhir     INTEGER CHECK (kas_akhir IS NULL OR kas_akhir >= 0),
    dibuka_pada   TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now')),
    ditutup_pada  TEXT
);
-- Satu kasir hanya boleh punya satu shift terbuka.
CREATE UNIQUE INDEX idx_shift_terbuka ON shift(kasir_id) WHERE ditutup_pada IS NULL;

CREATE TABLE transaksi (
    id          INTEGER PRIMARY KEY,
    nomor       TEXT NOT NULL UNIQUE,
    cabang_id   INTEGER NOT NULL REFERENCES cabang(id),
    shift_id    INTEGER NOT NULL REFERENCES shift(id),
    kasir_id    INTEGER NOT NULL REFERENCES pengguna(id),
    status      TEXT NOT NULL DEFAULT 'selesai' CHECK (status IN ('ditahan', 'selesai', 'void', 'refund')),
    subtotal    INTEGER NOT NULL DEFAULT 0 CHECK (subtotal >= 0),
    diskon      INTEGER NOT NULL DEFAULT 0 CHECK (diskon >= 0),
    total       INTEGER NOT NULL DEFAULT 0 CHECK (total >= 0),
    dibuat_pada TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now'))
);
CREATE INDEX idx_transaksi_cabang_waktu ON transaksi(cabang_id, dibuat_pada);

-- harga_beli disalin saat transaksi agar HPP/laba kotor historis tetap akurat.
CREATE TABLE transaksi_item (
    id           INTEGER PRIMARY KEY,
    transaksi_id INTEGER NOT NULL REFERENCES transaksi(id) ON DELETE CASCADE,
    produk_id    INTEGER NOT NULL REFERENCES produk(id),
    jumlah       INTEGER NOT NULL CHECK (jumlah > 0),
    harga_jual   INTEGER NOT NULL CHECK (harga_jual >= 0),
    harga_beli   INTEGER NOT NULL CHECK (harga_beli >= 0),
    diskon       INTEGER NOT NULL DEFAULT 0 CHECK (diskon >= 0)
);

-- Metode pembayaran fase 1: tunai, QRIS, transfer. Kartu/QRIS via EDC dicatat manual (nominal + referensi).
CREATE TABLE pembayaran (
    id           INTEGER PRIMARY KEY,
    transaksi_id INTEGER NOT NULL REFERENCES transaksi(id) ON DELETE CASCADE,
    metode       TEXT NOT NULL CHECK (metode IN ('tunai', 'qris', 'transfer')),
    nominal      INTEGER NOT NULL CHECK (nominal > 0),
    referensi    TEXT NOT NULL DEFAULT ''
);

-- Pengajuan void/refund oleh kasir, disetujui Kepala Toko (PIN/akun supervisor).
CREATE TABLE void_refund (
    id            INTEGER PRIMARY KEY,
    transaksi_id  INTEGER NOT NULL REFERENCES transaksi(id),
    jenis         TEXT NOT NULL CHECK (jenis IN ('void', 'refund')),
    alasan        TEXT NOT NULL DEFAULT '',
    diajukan_oleh INTEGER NOT NULL REFERENCES pengguna(id),
    disetujui_oleh INTEGER REFERENCES pengguna(id),
    dibuat_pada   TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now'))
);

CREATE TABLE stok_opname (
    id          INTEGER PRIMARY KEY,
    cabang_id   INTEGER NOT NULL REFERENCES cabang(id),
    produk_id   INTEGER NOT NULL REFERENCES produk(id),
    jumlah_sistem INTEGER NOT NULL,
    jumlah_fisik  INTEGER NOT NULL CHECK (jumlah_fisik >= 0),
    pengguna_id INTEGER REFERENCES pengguna(id),
    dibuat_pada TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now'))
);

CREATE TABLE transfer_stok (
    id             INTEGER PRIMARY KEY,
    dari_cabang_id INTEGER NOT NULL REFERENCES cabang(id),
    ke_cabang_id   INTEGER NOT NULL REFERENCES cabang(id),
    produk_id      INTEGER NOT NULL REFERENCES produk(id),
    jumlah         INTEGER NOT NULL CHECK (jumlah > 0),
    pengguna_id    INTEGER REFERENCES pengguna(id),
    dibuat_pada    TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now')),
    CHECK (dari_cabang_id <> ke_cabang_id)
);

CREATE TABLE promo (
    id         INTEGER PRIMARY KEY,
    nama       TEXT NOT NULL,
    jenis      TEXT NOT NULL CHECK (jenis IN ('persen', 'nominal')),
    nilai      INTEGER NOT NULL CHECK (nilai > 0),
    produk_id  INTEGER REFERENCES produk(id),
    cabang_id  INTEGER REFERENCES cabang(id),
    mulai      TEXT NOT NULL,
    selesai    TEXT NOT NULL,
    aktif      INTEGER NOT NULL DEFAULT 1 CHECK (aktif IN (0, 1))
);
