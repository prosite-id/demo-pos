// QA lintas alur (T-307): kasir, stok, dan laporan dijalankan berurutan lewat klien API asli dan aturan layar,
// dengan server tiruan di memori yang meniru kontrak server (harga dari master, stok berkurang saat bayar, dst.).

import assert from "node:assert/strict";
import test from "node:test";

import { ApiError, createApi, errorMessage } from "../app/api.mjs";
import { exportFilename, reportQuery, summaryCards, validateReportRange } from "../app/report.mjs";
import { approvalPayload, canRequestReversal, reversePayload, validateReversal } from "../app/reversals.mjs";
import { canAccess, resolveScreen } from "../app/screens.mjs";
import {
  addToCart, cartItems, cartTotal, changeFor, isBarcodeLike, paymentPayload, receiptLines, validatePayment,
} from "../app/sales.mjs";
import { closePayload, openPayload, validateClose, validateOpen } from "../app/shifts.mjs";
import {
  addReceiptLine, opnameDifference, opnamePayload, receiptPayload, receiptTotal, stockStatus, updateReceiptLine,
  validateOpname, validateReceipt,
} from "../app/stock.mjs";

const memoryStorage = () => {
  const m = new Map();
  return { getItem: (k) => m.get(k) ?? null, setItem: (k, v) => m.set(k, v), removeItem: (k) => m.delete(k) };
};

const json = (status, body) => ({
  ok: status >= 200 && status < 300,
  status,
  headers: { get: () => null },
  json: async () => body,
  blob: async () => new Blob([JSON.stringify(body)]),
});

// Server tiruan: hanya perilaku yang dibutuhkan skenario. Peran diambil dari token Bearer.
function fakeServer() {
  const products = [
    { id: 1, sku: "KOPI-001", barcode: "8991001", name: "Kopi Susu 250ml", selling_price: 8500, purchase_price: 5000 },
    { id: 2, sku: "MI-001", barcode: "8992002", name: "Mi Instan Goreng", selling_price: 3500, purchase_price: 2500 },
  ];
  const stock = new Map([[1, 10], [2, 4]]);
  const minimum = new Map([[1, 5], [2, 5]]);
  const calls = [];
  let saleSeq = 0;
  const sales = new Map();

  const stockRow = (p) => ({ ...p, quantity: stock.get(p.id), minimum: minimum.get(p.id), low: stock.get(p.id) < minimum.get(p.id) });

  async function fetchFn(path, { method, headers, body }) {
    const payload = body ? JSON.parse(body) : undefined;
    calls.push({ method, path, headers, body: payload });
    const role = { "Bearer t-kasir": "kasir", "Bearer t-kepala": "kepala_toko", "Bearer t-owner": "owner" }[headers.Authorization];
    const route = `${method} ${path.split("?")[0]}`;

    if (route === "POST /api/auth/login") {
      const r = { kasir: "kasir", kepala: "kepala_toko", owner: "owner" }[payload.username];
      return r
        ? json(200, { token: `t-${payload.username}`, expires_at: "2999-01-01T00:00:00Z", user: { id: 1, username: payload.username, role: r } })
        : json(401, { error: "Nama pengguna atau kata sandi salah." });
    }
    if (!role) return json(401, { error: "Sesi tidak berlaku." });

    if (route === "GET /api/shifts/current") return json(404, { error: "belum ada shift" });
    if (route === "POST /api/shifts") return json(201, { id: 9, register_id: payload.register_id, opening_cash: payload.opening_cash });
    if (route.startsWith("GET /api/products/barcode/")) {
      const p = products.find((x) => x.barcode === decodeURIComponent(path.split("/").pop()));
      return p ? json(200, p) : json(404, { error: "produk tidak ditemukan" });
    }
    if (route === "POST /api/sales") {
      if (role !== "kasir") return json(403, { error: "forbidden" });
      const items = payload.items.map((it) => {
        const p = products.find((x) => x.id === it.product_id);
        return { name: p.name, quantity: it.quantity, line_total: p.selling_price * it.quantity };
      });
      const total = items.reduce((s, it) => s + it.line_total, 0);
      const paid = payload.payments.reduce((s, x) => s + x.amount, 0);
      if (paid < total) return json(422, { error: "Pembayaran kurang dari total." });
      for (const it of payload.items) {
        if (stock.get(it.product_id) < it.quantity) return json(409, { error: "Stok tidak cukup." });
      }
      for (const it of payload.items) stock.set(it.product_id, stock.get(it.product_id) - it.quantity);
      const sale = { id: ++saleSeq, number: `INV-${saleSeq}`, status: "selesai", items, discount: 0, total, payments: payload.payments, change: paid - total };
      sales.set(sale.id, sale);
      return json(201, sale);
    }
    if (route === "POST /api/auth/supervisor-approval") {
      return payload.pin === "123456" ? json(200, { approval_token: "tok-1" }) : json(401, { error: "PIN supervisor salah." });
    }
    if (/^POST \/api\/sales\/\d+\/void$/.test(route)) {
      const sale = sales.get(Number(path.split("/")[3]));
      if (payload.approval_token !== "tok-1") return json(403, { error: "persetujuan tidak sah" });
      sale.status = "void";
      for (const it of payload.items ?? []) stock.set(it.product_id, stock.get(it.product_id) + it.quantity);
      return json(200, sale);
    }
    if (route === "GET /api/branches/1/stock") {
      if (role === "kasir") return json(403, { error: "forbidden" });
      const low = new URLSearchParams(path.split("?")[1]).get("low") === "true";
      const items = products.map(stockRow).filter((r) => !low || r.low);
      return json(200, { items, total: items.length });
    }
    if (route === "POST /api/stock/receipts") {
      if (role !== "kepala_toko") return json(403, { error: "forbidden" });
      for (const it of payload.items) stock.set(it.product_id, stock.get(it.product_id) + it.quantity);
      return json(201, { number: "TRM-1", total: payload.items.reduce((s, it) => s + it.quantity * it.unit_cost, 0) });
    }
    if (route === "POST /api/stock/opnames") {
      if (role !== "kepala_toko") return json(403, { error: "forbidden" });
      const items = payload.items.map((it) => {
        const system = stock.get(it.product_id);
        stock.set(it.product_id, it.physical_quantity);
        return { product_id: it.product_id, system_quantity: system, physical_quantity: it.physical_quantity, difference: it.physical_quantity - system };
      });
      return json(201, { items });
    }
    if (route === "GET /api/reports/sales") {
      if (role !== "owner") return json(403, { error: "forbidden" });
      const done = [...sales.values()].filter((s) => s.status === "selesai");
      const net = done.reduce((s, x) => s + x.total, 0);
      return json(200, { totals: { net_sales: net, cogs: Math.round(net * 0.6), gross_profit: net - Math.round(net * 0.6), transactions: done.length }, rows: [] });
    }
    if (route === "GET /api/reports/sales/export") {
      return role === "owner" ? json(200, "csv") : json(403, { error: "forbidden" });
    }
    return json(404, { error: "tidak ada" });
  }

  return { fetchFn, calls, stock, sales };
}

