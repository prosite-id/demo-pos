import assert from "node:assert/strict";
import test from "node:test";

import {
  MAX_ITEMS, MAX_QUANTITY, addToCart, cartCount, cartItems, cartTotal, cashShortcuts, changeFor, describeHeld,
  isBarcodeLike, lineTotal, paymentPayload, receiptLines, receiptPageCss, receiptPaperMm, removeFromCart, setQuantity, validatePayment,
} from "../app/sales.mjs";

const kopi = { id: 1, name: "Kopi Susu 250ml", selling_price: 8500 };
const mi = { id: 2, name: "Mi Instan Goreng", selling_price: 3500 };

test("keranjang: produk sama digabung, total = jumlah × harga jual master", () => {
  let cart = addToCart([], kopi, 2);
  cart = addToCart(cart, mi, 5);
  cart = addToCart(cart, kopi);
  assert.equal(cart.length, 2);
  assert.equal(cart[0].quantity, 3);
  assert.equal(lineTotal(cart[0]), 25500);
  assert.equal(cartTotal(cart), 25500 + 17500);
  assert.equal(cartCount(cart), 8);
});

test("keranjang: fungsi tidak mengubah keranjang lama", () => {
  const cart = addToCart([], kopi);
  addToCart(cart, kopi);
  setQuantity(cart, 1, 5);
  assert.equal(cart[0].quantity, 1);
});

test("keranjang: jumlah dibatasi 1..10.000 dan baris maksimal 200 (cermin server)", () => {
  let cart = addToCart([], kopi, MAX_QUANTITY);
  assert.equal(addToCart(cart, kopi)[0].quantity, MAX_QUANTITY);
  assert.equal(setQuantity(cart, 1, MAX_QUANTITY + 1), cart);
  assert.equal(setQuantity(cart, 1, 1.5), cart);
  assert.equal(setQuantity(cart, 1, -1), cart);
  assert.deepEqual(setQuantity(cart, 1, 0), []);
  assert.equal(setQuantity(cart, 1, 7)[0].quantity, 7);
  const full = Array.from({ length: MAX_ITEMS }, (_, i) => ({ product: { id: i + 100, selling_price: 1 }, quantity: 1 }));
  assert.equal(addToCart(full, kopi), full);
  assert.equal(addToCart(full, full[0].product)[0].quantity, 2);
});

test("keranjang: hapus baris; badan permintaan hanya product_id dan quantity (tanpa harga)", () => {
  const cart = addToCart(addToCart([], kopi, 2), mi);
  assert.deepEqual(removeFromCart(cart, 1).map((l) => l.product.id), [2]);
  assert.deepEqual(cartItems(cart), [{ product_id: 1, quantity: 2 }, { product_id: 2, quantity: 1 }]);
});

test("scan: teks mirip barcode (ada angka, 4-50 karakter sah) dicoba sebagai barcode; nama biasa tidak", () => {
  assert.equal(isBarcodeLike("8991001"), true);
  assert.equal(isBarcodeLike(" KOPI-001 "), true);
  assert.equal(isBarcodeLike("kopi susu"), false);
  assert.equal(isBarcodeLike("kopi"), false);
  assert.equal(isBarcodeLike("123"), false);
  assert.equal(isBarcodeLike(""), false);
});

test("pembayaran tunai: boleh lebih dari total, kurang ditolak", () => {
  assert.deepEqual(validatePayment({ method: "tunai", amount: "100.000", reference: "" }, 97375), []);
  assert.deepEqual(validatePayment({ method: "tunai", amount: "97375", reference: "" }, 97375), []);
  assert.equal(validatePayment({ method: "tunai", amount: "50.000", reference: "" }, 97375).length, 1);
  for (const bad of ["", "0", "-1", "abc", "1,5"]) {
    assert.equal(validatePayment({ method: "tunai", amount: bad, reference: "" }, 1000).length > 0, true, JSON.stringify(bad));
  }
});

