// Klien API autentikasi & pengguna POS Modern. Token disimpan di sessionStorage (hilang saat tab ditutup);
// hak akses sebenarnya selalu ditegakkan server, peran di sini hanya untuk menyesuaikan tampilan.

import { ROLES } from "./screens.mjs";

export const SESSION_KEY = "pos-modern-session";

export class ApiError extends Error {
  constructor(status, message, retryAfter = 0) {
    super(message);
    this.name = "ApiError";
    this.status = status;
    this.retryAfter = retryAfter; // detik, dari header Retry-After (HTTP 429)
  }
}

// Pesan yang aman ditampilkan; isi dari server dipakai bila ada, karena sudah berbahasa Indonesia.
export function errorMessage(err) {
  if (!(err instanceof ApiError)) return "Tidak dapat terhubung ke server. Periksa koneksi lalu coba lagi.";
  if (err.status === 429) {
    const menit = Math.max(1, Math.ceil(err.retryAfter / 60));
    return `Terlalu banyak percobaan gagal. Coba lagi sekitar ${menit} menit lagi.`;
  }
  if (err.status === 401) return err.message || "Sesi tidak berlaku. Silakan masuk kembali.";
  if (err.status === 403) return "Peran Anda tidak berwenang untuk aksi ini.";
  if (err.status >= 500) return "Server sedang bermasalah. Coba lagi sebentar lagi.";
  return err.message || "Permintaan ditolak server.";
}

export function createSessionStore(storage) {
  return {
    load() {
      let s;
      try {
        s = JSON.parse(storage.getItem(SESSION_KEY));
      } catch {
        s = null;
      }
      const valid = s && typeof s.token === "string" && s.token && s.user && ROLES[s.user.role];
      const expired = valid && s.expiresAt && Date.parse(s.expiresAt) <= Date.now();
      if (!valid || expired) {
        storage.removeItem(SESSION_KEY);
        return null;
      }
      return s;
    },
    save(s) {
      storage.setItem(SESSION_KEY, JSON.stringify({ token: s.token, expiresAt: s.expiresAt, user: s.user }));
    },
    clear() {
      storage.removeItem(SESSION_KEY);
    },
  };
}

