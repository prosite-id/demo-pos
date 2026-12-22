import assert from "node:assert/strict";
import test from "node:test";

import {
  credentialsPayload, editPayload, needsBranch, needsPin, newUserPayload,
  validateCredentials, validateEdit, validateNewUser,
} from "../app/users.mjs";

const kasir = { username: " Sari.Kasir ", name: " Sari Wulandari ", role: "kasir", branchId: "1", password: "abcdefgh", pin: "" };

test("aturan peran: PIN hanya Kepala Toko; cabang wajib untuk Kasir dan Kepala Toko, bukan Owner", () => {
  assert.equal(needsPin("kepala_toko"), true);
  assert.equal(needsPin("kasir"), false);
  assert.equal(needsPin("owner"), false);
  assert.equal(needsBranch("kasir"), true);
  assert.equal(needsBranch("kepala_toko"), true);
  assert.equal(needsBranch("owner"), false);
});

test("pengguna baru yang sah menghasilkan payload yang dinormalisasi", () => {
  assert.deepEqual(validateNewUser(kasir), []);
  assert.deepEqual(newUserPayload(kasir), { username: "sari.kasir", name: "Sari Wulandari", role: "kasir", branch_id: 1, password: "abcdefgh" });
});

test("Owner dikirim tanpa cabang walau kolom cabang terisi; PIN diabaikan untuk non Kepala Toko", () => {
  const owner = { ...kasir, role: "owner", branchId: "3", pin: "123456" };
  assert.equal(newUserPayload(owner).branch_id, 0);
  assert.equal("pin" in newUserPayload(owner), false);
  assert.equal("pin" in newUserPayload({ ...kasir, role: "kepala_toko", pin: "123456" }), true);
});

test("validasi pengguna baru: username, nama, cabang, kata sandi, PIN", () => {
  assert.equal(validateNewUser({ ...kasir, username: "ab" }).length, 1);
  assert.equal(validateNewUser({ ...kasir, username: "Sari Kasir" }).length, 1);
  assert.equal(validateNewUser({ ...kasir, name: "   " }).length, 1);
  assert.equal(validateNewUser({ ...kasir, branchId: "" }).length, 1);
  assert.equal(validateNewUser({ ...kasir, branchId: "0" }).length, 1);
  assert.equal(validateNewUser({ ...kasir, branchId: "1.5" }).length, 1);
  assert.equal(validateNewUser({ ...kasir, password: "pendek" }).length, 1);
  assert.equal(validateNewUser({ ...kasir, password: "x".repeat(129) }).length, 1);
  assert.equal(validateNewUser({ ...kasir, pin: "123456" }).length, 1, "PIN untuk Kasir ditolak");
  const kepala = { ...kasir, role: "kepala_toko" };
  assert.deepEqual(validateNewUser({ ...kepala, pin: "123456" }), []);
  assert.equal(validateNewUser({ ...kepala, pin: "12345" }).length, 1);
  assert.equal(validateNewUser({ ...kepala, pin: "12ab56" }).length, 1);
  assert.equal(validateNewUser({ ...kepala, pin: "123456789" }).length, 1);
  assert.deepEqual(validateNewUser({ ...kasir, role: "owner", branchId: "" }), []);
});

test("panjang kata sandi dihitung dalam byte seperti server", () => {
  assert.deepEqual(validateNewUser({ ...kasir, password: "é".repeat(4) }), []); // 8 byte
  assert.equal(validateNewUser({ ...kasir, password: "é".repeat(65) }).length, 1); // 130 byte
});

test("ubah pengguna: hanya field yang berubah dikirim", () => {
  const orig = { id: 5, username: "sari", name: "Sari", role: "kasir", branch_id: 1 };
  const same = { name: "Sari", role: "kasir", branchId: "1" };
  assert.deepEqual(editPayload(orig, same), {});
  assert.deepEqual(editPayload(orig, { ...same, name: " Sari W " }), { name: "Sari W" });
  assert.deepEqual(editPayload(orig, { ...same, role: "kepala_toko" }), { role: "kepala_toko" });
  assert.deepEqual(editPayload(orig, { ...same, branchId: "2" }), { branch_id: 2 });
});

test("ubah peran ke Owner mengosongkan cabang; dari Owner ke Kasir wajib cabang", () => {
  const kasirOrig = { name: "Sari", role: "kasir", branch_id: 1 };
  assert.deepEqual(editPayload(kasirOrig, { name: "Sari", role: "owner", branchId: "1" }), { role: "owner", branch_id: 0 });
  const ownerOrig = { name: "Ryan", role: "owner" };
  assert.deepEqual(editPayload(ownerOrig, { name: "Ryan", role: "owner", branchId: "9" }), {});
  assert.equal(validateEdit({ name: "Ryan", role: "kasir", branchId: "" }).length, 1);
  assert.deepEqual(validateEdit({ name: "Ryan", role: "kasir", branchId: "2" }), []);
  assert.equal(validateEdit({ name: "", role: "owner", branchId: "" }).length, 1);
});

test("atur ulang kredensial: minimal satu isian; PIN hanya Kepala Toko", () => {
  assert.equal(validateCredentials({ password: "", pin: "" }, "kasir").length, 1);
  assert.deepEqual(validateCredentials({ password: "abcdefgh", pin: "" }, "kasir"), []);
  assert.equal(validateCredentials({ password: "pendek", pin: "" }, "kasir").length, 1);
  assert.equal(validateCredentials({ password: "", pin: "123456" }, "kasir").length, 1);
  assert.deepEqual(validateCredentials({ password: "", pin: "123456" }, "kepala_toko"), []);
  assert.equal(validateCredentials({ password: "", pin: "1234" }, "kepala_toko").length, 1);
  assert.deepEqual(credentialsPayload({ password: "", pin: "123456" }), { pin: "123456" });
  assert.deepEqual(credentialsPayload({ password: "abcdefgh", pin: "" }), { password: "abcdefgh" });
});
