-- Skema multi-cabang POS Modern (fase 1). Uang disimpan sebagai bilangan bulat rupiah.
-- Kolom teks dibatasi panjangnya lewat CHECK; handler tetap wajib memvalidasi input sebelum menyimpan.
-- Data keuangan tidak pernah dihapus (FK RESTRICT): koreksi memakai status void/refund.

CREATE TABLE cabang (
    id         INTEGER PRIMARY KEY,
    kode       TEXT NOT NULL UNIQUE CHECK (length(kode) BETWEEN 1 AND 20),
    nama       TEXT NOT NULL CHECK (length(nama) BETWEEN 1 AND 200),
    alamat     TEXT NOT NULL DEFAULT '' CHECK (length(alamat) <= 500),
    aktif      INTEGER NOT NULL DEFAULT 1 CHECK (aktif IN (0, 1)),
    dibuat_pada TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now'))
);

-- Peran: kasir, kepala_toko, owner. Owner tidak terikat cabang (cabang_id NULL).
-- UNIQUE(id, cabang_id) dipakai FK komposit agar tabel lain bisa memaksa pengguna sama cabang.
CREATE TABLE pengguna (
    id         INTEGER PRIMARY KEY,
    cabang_id  INTEGER REFERENCES cabang(id),
    nama       TEXT NOT NULL CHECK (length(nama) BETWEEN 1 AND 200),
    username   TEXT NOT NULL UNIQUE CHECK (length(username) BETWEEN 1 AND 50),
    sandi_hash TEXT NOT NULL CHECK (length(sandi_hash) <= 255),
    pin_hash   TEXT CHECK (pin_hash IS NULL OR length(pin_hash) <= 255),
    peran      TEXT NOT NULL CHECK (peran IN ('kasir', 'kepala_toko', 'owner')),
    aktif      INTEGER NOT NULL DEFAULT 1 CHECK (aktif IN (0, 1)),
    CHECK (peran = 'owner' OR cabang_id IS NOT NULL),
    UNIQUE (id, cabang_id)
);

CREATE TABLE produk (
    id         INTEGER PRIMARY KEY,
    sku        TEXT NOT NULL UNIQUE CHECK (length(sku) BETWEEN 1 AND 50),
    barcode    TEXT UNIQUE CHECK (barcode IS NULL OR length(barcode) <= 50),
    nama       TEXT NOT NULL CHECK (length(nama) BETWEEN 1 AND 200),
    satuan     TEXT NOT NULL DEFAULT 'pcs' CHECK (length(satuan) BETWEEN 1 AND 20),
    harga_beli INTEGER NOT NULL DEFAULT 0 CHECK (harga_beli >= 0),
    harga_jual INTEGER NOT NULL DEFAULT 0 CHECK (harga_jual >= 0),
    aktif      INTEGER NOT NULL DEFAULT 1 CHECK (aktif IN (0, 1))
);
CREATE INDEX idx_produk_nama ON produk(nama);

-- Stok per cabang; stok_minimum dipakai untuk peringatan stok menipis.
-- jumlah sengaja boleh negatif: penjualan tidak diblokir saat stok sistem belum akurat,
-- selisihnya dikoreksi lewat stok opname dan terlihat sebagai peringatan stok.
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
    referensi   TEXT NOT NULL DEFAULT '' CHECK (length(referensi) <= 100),
    pengguna_id INTEGER REFERENCES pengguna(id),
    dibuat_pada TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now'))
);
CREATE INDEX idx_mutasi_stok_cabang_produk ON mutasi_stok(cabang_id, produk_id);

CREATE TABLE supplier (
    id      INTEGER PRIMARY KEY,
    nama    TEXT NOT NULL CHECK (length(nama) BETWEEN 1 AND 200),
    telepon TEXT NOT NULL DEFAULT '' CHECK (length(telepon) <= 30),
    alamat  TEXT NOT NULL DEFAULT '' CHECK (length(alamat) <= 500),
    aktif   INTEGER NOT NULL DEFAULT 1 CHECK (aktif IN (0, 1))
);

