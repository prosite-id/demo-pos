// Ikon menu samping: satu ikon garis tebal (viewBox 24, stroke) per layar yang tampil di menu.
// Hanya data path; app.js membangun elemen SVG lewat DOM (bukan innerHTML) dan memberi warna lewat currentColor.

export const ICON_VIEWBOX = "0 0 24 24";
export const ICON_STROKE_WIDTH = 2.75; // tebal

const FALLBACK = ["M12 4a8 8 0 100 16 8 8 0 000-16z"];

export const NAV_ICONS = {
  "buka-shift": ["M12 3a9 9 0 100 18 9 9 0 000-18z", "M12 7v5l3 2"],
  penjualan: ["M3 4h2l2.4 11h9.2L19 8H6.2", "M9 20h.01", "M17 20h.01"],
  "transaksi-ditahan": ["M8 5v14", "M16 5v14"],
  riwayat: ["M6 3h12v18l-3-2-3 2-3-2-3 2z", "M9 8h6", "M9 12h6"],
  "tutup-shift": ["M6 11h12v9H6z", "M8 11V8a4 4 0 018 0v3"],
  persetujuan: ["M12 3l8 3v6c0 4.5-3.2 8-8 9-4.8-1-8-4.5-8-9V6z", "M9 12l2 2 4-4"],
  stok: ["M3 7l9-4 9 4v10l-9 4-9-4z", "M3 7l9 4 9-4", "M12 11v10"],
  "penerimaan-barang": ["M12 3v12", "M7 10l5 5 5-5", "M4 20h16"],
  "stok-opname": ["M8 5H6v16h12V5h-2", "M9 3h6v4H9z", "M9 14l2 2 4-4"],
  "transfer-stok": ["M4 8h14", "M14 4l4 4-4 4", "M20 16H6", "M10 12l-4 4 4 4"],
  pembelian: ["M5 8h14l-1 13H6z", "M9 8V6a3 3 0 016 0v2"],
  supplier: ["M2 6h11v10H2z", "M13 9h4l4 4v3h-8", "M7 19h.01", "M17 19h.01"],
  dashboard: ["M4 4h7v9H4z", "M13 4h7v5h-7z", "M13 11h7v9h-7z", "M4 15h7v5H4z"],
  "master-produk": ["M3 12V4h8l10 10-8 8z", "M7.5 8h.01"],
  promo: ["M19 5L5 19", "M7.5 7.5h.01", "M16.5 16.5h.01"],
  laporan: ["M5 20V10", "M12 20V4", "M19 20v-7"],
  pengaturan: ["M4 7h16", "M4 17h16", "M14 4v6", "M8 14v6"],
};

export const iconPaths = (id) => NAV_ICONS[id] ?? FALLBACK;
