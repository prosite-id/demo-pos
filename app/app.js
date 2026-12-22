import { APP_NAME, ROLES, HOME, SCREENS, byId, canAccess, isHidden, navFor } from "./screens.mjs";

const ROLE_KEY = "pos-modern-role";
const $ = (sel, root = document) => root.querySelector(sel);
const $$ = (sel, root = document) => [...root.querySelectorAll(sel)];

const getRole = () => {
  const r = sessionStorage.getItem(ROLE_KEY);
  return r && ROLES[r] ? r : null;
};

const currentId = () => location.hash.replace(/^#\/?/, "") || "login";

function go(id) {
  location.hash = `#/${id}`;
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

function render() {
  const role = getRole();
  let id = byId(currentId()) ? currentId() : "login";
  if (!role && id !== "login") id = "login";

  const allowed = canAccess(role, id);
  $("#denied").classList.toggle("hidden", allowed);
  $$("section[data-screen]").forEach((el) => el.classList.toggle("hidden", !allowed || el.dataset.screen !== id));

  // data-only: elemen khusus peran tertentu (mis. PIN dan tombol setujui hanya Kepala Toko).
  // data-go: tombol alur ke layar yang tidak boleh diakses peran ini disembunyikan.
  $$("[data-only], [data-go]").forEach((el) => {
    el.classList.toggle("hidden", isHidden(role, { only: el.dataset.only, go: el.dataset.go }));
  });

  $("#role-badge").textContent = role ? ROLES[role] : "Belum masuk";
  $("#logout").classList.toggle("hidden", !role);
  $("#shell").classList.toggle("no-nav", !role || id === "login");
  const s = byId(id);
  document.title = `${s.title} · ${APP_NAME}`;
  renderNav(role, id);
  window.scrollTo(0, 0);
}

document.addEventListener("click", (e) => {
  const goEl = e.target.closest("[data-go]");
  if (goEl) {
    e.preventDefault();
    go(goEl.dataset.go);
    return;
  }
  if (e.target.closest("[data-logout]")) {
    sessionStorage.removeItem(ROLE_KEY);
    go("login");
    return;
  }
  if (e.target.closest("[data-print]")) {
    window.print();
    return;
  }
  const roleBtn = e.target.closest("[data-login-role]");
  if (roleBtn) {
    // Mockup: peran dipilih langsung tanpa verifikasi nama/PIN. Backend wajib memverifikasi dan menegakkan hak akses.
    sessionStorage.setItem(ROLE_KEY, roleBtn.dataset.loginRole);
    go(HOME[roleBtn.dataset.loginRole]);
    return;
  }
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

// Mockup: formulir tidak dikirim ke server.
document.addEventListener("submit", (e) => e.preventDefault());

$("#screen-count").textContent = String(SCREENS.length);
window.addEventListener("hashchange", render);
render();
