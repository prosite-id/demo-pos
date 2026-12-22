package sale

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

// Handler memasang endpoint transaksi. Membuat, menahan, dan melunasi transaksi hanya untuk peran dengan
// hak sale.create/sale.hold (Kasir) dan hanya atas shift terbuka serta transaksi milik sendiri.
// Riwayat: Owner semua cabang, Kepala Toko cabangnya, Kasir transaksinya sendiri.
type Handler struct {
	svc  *Service
	auth *auth.Handler
}

func NewHandler(svc *Service, authH *auth.Handler) *Handler { return &Handler{svc: svc, auth: authH} }

func (h *Handler) Register(mux *http.ServeMux) {
	mux.Handle("POST /api/sales", h.auth.Require(auth.PermSaleCreate, http.HandlerFunc(h.create)))
	mux.Handle("POST /api/sales/hold", h.auth.Require(auth.PermSaleHold, http.HandlerFunc(h.hold)))
	mux.Handle("GET /api/sales/held", h.auth.Require(auth.PermSaleHold, http.HandlerFunc(h.held)))
	mux.Handle("POST /api/sales/{id}/pay", h.auth.Require(auth.PermSaleCreate, http.HandlerFunc(h.pay)))
	mux.Handle("POST /api/sales/{id}/void", h.auth.Require(auth.PermVoidRequest, h.reverse(auth.ActionVoid)))
	mux.Handle("POST /api/sales/{id}/refund", h.auth.Require(auth.PermVoidRequest, h.reverse(auth.ActionRefund)))
	mux.Handle("GET /api/sales/{id}", h.auth.Require(auth.PermHistoryView, http.HandlerFunc(h.get)))
	mux.Handle("GET /api/sales", h.auth.Require(auth.PermHistoryView, http.HandlerFunc(h.list)))
}

func (h *Handler) create(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.UserFrom(r.Context())
	var in CreateInput
	if !decode(w, r, &in) {
		return
	}
	sl, err := h.svc.Create(u.ID, in)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, sl)
}

func (h *Handler) hold(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.UserFrom(r.Context())
	var in HoldInput
	if !decode(w, r, &in) {
		return
	}
	sl, err := h.svc.Hold(u.ID, in)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, sl)
}

func (h *Handler) held(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.UserFrom(r.Context())
	items, err := h.svc.Held(u.ID)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (h *Handler) pay(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	u, _ := auth.UserFrom(r.Context())
	var in PayInput
	if !decode(w, r, &in) {
		return
	}
	sl, err := h.svc.Pay(id, u.ID, in)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, sl)
}

// reverse melayani void/refund oleh Kasir atas transaksinya sendiri di shift terbuka. Kasir tidak bisa
// membatalkan sendirian: wajib membawa approval_token Kepala Toko untuk transaksi dan aksi yang sama.
func (h *Handler) reverse(action string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(w, r)
		if !ok {
			return
		}
		u, _ := auth.UserFrom(r.Context())
		var in ReverseInput
		if !decode(w, r, &in) {
			return
		}
		sl, err := h.svc.Reverse(id, u.ID, action, in, func() (int64, error) {
			sup, err := h.auth.ConsumeApproval(in.ApprovalToken, u, action, id)
			return sup.ID, err
		})
		if err != nil {
			writeServiceError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, sl)
	}
}

func (h *Handler) get(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	sl, err := h.svc.Sale(id)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	u, _ := auth.UserFrom(r.Context())
	allowed := u.Role == auth.RoleOwner ||
		(u.Role == auth.RoleKepalaToko && u.BranchID == sl.BranchID) ||
		(u.Role == auth.RoleKasir && u.ID == sl.CashierID)
	if !allowed {
		writeError(w, http.StatusForbidden, "tidak berwenang untuk transaksi ini")
		return
	}
	writeJSON(w, http.StatusOK, sl)
}

// list membatasi cakupan menurut peran: Kasir hanya miliknya, Kepala Toko cabangnya; Owner boleh
// menyaring dengan branch_id.
func (h *Handler) list(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.UserFrom(r.Context())
	q := r.URL.Query()
	f := ListFilter{Status: q.Get("status"), Limit: defaultLimit}
	switch f.Status {
	case "", StatusHeld, StatusCompleted, StatusVoid, StatusRefund:
	default:
		writeError(w, http.StatusBadRequest, "status tidak valid")
		return
	}
	switch u.Role {
	case auth.RoleKasir:
		f.BranchID, f.CashierID = u.BranchID, u.ID
	case auth.RoleKepalaToko:
		f.BranchID = u.BranchID
	default:
		if v := q.Get("branch_id"); v != "" {
			n, err := strconv.ParseInt(v, 10, 64)
			if err != nil || n <= 0 {
				writeError(w, http.StatusBadRequest, "branch_id tidak valid")
				return
			}
			f.BranchID = n
		}
	}
	if v := q.Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > maxLimit {
			writeError(w, http.StatusBadRequest, "limit harus 1 sampai 200")
			return
		}
		f.Limit = n
	}
	if v := q.Get("offset"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 {
			writeError(w, http.StatusBadRequest, "offset tidak valid")
			return
		}
		f.Offset = n
	}
	items, total, err := h.svc.List(f)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "total": total})
}

func pathID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "id tidak valid")
		return 0, false
	}
	return id, true
}

// decode membaca satu objek JSON (maks 64 KiB), menolak field asing dan data tambahan setelahnya.
func decode(w http.ResponseWriter, r *http.Request, dst any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16))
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
	case errors.Is(err, ErrNotOwner):
		writeError(w, http.StatusForbidden, err.Error())
	case errors.Is(err, ErrNoOpenShift), errors.Is(err, ErrNotHeld), errors.Is(err, ErrNotCompleted), errors.Is(err, ErrShiftClosed):
		writeError(w, http.StatusConflict, err.Error())
	case errors.Is(err, auth.ErrInvalidToken):
		// 403 (bukan 401) agar klien tidak mengira sesi kasir berakhir.
		writeError(w, http.StatusForbidden, "persetujuan supervisor tidak valid, kedaluwarsa, atau sudah dipakai")
	case errors.Is(err, ErrProductUnavailable):
		writeError(w, http.StatusUnprocessableEntity, err.Error())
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
