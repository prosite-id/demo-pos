package stock

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strconv"

	"app/internal/audit"
	"app/internal/auth"
)

var (
	ErrBranchUnavailable = errors.New("cabang asal atau tujuan tidak ditemukan atau tidak aktif")
	ErrInsufficientStock = errors.New("stok tidak cukup untuk ditransfer")
)

// TransferItemInput adalah satu baris transfer.
type TransferItemInput struct {
	ProductID *int64 `json:"product_id"`
	Quantity  *int64 `json:"quantity"`
}

// TransferInput adalah satu pengiriman stok dari cabang pengguna ke cabang lain.
type TransferInput struct {
	ToBranchID *int64              `json:"to_branch_id"`
	Items      []TransferItemInput `json:"items"`
}

// TransferItem adalah satu baris transfer.
type TransferItem struct {
	ProductID int64  `json:"product_id"`
	SKU       string `json:"sku"`
	Name      string `json:"name"`
	Quantity  int64  `json:"quantity"`
}

// Transfer adalah satu pemindahan stok antar cabang. Stok cabang asal berkurang dan cabang tujuan bertambah
// dalam satu transaksi, jadi transfer yang tercatat selalu sudah berlaku di kedua sisi.
type Transfer struct {
	ID           int64          `json:"id"`
	Number       string         `json:"number"`
	FromBranchID int64          `json:"from_branch_id"`
	ToBranchID   int64          `json:"to_branch_id"`
	UserID       int64          `json:"user_id"`
	CreatedAt    string         `json:"created_at"`
	Items        []TransferItem `json:"items,omitempty"`
}

// TransferLine adalah baris transfer tervalidasi.
type TransferLine struct{ ProductID, Quantity int64 }

// Transfer memindahkan stok dari cabang fromID (cabang pengirim) ke cabang tujuan dalam input.
func (s *Service) Transfer(fromID, userID int64, in TransferInput) (Transfer, error) {
	if in.ToBranchID == nil || *in.ToBranchID <= 0 {
		return Transfer{}, ValidationError("to_branch_id wajib diisi")
	}
	if *in.ToBranchID == fromID {
		return Transfer{}, ValidationError("cabang tujuan harus berbeda dari cabang asal")
	}
	if len(in.Items) == 0 || len(in.Items) > maxItems {
		return Transfer{}, ValidationError("items wajib diisi, 1 sampai 200 baris")
	}
	seen := map[int64]bool{}
	lines := make([]TransferLine, 0, len(in.Items))
	for _, it := range in.Items {
		if it.ProductID == nil || *it.ProductID <= 0 {
			return Transfer{}, ValidationError("product_id wajib diisi")
		}
		if seen[*it.ProductID] {
			return Transfer{}, ValidationError("satu produk hanya boleh sekali per transfer")
		}
		seen[*it.ProductID] = true
		if it.Quantity == nil || *it.Quantity < 1 || *it.Quantity > maxQuantity {
			return Transfer{}, ValidationError("quantity wajib diisi, bilangan bulat 1 sampai 1.000.000")
		}
		lines = append(lines, TransferLine{ProductID: *it.ProductID, Quantity: *it.Quantity})
	}
	sort.Slice(lines, func(i, j int) bool { return lines[i].ProductID < lines[j].ProductID })
	return s.store.Transfer(fromID, *in.ToBranchID, userID, lines)
}

func (s *Service) TransferByID(id int64) (Transfer, error)   { return s.store.TransferByID(id) }
func (s *Service) Transfers(p Page) ([]Transfer, int, error) { return s.store.Transfers(p) }

