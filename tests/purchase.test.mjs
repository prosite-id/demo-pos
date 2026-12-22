import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import test from "node:test";

import { createApi } from "../app/api.mjs";
import {
  activeSuppliers, canCancelPurchase, canReceivePurchase, canSendPurchase, lastPageStart, newSupplierPayload,
  purchaseLinesTotal, purchasePayload, purchaseQuery, purchaseReceiptPayload, purchaseReceiptTotal, purchaseStatusClass,
  purchaseStatusLabel, receiveLinesFromPurchase, receivedLines, supplierPatch, supplierQuery, validatePurchase,
  validatePurchaseReceipt, validateSupplier,
} from "../app/purchase.mjs";

const form = (over = {}) => ({ name: "PT Sumber Pangan", phone: "0812-0000-1111", address: "Jl. Mawar 1", ...over });
const line = (over = {}) => ({ productId: 7, sku: "BRS-5", name: "Beras 5kg", quantity: "30", unitCost: "62000", ...over });
const ctx = (over = {}) => ({ supplierId: "3", branchId: "", needsBranch: false, send: false, ...over });

test("validateSupplier: hanya nama yang wajib, batas panjang mengikuti server", () => {
  assert.deepEqual(validateSupplier(form()), []);
  assert.deepEqual(validateSupplier(form({ phone: "", address: "" })), []);
  assert.deepEqual(validateSupplier(form({ name: "   " })), ["Nama supplier wajib diisi."]);
  assert.match(validateSupplier(form({ name: "x".repeat(201) }))[0], /maksimal 200/);
  assert.match(validateSupplier(form({ phone: "1".repeat(31) }))[0], /maksimal 30/);
  assert.match(validateSupplier(form({ address: "a".repeat(501) }))[0], /maksimal 500/);
  assert.deepEqual(validateSupplier(form({ name: "😀".repeat(200) })), [], "dihitung per karakter, bukan per unit UTF-16");
});

test("newSupplierPayload dan supplierPatch: spasi dipangkas, hanya kolom berubah yang dikirim", () => {
  assert.deepEqual(newSupplierPayload(form({ name: "  CV Jaya ", phone: " 0813 " })), {
    name: "CV Jaya", phone: "0813", address: "Jl. Mawar 1",
  });
  const original = { id: 1, name: "PT Sumber Pangan", phone: "0812-0000-1111", address: "Jl. Mawar 1", active: true };
  assert.deepEqual(supplierPatch(original, form()), {});
  assert.deepEqual(supplierPatch(original, form({ phone: " 0899 " })), { phone: "0899" });
  assert.deepEqual(supplierPatch({ ...original, address: undefined }, form({ address: "" })), {}, "alamat kosong = tidak berubah");
  assert.deepEqual(supplierPatch(original, form({ phone: "", address: "" })), { phone: "", address: "" }, "boleh dikosongkan");
});

test("supplierQuery, purchaseQuery, lastPageStart", () => {
  assert.deepEqual(supplierQuery({ q: " beras ", offset: -5 }), { q: "beras", limit: 50, offset: 0 });
  assert.deepEqual(purchaseQuery({ status: "dipesan", branchId: 2, offset: 50 }), { status: "dipesan", branch_id: 2, limit: 50, offset: 50 });
  assert.equal(purchaseQuery({}).branch_id, undefined, "semua cabang: branch_id tidak dikirim");
  assert.equal(lastPageStart(0), 0);
  assert.equal(lastPageStart(50), 0);
  assert.equal(lastPageStart(51), 50);
  assert.equal(lastPageStart(101), 100);
});

test("activeSuppliers: hanya supplier aktif yang bisa dipilih di PO baru", () => {
  assert.deepEqual(activeSuppliers([{ id: 1, active: true }, { id: 2, active: false }]), [{ id: 1, active: true }]);
});

