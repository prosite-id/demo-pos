import assert from "node:assert/strict";
import test from "node:test";

import { ApiError, SESSION_KEY, createApi, errorMessage } from "../app/api.mjs";

const memoryStorage = () => {
  const m = new Map();
  return { getItem: (k) => m.get(k) ?? null, setItem: (k, v) => m.set(k, String(v)), removeItem: (k) => m.delete(k), raw: m };
};

const reply = (status, body, headers = {}) => ({
  ok: status >= 200 && status < 300,
  status,
  headers: { get: (h) => headers[h] ?? null },
  json: async () => {
    if (body === undefined) throw new SyntaxError("no body");
    return body;
  },
});

const OWNER = { id: 1, username: "ryan", name: "Ryan", role: "owner", active: true, permissions: [] };
const future = () => new Date(Date.now() + 3600e3).toISOString();

function setup(handler) {
  const calls = [];
  const storage = memoryStorage();
  const unauthorized = [];
  const api = createApi({
    storage,
    base: "http://x",
    onUnauthorized: () => unauthorized.push(1),
    fetchFn: async (url, init) => {
      calls.push({ url, ...init, body: init.body && JSON.parse(init.body) });
      return handler(url, init, calls.length);
    },
  });
  return { api, calls, storage, unauthorized };
}

const loginOk = () => reply(200, { token: "tok.sig", expires_at: future(), user: OWNER });

test("login: kirim username + password ke /api/auth/login tanpa Authorization, simpan sesi", async () => {
  const { api, calls, storage } = setup(loginOk);
  const user = await api.login("ryan", "rahasia123");
  assert.deepEqual(user, OWNER);
  assert.equal(calls[0].url, "http://x/api/auth/login");
  assert.equal(calls[0].method, "POST");
  assert.deepEqual(calls[0].body, { username: "ryan", password: "rahasia123" });
  assert.equal(calls[0].headers.Authorization, undefined);
  const saved = JSON.parse(storage.getItem(SESSION_KEY));
  assert.equal(saved.token, "tok.sig");
  assert.equal(saved.user.role, "owner");
  assert.ok(!storage.getItem(SESSION_KEY).includes("rahasia123"), "kata sandi tidak boleh tersimpan");
  assert.equal(api.session().user.name, "Ryan");
});

test("login gagal (401): pesan server dipakai, sesi tidak dibuat, onUnauthorized tidak dipicu", async () => {
  const { api, storage, unauthorized } = setup(() => reply(401, { error: "username atau kredensial salah" }));
  await assert.rejects(api.login("ryan", "salah"), (e) => e instanceof ApiError && e.status === 401);
  assert.equal(storage.getItem(SESSION_KEY), null);
  assert.equal(unauthorized.length, 0);
  assert.equal(errorMessage(new ApiError(401, "username atau kredensial salah")), "username atau kredensial salah");
});

test("login terkunci (429): membawa Retry-After dan pesan menit", async () => {
  const { api } = setup(() => reply(429, { error: "terlalu banyak" }, { "Retry-After": "240" }));
  await assert.rejects(api.login("ryan", "x"), (e) => {
    assert.equal(e.status, 429);
    assert.equal(e.retryAfter, 240);
    assert.match(errorMessage(e), /4 menit/);
    return true;
  });
});

test("errorMessage: galat jaringan dan server tidak membocorkan detail", () => {
  assert.match(errorMessage(new TypeError("fetch failed")), /Tidak dapat terhubung/);
  assert.match(errorMessage(new ApiError(500, "SQLITE_ERROR: no such table")), /Server sedang bermasalah/);
  assert.match(errorMessage(new ApiError(403, "peran tidak berwenang untuk aksi ini")), /tidak berwenang/);
});

test("permintaan terautentikasi mengirim Bearer token; tanpa sesi langsung ditolak tanpa memanggil server", async () => {
  const { api, calls, unauthorized } = setup((url) => (url.endsWith("/login") ? loginOk() : reply(200, [])));
  await assert.rejects(api.listUsers(), (e) => e.status === 401);
  assert.equal(calls.length, 0);
  assert.equal(unauthorized.length, 1);
  await api.login("ryan", "rahasia123");
  await api.listUsers();
  assert.equal(calls[1].url, "http://x/api/users");
  assert.equal(calls[1].headers.Authorization, "Bearer tok.sig");
});

