// Aturan layar Transfer Stok Antar Cabang. Cermin validasi server (internal/stock/transfer.go)
// agar kesalahan terlihat sebelum dikirim; server tetap yang menentukan.

import { MAX_LINES, parseCount } from "./stock.mjs";

// Cabang tujuan: aktif dan bukan cabang pengirim.
export const destinationBranches = (branches, fromId) => branches.filter((b) => b.active && b.id !== fromId);

// Menambah barang dari daftar stok cabang pengirim (sekali per produk, seperti aturan server).
// item: baris dari GET /api/branches/{id}/stock; available = stok pengirim saat dipilih.
export function addTransferLine(lines, item) {
  if (lines.some((l) => l.productId === item.product_id)) return lines;
  return [...lines, { productId: item.product_id, sku: item.sku, name: item.name, available: item.quantity, quantity: "" }];
}

export const removeTransferLine = (lines, productId) => lines.filter((l) => l.productId !== productId);

export function updateTransferLine(lines, productId, patch) {
  return lines.map((l) => (l.productId === productId ? { ...l, ...patch } : l));
}

// toBranchId: teks isian cabang tujuan; lines: [{ productId, name, available, quantity (string) }].
export function validateTransfer(toBranchId, fromBranchId, lines) {
  const errors = [];
  const to = parseCount(toBranchId, Number.MAX_SAFE_INTEGER);
  if (to === null || to < 1) errors.push("Pilih cabang tujuan.");
  else if (to === fromBranchId) errors.push("Cabang tujuan harus berbeda dari cabang asal.");
  if (!lines.length) errors.push("Tambahkan minimal satu barang.");
  else if (lines.length > MAX_LINES) errors.push(`Maksimal ${MAX_LINES} barang per transfer.`);
  for (const l of lines) {
    const qty = parseCount(l.quantity);
    if (qty === null || qty < 1) errors.push(`${l.name}: jumlah harus bilangan bulat 1 sampai 1.000.000.`);
    else if (qty > l.available) errors.push(`${l.name}: jumlah melebihi stok di cabang Anda (${l.available}).`);
  }
  return errors;
}

// Badan POST /api/stock/transfers. Cabang asal tidak dikirim: server memakai cabang akun.
export const transferPayload = (toBranchId, lines) => ({
  to_branch_id: parseCount(toBranchId, Number.MAX_SAFE_INTEGER),
  items: lines.map((l) => ({ product_id: l.productId, quantity: parseCount(l.quantity) })),
});

export const transferTotalQuantity = (lines) => lines.reduce((sum, l) => sum + (parseCount(l.quantity) ?? 0), 0);
