import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import test from "node:test";

import { APP_NAME, HOME, ROLES, SCREENS, byId, canAccess, navFor } from "../app/screens.mjs";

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