test("401 pada permintaan terautentikasi menghapus sesi dan memicu onUnauthorized", async () => {
  const { api, storage, unauthorized } = setup((url) => (url.endsWith("/login") ? loginOk() : reply(401, { error: "token tidak valid atau kedaluwarsa" })));
  await api.login("ryan", "rahasia123");
  await assert.rejects(api.me(), (e) => e.status === 401);
  assert.equal(storage.getItem(SESSION_KEY), null);
  assert.equal(unauthorized.length, 1);
});

test("403 tidak menghapus sesi", async () => {
  const { api, storage } = setup((url) => (url.endsWith("/login") ? loginOk() : reply(403, { error: "peran tidak berwenang untuk aksi ini" })));
  await api.login("ryan", "rahasia123");
  await assert.rejects(api.listUsers(), (e) => e.status === 403);
  assert.ok(storage.getItem(SESSION_KEY));
});

test("sesi kedaluwarsa atau rusak dibuang saat dibaca", () => {
  const { api, storage } = setup(() => reply(200, {}));
  storage.setItem(SESSION_KEY, JSON.stringify({ token: "t", expiresAt: new Date(Date.now() - 1000).toISOString(), user: OWNER }));
  assert.equal(api.session(), null);
  assert.equal(storage.getItem(SESSION_KEY), null);
  storage.setItem(SESSION_KEY, "{bukan json");
  assert.equal(api.session(), null);
  storage.setItem(SESSION_KEY, JSON.stringify({ token: "t", user: { role: "admin" } }));
  assert.equal(api.session(), null, "peran tak dikenal ditolak");
});

test("logout: memanggil /api/auth/logout lalu menghapus sesi; tetap menghapus bila server gagal", async () => {
  const a = setup((url) => (url.endsWith("/login") ? loginOk() : reply(204)));
  await a.api.login("ryan", "rahasia123");
  await a.api.logout();
  assert.equal(a.calls[1].url, "http://x/api/auth/logout");
  assert.equal(a.calls[1].method, "POST");
  assert.equal(a.storage.getItem(SESSION_KEY), null);

  const b = setup((url) => {
    if (url.endsWith("/login")) return loginOk();
    throw new TypeError("fetch failed");
  });
  await b.api.login("ryan", "rahasia123");
  await b.api.logout();
  assert.equal(b.storage.getItem(SESSION_KEY), null);

  await b.api.logout(); // tanpa sesi: tidak error dan tidak memanggil server
  assert.equal(b.calls.length, 2);
});

test("me memperbarui data pengguna di sesi (peran dibaca dari server)", async () => {
  const { api } = setup((url) => (url.endsWith("/login") ? loginOk() : reply(200, { ...OWNER, role: "kepala_toko", branch_id: 1 })));
  await api.login("ryan", "rahasia123");
  await api.me();
  assert.equal(api.session().user.role, "kepala_toko");
});

test("endpoint kelola pengguna memakai metode dan path yang sesuai kontrak server", async () => {
  const { api, calls } = setup((url) => (url.endsWith("/login") ? loginOk() : reply(url.includes("/users/") && !url.endsWith("/users/") ? 204 : 200, {})));
  await api.login("ryan", "rahasia123");
  await api.createUser({ username: "sari", name: "Sari", role: "kasir", branch_id: 1, password: "abcdefgh" });
  await api.updateUser(7, { name: "Sari W" });
  await api.setActive(7, false);
  await api.setActive(7, true);
  await api.resetCredentials(7, { password: "abcdefgh2" });
  await api.unlock(7);
  assert.deepEqual(
    calls.slice(1).map((c) => `${c.method} ${c.url.replace("http://x", "")}`),
    [
      "POST /api/users",
      "PATCH /api/users/7",
      "POST /api/users/7/deactivate",
      "POST /api/users/7/activate",
      "POST /api/users/7/credentials",
      "POST /api/users/7/unlock",
    ],
  );
  assert.deepEqual(calls[2].body, { name: "Sari W" });
  assert.equal(calls[3].body, undefined);
});

