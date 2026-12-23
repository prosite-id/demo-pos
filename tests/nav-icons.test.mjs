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

test("menu samping bertema Valorant: latar gelap, aksen merah, ikon dibuat lewat DOM", () => {
  assert.match(html, /--val-bg: #0f1923/);
  assert.match(html, /--val-red: #ff4655/);
  assert.match(html, /<aside class="side /);
  assert.match(html, /\.nav-active, \.nav-active:hover \{ background: var\(--val-red\)/);
  assert.match(app, /createElementNS\(SVG_NS, "svg"\)/);
  assert.match(app, /setAttribute\("stroke", "currentColor"\)/);
  assert.match(app, /aria-current/);
  assert.match(app, /setAttribute\("aria-hidden", "true"\)/);
});
