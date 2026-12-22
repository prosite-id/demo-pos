import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import test from "node:test";

import { createApi } from "../app/api.mjs";
import {
  formatDate, isDate, matchPromoProduct, newPromoPayload, parsePromoValue, promoPatch, promoPeriodLabel, promoQuery,
  promoStatus, promoValueLabel, todayWib, validatePromo,
} from "../app/promo.mjs";
import { canAccess } from "../app/screens.mjs";

const form = (over = {}) => ({ name: "Promo Akhir Tahun", type: "persen", value: "5", start: "2026-12-01", end: "2026-12-31", ...over });
const promo = (over = {}) => ({
  id: 3, name: "Promo Akhir Tahun", type: "persen", value: 5, product_id: null, branch_id: null,
  start_date: "2026-12-01", end_date: "2026-12-31", active: true, ...over,
});

test("isDate: hanya tanggal kalender sah berformat YYYY-MM-DD", () => {
  assert.equal(isDate("2026-12-31"), true);
  assert.equal(isDate("2028-02-29"), true, "tahun kabisat");
  assert.equal(isDate("2026-02-29"), false);
  assert.equal(isDate("2026-02-30"), false);
  assert.equal(isDate("2026-13-01"), false);
  assert.equal(isDate("31/12/2026"), false);
  assert.equal(isDate(""), false);
});

test("todayWib dan formatDate", () => {
  assert.equal(todayWib(new Date("2026-12-21T17:30:00Z")), "2026-12-22", "17.30 UTC sudah esok hari di WIB");
  assert.equal(todayWib(new Date("2026-12-21T16:59:00Z")), "2026-12-21");
  assert.equal(formatDate("2026-12-31"), "31/12/2026");
  assert.equal(formatDate("bukan tanggal"), "bukan tanggal");
});

test("parsePromoValue: persen 1-100 bulat; nominal rupiah bulat 1-10 miliar", () => {
  assert.equal(parsePromoValue("persen", "5"), 5);
  assert.equal(parsePromoValue("persen", " 100 "), 100);
  assert.equal(parsePromoValue("persen", "0"), null);
  assert.equal(parsePromoValue("persen", "101"), null);
  assert.equal(parsePromoValue("persen", "2,5"), null);
  assert.equal(parsePromoValue("persen", ""), null);
  assert.equal(parsePromoValue("nominal", "2.500"), 2500);
  assert.equal(parsePromoValue("nominal", "Rp 1000"), 1000);
  assert.equal(parsePromoValue("nominal", "10000000000"), 10_000_000_000);
  assert.equal(parsePromoValue("nominal", "10000000001"), null);
  assert.equal(parsePromoValue("nominal", "0"), null);
  assert.equal(parsePromoValue("nominal", "-5"), null);
  assert.equal(parsePromoValue("lainnya", "5"), null);
});

test("validatePromo: formulir lengkap lolos; nama, jenis, nilai, dan periode diperiksa", () => {
  assert.deepEqual(validatePromo(form()), []);
  assert.deepEqual(validatePromo(form({ start: "2026-12-31", end: "2026-12-31" })), [], "sehari penuh diizinkan");
  assert.match(validatePromo(form({ name: "  " }))[0], /Nama promo wajib/);
  assert.match(validatePromo(form({ name: "x".repeat(201) }))[0], /Nama promo wajib/);
  assert.deepEqual(validatePromo(form({ name: "😀".repeat(200) })), [], "dihitung per karakter");
  assert.match(validatePromo(form({ type: "" }))[0], /jenis promo/);
  assert.match(validatePromo(form({ value: "150" }))[0], /persen harus bilangan bulat 1 sampai 100/);
  assert.match(validatePromo(form({ type: "nominal", value: "0" }))[0], /nominal harus bilangan bulat rupiah/);
  assert.match(validatePromo(form({ start: "" }))[0], /mulai wajib/);
  assert.match(validatePromo(form({ end: "2026-02-30" }))[0], /selesai wajib/);
  assert.deepEqual(validatePromo(form({ start: "2026-12-31", end: "2026-12-01" })), ["Tanggal selesai tidak boleh sebelum tanggal mulai."]);
});

test("newPromoPayload: cakupan kosong dikirim null (semua produk/cabang); nilai angka", () => {
  assert.deepEqual(newPromoPayload(form({ name: "  Promo Kopi " })), {
    name: "Promo Kopi", type: "persen", value: 5, product_id: null, branch_id: null, start_date: "2026-12-01", end_date: "2026-12-31",
  });
  const scoped = newPromoPayload(form({ type: "nominal", value: "2.500" }), { productId: 7, branchId: 2 });
  assert.equal(scoped.value, 2500);
  assert.equal(scoped.product_id, 7);
  assert.equal(scoped.branch_id, 2);
});

test("promoPatch: hanya kolom yang berubah; tanpa perubahan = objek kosong", () => {
  assert.deepEqual(promoPatch(promo(), form()), {});
  assert.deepEqual(promoPatch(promo(), form({ name: " Promo Natal ", value: "10" })), { name: "Promo Natal", value: 10 });
  assert.deepEqual(promoPatch(promo(), form({ type: "nominal", value: "5" })), { type: "nominal" }, "nilai sama tidak dikirim ulang");
  assert.deepEqual(promoPatch(promo(), form({ type: "nominal", value: "1.000" })), { type: "nominal", value: 1000 });
  assert.deepEqual(promoPatch(promo(), form({ end: "2027-01-05" })), { end_date: "2027-01-05" });
  assert.equal("product_id" in promoPatch(promo({ product_id: 4 }), form()), false, "cakupan tidak bisa diganti");
});

