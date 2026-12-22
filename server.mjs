import { createServer } from "node:http";
import { existsSync, readFileSync, statSync } from "node:fs";
import path from "node:path";

const PORT = Number(process.env.PORT) || 3000;
const MIME = {
  ".html": "text/html; charset=utf-8",
  ".js": "text/javascript; charset=utf-8",
  ".mjs": "text/javascript; charset=utf-8",
  ".css": "text/css; charset=utf-8",
  ".json": "application/json; charset=utf-8",
  ".svg": "image/svg+xml",
  ".png": "image/png",
  ".jpg": "image/jpeg",
  ".jpeg": "image/jpeg",
  ".webp": "image/webp",
  ".ico": "image/x-icon",
};

const rootDir = () => ["dist", "app", ".", "prototipe"].find((d) => existsSync(path.join(d, "index.html"))) ?? ".";

// Opsional: teruskan /api/* ke server Go (mis. http://localhost:8080) agar login bisa dicoba di pratinjau.
const API_PROXY_URL = (process.env.API_PROXY_URL || "").replace(/\/+$/, "");
const MAX_API_BODY = 1 << 16;
const API_TIMEOUT_MS = Number(process.env.API_PROXY_TIMEOUT_MS) || 15000;

function sendJson(res, status, body) {
  if (res.headersSent || res.destroyed) return; // klien sudah putus atau jawaban sudah terkirim
  res.writeHead(status, { "content-type": "application/json; charset=utf-8" });
  res.end(JSON.stringify(body));
}

// Path dinormalisasi seperti yang dilakukan fetch (segmen "." dan ".." termasuk bentuk ter-encode),
// lalu hanya path di bawah /api/ yang boleh diteruskan. Mengembalikan null bila tidak sah.
function upstreamPath(rawUrl) {
  try {
    const u = new URL(rawUrl, "http://pratinjau.invalid");
    return u.pathname.startsWith("/api/") ? u.pathname + u.search : null;
  } catch {
    return null;
  }
}

async function proxyApi(req, res) {
  try {
    const target = upstreamPath(req.url);
    if (!target) return sendJson(res, 404, { error: "Path API tidak ditemukan." });
    const chunks = [];
    let size = 0;
    for await (const c of req) {
      size += c.length;
      if (size > MAX_API_BODY) return sendJson(res, 413, { error: "isi permintaan terlalu besar" });
      chunks.push(c);
    }
    // X-Forwarded-For ditimpa (bukan ditambah) agar klien tidak bisa memalsukan IP untuk pembatasan login.
    const headers = { "x-forwarded-for": req.socket.remoteAddress ?? "" };
    for (const h of ["authorization", "content-type", "accept"]) if (req.headers[h]) headers[h] = req.headers[h];
    let upstream;
    let payload;
    try {
      upstream = await fetch(API_PROXY_URL + target, {
        method: req.method,
        headers,
        body: ["GET", "HEAD"].includes(req.method) ? undefined : Buffer.concat(chunks),
        signal: AbortSignal.timeout(API_TIMEOUT_MS), // berlaku juga saat membaca isi jawaban
      });
      payload = Buffer.from(await upstream.arrayBuffer());
    } catch {
      return sendJson(res, 502, { error: "Server API tidak terjangkau." });
    }
    const out = {};
    for (const h of ["content-type", "retry-after"]) if (upstream.headers.has(h)) out[h] = upstream.headers.get(h);
    if (res.headersSent || res.destroyed) return;
    res.writeHead(upstream.status, out);
    res.end(payload);
  } catch {
    // mis. klien memutus koneksi saat mengirim isi permintaan
    sendJson(res, 400, { error: "Permintaan tidak dapat dibaca." });
  }
}

createServer((req, res) => {
  let urlPath;
  try {
    urlPath = decodeURIComponent((req.url || "/").split("?")[0]);
  } catch {
    res.writeHead(400).end("Bad Request"); // persen-encoding rusak
    return;
  }
  if (urlPath === "/healthz") {
    res.writeHead(200, { "content-type": "text/plain" });
    res.end("ok");
    return;
  }
  if (API_PROXY_URL && urlPath.startsWith("/api/")) {
    proxyApi(req, res).catch(() => res.destroy());
    return;
  }
  if (urlPath === "/api" || urlPath.startsWith("/api/")) {
    res.writeHead(503, { "content-type": "application/json; charset=utf-8" });
    res.end(JSON.stringify({ error: "Backend API belum terhubung ke pratinjau statis frontend." }));
    return;
  }
  const base = path.resolve(rootDir());
  const rel = urlPath === "/" ? "index.html" : urlPath.replace(/^\/+/, "");
  let target = path.resolve(base, rel);
  if (!target.startsWith(base + path.sep) && target !== base) {
    res.writeHead(403).end("Forbidden");
    return;
  }
  if (!existsSync(target) || statSync(target).isDirectory()) {
    target = path.join(base, "index.html");
  }
  if (!existsSync(target)) {
    res.writeHead(404).end("Not Found");
    return;
  }
  const ext = path.extname(target).toLowerCase();
  res.writeHead(200, { "content-type": MIME[ext] || "application/octet-stream" });
  res.end(readFileSync(target));
}).listen(PORT, "0.0.0.0");