// Transfer mencatat transfer dalam satu transaksi basis data: header, lalu per produk stok asal dikurangi
// (hanya bila cukup, tidak pernah sampai negatif), stok tujuan ditambah, baris transfer_stok, dan dua mutasi
// ('transfer_keluar' di asal, 'transfer_masuk' di tujuan). Mutasi masuk tanpa pengguna karena pengirim bukan
// pengguna cabang tujuan; pelakunya tetap tercatat di header. Pernyataan pertama adalah penulisan (lihat Receive).
func (s *Store) Transfer(fromID, toID, userID int64, lines []TransferLine) (Transfer, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return Transfer{}, err
	}
	defer tx.Rollback()

	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return Transfer{}, err
	}
	// Kedua cabang wajib aktif; syaratnya ada di INSERT agar cabang yang tidak ada ditolak sebelum FK dilanggar.
	res, err := tx.Exec(`INSERT INTO transfer_cabang (nomor, dari_cabang_id, ke_cabang_id, pengguna_id)
		SELECT ?, ?, ?, ? WHERE (SELECT COUNT(*) FROM cabang WHERE id IN (?, ?) AND aktif = 1) = 2`,
		"tmp-"+hex.EncodeToString(b[:]), fromID, toID, userID, fromID, toID)
	if err != nil {
		return Transfer{}, err
	}
	if n, err := res.RowsAffected(); err != nil {
		return Transfer{}, err
	} else if n == 0 {
		return Transfer{}, ErrBranchUnavailable
	}
	id, err := res.LastInsertId()
	if err != nil {
		return Transfer{}, err
	}
	if _, err := tx.Exec(`UPDATE transfer_cabang SET nomor = printf('TF-%d-%06d', dari_cabang_id, id) WHERE id = ?`, id); err != nil {
		return Transfer{}, err
	}
	logged := make([]audit.TransferItem, 0, len(lines))
	for _, l := range lines {
		var ok int
		if err := tx.QueryRow(`SELECT COUNT(*) FROM produk WHERE id = ? AND aktif = 1`, l.ProductID).Scan(&ok); err != nil {
			return Transfer{}, err
		}
		if ok == 0 {
			return Transfer{}, fmt.Errorf("%w: id %d", ErrProductUnavailable, l.ProductID)
		}
		res, err := tx.Exec(`UPDATE stok SET jumlah = jumlah - ? WHERE cabang_id = ? AND produk_id = ? AND jumlah >= ?`,
			l.Quantity, fromID, l.ProductID, l.Quantity)
		if err != nil {
			return Transfer{}, err
		}
		if n, err := res.RowsAffected(); err != nil {
			return Transfer{}, err
		} else if n == 0 {
			return Transfer{}, fmt.Errorf("%w: produk id %d", ErrInsufficientStock, l.ProductID)
		}
		if _, err := tx.Exec(`INSERT INTO stok (cabang_id, produk_id, jumlah) VALUES (?, ?, ?)
			ON CONFLICT (cabang_id, produk_id) DO UPDATE SET jumlah = stok.jumlah + excluded.jumlah`,
			toID, l.ProductID, l.Quantity); err != nil {
			return Transfer{}, err
		}
		if _, err := tx.Exec(`INSERT INTO transfer_stok (transfer_id, dari_cabang_id, ke_cabang_id, produk_id, jumlah, pengguna_id)
			VALUES (?, ?, ?, ?, ?, ?)`, id, fromID, toID, l.ProductID, l.Quantity, userID); err != nil {
			return Transfer{}, err
		}
		if _, err := tx.Exec(`INSERT INTO mutasi_stok (cabang_id, produk_id, jenis, jumlah, referensi, pengguna_id)
			SELECT dari_cabang_id, ?, 'transfer_keluar', -?, nomor, pengguna_id FROM transfer_cabang WHERE id = ?`,
			l.ProductID, l.Quantity, id); err != nil {
			return Transfer{}, err
		}
		if _, err := tx.Exec(`INSERT INTO mutasi_stok (cabang_id, produk_id, jenis, jumlah, referensi)
			SELECT ke_cabang_id, ?, 'transfer_masuk', ?, nomor FROM transfer_cabang WHERE id = ?`,
			l.ProductID, l.Quantity, id); err != nil {
			return Transfer{}, err
		}
		logged = append(logged, audit.TransferItem{ProductID: l.ProductID, Quantity: l.Quantity})
	}
	t, err := transfer(tx, id)
	if err != nil {
		return Transfer{}, err
	}
	if err := audit.Record(tx, audit.Entry{Action: audit.ActionTransfer, BranchID: fromID, UserID: userID,
		Entity: audit.EntityTransfer, EntityID: id, Detail: audit.TransferDetail{
			Number: t.Number, FromBranchID: fromID, ToBranchID: toID, Items: logged}}); err != nil {
		return Transfer{}, err
	}
	return t, tx.Commit()
}

