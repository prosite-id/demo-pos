import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import test from "node:test";

import {
  MAX_LINES, MAX_REFERENCE, STOCK_PAGE_SIZE, addReceiptLine, lastStockOffset, opnameDifference, opnamePayload, parseCount,
  parseUnitCost, receiptPayload, receiptTotal, removeReceiptLine, signed, stockQuery, stockStatus, updateReceiptLine,
  validateOpname, validateReceipt,
} from "../app/stock.mjs";

const product = { id: 7, sku: "KOP-001", name: "Kopi Susu", purchase_price: 6000 };
const line = (over = {}) => ({ productId: 7, sku: "KOP-001", name: "Kopi Susu", quantity: "10", unitCost: "6.000", ...over });

test("stockQuery: q dirapikan, low hanya bila true, offset tidak negatif", () => {
  assert.deepEqual(stockQuery(), { q: "", low: false, limit: STOCK_PAGE_SIZE, offset: 0 });
  assert.deepEqual(stockQuery({ q: "  kopi ", low: true, offset: 100 }), { q: "kopi", low: true, limit: STOCK_PAGE_SIZE, offset: 100 });
  assert.equal(stockQuery({ offset: -3 }).offset, 0);
});

test("lastStockOffset: halaman terakhir yang masih berisi", () => {
  assert.equal(lastStockOffset(0), 0);
  assert.equal(lastStockOffset(STOCK_PAGE_SIZE), 0);
  assert.equal(lastStockOffset(STOCK_PAGE_SIZE + 1), STOCK_PAGE_SIZE);
});

test("stockStatus: di bawah minimum, aman, atau tanpa minimum", () => {
  assert.deepEqual(stockStatus({ low: true, minimum: 10 }), { label: "Di bawah minimum", cls: "b-bad" });
  assert.deepEqual(stockStatus({ low: false, minimum: 10 }), { label: "Aman", cls: "b-ok" });
  assert.deepEqual(stockStatus({ low: false, minimum: 0 }), { label: "Tanpa minimum", cls: "" });
});

test("parseCount: bilangan bulat 0 sampai 1.000.000", () => {
  assert.equal(parseCount("0"), 0);
  assert.equal(parseCount(" 42 "), 42);
  assert.equal(parseCount("1000000"), 1_000_000);
  for (const bad of ["", "-1", "1.5", "1,5", "abc", "1000001", "1e3", "+5"]) assert.equal(parseCount(bad), null, bad);
});

test("parseUnitCost: rupiah bulat sampai 1 miliar, titik ribuan boleh", () => {
  assert.equal(parseUnitCost("62.000"), 62000);
  assert.equal(parseUnitCost("Rp 17.800"), 17800);
  assert.equal(parseUnitCost("0"), 0);
  assert.equal(parseUnitCost("1000000000"), 1_000_000_000);
  for (const bad of ["", "-5", "1.000.0", "1000000001", "abc", "12,5"]) assert.equal(parseUnitCost(bad), null, bad);
});

test("signed: tanda selisih", () => {
  assert.equal(signed(3), "+3");
  assert.equal(signed(-2), "−2");
  assert.equal(signed(0), "0");
});

test("baris penerimaan: produk sekali saja, harga awal dari harga beli master, bisa diubah dan dihapus", () => {
  const once = addReceiptLine([], product);
  assert.deepEqual(once, [{ productId: 7, sku: "KOP-001", name: "Kopi Susu", quantity: "", unitCost: "6000" }]);
  assert.equal(addReceiptLine(once, product), once, "produk yang sama tidak ditambah dua kali");
  assert.equal(addReceiptLine([], { ...product, purchase_price: undefined })[0].unitCost, "");
  const edited = updateReceiptLine(once, 7, { quantity: "12" });
  assert.equal(edited[0].quantity, "12");
  assert.equal(once[0].quantity, "", "daftar asli tidak berubah");
  assert.deepEqual(removeReceiptLine(edited, 7), []);
});

test("validateReceipt: formulir lengkap lolos", () => {
  assert.deepEqual(validateReceipt("SJ-1", [line()]), []);
  assert.deepEqual(validateReceipt("", [line({ unitCost: "0" })]), [], "harga beli 0 sah");
});

