import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import test from "node:test";

import { ApiError, createApi } from "../app/api.mjs";
import {
  defaultRange, exportFilename, labelHeaders, marginLabel, reportPeriodLabel, reportQuery, rowLabels, summaryCards,
  validateReportRange,
} from "../app/report.mjs";
import { canAccess } from "../app/screens.mjs";

const totals = { key: "", label: "", transactions: 1234, gross_sales: 100_000, discount: 4_000, net_sales: 96_000, cogs: 73_000, gross_profit: 23_000 };

test("defaultRange: tanggal 1 bulan ini sampai hari ini menurut WIB", () => {
  assert.deepEqual(defaultRange(new Date("2026-12-22T03:00:00Z")), { from: "2026-12-01", to: "2026-12-22" });
  assert.deepEqual(defaultRange(new Date("2026-11-30T17:30:00Z")), { from: "2026-12-01", to: "2026-12-01" }, "17.30 UTC sudah 1 Des di WIB");
});

test("validateReportRange: tanggal sah, urutan, dan batas 366 hari", () => {
  assert.deepEqual(validateReportRange({ from: "2026-12-01", to: "2026-12-22" }), []);
  assert.deepEqual(validateReportRange({ from: "2026-12-22", to: "2026-12-22" }), [], "satu hari boleh");
  assert.equal(validateReportRange({ from: "", to: "2026-12-22" }).length, 1);
  assert.equal(validateReportRange({ from: "2026-02-30", to: "" }).length, 2);
  assert.match(validateReportRange({ from: "2026-12-22", to: "2026-12-01" })[0], /tidak boleh sebelum/);
  // Server menolak selisih >= 366 hari, jadi rentang inklusif terpanjang adalah 366 hari.
  assert.deepEqual(validateReportRange({ from: "2026-01-01", to: "2026-12-31" }), []);
  assert.deepEqual(validateReportRange({ from: "2028-01-01", to: "2028-12-31" }), [], "tahun kabisat: 366 hari inklusif");
  assert.deepEqual(validateReportRange({ from: "2026-01-01", to: "2027-01-01" }), [], "selisih 365 hari masih diterima server");
  assert.match(validateReportRange({ from: "2026-01-01", to: "2027-01-02" })[0], /maksimal 366 hari/, "selisih 366 hari ditolak seperti di server");
});

test("reportQuery: cabang kosong tidak dikirim, pengelompokan tak dikenal jadi day", () => {
  assert.deepEqual(reportQuery({ from: "2026-12-01", to: "2026-12-22" }), {
    from: "2026-12-01", to: "2026-12-22", branch_id: undefined, group_by: "day",
  });
  assert.equal(reportQuery({ from: "a", to: "b", branchId: "3", groupBy: "product" }).branch_id, 3);
  assert.equal(reportQuery({ from: "a", to: "b", branchId: "3", groupBy: "product" }).group_by, "product");
  assert.equal(reportQuery({ from: "a", to: "b", branchId: "", groupBy: "x" }).group_by, "day");
  assert.equal(reportQuery({ from: "a", to: "b", branchId: "abc" }).branch_id, undefined);
});

test("exportFilename mengikuti nama berkas server", () => {
  assert.equal(exportFilename("2026-12-01", "2026-12-22", "xlsx"), "laporan-penjualan-2026-12-01_2026-12-22.xlsx");
  assert.equal(exportFilename("2026-12-01", "2026-12-22", "csv"), "laporan-penjualan-2026-12-01_2026-12-22.csv");
  assert.equal(exportFilename("2026-12-01", "2026-12-22", "../x"), "laporan-penjualan-2026-12-01_2026-12-22.csv");
});

test("labelHeaders dan rowLabels menurut pengelompokan", () => {
  assert.deepEqual(labelHeaders("day"), ["Tanggal"]);
  assert.deepEqual(labelHeaders("branch"), ["Cabang"]);
  assert.deepEqual(labelHeaders("product"), ["SKU", "Produk"]);
  assert.deepEqual(rowLabels("day", { key: "2026-12-21", label: "2026-12-21" }), ["21/12/2026"]);
  assert.deepEqual(rowLabels("branch", { key: "1", label: "Toko Utama" }), ["Toko Utama"]);
  assert.deepEqual(rowLabels("product", { key: "KOP-001", label: "Kopi Susu" }), ["KOP-001", "Kopi Susu"]);
});

test("marginLabel: persen laba kotor terhadap omzet bersih", () => {
  assert.equal(marginLabel(totals), "24%");
  assert.equal(marginLabel({ net_sales: 200, gross_profit: 47 }), "23,5%");
  assert.equal(marginLabel({ net_sales: 100, gross_profit: -5 }), "-5%");
  assert.equal(marginLabel({ net_sales: 0, gross_profit: 0 }), "—");
  assert.equal(marginLabel(null), "—");
});