const clientFor = (server) => createApi({ fetchFn: server.fetchFn, storage: memoryStorage() });

test("QA kasir: masuk, buka shift, scan, bayar tunai, struk, lalu stok berkurang", async () => {
  const server = fakeServer();
  const api = clientFor(server);

  const user = await api.login("kasir", "rahasia");
  assert.equal(resolveScreen(user.role, "penjualan").allowed, true);

  assert.deepEqual(validateOpen({ registerId: "", openingCash: "200.000" }), ["Pilih mesin kasir."]);
  const open = { registerId: "1", openingCash: "200.000" };
  assert.deepEqual(validateOpen(open), []);
  const shift = await api.openShift(openPayload(open).register_id, openPayload(open).opening_cash);
  assert.equal(shift.opening_cash, 200000);

  // scan barcode; barcode tak dikenal tidak membuat keranjang
  assert.equal(isBarcodeLike("8991001"), true);
  assert.equal(await api.productByBarcode("0000000"), null);
  const kopi = await api.productByBarcode("8991001");
  const mi = await api.productByBarcode("8992002");
  let cart = addToCart(addToCart([], kopi, 2), mi);
  assert.equal(cartTotal(cart), 2 * 8500 + 3500);

  // validasi pembayaran sebelum kirim: kurang ditolak, cukup lolos, kembalian benar
  const total = cartTotal(cart);
  assert.ok(validatePayment({ method: "tunai", amount: "10.000", reference: "" }, total).length > 0);
  const pay = { method: "tunai", amount: "50.000", reference: "" };
  assert.deepEqual(validatePayment(pay, total), []);
  assert.equal(changeFor(total, pay.amount), 50000 - total);

  const sale = await api.createSale(cartItems(cart), [paymentPayload(pay)]);
  const sent = server.calls.find((c) => c.path === "/api/sales");
  assert.deepEqual(Object.keys(sent.body.items[0]).sort(), ["product_id", "quantity"], "harga tidak boleh dikirim kasir");
  assert.equal(sent.headers.Authorization, "Bearer t-kasir");

  assert.equal(sale.status, "selesai");
  assert.equal(sale.change, 50000 - total);
  const rows = receiptLines(sale);
  assert.deepEqual(rows.find((r) => r.bold), { left: "TOTAL", right: "20.500", bold: true, rule: true });
  assert.deepEqual(rows.at(-1), { left: "Kembali", right: "29.500" });

  assert.equal(server.stock.get(1), 8);
  assert.equal(server.stock.get(2), 3);

  const close = { closingCash: "220.500" };
  assert.deepEqual(validateClose(close), []);
  assert.deepEqual(closePayload(close), { closing_cash: 220500 });
});

