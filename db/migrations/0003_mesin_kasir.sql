-- Mesin kasir (terminal POS) per cabang. kode unik hanya di dalam satu cabang.
-- Tidak pernah dihapus: mesin yang tidak dipakai lagi dinonaktifkan.
CREATE TABLE mesin_kasir (
    id          INTEGER PRIMARY KEY,
    cabang_id   INTEGER NOT NULL REFERENCES cabang(id),
    kode        TEXT NOT NULL CHECK (length(kode) BETWEEN 1 AND 20),
    nama        TEXT NOT NULL CHECK (length(nama) BETWEEN 1 AND 200),
    aktif       INTEGER NOT NULL DEFAULT 1 CHECK (aktif IN (0, 1)),
    dibuat_pada TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now')),
    UNIQUE (cabang_id, kode)
);
