import assert from "node:assert/strict";
import test from "node:test";

import {
  formatNumber, formatRupiah, newProductPayload, parseMinimum, parseRupiah, productPatch, validateProduct,
} from "../app/products.mjs";

const form = {
  sku: " kop-001 ", barcode: " 8991001 ", name: " Kopi Susu 250ml ", unit: " pcs ", category: " Minuman ",
  purchasePrice: "6.000", sellingPrice: "Rp 8.500", branchId: "", minimum: "",
};

test("rupiah: angka polos, titik ribuan, dan awalan Rp diterima; pecahan, minus, dan format ganjil ditolak", () => {
  assert.equal(parseRupiah("62000"), 62000);
  assert.equal(parseRupiah(" 62.000 "), 62000);
  assert.equal(parseRupiah("Rp 1.250.000"), 1250000);
  assert.equal(parseRupiah("0"), 0);
  for (const bad of ["", "  ", "abc", "-1", "6,5", "62.00", "1.2345", "1,000", "6.000,50", "1e3", "Rp"]) {
    assert.equal(parseRupiah(bad), null, JSON.stringify(bad));
  }
});

test("rupiah: batas atas 10 miliar seperti server", () => {
  assert.equal(parseRupiah("10000000000"), 10_000_000_000);
  assert.equal(parseRupiah("10000000001"), null);
});

test("format angka dan rupiah memakai titik ribuan", () => {
  assert.equal(formatNumber(62000), "62.000");
  assert.equal(formatNumber(0), "0");
  assert.equal(formatRupiah(1250000), "Rp 1.250.000");
  assert.equal(formatRupiah(undefined), "—");
});

test("stok minimum: bilangan bulat 0 sampai 1.000.000", () => {
  assert.equal(parseMinimum("0"), 0);
  assert.equal(parseMinimum(" 20 "), 20);
  assert.equal(parseMinimum("1000000"), 1_000_000);
  for (const bad of ["", "-1", "1.5", "1000001", "dua"]) assert.equal(parseMinimum(bad), null, JSON.stringify(bad));
});

test("produk baru yang sah dinormalisasi: SKU huruf besar, spasi dipangkas, harga jadi angka", () => {
  assert.deepEqual(validateProduct(form, true), []);
  assert.deepEqual(newProductPayload(form), {
    sku: "KOP-001", barcode: "8991001", name: "Kopi Susu 250ml", unit: "pcs", category: "Minuman",
    purchase_price: 6000, selling_price: 8500,
  });
});

test("barcode dan kategori boleh kosong; nama, satuan, SKU, dan harga wajib sah", () => {
  assert.deepEqual(validateProduct({ ...form, barcode: "", category: "" }, true), []);
  assert.equal(validateProduct({ ...form, sku: "" }, true).length, 1);
  assert.equal(validateProduct({ ...form, sku: "kop 1" }, true).length, 1);
  assert.equal(validateProduct({ ...form, sku: "X".repeat(51) }, true).length, 1);
  assert.equal(validateProduct({ ...form, barcode: "12 34" }, true).length, 1);
  assert.equal(validateProduct({ ...form, name: "  " }, true).length, 1);
  assert.equal(validateProduct({ ...form, name: "a".repeat(201) }, true).length, 1);
  assert.equal(validateProduct({ ...form, name: "ab\ncd" }, true).length, 1);
  assert.equal(validateProduct({ ...form, unit: "" }, true).length, 1);
  assert.equal(validateProduct({ ...form, unit: "u".repeat(21) }, true).length, 1);
  assert.equal(validateProduct({ ...form, category: "k".repeat(51) }, true).length, 1);
  assert.equal(validateProduct({ ...form, purchasePrice: "" }, true).length, 1, "harga kosong tidak diam-diam jadi 0");
  assert.equal(validateProduct({ ...form, sellingPrice: "-5" }, true).length, 1);
});

test("panjang dihitung dalam karakter, bukan byte (cocok dengan server)", () => {
  assert.deepEqual(validateProduct({ ...form, name: "é".repeat(200) }, true), []);
});

test("ubah produk: SKU tidak diperiksa dan tidak dikirim", () => {
  assert.deepEqual(validateProduct({ ...form, sku: "" }, false), []);
});

test("stok minimum per cabang: wajib sah bila cabang dipilih, dan butuh cabang bila diisi", () => {
  assert.deepEqual(validateProduct({ ...form, branchId: "2", minimum: "20" }, true), []);
  assert.deepEqual(validateProduct({ ...form, branchId: "2", minimum: "0" }, true), []);
  assert.equal(validateProduct({ ...form, branchId: "2", minimum: "" }, true).length, 1);
  assert.equal(validateProduct({ ...form, branchId: "2", minimum: "-3" }, true).length, 1);
  assert.equal(validateProduct({ ...form, branchId: "", minimum: "5" }, true).length, 1);
});

test("ubah produk mengirim hanya field yang berubah", () => {
  const original = {
    id: 7, sku: "KOP-001", barcode: "8991001", name: "Kopi Susu 250ml", unit: "pcs", category: "Minuman",
    purchase_price: 6000, selling_price: 8500, active: true,
  };
  assert.deepEqual(productPatch(original, form), {});
  assert.deepEqual(productPatch(original, { ...form, sellingPrice: "9.000" }), { selling_price: 9000 });
  assert.deepEqual(productPatch(original, { ...form, purchasePrice: "6500", name: "Kopi Susu" }), { name: "Kopi Susu", purchase_price: 6500 });
  assert.deepEqual(productPatch(original, { ...form, barcode: "" }), { barcode: "" }, "kosong = hapus barcode");
  assert.deepEqual(productPatch(original, { ...form, category: "" }), { category: "" });
  assert.deepEqual(productPatch(original, { ...form, unit: "dus" }), { unit: "dus" });
  assert.deepEqual(productPatch({ ...original, barcode: "", category: "" }, { ...form, barcode: "", category: "" }), {});
});

test("harga 0 sah dan terkirim sebagai 0, bukan dianggap kosong", () => {
  const original = { id: 7, sku: "A", barcode: "", name: "A", unit: "pcs", category: "", purchase_price: 100, selling_price: 200 };
  assert.deepEqual(productPatch(original, { ...form, barcode: "", category: "", name: "A", purchasePrice: "0", sellingPrice: "200" }), { purchase_price: 0 });
});
