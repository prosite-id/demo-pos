package audit

import (
	"database/sql"
	"encoding/json"
)

// Item adalah satu baris log aktivitas. BranchID nil = aksi tingkat master.
type Item struct {
	ID        int64           `json:"id"`
	Action    string          `json:"action"`
	BranchID  *int64          `json:"branch_id"`
	UserID    int64           `json:"user_id"`
	UserName  string          `json:"user_name"`
	Entity    string          `json:"entity"`
	EntityID  int64           `json:"entity_id"`
	Detail    json.RawMessage `json:"detail"`
	CreatedAt string          `json:"created_at"`
}

// Filter menyaring log. Action berisi aksi persis atau kelompok (tanpa titik, mis. "stok"). Nol/kosong = tanpa
// saring. FromTime dan ToTime (ToTime eksklusif) berformat stempel waktu UTC tabel, sudah divalidasi Service.
type Filter struct {
	Action           string
	BranchID, UserID int64
	Entity           string
	EntityID         int64
	FromTime, ToTime string
	Limit, Offset    int
}

// Store membaca log aktivitas (skema di db/migrations). Penulisan lewat Record.
type Store struct{ db *sql.DB }

func NewStore(conn *sql.DB) *Store { return &Store{db: conn} }

// List mengembalikan satu halaman log (terbaru dulu) beserta jumlah total yang cocok.
func (s *Store) List(f Filter) ([]Item, int, error) {
	where, args := ` WHERE 1 = 1`, []any{}
	if f.Action != "" {
		// Aksi sudah divalidasi hanya huruf kecil, garis bawah, dan satu titik, jadi aman untuk LIKE.
		where += ` AND (l.aksi = ? OR l.aksi LIKE ? || '.%')`
		args = append(args, f.Action, f.Action)
	}
	if f.BranchID != 0 {
		where += ` AND l.cabang_id = ?`
		args = append(args, f.BranchID)
	}
	if f.UserID != 0 {
		where += ` AND l.pengguna_id = ?`
		args = append(args, f.UserID)
	}
	if f.Entity != "" {
		where += ` AND l.entitas = ?`
		args = append(args, f.Entity)
		if f.EntityID != 0 {
			where += ` AND l.entitas_id = ?`
			args = append(args, f.EntityID)
		}
	}
	if f.FromTime != "" {
		where += ` AND l.dibuat_pada >= ?`
		args = append(args, f.FromTime)
	}
	if f.ToTime != "" {
		where += ` AND l.dibuat_pada < ?`
		args = append(args, f.ToTime)
	}
	var total int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM log_aktivitas l`+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := s.db.Query(`SELECT l.id, l.aksi, l.cabang_id, l.pengguna_id, u.nama, l.entitas, l.entitas_id, l.rincian, l.dibuat_pada
		FROM log_aktivitas l JOIN pengguna u ON u.id = l.pengguna_id`+where+` ORDER BY l.id DESC LIMIT ? OFFSET ?`,
		append(args, f.Limit, f.Offset)...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []Item{}
	for rows.Next() {
		var it Item
		var branch sql.NullInt64
		var detail string
		if err := rows.Scan(&it.ID, &it.Action, &branch, &it.UserID, &it.UserName, &it.Entity, &it.EntityID, &detail, &it.CreatedAt); err != nil {
			return nil, 0, err
		}
		if branch.Valid {
			it.BranchID = &branch.Int64
		}
		it.Detail = json.RawMessage(detail)
		out = append(out, it)
	}
	return out, total, rows.Err()
}
