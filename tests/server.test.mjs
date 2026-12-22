import assert from "node:assert/strict";
import { spawn } from "node:child_process";
import { createServer } from "node:http";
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