test("status PO: label, kelas, dan aksi yang ditawarkan", () => {
  assert.equal(purchaseStatusLabel("dipesan"), "Dipesan");
  assert.equal(purchaseStatusLabel("lainnya"), "lainnya");
  assert.equal(purchaseStatusClass("diterima"), "b-ok");
  assert.equal(purchaseStatusClass("dibatalkan"), "b-bad");
  assert.equal(purchaseStatusClass("tak-dikenal"), "");
  assert.equal(canSendPurchase({ status: "draf" }), true);
  assert.equal(canSendPurchase({ status: "dipesan" }), false);
  assert.equal(canCancelPurchase({ status: "draf" }), true);
  assert.equal(canCancelPurchase({ status: "dipesan" }), true);
  assert.equal(canCancelPurchase({ status: "diterima" }), false);
  assert.equal(canCancelPurchase({ status: "dibatalkan" }), false);
});

test("canReceivePurchase: hanya Kepala Toko, PO dipesan di cabangnya sendiri", () => {
  const po = { status: "dipesan", branch_id: 2 };
  assert.equal(canReceivePurchase(po, "kepala_toko", 2), true);
  assert.equal(canReceivePurchase(po, "kepala_toko", 3), false, "cabang lain");
  assert.equal(canReceivePurchase(po, "kepala_toko", 0), false, "tanpa cabang");
  assert.equal(canReceivePurchase(po, "owner", 2), false, "Owner tidak menerima barang");
  assert.equal(canReceivePurchase(po, "kasir", 2), false);
  assert.equal(canReceivePurchase({ ...po, status: "draf" }, "kepala_toko", 2), false);
  assert.equal(canReceivePurchase({ ...po, status: "diterima" }, "kepala_toko", 2), false);
});

test("validatePurchase: formulir lengkap lolos; supplier, barang, jumlah, dan harga diperiksa", () => {
  assert.deepEqual(validatePurchase(ctx(), [line()]), []);
  assert.deepEqual(validatePurchase(ctx(), [line({ unitCost: "0" })]), [], "harga 0 diizinkan server");
  assert.ok(validatePurchase(ctx({ supplierId: "" }), [line()]).includes("Pilih supplier."));
  assert.ok(validatePurchase(ctx(), []).includes("Tambahkan minimal satu barang."));
  assert.match(validatePurchase(ctx(), [line({ quantity: "" })])[0], /Beras 5kg: jumlah/);
  assert.match(validatePurchase(ctx(), [line({ quantity: "0" })])[0], /jumlah/);
  assert.match(validatePurchase(ctx(), [line({ quantity: "1000001" })])[0], /jumlah/);
  assert.match(validatePurchase(ctx(), [line({ quantity: "1,5" })])[0], /jumlah/);
  assert.match(validatePurchase(ctx(), [line({ unitCost: "" })])[0], /harga beli/);
  assert.match(validatePurchase(ctx(), [line({ unitCost: "1000000001" })])[0], /harga beli/);
  const many = Array.from({ length: 201 }, (_, i) => line({ productId: i + 1 }));
  assert.ok(validatePurchase(ctx(), many).some((m) => m.includes("Maksimal 200")));
});

test("validatePurchase: cabang wajib dipilih hanya untuk Owner", () => {
  assert.ok(validatePurchase(ctx({ needsBranch: true, branchId: "" }), [line()]).includes("Pilih cabang tujuan PO."));
  assert.deepEqual(validatePurchase(ctx({ needsBranch: true, branchId: "2" }), [line()]), []);
  assert.deepEqual(validatePurchase(ctx({ needsBranch: false, branchId: "" }), [line()]), []);
});

test("purchasePayload: send, harga rupiah berpemisah, dan branch_id hanya untuk Owner", () => {
  assert.deepEqual(purchasePayload(ctx({ send: true }), [line({ unitCost: "62.000" })]), {
    supplier_id: 3, send: true, items: [{ product_id: 7, quantity: 30, unit_cost: 62000 }],
  });
  const draft = purchasePayload(ctx(), [line()]);
  assert.equal(draft.send, false);
  assert.equal("branch_id" in draft, false, "Kepala Toko tidak mengirim branch_id");
  assert.equal(purchasePayload(ctx({ needsBranch: true, branchId: "2" }), [line()]).branch_id, 2);
});

