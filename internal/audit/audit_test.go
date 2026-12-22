package audit

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"app/db"
	"app/internal/auth"
)

const testSecret = "0123456789abcdef0123456789abcdef"

type env struct {
	t    *testing.T
	conn *sql.DB
	mux  *http.ServeMux
	tok  map[string]string // username -> token akses
}

type listOut struct {
	Items []Item `json:"items"`
	Total int    `json:"total"`
}

// newEnv menyiapkan cabang 1 dan 2, owner (id 1), kepala toko cabang 1 (id 2), dan token keduanya.
func newEnv(t *testing.T) *env {
	t.Helper()
	conn, err := db.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	if err := db.Migrate(conn); err != nil {
		t.Fatal(err)
	}
	asvc, err := auth.NewService(auth.NewStore(conn), testSecret)
	if err != nil {
		t.Fatal(err)
	}
	e := &env{t: t, conn: conn, mux: http.NewServeMux(), tok: map[string]string{}}
	authH := auth.NewHandler(asvc)
	authH.Register(e.mux)
	NewHandler(NewService(NewStore(conn)), authH).Register(e.mux)

	e.exec(`INSERT INTO cabang (kode, nama) VALUES ('A', 'Toko Utama'), ('B', 'Cabang B')`)
	e.exec(`INSERT INTO produk (sku, nama) VALUES ('KOPI', 'Kopi')`)
	for _, u := range []auth.NewUser{
		{Username: "owner", Name: "Owner", Role: auth.RoleOwner, Password: "owner-pass-1"},
		{Username: "kepala", Name: "Kepala", Role: auth.RoleKepalaToko, Password: "kepala-pass-1", PIN: "123456", BranchID: 1},
	} {
		if _, err := asvc.CreateUser(u); err != nil {
			t.Fatal(err)
		}
		rec := e.do("POST", "/api/auth/login", "", map[string]string{"username": u.Username, "password": u.Password})
		if rec.Code != http.StatusOK {
			t.Fatalf("login %s: %d %s", u.Username, rec.Code, rec.Body)
		}
		var out struct{ Token string }
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		e.tok[u.Username] = out.Token
	}
	return e
}

func (e *env) exec(q string, args ...any) {
	e.t.Helper()
	if _, err := e.conn.Exec(q, args...); err != nil {
		e.t.Fatalf("%s: %v", q, err)
	}
}

func (e *env) do(method, path, token string, body any) *httptest.ResponseRecorder {
	e.t.Helper()
	var buf bytes.Buffer
	if body != nil {
		_ = json.NewEncoder(&buf).Encode(body)
	}
	req := httptest.NewRequest(method, path, &buf)
	req.RemoteAddr = "192.0.2.1:4000"
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	e.mux.ServeHTTP(rec, req)
	return rec
}

// list memanggil GET /api/audit-logs?<query> sebagai owner dan menuntut status want.
func (e *env) list(query string, want int) listOut {
	e.t.Helper()
	rec := e.do("GET", "/api/audit-logs?"+query, e.tok["owner"], nil)
	if rec.Code != want {
		e.t.Fatalf("?%s: status %d, diharapkan %d: %s", query, rec.Code, want, rec.Body)
	}
	var out listOut
	if want == http.StatusOK {
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			e.t.Fatalf("json: %v: %s", err, rec.Body)
		}
	}
	return out
}

// seed mengisi enam entri: id 1-6 berurutan, dengan waktu yang diatur eksplisit (INSERT boleh, UPDATE tidak).
func (e *env) seed() {
	e.t.Helper()
	e.exec(`INSERT INTO log_aktivitas (id, aksi, cabang_id, pengguna_id, entitas, entitas_id, rincian, dibuat_pada) VALUES
		(1, 'stok.penerimaan', 1, 2, 'penerimaan', 7, '{"nomor":"BM-1-000007"}', '2026-03-01T08:00:00Z'),
		(2, 'stok.opname',     1, 2, 'stok_opname', 3, '{"selisih":-6}',       '2026-03-02T23:59:59Z'),
		(3, 'harga.ubah',      NULL, 1, 'produk', 1, '{"sumber":"master"}',     '2026-03-03T00:00:00Z'),
		(4, 'stok.transfer',   2, 2, 'transfer_cabang', 4, '{}',               '2026-03-04T10:00:00Z'),
		(5, 'transaksi.void',  1, 2, 'transaksi', 9, '{"alasan":"salah"}',     '2026-03-05T10:00:00Z'),
		(6, 'transaksi.refund', 1, 2, 'transaksi', 9, '{"alasan":"rusak"}',    '2026-03-06T10:00:00Z')`)
}

func ids(out listOut) []int64 {
	r := []int64{}
	for _, it := range out.Items {
		r = append(r, it.ID)
	}
	return r
}

func sameIDs(got []int64, want ...int64) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range got {
		if got[i] != want[i] {
			return false
		}
	}
	return true
}

func TestLogHanyaDapatDilihatOwner(t *testing.T) {
	e := newEnv(t)
	if rec := e.do("GET", "/api/audit-logs", "", nil); rec.Code != http.StatusUnauthorized {
		t.Errorf("tanpa token: %d", rec.Code)
	}
	if rec := e.do("GET", "/api/audit-logs", e.tok["kepala"], nil); rec.Code != http.StatusForbidden {
		t.Errorf("kepala toko: %d, diharapkan 403", rec.Code)
	}
	if out := e.list("", http.StatusOK); out.Total != 0 || out.Items == nil || len(out.Items) != 0 {
		t.Errorf("log kosong: %+v", out)
	}
	if !auth.RoleOwner.Can(auth.PermAuditView) || auth.RoleKepalaToko.Can(auth.PermAuditView) || auth.RoleKasir.Can(auth.PermAuditView) {
		t.Error("audit.view hanya untuk Owner")
	}
}

