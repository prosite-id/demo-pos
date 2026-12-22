// Aturan layar Supplier, Pembelian (PO), Buat PO, dan penerimaan barang dari PO. Cermin validasi server
// (internal/purchase/service.go) agar kesalahan terlihat sebelum dikirim; server tetap yang menentukan.

import { MAX_LINES, MAX_REFERENCE, parseCount, parseUnitCost } from "./stock.mjs";

export const PURCHASE_PAGE_SIZE = 50;
export const SUPPLIER_PAGE_SIZE = 50;
export const MAX_SUPPLIER_NAME = 200;
export const MAX_SUPPLIER_PHONE = 30;
export const MAX_SUPPLIER_ADDRESS = 500;

const len = (s) => [...s.trim()].length;

// Awal halaman terakhir yang masih punya isi (daftar supplier dan PO sama-sama berhalaman 50).
export const lastPageStart = (total, size = PURCHASE_PAGE_SIZE) => Math.max(0, Math.ceil(total / size) - 1) * size;

// ---- Supplier ----

// form: { name, phone, address } (string dari formulir). Hanya nama yang wajib.
export function validateSupplier(form) {
  const errors = [];
  if (!form.name.trim()) errors.push("Nama supplier wajib diisi.");
  else if (len(form.name) > MAX_SUPPLIER_NAME) errors.push(`Nama supplier maksimal ${MAX_SUPPLIER_NAME} karakter.`);
  if (len(form.phone) > MAX_SUPPLIER_PHONE) errors.push(`Telepon maksimal ${MAX_SUPPLIER_PHONE} karakter.`);
  if (len(form.address) > MAX_SUPPLIER_ADDRESS) errors.push(`Alamat maksimal ${MAX_SUPPLIER_ADDRESS} karakter.`);
  return errors;
}

export const newSupplierPayload = (form) => ({
  name: form.name.trim(),
  phone: form.phone.trim(),
  address: form.address.trim(),
});

// Hanya kolom yang berubah yang dikirim; objek kosong berarti tidak ada perubahan.
export function supplierPatch(original, form) {
  const next = newSupplierPayload(form);
  const patch = {};
  for (const k of ["name", "phone", "address"]) if (next[k] !== (original[k] ?? "")) patch[k] = next[k];
  return patch;
}

// Parameter GET /api/suppliers. Semua supplier (aktif dan nonaktif) ditampilkan agar bisa diaktifkan kembali.
export function supplierQuery({ q = "", offset = 0 } = {}) {
  return { q: q.trim(), limit: SUPPLIER_PAGE_SIZE, offset: Math.max(0, offset) };
}

// Supplier yang boleh dipilih di PO baru: hanya yang aktif.
export const activeSuppliers = (suppliers) => suppliers.filter((s) => s.active);

// ---- Daftar PO ----

export const PURCHASE_STATUSES = { draf: "Draf", dipesan: "Dipesan", diterima: "Diterima", dibatalkan: "Dibatalkan" };
const STATUS_CLASS = { draf: "", dipesan: "b-warn", diterima: "b-ok", dibatalkan: "b-bad" };

export const purchaseStatusLabel = (status) => PURCHASE_STATUSES[status] ?? status;
export const purchaseStatusClass = (status) => STATUS_CLASS[status] ?? "";

// Parameter GET /api/purchases. branchId hanya berarti bagi Owner (Kepala Toko selalu cabangnya, diatur server).
export function purchaseQuery({ status = "", branchId = 0, offset = 0 } = {}) {
  return { status, branch_id: branchId || undefined, limit: PURCHASE_PAGE_SIZE, offset: Math.max(0, offset) };
}

// Aksi yang ditawarkan per status. Server tetap yang menentukan (batal ditolak bila sebagian sudah diterima).
export const canSendPurchase = (po) => po.status === "draf";
export const canCancelPurchase = (po) => po.status === "draf" || po.status === "dipesan";
// Penerimaan menambah stok: hak Kepala Toko dan hanya untuk PO cabangnya sendiri.
export const canReceivePurchase = (po, role, branchId) =>
  po.status === "dipesan" && role === "kepala_toko" && Boolean(branchId) && po.branch_id === branchId;

// ---- Buat PO ----