test("pembayaran QRIS/transfer: nomor referensi wajib dan nominal tidak boleh melebihi total", () => {
  for (const method of ["qris", "transfer"]) {
    assert.deepEqual(validatePayment({ method, amount: "97.375", reference: "REF123" }, 97375), []);
    assert.equal(validatePayment({ method, amount: "97.375", reference: "  " }, 97375).length, 1);
    assert.equal(validatePayment({ method, amount: "100.000", reference: "REF123" }, 97375).length, 1);
    assert.equal(validatePayment({ method, amount: "97.375", reference: "x".repeat(101) }, 97375).length, 1);
  }
});

test("pembayaran: metode di luar tunai/qris/transfer ditolak", () => {
  assert.deepEqual(validatePayment({ method: "kartu", amount: "1000", reference: "x" }, 1000), ["Pilih metode pembayaran."]);
});

test("payload pembayaran: nominal angka, referensi dipangkas; tunai tanpa referensi tidak mengirimnya", () => {
  assert.deepEqual(paymentPayload({ method: "tunai", amount: "Rp 100.000", reference: "" }), { method: "tunai", amount: 100000 });
  assert.deepEqual(paymentPayload({ method: "qris", amount: "97.375", reference: " REF1 " }), { method: "qris", amount: 97375, reference: "REF1" });
});

test("kembalian: nominal dikurangi total; null bila kurang atau tidak sah", () => {
  assert.equal(changeFor(97375, "100.000"), 2625);
  assert.equal(changeFor(97375, "97.375"), 0);
  assert.equal(changeFor(97375, "50.000"), null);
  assert.equal(changeFor(97375, ""), null);
});

test("pecahan tunai: uang pas dulu, lalu pecahan yang lebih besar dari total, tanpa duplikat, maksimal 4", () => {
  assert.deepEqual(cashShortcuts(97375), [97375, 100000, 200000]);
  assert.deepEqual(cashShortcuts(8500), [8500, 20000, 50000, 100000]);
  assert.deepEqual(cashShortcuts(50000), [50000, 100000, 200000]);
  assert.deepEqual(cashShortcuts(500000), [500000]);
});

test("transaksi ditahan: ringkasan jam, jumlah item, nomor, dan total", () => {
  const sale = {
    number: "INV-0042", total: 54500, created_at: "2026-12-22T02:12:00Z",
    items: [{ quantity: 3, name: "A" }, { quantity: 1, name: "B" }],
  };
  assert.deepEqual(describeHeld(sale, "Asia/Jakarta"), { title: "Ditahan 09:12 · 4 item", number: "INV-0042", total: "Rp 54.500" });
  assert.equal(describeHeld({ ...sale, created_at: "rusak", items: undefined }).title, "Ditahan — · 0 item");
});

test("struk: baris barang, diskon, total, pembayaran bernomor referensi, dan kembalian dari server", () => {
  const sale = {
    subtotal: 102500, discount: 5125, total: 97375, change: 2625,
    items: [{ quantity: 2, name: "Kopi Susu 250ml", line_total: 17000 }],
    payments: [{ method: "tunai", amount: 97375, reference: "" }],
  };
  assert.deepEqual(receiptLines(sale), [
    { left: "2 Kopi Susu 250ml", right: "17.000" },
    { left: "Diskon", right: "-5.125", rule: true },
    { left: "TOTAL", right: "97.375", bold: true, rule: false },
    { left: "Tunai", right: "97.375" },
    { left: "Kembali", right: "2.625" },
  ]);
  const qris = receiptLines({ discount: 0, total: 8500, items: [], payments: [{ method: "qris", amount: 8500, reference: "R9" }] });
  assert.deepEqual(qris.slice(-2), [{ left: "QRIS", right: "8.500" }, { left: "  Ref: R9", right: "" }]);
  assert.equal(qris.some((r) => r.left === "Kembali"), false);
});

test("struk thermal: @page 58mm atau 80mm, nilai lain jatuh ke 80mm", () => {
  assert.equal(receiptPageCss(58), "@page { size: 58mm auto; margin: 0; }");
  assert.equal(receiptPageCss("80"), "@page { size: 80mm auto; margin: 0; }");
  for (const bad of [undefined, "", "abc", 57, "100mm; } body { display: none"]) assert.equal(receiptPaperMm(bad), 80);
  assert.equal(receiptPaperMm("58"), 58);
});
