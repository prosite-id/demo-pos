import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import test from "node:test";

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

test("layar Masuk punya tombol pilih peran untuk semua peran", () => {
  for (const role of Object.keys(ROLES)) assert.match(sections.login, new RegExp(`data-login-role="${role}"`));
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

test("void/refund: Kasir hanya mengajukan; PIN supervisor dan tombol setujui khusus Kepala Toko", () => {
  const p = sections.persetujuan;
  assert.match(p, /<button data-only="kasir"[^>]*>Ajukan<\/button>/);
  assert.match(p, /<button data-only="kepala_toko"[^>]*>Setujui/);
  assert.match(p, /<div data-only="kepala_toko"><label[^>]*>PIN supervisor<\/label><input id="pin-spv"/);
  // Tidak ada tombol setujui atau kolom PIN lain di luar elemen khusus Kepala Toko.
  assert.equal([...p.matchAll(/Setujui/g)].length, 1);
  assert.equal([...p.matchAll(/id="pin-spv"/g)].length, 1);
  for (const role of ["kasir", "owner", null]) {
    assert.equal(isHidden(role, { only: "kepala_toko" }), true, String(role));
  }
});

test("Tutup Shift dan tombol Keluar menghapus sesi (data-logout), bukan sekadar pindah ke login", () => {
  assert.match(sections["tutup-shift"], /<button data-logout /);
  assert.doesNotMatch(sections["tutup-shift"], /data-go="login"/);
  assert.match(html, /<button id="logout" data-logout /);
  const app = readFileSync(new URL("../app/app.js", import.meta.url), "utf8");
  assert.match(app, /\[data-logout\][\s\S]*?sessionStorage\.removeItem\(ROLE_KEY\)/);
});

test("tanpa handler inline (onclick dan sejenisnya) agar CSP ketat memungkinkan", () => {
  assert.doesNotMatch(html, /\son[a-z]+\s*=\s*["']/i);
});

test("pembayaran: tunai, QRIS, transfer dengan nomor referensi; tanpa kartu", () => {
  const p = sections.pembayaran;
  for (const label of [">Tunai<", ">QRIS<", ">Transfer<", "Nomor referensi"]) assert.ok(p.includes(label), label);
  assert.doesNotMatch(p, /kartu/i);
});

test("struk mendukung 58mm dan 80mm", () => {
  assert.match(sections.struk, /data-receipt-width="58"/);
  assert.match(sections.struk, /data-receipt-width="80"/);
});

test("fase 1: tidak ada marketplace atau e-Faktur, dan memakai nama POS Modern", () => {
  assert.equal(APP_NAME, "POS Modern");
  assert.match(html, /<title>POS Modern<\/title>/);
  assert.doesNotMatch(html, /marketplace|e-?faktur|kasirpro/i);
});