test("endpoint cabang dan mesin kasir memakai metode dan path yang sesuai kontrak server", async () => {
  const { api, calls } = setup((url) => (url.endsWith("/login") ? loginOk() : reply(/activate$/.test(url) ? 204 : 200, [])));
  await api.login("ryan", "rahasia123");
  await api.listBranches();
  await api.createBranch({ code: "CBG-02", name: "Cabang Baru", address: "" });
  await api.updateBranch(2, { name: "Cabang B" });
  await api.setBranchActive(2, false);
  await api.setBranchActive(2, true);
  await api.listRegisters(2);
  await api.createRegister(2, { code: "KASIR-1", name: "Kasir Depan" });
  await api.updateRegister(9, { name: "Kasir Belakang" });
  await api.setRegisterActive(9, false);
  await api.setRegisterActive(9, true);
  assert.deepEqual(
    calls.slice(1).map((c) => `${c.method} ${c.url.replace("http://x", "")}`),
    [
      "GET /api/branches",
      "POST /api/branches",
      "PATCH /api/branches/2",
      "POST /api/branches/2/deactivate",
      "POST /api/branches/2/activate",
      "GET /api/branches/2/registers",
      "POST /api/branches/2/registers",
      "PATCH /api/registers/9",
      "POST /api/registers/9/deactivate",
      "POST /api/registers/9/activate",
    ],
  );
  assert.deepEqual(calls[2].body, { code: "CBG-02", name: "Cabang Baru", address: "" });
  assert.deepEqual(calls[7].body, { code: "KASIR-1", name: "Kasir Depan" });
  assert.equal(calls[1].headers.Authorization, "Bearer tok.sig");
  assert.equal(calls[4].body, undefined);
});

test("endpoint produk dan stok minimum memakai metode, path, dan query sesuai kontrak server", async () => {
  const { api, calls } = setup((url) => (url.endsWith("/login") ? loginOk() : reply(/activate$/.test(url) ? 204 : 200, { items: [], total: 0 })));
  await api.login("ryan", "rahasia123");
  await api.listProducts();
  await api.listProducts({ q: "kopi susu&x=1", includeInactive: true, limit: 50, offset: 100 });
  await api.listProducts({ q: "", includeInactive: false, offset: 0 });
  await api.createProduct({ sku: "KOP-001", name: "Kopi", purchase_price: 6000, selling_price: 8500 });
  await api.updateProduct(7, { selling_price: 9000 });
  await api.setProductActive(7, false);
  await api.setProductActive(7, true);
  await api.listStock(2, { q: "KOP-001", limit: 200 });
  await api.setMinimum(2, 7, 0);
  assert.deepEqual(
    calls.slice(1).map((c) => `${c.method} ${c.url.replace("http://x", "")}`),
    [
      "GET /api/products",
      "GET /api/products?q=kopi+susu%26x%3D1&include_inactive=true&limit=50&offset=100",
      "GET /api/products?offset=0",
      "POST /api/products",
      "PATCH /api/products/7",
      "POST /api/products/7/deactivate",
      "POST /api/products/7/activate",
      "GET /api/branches/2/stock?q=KOP-001&limit=200",
      "PUT /api/branches/2/stock/7/minimum",
    ],
  );
  assert.deepEqual(calls[4].body, { sku: "KOP-001", name: "Kopi", purchase_price: 6000, selling_price: 8500 });
  assert.deepEqual(calls[5].body, { selling_price: 9000 });
  assert.deepEqual(calls[9].body, { minimum: 0 }, "minimum 0 tetap dikirim");
  assert.equal(calls[1].headers.Authorization, "Bearer tok.sig");
});

