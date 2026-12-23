import { APP_NAME, ROLES, HOME, SCREENS, byId, isHidden, navFor, resolveScreen } from "./screens.mjs";
import { ApiError, createApi, errorMessage } from "./api.mjs";
import { ICON_STROKE_WIDTH, ICON_VIEWBOX, iconPaths } from "./nav-icons.mjs";
import {
  MAX_ITEMS, METHODS, addToCart, cartCount, cartItems, cartTotal, cashShortcuts, changeFor, describeHeld, isBarcodeLike,
  lineTotal, paymentPayload, receiptLines, receiptPageCss, receiptPaperMm, removeFromCart, setQuantity, validatePayment,
} from "./sales.mjs";
import {
  branchPatch, newBranchPayload, newRegisterPayload, registerPatch, validateBranch, validateRegister,
} from "./branches.mjs";
import {
  PAGE_SIZE, formatNumber, formatRupiah, newProductPayload, parseMinimum, parseRupiah, productPatch, validateProduct,
} from "./products.mjs";
import {
  activeRegisters, cashSales, closePayload, describeDifference, formatDateTime, openPayload, validateClose, validateOpen,
} from "./shifts.mjs";
import {
  HISTORY_PAGE_SIZE, REASONS, approvalPayload, canRequestReversal, historyQuery, lastPageOffset, reversePayload,
  statusClass, statusLabel, validateReversal,
} from "./reversals.mjs";
import {
  MAX_LINES, STOCK_PAGE_SIZE, addReceiptLine, lastStockOffset, opnameDifference, opnamePayload, parseCount, parseUnitCost,
  receiptPayload, receiptTotal, removeReceiptLine, signed, stockQuery, stockStatus, updateReceiptLine, validateOpname,
  validateReceipt,
} from "./stock.mjs";
import {
  addTransferLine, destinationBranches, removeTransferLine, transferPayload, transferTotalQuantity, updateTransferLine,
  validateTransfer,
} from "./transfer.mjs";
import {
  PURCHASE_PAGE_SIZE, SUPPLIER_PAGE_SIZE, activeSuppliers, canCancelPurchase, canReceivePurchase, canSendPurchase,
  lastPageStart, newSupplierPayload, purchaseLinesTotal, purchasePayload, purchaseQuery, purchaseReceiptPayload,
  purchaseStatusClass, purchaseStatusLabel, receiveLinesFromPurchase, receivedLines, supplierPatch, supplierQuery,
  validatePurchase, validatePurchaseReceipt, validateSupplier,
} from "./purchase.mjs";
import {
  PROMO_PAGE_SIZE, matchPromoProduct, newPromoPayload, promoPatch, promoPeriodLabel, promoQuery, promoStatus,
  promoValueLabel, validatePromo,
} from "./promo.mjs";
import {
  EXPORT_FORMATS, GROUP_BY, defaultRange, exportFilename, labelHeaders, marginLabel, reportPeriodLabel, reportQuery,
  rowLabels, summaryCards, validateReportRange,
} from "./report.mjs";
import { alertLine, branchRows, dashboardAlertQuery, dashboardCards, dashboardReportQuery } from "./dashboard.mjs";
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

const SVG_NS = "http://www.w3.org/2000/svg";

function navIcon(id) {
  const svg = document.createElementNS(SVG_NS, "svg");
  svg.setAttribute("viewBox", ICON_VIEWBOX);
  svg.setAttribute("fill", "none");
  svg.setAttribute("stroke", "currentColor");
  svg.setAttribute("stroke-width", String(ICON_STROKE_WIDTH));
  svg.setAttribute("stroke-linecap", "round");
  svg.setAttribute("stroke-linejoin", "round");
  svg.setAttribute("aria-hidden", "true");
  svg.setAttribute("class", "nav-icon");
  for (const d of iconPaths(id)) {
    const path = document.createElementNS(SVG_NS, "path");
    path.setAttribute("d", d);
    svg.append(path);
  }
  return svg;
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
    const label = document.createElement("span");
    label.textContent = s.title;
    a.append(navIcon(s.id), label);
    a.title = s.title; // menu horizontal di HP bisa terpotong
    a.className = "nav-link" + (s.id === active ? " nav-active" : "");
    if (s.id === active) a.setAttribute("aria-current", "page");
    nav.append(a);
  }
  // Bilah menu horizontal (HP): tampilkan menu aktif di tengah tanpa menggulir halaman.
  const current = nav.querySelector("[aria-current]");
  if (current && nav.scrollWidth > nav.clientWidth) {
    nav.scrollTo({ left: current.offsetLeft - (nav.clientWidth - current.offsetWidth) / 2 });
  }
}

function renderBadge() {
  const user = me();
  $("#role-badge").textContent = user ? `${user.name} · ${ROLES[user.role]}` : "Belum masuk";
}

let lastScreen = null; // layar yang terakhir tampil; layar produk dimuat ulang hanya saat dimasuki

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
  if (id === "pengaturan" && allowed) {
    openUsers();
    openBranches();
  }
  if (id !== "form-produk") editingProduct = null;
  if (id !== "persetujuan") reversalTarget = reversalDone = null;
  resetSalesFor(me()?.id ?? null);
  if (allowed && id !== lastScreen) {
    if (id === "penjualan") openSalesScreen();
    if (id === "pembayaran") openPaymentScreen();
    if (id === "struk") renderReceipt();
    if (id === "transaksi-ditahan") openHeldScreen();
    if (id === "riwayat") openHistoryScreen();
    if (id === "persetujuan") openReversalScreen();
    if (id === "stok") openStock();
    if (id === "penerimaan-barang") openReceipt();
    if (id === "stok-opname") openOpname();
    if (id === "transfer-stok") openTransfer();
    if (id === "pembelian") openPurchases();
    if (id === "buat-po") openPurchaseForm();
    if (id === "supplier") openSuppliers();
    if (id === "master-produk") openProducts();
    if (id === "form-produk") openProductForm(editingProduct);
    if (id === "promo") openPromos();
    if (id === "laporan") openReport();
    if (id === "dashboard") loadDashboard();
    if (id === "buka-shift") openShiftScreen();
    if (id === "tutup-shift") closeShiftScreen();
  }
  lastScreen = allowed ? id : null;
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
  btn.textContent = "Memproses…";
  showText(err, "");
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
    btn.textContent = "Masuk";
    setPasswordVisible($("#login-pass"), false);
  }
}

