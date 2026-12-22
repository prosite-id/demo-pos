-- Log aktivitas (audit trail) untuk stok, harga, dan void/refund. Baris ditulis dalam transaksi yang sama
-- dengan perubahannya, jadi log selalu cocok dengan data. Log hanya bertambah: tidak boleh diubah atau dihapus.
-- aksi: stok.penerimaan, stok.opname, stok.transfer, harga.ubah, transaksi.void, transaksi.refund.
-- cabang_id NULL = aksi tingkat master (mis. perubahan harga produk oleh Owner).
-- rincian = JSON berisi data sebelum/sesudah untuk ditampilkan di layar log.
CREATE TABLE log_aktivitas (
    id          INTEGER PRIMARY KEY,
    aksi        TEXT NOT NULL CHECK (length(aksi) BETWEEN 1 AND 50),
    cabang_id   INTEGER REFERENCES cabang(id),
    pengguna_id INTEGER NOT NULL REFERENCES pengguna(id),
    entitas     TEXT NOT NULL CHECK (length(entitas) BETWEEN 1 AND 50),
    entitas_id  INTEGER NOT NULL,
    rincian     TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(rincian)),
    dibuat_pada TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now'))
);
CREATE INDEX idx_log_aktivitas_aksi ON log_aktivitas(aksi, id);
CREATE INDEX idx_log_aktivitas_cabang ON log_aktivitas(cabang_id, id);
CREATE INDEX idx_log_aktivitas_pengguna ON log_aktivitas(pengguna_id, id);
CREATE INDEX idx_log_aktivitas_entitas ON log_aktivitas(entitas, entitas_id);

CREATE TRIGGER log_aktivitas_no_update BEFORE UPDATE ON log_aktivitas
BEGIN
    SELECT RAISE(ABORT, 'log_aktivitas tidak boleh diubah');
END;

CREATE TRIGGER log_aktivitas_no_delete BEFORE DELETE ON log_aktivitas
BEGIN
    SELECT RAISE(ABORT, 'log_aktivitas tidak boleh dihapus');
END;
