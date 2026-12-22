import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import test from "node:test";

import { createApi } from "../app/api.mjs";
import {
  ALERT_PREVIEW, alertLine, branchRows, branchStatus, dashboardAlertQuery, dashboardCards, dashboardReportQuery,
} from "../app/dashboard.mjs";
import { canAccess } from "../app/screens.mjs";

const report = {
  from: "2026-12-22",
  to: "2026-12-22",
  group_by: "branch",
  totals: { transactions: 86, gross_sales: 5_000_000, discount: 200_000, net_sales: 4_800_000, cogs: 3_700_000, gross_profit: 1_100_000 },
  rows: [{ key: "1", label: "Toko Utama", transactions: 86, net_sales: 4_800_000, cogs: 3_700_000, gross_profit: 1_100_000 }],
};
const branches = [
  { id: 2, code: "CB", name: "Cabang Baru", active: true },
  { id: 3, code: "LAMA", name: "Cabang Lama", active: false },
  { id: 1, code: "TU", name: "Toko Utama", active: true },
];

test("dashboardReportQuery: hari ini menurut WIB, dikelompokkan per cabang", () => {
  assert.deepEqual(dashboardReportQuery(new Date("2026-12-22T03:00:00Z")), { from: "2026-12-22", to: "2026-12-22", group_by: "branch" });
  assert.equal(dashboardReportQuery(new Date("2026-12-21T18:00:00Z")).from, "2026-12-22", "01.00 WIB sudah hari berikutnya");
});

test("dashboardAlertQuery membatasi ke barang paling kritis", () => {
  assert.deepEqual(dashboardAlertQuery(), { limit: ALERT_PREVIEW });
});

test("dashboardCards: omzet, transaksi, laba kotor, dan stok di bawah minimum", () => {
  const cards = dashboardCards(report, { items: [], total: 7 });
  assert.deepEqual(cards.map((c) => c.key), ["net_sales", "transactions", "gross_profit", "low_stock"]);
  assert.deepEqual(cards.map((c) => c.value), ["Rp 4.800.000", "86", "Rp 1.100.000", "7"]);
  assert.equal(cards[2].note, "Margin 22,9%");
  assert.equal(cards[3].negative, true);
  assert.equal(dashboardCards(report, { items: [], total: 0 })[3].negative, false);
});

test("dashboardCards: data yang gagal dimuat tampil '—', bukan nol", () => {
  const cards = dashboardCards(null, null);
  assert.deepEqual(cards.map((c) => c.value), ["—", "—", "—", "—"]);
  assert.ok(cards.every((c) => !c.negative));
  assert.equal(dashboardCards(report, null)[3].value, "—");
  assert.equal(dashboardCards(null, { items: [], total: 3 })[3].value, "3");
});

test("dashboardCards: rugi ditandai", () => {
  const loss = { totals: { ...report.totals, gross_profit: -500 } };
  assert.equal(dashboardCards(loss, null)[2].negative, true);
});

test("branchStatus diturunkan dari penjualan hari ini, bukan jadwal buka toko", () => {
  assert.deepEqual(branchStatus({ active: true }, { transactions: 3 }), { label: "Ada penjualan", cls: "b-ok" });
  assert.deepEqual(branchStatus({ active: true }, undefined), { label: "Belum ada penjualan", cls: "" });
  assert.deepEqual(branchStatus({ active: true }, { transactions: 0 }), { label: "Belum ada penjualan", cls: "" });
  assert.deepEqual(branchStatus({ active: false }, { transactions: 3 }), { label: "Nonaktif", cls: "b-bad" });
});

