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

async function proxyApi(req, res) {
  const chunks = [];
  let size = 0;
  for await (const c of req) {
    size += c.length;
    if (size > MAX_API_BODY) {
      res.writeHead(413, { "content-type": "application/json; charset=utf-8" });
      res.end(JSON.stringify({ error: "isi permintaan terlalu besar" }));
      return;
    }
    chunks.push(c);
  }
  // X-Forwarded-For ditimpa (bukan ditambah) agar klien tidak bisa memalsukan IP untuk pembatasan login.
  const headers = { "x-forwarded-for": req.socket.remoteAddress ?? "" };
  for (const h of ["authorization", "content-type", "accept"]) if (req.headers[h]) headers[h] = req.headers[h];
  try {
    const upstream = await fetch(API_PROXY_URL + req.url, {
      method: req.method,
      headers,
      body: ["GET", "HEAD"].includes(req.method) ? undefined : Buffer.concat(chunks),
    });
    const out = {};
    for (const h of ["content-type", "retry-after"]) if (upstream.headers.has(h)) out[h] = upstream.headers.get(h);
    res.writeHead(upstream.status, out);
    res.end(Buffer.from(await upstream.arrayBuffer()));
  } catch {
    res.writeHead(502, { "content-type": "application/json; charset=utf-8" });
    res.end(JSON.stringify({ error: "Server API tidak terjangkau." }));
  }
}

createServer((req, res) => {
  const urlPath = decodeURIComponent((req.url || "/").split("?")[0]);
  if (urlPath === "/healthz") {
    res.writeHead(200, { "content-type": "text/plain" });
    res.end("ok");
    return;
  }
  if (API_PROXY_URL && urlPath.startsWith("/api/")) {
    proxyApi(req, res);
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
