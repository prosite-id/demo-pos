// Aturan layar Laporan & Ekspor (Owner). Cermin validasi server (internal/report/service.go) agar kesalahan
// terlihat sebelum dikirim; angka laporan selalu dihitung server, klien hanya menampilkan dan menurunkan margin.

import { formatNumber, formatRupiah } from "./products.mjs";
import { formatDate, isDate, todayWib } from "./promo.mjs";

export const MAX_REPORT_DAYS = 366; // rentang inklusif maksimal, sama dengan batas server

export const GROUP_BY = { day: "Per hari", branch: "Per cabang", product: "Per produk" };
export const EXPORT_FORMATS = { xlsx: "Excel", csv: "CSV" };

const DAY_MS = 24 * 3600e3;
const utcMs = (s) => Date.parse(`${s}T00:00:00Z`);

// Rentang awal: tanggal 1 bulan ini sampai hari ini (WIB). Server memotong hari menurut UTC (lihat docs/alur-layar.md).
export function defaultRange(now = new Date()) {
  const to = todayWib(now);
  return { from: `${to.slice(0, 8)}01`, to };
}

// v: { from, to } (string dari formulir). Mengembalikan daftar pesan galat.
export function validateReportRange(v) {
  const errors = [];
  const fromOk = isDate(v.from);
  const toOk = isDate(v.to);
  if (!fromOk) errors.push("Tanggal awal wajib diisi dengan tanggal yang sah.");
  if (!toOk) errors.push("Tanggal akhir wajib diisi dengan tanggal yang sah.");
  if (fromOk && toOk) {
    if (v.to < v.from) errors.push("Tanggal akhir tidak boleh sebelum tanggal awal.");
    else if (utcMs(v.to) - utcMs(v.from) >= MAX_REPORT_DAYS * DAY_MS) errors.push(`Rentang tanggal maksimal ${MAX_REPORT_DAYS} hari.`);
  }
  return errors;
}

// Parameter GET /api/reports/sales dan /export. branchId kosong/0 = semua cabang.
export const reportQuery = ({ from, to, branchId = 0, groupBy = "day" }) => ({
  from,
  to,
  branch_id: Number(branchId) || undefined,
  group_by: GROUP_BY[groupBy] ? groupBy : "day",
});

// Nama berkas unduhan, sama dengan yang dipakai server.
export const exportFilename = (from, to, format) => `laporan-penjualan-${from}_${to}.${format === "xlsx" ? "xlsx" : "csv"}`;

// Judul kolom penanda baris menurut pengelompokan.
export const labelHeaders = (groupBy) => (groupBy === "branch" ? ["Cabang"] : groupBy === "product" ? ["SKU", "Produk"] : ["Tanggal"]);

// Sel penanda baris: hari ditampilkan DD/MM/YYYY; produk = SKU dan nama.
export function rowLabels(groupBy, row) {
  if (groupBy === "product") return [row.key, row.label];
  if (groupBy === "branch") return [row.label];
  return [formatDate(row.label)];
}

// Margin laba kotor terhadap omzet bersih, mis. "23,5%"; "—" bila omzet nol.
export function marginLabel(row) {
  if (!row || !(row.net_sales > 0)) return "—";
  const pct = Math.round((row.gross_profit / row.net_sales) * 1000) / 10;
  return `${String(pct).replace(".", ",")}%`;
}

// Kartu ringkasan dari total laporan.
export const summaryCards = (t) => [
  { key: "net_sales", label: "Omzet bersih", value: formatRupiah(t.net_sales) },
  { key: "cogs", label: "HPP", value: formatRupiah(t.cogs) },
  { key: "gross_profit", label: "Laba kotor", value: formatRupiah(t.gross_profit), note: `Margin ${marginLabel(t)}`, negative: t.gross_profit < 0 },
  { key: "transactions", label: "Transaksi", value: formatNumber(t.transactions) },
];

// "01/12/2026 – 22/12/2026" atau satu tanggal bila sama.
export const reportPeriodLabel = (from, to) => (from === to ? formatDate(from) : `${formatDate(from)} – ${formatDate(to)}`);
