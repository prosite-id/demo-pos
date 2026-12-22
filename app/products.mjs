// Aturan formulir Master Produk & Harga. Cermin validasi server (internal/product/service.go) agar
// kesalahan terlihat sebelum dikirim; server tetap yang menentukan.

export const SKU_RE = /^[A-Z0-9._-]{1,50}$/;
export const BARCODE_RE = /^[A-Za-z0-9._-]{1,50}$/;
export const MAX_NAME = 200;
export const MAX_UNIT = 20;
export const MAX_CATEGORY = 50;
export const MAX_PRICE = 10_000_000_000;
export const MAX_MINIMUM = 1_000_000;
export const PAGE_SIZE = 50;

const runes = (s) => [...s].length;
const hasControl = (s) => /\p{Cc}/u.test(s);
const normSku = (sku) => sku.trim().toUpperCase();

// Rupiah bulat tanpa pecahan, mis. "Rp 62.000" -> "62.000". Mengembalikan angka, atau null bila tidak sah.
export function parseRupiah(text) {
  const s = text.trim().replace(/^rp\.?\s*/i, "");
  let digits = null;
  if (/^\d+$/.test(s)) digits = s;
  else if (/^\d{1,3}(\.\d{3})+$/.test(s)) digits = s.replaceAll(".", "");
  if (digits === null) return null;
  const n = Number(digits);
  return n <= MAX_PRICE ? n : null;
}

const group = (n) => String(n).replace(/\B(?=(\d{3})+(?!\d))/g, ".");
export const formatNumber = group;
export const formatRupiah = (n) => (Number.isFinite(n) ? `Rp ${group(n)}` : "—");

// Stok minimum: bilangan bulat 0 sampai 1.000.000, atau null bila tidak sah.
export function parseMinimum(text) {
  const s = text.trim();
  if (!/^\d+$/.test(s)) return null;
  const n = Number(s);
  return n <= MAX_MINIMUM ? n : null;
}

// v: { sku, barcode, name, unit, category, purchasePrice, sellingPrice, branchId, minimum } (string dari formulir).
// SKU hanya diperiksa saat produk baru; SKU tidak bisa diganti. Stok minimum bersifat per cabang dan opsional.
export function validateProduct(v, isNew) {
  const errors = [];
  if (isNew && !SKU_RE.test(normSku(v.sku))) errors.push("SKU 1-50 karakter: huruf, angka, titik, garis bawah, atau strip.");
  const barcode = v.barcode.trim();
  if (barcode && !BARCODE_RE.test(barcode)) errors.push("Barcode maksimal 50 karakter: huruf, angka, titik, garis bawah, atau strip.");
  const name = v.name.trim();
  if (!name || runes(name) > MAX_NAME || hasControl(name)) errors.push("Nama wajib diisi, maksimal 200 karakter.");
  const unit = v.unit.trim();
  if (!unit || runes(unit) > MAX_UNIT || hasControl(unit)) errors.push("Satuan wajib diisi, maksimal 20 karakter.");
  const category = v.category.trim();
  if (runes(category) > MAX_CATEGORY || hasControl(category)) errors.push("Kategori maksimal 50 karakter.");
  if (parseRupiah(v.purchasePrice) === null) errors.push("Harga beli harus bilangan bulat rupiah 0 sampai 10.000.000.000.");
  if (parseRupiah(v.sellingPrice) === null) errors.push("Harga jual harus bilangan bulat rupiah 0 sampai 10.000.000.000.");
  const minimum = v.minimum.trim();
  if (v.branchId && parseMinimum(minimum) === null) errors.push("Stok minimum harus bilangan bulat 0 sampai 1.000.000.");
  if (!v.branchId && minimum) errors.push("Pilih cabang untuk mengatur stok minimum.");
  return errors;
}

export function newProductPayload(v) {
  return {
    sku: normSku(v.sku),
    barcode: v.barcode.trim(),
    name: v.name.trim(),
    unit: v.unit.trim(),
    category: v.category.trim(),
    purchase_price: parseRupiah(v.purchasePrice),
    selling_price: parseRupiah(v.sellingPrice),
  };
}

// Mengirim hanya field yang berubah (server menolak PATCH kosong).
export function productPatch(original, v) {
  const patch = {};
  if (v.barcode.trim() !== (original.barcode ?? "")) patch.barcode = v.barcode.trim();
  if (v.name.trim() !== original.name) patch.name = v.name.trim();
  if (v.unit.trim() !== original.unit) patch.unit = v.unit.trim();
  if (v.category.trim() !== (original.category ?? "")) patch.category = v.category.trim();
  const purchase = parseRupiah(v.purchasePrice);
  if (purchase !== original.purchase_price) patch.purchase_price = purchase;
  const selling = parseRupiah(v.sellingPrice);
  if (selling !== original.selling_price) patch.selling_price = selling;
  return patch;
}
