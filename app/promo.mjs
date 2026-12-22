// Aturan layar Promo & Diskon (Owner). Cermin validasi server (internal/promo/service.go) agar kesalahan
// terlihat sebelum dikirim; server tetap yang menentukan dan yang menghitung potongan di penjualan.

import { formatNumber, formatRupiah, parseRupiah } from "./products.mjs";
import { parseCount } from "./stock.mjs";

export const PROMO_PAGE_SIZE = 50;
export const MAX_PROMO_NAME = 200;
export const MAX_PERCENT = 100;
export const MAX_NOMINAL = 10_000_000_000;

export const PROMO_TYPES = { persen: "Persen", nominal: "Nominal" };

const DATE_RE = /^\d{4}-\d{2}-\d{2}$/;

// Tanggal kalender sah berformat YYYY-MM-DD (tanggal 2026-02-30 ditolak, seperti di server).
export function isDate(s) {
  if (!DATE_RE.test(s)) return false;
  const [y, m, d] = s.split("-").map(Number);
  const t = new Date(Date.UTC(y, m - 1, d));
  return t.getUTCFullYear() === y && t.getUTCMonth() === m - 1 && t.getUTCDate() === d;
}

// Tanggal hari ini menurut WIB (patokan periode promo di server), YYYY-MM-DD.
export const todayWib = (now = new Date()) => new Date(now.getTime() + 7 * 3600e3).toISOString().slice(0, 10);

// "2026-12-31" -> "31/12/2026"; nilai tak sah ditampilkan apa adanya.
export const formatDate = (s) => (isDate(s) ? s.split("-").reverse().join("/") : String(s ?? "—"));

// Nilai promo: persen bilangan bulat 1-100; nominal rupiah bulat 1-10.000.000.000 (boleh berpemisah titik).
// Mengembalikan angka, atau null bila tidak sah.
export function parsePromoValue(type, text) {
  if (type === "persen") {
    const n = parseCount(text, MAX_PERCENT);
    return n !== null && n >= 1 ? n : null;
  }
  if (type === "nominal") {
    const n = parseRupiah(String(text));
    return n !== null && n >= 1 && n <= MAX_NOMINAL ? n : null;
  }
  return null;
}

// v: { name, type, value, start, end } (string dari formulir).
export function validatePromo(v) {
  const errors = [];
  const name = v.name.trim();
  if (!name || [...name].length > MAX_PROMO_NAME || /\p{Cc}/u.test(name)) errors.push("Nama promo wajib diisi, maksimal 200 karakter.");
  if (!PROMO_TYPES[v.type]) errors.push("Pilih jenis promo: persen atau nominal.");
  else if (parsePromoValue(v.type, v.value) === null) {
    errors.push(
      v.type === "persen"
        ? "Nilai promo persen harus bilangan bulat 1 sampai 100."
        : "Nilai promo nominal harus bilangan bulat rupiah 1 sampai 10.000.000.000.",
    );
  }
  const startOk = isDate(v.start);
  const endOk = isDate(v.end);
  if (!startOk) errors.push("Tanggal mulai wajib diisi dengan tanggal yang sah.");
  if (!endOk) errors.push("Tanggal selesai wajib diisi dengan tanggal yang sah.");
  if (startOk && endOk && v.end < v.start) errors.push("Tanggal selesai tidak boleh sebelum tanggal mulai.");
  return errors;
}

// Badan POST /api/promos. productId/branchId: id angka, atau kosong/0 = semua produk/semua cabang.
export const newPromoPayload = (v, { productId = 0, branchId = 0 } = {}) => ({
  name: v.name.trim(),
  type: v.type,
  value: parsePromoValue(v.type, v.value),
  product_id: productId || null,
  branch_id: branchId || null,
  start_date: v.start,
  end_date: v.end,
});

// Hanya kolom yang berubah yang dikirim; objek kosong = tidak ada perubahan. Cakupan produk/cabang
// tidak bisa diganti di server (buat promo baru dan nonaktifkan yang lama).
export function promoPatch(original, v) {
  const patch = {};
  if (v.name.trim() !== original.name) patch.name = v.name.trim();
  if (v.type !== original.type) patch.type = v.type;
  const value = parsePromoValue(v.type, v.value);
  if (value !== original.value) patch.value = value;
  if (v.start !== original.start_date) patch.start_date = v.start;
  if (v.end !== original.end_date) patch.end_date = v.end;
  return patch;
}

export const promoQuery = ({ offset = 0 } = {}) => ({ limit: PROMO_PAGE_SIZE, offset: Math.max(0, offset) });

// "10%" atau "Rp 2.500 / satuan".
export const promoValueLabel = (p) => (p.type === "persen" ? `${formatNumber(p.value)}%` : `${formatRupiah(p.value)} / satuan`);

// Status tampilan menurut periode (tanggal WIB, inklusif); server yang menentukan promo yang berlaku di penjualan.
export function promoStatus(p, today = todayWib()) {
  if (!p.active) return { key: "nonaktif", label: "Nonaktif", cls: "b-bad" };
  if (today < p.start_date) return { key: "terjadwal", label: "Terjadwal", cls: "b-warn" };
  if (today > p.end_date) return { key: "berakhir", label: "Berakhir", cls: "" };
  return { key: "aktif", label: "Aktif", cls: "b-ok" };
}

export const promoPeriodLabel = (p) =>
  p.start_date === p.end_date ? formatDate(p.start_date) : `${formatDate(p.start_date)} – ${formatDate(p.end_date)}`;

// Cari produk dari teks SKU/barcode persis (hasil pencarian server). null bila tidak ada atau ambigu.
export function matchPromoProduct(products, text) {
  const q = text.trim();
  if (!q) return null;
  const hits = products.filter((p) => p.sku === q.toUpperCase() || p.barcode === q);
  return hits.length === 1 ? hits[0] : null;
}