// Tombol Lihat/Sembunyikan di samping kolom kata sandi; selalu kembali tersembunyi setelah masuk atau gagal.
function setPasswordVisible(input, visible) {
  input.type = visible ? "text" : "password";
  const toggle = document.querySelector(`[data-toggle-password="${input.id}"]`);
  if (!toggle) return;
  toggle.textContent = visible ? "Sembunyi" : "Lihat";
  toggle.setAttribute("aria-pressed", String(visible));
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

// ---- Kelola Cabang & Mesin Kasir (layar Pengaturan) ----

let branches = [];
let registers = [];
let editingBranch = null; // cabang yang diubah; null = tambah baru
let regBranch = null; // cabang yang mesin kasirnya sedang dibuka
let editingRegister = null;
const branchesMsg = (text, cls) => showText($("#branches-msg"), text, cls);
const registersMsg = (text, cls) => showText($("#registers-msg"), text, cls);
const branchForm = () => $("#branch-form");
const registerForm = () => $("#register-form");

function tableRow(body, build) {
  const tr = document.createElement("tr");
  build((text) => {
    const td = document.createElement("td");
    td.textContent = text;
    tr.append(td);
    return td;
  });
  body.append(tr);
}

function emptyRow(body, cols, text) {
  const td = document.createElement("td");
  td.colSpan = cols;
  td.textContent = text;
  const tr = document.createElement("tr");
  tr.append(td);
  body.append(tr);
}

function statusBadge(active) {
  const b = document.createElement("span");
  b.className = `badge ${active ? "b-ok" : "b-bad"}`;
  b.textContent = active ? "Aktif" : "Nonaktif";
  return b;
}

function rowAction(dataKey, label, action, id, extra = "") {
  const b = document.createElement("button");
  b.type = "button";
  b.className = `btn !py-1 !px-2 text-xs ${extra}`.trim();
  b.dataset[dataKey] = action;
  b.dataset.rowId = String(id);
  b.textContent = label;
  return b;
}

function closeBranchForm() {
  editingBranch = null;
  branchForm().classList.add("hidden");
}

function closeRegisterForm() {
  editingRegister = null;
  registerForm().classList.add("hidden");
}

function closeRegisters() {
  regBranch = null;
  registers = [];
  closeRegisterForm();
  $("#registers-section").classList.add("hidden");
}

function renderBranches() {
  const body = $("#branches-body");
  body.replaceChildren();
  for (const b of branches) {
    tableRow(body, (cell) => {
      cell(b.code);
      cell(b.name);
      cell(b.address || "—");
      cell("").append(statusBadge(b.active));
      const actions = cell("");
      actions.className = "space-x-1";
      actions.append(
        rowAction("branchAction", "Ubah", "edit", b.id),
        rowAction("branchAction", "Mesin kasir", "registers", b.id),
        b.active
          ? rowAction("branchAction", "Nonaktifkan", "deactivate", b.id, "btn-danger")
          : rowAction("branchAction", "Aktifkan", "activate", b.id),
      );
    });
  }
  if (!branches.length) emptyRow(body, 5, "Belum ada cabang.");
}

function renderRegisters() {
  const body = $("#registers-body");
  body.replaceChildren();
  for (const r of registers) {
    tableRow(body, (cell) => {
      cell(r.code);
      cell(r.name);
      cell("").append(statusBadge(r.active));
      const actions = cell("");
      actions.className = "space-x-1";
      actions.append(
        rowAction("registerAction", "Ubah", "edit", r.id),
        r.active
          ? rowAction("registerAction", "Nonaktifkan", "deactivate", r.id, "btn-danger")
          : rowAction("registerAction", "Aktifkan", "activate", r.id),
      );
    });
  }
  if (!registers.length) emptyRow(body, 4, "Belum ada mesin kasir di cabang ini.");
}

async function loadBranches() {
  const token = api.session()?.token;
  try {
    const list = await api.listBranches();
    if (api.session()?.token !== token || currentId() !== "pengaturan") return;
    branches = list;
    renderBranches();
  } catch (ex) {
    if (ex.status !== 401) branchesMsg(errorMessage(ex), "text-red-600");
  }
}

function openBranches() {
  closeBranchForm();
  closeRegisters();
  branchesMsg("");
  branches = [];
  renderBranches();
  loadBranches();
}

async function loadRegisters() {
  const target = regBranch;
  const token = api.session()?.token;
  try {
    const list = await api.listRegisters(target.id);
    if (api.session()?.token !== token || currentId() !== "pengaturan" || regBranch?.id !== target.id) return;
    registers = list;
    renderRegisters();
  } catch (ex) {
    if (ex.status !== 401 && regBranch?.id === target.id) registersMsg(errorMessage(ex), "text-red-600");
  }
}

function openBranchForm(branch) {
  closeBranchForm();
  editingBranch = branch;
  const f = branchForm();
  f.reset();
  showText($("#branch-form-error"), "");
  $("#branch-form-title").textContent = branch ? `Ubah cabang: ${branch.code}` : "Tambah cabang";
  f.code.value = branch?.code ?? "";
  f.code.disabled = Boolean(branch); // kode tidak bisa diganti
  f.name.value = branch?.name ?? "";
  f.address.value = branch?.address ?? "";
  f.classList.remove("hidden");
  (branch ? f.name : f.code).focus();
}

function openRegisters(branch) {
  closeRegisters();
  regBranch = branch;
  registersMsg("");
  $("#registers-title").textContent = `Mesin kasir: ${branch.name} (${branch.code})`;
  $("#registers-section").classList.remove("hidden");
  renderRegisters();
  loadRegisters();
}

function openRegisterForm(register) {
  closeRegisterForm();
  editingRegister = register;
  const f = registerForm();
  f.reset();
  showText($("#register-form-error"), "");
  $("#register-form-title").textContent = register ? `Ubah mesin kasir: ${register.code}` : "Tambah mesin kasir";
  f.code.value = register?.code ?? "";
  f.code.disabled = Boolean(register);
  f.name.value = register?.name ?? "";
  f.classList.remove("hidden");
  (register ? f.name : f.code).focus();
}

async function saveBranch(e) {
  e.preventDefault();
  const f = e.target;
  const err = $("#branch-form-error");
  const v = { code: f.code.value, name: f.name.value, address: f.address.value };
  const errors = validateBranch(v, !editingBranch);
  if (errors.length) return showText(err, errors.join(" "), "text-red-600");
  let patch = null;
  if (editingBranch) {
    patch = branchPatch(editingBranch, v);
    if (!Object.keys(patch).length) return showText(err, "Tidak ada perubahan.", "text-red-600");
  }
  const btn = $("#branch-save");
  btn.disabled = true;
  try {
    const b = editingBranch ? await api.updateBranch(editingBranch.id, patch) : await api.createBranch(newBranchPayload(v));
    const message = editingBranch ? `Cabang ${b.code} diperbarui.` : `Cabang ${b.code} dibuat.`;
    closeBranchForm();
    branchesMsg(message, "text-green-700");
    if (regBranch?.id === b.id) {
      regBranch = b;
      $("#registers-title").textContent = `Mesin kasir: ${b.name} (${b.code})`;
    }
    await loadBranches();
  } catch (ex) {
    if (ex.status !== 401) showText(err, errorMessage(ex), "text-red-600");
  } finally {
    btn.disabled = false;
  }
}

async function saveRegister(e) {
  e.preventDefault();
  const f = e.target;
  const err = $("#register-form-error");
  const v = { code: f.code.value, name: f.name.value };
  const errors = validateRegister(v, !editingRegister);
  if (errors.length) return showText(err, errors.join(" "), "text-red-600");
  let patch = null;
  if (editingRegister) {
    patch = registerPatch(editingRegister, v);
    if (!Object.keys(patch).length) return showText(err, "Tidak ada perubahan.", "text-red-600");
  }
  const btn = $("#register-save");
  btn.disabled = true;
  try {
    const branchId = regBranch.id;
    const r = editingRegister ? await api.updateRegister(editingRegister.id, patch) : await api.createRegister(branchId, newRegisterPayload(v));
    const message = editingRegister ? `Mesin kasir ${r.code} diperbarui.` : `Mesin kasir ${r.code} dibuat.`;
    closeRegisterForm();
    registersMsg(message, "text-green-700");
    await loadRegisters();
  } catch (ex) {
    if (ex.status !== 401) showText(err, errorMessage(ex), "text-red-600");
  } finally {
    btn.disabled = false;
  }
}

async function branchAction(btn) {
  const branch = branches.find((b) => String(b.id) === btn.dataset.rowId);
  if (!branch) return;
  const action = btn.dataset.branchAction;
  if (action === "edit") return openBranchForm(branch);
  if (action === "registers") return openRegisters(branch);
  branchesMsg("");
  try {
    if (action === "deactivate") {
      if (!confirm(`Nonaktifkan cabang ${branch.name}? Cabang dan mesin kasirnya tidak dapat dipakai sampai diaktifkan lagi.`)) return;
      await api.setBranchActive(branch.id, false);
      branchesMsg(`Cabang ${branch.code} dinonaktifkan.`, "text-green-700");
    } else if (action === "activate") {
      await api.setBranchActive(branch.id, true);
      branchesMsg(`Cabang ${branch.code} diaktifkan.`, "text-green-700");
    }
    await loadBranches();
  } catch (ex) {
    if (ex.status !== 401) branchesMsg(errorMessage(ex), "text-red-600");
  }
}

async function registerAction(btn) {
  const register = registers.find((r) => String(r.id) === btn.dataset.rowId);
  if (!register) return;
  const action = btn.dataset.registerAction;
  if (action === "edit") return openRegisterForm(register);
  registersMsg("");
  try {
    if (action === "deactivate") {
      if (!confirm(`Nonaktifkan mesin kasir ${register.name}?`)) return;
      await api.setRegisterActive(register.id, false);
      registersMsg(`Mesin kasir ${register.code} dinonaktifkan.`, "text-green-700");
    } else if (action === "activate") {
      await api.setRegisterActive(register.id, true);
      registersMsg(`Mesin kasir ${register.code} diaktifkan.`, "text-green-700");
    }
    await loadRegisters();
  } catch (ex) {
    if (ex.status !== 401) registersMsg(errorMessage(ex), "text-red-600");
  }
}

// ---- Master Produk & Harga (layar 18 dan 19) ----

let products = [];
let productsTotal = 0;
let productsOffset = 0;
let productsQuery = "";
let productsSeq = 0; // jawaban daftar yang lebih lama dari permintaan terakhir diabaikan
let productsNotice = ""; // pesan sukses dari formulir, ditampilkan di daftar
let editingProduct = null; // produk yang diubah; null = tambah baru
let minLoaded = null; // stok minimum cabang terpilih saat dimuat; null = belum ada nilai
let minSeq = 0;
const knownCategories = new Set();
const productsMsg = (text, cls) => showText($("#products-msg"), text, cls);
const productForm = () => $("#product-form");
const productFormError = (text) => showText($("#product-form-error"), text, "text-red-600");
const priceText = (n) => (Number.isFinite(n) ? formatNumber(n) : "");

function renderProducts() {
  const body = $("#products-body");
  body.replaceChildren();
  for (const p of products) {
    tableRow(body, (cell) => {
      cell(p.barcode || "—");
      cell(p.sku);
      cell(p.name);
      cell(p.category || "—");
      cell(formatRupiah(p.purchase_price));
      cell(formatRupiah(p.selling_price));
      cell("").append(statusBadge(p.active));
      const actions = cell("");
      actions.className = "space-x-1";
      actions.append(
        rowAction("productAction", "Ubah", "edit", p.id),
        p.active
          ? rowAction("productAction", "Nonaktifkan", "deactivate", p.id, "btn-danger")
          : rowAction("productAction", "Aktifkan", "activate", p.id),
      );
    });
  }
  if (!products.length) emptyRow(body, 8, "Produk tidak ditemukan.");
  $("#products-range").textContent = products.length
    ? `${productsOffset + 1}–${productsOffset + products.length} dari ${productsTotal} produk`
    : "";
  $("#products-prev").disabled = productsOffset === 0;
  $("#products-next").disabled = productsOffset + products.length >= productsTotal;
}

async function loadProducts() {
  const seq = ++productsSeq;
  const token = api.session()?.token;
  try {
    const r = await api.listProducts({
      q: productsQuery, includeInactive: $("#product-inactive").checked, limit: PAGE_SIZE, offset: productsOffset,
    });
    if (seq !== productsSeq || api.session()?.token !== token || currentId() !== "master-produk") return;
    if (!r.items.length && productsOffset > 0) {
      // halaman terakhir kosong (mis. produk terakhirnya dinonaktifkan): mundur ke halaman terakhir yang ada
      productsOffset = Math.max(0, Math.ceil(r.total / PAGE_SIZE) - 1) * PAGE_SIZE;
      return loadProducts();
    }
    products = r.items;
    productsTotal = r.total;
    for (const p of products) if (p.category) knownCategories.add(p.category);
    renderProducts();
  } catch (ex) {
    if (seq === productsSeq && ex.status !== 401) productsMsg(errorMessage(ex), "text-red-600");
  }
}

function openProducts() {
  productsOffset = 0;
  productsQuery = "";
  $("#product-q").value = "";
  $("#product-inactive").checked = false;
  products = [];
  productsTotal = 0;
  renderProducts();
  productsMsg(productsNotice, "text-green-700");
  productsNotice = "";
  loadProducts();
}

function searchProducts(e) {
  e.preventDefault();
  productsQuery = $("#product-q").value.trim();
  productsOffset = 0;
  productsMsg("");
  loadProducts();
}

function pageProducts(step) {
  productsOffset = Math.max(0, productsOffset + step * PAGE_SIZE);
  productsMsg("");
  loadProducts();
}

async function productAction(btn) {
  const product = products.find((p) => String(p.id) === btn.dataset.rowId);
  if (!product) return;
  const action = btn.dataset.productAction;
  if (action === "edit") {
    editingProduct = product;
    return go("form-produk");
  }
  productsMsg("");
  try {
    if (action === "deactivate") {
      if (!confirm(`Nonaktifkan produk ${product.name}? Produk tidak muncul lagi di kasir sampai diaktifkan kembali.`)) return;
      await api.setProductActive(product.id, false);
      productsMsg(`Produk ${product.sku} dinonaktifkan.`, "text-green-700");
    } else if (action === "activate") {
      await api.setProductActive(product.id, true);
      productsMsg(`Produk ${product.sku} diaktifkan.`, "text-green-700");
    }
    await loadProducts();
  } catch (ex) {
    if (ex.status !== 401) productsMsg(errorMessage(ex), "text-red-600");
  }
}

// Setelah produk tersimpan, formulir beralih ke mode ubah agar percobaan ulang tidak membuat produk ganda.
function showProductEditing(product) {
  editingProduct = product;
  const f = productForm();
  $("#product-form-title").textContent = `Ubah produk: ${product.sku}`;
  f.sku.disabled = true;
}

function openProductForm(product) {
  const f = productForm();
  f.reset();
  editingProduct = null;
  productFormError("");
  $("#product-form-title").textContent = "Tambah produk";
  f.sku.disabled = false;
  f.sku.value = product?.sku ?? "";
  f.barcode.value = product?.barcode ?? "";
  f.nama.value = product?.name ?? "";
  f.kategori.value = product?.category ?? "";
  f.satuan.value = product?.unit ?? "pcs";
  f.harga_beli.value = priceText(product?.purchase_price);
  f.harga_jual.value = priceText(product?.selling_price);
  $("#p-kat-list").replaceChildren(...[...knownCategories].sort().map((c) => new Option(c)));
  minLoaded = null;
  minSeq++;
  if (product) showProductEditing(product);
  loadProductBranches();
  (product ? f.nama : f.sku).focus();
}

// Stok minimum bersifat per cabang; hanya cabang aktif yang ditawarkan.
async function loadProductBranches() {
  const token = api.session()?.token;
  try {
    const list = await api.listBranches();
    if (api.session()?.token !== token || currentId() !== "form-produk") return;
    const select = $("#p-cabang");
    const keep = select.value;
    select.replaceChildren(
      new Option("— Tidak diatur —", ""),
      ...list.filter((b) => b.active).map((b) => new Option(`${b.name} (${b.code})`, String(b.id))),
    );
    select.value = keep;
  } catch (ex) {
    if (ex.status !== 401) productFormError(`Daftar cabang gagal dimuat, stok minimum belum bisa diatur. ${errorMessage(ex)}`);
  }
}

// Memuat stok minimum produk yang sedang diubah di cabang terpilih.
async function loadMinimum() {
  const f = productForm();
  const seq = ++minSeq;
  minLoaded = null;
  f.stok_minimum.value = "";
  const product = editingProduct;
  const branchId = f.cabang.value;
  if (!product || !branchId) return;
  try {
    const r = await api.listStock(branchId, { q: product.sku, limit: 200 });
    if (seq !== minSeq) return;
    const item = r.items.find((i) => i.product_id === product.id);
    if (item) {
      minLoaded = item.minimum;
      f.stok_minimum.value = String(item.minimum);
    }
  } catch (ex) {
    if (seq === minSeq && ex.status !== 401) productFormError(errorMessage(ex));
  }
}

async function saveProduct(e) {
  e.preventDefault();
  const f = e.target;
  const v = {
    sku: f.sku.value, barcode: f.barcode.value, name: f.nama.value, unit: f.satuan.value, category: f.kategori.value,
    purchasePrice: f.harga_beli.value, sellingPrice: f.harga_jual.value, branchId: f.cabang.value, minimum: f.stok_minimum.value,
  };
  const errors = validateProduct(v, !editingProduct);
  if (errors.length) return productFormError(errors.join(" "));
  const minimum = v.branchId ? parseMinimum(v.minimum) : null;
  const setMinimum = minimum !== null && minimum !== minLoaded;
  const isNew = !editingProduct;
  const patch = isNew ? null : productPatch(editingProduct, v);
  if (!isNew && !Object.keys(patch).length && !setMinimum) return productFormError("Tidak ada perubahan.");
  const btn = $("#product-save");
  btn.disabled = true;
  let stage = "produk";
  try {
    let saved = editingProduct;
    if (isNew) {
      saved = await api.createProduct(newProductPayload(v));
      showProductEditing(saved);
    } else if (Object.keys(patch).length) {
      saved = await api.updateProduct(editingProduct.id, patch);
      editingProduct = saved;
    }
    if (setMinimum) {
      stage = "stok minimum";
      await api.setMinimum(Number(v.branchId), saved.id, minimum);
      minLoaded = minimum;
    }
    productsNotice = `Produk ${saved.sku} ${isNew ? "dibuat" : "diperbarui"}.`;
    go("master-produk");
  } catch (ex) {
    if (ex.status === 401) return;
    productFormError(stage === "produk" ? errorMessage(ex) : `Produk tersimpan, tetapi stok minimum belum diatur. ${errorMessage(ex)}`);
  } finally {
    btn.disabled = false;
  }
}

// ---- Buka & Tutup Shift (layar Kasir) ----

let shiftSeq = 0; // jawaban server untuk layar yang sudah ditinggalkan diabaikan
let closingShift = null; // shift terbuka yang akan ditutup; null = belum dimuat atau sudah ditutup

// Mengembalikan fungsi yang melaporkan apakah pemuatan ini sudah usang (pindah layar, ganti sesi, atau pemuatan baru).
function shiftLoad(screenId) {
  const seq = ++shiftSeq;
  const token = api.session()?.token;
  return () => seq !== shiftSeq || api.session()?.token !== token || currentId() !== screenId;
}

function setDifference(el, difference) {
  const d = describeDifference(difference);
  el.textContent = d ? d.text : "—";
  el.classList.remove("text-red-600", "text-green-700");
  if (d) el.classList.add(d.cls);
}

async function openShiftScreen() {
  const stale = shiftLoad("buka-shift");
  const user = me();
  const form = $("#shift-open-form");
  const err = $("#shift-open-error");
  const submit = $("#shift-open-submit");
  form.reset();
  showText(err, "");
  $("#shift-open-cashier").textContent = user.name;
  $("#shift-open-time").textContent = formatDateTime(new Date().toISOString());
  $("#shift-register").replaceChildren();
  $("#shift-running").classList.add("hidden");
  form.classList.remove("hidden");
  submit.disabled = true;
  try {
    const running = await api.currentShift();
    if (stale()) return;
    if (running) {
      $("#shift-running-info").textContent = `Dibuka ${formatDateTime(running.opened_at)} · modal awal ${formatRupiah(running.opening_cash)}.`;
      $("#shift-running").classList.remove("hidden");
      form.classList.add("hidden");
      return;
    }
    if (!user.branch_id) return showText(err, "Akun Anda belum terhubung ke cabang. Hubungi Owner.", "text-red-600");
    const registers = activeRegisters(await api.listRegisters(user.branch_id));
    if (stale()) return;
    $("#shift-register").replaceChildren(...registers.map((r) => new Option(`${r.name} (${r.code})`, String(r.id))));
    if (!registers.length) return showText(err, "Belum ada mesin kasir aktif di cabang ini. Hubungi Owner.", "text-red-600");
    submit.disabled = false;
  } catch (ex) {
    if (!stale() && ex.status !== 401) showText(err, errorMessage(ex), "text-red-600");
  }
}

async function submitOpenShift(e) {
  e.preventDefault();
  const f = e.target;
  const err = $("#shift-open-error");
  const v = { registerId: f.register.value, openingCash: f.opening_cash.value };
  const errors = validateOpen(v);
  if (errors.length) return showText(err, errors.join(" "), "text-red-600");
  const btn = $("#shift-open-submit");
  btn.disabled = true;
  try {
    const { register_id, opening_cash } = openPayload(v);
    await api.openShift(register_id, opening_cash);
    go("penjualan");
  } catch (ex) {
    if (ex.status !== 401) showText(err, errorMessage(ex), "text-red-600");
  } finally {
    btn.disabled = false;
  }
}

async function closeShiftScreen() {
  const stale = shiftLoad("tutup-shift");
  const form = $("#shift-close-form");
  closingShift = null;
  form.reset();
  form.classList.add("hidden");
  for (const id of ["#shift-close-done", "#shift-close-empty"]) $(id).classList.add("hidden");
  showText($("#shift-close-error"), "");
  showText($("#shift-close-load-error"), "");
  setDifference($("#shift-close-diff"), NaN);
  try {
    const shift = await api.currentShift();
    if (stale()) return;
    if (!shift) return $("#shift-close-empty").classList.remove("hidden");
    closingShift = shift;
    $("#shift-close-opened").textContent = formatDateTime(shift.opened_at);
    $("#shift-close-opening").textContent = formatRupiah(shift.opening_cash);
    $("#shift-close-cash").textContent = formatRupiah(cashSales(shift));
    $("#shift-close-expected").textContent = formatRupiah(shift.expected_cash);
    form.classList.remove("hidden");
    $("#uang-laci").focus();
  } catch (ex) {
    if (!stale() && ex.status !== 401) showText($("#shift-close-load-error"), errorMessage(ex), "text-red-600");
  }
}

function previewDifference() {
  if (!closingShift) return;
  const cash = parseRupiah($("#uang-laci").value);
  setDifference($("#shift-close-diff"), cash === null ? NaN : cash - closingShift.expected_cash);
}

async function submitCloseShift(e) {
  e.preventDefault();
  if (!closingShift) return;
  const err = $("#shift-close-error");
  const v = { closingCash: e.target.closing_cash.value };
  const errors = validateClose(v);
  if (errors.length) return showText(err, errors.join(" "), "text-red-600");
  const btn = $("#shift-close-submit");
  btn.disabled = true;
  try {
    const closed = await api.closeShift(closingShift.id, closePayload(v).closing_cash);
    closingShift = null;
    $("#shift-done-expected").textContent = formatRupiah(closed.expected_cash);
    $("#shift-done-closing").textContent = formatRupiah(closed.closing_cash);
    setDifference($("#shift-done-diff"), closed.difference);
    $("#shift-close-form").classList.add("hidden");
    $("#shift-close-done").classList.remove("hidden");
  } catch (ex) {
    if (ex.status !== 401) showText(err, errorMessage(ex), "text-red-600");
  } finally {
    btn.disabled = false;
  }
}

// ---- Penjualan, Pembayaran, Struk & Transaksi Ditahan (layar Kasir) ----
// Harga, total, dan kembalian akhir selalu dari server; angka di klien hanya untuk tampilan sebelum dikirim.

let cart = []; // [{ product, quantity }]
let salesOwner = null; // id pengguna pemilik keranjang/struk; berganti saat masuk dengan akun lain
let shiftOpen = false;
let saleProducts = [];
let productSeq = 0; // pencarian produk yang lebih lama dari yang terakhir diabaikan
let salesSeq = 0;
let payTarget = null; // null = bayar keranjang; selain itu transaksi ditahan yang dilunasi
let payMethod = "tunai";
let paying = false;
let lastReceipt = null;
let heldSales = [];
let heldNotice = "";
const saleMsg = (text, cls) => showText($("#sale-msg"), text, cls);

function resetSalesFor(userId) {
  if (userId === salesOwner) return;
  salesOwner = userId;
  cart = [];
  payTarget = null;
  lastReceipt = null;
  heldSales = [];
  heldNotice = "";
  historySales = [];
  historyTotal = historyOffset = 0;
  reversalTarget = reversalDone = null;
}

function salesLoad(screenId) {
  const seq = ++salesSeq;
  const token = api.session()?.token;
  return () => seq !== salesSeq || api.session()?.token !== token || currentId() !== screenId;
}

function el(tag, className, text) {
  const n = document.createElement(tag);
  if (className) n.className = className;
  if (text !== undefined) n.textContent = text;
  return n;
}

function renderSaleProducts() {
  const box = $("#sale-products");
  box.replaceChildren();
  for (const p of saleProducts) {
    const b = el("button", "card text-left");
    b.type = "button";
    b.dataset.addProduct = String(p.id);
    b.append(el("p", "font-bold text-sm", p.name), el("p", "text-xs text-slate-500", [p.barcode || p.sku, p.unit].filter(Boolean).join(" · ")));
    b.append(el("p", "font-extrabold mt-2", formatRupiah(p.selling_price)));
    box.append(b);
  }
  if (!saleProducts.length) box.append(el("p", "text-sm text-slate-500 col-span-full", "Produk tidak ditemukan."));
}

function renderCart() {
  const list = $("#cart-lines");
  list.replaceChildren();
  for (const l of cart) {
    const li = el("li", "py-2 space-y-1");
    const top = el("div", "flex justify-between gap-2");
    top.append(el("span", "", l.product.name), el("b", "whitespace-nowrap", formatRupiah(lineTotal(l))));
    const ctl = el("div", "flex items-center gap-1 text-xs text-slate-500");
    const act = (label, action, extra = "") => {
      const b = el("button", `btn !py-0.5 !px-2 text-xs ${extra}`.trim(), label);
      b.type = "button";
      b.dataset.cartAction = action;
      b.dataset.productId = String(l.product.id);
      return b;
    };
    ctl.append(act("−", "dec"), el("span", "px-1 font-bold text-slate-800", String(l.quantity)), act("+", "inc"));
    ctl.append(el("span", "", `× ${formatRupiah(l.product.selling_price)}`), act("Hapus", "remove", "btn-danger ml-auto"));
    li.append(top, ctl);
    list.append(li);
  }
  $("#cart-empty").classList.toggle("hidden", cart.length > 0);
  $("#cart-count").textContent = `${cartCount(cart)} item`;
  $("#cart-total").textContent = formatRupiah(cartTotal(cart));
  $("#cart-pay").disabled = $("#cart-hold").disabled = !cart.length || !shiftOpen;
  $("#cart-clear").disabled = !cart.length;
}

function addProduct(product) {
  const next = addToCart(cart, product);
  if (next === cart) return saleMsg(`Keranjang penuh (maksimal ${MAX_ITEMS} baris).`, "text-red-600");
  cart = next;
  renderCart();
}

async function loadSaleProducts(q) {
  const seq = ++productSeq;
  const token = api.session()?.token;
  try {
    const r = await api.listProducts({ q, limit: 24 });
    if (seq !== productSeq || api.session()?.token !== token || currentId() !== "penjualan") return;
    saleProducts = r.items;
    renderSaleProducts();
  } catch (ex) {
    if (seq === productSeq && ex.status !== 401) saleMsg(errorMessage(ex), "text-red-600");
  }
}

async function openSalesScreen() {
  const stale = salesLoad("penjualan");
  $("#sale-q").value = "";
  saleMsg("");
  shiftOpen = false;
  saleProducts = [];
  renderSaleProducts();
  renderCart();
  $("#sale-no-shift").classList.add("hidden");
  $("#sale-q").focus();
  loadSaleProducts("");
  try {
    const shift = await api.currentShift();
    if (stale()) return;
    shiftOpen = Boolean(shift);
    $("#sale-no-shift").classList.toggle("hidden", shiftOpen);
    renderCart();
  } catch (ex) {
    if (!stale() && ex.status !== 401) saleMsg(errorMessage(ex), "text-red-600");
  }
}

// Teks mirip barcode dicoba sebagai scan (barcode persis); bila tidak ada, dicari sebagai nama/SKU.
async function submitSaleSearch(e) {
  e.preventDefault();
  const input = $("#sale-q");
  const q = input.value.trim();
  saleMsg("");
  if (q && isBarcodeLike(q)) {
    const token = api.session()?.token;
    try {
      const product = await api.productByBarcode(q);
      if (api.session()?.token !== token || currentId() !== "penjualan") return;
      if (product) {
        addProduct(product);
        input.value = "";
        input.focus();
        return;
      }
    } catch (ex) {
      if (ex.status !== 401) saleMsg(errorMessage(ex), "text-red-600");
      return;
    }
  }
  loadSaleProducts(q);
}

function cartAction(btn) {
  const line = cart.find((l) => String(l.product.id) === btn.dataset.productId);
  if (!line) return;
  const { product, quantity } = line;
  saleMsg("");
  const action = btn.dataset.cartAction;
  if (action === "remove") cart = removeFromCart(cart, product.id);
  else cart = setQuantity(cart, product.id, quantity + (action === "inc" ? 1 : -1));
  renderCart();
}

async function holdCart() {
  if (!cart.length || !shiftOpen) return;
  const btn = $("#cart-hold");
  btn.disabled = true;
  saleMsg("");
  try {
    const sale = await api.holdSale(cartItems(cart));
    cart = [];
    heldNotice = `Transaksi ${sale.number} ditahan.`;
    go("transaksi-ditahan");
  } catch (ex) {
    if (ex.status !== 401) saleMsg(errorMessage(ex), "text-red-600");
  } finally {
    renderCart();
  }
}

function startPayment(target) {
  payTarget = target;
  go("pembayaran");
}

const payTotal = () => (payTarget ? payTarget.total : cartTotal(cart));

function setPayMethod(method) {
  payMethod = method;
  $$("[data-pay-method]").forEach((b) => b.classList.toggle("btn-primary", b.dataset.payMethod === method));
  $$("[data-pay-panel]").forEach((p) => p.classList.toggle("hidden", p.dataset.payPanel !== (method === "tunai" ? "tunai" : "ref")));
  $("#pay-amount-label").textContent = method === "tunai" ? "Uang diterima (Rp)" : `Nominal ${METHODS[method]} (Rp)`;
  // Non-tunai tidak boleh melebihi total, jadi nominal awalnya total; tunai diisi kasir (atau tombol pecahan).
  $("#pay-amount").value = method === "tunai" ? "" : formatNumber(payTotal());
  showText($("#pay-error"), "");
  updateChange();
}

function updateChange() {
  const change = payMethod === "tunai" ? changeFor(payTotal(), $("#pay-amount").value) : null;
  $("#pay-change").textContent = change === null ? "—" : formatRupiah(change);
}

function openPaymentScreen() {
  if (!payTarget && !cart.length) return go("penjualan");
  const form = $("#pay-form");
  form.reset();
  paying = false;
  $("#pay-submit").disabled = false;
  $("#pay-source").textContent = payTarget ? `Transaksi ditahan ${payTarget.number}` : `${cartCount(cart)} item`;
  $("#pay-total").textContent = formatRupiah(payTotal());
  const buttons = cashShortcuts(payTotal()).map((n, i) => {
    const b = el("button", "btn !py-1.5", i === 0 ? "Uang pas" : formatNumber(n));
    b.type = "button";
    b.dataset.payAmount = String(n);
    return b;
  });
  $("#pay-shortcuts").replaceChildren(...buttons);
  setPayMethod("tunai");
  $("#pay-amount").focus();
}

async function submitPayment(e) {
  e.preventDefault();
  if (paying) return;
  const f = e.target;
  const err = $("#pay-error");
  const v = { method: payMethod, amount: f.amount.value, reference: f.reference.value };
  const errors = validatePayment(v, payTotal());
  if (errors.length) return showText(err, errors.join(" "), "text-red-600");
  const btn = $("#pay-submit");
  paying = true;
  btn.disabled = true;
  try {
    const payments = [paymentPayload(v)];
    const sale = payTarget ? await api.paySale(payTarget.id, payments) : await api.createSale(cartItems(cart), payments);
    if (!payTarget) cart = [];
    payTarget = null;
    lastReceipt = sale;
    go("struk");
  } catch (ex) {
    if (ex.status === 401) return;
    // Galat jaringan: transaksi bisa saja sudah tercatat, jadi kasir diminta memeriksa dulu sebelum mengulang.
    const hint = ex instanceof ApiError ? "" : " Transaksi mungkin sudah tercatat; periksa dulu sebelum mengulang.";
    showText(err, errorMessage(ex) + hint, "text-red-600");
  } finally {
    paying = false;
    btn.disabled = false;
  }
}

function setReceiptWidth(width) {
  const mm = String(receiptPaperMm(width));
  $("#receipt").dataset.width = mm;
  $$("[data-receipt-width]").forEach((b) => b.classList.toggle("btn-primary", b.dataset.receiptWidth === mm));
}

// Saat mencetak dari layar Struk: ukuran kertas (@page) mengikuti pilihan lebar dan hanya struk yang tercetak.
// Dipasang lewat beforeprint/afterprint agar Ctrl+P ikut tercakup dan cetak layar lain tidak terpengaruh.
window.addEventListener("beforeprint", () => {
  if (currentId() !== "struk" || !lastReceipt) return;
  let style = $("#receipt-page-style");
  if (!style) {
    style = document.createElement("style");
    style.id = "receipt-page-style";
    document.head.append(style);
  }
  style.textContent = receiptPageCss($("#receipt").dataset.width);
  document.body.dataset.printing = "receipt";
});
window.addEventListener("afterprint", () => {
  $("#receipt-page-style")?.remove();
  delete document.body.dataset.printing;
});

function renderReceipt() {
  const sale = lastReceipt;
  $("#receipt-empty").classList.toggle("hidden", Boolean(sale));
  $("#receipt").classList.toggle("hidden", !sale);
  $("#receipt-print").disabled = !sale;
  if (!sale) return;
  // Nama kasir hanya diketahui untuk transaksi milik akun yang masuk (server hanya mengirim id kasir).
  const cashier = sale.cashier_id === me()?.id ? ` · Kasir: ${me().name}` : "";
  const status = sale.status === "void" || sale.status === "refund" ? ` · ${statusLabel(sale.status).toUpperCase()}` : "";
  $("#receipt-meta").textContent = `${sale.number} · ${formatDateTime(sale.created_at)}${cashier}${status}`;
  const rows = receiptLines(sale).map((r) => {
    const p = el("p", "flex justify-between gap-2" + (r.bold ? " font-bold" : "") + (r.rule ? " border-t border-dashed border-slate-300 pt-1" : ""));
    p.append(el("span", "", r.left), el("span", "", r.right));
    return p;
  });
  $("#receipt-lines").replaceChildren(...rows);
}

function renderHeld() {
  const box = $("#held-list");
  box.replaceChildren();
  for (const sale of heldSales) {
    const d = describeHeld(sale);
    const card = el("div", "card");
    const names = (sale.items ?? []).map((it) => `${it.quantity} ${it.name}`).join(", ");
    const pay = el("button", "btn btn-primary w-full mt-3", "Bayar");
    pay.type = "button";
    pay.dataset.heldPay = String(sale.id);
    card.append(el("p", "font-bold", d.title), el("p", "text-xs text-slate-500", d.number), el("p", "text-xs text-slate-500 mt-1", names));
    card.append(el("p", "font-extrabold mt-2", d.total), pay);
    box.append(card);
  }
  $("#held-empty").classList.toggle("hidden", heldSales.length > 0);
}

async function openHeldScreen() {
  const stale = salesLoad("transaksi-ditahan");
  heldSales = [];
  renderHeld();
  $("#held-empty").classList.add("hidden"); // belum dimuat: jangan klaim kosong
  showText($("#held-msg"), heldNotice, "text-green-700");
  heldNotice = "";
  try {
    const r = await api.listHeldSales();
    if (stale()) return;
    heldSales = r.items ?? [];
    renderHeld();
  } catch (ex) {
    if (!stale() && ex.status !== 401) showText($("#held-msg"), errorMessage(ex), "text-red-600");
  }
}

// ---- Riwayat Transaksi & Void/Refund (layar 7 dan 9) ----
// Void/refund hanya diajukan Kasir: ia meminta token persetujuan dengan kredensial supervisor yang diketik
// di perangkatnya, lalu memakai token itu (sekali pakai) untuk memproses. Server belum punya antrean pengajuan.

let historySales = [];
let historyTotal = 0;
let historyOffset = 0;
let historySeq = 0; // jawaban daftar yang lebih lama dari permintaan terakhir diabaikan
let reversalTarget = null; // transaksi yang diajukan void/refund; null = belum dipilih
let reversalDone = null; // transaksi hasil void/refund yang baru diproses
let reversing = false;
const historyMsg = (text, cls) => showText($("#history-msg"), text, cls);

function renderHistory() {
  const body = $("#history-body");
  body.replaceChildren();
  const role = getRole();
  for (const s of historySales) {
    tableRow(body, (cell) => {
      cell(s.number);
      cell(formatDateTime(s.created_at));
      cell(formatRupiah(s.total));
      cell("").append(el("span", `badge ${statusClass(s.status)}`.trim(), statusLabel(s.status)));
      const actions = cell("");
      actions.className = "space-x-1";
      if (s.status !== "ditahan") actions.append(rowAction("saleAction", "Struk", "receipt", s.id));
      if (canRequestReversal(role, s)) actions.append(rowAction("saleAction", "Ajukan void/refund", "reverse", s.id, "btn-danger"));
    });
  }
  if (!historySales.length) emptyRow(body, 5, "Belum ada transaksi.");
  $("#history-range").textContent = historySales.length
    ? `${historyOffset + 1}–${historyOffset + historySales.length} dari ${historyTotal} transaksi`
    : "";
  $("#history-prev").disabled = historyOffset === 0;
  $("#history-next").disabled = historyOffset + historySales.length >= historyTotal;
}

async function loadHistory() {
  const seq = ++historySeq;
  const token = api.session()?.token;
  try {
    const r = await api.listSales(historyQuery({ status: $("#history-status").value, offset: historyOffset }));
    if (seq !== historySeq || api.session()?.token !== token || currentId() !== "riwayat") return;
    const items = r.items ?? [];
    const lastOffset = lastPageOffset(r.total);
    if (!items.length && lastOffset < historyOffset) {
      historyOffset = lastOffset; // halaman yang diminta sudah kosong: mundur ke halaman terakhir yang ada
      return loadHistory();
    }
    historySales = items;
    historyTotal = r.total;
    renderHistory();
  } catch (ex) {
    if (seq === historySeq && ex.status !== 401) historyMsg(errorMessage(ex), "text-red-600");
  }
}

function openHistoryScreen() {
  historyOffset = historyTotal = 0;
  historySales = [];
  $("#history-status").value = "";
  historyMsg("");
  renderHistory();
  $("#history-range").textContent = "";
  $("#history-next").disabled = true; // belum dimuat
  loadHistory();
}

function pageHistory(step) {
  historyOffset = Math.max(0, historyOffset + step * HISTORY_PAGE_SIZE);
  historyMsg("");
  loadHistory();
}

async function saleAction(btn) {
  const sale = historySales.find((s) => String(s.id) === btn.dataset.rowId);
  if (!sale) return;
  historyMsg("");
  if (btn.dataset.saleAction === "reverse") {
    reversalTarget = sale;
    reversalDone = null;
    return go("persetujuan");
  }
  // Daftar tidak memuat rincian barang dan pembayaran, jadi struk dibaca dari server.
  const token = api.session()?.token;
  btn.disabled = true;
  try {
    const full = await api.getSale(sale.id);
    if (api.session()?.token !== token || currentId() !== "riwayat") return;
    lastReceipt = full;
    go("struk");
  } catch (ex) {
    if (ex.status !== 401) historyMsg(errorMessage(ex), "text-red-600");
  } finally {
    btn.disabled = false;
  }
}

// Server memakai 403 juga untuk persetujuan yang tidak sah/kedaluwarsa/terpakai; pesannya lebih informatif.
const reversalError = (ex) => (ex instanceof ApiError && ex.status === 403 && ex.message ? ex.message : errorMessage(ex));

function syncSecretType() {
  const pin = $("#spv-type").value === "pin";
  const input = $("#pin-spv");
  $("#spv-secret-label").textContent = pin ? "PIN supervisor (6-8 digit)" : "Kata sandi supervisor";
  input.inputMode = pin ? "numeric" : "text";
  if (pin) input.maxLength = 8;
  else input.removeAttribute("maxlength");
  input.value = "";
}

function openReversalScreen() {
  const form = $("#reversal-form");
  const target = reversalTarget;
  const isCashier = getRole() === "kasir";
  form.reset();
  showText($("#reversal-error"), "");
  $("#alasan-list").replaceChildren(...REASONS.map((r) => new Option(r)));
  $("#reversal-done").classList.add("hidden");
  form.classList.toggle("hidden", !(target && isCashier));
  $("#reversal-empty").classList.toggle("hidden", Boolean(target) || !isCashier);
  syncSecretType();
  if (!target || !isCashier) return;
  $("#reversal-sale").textContent = `${target.number} · ${formatRupiah(target.total)}`;
  $("#reversal-meta").textContent = `${formatDateTime(target.created_at)} · ${statusLabel(target.status)}`;
  $("#alasan").focus();
}

async function submitReversal(e) {
  e.preventDefault();
  const sale = reversalTarget;
  if (reversing || !sale) return;
  const f = e.target;
  const err = $("#reversal-error");
  const v = {
    kind: f.kind.value, reason: f.reason.value, supervisor: f.supervisor.value,
    secretType: f.secret_type.value, secret: f.secret.value,
  };
  const errors = validateReversal(v);
  if (errors.length) return showText(err, errors.join(" "), "text-red-600");
  const token = api.session()?.token;
  const stale = () => api.session()?.token !== token || reversalTarget !== sale;
  const btn = $("#reversal-submit");
  reversing = true;
  btn.disabled = true;
  let processing = false;
  try {
    const { approval_token } = await api.requestApproval(approvalPayload(v, sale.id));
    processing = true;
    const done = await api.reverseSale(sale.id, v.kind, reversePayload(v, approval_token));
    if (stale()) return;
    reversalDone = done;
    $("#reversal-done-msg").textContent = `Transaksi ${done.number} sekarang berstatus ${statusLabel(done.status)}; stok kembali ke cabang.`;
    $("#reversal-form").classList.add("hidden");
    $("#reversal-done").classList.remove("hidden");
  } catch (ex) {
    if (ex.status === 401 || stale()) return;
    // Galat jaringan saat memproses: void/refund bisa saja sudah tercatat, jadi kasir diminta memeriksa dulu.
    const hint = processing && !(ex instanceof ApiError) ? " Pembatalan mungkin sudah tercatat; periksa di Riwayat sebelum mengulang." : "";
    showText(err, reversalError(ex) + hint, "text-red-600");
  } finally {
    reversing = false;
    btn.disabled = false;
    f.secret.value = ""; // PIN/kata sandi supervisor tidak dibiarkan di layar
  }
}

// ---- Stok, Penerimaan Barang, dan Stok Opname (layar 10, 11, dan 12) ----

// Server memakai 403 juga untuk pengguna tanpa cabang; pesannya lebih informatif daripada pesan umum.
const stockError = reversalError;
const myBranchId = () => me()?.branch_id || 0;
const NO_BRANCH = "Akun Anda belum terikat ke cabang, jadi stok cabang belum bisa dikelola.";

let stockItems = [];
let stockTotal = 0;
let stockOffset = 0;
let stockText = "";
let stockSeq = 0; // jawaban daftar yang lebih lama dari permintaan terakhir diabaikan
let stockSummarySeq = 0;
const stockMsg = (text, cls) => showText($("#stock-msg"), text, cls);
// Kepala Toko hanya melihat cabangnya sendiri; Owner memilih cabang.
const stockBranchId = () => (getRole() === "owner" ? Number($("#stock-branch").value) || 0 : myBranchId());

function renderStock() {
  const body = $("#stock-body");
  body.replaceChildren();
  for (const it of stockItems) {
    tableRow(body, (cell) => {
      cell(it.name);
      cell(it.sku);
      cell(formatNumber(it.quantity));
      cell(formatNumber(it.minimum));
      const status = stockStatus(it);
      cell("").append(el("span", `badge ${status.cls}`.trim(), status.label));
    });
  }
  if (!stockItems.length) emptyRow(body, 5, "Produk tidak ditemukan.");
  $("#stock-range").textContent = stockItems.length
    ? `${stockOffset + 1}–${stockOffset + stockItems.length} dari ${stockTotal} produk`
    : "";
  $("#stock-prev").disabled = stockOffset === 0;
  $("#stock-next").disabled = stockOffset + stockItems.length >= stockTotal;
}

async function loadStock() {
  const seq = ++stockSeq;
  const token = api.session()?.token;
  const branchId = stockBranchId();
  if (!branchId) {
    stockItems = [];
    stockTotal = 0;
    renderStock();
    return stockMsg(getRole() === "owner" ? "Belum ada cabang aktif." : NO_BRANCH, "text-red-600");
  }
  try {
    const r = await api.listStock(branchId, stockQuery({ q: stockText, low: $("#stock-low").checked, offset: stockOffset }));
    if (seq !== stockSeq || api.session()?.token !== token || currentId() !== "stok") return;
    const lastOffset = lastStockOffset(r.total);
    if (!r.items.length && lastOffset < stockOffset) {
      stockOffset = lastOffset; // halaman yang diminta sudah kosong: mundur ke halaman terakhir yang ada
      return loadStock();
    }
    stockItems = r.items;
    stockTotal = r.total;
    renderStock();
  } catch (ex) {
    if (seq === stockSeq && ex.status !== 401) stockMsg(stockError(ex), "text-red-600");
  }
}

// Ringkasan tidak tergantung pencarian: jumlah seluruh produk aktif dan yang di bawah minimum di cabang itu.
async function loadStockSummary() {
  const seq = ++stockSummarySeq;
  const token = api.session()?.token;
  const branchId = stockBranchId();
  if (!branchId) return;
  try {
    const [all, low] = await Promise.all([api.listStock(branchId, { limit: 1 }), api.listStock(branchId, { limit: 1, low: true })]);
    if (seq !== stockSummarySeq || api.session()?.token !== token || currentId() !== "stok") return;
    $("#stock-kpi-total").textContent = formatNumber(all.total);
    $("#stock-kpi-low").textContent = formatNumber(low.total);
  } catch {
    // ringkasan tetap "—"; galat yang sama sudah tampil dari pemuatan daftar
  }
}

function refreshStock() {
  loadStock();
  loadStockSummary();
}

// Hanya cabang aktif yang ditawarkan kepada Owner.
async function loadStockBranches() {
  const token = api.session()?.token;
  try {
    const list = (await api.listBranches()).filter((b) => b.active);
    if (api.session()?.token !== token || currentId() !== "stok") return false;
    $("#stock-branch").replaceChildren(...list.map((b) => new Option(`${b.name} (${b.code})`, String(b.id))));
    return true;
  } catch (ex) {
    if (ex.status !== 401) stockMsg(`Daftar cabang gagal dimuat. ${errorMessage(ex)}`, "text-red-600");
    return false;
  }
}

async function openStock() {
  stockOffset = stockTotal = 0;
  stockText = "";
  stockItems = [];
  $("#stock-q").value = "";
  $("#stock-low").checked = false;
  $("#stock-kpi-total").textContent = $("#stock-kpi-low").textContent = "—";
  stockMsg("");
  renderStock();
  $("#stock-next").disabled = true; // belum dimuat
  if (getRole() === "owner" && !(await loadStockBranches())) return;
  refreshStock();
}

function searchStock(e) {
  e.preventDefault();
  stockText = $("#stock-q").value.trim();
  stockOffset = 0;
  stockMsg("");
  loadStock();
}

function pageStock(step) {
  stockOffset = Math.max(0, stockOffset + step * STOCK_PAGE_SIZE);
  stockMsg("");
  loadStock();
}

// -- Penerimaan barang --

let goodsLines = []; // [{ productId, sku, name, quantity, unitCost }] (string dari formulir)
let receiptFound = []; // hasil pencarian produk yang belum dipilih
let receiptSeq = 0;
let receiptSaving = false;
const receiptError = (text) => showText($("#receipt-error"), text, "text-red-600");
const receiptSearchMsg = (text, cls) => showText($("#receipt-search-msg"), text, cls);

function lineSubtotalText(l) {
  const qty = parseCount(l.quantity);
  const cost = parseUnitCost(l.unitCost);
  return qty === null || cost === null ? "—" : formatRupiah(qty * cost);
}

// key menentukan atribut data-{key}-id / data-{key}-field yang dibaca penangan "input" (penerimaan: line, PO: po).
function lineInput(l, field, label, width, key = "line") {
  const input = el("input", `inp ${width}`);
  input.value = l[field];
  input.inputMode = "numeric";
  input.autocomplete = "off";
  input.dataset[`${key}Id`] = String(l.productId);
  input.dataset[`${key}Field`] = field;
  input.setAttribute("aria-label", `${label} ${l.name}`);
  return input;
}

function renderReceiptTotal() {
  $("#receipt-total").textContent = formatRupiah(receiptTotal(goodsLines));
}

function renderGoodsLines() {
  const body = $("#receipt-body");
  body.replaceChildren();
  for (const l of goodsLines) {
    tableRow(body, (cell) => {
      cell(`${l.name} (${l.sku})${l.remaining ? ` · sisa ${formatNumber(l.remaining)}` : ""}`);
      cell("").append(lineInput(l, "quantity", "Jumlah diterima", "!w-24"));
      cell("").append(lineInput(l, "unitCost", "Harga beli", "!w-32"));
      cell(lineSubtotalText(l)).dataset.subtotal = String(l.productId);
      cell("").append(rowAction("receiptAction", "Hapus", "remove", l.productId, "btn-danger"));
    });
  }
  if (!goodsLines.length) emptyRow(body, 5, "Belum ada barang. Cari atau scan barang di atas.");
  renderReceiptTotal();
}

function renderReceiptResults() {
  const list = $("#receipt-results");
  list.replaceChildren();
  for (const p of receiptFound) {
    const li = el("li", "py-2 flex items-center justify-between gap-2");
    li.append(el("span", "", `${p.name} (${p.sku})`), rowAction("receiptAction", "Tambah", "add", p.id));
    list.append(li);
  }
  list.classList.toggle("hidden", !receiptFound.length);
}

function addReceiptProduct(product) {
  goodsLines = addReceiptLine(goodsLines, product);
  receiptFound = [];
  receiptError("");
  renderReceiptResults();
  renderGoodsLines();
  $(`[data-line-id="${product.id}"][data-line-field="quantity"]`)?.focus();
}

// Penerimaan dari PO: PO dipilih di #receipt-po (kosong = penerimaan langsung tanpa PO). PO yang ditunjuk dari
// daftar PO ("Terima barang") dipilih otomatis saat layar dibuka.
let pendingReceivePo = 0;
let receivePo = null; // rincian PO terpilih dari server; null = belum dimuat atau tanpa PO
let receivePoSeq = 0;
const receivePoId = () => Number($("#receipt-po").value) || 0;
const receivePoMsg = (text, cls) => showText($("#receipt-po-msg"), text, cls);

// Mode PO: barang diambil dari PO, jadi pencarian barang disembunyikan.
function syncReceiveMode() {
  const fromPo = receivePoId() > 0;
  $("#receipt-search").classList.toggle("hidden", fromPo);
  $("#receipt-search-msg").classList.toggle("hidden", fromPo || !$("#receipt-search-msg").textContent);
  $("#receipt-results").classList.toggle("hidden", fromPo || !receiptFound.length);
}

async function chooseReceivePo() {
  const id = receivePoId();
  const seq = ++receivePoSeq;
  receiptSeq++; // pencarian barang yang masih berjalan diabaikan
  goodsLines = [];
  receiptFound = [];
  receivePo = null;
  receiptError("");
  receivePoMsg("");
  syncReceiveMode();
  renderReceiptResults();
  renderGoodsLines();
  if (!id) return;
  const token = api.session()?.token;
  try {
    const po = await api.getPurchase(id);
    if (seq !== receivePoSeq || api.session()?.token !== token || currentId() !== "penerimaan-barang") return;
    receivePo = po;
    goodsLines = receiveLinesFromPurchase(po);
    renderGoodsLines();
    if (goodsLines.length) receivePoMsg("Kosongkan jumlah (atau isi 0) untuk barang yang belum datang; PO tetap dipesan sampai seluruhnya diterima.");
    else receiptError(`${po.number} tidak punya sisa pesanan untuk diterima.`);
  } catch (ex) {
    if (seq !== receivePoSeq || ex.status === 401) return;
    $("#receipt-po").value = "";
    syncReceiveMode();
    receiptError(`${stockError(ex)} Pilih PO lain atau terima tanpa PO.`);
  }
}

async function loadReceivePurchases(selectId) {
  const token = api.session()?.token;
  const select = $("#receipt-po");
  try {
    const r = await api.listPurchases({ status: "dipesan", limit: 200 });
    if (api.session()?.token !== token || currentId() !== "penerimaan-barang") return;
    select.append(...r.items.map((po) => new Option(`${po.number} · ${po.supplier_name}`, String(po.id))));
    if (r.total > r.items.length) receivePoMsg(`Hanya ${r.items.length} dari ${r.total} PO dipesan yang ditampilkan.`);
    if (selectId && r.items.some((po) => po.id === selectId)) {
      select.value = String(selectId);
      await chooseReceivePo();
    }
  } catch (ex) {
    if (ex.status !== 401 && currentId() === "penerimaan-barang") {
      receivePoMsg(`Daftar PO gagal dimuat. ${stockError(ex)} Penerimaan tanpa PO tetap bisa dipakai.`, "text-red-600");
    }
  }
}

function openReceipt() {
  goodsLines = [];
  receiptFound = [];
  receivePo = null;
  receiptSeq++;
  receivePoSeq++;
  $("#receipt-form").reset();
  $("#receipt-q").value = "";
  receiptError("");
  receiptSearchMsg("");
  receivePoMsg("");
  $("#receipt-po").replaceChildren(new Option("— Tanpa PO (penerimaan langsung) —", ""));
  $("#receipt-done").classList.add("hidden");
  $("#receipt-panel").classList.remove("hidden");
  syncReceiveMode();
  renderReceiptResults();
  renderGoodsLines();
  const fromList = pendingReceivePo;
  pendingReceivePo = 0;
  loadReceivePurchases(fromList);
  $("#receipt-q").focus();
}

async function searchReceiptProducts(e) {
  e.preventDefault();
  const q = $("#receipt-q").value.trim();
  receiptSearchMsg("");
  if (!q) return;
  const seq = ++receiptSeq;
  const token = api.session()?.token;
  try {
    const r = await api.listProducts({ q, limit: 10 });
    if (seq !== receiptSeq || api.session()?.token !== token || currentId() !== "penerimaan-barang") return;
    // Hasil scan (barcode/SKU persis) langsung masuk ke daftar penerimaan.
    const exact = r.items.filter((p) => p.barcode === q || p.sku === q.toUpperCase());
    if (exact.length === 1) {
      $("#receipt-q").value = "";
      return addReceiptProduct(exact[0]);
    }
    receiptFound = r.items;
    renderReceiptResults();
    if (!r.items.length) receiptSearchMsg("Barang tidak ditemukan.", "text-red-600");
  } catch (ex) {
    if (seq === receiptSeq && ex.status !== 401) receiptSearchMsg(stockError(ex), "text-red-600");
  }
}

function receiptAction(btn) {
  const id = Number(btn.dataset.rowId);
  if (btn.dataset.receiptAction === "remove") {
    goodsLines = removeReceiptLine(goodsLines, id);
    return renderGoodsLines();
  }
  const product = receiptFound.find((p) => p.id === id);
  if (product) addReceiptProduct(product);
}

async function submitReceipt(e) {
  e.preventDefault();
  if (receiptSaving) return;
  const reference = $("#sj").value;
  const poId = receivePoId();
  if (poId && receivePo?.id !== poId) return receiptError("Rincian PO belum selesai dimuat. Tunggu sebentar lalu coba lagi.");
  const errors = poId ? validatePurchaseReceipt(reference, goodsLines) : validateReceipt(reference, goodsLines);
  if (errors.length) return receiptError(errors.join(" "));
  receiptError("");
  const token = api.session()?.token;
  const stale = () => api.session()?.token !== token || currentId() !== "penerimaan-barang";
  const count = poId ? receivedLines(goodsLines).length : goodsLines.length;
  const source = poId ? ` dari ${receivePo.number}` : "";
  const btn = $("#receipt-submit");
  receiptSaving = true;
  btn.disabled = true;
  try {
    const rc = poId
      ? await api.receivePurchase(poId, purchaseReceiptPayload(reference, goodsLines))
      : await api.createReceipt(receiptPayload(reference, goodsLines));
    if (stale()) return;
    goodsLines = [];
    receiptFound = [];
    receivePo = null;
    renderReceiptResults();
    renderGoodsLines();
    $("#receipt-done-msg").textContent =
      `Penerimaan ${rc.number}${source} tersimpan: ${count} barang senilai ${formatRupiah(rc.total)}. Stok bertambah dan harga beli produk diperbarui.`;
    $("#receipt-done").classList.remove("hidden");
    $("#receipt-panel").classList.add("hidden");
  } catch (ex) {
    if (ex.status === 401 || stale()) return;
    // Galat jaringan: penerimaan bisa saja sudah tercatat, jadi jangan diulang sebelum stok diperiksa.
    const hint = ex instanceof ApiError ? "" : " Penerimaan mungkin sudah tercatat; periksa stok sebelum mengulang.";
    receiptError(stockError(ex) + hint);
  } finally {
    receiptSaving = false;
    btn.disabled = false;
  }
}

// -- Stok opname --

let opnameItems = [];
let opnameTotal = 0;
let opnameOffset = 0;
let opnameText = "";
let opnameSeq = 0;
let opnameSaving = false;
let opnameCounts = new Map(); // product_id -> { name, system, physical }; bertahan antarhalaman sampai disimpan
const opnameMsg = (text, cls) => showText($("#opname-msg"), text, cls);

function showDifference(td, system, physical) {
  const blank = physical.trim() === "";
  const d = blank ? null : opnameDifference(system, physical);
  td.textContent = blank ? "" : d === null ? "tidak sah" : signed(d);
  td.className = d > 0 ? "text-green-700 font-bold" : d < 0 ? "text-red-600 font-bold" : "";
}

function renderOpnameCount() {
  const n = [...opnameCounts.values()].filter((c) => c.physical.trim() !== "").length;
  $("#opname-count").textContent = n ? `${n} barang sudah diisi (maksimal ${MAX_LINES} per sesi).` : "";
}

function renderOpname() {
  const body = $("#opname-body");
  body.replaceChildren();
  for (const it of opnameItems) {
    tableRow(body, (cell) => {
      cell(`${it.name} (${it.sku})`);
      cell(formatNumber(it.quantity));
      const input = el("input", "inp !w-24");
      input.inputMode = "numeric";
      input.autocomplete = "off";
      input.dataset.countId = String(it.product_id);
      input.setAttribute("aria-label", `Fisik ${it.name}`);
      const kept = opnameCounts.get(it.product_id);
      input.value = kept ? kept.physical : "";
      cell("").append(input);
      const diff = cell("");
      diff.dataset.diff = "";
      showDifference(diff, it.quantity, input.value);
    });
  }
  if (!opnameItems.length) emptyRow(body, 4, "Produk tidak ditemukan.");
  $("#opname-range").textContent = opnameItems.length
    ? `${opnameOffset + 1}–${opnameOffset + opnameItems.length} dari ${opnameTotal} produk`
    : "";
  $("#opname-prev").disabled = opnameOffset === 0;
  $("#opname-next").disabled = opnameOffset + opnameItems.length >= opnameTotal;
  renderOpnameCount();
}

async function loadOpname() {
  const seq = ++opnameSeq;
  const token = api.session()?.token;
  const branchId = myBranchId();
  if (!branchId) {
    opnameItems = [];
    opnameTotal = 0;
    renderOpname();
    return opnameMsg(NO_BRANCH, "text-red-600");
  }
  try {
    const r = await api.listStock(branchId, { q: opnameText, limit: STOCK_PAGE_SIZE, offset: opnameOffset });
    if (seq !== opnameSeq || api.session()?.token !== token || currentId() !== "stok-opname") return;
    const lastOffset = lastStockOffset(r.total);
    if (!r.items.length && lastOffset < opnameOffset) {
      opnameOffset = lastOffset;
      return loadOpname();
    }
    opnameItems = r.items;
    opnameTotal = r.total;
    renderOpname();
  } catch (ex) {
    if (seq === opnameSeq && ex.status !== 401) opnameMsg(stockError(ex), "text-red-600");
  }
}

function openOpname() {
  opnameOffset = opnameTotal = 0;
  opnameText = "";
  opnameItems = [];
  opnameCounts = new Map();
  $("#opname-q").value = "";
  $("#opname-done").classList.add("hidden");
  opnameMsg("");
  renderOpname();
  $("#opname-next").disabled = true; // belum dimuat
  loadOpname();
}

function searchOpname(e) {
  e.preventDefault();
  opnameText = $("#opname-q").value.trim();
  opnameOffset = 0;
  opnameMsg("");
  loadOpname();
}

function pageOpname(step) {
  opnameOffset = Math.max(0, opnameOffset + step * STOCK_PAGE_SIZE);
  opnameMsg("");
  loadOpname();
}

function showOpnameResult(items) {
  const body = $("#opname-done-body");
  body.replaceChildren();
  let differing = 0;
  for (const it of items) {
    if (it.difference !== 0) differing++;
    tableRow(body, (cell) => {
      cell(`${it.name} (${it.sku})`);
      cell(formatNumber(it.system_quantity));
      cell(formatNumber(it.physical_quantity));
      showDifference(cell(""), it.system_quantity, String(it.physical_quantity));
    });
  }
  $("#opname-done-msg").textContent = `Opname tersimpan untuk ${items.length} barang; ${differing} berselisih. Stok sistem sudah diganti jumlah fisik.`;
  $("#opname-done").classList.remove("hidden");
}

async function submitOpname(e) {
  e.preventDefault();
  if (opnameSaving) return;
  const errors = validateOpname(opnameCounts);
  if (errors.length) return opnameMsg(errors.join(" "), "text-red-600");
  opnameMsg("");
  const token = api.session()?.token;
  const stale = () => api.session()?.token !== token || currentId() !== "stok-opname";
  const btn = $("#opname-submit");
  opnameSaving = true;
  btn.disabled = true;
  try {
    const r = await api.createOpname(opnamePayload(opnameCounts));
    if (stale()) return;
    opnameCounts = new Map();
    showOpnameResult(r.items ?? []);
    renderOpname();
    loadOpname(); // stok sistem sudah berubah
    window.scrollTo(0, 0);
  } catch (ex) {
    if (ex.status === 401 || stale()) return;
    // Galat jaringan: opname bisa saja sudah tercatat, jadi jangan diulang sebelum stok diperiksa.
    const hint = ex instanceof ApiError ? "" : " Opname mungkin sudah tercatat; muat ulang layar ini dan periksa stok sebelum mengulang.";
    opnameMsg(stockError(ex) + hint, "text-red-600");
  } finally {
    opnameSaving = false;
    btn.disabled = false;
  }
}

// ---- Transfer stok antar cabang (layar 13) ----

let transferLines = []; // [{ productId, sku, name, available, quantity }] (quantity string dari formulir)
let transferFound = []; // hasil pencarian stok cabang pengirim yang belum dipilih
let transferSeq = 0;
let transferSaving = false;
const transferError = (text) => showText($("#transfer-error"), text, "text-red-600");
const transferSearchMsg = (text, cls) => showText($("#transfer-search-msg"), text, cls);

// Daftar cabang dari server untuk Kepala Toko hanya memuat cabangnya sendiri, jadi tujuan bisa kosong;
// pada kasus itu cabang tujuan diisi lewat ID (server tetap menolak cabang yang tidak ada atau nonaktif).
const transferTarget = () => ($("#ke").classList.contains("hidden") ? $("#ke-id").value : $("#ke").value);

function renderTransferTotal() {
  $("#transfer-total").textContent = formatNumber(transferTotalQuantity(transferLines));
}

function renderTransferLines() {
  const body = $("#transfer-body");
  body.replaceChildren();
  for (const l of transferLines) {
    tableRow(body, (cell) => {
      cell(`${l.name} (${l.sku})`);
      cell(formatNumber(l.available));
      const input = el("input", "inp !w-24");
      input.value = l.quantity;
      input.inputMode = "numeric";
      input.autocomplete = "off";
      input.dataset.transferLine = String(l.productId);
      input.setAttribute("aria-label", `Jumlah transfer ${l.name}`);
      cell("").append(input);
      cell("").append(rowAction("transferAction", "Hapus", "remove", l.productId, "btn-danger"));
    });
  }
  if (!transferLines.length) emptyRow(body, 4, "Belum ada barang. Cari atau scan barang di atas.");
  renderTransferTotal();
}

function renderTransferResults() {
  const list = $("#transfer-results");
  list.replaceChildren();
  for (const it of transferFound) {
    const li = el("li", "py-2 flex items-center justify-between gap-2");
    li.append(el("span", "", `${it.name} (${it.sku}) · stok ${formatNumber(it.quantity)}`));
    if (it.quantity > 0) li.append(rowAction("transferAction", "Tambah", "add", it.product_id));
    list.append(li);
  }
  list.classList.toggle("hidden", !transferFound.length);
}

function addTransferItem(item) {
  transferLines = addTransferLine(transferLines, item);
  transferFound = [];
  transferError("");
  renderTransferResults();
  renderTransferLines();
  $(`[data-transfer-line="${item.product_id}"]`)?.focus();
}

async function loadTransferBranches() {
  const token = api.session()?.token;
  const stale = () => api.session()?.token !== token || currentId() !== "transfer-stok";
  const fromId = myBranchId();
  const hint = $("#transfer-branch-hint");
  try {
    const all = await api.listBranches();
    if (stale()) return;
    const own = all.find((b) => b.id === fromId);
    $("#dari").value = own ? `${own.name} (${own.code})` : "Cabang Anda";
    const dest = destinationBranches(all, fromId);
    $("#ke").replaceChildren(new Option("— Pilih cabang tujuan —", ""), ...dest.map((b) => new Option(`${b.name} (${b.code})`, String(b.id))));
    $("#ke").classList.toggle("hidden", !dest.length);
    $("#ke-id").classList.toggle("hidden", dest.length > 0);
    showText(hint, dest.length ? "" : "Daftar cabang tujuan belum tersedia untuk akun Anda. Isi ID cabang tujuan (tanyakan ke Owner).");
  } catch (ex) {
    if (stale() || ex.status === 401) return;
    $("#dari").value = "Cabang Anda";
    $("#ke").classList.add("hidden");
    $("#ke-id").classList.remove("hidden");
    showText(hint, `Daftar cabang gagal dimuat. ${errorMessage(ex)} Isi ID cabang tujuan bila Anda sudah mengetahuinya.`, "text-red-600");
  }
}

function openTransfer() {
  transferLines = [];
  transferFound = [];
  transferSeq++;
  $("#transfer-form").reset();
  $("#transfer-q").value = "";
  transferError("");
  transferSearchMsg("");
  $("#transfer-done").classList.add("hidden");
  $("#transfer-panel").classList.remove("hidden");
  $("#dari").value = "";
  $("#ke").replaceChildren();
  $("#ke").classList.remove("hidden");
  $("#ke-id").classList.add("hidden");
  showText($("#transfer-branch-hint"), "");
  renderTransferResults();
  renderTransferLines();
  if (!myBranchId()) return transferError(NO_BRANCH);
  loadTransferBranches();
  $("#transfer-q").focus();
}

async function searchTransferItems(e) {
  e.preventDefault();
  const q = $("#transfer-q").value.trim();
  transferSearchMsg("");
  if (!q || !myBranchId()) return;
  const seq = ++transferSeq;
  const token = api.session()?.token;
  try {
    const r = await api.listStock(myBranchId(), { q, limit: 10 });
    if (seq !== transferSeq || api.session()?.token !== token || currentId() !== "transfer-stok") return;
    // Hasil scan (barcode/SKU persis) langsung masuk ke daftar transfer bila ada stoknya.
    const exact = r.items.filter((it) => it.barcode === q || it.sku === q.toUpperCase());
    if (exact.length === 1 && exact[0].quantity > 0) {
      $("#transfer-q").value = "";
      return addTransferItem(exact[0]);
    }
    transferFound = r.items;
    renderTransferResults();
    if (!r.items.length) transferSearchMsg("Barang tidak ditemukan di stok cabang Anda.", "text-red-600");
  } catch (ex) {
    if (seq === transferSeq && ex.status !== 401) transferSearchMsg(stockError(ex), "text-red-600");
  }
}

function transferAction(btn) {
  const id = Number(btn.dataset.rowId);
  if (btn.dataset.transferAction === "remove") {
    transferLines = removeTransferLine(transferLines, id);
    return renderTransferLines();
  }
  const item = transferFound.find((it) => it.product_id === id);
  if (item) addTransferItem(item);
}

async function submitTransfer(e) {
  e.preventDefault();
  if (transferSaving) return;
  const to = transferTarget();
  const errors = validateTransfer(to, myBranchId(), transferLines);
  if (errors.length) return transferError(errors.join(" "));
  transferError("");
  const token = api.session()?.token;
  const stale = () => api.session()?.token !== token || currentId() !== "transfer-stok";
  const count = transferLines.length;
  const units = transferTotalQuantity(transferLines);
  const btn = $("#transfer-submit");
  transferSaving = true;
  btn.disabled = true;
  try {
    const t = await api.createTransfer(transferPayload(to, transferLines));
    if (stale()) return;
    transferLines = [];
    transferFound = [];
    renderTransferResults();
    renderTransferLines();
    $("#transfer-done-msg").textContent =
      `Transfer ${t.number} tersimpan: ${count} barang (${formatNumber(units)} unit). Stok cabang Anda sudah berkurang dan stok cabang tujuan bertambah.`;
    $("#transfer-done").classList.remove("hidden");
    $("#transfer-panel").classList.add("hidden");
  } catch (ex) {
    if (ex.status === 401 || stale()) return;
    // Galat jaringan: transfer bisa saja sudah tercatat, jadi jangan diulang sebelum stok diperiksa.
    const hint = ex instanceof ApiError ? "" : " Transfer mungkin sudah tercatat; periksa stok sebelum mengulang.";
    transferError(stockError(ex) + hint);
  } finally {
    transferSaving = false;
    btn.disabled = false;
  }
}

// ---- Supplier, Pembelian (PO), dan Buat PO (layar 14-16) ----

const isOwner = () => getRole() === "owner";
const rangeText = (offset, count, total, noun) => (count ? `${offset + 1}–${offset + count} dari ${total} ${noun}` : "");

// Mengisi pilihan cabang aktif (Owner). Mengembalikan false bila gagal atau layar sudah berganti.
async function fillBranchSelect(select, screen, withAll, onError) {
  const token = api.session()?.token;
  try {
    const list = (await api.listBranches()).filter((b) => b.active);
    if (api.session()?.token !== token || currentId() !== screen) return false;
    select.replaceChildren(
      ...(withAll ? [new Option("Semua cabang", "")] : []),
      ...list.map((b) => new Option(`${b.name} (${b.code})`, String(b.id))),
    );
    return true;
  } catch (ex) {
    if (ex.status !== 401) onError(`Daftar cabang gagal dimuat. ${errorMessage(ex)}`);
    return false;
  }
}

// -- Supplier --

let supplierItems = [];
let supplierTotal = 0;
let supplierOffset = 0;
let supplierText = "";
let supplierSeq = 0;
let supplierSaving = false;
let editingSupplier = null; // supplier yang diubah; null = tambah baru
const supplierMsg = (text, cls) => showText($("#supplier-msg"), text, cls);
const supplierFormError = (text) => showText($("#supplier-form-error"), text, "text-red-600");

function renderSuppliers() {
  const body = $("#supplier-body");
  body.replaceChildren();
  for (const s of supplierItems) {
    tableRow(body, (cell) => {
      cell(s.name);
      cell(s.phone || "—");
      cell(s.address || "—");
      cell("").append(statusBadge(s.active));
      const actions = cell("");
      actions.className = "space-x-1";
      actions.append(
        rowAction("supplierAction", "Ubah", "edit", s.id),
        s.active
          ? rowAction("supplierAction", "Nonaktifkan", "deactivate", s.id, "btn-danger")
          : rowAction("supplierAction", "Aktifkan", "activate", s.id),
      );
    });
  }
  if (!supplierItems.length) emptyRow(body, 5, "Supplier tidak ditemukan.");
  $("#supplier-range").textContent = rangeText(supplierOffset, supplierItems.length, supplierTotal, "supplier");
  $("#supplier-prev").disabled = supplierOffset === 0;
  $("#supplier-next").disabled = supplierOffset + supplierItems.length >= supplierTotal;
}

async function loadSuppliers() {
  const seq = ++supplierSeq;
  const token = api.session()?.token;
  try {
    const r = await api.listSuppliers(supplierQuery({ q: supplierText, offset: supplierOffset }));
    if (seq !== supplierSeq || api.session()?.token !== token || currentId() !== "supplier") return;
    const last = lastPageStart(r.total, SUPPLIER_PAGE_SIZE);
    if (!r.items.length && last < supplierOffset) {
      supplierOffset = last; // halaman yang diminta sudah kosong: mundur ke halaman terakhir yang ada
      return loadSuppliers();
    }
    supplierItems = r.items;
    supplierTotal = r.total;
    renderSuppliers();
  } catch (ex) {
    if (seq === supplierSeq && ex.status !== 401) supplierMsg(stockError(ex), "text-red-600");
  }
}

function closeSupplierForm() {
  editingSupplier = null;
  $("#supplier-form").classList.add("hidden");
}

function openSupplierForm(supplier) {
  const f = $("#supplier-form");
  editingSupplier = supplier;
  f.reset();
  supplierFormError("");
  $("#supplier-form-title").textContent = supplier ? `Ubah supplier: ${supplier.name}` : "Tambah supplier";
  f.name.value = supplier?.name ?? "";
  f.phone.value = supplier?.phone ?? "";
  f.address.value = supplier?.address ?? "";
  f.classList.remove("hidden");
  f.name.focus();
}

function openSuppliers() {
  supplierItems = [];
  supplierTotal = supplierOffset = 0;
  supplierText = "";
  $("#supplier-q").value = "";
  closeSupplierForm();
  supplierMsg("");
  renderSuppliers();
  $("#supplier-next").disabled = true; // belum dimuat
  loadSuppliers();
}

function searchSuppliers(e) {
  e.preventDefault();
  supplierText = $("#supplier-q").value.trim();
  supplierOffset = 0;
  supplierMsg("");
  loadSuppliers();
}

function pageSuppliers(step) {
  supplierOffset = Math.max(0, supplierOffset + step * SUPPLIER_PAGE_SIZE);
  supplierMsg("");
  loadSuppliers();
}

async function saveSupplier(e) {
  e.preventDefault();
  if (supplierSaving) return;
  const f = e.target;
  const v = { name: f.name.value, phone: f.phone.value, address: f.address.value };
  const errors = validateSupplier(v);
  if (errors.length) return supplierFormError(errors.join(" "));
  const target = editingSupplier;
  const patch = target ? supplierPatch(target, v) : null;
  if (target && !Object.keys(patch).length) return supplierFormError("Tidak ada perubahan untuk disimpan.");
  supplierFormError("");
  const btn = $("#supplier-save");
  supplierSaving = true;
  btn.disabled = true;
  try {
    if (target) await api.updateSupplier(target.id, patch);
    else await api.createSupplier(newSupplierPayload(v));
    if (currentId() !== "supplier") return;
    closeSupplierForm();
    supplierMsg(`Supplier ${v.name.trim()} ${target ? "diperbarui" : "ditambahkan"}.`, "text-green-700");
    if (!target) {
      // Supplier baru harus terlihat: kosongkan pencarian dan kembali ke halaman pertama.
      supplierText = "";
      supplierOffset = 0;
      $("#supplier-q").value = "";
    }
    loadSuppliers();
  } catch (ex) {
    if (ex.status === 401 || currentId() !== "supplier") return;
    // Galat jaringan: supplier bisa saja sudah tersimpan, jadi jangan diulang sebelum daftar diperiksa.
    const hint = ex instanceof ApiError || target ? "" : " Supplier mungkin sudah tersimpan; periksa daftar sebelum mengulang.";
    supplierFormError(stockError(ex) + hint);
  } finally {
    supplierSaving = false;
    btn.disabled = false;
  }
}

async function supplierAction(btn) {
  const supplier = supplierItems.find((s) => s.id === Number(btn.dataset.rowId));
  if (!supplier) return;
  const action = btn.dataset.supplierAction;
  if (action === "edit") return openSupplierForm(supplier);
  supplierMsg("");
  if (action === "deactivate" && !confirm(`Nonaktifkan ${supplier.name}? Supplier ini tidak bisa dipilih di PO baru.`)) return;
  btn.disabled = true;
  try {
    await api.updateSupplier(supplier.id, { active: action === "activate" });
    if (currentId() !== "supplier") return;
    supplierMsg(`${supplier.name} ${action === "activate" ? "diaktifkan" : "dinonaktifkan"}.`, "text-green-700");
    loadSuppliers();
  } catch (ex) {
    if (ex.status !== 401) supplierMsg(stockError(ex), "text-red-600");
  } finally {
    btn.disabled = false;
  }
}

// -- Daftar PO --

let poItems = [];
let poTotal = 0;
let poOffset = 0;
let poListSeq = 0;
const poMsg = (text, cls) => showText($("#po-msg"), text, cls);
// Kepala Toko selalu cabangnya (server yang membatasi); Owner boleh menyaring cabang, kosong = semua.
const poBranchFilter = () => (isOwner() ? Number($("#po-branch-filter").value) || 0 : 0);

function renderPurchases() {
  const body = $("#po-body");
  body.replaceChildren();
  for (const po of poItems) {
    tableRow(body, (cell) => {
      cell(po.number);
      cell(po.supplier_name);
      cell(formatDateTime(po.created_at));
      cell(formatRupiah(po.total));
      cell("").append(el("span", `badge ${purchaseStatusClass(po.status)}`.trim(), purchaseStatusLabel(po.status)));
      const actions = cell("");
      actions.className = "space-x-1";
      actions.append(rowAction("poAction", "Rincian", "detail", po.id));
      if (canReceivePurchase(po, getRole(), myBranchId())) actions.append(rowAction("poAction", "Terima barang", "receive", po.id));
      if (canSendPurchase(po)) actions.append(rowAction("poAction", "Kirim", "send", po.id));
      if (canCancelPurchase(po)) actions.append(rowAction("poAction", "Batalkan", "cancel", po.id, "btn-danger"));
    });
  }
  if (!poItems.length) emptyRow(body, 6, "Belum ada PO.");
  $("#po-range").textContent = rangeText(poOffset, poItems.length, poTotal, "PO");
  $("#po-prev").disabled = poOffset === 0;
  $("#po-next").disabled = poOffset + poItems.length >= poTotal;
}

async function loadPurchases() {
  const seq = ++poListSeq;
  const token = api.session()?.token;
  try {
    const r = await api.listPurchases(purchaseQuery({ status: $("#po-status").value, branchId: poBranchFilter(), offset: poOffset }));
    if (seq !== poListSeq || api.session()?.token !== token || currentId() !== "pembelian") return;
    const last = lastPageStart(r.total, PURCHASE_PAGE_SIZE);
    if (!r.items.length && last < poOffset) {
      poOffset = last;
      return loadPurchases();
    }
    poItems = r.items;
    poTotal = r.total;
    renderPurchases();
  } catch (ex) {
    if (seq === poListSeq && ex.status !== 401) poMsg(stockError(ex), "text-red-600");
  }
}

async function openPurchases() {
  poItems = [];
  poTotal = poOffset = 0;
  $("#po-status").value = "";
  $("#po-detail").classList.add("hidden");
  poMsg("");
  renderPurchases();
  $("#po-next").disabled = true; // belum dimuat
  if (isOwner() && !(await fillBranchSelect($("#po-branch-filter"), "pembelian", true, (t) => poMsg(t, "text-red-600")))) return;
  if (currentId() === "pembelian") loadPurchases();
}

function pagePurchases(step) {
  poOffset = Math.max(0, poOffset + step * PURCHASE_PAGE_SIZE);
  poMsg("");
  loadPurchases();
}

async function showPurchaseDetail(po) {
  const token = api.session()?.token;
  const full = await api.getPurchase(po.id);
  if (api.session()?.token !== token || currentId() !== "pembelian") return;
  $("#po-detail-title").textContent = `${full.number} · ${full.supplier_name}`;
  const body = $("#po-detail-body");
  body.replaceChildren();
  for (const it of full.items ?? []) {
    tableRow(body, (cell) => {
      cell(`${it.name} (${it.sku})`);
      cell(formatNumber(it.quantity));
      cell(formatNumber(it.received));
      cell(formatRupiah(it.unit_cost));
      cell(formatRupiah(it.line_total));
    });
  }
  if (!full.items?.length) emptyRow(body, 5, "PO ini tidak punya barang.");
  $("#po-detail").classList.remove("hidden");
}

async function purchaseAction(btn) {
  const po = poItems.find((p) => p.id === Number(btn.dataset.rowId));
  if (!po) return;
  const action = btn.dataset.poAction;
  if (action === "receive") {
    pendingReceivePo = po.id;
    return go("penerimaan-barang");
  }
  poMsg("");
  if (action === "cancel" && !confirm(`Batalkan ${po.number}? PO yang dibatalkan tidak bisa dipakai lagi.`)) return;
  btn.disabled = true;
  try {
    if (action === "detail") return await showPurchaseDetail(po);
    if (action === "send") {
      await api.sendPurchase(po.id);
      poMsg(`${po.number} berstatus dipesan.`, "text-green-700");
    } else if (action === "cancel") {
      await api.cancelPurchase(po.id);
      poMsg(`${po.number} dibatalkan.`, "text-green-700");
    }
    if (currentId() === "pembelian") loadPurchases();
  } catch (ex) {
    if (ex.status !== 401) poMsg(stockError(ex), "text-red-600");
  } finally {
    btn.disabled = false;
  }
}

// -- Buat PO --

let poLines = []; // [{ productId, sku, name, quantity, unitCost }] (string dari formulir)
let poFound = []; // hasil pencarian produk yang belum dipilih
let poFormSeq = 0; // pemuatan supplier
let poSearchSeq = 0; // pencarian barang
let poSaving = false;
const poError = (text) => showText($("#po-error"), text, "text-red-600");
const poSearchMsg = (text, cls) => showText($("#po-search-msg"), text, cls);

function renderPoTotal() {
  $("#po-total").textContent = formatRupiah(purchaseLinesTotal(poLines));
}

function renderPoLines() {
  const body = $("#po-lines");
  body.replaceChildren();
  for (const l of poLines) {
    tableRow(body, (cell) => {
      cell(`${l.name} (${l.sku})`);
      cell("").append(lineInput(l, "quantity", "Jumlah pesan", "!w-24", "po"));
      cell("").append(lineInput(l, "unitCost", "Harga beli", "!w-32", "po"));
      cell(lineSubtotalText(l)).dataset.poSubtotal = String(l.productId);
      cell("").append(rowAction("poLineAction", "Hapus", "remove", l.productId, "btn-danger"));
    });
  }
  if (!poLines.length) emptyRow(body, 5, "Belum ada barang. Cari atau scan barang di atas.");
  renderPoTotal();
}

function renderPoResults() {
  const list = $("#po-results");
  list.replaceChildren();
  for (const p of poFound) {
    const li = el("li", "py-2 flex items-center justify-between gap-2");
    li.append(el("span", "", `${p.name} (${p.sku})`), rowAction("poLineAction", "Tambah", "add", p.id));
    list.append(li);
  }
  list.classList.toggle("hidden", !poFound.length);
}

function addPoProduct(product) {
  poLines = addReceiptLine(poLines, product);
  poFound = [];
  poError("");
  renderPoResults();
  renderPoLines();
  $(`[data-po-id="${product.id}"][data-po-field="quantity"]`)?.focus();
}

async function loadPoSuppliers(seq) {
  const token = api.session()?.token;
  const select = $("#po-supplier");
  try {
    const r = await api.listSuppliers({ limit: 200 });
    if (seq !== poFormSeq || api.session()?.token !== token || currentId() !== "buat-po") return;
    const list = activeSuppliers(r.items);
    select.replaceChildren(new Option(list.length ? "— Pilih supplier —" : "Belum ada supplier aktif", ""), ...list.map((s) => new Option(s.name, String(s.id))));
    if (r.total > r.items.length) poError(`Hanya ${r.items.length} dari ${r.total} supplier yang dimuat; nonaktifkan supplier yang tidak dipakai.`);
  } catch (ex) {
    if (seq === poFormSeq && ex.status !== 401) poError(`Daftar supplier gagal dimuat. ${stockError(ex)}`);
  }
}

function openPurchaseForm() {
  poLines = [];
  poFound = [];
  const seq = ++poFormSeq;
  poSearchSeq++;
  $("#po-q").value = "";
  poError("");
  poSearchMsg("");
  $("#po-supplier").replaceChildren(new Option("— Pilih supplier —", ""));
  $("#po-done").classList.add("hidden");
  $("#po-panel").classList.remove("hidden");
  renderPoResults();
  renderPoLines();
  if (!isOwner() && !myBranchId()) return poError("Akun Anda belum terikat ke cabang, jadi PO belum bisa dibuat.");
  loadPoSuppliers(seq);
  if (isOwner()) fillBranchSelect($("#po-branch"), "buat-po", false, poError);
  $("#po-q").focus();
}

async function searchPoProducts(e) {
  e.preventDefault();
  const q = $("#po-q").value.trim();
  poSearchMsg("");
  if (!q) return;
  const seq = ++poSearchSeq;
  const token = api.session()?.token;
  try {
    const r = await api.listProducts({ q, limit: 10 });
    if (seq !== poSearchSeq || api.session()?.token !== token || currentId() !== "buat-po") return;
    // Hasil scan (barcode/SKU persis) langsung masuk ke daftar PO.
    const exact = r.items.filter((p) => p.barcode === q || p.sku === q.toUpperCase());
    if (exact.length === 1) {
      $("#po-q").value = "";
      return addPoProduct(exact[0]);
    }
    poFound = r.items;
    renderPoResults();
    if (!r.items.length) poSearchMsg("Barang tidak ditemukan.", "text-red-600");
  } catch (ex) {
    if (seq === poSearchSeq && ex.status !== 401) poSearchMsg(stockError(ex), "text-red-600");
  }
}

function poLineAction(btn) {
  const id = Number(btn.dataset.rowId);
  if (btn.dataset.poLineAction === "remove") {
    poLines = poLines.filter((l) => l.productId !== id);
    return renderPoLines();
  }
  const product = poFound.find((p) => p.id === id);
  if (product) addPoProduct(product);
}

async function submitPurchase(send) {
  if (poSaving) return;
  const ctx = { supplierId: $("#po-supplier").value, branchId: $("#po-branch").value, needsBranch: isOwner(), send };
  const errors = validatePurchase(ctx, poLines);
  if (errors.length) return poError(errors.join(" "));
  poError("");
  const token = api.session()?.token;
  const stale = () => api.session()?.token !== token || currentId() !== "buat-po";
  const count = poLines.length;
  const buttons = [$("#po-draft"), $("#po-send")];
  poSaving = true;
  buttons.forEach((b) => (b.disabled = true));
  try {
    const po = await api.createPurchase(purchasePayload(ctx, poLines));
    if (stale()) return;
    poLines = [];
    poFound = [];
    renderPoResults();
    renderPoLines();
    $("#po-done-msg").textContent =
      `PO ${po.number} tersimpan (${purchaseStatusLabel(po.status).toLowerCase()}): ${count} barang senilai ${formatRupiah(po.total)}.`;
    $("#po-done").classList.remove("hidden");
    $("#po-panel").classList.add("hidden");
  } catch (ex) {
    if (ex.status === 401 || stale()) return;
    // Galat jaringan: PO bisa saja sudah tercatat, jadi jangan diulang sebelum daftar PO diperiksa.
    const hint = ex instanceof ApiError ? "" : " PO mungkin sudah tersimpan; periksa daftar PO sebelum mengulang.";
    poError(stockError(ex) + hint);
  } finally {
    poSaving = false;
    buttons.forEach((b) => (b.disabled = false));
  }
}

// Isian jumlah/harga diperbarui di tempat (tanpa render ulang) agar fokus ketikan tidak hilang.
document.addEventListener("input", (e) => {
  const poField = e.target.closest?.("[data-po-field]");
  if (poField) {
    const id = Number(poField.dataset.poId);
    poLines = updateReceiptLine(poLines, id, { [poField.dataset.poField]: poField.value });
    const l = poLines.find((x) => x.productId === id);
    const cell = $(`[data-po-subtotal="${id}"]`);
    if (l && cell) cell.textContent = lineSubtotalText(l);
    return renderPoTotal();
  }
  const tline = e.target.closest?.("[data-transfer-line]");
  if (tline) {
    transferLines = updateTransferLine(transferLines, Number(tline.dataset.transferLine), { quantity: tline.value });
    return renderTransferTotal();
  }
  const line = e.target.closest?.("[data-line-field]");
  if (line) {
    const id = Number(line.dataset.lineId);
    goodsLines = updateReceiptLine(goodsLines, id, { [line.dataset.lineField]: line.value });
    const l = goodsLines.find((x) => x.productId === id);
    const cell = $(`[data-subtotal="${id}"]`);
    if (l && cell) cell.textContent = lineSubtotalText(l);
    return renderReceiptTotal();
  }
  const count = e.target.closest?.("[data-count-id]");
  if (count) {
    const id = Number(count.dataset.countId);
    const item = opnameItems.find((i) => i.product_id === id);
    if (!item) return;
    if (count.value.trim() === "") opnameCounts.delete(id);
    else opnameCounts.set(id, { name: item.name, system: item.quantity, physical: count.value });
    showDifference(count.closest("tr").querySelector("[data-diff]"), item.quantity, count.value);
    renderOpnameCount();
  }
});

// ---- Promo & Diskon (layar 20) ----

let promoItems = [];
let promoTotal = 0;
let promoOffset = 0;
let promoSeq = 0;
let promoSaving = false;
let editingPromo = null; // promo yang diubah; null = promo baru
let promoBranches = new Map(); // id cabang -> nama
const promoProductNames = new Map(); // id produk -> nama (diambil saat daftar dimuat)
const promoMsg = (text, cls) => showText($("#promo-msg"), text, cls);
const promoFormError = (text) => showText($("#promo-form-error"), text, "text-red-600");

const promoScope = (p) => {
  const branch = p.branch_id ? (promoBranches.get(p.branch_id) ?? `Cabang #${p.branch_id}`) : "Semua cabang";
  const product = p.product_id ? (promoProductNames.get(p.product_id) ?? `Produk #${p.product_id}`) : "Semua produk";
  return `${branch} · ${product}`;
};

function renderPromos() {
  const body = $("#promo-body");
  body.replaceChildren();
  for (const p of promoItems) {
    tableRow(body, (cell) => {
      const status = promoStatus(p);
      cell(p.name);
      cell(promoValueLabel(p));
      cell(promoScope(p));
      cell(promoPeriodLabel(p));
      cell("").append(el("span", `badge ${status.cls}`.trim(), status.label));
      const actions = cell("");
      actions.className = "space-x-1";
      actions.append(
        rowAction("promoAction", "Ubah", "edit", p.id),
        p.active
          ? rowAction("promoAction", "Nonaktifkan", "deactivate", p.id, "btn-danger")
          : rowAction("promoAction", "Aktifkan", "activate", p.id),
      );
    });
  }
  if (!promoItems.length) emptyRow(body, 6, "Belum ada promo.");
  $("#promo-range").textContent = rangeText(promoOffset, promoItems.length, promoTotal, "promo");
  $("#promo-prev").disabled = promoOffset === 0;
  $("#promo-next").disabled = promoOffset + promoItems.length >= promoTotal;
}

// Nama produk untuk kolom Cakupan; yang gagal diambil tetap tampil sebagai "Produk #id".
async function loadPromoProductNames(items, seq) {
  const token = api.session()?.token;
  const missing = [...new Set(items.map((p) => p.product_id).filter((id) => id && !promoProductNames.has(id)))];
  if (!missing.length) return;
  await Promise.all(
    missing.map(async (id) => {
      try {
        promoProductNames.set(id, (await api.getProduct(id)).name);
      } catch {
        // tanpa nama: kolom Cakupan memakai nomor produk
      }
    }),
  );
  if (seq === promoSeq && api.session()?.token === token && currentId() === "promo") renderPromos();
}

async function loadPromoBranches() {
  const token = api.session()?.token;
  try {
    const list = await api.listBranches();
    if (api.session()?.token !== token || currentId() !== "promo") return;
    promoBranches = new Map(list.map((b) => [b.id, `${b.name} (${b.code})`]));
    const select = $("#promo-cabang");
    select.replaceChildren(
      new Option("Semua cabang", ""),
      ...list.filter((b) => b.active).map((b) => new Option(`${b.name} (${b.code})`, String(b.id))),
    );
    select.value = editingPromo?.branch_id ? String(editingPromo.branch_id) : "";
    renderPromos();
  } catch (ex) {
    if (ex.status !== 401) promoMsg(`Daftar cabang gagal dimuat. ${stockError(ex)}`, "text-red-600");
  }
}

async function loadPromos() {
  const seq = ++promoSeq;
  const token = api.session()?.token;
  try {
    const r = await api.listPromos(promoQuery({ offset: promoOffset }));
    if (seq !== promoSeq || api.session()?.token !== token || currentId() !== "promo") return;
    const last = lastPageStart(r.total, PROMO_PAGE_SIZE);
    if (!r.items.length && last < promoOffset) {
      promoOffset = last; // halaman yang diminta sudah kosong: mundur ke halaman terakhir yang ada
      return loadPromos();
    }
    promoItems = r.items;
    promoTotal = r.total;
    renderPromos();
    loadPromoProductNames(r.items, seq);
  } catch (ex) {
    if (seq === promoSeq && ex.status !== 401) promoMsg(stockError(ex), "text-red-600");
  }
}

function closePromoForm() {
  editingPromo = null;
  $("#promo-form").classList.add("hidden");
}

function openPromoForm(promo) {
  const f = $("#promo-form");
  editingPromo = promo;
  f.reset();
  promoFormError("");
  $("#promo-form-title").textContent = promo ? `Ubah promo: ${promo.name}` : "Promo baru";
  f.name.value = promo?.name ?? "";
  f.type.value = promo?.type ?? "persen";
  f.value.value = promo ? String(promo.value) : "";
  f.start.value = promo?.start_date ?? "";
  f.end.value = promo?.end_date ?? "";
  // Cakupan hanya bisa ditentukan saat membuat promo.
  f.branch.disabled = f.product.disabled = Boolean(promo);
  f.branch.value = promo?.branch_id ? String(promo.branch_id) : "";
  f.product.value = promo?.product_id ? (promoProductNames.get(promo.product_id) ?? `#${promo.product_id}`) : "";
  f.classList.remove("hidden");
  f.name.focus();
}

function openPromos() {
  promoItems = [];
  promoTotal = promoOffset = 0;
  closePromoForm();
  promoMsg("");
  renderPromos();
  $("#promo-next").disabled = true; // belum dimuat
  loadPromoBranches();
  loadPromos();
}

function pagePromos(step) {
  promoOffset = Math.max(0, promoOffset + step * PROMO_PAGE_SIZE);
  promoMsg("");
  loadPromos();
}

async function savePromo(e) {
  e.preventDefault();
  if (promoSaving) return;
  const f = e.target;
  const v = { name: f.name.value, type: f.type.value, value: f.value.value, start: f.start.value, end: f.end.value };
  const errors = validatePromo(v);
  if (errors.length) return promoFormError(errors.join(" "));
  const target = editingPromo;
  const patch = target ? promoPatch(target, v) : null;
  if (target && !Object.keys(patch).length) return promoFormError("Tidak ada perubahan untuk disimpan.");
  const productText = target ? "" : f.product.value.trim();
  promoFormError("");
  const btn = $("#promo-save");
  promoSaving = true;
  btn.disabled = true;
  try {
    let payload = null;
    if (!target) {
      let productId = 0;
      if (productText) {
        const hit = matchPromoProduct((await api.listProducts({ q: productText, limit: 10 })).items, productText);
        if (!hit) return promoFormError("Produk dengan SKU atau barcode itu tidak ditemukan. Kosongkan untuk semua produk.");
        productId = hit.id;
        promoProductNames.set(hit.id, hit.name);
      }
      payload = newPromoPayload(v, { productId, branchId: Number(f.branch.value) || 0 });
    }
    if (target) await api.updatePromo(target.id, patch);
    else await api.createPromo(payload);
    if (currentId() !== "promo") return;
    closePromoForm();
    promoMsg(`Promo ${v.name.trim()} ${target ? "diperbarui" : "ditambahkan"}.`, "text-green-700");
    if (!target) promoOffset = 0; // promo baru tampil di halaman pertama (terbaru dulu)
    loadPromos();
  } catch (ex) {
    if (ex.status === 401 || currentId() !== "promo") return;
    // Galat jaringan: promo bisa saja sudah tersimpan, jadi jangan diulang sebelum daftar diperiksa.
    const hint = ex instanceof ApiError || target ? "" : " Promo mungkin sudah tersimpan; periksa daftar sebelum mengulang.";
    promoFormError(stockError(ex) + hint);
  } finally {
    promoSaving = false;
    btn.disabled = false;
  }
}

async function promoAction(btn) {
  const promo = promoItems.find((p) => p.id === Number(btn.dataset.rowId));
  if (!promo) return;
  const action = btn.dataset.promoAction;
  if (action === "edit") return openPromoForm(promo);
  promoMsg("");
  if (action === "deactivate" && !confirm(`Nonaktifkan ${promo.name}? Diskonnya berhenti berlaku di penjualan baru (${promoPeriodLabel(promo)}).`)) return;
  btn.disabled = true;
  try {
    await api.setPromoActive(promo.id, action === "activate");
    if (currentId() !== "promo") return;
    promoMsg(`${promo.name} ${action === "activate" ? "diaktifkan" : "dinonaktifkan"}.`, "text-green-700");
    loadPromos();
  } catch (ex) {
    if (ex.status !== 401) promoMsg(stockError(ex), "text-red-600");
  } finally {
    btn.disabled = false;
  }
}

// ---- Laporan Omzet, HPP & Laba Kotor (layar 21) ----

let reportSeq = 0;
let reportExporting = false;
const reportMsg = (text, cls) => showText($("#report-msg"), text, cls);
const reportError = (text) => showText($("#report-error"), text, "text-red-600");

// Nilai formulir yang sudah lolos validasi, atau null (galat ditampilkan).
function readReportForm() {
  const f = $("#report-form");
  const v = { from: f.from.value, to: f.to.value };
  const errors = validateReportRange(v);
  if (errors.length) {
    reportError(errors.join(" "));
    return null;
  }
  reportError("");
  return reportQuery({ ...v, branchId: f.branch.value, groupBy: f.group.value });
}

function renderReport(r) {
  const cards = $("#report-cards");
  cards.replaceChildren(
    ...summaryCards(r.totals).map((c) => {
      const box = el("div", "kpi");
      box.append(el("p", "", c.note ? `${c.label} · ${c.note}` : c.label), el("p", c.negative ? "!text-red-600" : "", c.value));
      return box;
    }),
  );
  const head = $("#report-head");
  const cols = [...labelHeaders(r.group_by), "Transaksi", "Penjualan kotor", "Diskon", "Omzet bersih", "HPP", "Laba kotor", "Margin"];
  const tr = document.createElement("tr");
  tr.append(...cols.map((c) => el("th", "", c)));
  head.replaceChildren(tr);
  const body = $("#report-body");
  body.replaceChildren();
  const numbers = (row) => [
    formatNumber(row.transactions), formatRupiah(row.gross_sales), formatRupiah(row.discount), formatRupiah(row.net_sales),
    formatRupiah(row.cogs), formatRupiah(row.gross_profit), marginLabel(row),
  ];
  for (const row of r.rows) {
    tableRow(body, (cell) => [...rowLabels(r.group_by, row), ...numbers(row)].forEach((t) => cell(t)));
  }
  if (!r.rows.length) emptyRow(body, cols.length, "Tidak ada transaksi selesai pada periode ini.");
  else {
    const totalLabels = labelHeaders(r.group_by).map((_, i) => (i === 0 ? "Total" : ""));
    tableRow(body, (cell) => [...totalLabels, ...numbers(r.totals)].forEach((t) => cell(t)));
    body.lastElementChild.classList.add("font-bold");
  }
  $("#report-period").textContent = `Periode ${reportPeriodLabel(r.from, r.to)} · ${GROUP_BY[r.group_by] ?? ""}`;
  $("#report-note").textContent =
    r.group_by === "product"
      ? "Transaksi per produk menghitung transaksi yang memuat produk itu, jadi jumlah barisnya bisa melebihi total."
      : "";
}

async function loadReport() {
  const params = readReportForm();
  if (!params) return;
  const seq = ++reportSeq;
  const token = api.session()?.token;
  reportMsg("Memuat laporan…");
  $("#report-show").disabled = true;
  try {
    const r = await api.getSalesReport(params);
    if (seq !== reportSeq || api.session()?.token !== token || currentId() !== "laporan") return;
    reportMsg("");
    renderReport(r);
  } catch (ex) {
    if (seq === reportSeq && ex.status !== 401) reportMsg(stockError(ex), "text-red-600");
  } finally {
    if (seq === reportSeq) $("#report-show").disabled = false;
  }
}

async function exportReport(btn) {
  if (reportExporting) return;
  const params = readReportForm();
  if (!params) return;
  const format = btn.dataset.reportExport;
  const buttons = $$("[data-report-export]");
  reportExporting = true;
  buttons.forEach((b) => (b.disabled = true));
  reportMsg(`Menyiapkan berkas ${EXPORT_FORMATS[format]}…`);
  try {
    const blob = await api.exportSalesReport(params, format);
    if (currentId() !== "laporan") return;
    const url = URL.createObjectURL(blob);
    const a = document.createElement("a");
    a.href = url;
    a.download = exportFilename(params.from, params.to, format);
    document.body.append(a);
    a.click();
    a.remove();
    setTimeout(() => URL.revokeObjectURL(url), 1000);
    reportMsg(`Berkas ${EXPORT_FORMATS[format]} diunduh.`, "text-green-700");
  } catch (ex) {
    if (ex.status !== 401 && currentId() === "laporan") reportMsg(stockError(ex), "text-red-600");
  } finally {
    reportExporting = false;
    buttons.forEach((b) => (b.disabled = false));
  }
}

function openReport() {
  const range = defaultRange();
  const f = $("#report-form");
  f.from.value = range.from;
  f.to.value = range.to;
  f.group.value = "day";
  f.branch.replaceChildren(new Option("Semua cabang", ""));
  reportError("");
  reportMsg("");
  $("#report-cards").replaceChildren();
  $("#report-head").replaceChildren();
  $("#report-body").replaceChildren();
  $("#report-period").textContent = $("#report-note").textContent = "";
  fillBranchSelect(f.branch, "laporan", true, (text) => reportMsg(text, "text-red-600"));
  loadReport();
}

// ---- Dashboard Semua Cabang (layar 17) ----

let dashSeq = 0;
const dashMsg = (text, cls) => showText($("#dash-msg"), text, cls);

function renderDashboard({ report, alerts, branches }) {
  $("#dash-cards").replaceChildren(
    ...dashboardCards(report, alerts).map((c) => {
      const box = el("div", "kpi");
      box.append(el("p", "", c.note ? `${c.label} · ${c.note}` : c.label), el("p", c.negative ? "!text-red-600" : "", c.value));
      return box;
    }),
  );
  const body = $("#dash-branches");
  body.replaceChildren();
  if (!branches) emptyRow(body, 4, "Daftar cabang tidak tersedia.");
  else if (!branches.length) emptyRow(body, 4, "Belum ada cabang.");
  else {
    for (const r of branchRows(branches, report)) {
      tableRow(body, (cell) => {
        cell(r.name);
        cell(r.netSales === null ? "—" : formatRupiah(r.netSales));
        cell(r.transactions === null ? "—" : formatNumber(r.transactions));
        const badge = el("span", `badge ${r.status.cls}`.trim(), r.status.label);
        cell("").append(badge);
      });
    }
  }
  const list = $("#dash-alerts");
  list.replaceChildren();
  if (!alerts) emptyRow(list, 3, "Peringatan stok tidak tersedia.");
  else if (!alerts.items.length) emptyRow(list, 3, "Tidak ada barang di bawah stok minimum.");
  else {
    for (const a of alerts.items.map(alertLine)) tableRow(list, (cell) => [a.branch, a.product, a.stock].forEach((t) => cell(t)));
    if (alerts.total > alerts.items.length) emptyRow(list, 3, `…dan ${formatNumber(alerts.total - alerts.items.length)} barang lainnya di layar Stok.`);
  }
}

async function loadDashboard() {
  const seq = ++dashSeq;
  const token = api.session()?.token;
  const query = dashboardReportQuery();
  $("#dash-period").textContent = `Hari ini ${reportPeriodLabel(query.from, query.to)}`;
  dashMsg("Memuat dashboard…");
  $("#dash-refresh").disabled = true;
  for (const id of ["#dash-cards", "#dash-branches", "#dash-alerts"]) $(id).replaceChildren();
  // Tiap bagian dimuat terpisah: satu yang gagal tidak mengosongkan bagian lain.
  const [report, alerts, branches] = await Promise.allSettled([
    api.getSalesReport(query),
    api.listStockAlerts(dashboardAlertQuery()),
    api.listBranches(),
  ]);
  if (seq !== dashSeq) return;
  $("#dash-refresh").disabled = false;
  if (api.session()?.token !== token || currentId() !== "dashboard") return;
  const failed = [report, alerts, branches].filter((r) => r.status === "rejected");
  if (failed.some((r) => r.reason?.status === 401)) return; // sesi berakhir: layar Masuk yang tampil
  dashMsg(
    failed.length ? `Sebagian data gagal dimuat. ${stockError(failed[0].reason)}` : "",
    failed.length ? "text-red-600" : "",
  );
  renderDashboard({
    report: report.value ?? null,
    alerts: alerts.value ?? null,
    branches: branches.value ?? null,
  });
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
  const pwToggle = e.target.closest("[data-toggle-password]");
  if (pwToggle) {
    const input = document.getElementById(pwToggle.dataset.togglePassword);
    if (input) setPasswordVisible(input, input.type === "password");
    return;
  }
  const userBtn = e.target.closest("[data-user-action]");
  if (userBtn) {
    userAction(userBtn);
    return;
  }
  if (e.target.closest("#user-add")) return openUserForm(null);
  if (e.target.closest("#user-cancel") || e.target.closest("#cred-cancel")) return closeForms();
  const branchBtn = e.target.closest("[data-branch-action]");
  if (branchBtn) return branchAction(branchBtn);
  const registerBtn = e.target.closest("[data-register-action]");
  if (registerBtn) return registerAction(registerBtn);
  if (e.target.closest("#branch-add")) return openBranchForm(null);
  if (e.target.closest("#branch-cancel")) return closeBranchForm();
  if (e.target.closest("#register-add")) return openRegisterForm(null);
  if (e.target.closest("#register-cancel")) return closeRegisterForm();
  if (e.target.closest("#registers-close")) return closeRegisters();
  const productBtn = e.target.closest("[data-product-action]");
  if (productBtn) return productAction(productBtn);
  if (e.target.closest("#stock-prev")) return pageStock(-1);
  if (e.target.closest("#stock-next")) return pageStock(1);
  if (e.target.closest("#opname-prev")) return pageOpname(-1);
  if (e.target.closest("#opname-next")) return pageOpname(1);
  if (e.target.closest("#supplier-add")) return openSupplierForm(null);
  if (e.target.closest("#supplier-cancel")) return closeSupplierForm();
  if (e.target.closest("#supplier-prev")) return pageSuppliers(-1);
  if (e.target.closest("#supplier-next")) return pageSuppliers(1);
  const supplierBtn = e.target.closest("[data-supplier-action]");
  if (supplierBtn) return supplierAction(supplierBtn);
  if (e.target.closest("#promo-add")) return openPromoForm(null);
  if (e.target.closest("#promo-cancel")) return closePromoForm();
  if (e.target.closest("#promo-prev")) return pagePromos(-1);
  if (e.target.closest("#promo-next")) return pagePromos(1);
  const promoBtn = e.target.closest("[data-promo-action]");
  if (promoBtn) return promoAction(promoBtn);
  const reportBtn = e.target.closest("[data-report-export]");
  if (reportBtn) return exportReport(reportBtn);
  if (e.target.closest("#dash-refresh")) return loadDashboard();
  if (e.target.closest("#po-prev")) return pagePurchases(-1);
  if (e.target.closest("#po-next")) return pagePurchases(1);
  if (e.target.closest("#po-detail-close")) return $("#po-detail").classList.add("hidden");
  const poBtn = e.target.closest("[data-po-action]");
  if (poBtn) return purchaseAction(poBtn);
  if (e.target.closest("#po-again")) return openPurchaseForm();
  if (e.target.closest("#po-draft")) return submitPurchase(false);
  if (e.target.closest("#po-send")) return submitPurchase(true);
  const poLineBtn = e.target.closest("[data-po-line-action]");
  if (poLineBtn) return poLineAction(poLineBtn);
  if (e.target.closest("#receipt-again")) return openReceipt();
  if (e.target.closest("#transfer-again")) return openTransfer();
  const transferBtn = e.target.closest("[data-transfer-action]");
  if (transferBtn) return transferAction(transferBtn);
  const receiptBtn = e.target.closest("[data-receipt-action]");
  if (receiptBtn) return receiptAction(receiptBtn);
  if (e.target.closest("#products-prev")) return pageProducts(-1);
  if (e.target.closest("#products-next")) return pageProducts(1);
  const width = e.target.closest("[data-receipt-width]");
  if (width) {
    setReceiptWidth(width.dataset.receiptWidth);
    return;
  }
  const method = e.target.closest("[data-pay-method]");
  if (method) return setPayMethod(method.dataset.payMethod);
  const amount = e.target.closest("[data-pay-amount]");
  if (amount) {
    $("#pay-amount").value = formatNumber(Number(amount.dataset.payAmount));
    return updateChange();
  }
  const addBtn = e.target.closest("[data-add-product]");
  if (addBtn) {
    const product = saleProducts.find((p) => String(p.id) === addBtn.dataset.addProduct);
    if (product) addProduct(product);
    return;
  }
  const cartBtn = e.target.closest("[data-cart-action]");
  if (cartBtn) return cartAction(cartBtn);
  if (e.target.closest("#cart-pay")) {
    if (cart.length && shiftOpen) startPayment(null);
    return;
  }
  if (e.target.closest("#cart-hold")) return holdCart();
  if (e.target.closest("#cart-clear")) {
    if (cart.length && confirm("Kosongkan keranjang? Barang yang belum dibayar atau ditahan akan dihapus dari layar.")) {
      cart = [];
      renderCart();
    }
    return;
  }
  if (e.target.closest("#pay-back")) return go(payTarget ? "transaksi-ditahan" : "penjualan");
  const saleBtn = e.target.closest("[data-sale-action]");
  if (saleBtn) return saleAction(saleBtn);
  if (e.target.closest("#history-prev")) return pageHistory(-1);
  if (e.target.closest("#history-next")) return pageHistory(1);
  if (e.target.closest("#reversal-cancel")) return go("riwayat");
  if (e.target.closest("#reversal-receipt")) {
    lastReceipt = reversalDone;
    return go("struk");
  }
  const heldBtn = e.target.closest("[data-held-pay]");
  if (heldBtn) {
    const sale = heldSales.find((s) => String(s.id) === heldBtn.dataset.heldPay);
    if (sale) startPayment(sale);
  }
});

