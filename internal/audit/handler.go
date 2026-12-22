package audit

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	"app/internal/auth"
)

const (
	defaultLimit = 50
	maxLimit     = 200
)

// Handler memasang endpoint log aktivitas. Log memuat harga beli dan tindakan semua cabang, jadi hanya Owner (audit.view).
type Handler struct {
	svc  *Service
	auth *auth.Handler
}

func NewHandler(svc *Service, authH *auth.Handler) *Handler { return &Handler{svc: svc, auth: authH} }

func (h *Handler) Register(mux *http.ServeMux) {
	mux.Handle("GET /api/audit-logs", h.auth.Require(auth.PermAuditView, http.HandlerFunc(h.list)))
}

// list menerima query action, entity, entity_id, branch_id, user_id, from, to, limit, dan offset.
func (h *Handler) list(w http.ResponseWriter, r *http.Request) {
	v := r.URL.Query()
	q := Query{Action: v.Get("action"), Entity: v.Get("entity"), From: v.Get("from"), To: v.Get("to"), Limit: defaultLimit}
	for name, dst := range map[string]*int64{"branch_id": &q.BranchID, "user_id": &q.UserID, "entity_id": &q.EntityID} {
		if s := v.Get(name); s != "" {
			n, err := strconv.ParseInt(s, 10, 64)
			if err != nil || n <= 0 {
				writeError(w, http.StatusBadRequest, name+" tidak valid")
				return
			}
			*dst = n
		}
	}
	if s := v.Get("limit"); s != "" {
		n, err := strconv.Atoi(s)
		if err != nil || n < 1 || n > maxLimit {
			writeError(w, http.StatusBadRequest, "limit harus 1 sampai 200")
			return
		}
		q.Limit = n
	}
	if s := v.Get("offset"); s != "" {
		n, err := strconv.Atoi(s)
		if err != nil || n < 0 {
			writeError(w, http.StatusBadRequest, "offset harus bilangan bulat 0 atau lebih")
			return
		}
		q.Offset = n
	}
	items, total, err := h.svc.List(q)
	if err != nil {
		var ve ValidationError
		if errors.As(err, &ve) {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, "kesalahan server")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "total": total})
}

func writeError(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}
