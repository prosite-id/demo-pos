import assert from "node:assert/strict";
import { spawn } from "node:child_process";
import { createServer, request as httpRequest } from "node:http";
import { connect } from "node:net";
import test from "node:test";

const listen = (srv) => new Promise((resolve) => srv.listen(0, "127.0.0.1", () => resolve(srv.address().port)));

async function startPreview(env) {
  const probe = createServer();
  const port = await listen(probe);
  await new Promise((r) => probe.close(r));
  const child = spawn(process.execPath, ["server.mjs"], { env: { ...process.env, PORT: String(port), API_PROXY_URL: "", ...env }, stdio: "ignore" });
  const base = `http://127.0.0.1:${port}`;
  for (let i = 0; i < 50; i++) {
    try {
      if ((await fetch(`${base}/healthz`)).ok) return { base, stop: () => child.kill() };
    } catch {
      await new Promise((r) => setTimeout(r, 100));
    }
  }
  child.kill();
  throw new Error("server pratinjau tidak mulai");
}

test("tanpa API_PROXY_URL: /api/* dijawab 503 dan /healthz tetap ok", async () => {
  const s = await startPreview({});
  try {
    const r = await fetch(`${s.base}/api/auth/me`);
    assert.equal(r.status, 503);
    assert.match((await r.json()).error, /belum terhubung/);
    assert.equal(await (await fetch(`${s.base}/healthz`)).text(), "ok");
  } finally {
    s.stop();
  }
});

test("dengan API_PROXY_URL: /api/* diteruskan lengkap (metode, isi, Authorization, status, Retry-After); XFF ditimpa", async () => {
  const seen = [];
  const upstream = createServer(async (req, res) => {
    let body = "";
    for await (const c of req) body += c;
    seen.push({ method: req.method, url: req.url, auth: req.headers.authorization, xff: req.headers["x-forwarded-for"], cookie: req.headers.cookie, body });
    res.writeHead(429, { "content-type": "application/json", "retry-after": "60" });
    res.end(JSON.stringify({ error: "terkunci" }));
  });
  const upPort = await listen(upstream);
  const s = await startPreview({ API_PROXY_URL: `http://127.0.0.1:${upPort}/` });
  try {
    const r = await fetch(`${s.base}/api/auth/login?x=1`, {
      method: "POST",
      headers: { "content-type": "application/json", authorization: "Bearer abc", "x-forwarded-for": "6.6.6.6", cookie: "a=b" },
      body: JSON.stringify({ username: "u", password: "p" }),
    });
    assert.equal(r.status, 429);
    assert.equal(r.headers.get("retry-after"), "60");
    assert.deepEqual(await r.json(), { error: "terkunci" });
    assert.deepEqual(seen[0], {
      method: "POST", url: "/api/auth/login?x=1", auth: "Bearer abc", xff: "127.0.0.1", cookie: undefined,
      body: JSON.stringify({ username: "u", password: "p" }),
    });
  } finally {
    s.stop();
    upstream.close();
  }
});

// Kirim request-target apa adanya (fetch akan menormalisasi ".." sebelum dikirim).
const rawGet = (base, target) =>
  new Promise((resolve, reject) => {
    const u = new URL(base);
    const r = httpRequest({ host: u.hostname, port: u.port, path: target, method: "GET" }, (res) => {
      let body = "";
      res.on("data", (c) => (body += c));
      res.on("end", () => resolve({ status: res.statusCode, body }));
    });
    r.on("error", reject);
    r.end();
  });

test("proxy menolak path di luar /api/ setelah normalisasi (termasuk ../ dan %2e%2e) tanpa menyentuh upstream", async () => {
  const seen = [];
  const upstream = createServer((req, res) => {
    seen.push(req.url);
    res.writeHead(200).end("ok");
  });
  const upPort = await listen(upstream);
  const s = await startPreview({ API_PROXY_URL: `http://127.0.0.1:${upPort}` });
  try {
    for (const target of ["/api/../healthz", "/api/%2e%2e/healthz", "/api/%2E%2E/x", "/api/./../x"]) {
      assert.equal((await rawGet(s.base, target)).status, 404, target);
    }
    // Bentuk "//host/api/x" tidak dikenali sebagai /api/ sehingga tidak pernah diteruskan ke upstream.
    await rawGet(s.base, "//evil.example/api/x");
    assert.deepEqual(seen, []);
    const ok = await rawGet(s.base, "/api/auth/me?x=1");
    assert.equal(ok.status, 200);
    assert.equal(seen.at(-1), "/api/auth/me?x=1");
  } finally {
    s.stop();
    upstream.close();
  }
});

test("klien memutus koneksi di tengah isi permintaan: proses tetap hidup dan /healthz tetap ok", async () => {
  const upstream = createServer((_req, res) => res.writeHead(200).end("ok"));
  const upPort = await listen(upstream);
  const s = await startPreview({ API_PROXY_URL: `http://127.0.0.1:${upPort}` });
  try {
    for (let i = 0; i < 3; i++) {
      await new Promise((resolve) => {
        const u = new URL(s.base);
        const sock = connect(Number(u.port), u.hostname, () => {
          sock.write("POST /api/auth/login HTTP/1.1\r\nHost: x\r\nContent-Type: application/json\r\nContent-Length: 500\r\n\r\n{\"user");
          setTimeout(() => sock.destroy(), 50);
        });
        sock.on("error", () => {});
        sock.on("close", resolve);
      });
    }
    await new Promise((r) => setTimeout(r, 100));
    assert.equal(await (await fetch(`${s.base}/healthz`)).text(), "ok");
  } finally {
    s.stop();
    upstream.close();
  }
});

test("upstream menggantung: 502 setelah batas waktu, bukan menunggu selamanya", async () => {
  const sockets = new Set();
  const upstream = createServer(() => {}); // tidak pernah menjawab
  upstream.on("connection", (c) => sockets.add(c));
  const upPort = await listen(upstream);
  const s = await startPreview({ API_PROXY_URL: `http://127.0.0.1:${upPort}`, API_PROXY_TIMEOUT_MS: "300" });
  try {
    const t0 = Date.now();
    const r = await fetch(`${s.base}/api/users`, { signal: AbortSignal.timeout(5000) });
    assert.equal(r.status, 502);
    assert.match((await r.json()).error, /tidak terjangkau/);
    assert.ok(Date.now() - t0 < 4000);
  } finally {
    s.stop();
    for (const c of sockets) c.destroy();
    upstream.close();
  }
});

test("URL dengan persen-encoding rusak dijawab 400 dan tidak mematikan server", async () => {
  const s = await startPreview({});
  try {
    assert.equal((await rawGet(s.base, "/%E0%A4%A")).status, 400);
    assert.equal(await (await fetch(`${s.base}/healthz`)).text(), "ok");
  } finally {
    s.stop();
  }
});

test("API_PROXY_URL mati: 502 berisi pesan galat JSON", async () => {
  const dead = createServer();
  const port = await listen(dead);
  await new Promise((r) => dead.close(r));
  const s = await startPreview({ API_PROXY_URL: `http://127.0.0.1:${port}` });
  try {
    const r = await fetch(`${s.base}/api/users`);
    assert.equal(r.status, 502);
    assert.match((await r.json()).error, /tidak terjangkau/);
  } finally {
    s.stop();
  }
});
