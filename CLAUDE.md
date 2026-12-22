# Panduan Frontend

- Jadikan `prototipe/index.html` sebagai acuan antarmuka, alur layar, dan kebutuhan fitur.
- Pastikan `npm ci` dan `npm test` selalu lulus (perbarui `package-lock.json` bila menambah dependensi di `package.json`).
- Pertahankan `server.mjs` (endpoint `/healthz`) atau skrip `npm start` agar pratinjau di `.prosite/preview.json` tetap berjalan.

# Panduan Backend (Go)

- Gunakan **Go** (`net/http` standar, penyimpanan SQLite/JSON atau PostgreSQL).
- Jadikan `prototipe/index.html` sebagai acuan fitur, entitas data, dan endpoint API yang dibutuhkan.
- Pastikan `go vet ./...` dan `go test ./...` selalu lulus.
