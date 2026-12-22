-- Penerimaan barang boleh berasal dari PO (pembelian). NULL = penerimaan langsung tanpa PO (lihat 0006).
-- Satu PO dapat diterima bertahap, jadi satu PO bisa punya banyak penerimaan.
ALTER TABLE penerimaan ADD COLUMN pembelian_id INTEGER REFERENCES pembelian(id) ON DELETE RESTRICT;
CREATE INDEX idx_penerimaan_pembelian ON penerimaan(pembelian_id);

CREATE INDEX idx_pembelian_cabang ON pembelian(cabang_id, id);
CREATE INDEX idx_pembelian_item_pembelian ON pembelian_item(pembelian_id);