// lines: [{ productId, name, quantity, unitCost }] (string dari formulir); supplierId: teks pilihan supplier.
// branchId hanya diperiksa untuk Owner (needsBranch): Kepala Toko memakai cabang akunnya.
export function validatePurchase({ supplierId, branchId, needsBranch = false }, lines) {
  const errors = [];
  const supplier = parseCount(supplierId, Number.MAX_SAFE_INTEGER);
  if (supplier === null || supplier < 1) errors.push("Pilih supplier.");
  if (needsBranch) {
    const branch = parseCount(branchId, Number.MAX_SAFE_INTEGER);
    if (branch === null || branch < 1) errors.push("Pilih cabang tujuan PO.");
  }
  if (!lines.length) errors.push("Tambahkan minimal satu barang.");
  else if (lines.length > MAX_LINES) errors.push(`Maksimal ${MAX_LINES} barang per PO.`);
  for (const l of lines) {
    const qty = parseCount(l.quantity);
    if (qty === null || qty < 1) errors.push(`${l.name}: jumlah harus bilangan bulat 1 sampai 1.000.000.`);
    if (parseUnitCost(l.unitCost) === null) errors.push(`${l.name}: harga beli harus rupiah bulat 0 sampai 1.000.000.000.`);
  }
  return errors;
}

// Badan POST /api/purchases. send=true langsung berstatus dipesan, selain itu draf. branch_id hanya untuk Owner.
export function purchasePayload({ supplierId, branchId, needsBranch = false, send }, lines) {
  const body = {
    supplier_id: parseCount(supplierId, Number.MAX_SAFE_INTEGER),
    send: Boolean(send),
    items: lines.map((l) => ({ product_id: l.productId, quantity: parseCount(l.quantity), unit_cost: parseUnitCost(l.unitCost) })),
  };
  if (needsBranch) body.branch_id = parseCount(branchId, Number.MAX_SAFE_INTEGER);
  return body;
}

export const purchaseLinesTotal = (lines) =>
  lines.reduce((sum, l) => sum + (parseCount(l.quantity) ?? 0) * (parseUnitCost(l.unitCost) ?? 0), 0);

// ---- Penerimaan barang dari PO ----

// Baris penerimaan dari rincian PO (GET /api/purchases/{id}): hanya yang masih ada sisa pesanan.
// Jumlah awal = seluruh sisa; harga awal = harga PO (bisa diubah bila harga di surat jalan berbeda).
export function receiveLinesFromPurchase(po) {
  return (po.items ?? [])
    .filter((it) => it.quantity - it.received > 0)
    .map((it) => ({
      productId: it.product_id,
      sku: it.sku,
      name: it.name,
      ordered: it.quantity,
      received: it.received,
      remaining: it.quantity - it.received,
      quantity: String(it.quantity - it.received),
      unitCost: String(it.unit_cost),
    }));
}

// Baris dengan jumlah kosong atau 0 dianggap tidak diterima kali ini (penerimaan sebagian).
const isSkipped = (l) => l.quantity.trim() === "" || l.quantity.trim() === "0";
export const receivedLines = (lines) => lines.filter((l) => !isSkipped(l));

export function validatePurchaseReceipt(reference, lines) {
  const errors = [];
  if (len(reference) > MAX_REFERENCE) errors.push(`Nomor surat jalan maksimal ${MAX_REFERENCE} karakter.`);
  const taken = receivedLines(lines);
  if (!taken.length) errors.push("Isi jumlah diterima minimal satu barang.");
  for (const l of taken) {
    const qty = parseCount(l.quantity);
    if (qty === null || qty < 1) errors.push(`${l.name}: jumlah harus bilangan bulat 1 sampai 1.000.000.`);
    else if (qty > l.remaining) errors.push(`${l.name}: jumlah melebihi sisa pesanan (${l.remaining}).`);
    if (parseUnitCost(l.unitCost) === null) errors.push(`${l.name}: harga beli harus rupiah bulat 0 sampai 1.000.000.000.`);
  }
  return errors;
}

// Badan POST /api/purchases/{id}/receipts. Referensi kosong = server memakai nomor PO.
export const purchaseReceiptPayload = (reference, lines) => ({
  reference: reference.trim(),
  items: receivedLines(lines).map((l) => ({ product_id: l.productId, quantity: parseCount(l.quantity), unit_cost: parseUnitCost(l.unitCost) })),
});

export const purchaseReceiptTotal = (lines) => purchaseLinesTotal(receivedLines(lines));
