// Registri 22 layar "POS Modern": peran yang berwenang, alur (next), dan menu navigasi.
// Dipakai oleh app.js (router) dan tests/screens.test.mjs.

export const APP_NAME = "POS Modern";

export const ROLES = {
  kasir: "Kasir",
  kepala_toko: "Kepala Toko",
  owner: "Owner",
};

// Layar pertama setelah login untuk tiap peran.
export const HOME = {
  kasir: "buka-shift",
  kepala_toko: "stok",
  owner: "dashboard",
};

const ALL = ["kasir", "kepala_toko", "owner"];
const KASIR = ["kasir"];
const KEPALA = ["kepala_toko"];
const OWNER = ["owner"];
const KEPALA_OWNER = ["kepala_toko", "owner"];

// nav: tampil di menu samping/atas. Layar tanpa nav dicapai lewat alur (tombol di layar lain).
export const SCREENS = [
  { id: "login", no: 1, title: "Masuk", group: "Akses", roles: ALL, nav: false, next: ["buka-shift", "stok", "dashboard"] },
  { id: "buka-shift", no: 2, title: "Buka Shift", group: "Kasir", roles: KASIR, nav: true, next: ["penjualan"] },
  { id: "penjualan", no: 3, title: "Penjualan", group: "Kasir", roles: KASIR, nav: true, next: ["pembayaran", "transaksi-ditahan", "tutup-shift"] },
  { id: "pembayaran", no: 4, title: "Pembayaran", group: "Kasir", roles: KASIR, nav: false, next: ["struk"] },
  { id: "struk", no: 5, title: "Struk", group: "Kasir", roles: ALL, nav: false, next: ["penjualan", "riwayat"] },
  { id: "transaksi-ditahan", no: 6, title: "Transaksi Ditahan", group: "Kasir", roles: KASIR, nav: true, next: ["penjualan"] },
  { id: "riwayat", no: 7, title: "Riwayat Transaksi", group: "Kasir", roles: ALL, nav: true, next: ["struk", "persetujuan"] },
  { id: "tutup-shift", no: 8, title: "Tutup Shift", group: "Kasir", roles: KASIR, nav: true, next: ["login"] },
  { id: "persetujuan", no: 9, title: "Void / Refund", group: "Supervisi", roles: ["kasir", "kepala_toko"], nav: true, next: ["riwayat"] },
  { id: "stok", no: 10, title: "Stok & Peringatan", group: "Stok", roles: KEPALA_OWNER, nav: true, next: ["penerimaan-barang", "stok-opname", "transfer-stok", "buat-po"] },
  { id: "penerimaan-barang", no: 11, title: "Penerimaan Barang", group: "Stok", roles: KEPALA, nav: true, next: ["stok", "pembelian"] },
  { id: "stok-opname", no: 12, title: "Stok Opname", group: "Stok", roles: KEPALA, nav: true, next: ["stok"] },
  { id: "transfer-stok", no: 13, title: "Transfer Stok", group: "Stok", roles: KEPALA, nav: true, next: ["stok"] },
  { id: "pembelian", no: 14, title: "Pembelian (PO)", group: "Pembelian", roles: KEPALA_OWNER, nav: true, next: ["buat-po", "penerimaan-barang", "supplier"] },
  { id: "buat-po", no: 15, title: "Buat PO", group: "Pembelian", roles: KEPALA_OWNER, nav: false, next: ["pembelian"] },
  { id: "supplier", no: 16, title: "Supplier", group: "Pembelian", roles: KEPALA_OWNER, nav: true, next: ["pembelian"] },
  { id: "dashboard", no: 17, title: "Dashboard Cabang", group: "Owner", roles: OWNER, nav: true, next: ["laporan", "master-produk", "stok"] },
  { id: "master-produk", no: 18, title: "Master Produk", group: "Owner", roles: OWNER, nav: true, next: ["form-produk", "promo"] },
  { id: "form-produk", no: 19, title: "Form Produk & Harga", group: "Owner", roles: OWNER, nav: false, next: ["master-produk"] },
  { id: "promo", no: 20, title: "Promo & Diskon", group: "Owner", roles: OWNER, nav: true, next: ["master-produk"] },
  { id: "laporan", no: 21, title: "Laporan & Ekspor", group: "Owner", roles: OWNER, nav: true, next: ["dashboard"] },
  { id: "pengaturan", no: 22, title: "Pengaturan", group: "Owner", roles: OWNER, nav: true, next: ["dashboard"] },
];

export const byId = (id) => SCREENS.find((s) => s.id === id);

// Layar Masuk bersifat publik: harus bisa dibuka tanpa peran.
export function canAccess(role, id) {
  const s = byId(id);
  if (!s) return false;
  if (id === "login") return true;
  return Boolean(role && s.roles.includes(role));
}

// Menentukan layar yang tampil untuk peran dan hash tertentu.
// Id tak dikenal atau belum masuk -> layar Masuk.
export function resolveScreen(role, rawId) {
  let id = byId(rawId) ? rawId : "login";
  if (!role && id !== "login") id = "login";
  return { id, allowed: canAccess(role, id) };
}

// Apakah elemen mockup disembunyikan untuk peran ini?
// only: daftar peran dipisah spasi (data-only); go: layar tujuan tombol (data-go).
// Hanya menyembunyikan UI; hak akses sebenarnya wajib ditegakkan di server saat backend terhubung.
export function isHidden(role, { only, go } = {}) {
  if (only && !(role && only.split(" ").includes(role))) return true;
  if (go && !canAccess(role, go)) return true;
  return false;
}

export function navFor(role) {
  return SCREENS.filter((s) => s.nav && canAccess(role, s.id));
}