CREATE TABLE pembelian (
    id          INTEGER PRIMARY KEY,
    nomor       TEXT NOT NULL UNIQUE CHECK (length(nomor) BETWEEN 1 AND 50),
    cabang_id   INTEGER NOT NULL REFERENCES cabang(id),
    supplier_id INTEGER NOT NULL REFERENCES supplier(id),
    status      TEXT NOT NULL DEFAULT 'draf' CHECK (status IN ('draf', 'dipesan', 'diterima', 'dibatalkan')),
    dibuat_oleh INTEGER REFERENCES pengguna(id),
    dibuat_pada TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now'))
);

CREATE TABLE pembelian_item (
    id              INTEGER PRIMARY KEY,
    pembelian_id    INTEGER NOT NULL REFERENCES pembelian(id) ON DELETE RESTRICT,
    produk_id       INTEGER NOT NULL REFERENCES produk(id),
    jumlah          INTEGER NOT NULL CHECK (jumlah > 0),
    jumlah_diterima INTEGER NOT NULL DEFAULT 0 CHECK (jumlah_diterima >= 0),
    harga_beli      INTEGER NOT NULL CHECK (harga_beli >= 0)
);

CREATE TABLE shift (
    id            INTEGER PRIMARY KEY,
    cabang_id     INTEGER NOT NULL REFERENCES cabang(id),
    kasir_id      INTEGER NOT NULL,
    kas_awal      INTEGER NOT NULL DEFAULT 0 CHECK (kas_awal >= 0),
    kas_akhir     INTEGER CHECK (kas_akhir IS NULL OR kas_akhir >= 0),
    dibuka_pada   TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now')),
    ditutup_pada  TEXT,
    UNIQUE (id, cabang_id),
    -- Kasir harus berasal dari cabang yang sama dengan shift.
    FOREIGN KEY (kasir_id, cabang_id) REFERENCES pengguna(id, cabang_id)
);
-- Satu kasir hanya boleh punya satu shift terbuka.
CREATE UNIQUE INDEX idx_shift_terbuka ON shift(kasir_id) WHERE ditutup_pada IS NULL;

CREATE TABLE transaksi (
    id          INTEGER PRIMARY KEY,
    nomor       TEXT NOT NULL UNIQUE CHECK (length(nomor) BETWEEN 1 AND 50),
    cabang_id   INTEGER NOT NULL REFERENCES cabang(id),
    shift_id    INTEGER NOT NULL,
    kasir_id    INTEGER NOT NULL,
    status      TEXT NOT NULL DEFAULT 'selesai' CHECK (status IN ('ditahan', 'selesai', 'void', 'refund')),
    subtotal    INTEGER NOT NULL DEFAULT 0 CHECK (subtotal >= 0),
    diskon      INTEGER NOT NULL DEFAULT 0 CHECK (diskon >= 0),
    total       INTEGER NOT NULL DEFAULT 0 CHECK (total >= 0),
    dibuat_pada TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now')),
    CHECK (total = subtotal - diskon),
    UNIQUE (id, cabang_id),
    -- Shift dan kasir harus berasal dari cabang transaksi.
    FOREIGN KEY (shift_id, cabang_id) REFERENCES shift(id, cabang_id),
    FOREIGN KEY (kasir_id, cabang_id) REFERENCES pengguna(id, cabang_id)
);
CREATE INDEX idx_transaksi_cabang_waktu ON transaksi(cabang_id, dibuat_pada);

-- harga_beli disalin saat transaksi agar HPP/laba kotor historis tetap akurat.
CREATE TABLE transaksi_item (
    id           INTEGER PRIMARY KEY,
    transaksi_id INTEGER NOT NULL REFERENCES transaksi(id) ON DELETE RESTRICT,
    produk_id    INTEGER NOT NULL REFERENCES produk(id),
    jumlah       INTEGER NOT NULL CHECK (jumlah > 0),
    harga_jual   INTEGER NOT NULL CHECK (harga_jual >= 0),
    harga_beli   INTEGER NOT NULL CHECK (harga_beli >= 0),
    diskon       INTEGER NOT NULL DEFAULT 0 CHECK (diskon >= 0)
);

