-- Transfer stok antar cabang: satu header per pengiriman, barisnya tetap di transfer_stok (satu baris per produk).
-- Pengirim harus pengguna dari cabang asal (FK komposit). Baris tidak pernah dihapus (RESTRICT).
-- transfer_stok.transfer_id boleh NULL hanya untuk baris lama sebelum header ada.
CREATE TABLE transfer_cabang (
    id             INTEGER PRIMARY KEY,
    nomor          TEXT NOT NULL UNIQUE CHECK (length(nomor) BETWEEN 1 AND 50),
    dari_cabang_id INTEGER NOT NULL REFERENCES cabang(id),
    ke_cabang_id   INTEGER NOT NULL REFERENCES cabang(id),
    pengguna_id    INTEGER NOT NULL,
    dibuat_pada    TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now')),
    CHECK (dari_cabang_id <> ke_cabang_id),
    FOREIGN KEY (pengguna_id, dari_cabang_id) REFERENCES pengguna(id, cabang_id)
);
CREATE INDEX idx_transfer_cabang_dari ON transfer_cabang(dari_cabang_id, id);
CREATE INDEX idx_transfer_cabang_ke ON transfer_cabang(ke_cabang_id, id);

ALTER TABLE transfer_stok ADD COLUMN transfer_id INTEGER REFERENCES transfer_cabang(id) ON DELETE RESTRICT;
CREATE INDEX idx_transfer_stok_transfer ON transfer_stok(transfer_id);