test("validateReceipt: barang, jumlah, harga, dan nomor surat jalan diperiksa", () => {
  assert.equal(validateReceipt("", []).length, 1);
  assert.equal(validateReceipt("", Array.from({ length: MAX_LINES + 1 }, (_, i) => line({ productId: i + 1 }))).length, 1);
  for (const quantity of ["", "0", "-1", "1,5", "1000001"]) assert.equal(validateReceipt("", [line({ quantity })]).length, 1, quantity);
  for (const unitCost of ["", "abc", "1000000001"]) assert.equal(validateReceipt("", [line({ unitCost })]).length, 1, unitCost);
  assert.equal(validateReceipt("x".repeat(MAX_REFERENCE + 1), [line()]).length, 1);
  assert.deepEqual(validateReceipt("x".repeat(MAX_REFERENCE), [line()]), []);
  assert.equal(validateReceipt("", [line({ quantity: "", unitCost: "" })]).length, 2, "tiap kesalahan dilaporkan");
});

test("receiptPayload: angka, bukan string; surat jalan dirapikan; tanpa supplier", () => {
  const body = receiptPayload("  SJ-9 ", [line(), line({ productId: 8, quantity: "3", unitCost: "17.800" })]);
  assert.deepEqual(body, {
    reference: "SJ-9",
    items: [{ product_id: 7, quantity: 10, unit_cost: 6000 }, { product_id: 8, quantity: 3, unit_cost: 17800 }],
  });
  assert.equal("supplier_id" in body, false);
});

test("receiptTotal: baris yang belum sah dihitung 0", () => {
  assert.equal(receiptTotal([line(), line({ productId: 8, quantity: "3", unitCost: "17.800" })]), 60000 + 53400);
  assert.equal(receiptTotal([line({ quantity: "" })]), 0);
  assert.equal(receiptTotal([]), 0);
});

const counts = (entries) => new Map(entries.map(([id, physical, name = `Barang ${id}`]) => [id, { name, system: 10, physical }]));

test("opnameDifference: fisik dikurangi sistem; null bila isian tidak sah", () => {
  assert.equal(opnameDifference(120, "118"), -2);
  assert.equal(opnameDifference(200, "203"), 3);
  assert.equal(opnameDifference(5, "5"), 0);
  assert.equal(opnameDifference(5, "0"), -5);
  assert.equal(opnameDifference(5, ""), null);
  assert.equal(opnameDifference(5, "x"), null);
});

test("validateOpname: butuh minimal satu isian; kolom kosong dilewati; isian tidak sah ditolak", () => {
  assert.equal(validateOpname(counts([])).length, 1);
  assert.equal(validateOpname(counts([[1, "  "]])).length, 1, "hanya spasi dianggap kosong");
  assert.deepEqual(validateOpname(counts([[1, "5"], [2, ""], [3, "0"]])), []);
  assert.equal(validateOpname(counts([[1, "5"], [2, "-1"]])).length, 1);
  assert.match(validateOpname(counts([[2, "abc", "Gula"]]))[0], /^Gula:/);
  assert.equal(validateOpname(counts(Array.from({ length: MAX_LINES + 1 }, (_, i) => [i + 1, "1"]))).length, 1);
});

test("opnamePayload: hanya baris terisi, jumlah fisik berupa angka (0 tetap dikirim)", () => {
  assert.deepEqual(opnamePayload(counts([[1, "5"], [2, ""], [3, " 0 "]])), {
    items: [{ product_id: 1, physical_quantity: 5 }, { product_id: 3, physical_quantity: 0 }],
  });
});

test("app.js menghubungkan layar stok, penerimaan, dan opname", () => {
  const app = readFileSync(new URL("../app/app.js", import.meta.url), "utf8");
  const html = readFileSync(new URL("../app/index.html", import.meta.url), "utf8");
  assert.match(app, /if \(id === "stok"\) openStock\(\)/);
  assert.match(app, /if \(id === "penerimaan-barang"\) openReceipt\(\)/);
  assert.match(app, /if \(id === "stok-opname"\) openOpname\(\)/);
  assert.match(app, /"receipt-form": submitReceipt/);
  assert.match(app, /"opname-form": submitOpname/);
  for (const id of ["stock-body", "stock-branch", "receipt-form", "receipt-body", "opname-form", "opname-body", "opname-done-body"]) {
    assert.match(html, new RegExp(`id="${id}"`), id);
  }
  assert.doesNotMatch(html, /id="po-ref"|id="cat-opname"/, "kolom mockup tanpa dukungan server sudah dihapus");
});
