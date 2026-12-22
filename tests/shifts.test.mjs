import assert from "node:assert/strict";
import test from "node:test";

import {
  activeRegisters, cashSales, closePayload, describeDifference, formatDateTime, openPayload, validateClose, validateOpen,
} from "../app/shifts.mjs";

test("buka shift: mesin wajib dipilih dan modal awal rupiah bulat (0 boleh)", () => {
  assert.deepEqual(validateOpen({ registerId: "3", openingCash: "Rp 500.000" }), []);
  assert.deepEqual(validateOpen({ registerId: "3", openingCash: "0" }), []);
  assert.equal(validateOpen({ registerId: "", openingCash: "500000" }).length, 1);
  assert.equal(validateOpen({ registerId: "0", openingCash: "500000" }).length, 1);
  assert.equal(validateOpen({ registerId: "x", openingCash: "500000" }).length, 1);
  for (const bad of ["", "-1", "5,5", "abc", "10000000001"]) {
    assert.equal(validateOpen({ registerId: "3", openingCash: bad }).length, 1, JSON.stringify(bad));
  }
  assert.equal(validateOpen({ registerId: "", openingCash: "" }).length, 2);
});

test("payload buka shift memakai angka dan nama field server", () => {
  assert.deepEqual(openPayload({ registerId: "3", openingCash: "500.000" }), { register_id: 3, opening_cash: 500000 });
});

test("tutup shift: uang di laci wajib rupiah bulat", () => {
  assert.deepEqual(validateClose({ closingCash: "1.740.000" }), []);
  assert.deepEqual(validateClose({ closingCash: "0" }), []);
  for (const bad of ["", "  ", "-5", "1,5", "abc"]) assert.equal(validateClose({ closingCash: bad }).length, 1, JSON.stringify(bad));
  assert.deepEqual(closePayload({ closingCash: " Rp 1.740.000 " }), { closing_cash: 1740000 });
});

test("selisih: pas hijau, lebih/kurang merah dengan tanda; tanpa angka sah tidak ditampilkan", () => {
  assert.deepEqual(describeDifference(0), { text: "Pas", cls: "text-green-700" });
  assert.deepEqual(describeDifference(-5000), { text: "− Rp 5.000", cls: "text-red-600" });
  assert.deepEqual(describeDifference(12500), { text: "+ Rp 12.500", cls: "text-red-600" });
  assert.equal(describeDifference(NaN), null);
  assert.equal(describeDifference(undefined), null);
});

test("penjualan tunai = seharusnya di laci - modal awal", () => {
  assert.equal(cashSales({ opening_cash: 500000, expected_cash: 1745000 }), 1245000);
  assert.equal(cashSales({ opening_cash: 500000, expected_cash: 500000 }), 0);
});

test("hanya mesin aktif yang bisa dipilih", () => {
  const list = [{ id: 1, active: true }, { id: 2, active: false }, { id: 3, active: true }];
  assert.deepEqual(activeRegisters(list).map((r) => r.id), [1, 3]);
  assert.deepEqual(activeRegisters([]), []);
});

test("format tanggal/jam: ISO sah diformat, nilai rusak jadi tanda strip", () => {
  assert.match(formatDateTime("2026-12-22T01:00:00Z", "Asia/Jakarta"), /22.*2026.*08[.:]00/);
  assert.equal(formatDateTime("bukan tanggal"), "—");
  assert.equal(formatDateTime(undefined), "—");
});
