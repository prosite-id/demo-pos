-- Shift kini dibuka pada satu mesin kasir. Kolom nullable agar baris lama tetap sah; API selalu mengisinya.
ALTER TABLE shift ADD COLUMN mesin_kasir_id INTEGER REFERENCES mesin_kasir(id);
-- Satu mesin hanya boleh punya satu shift terbuka.
CREATE UNIQUE INDEX idx_shift_mesin_terbuka ON shift(mesin_kasir_id) WHERE ditutup_pada IS NULL;
