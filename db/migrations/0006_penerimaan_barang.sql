-- Penerimaan barang (barang masuk) langsung ke cabang, tanpa PO. Supplier opsional.
-- Pengguna penerima harus dari cabang yang sama (FK komposit). Baris tidak pernah dihapus (RESTRICT).
CREATE TABLE penerimaan (
    id          INTEGER PRIMARY KEY,
    nomor       TEXT NOT NULL UNIQUE CHECK (length(nomor) BETWEEN 1 AND 50),
    cabang_id   INTEGER NOT NULL REFERENCES cabang(id),
    supplier_id INTEGER REFERENCES supplier(id),
    referensi   TEXT NOT NULL DEFAULT '' CHECK (length(referensi) <= 100),
    pengguna_id INTEGER NOT NULL,
    dibuat_pada TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now')),
    FOREIGN KEY (pengguna_id, cabang_id) REFERENCES pengguna(id, cabang_id)
);
CREATE INDEX idx_penerimaan_cabang ON penerimaan(cabang_id, id);

-- harga_beli_lama menyimpan harga beli master sebelum diperbarui oleh penerimaan ini (jejak audit HPP).
CREATE TABLE penerimaan_item (
    id              INTEGER PRIMARY KEY,
    penerimaan_id   INTEGER NOT NULL REFERENCES penerimaan(id) ON DELETE RESTRICT,
    produk_id       INTEGER NOT NULL REFERENCES produk(id),
    jumlah          INTEGER NOT NULL CHECK (jumlah > 0),
    harga_beli      INTEGER NOT NULL CHECK (harga_beli >= 0),
    harga_beli_lama INTEGER NOT NULL CHECK (harga_beli_lama >= 0)
);
CREATE INDEX idx_penerimaan_item_penerimaan ON penerimaan_item(penerimaan_id);

CREATE INDEX idx_stok_opname_cabang ON stok_opname(cabang_id, id);
