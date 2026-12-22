// Aturan layar Dashboard Semua Cabang (Owner). Server belum punya endpoint dashboard khusus, jadi layar ini
// menyusun data dari endpoint yang ada: laporan per cabang (hari ini), daftar cabang, dan peringatan stok.
// Semua angka dihitung server; klien hanya menggabungkan dan menampilkan.

import { formatNumber, formatRupiah } from "./products.mjs";
import { marginLabel } from "./report.mjs";
import { todayWib } from "./promo.mjs";

export const ALERT_PREVIEW = 5; // jumlah barang paling kritis yang ditampilkan

// Parameter GET /api/reports/sales untuk hari ini (WIB), per cabang. Server memotong hari menurut UTC.
export const dashboardReportQuery = (now = new Date()) => {
  const today = todayWib(now);
  return { from: today, to: today, group_by: "branch" };
};

// Parameter GET /api/stock/alerts: hanya barang paling kritis; total tetap jumlah seluruh peringatan.
export const dashboardAlertQuery = () => ({ limit: ALERT_PREVIEW });

// report: jawaban laporan atau null (gagal dimuat); alerts: jawaban peringatan stok atau null.
// Kartu yang datanya gagal dimuat menampilkan "—" agar tidak dikira nol.
export function dashboardCards(report, alerts) {
  const t = report?.totals;
  const low = alerts ? alerts.total : null;
  return [
    { key: "net_sales", label: "Omzet hari ini", value: t ? formatRupiah(t.net_sales) : "—" },
    { key: "transactions", label: "Transaksi", value: t ? formatNumber(t.transactions) : "—" },
    {
      key: "gross_profit", label: "Laba kotor", value: t ? formatRupiah(t.gross_profit) : "—",
      note: t ? `Margin ${marginLabel(t)}` : "", negative: Boolean(t) && t.gross_profit < 0,
    },
    { key: "low_stock", label: "Stok di bawah minimum", value: low === null ? "—" : formatNumber(low), negative: low > 0 },
  ];
}

// Status cabang pada hari ini. Server tidak punya data "buka/tutup toko", jadi statusnya diturunkan dari penjualan.
export function branchStatus(branch, row) {
  if (!branch.active) return { label: "Nonaktif", cls: "b-bad" };
  if (row && row.transactions > 0) return { label: "Ada penjualan", cls: "b-ok" };
  return { label: "Belum ada penjualan", cls: "" };
}

// branches: GET /api/branches; report: laporan group_by=branch atau null. Cabang aktif lebih dulu, lalu menurut
// omzet terbesar, lalu nama. Bila laporan gagal dimuat, angka dikosongkan (null) dan status tidak ditebak.
export function branchRows(branches, report) {
  const byBranch = new Map((report?.rows ?? []).map((r) => [String(r.key), r]));
  return branches
    .map((b) => {
      const r = byBranch.get(String(b.id));
      return {
        id: b.id,
        name: b.name,
        netSales: report ? (r?.net_sales ?? 0) : null,
        transactions: report ? (r?.transactions ?? 0) : null,
        status: report ? branchStatus(b, r) : b.active ? { label: "—", cls: "" } : branchStatus(b, null),
        active: b.active,
      };
    })
    .sort((a, b) => Number(b.active) - Number(a.active) || (b.netSales ?? 0) - (a.netSales ?? 0) || a.name.localeCompare(b.name, "id"));
}

// Baris barang paling kritis dari GET /api/stock/alerts.
export const alertLine = (a) => ({
  branch: a.branch_name,
  product: `${a.sku} · ${a.name}`,
  stock: `${formatNumber(a.quantity)} / min ${formatNumber(a.minimum)} ${a.unit ?? ""}`.trim(),
});