test("promoStatus: nonaktif, terjadwal, aktif, berakhir (batas inklusif)", () => {
  assert.equal(promoStatus(promo({ active: false }), "2026-12-15").key, "nonaktif");
  assert.equal(promoStatus(promo(), "2026-11-30").key, "terjadwal");
  assert.equal(promoStatus(promo(), "2026-12-01").key, "aktif", "hari mulai termasuk");
  assert.equal(promoStatus(promo(), "2026-12-31").key, "aktif", "hari selesai termasuk");
  assert.equal(promoStatus(promo(), "2027-01-01").key, "berakhir");
  assert.equal(promoStatus(promo({ active: false }), "2027-02-01").key, "nonaktif", "nonaktif mengalahkan periode");
  assert.equal(promoStatus(promo(), "2026-12-15").cls, "b-ok");
});

test("label nilai dan periode", () => {
  assert.equal(promoValueLabel(promo()), "5%");
  assert.equal(promoValueLabel(promo({ type: "nominal", value: 2500 })), "Rp 2.500 / satuan");
  assert.equal(promoPeriodLabel(promo()), "01/12/2026 – 31/12/2026");
  assert.equal(promoPeriodLabel(promo({ end_date: "2026-12-01" })), "01/12/2026");
});

test("matchPromoProduct: SKU atau barcode persis, tunggal", () => {
  const products = [{ id: 1, sku: "KOP-001", barcode: "899123" }, { id: 2, sku: "TEH-001", barcode: "" }];
  assert.equal(matchPromoProduct(products, "kop-001")?.id, 1, "SKU tidak peka huruf besar");
  assert.equal(matchPromoProduct(products, " 899123 ")?.id, 1);
  assert.equal(matchPromoProduct(products, "KOP"), null, "bukan kecocokan persis");
  assert.equal(matchPromoProduct(products, ""), null);
  assert.equal(matchPromoProduct([{ id: 1, sku: "A", barcode: "A" }], "A")?.id, 1, "SKU dan barcode sama pada satu produk tetap tunggal");
  assert.equal(matchPromoProduct([{ id: 1, sku: "A", barcode: "B" }, { id: 2, sku: "B", barcode: "A" }], "A"), null, "dua produk berbeda cocok: ambigu");
  assert.equal(matchPromoProduct([{ id: 1, sku: "A", barcode: "" }, { id: 2, sku: "X", barcode: "A" }], "A"), null, "ambigu");
});

test("promoQuery: halaman 50, offset tidak negatif", () => {
  assert.deepEqual(promoQuery({ offset: 50 }), { limit: 50, offset: 50 });
  assert.deepEqual(promoQuery({ offset: -1 }), { limit: 50, offset: 0 });
  assert.deepEqual(promoQuery(), { limit: 50, offset: 0 });
});

test("hanya Owner yang boleh membuka layar promo", () => {
  assert.equal(canAccess("owner", "promo"), true);
  assert.equal(canAccess("kepala_toko", "promo"), false);
  assert.equal(canAccess("kasir", "promo"), false);
});

function apiFor() {
  const calls = [];
  const store = new Map([["pos-modern-session", JSON.stringify({ token: "t", expiresAt: new Date(Date.now() + 3600e3).toISOString(), user: { id: 1, role: "owner" } })]]);
  const storage = { getItem: (k) => store.get(k) ?? null, setItem: (k, v) => store.set(k, v), removeItem: (k) => store.delete(k) };
  const api = createApi({
    storage,
    base: "http://x",
    fetchFn: async (url, init) => {
      calls.push({ method: init.method, path: url.replace("http://x", ""), body: init.body && JSON.parse(init.body) });
      return { ok: true, status: 200, json: async () => ({}) };
    },
  });
  return { api, calls };
}

test("klien API: alamat dan badan permintaan promo", async () => {
  const { api, calls } = apiFor();
  await api.listPromos({ limit: 50, offset: 0 });
  await api.createPromo(newPromoPayload(form()));
  await api.updatePromo(3, { value: 10 });
  await api.setPromoActive(3, false);
  await api.setPromoActive(3, true);
  await api.getProduct(7);
  assert.deepEqual(
    calls.map((c) => `${c.method} ${c.path}`),
    [
      "GET /api/promos?limit=50&offset=0",
      "POST /api/promos",
      "PATCH /api/promos/3",
      "POST /api/promos/3/deactivate",
      "POST /api/promos/3/activate",
      "GET /api/products/7",
    ],
  );
  assert.equal(calls[1].body.product_id, null);
  assert.deepEqual(calls[2].body, { value: 10 });
});

test("layar terhubung: dispatcher, formulir, dan elemen HTML tersedia; mockup lama dihapus", () => {
  const app = readFileSync(new URL("../app/app.js", import.meta.url), "utf8");
  const html = readFileSync(new URL("../app/index.html", import.meta.url), "utf8");
  assert.match(app, /if \(id === "promo"\) openPromos\(\)/);
  assert.match(app, /"promo-form": savePromo/);
  assert.match(app, /api\.createPromo\(payload\)/);
  assert.match(app, /api\.setPromoActive\(promo\.id, action === "activate"\)/);
  for (const id of [
    "promo-body", "promo-add", "promo-form", "promo-nama", "promo-jenis", "promo-nilai", "promo-mulai", "promo-akhir",
    "promo-cabang", "promo-produk", "promo-save", "promo-cancel", "promo-prev", "promo-next", "promo-msg", "promo-form-error",
  ]) {
    assert.match(html, new RegExp(`id="${id}"`), id);
  }
  assert.doesNotMatch(html, /Promo Akhir Tahun · 5% semua barang|Beli 2 Kopi Susu/, "data contoh mockup sudah dihapus");
});
