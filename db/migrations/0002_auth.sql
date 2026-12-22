-- Autentikasi: versi token per pengguna (logout/reset kredensial mencabut semua token lama)
-- dan daftar persetujuan void/refund yang sudah dipakai (sekali pakai, dibersihkan saat kedaluwarsa).
ALTER TABLE pengguna ADD COLUMN token_versi INTEGER NOT NULL DEFAULT 0;

CREATE TABLE approval_terpakai (
    jti         TEXT PRIMARY KEY CHECK (length(jti) <= 64),
    kedaluwarsa INTEGER NOT NULL
);