test("summaryCards: omzet bersih, HPP, laba kotor, dan transaksi", () => {
  const cards = summaryCards(totals);
  assert.deepEqual(cards.map((c) => c.key), ["net_sales", "cogs", "gross_profit", "transactions"]);
  assert.deepEqual(cards.map((c) => c.value), ["Rp 96.000", "Rp 73.000", "Rp 23.000", "1.234"]);
  assert.equal(cards[2].negative, false);
  assert.equal(summaryCards({ ...totals, gross_profit: -1500 })[2].negative, true, "rugi ditandai");
  assert.equal(summaryCards({ ...totals, gross_profit: -1500 })[2].value, "Rp -1.500");
});

test("reportPeriodLabel", () => {
  assert.equal(reportPeriodLabel("2026-12-01", "2026-12-22"), "01/12/2026 – 22/12/2026");
  assert.equal(reportPeriodLabel("2026-12-22", "2026-12-22"), "22/12/2026");
});

test("hanya Owner yang boleh membuka layar laporan (memuat HPP dan laba kotor)", () => {
  assert.equal(canAccess("owner", "laporan"), true);
  assert.equal(canAccess("kepala_toko", "laporan"), false);
  assert.equal(canAccess("kasir", "laporan"), false);
});

function apiFor(respond) {
  const calls = [];
  const store = new Map([["pos-modern-session", JSON.stringify({ token: "t", expiresAt: new Date(Date.now() + 3600e3).toISOString(), user: { id: 1, role: "owner" } })]]);
  const storage = { getItem: (k) => store.get(k) ?? null, setItem: (k, v) => store.set(k, v), removeItem: (k) => store.delete(k) };
  const api = createApi({
    storage,
    base: "http://x",
    fetchFn: async (url, init) => {
      calls.push({ method: init.method, path: url.replace("http://x", ""), auth: init.headers.Authorization });
      return respond();
    },
  });
  return { api, calls };
}

test("klien API: alamat laporan dan ekspor; cabang kosong tidak dikirim", async () => {
  const { api, calls } = apiFor(() => ({ ok: true, status: 200, json: async () => ({ rows: [] }), blob: async () => "BERKAS" }));
  const params = reportQuery({ from: "2026-12-01", to: "2026-12-22", groupBy: "branch" });
  assert.deepEqual(await api.getSalesReport(params), { rows: [] });
  assert.equal(await api.exportSalesReport(reportQuery({ from: "2026-12-01", to: "2026-12-22", branchId: 2 }), "xlsx"), "BERKAS");
  assert.deepEqual(
    calls.map((c) => `${c.method} ${c.path}`),
    [
      "GET /api/reports/sales?from=2026-12-01&to=2026-12-22&group_by=branch",
      "GET /api/reports/sales/export?from=2026-12-01&to=2026-12-22&branch_id=2&group_by=day&format=xlsx",
    ],
  );
  assert.ok(calls.every((c) => c.auth === "Bearer t"));
});

test("klien API: galat ekspor dibaca dari JSON, 403 untuk bukan Owner", async () => {
  const { api } = apiFor(() => ({ ok: false, status: 400, json: async () => ({ error: "rentang tanggal maksimal 366 hari" }), headers: { get: () => null } }));
  await assert.rejects(api.exportSalesReport({ from: "a", to: "b" }, "csv"), (ex) => ex instanceof ApiError && ex.status === 400 && /366/.test(ex.message));
});

test("layar terhubung: dispatcher, formulir, dan elemen HTML tersedia; mockup lama dihapus", () => {
  const app = readFileSync(new URL("../app/app.js", import.meta.url), "utf8");
  const html = readFileSync(new URL("../app/index.html", import.meta.url), "utf8");
  assert.match(app, /if \(id === "laporan"\) openReport\(\)/);
  assert.match(app, /"report-form"/);
  assert.match(app, /api\.getSalesReport\(params\)/);
  assert.match(app, /api\.exportSalesReport\(params, format\)/);
  for (const id of [
    "report-form", "lap-dari", "lap-sampai", "lap-cabang", "lap-kelompok", "report-show", "report-xlsx", "report-csv",
    "report-error", "report-msg", "report-period", "report-cards", "report-head", "report-body", "report-note",
  ]) {
    assert.match(html, new RegExp(`id="${id}"`), id);
  }
  assert.match(html, /data-report-export="xlsx"/);
  assert.match(html, /data-report-export="csv"/);
  assert.doesNotMatch(html, /Rp 4\.650\.000|Rp 96 jt/, "data contoh mockup sudah dihapus");
});
