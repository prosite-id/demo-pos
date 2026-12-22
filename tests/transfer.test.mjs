import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import test from "node:test";

import { MAX_LINES } from "../app/stock.mjs";
import {
  addTransferLine, destinationBranches, removeTransferLine, transferPayload, transferTotalQuantity, updateTransferLine,
  validateTransfer,
} from "../app/transfer.mjs";

const item = { product_id: 7, sku: "KOP-001", name: "Kopi Susu", quantity: 24 };
const line = (over = {}) => ({ productId: 7, sku: "KOP-001", name: "Kopi Susu", available: 24, quantity: "10", ...over });

test("destinationBranches: hanya cabang aktif selain cabang pengirim", () => {
  const branches = [{ id: 1, active: true }, { id: 2, active: true }, { id: 3, active: false }];
  assert.deepEqual(destinationBranches(branches, 1), [{ id: 2, active: true }]);
  assert.deepEqual(destinationBranches([{ id: 1, active: true }], 1), []);
});

test("baris transfer: produk sekali saja, membawa stok pengirim, bisa diubah dan dihapus", () => {
  const once = addTransferLine([], item);
  assert.deepEqual(once, [{ productId: 7, sku: "KOP-001", name: "Kopi Susu", available: 24, quantity: "" }]);
  assert.equal(addTransferLine(once, item), once, "produk yang sama tidak ditambah dua kali");
  const edited = updateTransferLine(once, 7, { quantity: "5" });
  assert.equal(edited[0].quantity, "5");
  assert.equal(once[0].quantity, "", "daftar asli tidak berubah");
  assert.deepEqual(removeTransferLine(edited, 7), []);
});

test("validateTransfer: formulir lengkap lolos, termasuk jumlah sama dengan seluruh stok", () => {
  assert.deepEqual(validateTransfer("2", 1, [line()]), []);
  assert.deepEqual(validateTransfer("2", 1, [line({ quantity: "24" })]), []);
});

test("validateTransfer: cabang tujuan wajib dan harus berbeda dari cabang asal", () => {
  for (const to of ["", " ", "0", "abc", "-1", "1.5"]) assert.deepEqual(validateTransfer(to, 1, [line()]), ["Pilih cabang tujuan."], to);
  assert.deepEqual(validateTransfer("1", 1, [line()]), ["Cabang tujuan harus berbeda dari cabang asal."]);
});

test("validateTransfer: barang, jumlah, dan batas stok diperiksa", () => {
  assert.equal(validateTransfer("2", 1, []).length, 1);
  assert.equal(validateTransfer("2", 1, Array.from({ length: MAX_LINES + 1 }, (_, i) => line({ productId: i + 1 }))).length, 1);
  for (const quantity of ["", "0", "-1", "1,5", "abc", "1000001"]) assert.equal(validateTransfer("2", 1, [line({ quantity })]).length, 1, quantity);
  const over = validateTransfer("2", 1, [line({ quantity: "25" })]);
  assert.equal(over.length, 1);
  assert.match(over[0], /^Kopi Susu: .*\(24\)/);
  assert.equal(validateTransfer("", 1, [line({ quantity: "" })]).length, 2, "tiap kesalahan dilaporkan");
});

test("transferPayload: angka bukan string, cabang asal tidak dikirim", () => {
  const body = transferPayload(" 2 ", [line(), line({ productId: 8, quantity: "3" })]);
  assert.deepEqual(body, { to_branch_id: 2, items: [{ product_id: 7, quantity: 10 }, { product_id: 8, quantity: 3 }] });
  assert.equal("from_branch_id" in body, false);
});

test("transferTotalQuantity: baris yang belum sah dihitung 0", () => {
  assert.equal(transferTotalQuantity([line(), line({ productId: 8, quantity: "3" })]), 13);
  assert.equal(transferTotalQuantity([line({ quantity: "" }), line({ productId: 8, quantity: "x" })]), 0);
  assert.equal(transferTotalQuantity([]), 0);
});

test("app.js menghubungkan layar transfer stok dan tidak lagi memakai mockup", () => {
  const app = readFileSync(new URL("../app/app.js", import.meta.url), "utf8");
  const html = readFileSync(new URL("../app/index.html", import.meta.url), "utf8");
  assert.match(app, /if \(id === "transfer-stok"\) openTransfer\(\)/);
  assert.match(app, /"transfer-form": submitTransfer/);
  assert.match(app, /"transfer-search": searchTransferItems/);
  assert.match(app, /api\.createTransfer\(transferPayload\(/);
  for (const id of ["transfer-form", "transfer-search", "transfer-body", "transfer-done", "dari", "ke", "ke-id", "transfer-submit"]) {
    assert.match(html, new RegExp(`id="${id}"`), id);
  }
  assert.doesNotMatch(html, /id="tf-barang"|id="tf-qty"|Cabang Baru \(segera dibuka\)/, "isian mockup sudah dihapus");
});