test("purchaseLinesTotal: baris yang belum sah dihitung 0", () => {
  assert.equal(purchaseLinesTotal([line(), line({ productId: 8, quantity: "2", unitCost: "1.500" })]), 30 * 62000 + 3000);
  assert.equal(purchaseLinesTotal([line({ quantity: "" })]), 0);
});

const po = (items) => ({ id: 17, number: "PO-0017", branch_id: 2, status: "dipesan", items });
const item = (over = {}) => ({ product_id: 7, sku: "BRS-5", name: "Beras 5kg", quantity: 30, received: 0, unit_cost: 62000, line_total: 1860000, ...over });

test("receiveLinesFromPurchase: hanya baris yang masih ada sisa, jumlah dan harga awal dari PO", () => {
  const lines = receiveLinesFromPurchase(po([item(), item({ product_id: 8, name: "Gula", quantity: 10, received: 10 }), item({ product_id: 9, name: "Minyak", quantity: 12, received: 5, unit_cost: 18000 })]));
  assert.deepEqual(lines.map((l) => [l.productId, l.remaining, l.quantity, l.unitCost]), [[7, 30, "30", "62000"], [9, 7, "7", "18000"]]);
  assert.equal(lines[1].ordered, 12);
  assert.equal(lines[1].received, 5);
  assert.deepEqual(receiveLinesFromPurchase({ id: 1 }), [], "tanpa items");
});

test("validatePurchaseReceipt: penerimaan sebagian; baris kosong atau 0 dilewati", () => {
  const lines = receiveLinesFromPurchase(po([item(), item({ product_id: 9, name: "Minyak", quantity: 12, received: 5, unit_cost: 18000 })]));
  assert.deepEqual(validatePurchaseReceipt("", lines), []);
  const partial = lines.map((l, i) => (i === 0 ? { ...l, quantity: "10" } : { ...l, quantity: "0" }));
  assert.deepEqual(validatePurchaseReceipt("SJ-1", partial), []);
  assert.deepEqual(receivedLines(partial).map((l) => l.productId), [7]);
  assert.deepEqual(receivedLines(lines.map((l) => ({ ...l, quantity: " " }))), []);
  assert.deepEqual(validatePurchaseReceipt("", lines.map((l) => ({ ...l, quantity: "" }))), ["Isi jumlah diterima minimal satu barang."]);
});

test("validatePurchaseReceipt: jumlah tidak boleh melebihi sisa, harga dan surat jalan diperiksa", () => {
  const [l] = receiveLinesFromPurchase(po([item({ quantity: 30, received: 25 })]));
  assert.equal(l.remaining, 5);
  assert.match(validatePurchaseReceipt("", [{ ...l, quantity: "6" }])[0], /melebihi sisa pesanan \(5\)/);
  assert.deepEqual(validatePurchaseReceipt("", [{ ...l, quantity: "5" }]), [], "tepat sama dengan sisa lolos");
  assert.match(validatePurchaseReceipt("", [{ ...l, quantity: "2,5" }])[0], /bilangan bulat/);
  assert.match(validatePurchaseReceipt("", [{ ...l, quantity: "5", unitCost: "abc" }])[0], /harga beli/);
  assert.match(validatePurchaseReceipt("x".repeat(101), [l])[0], /surat jalan maksimal 100/);
});

test("purchaseReceiptPayload: hanya baris yang diterima, harga bisa diubah, referensi dipangkas", () => {
  const lines = receiveLinesFromPurchase(po([item(), item({ product_id: 9, name: "Minyak", quantity: 12, unit_cost: 18000 })]));
  const edited = [{ ...lines[0], quantity: "10", unitCost: "63.500" }, { ...lines[1], quantity: "" }];
  assert.deepEqual(purchaseReceiptPayload("  SJ-9 ", edited), {
    reference: "SJ-9", items: [{ product_id: 7, quantity: 10, unit_cost: 63500 }],
  });
  assert.equal(purchaseReceiptPayload("", edited).reference, "", "kosong: server memakai nomor PO");
  assert.equal(purchaseReceiptTotal(edited), 10 * 63500);
});

