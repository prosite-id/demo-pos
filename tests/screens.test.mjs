import assert from "node:assert/strict";
import { spawnSync } from "node:child_process";
import { readFileSync } from "node:fs";
import test from "node:test";
import { fileURLToPath } from "node:url";

import { APP_NAME, HOME, ROLES, SCREENS, byId, canAccess, isHidden, navFor, resolveScreen } from "../app/screens.mjs";

const html = readFileSync(new URL("../app/index.html", import.meta.url), "utf8");
const sections = Object.fromEntries(
  [...html.matchAll(/<section data-screen="([^"]+)"[\s\S]*?<\/section>/g)].map((m) => [m[1], m[0]]),
);

test("ada tepat 22 layar dengan id dan nomor unik berurutan", () => {
  assert.equal(SCREENS.length, 22);
  assert.equal(new Set(SCREENS.map((s) => s.id)).size, 22);
  assert.deepEqual(SCREENS.map((s) => s.no), Array.from({ length: 22 }, (_, i) => i + 1));
});

test("setiap layar punya section di index.html, tanpa section berlebih", () => {
  assert.deepEqual(Object.keys(sections).sort(), SCREENS.map((s) => s.id).sort());
});

test("setiap layar hanya memakai peran yang dikenal", () => {
  for (const s of SCREENS) {
    assert.ok(s.roles.length > 0, s.id);
    for (const r of s.roles) assert.ok(ROLES[r], `${s.id}: peran ${r}`);
  }
});

test("tujuan alur (next dan data-go) selalu menunjuk layar yang ada", () => {
  for (const s of SCREENS) for (const n of s.next) assert.ok(byId(n), `${s.id} -> ${n}`);
  for (const [id, markup] of Object.entries(sections)) {
    for (const m of markup.matchAll(/data-go="([^"]+)"/g)) assert.ok(byId(m[1]), `${id} -> ${m[1]}`);
  }
});

test("tiap alur bisa dilalui minimal satu peran (tidak ada tautan mati)", () => {
  for (const s of SCREENS) {
    for (const n of s.next) {
      const shared = s.roles.some((r) => canAccess(r, n));
      assert.ok(shared, `${s.id} -> ${n} tidak bisa dilalui peran mana pun`);
    }
  }
});

test("layar awal tiap peran bisa diakses peran itu", () => {
  for (const role of Object.keys(ROLES)) assert.ok(canAccess(role, HOME[role]), role);
});

test("tiap peran bisa menjangkau semua layarnya lewat menu atau alur", () => {
  for (const role of Object.keys(ROLES)) {
    const seen = new Set(navFor(role).map((s) => s.id));
    seen.add(HOME[role]);
    let grew = true;
    while (grew) {
      grew = false;
      for (const id of [...seen]) {
        for (const n of byId(id).next) {
          if (canAccess(role, n) && !seen.has(n)) {
            seen.add(n);
            grew = true;
          }
        }
      }
    }
    const expected = SCREENS.filter((s) => s.roles.includes(role)).map((s) => s.id);
    for (const id of expected) assert.ok(seen.has(id) || id === "login", `${role} tidak bisa menjangkau ${id}`);
  }
});

test("batas wewenang: kasir tidak bisa ke layar Kepala Toko/Owner, owner tidak mengurus shift kasir", () => {
  for (const id of ["stok", "stok-opname", "transfer-stok", "penerimaan-barang", "master-produk", "form-produk", "promo", "laporan", "dashboard", "pengaturan"]) {
    assert.equal(canAccess("kasir", id), false, id);
  }
  for (const id of ["master-produk", "form-produk", "promo", "laporan", "dashboard", "pengaturan"]) {
    assert.equal(canAccess("kepala_toko", id), false, id);
  }
  for (const id of ["stok-opname", "transfer-stok", "penerimaan-barang"]) assert.equal(canAccess("kepala_toko", id), true, id);
  assert.equal(canAccess("owner", "buka-shift"), false);
  assert.equal(canAccess(null, "penjualan"), false);
});