test("endpoint stok: daftar (low/offset), barang masuk, dan opname memakai metode, path, dan badan sesuai kontrak server", async () => {
  const { api, calls } = setup((url) => (url.endsWith("/login") ? loginOk() : reply(url.includes("/stock/") ? 201 : 200, { items: [], total: 0 })));
  await api.login("ryan", "rahasia123");
  await api.listStock(3, { q: "kopi", limit: 50, offset: 100, low: true });
  await api.listStock(3, { limit: 1, low: false });
  await api.createReceipt({ reference: "SJ-1", items: [{ product_id: 7, quantity: 2, unit_cost: 6000 }] });
  await api.createOpname({ items: [{ product_id: 7, physical_quantity: 0 }] });
  await api.createTransfer({ to_branch_id: 2, items: [{ product_id: 7, quantity: 4 }] });
  assert.deepEqual(
    calls.slice(1).map((c) => `${c.method} ${c.url.replace("http://x", "")}`),
    [
      "GET /api/branches/3/stock?q=kopi&limit=50&offset=100&low=true",
      "GET /api/branches/3/stock?limit=1",
      "POST /api/stock/receipts",
      "POST /api/stock/opnames",
      "POST /api/stock/transfers",
    ],
  );
  assert.deepEqual(calls[5].body, { to_branch_id: 2, items: [{ product_id: 7, quantity: 4 }] });
  assert.deepEqual(calls[3].body, { reference: "SJ-1", items: [{ product_id: 7, quantity: 2, unit_cost: 6000 }] });
  assert.deepEqual(calls[4].body, { items: [{ product_id: 7, physical_quantity: 0 }] }, "jumlah fisik 0 tetap dikirim");
  assert.equal(calls[3].headers.Authorization, "Bearer tok.sig");
});

test("galat produk dari server (409 SKU/barcode ganda, 403 bukan Owner) tampil sebagai pesan yang jelas", async () => {
  const { api } = setup((url, init) => {
    if (url.endsWith("/login")) return loginOk();
    return init.method === "POST" ? reply(409, { error: "SKU sudah dipakai" }) : reply(403, { error: "peran tidak berwenang untuk aksi ini" });
  });
  await api.login("ryan", "rahasia123");
  await assert.rejects(api.createProduct({ sku: "A" }), (e) => e.status === 409 && errorMessage(e) === "SKU sudah dipakai");
  await assert.rejects(api.updateProduct(1, { name: "x" }), (e) => e.status === 403 && /tidak berwenang/.test(errorMessage(e)));
});

test("id produk dan cabang di path stok/produk di-encode", async () => {
  const { api, calls } = setup((url) => (url.endsWith("/login") ? loginOk() : reply(200, {})));
  await api.login("ryan", "rahasia123");
  await api.updateProduct("1/../../auth/logout", { name: "x" });
  await api.setMinimum("2/x", "3/y", 1);
  assert.equal(calls[1].url, "http://x/api/products/1%2F..%2F..%2Fauth%2Flogout");
  assert.equal(calls[2].url, "http://x/api/branches/2%2Fx/stock/3%2Fy/minimum");
});

test("kode 409 dari server (kode dipakai, cabang terakhir, shift terbuka) menampilkan pesan server", async () => {
  const { api } = setup((url) => (url.endsWith("/login") ? loginOk() : reply(409, { error: "cabang masih punya shift yang terbuka" })));
  await api.login("ryan", "rahasia123");
  await assert.rejects(api.setBranchActive(2, false), (e) => {
    assert.equal(e.status, 409);
    assert.equal(errorMessage(e), "cabang masih punya shift yang terbuka");
    return true;
  });
});

test("id cabang dan mesin di path di-encode", async () => {
  const { api, calls } = setup((url) => (url.endsWith("/login") ? loginOk() : reply(204)));
  await api.login("ryan", "rahasia123");
  await api.setBranchActive("2/../../auth/logout", true);
  await api.setRegisterActive("9/../x", true);
  assert.equal(calls[1].url, "http://x/api/branches/2%2F..%2F..%2Fauth%2Flogout/activate");
  assert.equal(calls[2].url, "http://x/api/registers/9%2F..%2Fx/activate");
});

