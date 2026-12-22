package promo

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"

	"app/internal/auth"
)

const (
	defaultLimit = 50
	maxLimit     = 200
)

// Handler memasang endpoint promo. Mengelola promo hanya Owner (promo.manage). Daftar promo yang sedang
// berlaku terbuka bagi semua pengguna terautentikasi (layar penjualan menampilkannya); diskon sendiri
// dihitung server saat transaksi dicatat, bukan dikirim klien.
type Handler struct {
	svc  *Service
	auth *auth.Handler
}

func NewHandler(svc *Service, authH *auth.Handler) *Handler { return &Handler{svc: svc, auth: authH} }

func (h *Handler) Register(mux *http.ServeMux) {
	read := func(f http.HandlerFunc) http.Handler { return h.auth.Authenticated(f) }
	manage := func(f http.HandlerFunc) http.Handler { return h.auth.Require(auth.PermPromoManage, f) }
	mux.Handle("GET /api/promos", manage(h.list))
	mux.Handle("POST /api/promos", manage(h.create))
	mux.Handle("GET /api/promos/active", read(h.running))
	mux.Handle("GET /api/promos/{id}", manage(h.get))
	mux.Handle("PATCH /api/promos/{id}", manage(h.update))
	mux.Handle("POST /api/promos/{id}/activate", manage(h.setActive(true)))
	mux.Handle("POST /api/promos/{id}/deactivate", manage(h.setActive(false)))
}

func (h *Handler) list(w http.ResponseWriter, r *http.Request) {
	limit, offset, ok := paging(w, r)
	if !ok {
		return
	}
	items, total, err := h.svc.Promos(ListFilter{Limit: limit, Offset: offset})
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "total": total})
}

// running menampilkan promo yang berlaku hari ini. Kasir dan Kepala Toko hanya melihat promo cabangnya
// (dan promo semua cabang); Owner melihat semua, atau satu cabang lewat ?branch_id=.
func (h *Handler) running(w http.ResponseWriter, r *http.Request) {
	limit, offset, ok := paging(w, r)
	if !ok {
		return
	}
	u, _ := auth.UserFrom(r.Context())
	branchID := u.BranchID
	if u.Role == auth.RoleOwner {
		branchID = 0
		if v := r.URL.Query().Get("branch_id"); v != "" {
			n, err := strconv.ParseInt(v, 10, 64)
			if err != nil || n <= 0 {
				writeError(w, http.StatusBadRequest, "branch_id tidak valid")
				return
			}
			branchID = n
		}
	}
	items, total, err := h.svc.Running(branchID, limit, offset)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "total": total})
}

func (h *Handler) get(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	p, err := h.svc.Promo(id)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, p)
}

func (h *Handler) create(w http.ResponseWriter, r *http.Request) {
	var in NewPromo
	if !decode(w, r, &in) {
		return
	}
	p, err := h.svc.Create(in)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, p)
}

func (h *Handler) update(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var in PromoPatch
	if !decode(w, r, &in) {
		return
	}
	p, err := h.svc.Update(id, in)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, p)
}

func (h *Handler) setActive(active bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(w, r)
		if !ok {
			return
		}
		if err := h.svc.SetActive(id, active); err != nil {
			writeServiceError(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

// paging membaca limit dan offset dari query string.
func paging(w http.ResponseWriter, r *http.Request) (limit, offset int, ok bool) {
	q := r.URL.Query()
	limit = defaultLimit
	if v := q.Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > maxLimit {
			writeError(w, http.StatusBadRequest, "limit harus 1 sampai 200")
			return 0, 0, false
		}
		limit = n
	}
	if v := q.Get("offset"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 {
			writeError(w, http.StatusBadRequest, "offset harus bilangan bulat 0 atau lebih")
			return 0, 0, false
		}
		offset = n
	}
	return limit, offset, true
}

func pathID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "id tidak valid")
		return 0, false
	}
	return id, true
}

// decode membaca satu objek JSON (maks 16 KiB), menolak field asing dan data tambahan setelahnya.
func decode(w http.ResponseWriter, r *http.Request, dst any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<14))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil || dec.Decode(&struct{}{}) != io.EOF {
		writeError(w, http.StatusBadRequest, "isi permintaan tidak valid")
		return false
	}
	return true
}

func writeServiceError(w http.ResponseWriter, err error) {
	var ve ValidationError
	switch {
	case errors.As(err, &ve):
		writeError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, ErrNotFound):
		writeError(w, http.StatusNotFound, err.Error())
	default:
		writeError(w, http.StatusInternalServerError, "kesalahan server")
	}
}

func writeError(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}
