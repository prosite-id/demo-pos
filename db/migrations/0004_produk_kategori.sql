-- Kategori produk (teks bebas, dipakai filter di master produk dan layar kasir). Kosong = tanpa kategori.
ALTER TABLE produk ADD COLUMN kategori TEXT NOT NULL DEFAULT '' CHECK (length(kategori) <= 50);
CREATE INDEX idx_produk_kategori ON produk(kategori);
