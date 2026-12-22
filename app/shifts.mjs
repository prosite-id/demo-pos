// Aturan layar Buka Shift & Tutup Shift. Cermin validasi server (internal/shift/service.go) agar
// kesalahan terlihat sebelum dikirim; server tetap yang menentukan.

import { formatRupiah, parseRupiah } from "./products.mjs";

// v: { registerId, openingCash } (string dari formulir).
export function validateOpen(v) {
  const errors = [];
  if (!/^[1-9]\d*$/.test(v.registerId.trim())) errors.push("Pilih mesin kasir.");
  if (parseRupiah(v.openingCash) === null) errors.push("Uang modal awal harus bilangan bulat rupiah 0 sampai 10.000.000.000.");
  return errors;
}

export function openPayload(v) {
  return { register_id: Number(v.registerId), opening_cash: parseRupiah(v.openingCash) };
}

export function validateClose(v) {
  return parseRupiah(v.closingCash) === null ? ["Uang di laci harus bilangan bulat rupiah 0 sampai 10.000.000.000."] : [];
}

export function closePayload(v) {
  return { closing_cash: parseRupiah(v.closingCash) };
}

// Selisih = uang di laci - seharusnya di laci. Mengembalikan teks dan warna; null bila belum ada angka sah.
export function describeDifference(difference) {
  if (!Number.isFinite(difference)) return null;
  if (difference === 0) return { text: "Pas", cls: "text-green-700" };
  const sign = difference > 0 ? "+" : "−";
  return { text: `${sign} ${formatRupiah(Math.abs(difference))}`, cls: "text-red-600" };
}

// Penjualan tunai = seharusnya di laci - modal awal (expected_cash dihitung server).
export const cashSales = (shift) => shift.expected_cash - shift.opening_cash;

// Mesin yang bisa dipilih untuk membuka shift: hanya yang aktif.
export const activeRegisters =(registers) => registers.filter((r) => r.active);

export function formatDateTime(iso, timeZone) {
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return "—";
  return d.toLocaleString("id-ID", { dateStyle: "medium", timeStyle: "short", timeZone });
}