-- Metode pembayaran fase 1: tunai, QRIS, transfer. Kartu/QRIS via EDC dicatat manual (nominal + referensi).
CREATE TABLE pembayaran (
    id           INTEGER PRIMARY KEY,
    transaksi_id INTEGER NOT NULL REFERENCES transaksi(id) ON DELETE RESTRICT,
    metode       TEXT NOT NULL CHECK (metode IN ('tunai', 'qris', 'transfer')),
    nominal      INTEGER NOT NULL CHECK (nominal > 0),
    referensi    TEXT NOT NULL DEFAULT '' CHECK (length(referensi) <= 100)
);

-- Pengajuan void/refund oleh kasir, disetujui Kepala Toko cabang transaksi (PIN/akun supervisor).
CREATE TABLE void_refund (
    id             INTEGER PRIMARY KEY,
    transaksi_id   INTEGER NOT NULL REFERENCES transaksi(id) ON DELETE RESTRICT,
    jenis          TEXT NOT NULL CHECK (jenis IN ('void', 'refund')),
    alasan         TEXT NOT NULL DEFAULT '' CHECK (length(alasan) <= 500),
    diajukan_oleh  INTEGER NOT NULL REFERENCES pengguna(id),
    disetujui_oleh INTEGER REFERENCES pengguna(id),
    dibuat_pada    TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now')),
    CHECK (disetujui_oleh IS NULL OR disetujui_oleh <> diajukan_oleh)
);

CREATE TABLE stok_opname (
    id            INTEGER PRIMARY KEY,
    cabang_id     INTEGER NOT NULL REFERENCES cabang(id),
    produk_id     INTEGER NOT NULL REFERENCES produk(id),
    jumlah_sistem INTEGER NOT NULL,
    jumlah_fisik  INTEGER NOT NULL CHECK (jumlah_fisik >= 0),
    pengguna_id   INTEGER REFERENCES pengguna(id),
    dibuat_pada   TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now'))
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
    nama       TEXT NOT NULL CHECK (length(nama) BETWEEN 1 AND 200),
    jenis      TEXT NOT NULL CHECK (jenis IN ('persen', 'nominal')),
    nilai      INTEGER NOT NULL CHECK (nilai > 0),
    produk_id  INTEGER REFERENCES produk(id),
    cabang_id  INTEGER REFERENCES cabang(id),
    mulai      TEXT NOT NULL,
    selesai    TEXT NOT NULL,
    aktif      INTEGER NOT NULL DEFAULT 1 CHECK (aktif IN (0, 1)),
    CHECK (selesai >= mulai),
    CHECK (jenis <> 'persen' OR nilai <= 100)
);

-- Kepemilikan lintas cabang untuk tabel yang pengguna-nya boleh Owner (cabang NULL), sehingga
-- FK komposit tidak bisa dipakai: pengguna harus Owner atau berasal dari cabang baris tersebut.
CREATE TRIGGER pembelian_pengguna_ins BEFORE INSERT ON pembelian
WHEN NEW.dibuat_oleh IS NOT NULL AND NOT EXISTS
    (SELECT 1 FROM pengguna WHERE id = NEW.dibuat_oleh AND (peran = 'owner' OR cabang_id = NEW.cabang_id))
BEGIN SELECT RAISE(ABORT, 'pengguna bukan dari cabang pembelian'); END;

CREATE TRIGGER pembelian_pengguna_upd BEFORE UPDATE OF cabang_id, dibuat_oleh ON pembelian
WHEN NEW.dibuat_oleh IS NOT NULL AND NOT EXISTS
    (SELECT 1 FROM pengguna WHERE id = NEW.dibuat_oleh AND (peran = 'owner' OR cabang_id = NEW.cabang_id))
