// Aturan layar Penjualan, Pembayaran, dan Transaksi Ditahan. Cermin validasi server (internal/sale/service.go)
// agar kesalahan terlihat sebelum dikirim; server tetap yang menentukan harga, total, dan kembalian.

import { MAX_PRICE, formatRupiah, parseRupiah } from "./products.mjs";

export const MAX_QUANTITY = 10_000;
export const MAX_ITEMS = 200;
export const MAX_REFERENCE = 100;

export const METHODS = { tunai: "Tunai", qris: "QRIS", transfer: "Transfer" };
export const STATUS_LABEL = { ditahan: "Ditahan", selesai: "Selesai", void: "Void", refund: "Refund" };

// ---- Keranjang: [{ product, quantity }]. Harga selalu selling_price master produk; kasir tidak bisa mengubahnya. ----

// Mengembalikan keranjang baru (tidak mengubah yang lama). Produk sama digabung; jumlah dibatasi 10.000 per produk.
export function addToCart(cart, product, quantity = 1) {
  const i = cart.findIndex((l) => l.product.id === product.id);
  if (i >= 0) return cart.map((l, j) => (j === i ? { ...l, quantity: Math.min(MAX_QUANTITY, l.quantity + quantity) } : l));
  if (cart.length >= MAX_ITEMS) return cart;
  return [...cart, { product, quantity: Math.min(MAX_QUANTITY, quantity) }];
}

// Jumlah di luar 1..10.000 atau bukan bilangan bulat diabaikan; jumlah 0 menghapus baris.
export function setQuantity(cart, productId, quantity) {
  if (!Number.isInteger(quantity) || quantity < 0 || quantity > MAX_QUANTITY) return cart;
  if (quantity === 0) return removeFromCart(cart, productId);
  return cart.map((l) => (l.product.id === productId ? { ...l, quantity } : l));
}

export const removeFromCart = (cart, productId) => cart.filter((l) => l.product.id !== productId);

export const lineTotal = (line) => line.quantity * line.product.selling_price;
export const cartTotal = (cart) => cart.reduce((sum, l) => sum + lineTotal(l), 0);
export const cartCount = (cart) => cart.reduce((sum, l) => sum + l.quantity, 0);

// Badan permintaan POST /api/sales/hold; harga tidak ikut dikirim.
export const cartItems = (cart) => cart.map((l) => ({ product_id: l.product.id, quantity: l.quantity }));

// Hasil scan scanner barcode berakhir dengan Enter; pencarian nama memakai teks bebas.
export const isBarcodeLike = (text) => /^[A-Za-z0-9._-]{4,50}$/.test(text.trim()) && /\d/.test(text);

// ---- Pembayaran ----

// v: { method, amount, reference } (string dari formulir). Tunai boleh melebihi total (selisih = kembalian);
// QRIS/transfer wajib nomor referensi dan tidak boleh melebihi total.
export function validatePayment(v, total) {
  const errors = [];
  if (!METHODS[v.method]) return ["Pilih metode pembayaran."];
  const amount = parseAmount(v.amount);
  if (amount === null || amount < 1) errors.push("Nominal harus bilangan bulat rupiah lebih dari 0.");
  const ref = v.reference.trim();
  if ([...ref].length > MAX_REFERENCE) errors.push("Nomor referensi maksimal 100 karakter.");
  if (v.method !== "tunai") {
    if (!ref) errors.push("Nomor referensi wajib untuk QRIS dan transfer.");
    if (amount !== null && amount > total) errors.push("Nominal non-tunai tidak boleh melebihi total.");
  } else if (amount !== null && amount < total) {
    errors.push("Uang diterima kurang dari total.");
  }
  return errors;
}

// Mirip parseRupiah tetapi batasnya nominal pembayaran (bukan harga), tanpa menolak "0" agar pesan jelas.
function parseAmount(text) {
  const n = parseRupiah(text);
  return n !== null && n <= MAX_PRICE ? n : null;
}

export function paymentPayload(v) {
  const p = { method: v.method, amount: parseRupiah(v.amount) };
  const ref = v.reference.trim();
  if (v.method !== "tunai" || ref) p.reference = ref;
  return p;
}

// Kembalian tunai untuk uang diterima; null bila nominal belum sah atau kurang dari total.
export function changeFor(total, amountText) {
  const amount = parseRupiah(amountText);
  return amount === null || amount < total ? null : amount - total;
}

// Pecahan cepat untuk tombol uang tunai: "uang pas" lalu pecahan umum yang lebih besar dari total.
export function cashShortcuts(total) {
  const out = [total];
  for (const note of [20_000, 50_000, 100_000, 200_000]) if (note > total) out.push(note);
  return out.filter((n, i) => n > 0 && out.indexOf(n) === i).slice(0, 4);
}

// ---- Transaksi ditahan & struk ----

// Ringkasan satu kartu di layar Transaksi Ditahan.
export function describeHeld(sale, timeZone) {
  const count = (sale.items ?? []).reduce((sum, it) => sum + it.quantity, 0);
  const time = new Date(sale.created_at);
  const clock = Number.isNaN(time.getTime())
    ? "—"
    : time.toLocaleTimeString("en-GB", { hour: "2-digit", minute: "2-digit", hourCycle: "h23", timeZone }); // 09:12
  return { title: `Ditahan ${clock} · ${count} item`, number: sale.number, total: formatRupiah(sale.total) };
}

// Baris struk dari data transaksi server; semua nominal sudah dihitung server.
export function receiptLines(sale) {
  const lines = (sale.items ?? []).map((it) => ({ left: `${it.quantity} ${it.name}`, right: plain(it.line_total) }));
  const rows = [...lines];
  if (sale.discount > 0) rows.push({ left: "Diskon", right: `-${plain(sale.discount)}`, rule: true });
  rows.push({ left: "TOTAL", right: plain(sale.total), bold: true, rule: sale.discount <= 0 });
  for (const p of sale.payments ?? []) {
    rows.push({ left: METHODS[p.method] ?? p.method, right: plain(p.amount) });
    if (p.reference) rows.push({ left: `  Ref: ${p.reference}`, right: "" });
  }
  if (sale.change > 0) rows.push({ left: "Kembali", right: plain(sale.change) });
  return rows;
}

const plain = (n) => formatRupiah(n).replace(/^Rp /, "");

// Lebar kertas thermal yang didukung (mm); selain itu dianggap 80 mm.
export const RECEIPT_WIDTHS = [58, 80];
export const DEFAULT_RECEIPT_WIDTH = 80;

export function receiptPaperMm(width) {
  const mm = Number(width);
  return RECEIPT_WIDTHS.includes(mm) ? mm : DEFAULT_RECEIPT_WIDTH;
}

// Aturan @page agar printer thermal memakai lebar roll yang dipilih dan tinggi mengikuti isi struk.
export const receiptPageCss = (width) => `@page { size: ${receiptPaperMm(width)}mm auto; margin: 0; }`;