func TestDaftarLogTerbaruDuluDanTerpaginasi(t *testing.T) {
	e := newEnv(t)
	e.seed()
	out := e.list("", http.StatusOK)
	if out.Total != 6 || !sameIDs(ids(out), 6, 5, 4, 3, 2, 1) {
		t.Fatalf("urutan: total %d, id %v", out.Total, ids(out))
	}
	first := out.Items[5]
	if first.Action != "stok.penerimaan" || first.UserName != "Kepala" || first.Entity != "penerimaan" || first.EntityID != 7 ||
		first.BranchID == nil || *first.BranchID != 1 || string(first.Detail) != `{"nomor":"BM-1-000007"}` || first.CreatedAt != "2026-03-01T08:00:00Z" {
		t.Fatalf("isi entri: %+v", first)
	}
	if price := out.Items[3]; price.BranchID != nil || price.UserName != "Owner" {
		t.Fatalf("aksi master tanpa cabang: %+v", price)
	}
	if page := e.list("limit=2&offset=1", http.StatusOK); page.Total != 6 || !sameIDs(ids(page), 5, 4) {
		t.Fatalf("halaman: total %d, id %v", page.Total, ids(page))
	}
}

func TestSaringLog(t *testing.T) {
	e := newEnv(t)
	e.seed()
	for _, tc := range []struct {
		query string
		want  []int64
	}{
		{"action=stok.opname", []int64{2}},
		{"action=stok", []int64{4, 2, 1}}, // kelompok: semua aksi stok.*
		{"action=transaksi", []int64{6, 5}},
		{"action=harga", []int64{3}},
		{"action=sto", nil}, // bukan awalan kelompok utuh
		{"branch_id=2", []int64{4}},
		{"user_id=1", []int64{3}},
		{"entity=transaksi&entity_id=9", []int64{6, 5}},
		{"entity=produk", []int64{3}},
		{"from=2026-03-04", []int64{6, 5, 4}},
		{"to=2026-03-02", []int64{2, 1}}, // 'to' inklusif sampai akhir hari
		{"from=2026-03-02&to=2026-03-03", []int64{3, 2}},
		{"action=stok&branch_id=1&from=2026-03-02", []int64{2}},
	} {
		if got := ids(e.list(tc.query, http.StatusOK)); !sameIDs(got, tc.want...) {
			t.Errorf("?%s: id %v, diharapkan %v", tc.query, got, tc.want)
		}
	}
	if out := e.list("action=stok&limit=1", http.StatusOK); out.Total != 3 || len(out.Items) != 1 {
		t.Errorf("total harus menghitung semua yang cocok: %+v", out)
	}
}

func TestSaringLogDitolakBilaTidakSah(t *testing.T) {
	e := newEnv(t)
	for _, q := range []string{
		"action=stok.opname%27%20OR%201=1", "action=STOK", "action=a.b.c", "entity=produk%25", "entity_id=1",
		"branch_id=abc", "branch_id=0", "user_id=-1", "entity=produk&entity_id=x",
		"from=2026-3-1", "from=bukan", "to=2026-13-40", "from=2026-03-05&to=2026-03-01",
		"limit=0", "limit=201", "limit=x", "offset=-1", "offset=x",
	} {
		if out := e.list(q, http.StatusBadRequest); out.Items != nil {
			t.Errorf("?%s: seharusnya tanpa data", q)
		}
	}
	// Nilai dengan karakter khusus tidak boleh lolos sebagai pola LIKE/SQL.
	q := url.Values{"action": {"%"}}.Encode()
	e.list(q, http.StatusBadRequest)
}

func TestRecordMenulisRincianJSON(t *testing.T) {
	e := newEnv(t)
	if err := Record(e.conn, Entry{Action: ActionPrice, UserID: 1, Entity: EntityProduct, EntityID: 1}); err != nil {
		t.Fatal(err)
	}
	if err := Record(e.conn, Entry{Action: ActionOpname, BranchID: 1, UserID: 2, Entity: EntityOpname, EntityID: 1,
		Detail: OpnameDetail{ProductID: 1, System: 10, Physical: 4, Difference: -6}}); err != nil {
		t.Fatal(err)
	}
	out := e.list("", http.StatusOK)
	if len(out.Items) != 2 || string(out.Items[1].Detail) != `{}` || out.Items[1].BranchID != nil ||
		string(out.Items[0].Detail) != `{"product_id":1,"jumlah_sistem":10,"jumlah_fisik":4,"selisih":-6}` {
		t.Fatalf("entri: %+v", out.Items)
	}
	// Pengguna yang tidak ada ditolak oleh FK, dan log tidak bisa diubah atau dihapus.
	if err := Record(e.conn, Entry{Action: ActionPrice, UserID: 99, Entity: EntityProduct, EntityID: 1}); err == nil {
		t.Error("pengguna tidak ada seharusnya ditolak")
	}
	if _, err := e.conn.Exec(`DELETE FROM log_aktivitas`); err == nil {
		t.Error("log seharusnya tidak bisa dihapus")
	}
}