test("QA kasir: QRIS tanpa referensi ditolak, dengan referensi tercatat di struk; stok tidak cukup ditolak server", async () => {
  const server = fakeServer();
  const api = clientFor(server);
  await api.login("kasir", "x");
  const kopi = await api.productByBarcode("8991001");

  const cart = addToCart([], kopi, 1);
  const total = cartTotal(cart);
  assert.deepEqual(validatePayment({ method: "qris", amount: String(total), reference: "" }, total), ["Nomor referensi wajib untuk QRIS dan transfer."]);

  const qris = { method: "qris", amount: String(total), reference: "QR-77" };
  assert.deepEqual(validatePayment(qris, total), []);
  const sale = await api.createSale(cartItems(cart), [paymentPayload(qris)]);
  assert.ok(receiptLines(sale).some((r) => r.left === "  Ref: QR-77"));
  assert.equal(receiptLines(sale).some((r) => r.left === "Kembali"), false);

  // stok tersisa 9; jumlah 11 ditolak server dan pesannya sampai ke layar
  const big = addToCart([], kopi, 11);
  await assert.rejects(
    api.createSale(cartItems(big), [paymentPayload({ method: "tunai", amount: "100.000", reference: "" })]),
    (e) => e instanceof ApiError && e.status === 409 && errorMessage(e) === "Stok tidak cukup.",
  );
  assert.equal(server.stock.get(1), 9, "transaksi yang ditolak tidak mengurangi stok");
});

test("QA void: PIN salah tidak mengakhiri sesi kasir; PIN benar menghasilkan token yang dipakai void", async () => {
  const server = fakeServer();
  const api = clientFor(server);
  await api.login("kasir", "x");
  const kopi = await api.productByBarcode("8991001");
  const sale = await api.createSale(cartItems(addToCart([], kopi, 1)), [paymentPayload({ method: "tunai", amount: "10.000", reference: "" })]);
  assert.equal(canRequestReversal("kasir", sale), true);

  const form = { kind: "void", reason: " Salah input barang ", supervisor: "kepala", secretType: "pin", secret: "111111" };
  assert.deepEqual(validateReversal(form), []);
  await assert.rejects(api.requestApproval(approvalPayload(form, sale.id)), (e) => e.status === 422 && e.message === "PIN supervisor salah.");
  assert.ok(api.session(), "sesi kasir tetap ada");

  const { approval_token: token } = await api.requestApproval(approvalPayload({ ...form, secret: "123456" }, sale.id));
  const result = await api.reverseSale(sale.id, "void", reversePayload(form, token));
  assert.equal(result.status, "void");
  assert.equal(server.calls.at(-1).body.reason, "Salah input barang");
  assert.equal(canRequestReversal("kasir", result), false, "transaksi void tidak bisa diajukan lagi");
});

