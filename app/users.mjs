// Aturan formulir Kelola Pengguna & Peran. Cermin validasi server (internal/auth/service.go) agar
// kesalahan terlihat sebelum dikirim; server tetap yang menentukan.

export const USERNAME_RE = /^[a-z0-9._-]{3,32}$/;
export const PIN_RE = /^[0-9]{6,8}$/;

// Hanya peran yang boleh menyetujui void/refund (Kepala Toko) memegang PIN.
export const needsPin = (role) => role === "kepala_toko";
// Owner melihat semua cabang; Kasir dan Kepala Toko wajib terikat satu cabang.
export const needsBranch = (role) => role === "kasir" || role === "kepala_toko";

const passwordLen = (p) => new TextEncoder().encode(p).length; // server menghitung byte

function checkRoleBranch(v, errors) {
  if (!v.role) errors.push("Pilih peran.");
  if (needsBranch(v.role)) {
    const b = Number(v.branchId);
    if (!Number.isInteger(b) || b <= 0) errors.push("ID cabang wajib diisi (angka lebih dari 0) untuk Kasir dan Kepala Toko.");
  }
}

// v: { username, name, role, branchId, password, pin } (string dari formulir).
export function validateNewUser(v) {
  const errors = [];
  const username = v.username.trim().toLowerCase();
  if (!USERNAME_RE.test(username)) errors.push("Username 3-32 karakter: huruf kecil, angka, titik, garis bawah, atau strip.");
  if (!v.name.trim() || [...v.name.trim()].length > 200) errors.push("Nama wajib diisi, maksimal 200 karakter.");
  checkRoleBranch(v, errors);
  const len = passwordLen(v.password);
  if (len < 8 || len > 128) errors.push("Kata sandi 8-128 karakter.");
  if (v.pin) {
    if (!needsPin(v.role)) errors.push("PIN hanya untuk Kepala Toko.");
    else if (!PIN_RE.test(v.pin)) errors.push("PIN harus 6-8 digit angka.");
  }
  return errors;
}

export function newUserPayload(v) {
  const body = {
    username: v.username.trim().toLowerCase(),
    name: v.name.trim(),
    role: v.role,
    branch_id: needsBranch(v.role) ? Number(v.branchId) : 0,
    password: v.password,
  };
  if (v.pin && needsPin(v.role)) body.pin = v.pin;
  return body;
}

export function validateEdit(v) {
  const errors = [];
  if (!v.name.trim() || [...v.name.trim()].length > 200) errors.push("Nama wajib diisi, maksimal 200 karakter.");
  checkRoleBranch(v, errors);
  return errors;
}

// Mengirim hanya field yang berubah. Owner tidak terikat cabang, jadi branch_id dipaksa 0 bila peran berpindah ke Owner.
export function editPayload(original, v) {
  const patch = {};
  if (v.name.trim() !== original.name) patch.name = v.name.trim();
  if (v.role !== original.role) patch.role = v.role;
  const branch = needsBranch(v.role) ? Number(v.branchId) : 0;
  if (branch !== (original.branch_id || 0)) patch.branch_id = branch;
  return patch;
}

export function validateCredentials(v, role) {
  const errors = [];
  if (!v.password && !v.pin) errors.push("Isi kata sandi baru dan/atau PIN baru.");
  if (v.password) {
    const len = passwordLen(v.password);
    if (len < 8 || len > 128) errors.push("Kata sandi 8-128 karakter.");
  }
  if (v.pin) {
    if (!needsPin(role)) errors.push("PIN hanya untuk Kepala Toko.");
    else if (!PIN_RE.test(v.pin)) errors.push("PIN harus 6-8 digit angka.");
  }
  return errors;
}

export function credentialsPayload(v) {
  const body = {};
  if (v.password) body.password = v.password;
  if (v.pin) body.pin = v.pin;
  return body;
}