function apiFor(handler) {
  const calls = [];
  const store = new Map([["pos-modern-session", JSON.stringify({ token: "t", expiresAt: new Date(Date.now() + 3600e3).toISOString(), user: { id: 1, role: "kepala_toko" } })]]);
  const storage = { getItem: (k) => store.get(k) ?? null, setItem: (k, v) => store.set(k, v), removeItem: (k) => store.delete(k) };
  const api = createApi({
    storage,
    base: "http://x",
    fetchFn: async (url, init) => {
      calls.push({ method: init.method, path: url.replace("http://x", ""), body: init.body && JSON.parse(init.body) });
      return { ok: true, status: 200, json: async () => handler(calls.length) };
    },
  });
  return { api, calls };
}

test("klien API: alamat dan badan permintaan supplier, PO, dan penerimaan dari PO", async () => {
  const { api, calls } = apiFor(() => ({}));
  await api.listSuppliers({ q: "sumber", limit: 50, offset: 0 });
  await api.createSupplier({ name: "CV Jaya", phone: "", address: "" });
  await api.updateSupplier(4, { active: false });
  await api.listPurchases({ status: "dipesan", branch_id: 2, limit: 50, offset: 0 });
  await api.listPurchases({ status: "", branch_id: undefined, limit: 200 });
  await api.getPurchase(17);
  await api.createPurchase({ supplier_id: 3, send: true, items: [{ product_id: 7, quantity: 2, unit_cost: 100 }] });
  await api.sendPurchase(17);
  await api.cancelPurchase(17);
  await api.receivePurchase(17, { reference: "SJ-1", items: [{ product_id: 7, quantity: 2, unit_cost: 100 }] });
  assert.deepEqual(
    calls.map((c) => `${c.method} ${c.path}`),
    [
      "GET /api/suppliers?q=sumber&limit=50&offset=0",
      "POST /api/suppliers",
      "PATCH /api/suppliers/4",
      "GET /api/purchases?status=dipesan&branch_id=2&limit=50&offset=0",
      "GET /api/purchases?limit=200",
      "GET /api/purchases/17",
      "POST /api/purchases",
      "POST /api/purchases/17/send",
      "POST /api/purchases/17/cancel",
      "POST /api/purchases/17/receipts",
    ],
  );
  assert.deepEqual(calls[2].body, { active: false }, "false tetap dikirim di badan (bukan query)");
  assert.deepEqual(calls[9].body, { reference: "SJ-1", items: [{ product_id: 7, quantity: 2, unit_cost: 100 }] });
});

test("layar terhubung: dispatcher, formulir, dan elemen HTML tersedia; mockup lama dihapus", () => {
  const app = readFileSync(new URL("../app/app.js", import.meta.url), "utf8");
  const html = readFileSync(new URL("../app/index.html", import.meta.url), "utf8");
  for (const id of ["pembelian", "buat-po", "supplier"]) assert.match(app, new RegExp(`if \\(id === "${id}"\\)`), id);
  assert.match(app, /"supplier-form": saveSupplier/);
  assert.match(app, /"supplier-search": searchSuppliers/);
  assert.match(app, /"po-search": searchPoProducts/);
  assert.match(app, /api\.createPurchase\(purchasePayload\(/);
  assert.match(app, /api\.receivePurchase\(poId, purchaseReceiptPayload\(/);
  for (const id of [
    "po-body", "po-status", "po-branch-filter", "po-detail", "po-form", "po-search", "po-lines", "po-supplier", "po-branch",
    "po-draft", "po-send", "po-done", "supplier-body", "supplier-form", "supplier-search", "supplier-add", "receipt-po",
  ]) {
    assert.match(html, new RegExp(`id="${id}"`), id);
  }
  assert.doesNotMatch(html, /PO-0017|PT Sumber Pangan|CV Minuman Jaya|Beras 5kg/, "data contoh mockup sudah dihapus");
});