test("branchRows: semua cabang tampil, aktif dulu lalu omzet terbesar; cabang tanpa penjualan bernilai 0", () => {
  const rows = branchRows(branches, report);
  assert.deepEqual(rows.map((r) => r.name), ["Toko Utama", "Cabang Baru", "Cabang Lama"]);
  assert.deepEqual(rows.map((r) => r.netSales), [4_800_000, 0, 0]);
  assert.deepEqual(rows.map((r) => r.transactions), [86, 0, 0]);
  assert.deepEqual(rows.map((r) => r.status.label), ["Ada penjualan", "Belum ada penjualan", "Nonaktif"]);
});

test("branchRows: laporan gagal dimuat mengosongkan angka dan tidak menebak status cabang aktif", () => {
  const rows = branchRows(branches, null);
  assert.ok(rows.every((r) => r.netSales === null && r.transactions === null));
  assert.equal(rows.find((r) => r.id === 1).status.label, "—");
  assert.equal(rows.find((r) => r.id === 3).status.label, "Nonaktif");
});

test("branchRows tidak mengubah daftar masukan", () => {
  const copy = JSON.stringify(branches);
  branchRows(branches, report);
  assert.equal(JSON.stringify(branches), copy);
});

test("alertLine: cabang, SKU dan nama, stok terhadap minimum", () => {
  const a = { branch_name: "Toko Utama", sku: "KOP-001", name: "Kopi Susu", unit: "pcs", quantity: 2, minimum: 1200, shortage: 1198 };
  assert.deepEqual(alertLine(a), { branch: "Toko Utama", product: "KOP-001 · Kopi Susu", stock: "2 / min 1.200 pcs" });
  assert.equal(alertLine({ ...a, unit: undefined }).stock, "2 / min 1.200");
});

test("hanya Owner yang boleh membuka dashboard", () => {
  assert.equal(canAccess("owner", "dashboard"), true);
  assert.equal(canAccess("kepala_toko", "dashboard"), false);
  assert.equal(canAccess("kasir", "dashboard"), false);
});

test("klien API: alamat peringatan stok; parameter kosong tidak dikirim", async () => {
  const calls = [];
  const store = new Map([["pos-modern-session", JSON.stringify({ token: "t", expiresAt: new Date(Date.now() + 3600e3).toISOString(), user: { id: 1, role: "owner" } })]]);
  const storage = { getItem: (k) => store.get(k) ?? null, setItem: (k, v) => store.set(k, v), removeItem: (k) => store.delete(k) };
  const api = createApi({
    storage,
    base: "http://x",
    fetchFn: async (url, init) => {
      calls.push(`${init.method} ${url.replace("http://x", "")} ${init.headers.Authorization}`);
      return { ok: true, status: 200, json: async () => ({ items: [], total: 0 }) };
    },
  });
  await api.listStockAlerts(dashboardAlertQuery());
  await api.listStockAlerts({ branch_id: 2, limit: 10, offset: 10 });
  assert.deepEqual(calls, ["GET /api/stock/alerts?limit=5 Bearer t", "GET /api/stock/alerts?branch_id=2&limit=10&offset=10 Bearer t"]);
});

test("layar terhubung: pemuat, tombol muat ulang, dan elemen HTML tersedia; mockup lama dihapus", () => {
  const app = readFileSync(new URL("../app/app.js", import.meta.url), "utf8");
  const html = readFileSync(new URL("../app/index.html", import.meta.url), "utf8");
  assert.match(app, /if \(id === "dashboard"\) loadDashboard\(\)/);
  assert.match(app, /#dash-refresh/);
  assert.match(app, /api\.getSalesReport\(query\)/);
  assert.match(app, /api\.listStockAlerts\(dashboardAlertQuery\(\)\)/);
  assert.match(app, /api\.listBranches\(\)/);
  for (const id of ["dash-refresh", "dash-period", "dash-msg", "dash-cards", "dash-branches", "dash-alerts"]) {
    assert.match(html, new RegExp(`id="${id}"`), id);
  }
  assert.doesNotMatch(html, /Rp 4,8 jt|Cabang Baru<\/td>|Belum buka/, "data contoh mockup sudah dihapus");
});