// Formulir nyata ditangani lewat id; formulir mockup lain tidak dikirim ke server.
const REAL_FORMS = {
  "login-form": submitLogin, "user-form": saveUser, "cred-form": saveCredentials,
  "branch-form": saveBranch, "register-form": saveRegister, "product-search": searchProducts, "product-form": saveProduct,
  "shift-open-form": submitOpenShift, "shift-close-form": submitCloseShift,
  "sale-search": submitSaleSearch, "pay-form": submitPayment, "reversal-form": submitReversal,
  "stock-search": searchStock, "receipt-search": searchReceiptProducts, "receipt-form": submitReceipt,
  "opname-search": searchOpname, "opname-form": submitOpname,
  "transfer-search": searchTransferItems, "transfer-form": submitTransfer,
  "supplier-search": searchSuppliers, "supplier-form": saveSupplier, "po-search": searchPoProducts,
  "promo-form": savePromo, "report-form": (e) => {
    e.preventDefault();
    loadReport();
  },
};
document.addEventListener("submit", (e) => {
  const handler = REAL_FORMS[e.target.id];
  if (handler) handler(e);
  else e.preventDefault();
});
$("#user-role").addEventListener("change", syncUserForm);
$("#product-inactive").addEventListener("change", () => {
  productsOffset = 0;
  loadProducts();
});
$("#p-cabang").addEventListener("change", loadMinimum);
$("#uang-laci").addEventListener("input", previewDifference);
$("#pay-amount").addEventListener("input", updateChange);
$("#history-status").addEventListener("change", () => {
  historyOffset = 0;
  historyMsg("");
  loadHistory();
});
$("#spv-type").addEventListener("change", syncSecretType);
$("#stock-low").addEventListener("change", () => {
  stockOffset = 0;
  stockMsg("");
  loadStock();
});
$("#receipt-po").addEventListener("change", chooseReceivePo);
for (const id of ["#po-status", "#po-branch-filter"]) {
  $(id).addEventListener("change", () => {
    poOffset = 0;
    poMsg("");
    loadPurchases();
  });
}
$("#stock-branch").addEventListener("change", () => {
  stockOffset = 0;
  stockMsg("");
  refreshStock();
});

$("#screen-count").textContent = String(SCREENS.length);
window.addEventListener("hashchange", render);
render();
// Peran dibaca ulang dari server agar perubahan/penonaktifan akun berlaku tanpa menunggu token habis.
if (api.session()) api.me().then(render, () => {});