BEGIN SELECT RAISE(ABORT, 'pengguna bukan dari cabang pembelian'); END;

CREATE TRIGGER stok_opname_pengguna_ins BEFORE INSERT ON stok_opname
WHEN NEW.pengguna_id IS NOT NULL AND NOT EXISTS
    (SELECT 1 FROM pengguna WHERE id = NEW.pengguna_id AND (peran = 'owner' OR cabang_id = NEW.cabang_id))
BEGIN SELECT RAISE(ABORT, 'pengguna bukan dari cabang opname'); END;

CREATE TRIGGER stok_opname_pengguna_upd BEFORE UPDATE OF cabang_id, pengguna_id ON stok_opname
WHEN NEW.pengguna_id IS NOT NULL AND NOT EXISTS
    (SELECT 1 FROM pengguna WHERE id = NEW.pengguna_id AND (peran = 'owner' OR cabang_id = NEW.cabang_id))
BEGIN SELECT RAISE(ABORT, 'pengguna bukan dari cabang opname'); END;

CREATE TRIGGER mutasi_stok_pengguna_ins BEFORE INSERT ON mutasi_stok
WHEN NEW.pengguna_id IS NOT NULL AND NOT EXISTS
    (SELECT 1 FROM pengguna WHERE id = NEW.pengguna_id AND (peran = 'owner' OR cabang_id = NEW.cabang_id))
BEGIN SELECT RAISE(ABORT, 'pengguna bukan dari cabang mutasi'); END;

CREATE TRIGGER mutasi_stok_pengguna_upd BEFORE UPDATE OF cabang_id, pengguna_id ON mutasi_stok
WHEN NEW.pengguna_id IS NOT NULL AND NOT EXISTS
    (SELECT 1 FROM pengguna WHERE id = NEW.pengguna_id AND (peran = 'owner' OR cabang_id = NEW.cabang_id))
BEGIN SELECT RAISE(ABORT, 'pengguna bukan dari cabang mutasi'); END;

-- Penyetuju void/refund harus Kepala Toko dari cabang transaksi; pengaju harus kasir cabang itu.
CREATE TRIGGER void_refund_peran_ins BEFORE INSERT ON void_refund
WHEN NOT EXISTS
        (SELECT 1 FROM pengguna p JOIN transaksi t ON t.id = NEW.transaksi_id
         WHERE p.id = NEW.diajukan_oleh AND p.cabang_id = t.cabang_id)
  OR (NEW.disetujui_oleh IS NOT NULL AND NOT EXISTS
        (SELECT 1 FROM pengguna p JOIN transaksi t ON t.id = NEW.transaksi_id
         WHERE p.id = NEW.disetujui_oleh AND p.peran = 'kepala_toko' AND p.cabang_id = t.cabang_id))
BEGIN SELECT RAISE(ABORT, 'pengaju/penyetuju void/refund tidak sesuai cabang atau peran'); END;

CREATE TRIGGER void_refund_peran_upd BEFORE UPDATE OF transaksi_id, diajukan_oleh, disetujui_oleh ON void_refund
WHEN NOT EXISTS
        (SELECT 1 FROM pengguna p JOIN transaksi t ON t.id = NEW.transaksi_id
         WHERE p.id = NEW.diajukan_oleh AND p.cabang_id = t.cabang_id)
  OR (NEW.disetujui_oleh IS NOT NULL AND NOT EXISTS
        (SELECT 1 FROM pengguna p JOIN transaksi t ON t.id = NEW.transaksi_id
         WHERE p.id = NEW.disetujui_oleh AND p.peran = 'kepala_toko' AND p.cabang_id = t.cabang_id))
BEGIN SELECT RAISE(ABORT, 'pengaju/penyetuju void/refund tidak sesuai cabang atau peran'); END;
