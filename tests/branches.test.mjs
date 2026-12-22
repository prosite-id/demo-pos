import assert from "node:assert/strict";
import test from "node:test";

import {
  branchPatch, newBranchPayload, newRegisterPayload, registerPatch, validateBranch, validateRegister,
} from "../app/branches.mjs";

const branch = { code: " cbg-02 ", name: " Cabang Baru ", address: " Jl. Contoh No. 2 " };

test("cabang baru yang sah dinormalisasi: kode huruf besar, spasi dipangkas", () => {
  assert.deepEqual(validateBranch(branch, true), []);
  assert.deepEqual(newBranchPayload(branch), { code: "CBG-02", name: "Cabang Baru", address: "Jl. Contoh No. 2" });
});

test("alamat boleh kosong; kode, nama, dan alamat dibatasi seperti server", () => {
  assert.deepEqual(validateBranch({ ...branch, address: "" }, true), []);
  assert.equal(validateBranch({ ...branch, code: "" }, true).length, 1);
  assert.equal(validateBranch({ ...branch, code: "a b" }, true).length, 1);
  assert.equal(validateBranch({ ...branch, code: "X".repeat(21) }, true).length, 1);
  assert.deepEqual(validateBranch({ ...branch, code: "X".repeat(20) }, true), []);
  assert.equal(validateBranch({ ...branch, name: "   " }, true).length, 1);
  assert.equal(validateBranch({ ...branch, name: "a".repeat(201) }, true).length, 1);
  assert.equal(validateBranch({ ...branch, name: "ab\ncd" }, true).length, 1);
  assert.equal(validateBranch({ ...branch, address: "a".repeat(501) }, true).length, 1);
  assert.deepEqual(validateBranch({ ...branch, address: "a".repeat(500) }, true), []);
});

test("panjang dihitung dalam karakter, bukan byte (cocok dengan server)", () => {
  assert.deepEqual(validateBranch({ ...branch, name: "é".repeat(200) }, true), []);
});

test("ubah cabang: kode tidak diperiksa dan tidak dikirim; hanya field yang berubah", () => {
  const original = { id: 2, code: "CBG-02", name: "Cabang Baru", address: "Jl. Lama" };
  assert.deepEqual(validateBranch({ code: "", name: "Cabang B", address: "" }, false), []);
  assert.deepEqual(branchPatch(original, { code: "CBG-02", name: " Cabang Baru ", address: "Jl. Lama" }), {});
  assert.deepEqual(branchPatch(original, { code: "CBG-02", name: "Cabang B", address: "Jl. Lama" }), { name: "Cabang B" });
  assert.deepEqual(branchPatch(original, { code: "CBG-02", name: "Cabang Baru", address: "" }), { address: "" });
  assert.deepEqual(branchPatch({ ...original, address: undefined }, { code: "", name: "Cabang Baru", address: "" }), {});
});

test("mesin kasir: kode dan nama divalidasi saat baru; ubah hanya nama", () => {
  const reg = { code: " kasir-1 ", name: " Kasir Depan " };
  assert.deepEqual(validateRegister(reg, true), []);
  assert.deepEqual(newRegisterPayload(reg), { code: "KASIR-1", name: "Kasir Depan" });
  assert.equal(validateRegister({ ...reg, code: "kasir 1" }, true).length, 1);
  assert.equal(validateRegister({ ...reg, name: "" }, true).length, 1);
  assert.deepEqual(validateRegister({ code: "", name: "Kasir Belakang" }, false), []);
  const original = { id: 5, branch_id: 2, code: "KASIR-1", name: "Kasir Depan" };
  assert.deepEqual(registerPatch(original, { code: "KASIR-1", name: "Kasir Depan " }), {});
  assert.deepEqual(registerPatch(original, { code: "KASIR-1", name: "Kasir Belakang" }), { name: "Kasir Belakang" });
});