test("id di path di-encode (tidak bisa menyelipkan path lain)", async () => {
  const { api, calls } = setup((url) => (url.endsWith("/login") ? loginOk() : reply(204)));
  await api.login("ryan", "rahasia123");
  await api.unlock("7/../../auth/logout");
  assert.equal(calls[1].url, "http://x/api/users/7%2F..%2F..%2Fauth%2Flogout/unlock");
});

test("isi galat bukan JSON (mis. dari proxy) tetap menghasilkan ApiError", async () => {
  const { api } = setup(() => reply(502, undefined));
  await assert.rejects(api.login("a", "b"), (e) => e instanceof ApiError && e.status === 502 && e.message === "");
});

test("shift: buka, baca shift berjalan, dan tutup memakai endpoint dan field server", async () => {
  const shift = { id: 7, opening_cash: 500000, expected_cash: 500000 };
  const { api, calls } = setup((url) => (url.endsWith("/login") ? loginOk() : reply(200, shift)));
  await api.login("ryan", "rahasia123");
  assert.deepEqual(await api.currentShift(), shift);
  await api.openShift(3, 500000);
  await api.closeShift(7, 498000);
  assert.equal(calls[1].url, "http://x/api/shifts/current");
  assert.equal(calls[1].method, "GET");
  assert.equal(calls[2].url, "http://x/api/shifts");
  assert.equal(calls[2].method, "POST");
  assert.deepEqual(calls[2].body, { register_id: 3, opening_cash: 500000 });
  assert.equal(calls[3].url, "http://x/api/shifts/7/close");
  assert.deepEqual(calls[3].body, { closing_cash: 498000 });
  assert.equal(calls[3].headers.Authorization, "Bearer tok.sig");
});

test("shift: 404 pada shift berjalan berarti belum ada shift (null); galat lain tetap dilempar", async () => {
  let status = 404;
  const { api, storage } = setup((url) => (url.endsWith("/login") ? loginOk() : reply(status, { error: "tidak ada shift terbuka" })));
  await api.login("ryan", "rahasia123");
  assert.equal(await api.currentShift(), null);
  status = 500;
  await assert.rejects(api.currentShift(), (e) => e instanceof ApiError && e.status === 500);
  status = 401;
  await assert.rejects(api.currentShift(), (e) => e.status === 401);
  assert.equal(storage.getItem(SESSION_KEY), null);
});

test("shift: 409 dari server (transaksi ditahan, mesin dipakai) menampilkan pesan server; id di path di-encode", async () => {
  const { api, calls } = setup((url) => (url.endsWith("/login") ? loginOk() : reply(409, { error: "masih ada transaksi ditahan di shift ini" })));
  await api.login("ryan", "rahasia123");
  await assert.rejects(api.closeShift("7/../../auth/logout", 1), (e) => {
    assert.equal(e.status, 409);
    assert.equal(errorMessage(e), "masih ada transaksi ditahan di shift ini");
    return true;
  });
  assert.equal(calls[1].url, "http://x/api/shifts/7%2F..%2F..%2Fauth%2Flogout/close");
});

test("penjualan: buat, tahan, daftar ditahan, dan bayar memakai endpoint dan field server (tanpa harga)", async () => {
  const sale = { id: 9, number: "INV-1", total: 8500 };
  const { api, calls } = setup((url) => (url.endsWith("/login") ? loginOk() : reply(200, sale)));
  await api.login("ryan", "rahasia123");
  const items = [{ product_id: 1, quantity: 2 }];
  const payments = [{ method: "qris", amount: 17000, reference: "R1" }];
  await api.createSale(items, payments);
  await api.holdSale(items);
  await api.listHeldSales();
  await api.paySale(9, payments);
  assert.equal(calls[1].url, "http://x/api/sales");
  assert.equal(calls[1].method, "POST");
  assert.deepEqual(calls[1].body, { items, payments });
  assert.equal(calls[2].url, "http://x/api/sales/hold");
  assert.deepEqual(calls[2].body, { items });
  assert.equal(calls[3].url, "http://x/api/sales/held");
  assert.equal(calls[3].method, "GET");
  assert.equal(calls[4].url, "http://x/api/sales/9/pay");
  assert.deepEqual(calls[4].body, { payments });
  assert.equal(calls[4].headers.Authorization, "Bearer tok.sig");
});

