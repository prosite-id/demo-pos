import { APP_NAME, ROLES, HOME, SCREENS, byId, isHidden, navFor, resolveScreen } from "./screens.mjs";
import { createApi, errorMessage } from "./api.mjs";
import {
  credentialsPayload, editPayload, needsBranch, needsPin, newUserPayload,
  validateCredentials, validateEdit, validateNewUser,
} from "./users.mjs";

const $ = (sel, root = document) => root.querySelector(sel);
const $$ = (sel, root = document) => [...root.querySelectorAll(sel)];

let notice = ""; // pesan di layar Masuk, mis. sesi berakhir
const api = createApi({
  storage: sessionStorage,
  onUnauthorized() {
    notice = "Sesi berakhir. Silakan masuk kembali.";
    navigate("login");
  },
});

const me = () => api.session()?.user ?? null;
const getRole = () => me()?.role ?? null;

const currentId = () => location.hash.replace(/^#\/?/, "") || "login";

function go(id) {
  location.hash = `#/${id}`;
}

// Hash yang sama tidak memicu hashchange, jadi render dipanggil langsung.
function navigate(id) {
  if (currentId() === id) render();
  else go(id);
}

function showText(el, text, cls = "") {
  el.textContent = text;
  el.classList.toggle("hidden", !text);
  el.classList.remove("text-red-600", "text-green-700");
  if (cls) el.classList.add(cls);
}

function renderNav(role, active) {
  const nav = $("#nav");
  nav.replaceChildren();
  if (!role) return;
  let group = null;
  for (const s of navFor(role)) {
    if (s.group !== group) {
      group = s.group;
      const h = document.createElement("p");
      h.className = "nav-group";
      h.textContent = group;
      nav.append(h);
    }
    const a = document.createElement("a");
    a.href = `#/${s.id}`;
    a.textContent = s.title;
    a.className = "nav-link" + (s.id === active ? " nav-active" : "");
    nav.append(a);
  }
}

function renderBadge() {
  const user = me();
  $("#role-badge").textContent = user ? `${user.name} · ${ROLES[user.role]}` : "Belum masuk";
}

function render() {
  const role = getRole();
  const { id, allowed } = resolveScreen(role, currentId());
  $("#denied").classList.toggle("hidden", allowed);
  $$("section[data-screen]").forEach((el) => el.classList.toggle("hidden", !allowed || el.dataset.screen !== id));

  // data-only: elemen khusus peran tertentu (mis. PIN dan tombol setujui hanya Kepala Toko).
  // data-go: tombol alur ke layar yang tidak boleh diakses peran ini disembunyikan.
  $$("[data-only], [data-go]").forEach((el) => {
    el.classList.toggle("hidden", isHidden(role, { only: el.dataset.only, go: el.dataset.go }));
  });

  renderBadge();
  $("#logout").classList.toggle("hidden", !role);
  $("#shell").classList.toggle("no-nav", !role || id === "login");
  const s = byId(id);
  document.title = `${s.title} · ${APP_NAME}`;
  renderNav(role, id);
  if (id === "login") showText($("#login-error"), notice, "text-red-600");
  if (id === "pengaturan" && allowed) openUsers();
  window.scrollTo(0, 0);
}

// ---- Masuk & keluar ----

async function submitLogin(e) {
  e.preventDefault();
  const form = e.target;
  const username = form.username.value.trim();
  const password = form.password.value;
  const err = $("#login-error");
  if (!username || !password) {
    showText(err, "Isi nama pengguna dan kata sandi.", "text-red-600");
    return;
  }
  const btn = $("#login-submit");
  btn.disabled = true;
  try {
    const user = await api.login(username, password);
    notice = "";
    form.reset();
    navigate(HOME[user.role] ?? "login");
  } catch (ex) {
    notice = "";
    form.password.value = "";
    showText(err, errorMessage(ex), "text-red-600");
  } finally {
    btn.disabled = false;
  }
}

async function logout() {
  notice = "";
  await api.logout();
  navigate("login");
}

// ---- Kelola Pengguna & Peran (layar Pengaturan) ----

let users = [];
const usersMsg = (text, cls) => showText($("#users-msg"), text, cls);
const userForm = () => $("#user-form");
const credForm = () => $("#cred-form");
let editing = null; // pengguna yang diubah; null = tambah baru
let credTarget = null;

function closeForms() {
  editing = credTarget = null;
  userForm().classList.add("hidden");
  credForm().classList.add("hidden");
}

function syncUserForm() {
  const f = userForm();
  const role = f.role.value;
  $("#user-branch-wrap").classList.toggle("hidden", !needsBranch(role));
  $("#user-pin-wrap").classList.toggle("hidden", !(needsPin(role) && !editing));
  $("#user-password-wrap").classList.toggle("hidden", Boolean(editing));
}

function openUserForm(user) {
  closeForms();
  editing = user;
  const f = userForm();
  f.reset();
  showText($("#user-form-error"), "");
  $("#user-form-title").textContent = user ? `Ubah pengguna: ${user.username}` : "Tambah pengguna";
  f.username.value = user?.username ?? "";
  f.username.disabled = Boolean(user);
  f.name.value = user?.name ?? "";
  f.role.value = user?.role ?? "kasir";
  f.branch_id.value = user?.branch_id || 1;
  syncUserForm();
  f.classList.remove("hidden");
  (user ? f.name : f.username).focus();
}

function openCredForm(user) {
  closeForms();
  credTarget = user;
  const f = credForm();
  f.reset();
  showText($("#cred-form-error"), "");
  $("#cred-form-title").textContent = `Atur ulang kredensial: ${user.username}`;
  $("#cred-pin-wrap").classList.toggle("hidden", !needsPin(user.role));
  f.classList.remove("hidden");
  f.password.focus();
}

function actionButton(label, action, id, extra = "") {
  const b = document.createElement("button");
  b.type = "button";
  b.className = `btn !py-1 !px-2 text-xs ${extra}`.trim();
  b.dataset.userAction = action;
  b.dataset.userId = String(id);
  b.textContent = label;
  return b;
}

function renderUsers() {
  const body = $("#users-body");
  body.replaceChildren();
  const self = me();
  for (const u of users) {
    const tr = document.createElement("tr");
    const cell = (text) => {
      const td = document.createElement("td");
      td.textContent = text;
      tr.append(td);
      return td;
    };
    cell(u.name);
    cell(u.username + (u.id === self?.id ? " (Anda)" : ""));
    cell(ROLES[u.role] ?? u.role);
    cell(u.role === "owner" ? "Semua" : String(u.branch_id));
    const status = document.createElement("span");
    status.className = `badge ${u.active ? "b-ok" : "b-bad"}`;
    status.textContent = u.active ? "Aktif" : "Nonaktif";
    cell("").append(status);
    const actions = cell("");
    actions.className = "space-x-1";
    actions.append(actionButton("Ubah", "edit", u.id), actionButton("Kredensial", "cred", u.id), actionButton("Buka kunci", "unlock", u.id));
    if (!u.active) actions.append(actionButton("Aktifkan", "activate", u.id));
    else if (u.id !== self?.id) actions.append(actionButton("Nonaktifkan", "deactivate", u.id, "btn-danger"));
    body.append(tr);
  }
  if (!users.length) {
    const td = document.createElement("td");
    td.colSpan = 6;
    td.textContent = "Belum ada pengguna.";
    const tr = document.createElement("tr");
    tr.append(td);
    body.append(tr);
  }
}

async function loadUsers() {
  const token = api.session()?.token;
  try {
    const list = await api.listUsers();
    if (api.session()?.token !== token || currentId() !== "pengaturan") return;
    users = list;
    renderUsers();
  } catch (ex) {
    if (ex.status !== 401) usersMsg(errorMessage(ex), "text-red-600");
  }
}

function openUsers() {
  closeForms();
  usersMsg("");
  users = [];
  renderUsers();
  loadUsers();
}

async function afterUserChange(message, changedId) {
  closeForms();
  if (changedId === me()?.id) {
    // Akun sendiri berubah (peran, nama, atau sandi): baca ulang. Sandi baru mencabut token -> 401 -> ke layar Masuk.
    try {
      await api.me();
    } catch {
      return;
    }
    if (getRole() !== "owner") return render(); // tidak lagi berwenang membuka layar ini
    renderBadge();
  }
  usersMsg(message, "text-green-700");
  await loadUsers();
}

async function saveUser(e) {
  e.preventDefault();
  const f = e.target;
  const err = $("#user-form-error");
  const v = {
    username: f.username.value, name: f.name.value, role: f.role.value,
    branchId: f.branch_id.value, password: f.password.value, pin: f.pin.value,
  };
  const errors = editing ? validateEdit(v) : validateNewUser(v);
  if (errors.length) return showText(err, errors.join(" "), "text-red-600");
  let patch = null;
  if (editing) {
    patch = editPayload(editing, v);
    if (!Object.keys(patch).length) return showText(err, "Tidak ada perubahan.", "text-red-600");
  }
  const btn = $("#user-save");
  btn.disabled = true;
  try {
    if (editing) {
      const u = await api.updateUser(editing.id, patch);
      await afterUserChange(`Pengguna ${u.username} diperbarui.`, u.id);
    } else {
      const u = await api.createUser(newUserPayload(v));
      await afterUserChange(`Pengguna ${u.username} dibuat.`, null);
    }
  } catch (ex) {
    if (ex.status !== 401) showText(err, errorMessage(ex), "text-red-600");
  } finally {
    btn.disabled = false;
  }
}

async function saveCredentials(e) {
  e.preventDefault();
  const f = e.target;
  const err = $("#cred-form-error");
  const v = { password: f.password.value, pin: f.pin.value };
  const errors = validateCredentials(v, credTarget.role);
  if (errors.length) return showText(err, errors.join(" "), "text-red-600");
  const btn = $("#cred-save");
  btn.disabled = true;
  try {
    const target = credTarget;
    await api.resetCredentials(target.id, credentialsPayload(v));
    await afterUserChange(`Kredensial ${target.username} diperbarui.`, v.password ? target.id : null);
  } catch (ex) {
    if (ex.status !== 401) showText(err, errorMessage(ex), "text-red-600");
  } finally {
    btn.disabled = false;
  }
}

async function userAction(btn) {
  const user = users.find((u) => String(u.id) === btn.dataset.userId);
  if (!user) return;
  const action = btn.dataset.userAction;
  if (action === "edit") return openUserForm(user);
  if (action === "cred") return openCredForm(user);
  usersMsg("");
  try {
    if (action === "unlock") {
      await api.unlock(user.id);
      usersMsg(`Kunci percobaan masuk ${user.username} dibuka.`, "text-green-700");
    } else if (action === "activate") {
      await api.setActive(user.id, true);
      usersMsg(`${user.username} diaktifkan.`, "text-green-700");
      await loadUsers();
    } else if (action === "deactivate") {
      if (!confirm(`Nonaktifkan ${user.username}? Pengguna ini akan langsung keluar dan tidak bisa masuk.`)) return;
      await api.setActive(user.id, false);
      usersMsg(`${user.username} dinonaktifkan.`, "text-green-700");
      await loadUsers();
    }
  } catch (ex) {
    if (ex.status !== 401) usersMsg(errorMessage(ex), "text-red-600");
  }
}

document.addEventListener("click", (e) => {
  const goEl = e.target.closest("[data-go]");
  if (goEl) {
    e.preventDefault();
    go(goEl.dataset.go);
    return;
  }
  if (e.target.closest("[data-logout]")) {
    logout();
    return;
  }
  if (e.target.closest("[data-print]")) {
    window.print();
    return;
  }
  const userBtn = e.target.closest("[data-user-action]");
  if (userBtn) {
    userAction(userBtn);
    return;
  }
  if (e.target.closest("#user-add")) return openUserForm(null);
  if (e.target.closest("#user-cancel") || e.target.closest("#cred-cancel")) return closeForms();
  const width = e.target.closest("[data-receipt-width]");
  if (width) {
    $("#receipt").style.maxWidth = width.dataset.receiptWidth === "58" ? "220px" : "300px";
    $$("[data-receipt-width]").forEach((b) => b.classList.toggle("btn-primary", b === width));
    return;
  }
  const method = e.target.closest("[data-pay-method]");
  if (method) {
    $$("[data-pay-method]").forEach((b) => b.classList.toggle("btn-primary", b === method));
    $$("[data-pay-panel]").forEach((p) => p.classList.toggle("hidden", p.dataset.payPanel !== method.dataset.payMethod));
  }
});

// Formulir nyata ditangani lewat id; formulir mockup lain tidak dikirim ke server.
const REAL_FORMS = { "login-form": submitLogin, "user-form": saveUser, "cred-form": saveCredentials };
document.addEventListener("submit", (e) => {
  const handler = REAL_FORMS[e.target.id];
  if (handler) handler(e);
  else e.preventDefault();
});
$("#user-role").addEventListener("change", syncUserForm);

$("#screen-count").textContent = String(SCREENS.length);
window.addEventListener("hashchange", render);
render();
// Peran dibaca ulang dari server agar perubahan/penonaktifan akun berlaku tanpa menunggu token habis.
if (api.session()) api.me().then(render, () => {});