test("layar yang dapat dibuka kasir tidak punya input harga atau tombol hapus transaksi", () => {
  for (const s of SCREENS.filter((s) => s.roles.includes("kasir"))) {
    const markup = sections[s.id];
    assert.doesNotMatch(markup, /<input[^>]*name="harga/i, `${s.id}: input harga`);
    assert.doesNotMatch(markup, /<button[^>]*>\s*(hapus|delete)/i, `${s.id}: tombol hapus`);
  }
});

test("layar Masuk publik: bisa dibuka tanpa peran dan tidak tampil 'tidak berwenang'", () => {
  assert.equal(canAccess(null, "login"), true);
  assert.deepEqual(resolveScreen(null, "login"), { id: "login", allowed: true });
  // Belum masuk atau hash tak dikenal -> diarahkan ke Masuk, bukan ditolak.
  assert.deepEqual(resolveScreen(null, ""), { id: "login", allowed: true });
  assert.deepEqual(resolveScreen(null, "penjualan"), { id: "login", allowed: true });
  assert.deepEqual(resolveScreen(null, "tidak-ada"), { id: "login", allowed: true });
});

test("resolveScreen: peran yang sudah masuk hanya mendapat layar yang berwenang", () => {
  assert.deepEqual(resolveScreen("kasir", "penjualan"), { id: "penjualan", allowed: true });
  assert.deepEqual(resolveScreen("kasir", "laporan"), { id: "laporan", allowed: false });
  assert.deepEqual(resolveScreen("owner", "buka-shift"), { id: "buka-shift", allowed: false });
  for (const role of Object.keys(ROLES)) assert.equal(resolveScreen(role, HOME[role]).allowed, true, role);
});

test("layar Masuk memakai nama pengguna + kata sandi, bukan pilihan peran bebas", () => {
  assert.match(sections.login, /<form id="login-form"/);
  assert.match(sections.login, /<input id="login-user" name="username"/);
  assert.match(sections.login, /<input id="login-pass" name="password"[^>]*type="password"/);
  assert.match(sections.login, /autocomplete="current-password"/);
  assert.doesNotMatch(sections.login, /data-login-role/);
  assert.doesNotMatch(html, /data-login-role/);
});

test("layar Masuk responsif dan punya tombol lihat/sembunyikan kata sandi yang dihubungkan app.js", () => {
  const l = sections.login;
  // Satu kolom di HP; panel merek dan formulir berdampingan mulai lg.
  assert.match(l, /grid lg:grid-cols-5/);
  assert.equal([...l.matchAll(/<form\b/g)].length, 1);
  assert.match(l, /<button id="login-pass-toggle" data-toggle-password="login-pass" type="button"[^>]*aria-controls="login-pass" aria-pressed="false"/);
  assert.match(l, /<p id="login-error"[^>]*role="alert"/);
  // Kolom kata sandi tetap tersembunyi secara bawaan; hanya app.js yang mengubahnya.
  assert.match(l, /<input id="login-pass" name="password"[^>]*type="password"/);
  const app = readFileSync(new URL("../app/app.js", import.meta.url), "utf8");
  assert.match(app, /e\.target\.closest\("\[data-toggle-password\]"\)/);
  assert.match(app, /setPasswordVisible\(\$\("#login-pass"\), false\)/);
});

test("Pengaturan: kelola pengguna & peran hanya Owner, form tidak bersarang, semua peran bisa dipilih", () => {
  assert.deepEqual(byId("pengaturan").roles, ["owner"]);
  const p = sections.pengaturan;
  for (const id of ["users-body", "user-form", "cred-form", "user-add"]) assert.match(p, new RegExp(`id="${id}"`), id);
  for (const role of Object.keys(ROLES)) assert.match(p, new RegExp(`<option value="${role}">`), role);
  // Tidak ada <form> di dalam <form>.
  let depth = 0;
  for (const m of p.matchAll(/<(\/?)form\b/g)) {
    depth += m[1] ? -1 : 1;
    assert.ok(depth <= 1, "form bersarang");
  }
  assert.equal(depth, 0);
  // Kata sandi dan PIN tidak boleh tampil sebagai teks biasa.
  for (const id of ["user-password", "user-pin", "cred-password", "cred-pin"]) {
    assert.match(p, new RegExp(`id="${id}"[^>]*type="password"`), id);
  }
});

test("Pengaturan: panel cabang & mesin kasir ada, form tidak bersarang, hanya Owner yang membukanya", () => {
  const p = sections.pengaturan;
  for (const id of [
    "branches-body", "branch-form", "branch-add", "branch-code", "branch-name", "branch-address",
    "registers-section", "registers-body", "register-form", "register-add", "register-code", "register-name",
  ]) {
    assert.match(p, new RegExp(`id="${id}"`), id);
  }
  assert.equal(canAccess("kepala_toko", "pengaturan"), false);
  assert.equal(canAccess("kasir", "pengaturan"), false);
  // Form cabang dan mesin kasir didaftarkan sebagai formulir nyata di app.js.
  const app = readFileSync(new URL("../app/app.js", import.meta.url), "utf8");
  assert.match(app, /"branch-form": saveBranch/);
  assert.match(app, /"register-form": saveRegister/);
});

test("Master Produk & Form Produk: hanya Owner, elemen penting ada, form tidak bersarang, terdaftar di app.js", () => {
  assert.deepEqual(byId("master-produk").roles, ["owner"]);
  assert.deepEqual(byId("form-produk").roles, ["owner"]);
  for (const role of ["kasir", "kepala_toko"]) {
    assert.equal(canAccess(role, "master-produk"), false, role);
    assert.equal(canAccess(role, "form-produk"), false, role);
  }
  for (const id of ["product-search", "product-q", "product-inactive", "products-body", "products-prev", "products-next"]) {
    assert.match(sections["master-produk"], new RegExp(`id="${id}"`), id);
  }
  const form = sections["form-produk"];
  for (const id of ["product-form", "p-sku", "p-barcode", "p-nama", "p-kat", "p-satuan", "p-hb", "p-hj", "p-cabang", "p-min", "product-save", "product-form-error"]) {
    assert.match(form, new RegExp(`id="${id}"`), id);
  }
  assert.equal([...form.matchAll(/<form\b/g)].length, 1);
  // Tombol simpan benar-benar mengirim formulir (bukan sekadar pindah layar seperti mockup lama); Batal kembali ke daftar.
  assert.doesNotMatch(form, /<button[^>]*data-go="master-produk"[^>]*id="product-save"|<button[^>]*id="product-save"[^>]*data-go/);
  assert.match(form, /data-go="master-produk" type="button"/);
  const app = readFileSync(new URL("../app/app.js", import.meta.url), "utf8");
  assert.match(app, /"product-search": searchProducts/);
  assert.match(app, /"product-form": saveProduct/);
});

test("isHidden: data-only dan data-go digabung dan tidak saling menimpa", () => {
  assert.equal(isHidden("kasir", { only: "kepala_toko" }), true);
  assert.equal(isHidden("kepala_toko", { only: "kepala_toko" }), false);
  assert.equal(isHidden(null, { only: "kasir" }), true);
  assert.equal(isHidden("kasir", { only: "kasir", go: "stok" }), true);
  assert.equal(isHidden("kasir", { only: "kasir", go: "riwayat" }), false);
  assert.equal(isHidden("owner", { go: "persetujuan" }), true);
  assert.equal(isHidden(null, { go: "login" }), false);
  assert.equal(isHidden("kasir", {}), false);
});

test("void/refund: formulir nyata hanya untuk Kasir (server hanya menerima pengajuan Kasir); Kepala Toko hanya diberi penjelasan", () => {
  const p = sections.persetujuan;
  assert.deepEqual(byId("persetujuan").roles, ["kasir", "kepala_toko"]);
  for (const id of ["reversal-form", "alasan", "spv-user", "spv-type", "pin-spv", "reversal-error", "reversal-submit", "reversal-done"]) {
    assert.match(p, new RegExp(`id="${id}"`), id);
  }
  // Satu kolom PIN/kata sandi dan satu formulir; tidak ada lagi antrean persetujuan atau data mockup.
  assert.equal([...p.matchAll(/id="pin-spv"/g)].length, 1);
  assert.equal([...p.matchAll(/<form\b/g)].length, 1);
  assert.doesNotMatch(p, /INV-00|Antrean persetujuan|Sari/);
  assert.match(p, /<div data-only="kepala_toko" class="card/);
  assert.doesNotMatch(p, /data-only="kasir"/); // visibilitas formulir diatur app.js
  assert.equal(isHidden("kasir", { only: "kepala_toko" }), true);
  assert.equal(isHidden("kepala_toko", { only: "kepala_toko" }), false);
});

test("Riwayat: tabel diisi dari server (tanpa baris mockup); tombol ajukan dibuat app.js hanya untuk Kasir", () => {
  const r = sections.riwayat;
  for (const id of ["history-body", "history-status", "history-prev", "history-next", "history-msg"]) {
    assert.match(r, new RegExp(`id="${id}"`), id);
  }
  assert.doesNotMatch(r, /INV-00/);
  assert.doesNotMatch(r, /data-go="persetujuan"/);
});

test("Buka Shift & Tutup Shift: hanya Kasir, formulir nyata tanpa angka mockup, terdaftar di app.js", () => {
  assert.deepEqual(byId("buka-shift").roles, ["kasir"]);
  assert.deepEqual(byId("tutup-shift").roles, ["kasir"]);
  for (const role of ["kepala_toko", "owner"]) {
    assert.equal(canAccess(role, "buka-shift"), false, role);
    assert.equal(canAccess(role, "tutup-shift"), false, role);
  }
  const buka = sections["buka-shift"];
  for (const id of ["shift-open-form", "shift-register", "modal-awal", "shift-open-error", "shift-open-submit", "shift-running"]) {
    assert.match(buka, new RegExp(`id="${id}"`), id);
  }
  // Mulai Shift mengirim formulir ke server; tidak lagi tombol yang langsung pindah ke Penjualan.
  assert.doesNotMatch(buka, /<button[^>]*id="shift-open-submit"[^>]*data-go|<button[^>]*data-go[^>]*id="shift-open-submit"/);
  assert.doesNotMatch(buka, /Sari Wulandari|catatan-shift/);
  const tutup = sections["tutup-shift"];
  for (const id of ["shift-close-form", "uang-laci", "shift-close-diff", "shift-close-error", "shift-close-submit", "shift-close-done", "shift-close-empty"]) {
    assert.match(tutup, new RegExp(`id="${id}"`), id);
  }
  assert.doesNotMatch(tutup, /Rp 1\.745\.000|Rp 1\.245\.000/);
  assert.equal([...tutup.matchAll(/<form\b/g)].length, 1);
  assert.doesNotMatch(tutup, /<button[^>]*id="shift-close-submit"[^>]*data-logout|<button[^>]*data-logout[^>]*id="shift-close-submit"/);
  const app = readFileSync(new URL("../app/app.js", import.meta.url), "utf8");
  assert.match(app, /"shift-open-form": submitOpenShift/);
  assert.match(app, /"shift-close-form": submitCloseShift/);
});

test("Tutup Shift dan tombol Keluar menghapus sesi (data-logout), bukan sekadar pindah ke login", () => {
  // Setelah shift berhasil ditutup, panel hasil menampilkan tombol Keluar.
  assert.match(sections["tutup-shift"], /<button data-logout /);
  assert.doesNotMatch(sections["tutup-shift"], /data-go="login"/);
  assert.match(html, /<button id="logout" data-logout /);
  // app.js memanggil logout() -> api.logout() (cabut token di server lalu hapus sesi lokal; dites di api.test.mjs).
  const app = readFileSync(new URL("../app/app.js", import.meta.url), "utf8");
  assert.match(app, /\[data-logout\]"\)\) \{\s*logout\(\);/);
  assert.match(app, /async function logout\(\) \{[\s\S]*?await api\.logout\(\)/);
});

test("app.js (modul browser, tak bisa diimpor di Node) lolos pemeriksaan sintaks", () => {
  const r = spawnSync(process.execPath, ["--check", fileURLToPath(new URL("../app/app.js", import.meta.url))], { encoding: "utf8" });
  assert.equal(r.status, 0, r.stderr);
});

test("app.js tidak menyisipkan data server lewat innerHTML/insertAdjacentHTML (cegah XSS)", () => {
  const app = readFileSync(new URL("../app/app.js", import.meta.url), "utf8");
  assert.doesNotMatch(app, /innerHTML|insertAdjacentHTML|outerHTML|document\.write/);
});

test("tanpa handler inline (onclick dan sejenisnya) agar CSP ketat memungkinkan", () => {
  assert.doesNotMatch(html, /\son[a-z]+\s*=\s*["']/i);
});

test("pembayaran: tunai, QRIS, transfer dengan nomor referensi; tanpa kartu", () => {
  const p = sections.pembayaran;
  for (const label of [">Tunai<", ">QRIS<", ">Transfer<", "Nomor referensi"]) assert.ok(p.includes(label), label);
  assert.doesNotMatch(p, /kartu/i);
});

test("Penjualan, Pembayaran, Struk, Transaksi Ditahan: elemen nyata ada, tanpa data mockup, formulir terdaftar di app.js", () => {
  const ids = {
    penjualan: ["sale-search", "sale-q", "sale-products", "cart-lines", "cart-total", "cart-pay", "cart-hold", "sale-no-shift"],
    pembayaran: ["pay-form", "pay-amount", "pay-ref", "pay-total", "pay-change", "pay-error", "pay-submit", "pay-back"],
    struk: ["receipt", "receipt-lines", "receipt-meta", "receipt-empty"],
    "transaksi-ditahan": ["held-list", "held-empty", "held-msg"],
  };
  for (const [screen, list] of Object.entries(ids)) {
    for (const id of list) assert.match(sections[screen], new RegExp(`id="${id}"`), `${screen}: ${id}`);
  }
  // Tombol Bayar dan Selesaikan Pembayaran mengirim ke server, bukan sekadar pindah layar.
  assert.doesNotMatch(sections.penjualan, /<button[^>]*id="cart-pay"[^>]*data-go/);
  assert.doesNotMatch(sections.pembayaran, /data-go="struk"/);
  assert.equal([...sections.pembayaran.matchAll(/<form\b/g)].length, 1);
  for (const screen of Object.keys(ids)) assert.doesNotMatch(sections[screen], /97\.375|Kopi Susu|INV-0042|Pelanggan mengambil/, screen);
  const app = readFileSync(new URL("../app/app.js", import.meta.url), "utf8");
  assert.match(app, /"sale-search": submitSaleSearch/);
  assert.match(app, /"pay-form": submitPayment/);
});

test("struk mendukung 58mm dan 80mm", () => {
  assert.match(sections.struk, /data-receipt-width="58"/);
  assert.match(sections.struk, /data-receipt-width="80"/);
});

test("cetak struk: lebar kertas lewat data-width, CSS cetak hanya untuk struk, dan tombol cetak menunggu transaksi", () => {
  assert.match(html, /<div id="receipt" data-width="80"/);
  assert.doesNotMatch(html, /id="receipt"[^>]*style=/);
  for (const w of [58, 80]) assert.match(html, new RegExp(`#receipt\\[data-width="${w}"\\] \\{ width: ${w}mm`));
  assert.match(html, /@media print/);
  assert.match(html, /body\[data-printing="receipt"\]/);
  assert.match(sections.struk, /<button[^>]*id="receipt-print"[^>]*data-print[^>]*disabled/);
  const app = readFileSync(new URL("../app/app.js", import.meta.url), "utf8");
  assert.match(app, /addEventListener\("beforeprint"/);
  assert.match(app, /addEventListener\("afterprint"/);
  assert.match(app, /receiptPageCss\(/);
});

test("fase 1: tidak ada marketplace atau e-Faktur, dan memakai nama POS Modern", () => {
  assert.equal(APP_NAME, "POS Modern");
  assert.match(html, /<title>POS Modern<\/title>/);
  assert.doesNotMatch(html, /marketplace|e-?faktur|kasirpro/i);
});