test("penjualan: pesan server untuk 409/422/400 ditampilkan; id dan barcode di path di-encode", async () => {
  let status = 409;
  const { api, calls } = setup((url) => (url.endsWith("/login") ? loginOk() : reply(status, { error: "pesan server" })));
  await api.login("ryan", "rahasia123");
  for (status of [409, 422, 400]) {
    await assert.rejects(api.paySale("9/../x", []), (e) => e.status === status && errorMessage(e) === "pesan server");
  }
  assert.equal(calls[1].url, "http://x/api/sales/9%2F..%2Fx/pay");
  status = 404;
  assert.equal(await api.productByBarcode("A/B 1"), null);
  assert.equal(calls.at(-1).url, "http://x/api/products/barcode/A%2FB%201");
  status = 500;
  await assert.rejects(api.productByBarcode("8991001"), (e) => e.status === 500);
});

test("riwayat: daftar memakai filter status/limit/offset; id rincian di path di-encode", async () => {
  const { api, calls } = setup((url) => (url.endsWith("/login") ? loginOk() : reply(200, { items: [], total: 0 })));
  await api.login("ryan", "rahasia123");
  await api.listSales({ status: "void", limit: 20, offset: 40 });
  await api.listSales({ status: "", limit: 20, offset: 0 });
  await api.getSale("5/../x");
  assert.equal(calls[1].url, "http://x/api/sales?status=void&limit=20&offset=40");
  assert.equal(calls[1].method, "GET");
  assert.equal(calls[2].url, "http://x/api/sales?limit=20&offset=0");
  assert.equal(calls[3].url, "http://x/api/sales/5%2F..%2Fx");
});

test("void/refund: persetujuan lalu proses; jalur sesuai aksi dan token dikirim di badan", async () => {
  const { api, calls } = setup((url) => (url.endsWith("/login") ? loginOk() : reply(200, { approval_token: "ap.tok" })));
  await api.login("ryan", "rahasia123");
  const approval = { supervisor: "budi", pin: "123456", action: "void", transaksi_id: 9 };
  await api.requestApproval(approval);
  await api.reverseSale(9, "void", { approval_token: "ap.tok", reason: "Salah input" });
  await api.reverseSale(9, "refund", { approval_token: "ap.tok", reason: "Rusak" });
  assert.equal(calls[1].url, "http://x/api/auth/supervisor-approval");
  assert.deepEqual(calls[1].body, approval);
  assert.equal(calls[2].url, "http://x/api/sales/9/void");
  assert.deepEqual(calls[2].body, { approval_token: "ap.tok", reason: "Salah input" });
  assert.equal(calls[3].url, "http://x/api/sales/9/refund");
  assert.equal(calls[3].headers.Authorization, "Bearer tok.sig");
});

test("void/refund: PIN supervisor salah (401) tidak mengakhiri sesi kasir", async () => {
  const { api, storage, unauthorized } = setup((url) =>
    url.endsWith("/login") ? loginOk() : reply(401, { error: "nama pengguna atau kata sandi salah" }));
  await api.login("ryan", "rahasia123");
  await assert.rejects(api.requestApproval({ supervisor: "budi", pin: "000000", action: "void", transaksi_id: 9 }), (e) => {
    assert.equal(e.status, 422);
    assert.equal(errorMessage(e), "nama pengguna atau kata sandi salah");
    return true;
  });
  assert.ok(storage.getItem(SESSION_KEY));
  assert.deepEqual(unauthorized, []);
  // Endpoint lain tetap memperlakukan 401 sebagai sesi berakhir.
  await assert.rejects(api.reverseSale(9, "void", { approval_token: "x", reason: "y" }), (e) => e.status === 401);
  assert.equal(storage.getItem(SESSION_KEY), null);
});
