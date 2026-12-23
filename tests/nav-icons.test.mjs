import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import test from "node:test";

import { ICON_STROKE_WIDTH, ICON_VIEWBOX, NAV_ICONS, iconPaths } from "../app/nav-icons.mjs";
import { SCREENS } from "../app/screens.mjs";

const html = readFileSync(new URL("../app/index.html", import.meta.url), "utf8");
const app = readFileSync(new URL("../app/app.js", import.meta.url), "utf8");

test("setiap layar di menu punya ikon, dan tidak ada ikon untuk layar yang tak ada", () => {
  const navIds = SCREENS.filter((s) => s.nav).map((s) => s.id);
  for (const id of navIds) assert.ok(NAV_ICONS[id]?.length > 0, `ikon ${id}`);
  const known = new Set(SCREENS.map((s) => s.id));
  for (const id of Object.keys(NAV_ICONS)) assert.ok(known.has(id), `ikon yatim: ${id}`);
});

test("data path ikon sah (hanya perintah dan angka SVG), ikon tebal dengan viewBox 24", () => {
  assert.equal(ICON_VIEWBOX, "0 0 24 24");
  assert.ok(ICON_STROKE_WIDTH >= 2.5, "ikon harus tebal");
  for (const [id, paths] of Object.entries(NAV_ICONS)) {
    for (const d of paths) assert.match(d, /^[MmLlHhVvCcSsQqTtAaZz0-9.,\s-]+$/, `${id}: ${d}`);
  }
  assert.ok(iconPaths("tidak-ada").length > 0, "ikon cadangan");
});

test("menu samping selaras dengan tema situs (putih + teal) dan sudutnya membulat", () => {
  const aside = html.match(/<aside class="([^"]*)"[^>]*>\s*<nav id="nav"/)?.[1] ?? "";
  assert.match(aside, /\bbg-white\b/);
  assert.match(aside, /\bborder-slate-200\b/);
  assert.match(aside, /\brounded-2xl\b/);
  const css = (name) => html.match(new RegExp(`\\.${name}(?:, [^{]+)? \\{([^}]*)\\}`))?.[1] ?? "";
  assert.match(css("nav-link"), /rounded-xl/);
  assert.match(css("nav-active"), /bg-teal-50 text-teal-700/);
  // tema lama (Valorant) dan potongan sudut yang memotong outline fokus sudah dibuang
  assert.doesNotMatch(html, /--val-|clip-path|#0f1923|#ff4655/);
});

test("navigasi modern: ikon dalam kotak, menu aktif bertanda, bilah HP berbentuk pil tanpa scrollbar, header kaca", () => {
  // aturan CSS yang selectornya diawali .name di awal baris (bukan turunan seperti ".nav-link:hover .nav-icon")
  const css = (name) => html.match(new RegExp(`^\\s*\\.${name}(?:, [^{]+)? \\{([^}]*)\\}`, "m"))?.[1] ?? "";
  assert.match(css("nav-link"), /rounded-full lg:rounded-xl/);
  assert.match(css("nav-link"), /transition-all/);
  assert.match(css("nav-icon"), /bg-slate-100/);
  assert.match(css("nav-icon"), /rounded-lg/);
  assert.match(html, /\.nav-active \.nav-icon, \.nav-active:hover \.nav-icon \{[^}]*bg-teal-700 text-white/);
  assert.match(html, /\.nav-active::before \{ content: ""/);
  assert.match(html, /#nav::-webkit-scrollbar \{ display: none; \}/);
  assert.match(html, /prefers-reduced-motion: reduce/);
  assert.match(html, /<header class="sticky top-0 z-20 h-14 bg-white\/80 backdrop-blur-md/);
  // menu aktif digeser ke tengah lewat nav.scrollTo, bukan scrollIntoView yang ikut menggulir halaman
  assert.match(app, /nav\.scrollTo\(\{ left: /);
  assert.doesNotMatch(app, /scrollIntoView/);
});

test("ikon menu dibuat lewat DOM, bukan innerHTML", () => {
  assert.match(app, /createElementNS\(SVG_NS, "svg"\)/);
  assert.match(app, /setAttribute\("stroke", "currentColor"\)/);
  assert.match(app, /aria-current/);
  assert.match(app, /setAttribute\("aria-hidden", "true"\)/);
});