test("QA stok: Kepala Toko menerima barang, opname menampilkan selisih, peringatan stok minimum mengikuti", async () => {
  const server = fakeServer();
  const api = clientFor(server);
  await api.login("kepala", "x");

  const before = await api.listStock(1);
  assert.deepEqual(before.items.map((r) => stockStatus(r).label), ["Aman", "Di bawah minimum"]);
  const lowOnly = await api.listStock(1, { low: true });
  assert.deepEqual(lowOnly.items.map((r) => r.sku), ["MI-001"]);

  // penerimaan barang: harga beli awal dari master, jumlah wajib sah
  let lines = addReceiptLine([], before.items[1]);
  assert.ok(validateReceipt("SJ-1", lines).length > 0, "jumlah kosong ditolak");
  lines = updateReceiptLine(lines, 2, { quantity: "20", unitCost: "2.600" });
  assert.deepEqual(validateReceipt("SJ-1", lines), []);
  assert.equal(receiptTotal(lines), 52000);
  const receipt = await api.createReceipt(receiptPayload("SJ-1", lines));
  assert.equal(receipt.total, 52000);
  assert.equal(server.stock.get(2), 24);

  const after = await api.listStock(1, { low: true });
  assert.equal(after.total, 0, "barang yang sudah diterima keluar dari daftar peringatan");

  // opname: fisik 22 vs sistem 24 = selisih −2; baris kosong dilewati
  const counts = new Map([
    [1, { name: "Kopi Susu 250ml", system: 10, physical: "" }],
    [2, { name: "Mi Instan Goreng", system: 24, physical: "22" }],
  ]);
  assert.deepEqual(validateOpname(counts), []);
  assert.equal(opnameDifference(24, "22"), -2);
  const { items } = await api.createOpname(opnamePayload(counts));
  assert.deepEqual(items.map((r) => r.difference), [-2]);
  assert.equal(server.stock.get(2), 22);
  assert.equal(server.stock.get(1), 10, "barang yang tidak dihitung tidak berubah");
});

test("QA batas wewenang: kasir tidak bisa stok/laporan, Kepala Toko tidak bisa laporan, server menjawab 403", async () => {
  const server = fakeServer();

  const kasir = clientFor(server);
  await kasir.login("kasir", "x");
  for (const id of ["stok", "penerimaan-barang", "stok-opname", "laporan", "master-produk"]) assert.equal(canAccess("kasir", id), false, id);
  await assert.rejects(kasir.listStock(1), (e) => e.status === 403);
  await assert.rejects(kasir.createReceipt({ items: [] }), (e) => e.status === 403);
  assert.ok(kasir.session(), "403 tidak menghapus sesi");

  const kepala = clientFor(server);
  await kepala.login("kepala", "x");
  assert.equal(canAccess("kepala_toko", "laporan"), false);
  await assert.rejects(kepala.getSalesReport({ from: "2026-12-01", to: "2026-12-22" }), (e) => e.status === 403 && /tidak berwenang/.test(errorMessage(e)));
  await assert.rejects(kepala.createSale([], []), (e) => e.status === 403);

  // tanpa login tidak ada permintaan terautentikasi yang keluar
  const anon = clientFor(server);
  const n = server.calls.length;
  await assert.rejects(anon.listStock(1), (e) => e.status === 401);
  assert.equal(server.calls.length, n);
});

test("QA laporan: Owner melihat omzet dari penjualan selesai; void mengurangi omzet; rentang dan ekspor diperiksa", async () => {
  const server = fakeServer();
  const kasir = clientFor(server);
  await kasir.login("kasir", "x");
  const kopi = await kasir.productByBarcode("8991001");
  const cash = paymentPayload({ method: "tunai", amount: "100.000", reference: "" });
  await kasir.createSale(cartItems(addToCart([], kopi, 2)), [cash]); // 17.000
  const second = await kasir.createSale(cartItems(addToCart([], kopi, 1)), [cash]); // 8.500
  const approval = await kasir.requestApproval({ pin: "123456" });
  await kasir.reverseSale(second.id, "void", { approval_token: approval.approval_token, reason: "Pelanggan batal" });

  const owner = clientFor(server);
  await owner.login("owner", "x");
  assert.equal(canAccess("owner", "laporan"), true);

  const range = { from: "2026-12-01", to: "2026-12-22" };
  assert.deepEqual(validateReportRange(range), []);
  assert.ok(validateReportRange({ from: "2026-12-22", to: "2026-12-01" }).length > 0);
  assert.ok(validateReportRange({ from: "2025-01-01", to: "2026-12-22" }).length > 0, "lebih dari 366 hari ditolak");

  const query = reportQuery({ ...range, branchId: "", groupBy: "tidak-dikenal" });
  assert.equal(query.group_by, "day");
  assert.equal(query.branch_id, undefined);
  const report = await owner.getSalesReport(query);
  const cards = Object.fromEntries(summaryCards(report.totals).map((c) => [c.key, c]));
  assert.equal(cards.net_sales.value, "Rp 17.000");
  assert.equal(cards.transactions.value, "1");
  assert.equal(cards.gross_profit.note, "Margin 40%");
  assert.equal(server.calls.at(-1).path, "/api/reports/sales?from=2026-12-01&to=2026-12-22&group_by=day");

  const file = await owner.exportSalesReport(query, "csv");
  assert.ok(file instanceof Blob);
  assert.equal(exportFilename(range.from, range.to, "csv"), "laporan-penjualan-2026-12-01_2026-12-22.csv");
});
