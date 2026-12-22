// Aturan layar Stok, Penerimaan Barang, dan Stok Opname. Cermin validasi server (internal/stock/service.go)
// agar kesalahan terlihat sebelum dikirim; server tetap yang menentukan.

import { parseRupiah } from "./products.mjs";

export const STOCK_PAGE_SIZE = 50;
export const MAX_LINES = 200;
export const MAX_QUANTITY = 1_000_000;
export const MAX_UNIT_COST = 1_000_000_000;
export const MAX_REFERENCE = 100;

// Parameter GET /api/branches/{id}/stock; low hanya dikirim bila true.
export function stockQuery({ q = "", low = false, offset = 0 } = {}) {
  return { q: q.trim(), low: Boolean(low), limit: STOCK_PAGE_SIZE, offset: Math.max(0, offset) };
}

// Halaman terakhir yang masih punya isi, dipakai bila halaman yang diminta kosong.
export const lastStockOffset = (total) => Math.max(0, Math.ceil(total / STOCK_PAGE_SIZE) - 1) * STOCK_PAGE_SIZE;

// Item dari GET /api/branches/{id}/stock. Tanpa batas minimum (0) stok dianggap tidak dipantau.
export function stockStatus(item) {
  if (item.low) return { label: "Di bawah minimum", cls: "b-bad" };
  if (item.minimum > 0) return { label: "Aman", cls: "b-ok" };
  return { label: "Tanpa minimum", cls: "" };
}

// Bilangan bulat tanpa tanda dan tanpa pemisah, 0..max; null bila tidak sah.
export function parseCount(text, max = MAX_QUANTITY) {
  const s = String(text).trim();
  if (!/^\d+$/.test(s)) return null;
  const n = Number(s);
  return n <= max ? n : null;
}

// Harga beli per satuan: rupiah bulat (boleh berpemisah titik), 0..1.000.000.000; null bila tidak sah.
export function parseUnitCost(text) {
  const n = parseRupiah(String(text));
  return n !== null && n <= MAX_UNIT_COST ? n : null;
}

export const signed = (n) => (n > 0 ? `+${n}` : n < 0 ? `−${Math.abs(n)}` : "0");

// ---- Penerimaan barang ----

// Menambah produk ke baris penerimaan (sekali per produk, seperti aturan server). Harga beli awal = harga beli master.
export function addReceiptLine(lines, product) {
  if (lines.some((l) => l.productId === product.id)) return lines;
  const cost = Number.isFinite(product.purchase_price) ? String(product.purchase_price) : "";
  return [...lines, { productId: product.id, sku: product.sku, name: product.name, quantity: "", unitCost: cost }];
}

export const removeReceiptLine = (lines, productId) => lines.filter((l) => l.productId !== productId);

export function updateReceiptLine(lines, productId, patch) {
  return lines.map((l) => (l.productId === productId ? { ...l, ...patch } : l));
}

// lines: [{ productId, name, quantity, unitCost }] (string dari formulir).
export function validateReceipt(reference, lines) {
  const errors = [];
  if ([...reference.trim()].length > MAX_REFERENCE) errors.push(`Nomor surat jalan maksimal ${MAX_REFERENCE} karakter.`);
  if (!lines.length) errors.push("Tambahkan minimal satu barang.");
  else if (lines.length > MAX_LINES) errors.push(`Maksimal ${MAX_LINES} barang per penerimaan.`);
  for (const l of lines) {
    const qty = parseCount(l.quantity);
    if (qty === null || qty < 1) errors.push(`${l.name}: jumlah harus bilangan bulat 1 sampai 1.000.000.`);
    if (parseUnitCost(l.unitCost) === null) errors.push(`${l.name}: harga beli harus rupiah bulat 0 sampai 1.000.000.000.`);
  }
  return errors;
}

// Badan POST /api/stock/receipts. Supplier belum dipilih di layar ini (belum ada endpoint supplier).
export function receiptPayload(reference, lines) {
  return {
    reference: reference.trim(),
    items: lines.map((l) => ({ product_id: l.productId, quantity: parseCount(l.quantity), unit_cost: parseUnitCost(l.unitCost) })),
  };
}

export const receiptTotal = (lines) =>
  lines.reduce((sum, l) => sum + (parseCount(l.quantity) ?? 0) * (parseUnitCost(l.unitCost) ?? 0), 0);

// ---- Stok opname ----

// counts: Map productId -> { name, system, physical (string) }. Baris tanpa isian tidak ikut dihitung.
export const countedEntries = (counts) => [...counts].filter(([, c]) => c.physical.trim() !== "");

// Selisih fisik - sistem; null bila isian fisik belum sah.
export function opnameDifference(system, physical) {
  const n = parseCount(physical);
  return n === null ? null : n - system;
}

export function validateOpname(counts) {
  const entries = countedEntries(counts);
  if (!entries.length) return ["Isi hasil hitung fisik minimal satu barang."];
  if (entries.length > MAX_LINES) return [`Maksimal ${MAX_LINES} barang per sesi opname.`];
  const errors = [];
  for (const [, c] of entries) {
    if (parseCount(c.physical) === null) errors.push(`${c.name}: jumlah fisik harus bilangan bulat 0 sampai 1.000.000.`);
  }
  return errors;
}

// Badan POST /api/stock/opnames.
export const opnamePayload = (counts) => ({
  items: countedEntries(counts).map(([productId, c]) => ({ product_id: productId, physical_quantity: parseCount(c.physical) })),
});