// fetchFn dan storage diinjeksi agar bisa dites tanpa browser.
export function createApi({ fetchFn = (...a) => fetch(...a), storage, base = "", onUnauthorized = () => {} }) {
  const store = createSessionStore(storage);

  // keep401: 401 berarti kredensial pihak lain salah (bukan sesi kasir berakhir); sesi tidak dihapus dan galatnya 422.
  // blob: jawaban berupa berkas (ekspor), bukan JSON.
  async function request(method, path, { body, auth = true, keep401 = false, blob = false } = {}) {
    const headers = { Accept: "application/json" };
    if (body !== undefined) headers["Content-Type"] = "application/json";
    if (auth) {
      const s = store.load();
      if (!s) {
        onUnauthorized();
        throw new ApiError(401, "Sesi tidak berlaku. Silakan masuk kembali.");
      }
      headers.Authorization = `Bearer ${s.token}`;
    }
    const res = await fetchFn(base + path, { method, headers, body: body === undefined ? undefined : JSON.stringify(body) });
    if (res.ok) {
      if (res.status === 204) return null;
      return blob ? res.blob() : res.json();
    }
    let message = "";
    try {
      message = (await res.json()).error || "";
    } catch {
      // isi bukan JSON (mis. galat proxy): pakai pesan bawaan di errorMessage
    }
    if (res.status === 401 && keep401) throw new ApiError(422, message);
    if (res.status === 401 && auth) {
      store.clear();
      onUnauthorized();
    }
    throw new ApiError(res.status, message, Number(res.headers?.get?.("Retry-After")) || 0);
  }

  const userPath = (id, tail = "") => `/api/users/${encodeURIComponent(id)}${tail}`;
  const branchPath = (id, tail = "") => `/api/branches/${encodeURIComponent(id)}${tail}`;
  const registerPath = (id, tail = "") => `/api/registers/${encodeURIComponent(id)}${tail}`;
  const productPath = (id, tail = "") => `/api/products/${encodeURIComponent(id)}${tail}`;
  // Parameter kosong atau false tidak dikirim.
  const queryString = (params) => {
    const q = new URLSearchParams();
    for (const [k, v] of Object.entries(params)) if (v !== undefined && v !== "" && v !== false) q.set(k, String(v));
    const s = q.toString();
    return s ? `?${s}` : "";
  };

  return {
    session: () => store.load(),
    async login(username, password) {
      const r = await request("POST", "/api/auth/login", { body: { username, password }, auth: false });
      store.save({ token: r.token, expiresAt: r.expires_at, user: r.user });
      return r.user;
    },
    // Logout mencabut semua token di server; sesi lokal dihapus apa pun hasilnya.
    async logout() {
      try {
        if (store.load()) await request("POST", "/api/auth/logout");
      } catch {
        // token sudah tidak sah atau server tak terjangkau: tetap keluar di sisi klien
      } finally {
        store.clear();
      }
    },
    async me() {
      const user = await request("GET", "/api/auth/me");
      const s = store.load();
      if (s) store.save({ ...s, user });
      return user;
    },
    listUsers: () => request("GET", "/api/users"),
    createUser: (u) => request("POST", "/api/users", { body: u }),
    updateUser: (id, patch) => request("PATCH", userPath(id), { body: patch }),
    setActive: (id, active) => request("POST", userPath(id, active ? "/activate" : "/deactivate")),
    resetCredentials: (id, cred) => request("POST", userPath(id, "/credentials"), { body: cred }),
    unlock: (id) => request("POST", userPath(id, "/unlock")),
    listBranches: () => request("GET", "/api/branches"),
    createBranch: (b) => request("POST", "/api/branches", { body: b }),
    updateBranch: (id, patch) => request("PATCH", branchPath(id), { body: patch }),
    setBranchActive: (id, active) => request("POST", branchPath(id, active ? "/activate" : "/deactivate")),
    listRegisters: (branchId) => request("GET", branchPath(branchId, "/registers")),
    createRegister: (branchId, r) => request("POST", branchPath(branchId, "/registers"), { body: r }),
    updateRegister: (id, patch) => request("PATCH", registerPath(id), { body: patch }),
    setRegisterActive: (id, active) => request("POST", registerPath(id, active ? "/activate" : "/deactivate")),
    listProducts: ({ q, category, includeInactive, limit, offset } = {}) =>
      request("GET", "/api/products" + queryString({ q, category, include_inactive: includeInactive, limit, offset })),
    createProduct: (p) => request("POST", "/api/products", { body: p }),
    updateProduct: (id, patch) => request("PATCH", productPath(id), { body: patch }),
    setProductActive: (id, active) => request("POST", productPath(id, active ? "/activate" : "/deactivate")),
    // Shift terbuka milik kasir yang masuk, atau null bila belum ada (server menjawab 404).
    async currentShift() {
      try {
        return await request("GET", "/api/shifts/current");
      } catch (ex) {
        if (ex instanceof ApiError && ex.status === 404) return null;
        throw ex;
      }
    },
    openShift: (registerId, openingCash) =>
      request("POST", "/api/shifts", { body: { register_id: registerId, opening_cash: openingCash } }),
    closeShift: (id, closingCash) =>
      request("POST", `/api/shifts/${encodeURIComponent(id)}/close`, { body: { closing_cash: closingCash } }),
    // Barcode persis (hasil scan); server menjawab 404 bila tidak ada produk aktif dengan barcode itu.
    async productByBarcode(code) {
      try {
        return await request("GET", `/api/products/barcode/${encodeURIComponent(code)}`);
      } catch (ex) {
        if (ex instanceof ApiError && ex.status === 404) return null;
        throw ex;
      }
    },
    // Harga tidak dikirim: server memakai harga jual master produk. items: [{ product_id, quantity }].
    createSale: (items, payments) => request("POST", "/api/sales", { body: { items, payments } }),
    holdSale: (items) => request("POST", "/api/sales/hold", { body: { items } }),
    listHeldSales: () => request("GET", "/api/sales/held"),
    paySale: (id, payments) => request("POST", `/api/sales/${encodeURIComponent(id)}/pay`, { body: { payments } }),
    // Riwayat menurut peran (server yang membatasi): { items, total } tanpa rincian item/pembayaran.
    listSales: ({ status, limit, offset } = {}) => request("GET", "/api/sales" + queryString({ status, limit, offset })),
    getSale: (id) => request("GET", `/api/sales/${encodeURIComponent(id)}`),
    // Kasir meminta token sekali pakai (berlaku 2 menit) setelah supervisor memasukkan PIN/kata sandinya.
    // PIN/kata sandi supervisor yang salah dijawab 401 oleh server; itu bukan berakhirnya sesi kasir.
    requestApproval: (body) => request("POST", "/api/auth/supervisor-approval", { body, keep401: true }),
    reverseSale: (id, action, body) =>
      request("POST", `/api/sales/${encodeURIComponent(id)}/${action === "refund" ? "refund" : "void"}`, { body }),
    // low: hanya produk di bawah stok minimum. Kepala Toko hanya boleh cabangnya sendiri (server yang membatasi).
    listStock: (branchId, { q, limit, offset, low } = {}) =>
      request("GET", branchPath(branchId, "/stock") + queryString({ q, limit, offset, low })),
    // Kepala Toko saja; selalu dicatat di cabang pengguna. items: [{ product_id, quantity, unit_cost }].
    createReceipt: (body) => request("POST", "/api/stock/receipts", { body }),
    // items: [{ product_id, physical_quantity }]; jawabannya { items: [selisih per produk] }.
    createOpname: (body) => request("POST", "/api/stock/opnames", { body }),
    // Kepala Toko saja; cabang asal selalu cabang pengguna. Stok langsung berpindah (tidak ada status "dikirim").
    // items: [{ product_id, quantity }]; jawabannya transfer lengkap dengan nomor dan itemnya.
    createTransfer: (body) => request("POST", "/api/stock/transfers", { body }),
    // Supplier dan PO: Kepala Toko (cabangnya) dan Owner. Daftar PO: { items, total } tanpa rincian barang;
    // rincian (items dengan jumlah diterima) dari getPurchase. Daftar supplier: { items, total }.
    listSuppliers: ({ q, limit, offset } = {}) => request("GET", "/api/suppliers" + queryString({ q, limit, offset })),
    createSupplier: (s) => request("POST", "/api/suppliers", { body: s }),
    updateSupplier: (id, patch) => request("PATCH", `/api/suppliers/${encodeURIComponent(id)}`, { body: patch }),
    listPurchases: ({ status, branch_id, limit, offset } = {}) =>
      request("GET", "/api/purchases" + queryString({ status, branch_id, limit, offset })),
    getPurchase: (id) => request("GET", `/api/purchases/${encodeURIComponent(id)}`),
    // items: [{ product_id, quantity, unit_cost }]; send true = langsung dipesan; branch_id hanya untuk Owner.
    createPurchase: (body) => request("POST", "/api/purchases", { body }),
    sendPurchase: (id) => request("POST", `/api/purchases/${encodeURIComponent(id)}/send`),
    cancelPurchase: (id) => request("POST", `/api/purchases/${encodeURIComponent(id)}/cancel`),
    // Kepala Toko saja, PO cabangnya, status dipesan; boleh sebagian. Jawabannya penerimaan (nomor, total).
    receivePurchase: (id, body) => request("POST", `/api/purchases/${encodeURIComponent(id)}/receipts`, { body }),
    // Promo: Owner saja. Daftar: { items, total }, terbaru dulu. Cakupan produk/cabang hanya bisa diisi saat
    // membuat; PATCH mengubah nama, jenis, nilai, dan periode.
    listPromos: ({ limit, offset } = {}) => request("GET", "/api/promos" + queryString({ limit, offset })),
    createPromo: (p) => request("POST", "/api/promos", { body: p }),
    updatePromo: (id, patch) => request("PATCH", `/api/promos/${encodeURIComponent(id)}`, { body: patch }),
    setPromoActive: (id, active) => request("POST", `/api/promos/${encodeURIComponent(id)}/${active ? "activate" : "deactivate"}`),
    // Laporan omzet, HPP, dan laba kotor: Owner saja (memuat HPP). params: { from, to, branch_id, group_by } dengan
    // tanggal YYYY-MM-DD; jawabannya { from, to, group_by, totals, rows }. Ekspor mengembalikan Blob (format csv/xlsx).
    getSalesReport: (params) => request("GET", "/api/reports/sales" + queryString(params)),
    exportSalesReport: (params, format) =>
      request("GET", "/api/reports/sales/export" + queryString({ ...params, format }), { blob: true }),
    // Peringatan stok di bawah minimum, paling kritis dulu: { items, total }. Owner: semua cabang (atau branch_id).
    listStockAlerts: ({ branch_id, limit, offset } = {}) =>
      request("GET", "/api/stock/alerts" + queryString({ branch_id, limit, offset })),
    getProduct: (id) => request("GET", productPath(id)),
    setMinimum: (branchId, productId, minimum) =>
      request("PUT", branchPath(branchId, `/stock/${encodeURIComponent(productId)}/minimum`), { body: { minimum } }),
  };
}