const transferCols = `t.id, t.nomor, t.dari_cabang_id, t.ke_cabang_id, t.pengguna_id, t.dibuat_pada`

func scanTransfer(r scanner) (Transfer, error) {
	var t Transfer
	err := r.Scan(&t.ID, &t.Number, &t.FromBranchID, &t.ToBranchID, &t.UserID, &t.CreatedAt)
	return t, err
}

// TransferByID mengembalikan satu transfer lengkap dengan itemnya.
func (s *Store) TransferByID(id int64) (Transfer, error) { return transfer(s.db, id) }

func transfer(q queryer, id int64) (Transfer, error) {
	t, err := scanTransfer(q.QueryRow(`SELECT `+transferCols+` FROM transfer_cabang t WHERE t.id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return Transfer{}, ErrNotFound
	}
	if err != nil {
		return Transfer{}, err
	}
	rows, err := q.Query(`SELECT i.produk_id, p.sku, p.nama, i.jumlah
		FROM transfer_stok i JOIN produk p ON p.id = i.produk_id WHERE i.transfer_id = ? ORDER BY i.id`, id)
	if err != nil {
		return Transfer{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var it TransferItem
		if err := rows.Scan(&it.ProductID, &it.SKU, &it.Name, &it.Quantity); err != nil {
			return Transfer{}, err
		}
		t.Items = append(t.Items, it)
	}
	return t, rows.Err()
}

// Transfers mengembalikan satu halaman transfer (terbaru dulu) tanpa rincian item. BranchID menyaring transfer
// yang melibatkan cabang itu, baik sebagai asal maupun tujuan.
func (s *Store) Transfers(p Page) ([]Transfer, int, error) {
	where, args := ` WHERE 1 = 1`, []any{}
	if p.BranchID != 0 {
		where += ` AND (t.dari_cabang_id = ? OR t.ke_cabang_id = ?)`
		args = append(args, p.BranchID, p.BranchID)
	}
	var total int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM transfer_cabang t`+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := s.db.Query(`SELECT `+transferCols+` FROM transfer_cabang t`+where+` ORDER BY t.id DESC LIMIT ? OFFSET ?`,
		append(args, p.Limit, p.Offset)...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []Transfer{}
	for rows.Next() {
		t, err := scanTransfer(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, t)
	}
	return out, total, rows.Err()
}

// transfer mencatat pengiriman stok; cabang asal selalu cabang akun, tujuan dari to_branch_id.
func (h *Handler) transfer(w http.ResponseWriter, r *http.Request) {
	u, ok := writer(w, r)
	if !ok {
		return
	}
	var in TransferInput
	if !decode(w, r, &in) {
		return
	}
	t, err := h.svc.Transfer(u.BranchID, u.ID, in)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, t)
}

// getTransfer boleh dilihat Owner, atau Kepala Toko dari cabang asal maupun tujuan.
func (h *Handler) getTransfer(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "id tidak valid")
		return
	}
	t, err := h.svc.TransferByID(id)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	if u, _ := auth.UserFrom(r.Context()); u.Role != auth.RoleOwner && u.BranchID != t.FromBranchID && u.BranchID != t.ToBranchID {
		writeError(w, http.StatusForbidden, "tidak berwenang untuk transfer ini")
		return
	}
	writeJSON(w, http.StatusOK, t)
}

func (h *Handler) listTransfers(w http.ResponseWriter, r *http.Request) {
	p, ok := readPage(w, r)
	if !ok {
		return
	}
	items, total, err := h.svc.Transfers(p)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "total": total})
}
