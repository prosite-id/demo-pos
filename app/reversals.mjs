// Aturan layar Riwayat Transaksi dan Void/Refund. Cermin validasi server (internal/sale/service.go dan
// internal/auth/service.go) agar kesalahan terlihat sebelum dikirim; server tetap yang memutuskan.

import { STATUS_LABEL } from "./sales.mjs";
import { PIN_RE } from "./users.mjs";

export const HISTORY_PAGE_SIZE = 20;
export const MAX_REASON = 500;
export const KINDS = { void: "Void", refund: "Refund" };
export const REASONS = ["Salah input barang", "Pelanggan batal", "Barang rusak"];
export const HISTORY_STATUSES = ["selesai", "ditahan", "void", "refund"];

const STATUS_CLASS = { selesai: "b-ok", ditahan: "b-warn", void: "b-bad", refund: "b-bad" };

export const statusLabel = (status) => STATUS_LABEL[status] ?? status;
export const statusClass = (status) => STATUS_CLASS[status] ?? "";

// Hanya Kasir yang boleh mengajukan (hak void.request), hanya untuk transaksi selesai.
// Pemilik transaksi dan shift terbuka diperiksa server (riwayat Kasir sudah terbatas pada transaksinya sendiri).
export const canRequestReversal = (role, sale) => role === "kasir" && sale?.status === "selesai";

// Parameter GET /api/sales; status di luar daftar tidak dikirim.
export function historyQuery({ status, offset = 0 } = {}) {
  return { status: HISTORY_STATUSES.includes(status) ? status : "", limit: HISTORY_PAGE_SIZE, offset: Math.max(0, offset) };
}

// Halaman terakhir yang masih punya isi, dipakai bila halaman yang diminta kosong (mis. setelah transaksi bergeser).
export const lastPageOffset = (total) => Math.max(0, Math.ceil(total / HISTORY_PAGE_SIZE) - 1) * HISTORY_PAGE_SIZE;

// v: { kind, reason, supervisor, secretType, secret } (string dari formulir). secretType: "pin" | "password".
export function validateReversal(v) {
  const errors = [];
  if (!KINDS[v.kind]) errors.push("Pilih void atau refund.");
  const reason = v.reason.trim();
  if (!reason) errors.push("Alasan wajib diisi.");
  else if ([...reason].length > MAX_REASON) errors.push(`Alasan maksimal ${MAX_REASON} karakter.`);
  if (!v.supervisor.trim()) errors.push("Isi nama pengguna supervisor.");
  if (v.secretType === "pin") {
    if (!PIN_RE.test(v.secret)) errors.push("PIN supervisor harus 6-8 digit angka.");
  } else if (v.secretType === "password") {
    if (!v.secret) errors.push("Isi kata sandi supervisor.");
  } else {
    errors.push("Pilih PIN atau kata sandi supervisor.");
  }
  return errors;
}

// Badan POST /api/auth/supervisor-approval: tepat satu dari pin atau password.
export function approvalPayload(v, saleId) {
  const body = { supervisor: v.supervisor.trim(), action: v.kind, transaksi_id: saleId };
  body[v.secretType] = v.secret;
  return body;
}

// Badan POST /api/sales/{id}/void atau /refund.
export const reversePayload = (v, token) => ({ approval_token: token, reason: v.reason.trim() });
