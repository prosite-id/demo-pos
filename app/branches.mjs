// Aturan formulir Kelola Cabang & Mesin Kasir. Cermin validasi server (internal/branch/service.go) agar
// kesalahan terlihat sebelum dikirim; server tetap yang menentukan.

export const CODE_RE = /^[A-Z0-9._-]{1,20}$/;
export const MAX_NAME = 200;
export const MAX_ADDRESS = 500;

const runes = (s) => [...s].length;
const normCode = (code) => code.trim().toUpperCase();

function checkCode(v, errors) {
  if (!CODE_RE.test(normCode(v.code))) errors.push("Kode 1-20 karakter: huruf, angka, titik, garis bawah, atau strip.");
}

function checkName(v, errors) {
  const name = v.name.trim();
  if (!name || runes(name) > MAX_NAME || /\p{Cc}/u.test(name)) errors.push("Nama wajib diisi, maksimal 200 karakter.");
}

// v: { code, name, address } (string dari formulir). Kode hanya diperiksa saat cabang baru; kode tidak bisa diganti.
export function validateBranch(v, isNew) {
  const errors = [];
  if (isNew) checkCode(v, errors);
  checkName(v, errors);
  if (runes(v.address.trim()) > MAX_ADDRESS) errors.push("Alamat maksimal 500 karakter.");
  return errors;
}

export function newBranchPayload(v) {
  return { code: normCode(v.code), name: v.name.trim(), address: v.address.trim() };
}

// Mengirim hanya field yang berubah (server menolak PATCH kosong).
export function branchPatch(original, v) {
  const patch = {};
  if (v.name.trim() !== original.name) patch.name = v.name.trim();
  if (v.address.trim() !== (original.address ?? "")) patch.address = v.address.trim();
  return patch;
}

// v: { code, name }.
export function validateRegister(v, isNew) {
  const errors = [];
  if (isNew) checkCode(v, errors);
  checkName(v, errors);
  return errors;
}

export function newRegisterPayload(v) {
  return { code: normCode(v.code), name: v.name.trim() };
}

export function registerPatch(original, v) {
  return v.name.trim() !== original.name ? { name: v.name.trim() } : {};
}
