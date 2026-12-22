import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import test from "node:test";

import {
  HISTORY_PAGE_SIZE, MAX_REASON, approvalPayload, canRequestReversal, historyQuery, lastPageOffset, reversePayload,
  statusClass, statusLabel, validateReversal,
} from "../app/reversals.mjs";

const valid = { kind: "void", reason: "Salah input barang", supervisor: "budi", secretType: "pin", secret: "123456" };

test("hanya Kasir yang bisa mengajukan, dan hanya untuk transaksi selesai", () => {
  assert.equal(canRequestReversal("kasir", { status: "selesai" }), true);
  for (const status of ["ditahan", "void", "refund"]) assert.equal(canRequestReversal("kasir", { status }), false, status);
  for (const role of ["kepala_toko", "owner", null]) assert.equal(canRequestReversal(role, { status: "selesai" }), false, String(role));
  assert.equal(canRequestReversal("kasir", null), false);
});

test("validateReversal: formulir lengkap lolos", () => {
  assert.deepEqual(validateReversal(valid), []);
  assert.deepEqual(validateReversal({ ...valid, kind: "refund", secretType: "password", secret: "rahasia" }), []);
});

test("validateReversal: jenis, alasan, supervisor, dan PIN 6-8 digit diperiksa", () => {
  assert.equal(validateReversal({ ...valid, kind: "" }).length, 1);
  assert.equal(validateReversal({ ...valid, reason: "   " }).length, 1);
  assert.equal(validateReversal({ ...valid, reason: "a".repeat(MAX_REASON + 1) }).length, 1);
  assert.deepEqual(validateReversal({ ...valid, reason: "a".repeat(MAX_REASON) }), []);
  assert.equal(validateReversal({ ...valid, supervisor: " " }).length, 1);
  for (const secret of ["", "12345", "123456789", "12ab56"]) assert.equal(validateReversal({ ...valid, secret }).length, 1, secret);
  assert.equal(validateReversal({ ...valid, secretType: "password", secret: "" }).length, 1);
  assert.equal(validateReversal({ ...valid, secretType: "lain" }).length, 1);
});

test("approvalPayload: tepat satu dari pin atau password, transaksi dan aksi terikat", () => {
  assert.deepEqual(approvalPayload({ ...valid, supervisor: " budi " }, 9), { supervisor: "budi", action: "void", transaksi_id: 9, pin: "123456" });
  const byPassword = approvalPayload({ ...valid, kind: "refund", secretType: "password", secret: "rahasia" }, 4);
  assert.deepEqual(byPassword, { supervisor: "budi", action: "refund", transaksi_id: 4, password: "rahasia" });
  assert.equal("pin" in byPassword, false);
});

test("reversePayload: token dan alasan (dirapikan); tidak ada field lain", () => {
  assert.deepEqual(reversePayload({ ...valid, reason: "  Barang rusak " }, "ap.tok"), { approval_token: "ap.tok", reason: "Barang rusak" });
});

test("historyQuery: status sah dikirim, selainnya tidak; offset tidak negatif", () => {
  assert.deepEqual(historyQuery({ status: "void", offset: 40 }), { status: "void", limit: HISTORY_PAGE_SIZE, offset: 40 });
  assert.equal(historyQuery({ status: "apa-saja" }).status, "");
  assert.equal(historyQuery({ offset: -5 }).offset, 0);
  assert.deepEqual(historyQuery(), { status: "", limit: HISTORY_PAGE_SIZE, offset: 0 });
});

test("lastPageOffset: halaman terakhir yang masih berisi", () => {
  assert.equal(lastPageOffset(0), 0);
  assert.equal(lastPageOffset(HISTORY_PAGE_SIZE), 0);
  assert.equal(lastPageOffset(HISTORY_PAGE_SIZE + 1), HISTORY_PAGE_SIZE);
});

test("status: label dan kelas lencana", () => {
  assert.equal(statusLabel("selesai"), "Selesai");
  assert.equal(statusLabel("void"), "Void");
  assert.equal(statusLabel("baru"), "baru");
  assert.equal(statusClass("selesai"), "b-ok");
  assert.equal(statusClass("refund"), "b-bad");
  assert.equal(statusClass("baru"), "");
});

test("app.js menghubungkan formulir void/refund dan tombol riwayat", () => {
  const app = readFileSync(new URL("../app/app.js", import.meta.url), "utf8");
  assert.match(app, /"reversal-form": submitReversal/);
  assert.match(app, /data-sale-action|saleAction/);
  assert.match(app, /if \(id === "riwayat"\) openHistoryScreen\(\)/);
  assert.match(app, /if \(id === "persetujuan"\) openReversalScreen\(\)/);
});
