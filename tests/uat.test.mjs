// Menjaga panduan UAT & go-live (docs/uat-go-live.md) tetap sinkron dengan registri layar dan batas fase 1.

import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import test from "node:test";

import { APP_NAME, SCREENS } from "../app/screens.mjs";

const doc = readFileSync(new URL("../docs/uat-go-live.md", import.meta.url), "utf8");

const scenarios = [...doc.matchAll(/^\| (UAT-([KHOX])-(\d{2})) \| ([\d, ]+) \|/gm)].map((m) => ({
  id: m[1],
  actor: m[2],
  screens: m[4].split(",").map((n) => Number(n.trim())),
}));

test("id skenario UAT unik dan berurutan per peran", () => {
  assert.equal(new Set(scenarios.map((s) => s.id)).size, scenarios.length);
  for (const actor of ["K", "H", "O", "X"]) {
    const nums = scenarios.filter((s) => s.actor === actor).map((s) => Number(s.id.slice(-2)));
    assert.ok(nums.length > 0, `peran ${actor} tanpa skenario`);
    assert.deepEqual(nums, nums.map((_, i) => i + 1), `urutan ${actor}`);
  }
});

test("nomor layar pada skenario ada di registri dan boleh dibuka peran penggunanya", () => {
  const actorRole = { K: "kasir", H: "kepala_toko", O: "owner" };
  for (const s of scenarios) {
    for (const no of s.screens) {
      const screen = SCREENS.find((x) => x.no === no);
      assert.ok(screen, `${s.id}: layar ${no} tidak ada`);
      const role = actorRole[s.actor];
      // Skenario penolakan (UAT-H-07) sengaja menyentuh layar milik peran lain.
      if (role && s.id !== "UAT-H-07") assert.ok(screen.roles.includes(role), `${s.id}: ${role} tidak berwenang di layar ${no}`);
    }
  }
});

test("skenario UAT mencakup ke-22 layar", () => {
  const covered = new Set(scenarios.flatMap((s) => s.screens));
  for (const s of SCREENS) assert.ok(covered.has(s.no), `layar ${s.no} (${s.title}) belum dicakup`);
});

test("panduan memuat kriteria lulus, daftar go-live, dan uji restore", () => {
  for (const heading of ["## Kriteria lulus UAT", "## Daftar periksa go-live"]) assert.ok(doc.includes(heading), heading);
  assert.match(doc, /restore sudah diuji/);
  assert.match(doc, /ditandatangani/);
});

test("panduan sesuai batas fase 1: nama aplikasi, metode bayar, tanpa integrasi yang ditunda", () => {
  assert.ok(doc.includes(APP_NAME));
  assert.match(doc, /tunai, QRIS, dan transfer/);
  // marketplace dan e-Faktur hanya boleh disebut sebagai di luar lingkup
  for (const line of doc.split("\n").filter((l) => /marketplace|e-?faktur/i.test(l))) assert.match(line, /di luar lingkup/i);
});
