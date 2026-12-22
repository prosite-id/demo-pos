package shift

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"

	"app/internal/auth"
)

// Handler memasang endpoint shift. Buka/tutup hanya bagi peran dengan hak shift.open/shift.close (Kasir)
// dan hanya untuk shift milik sendiri. Melihat shift: Owner semua, Kepala Toko cabangnya, Kasir shiftnya sendiri.
type Handler struct {
	svc  *Service
	auth *auth.Handler
}

func NewHandler(svc *Service, authH *auth.Handler) *Handler { return &Handler{svc: svc, auth: authH} }

func (h *Handler) Register(mux *http.ServeMux) {
	mux.Handle("POST /api/shifts", h.auth.Require(auth.PermShiftOpen, http.HandlerFunc(h.open)))
	mux.Handle("GET /api/shifts/current", h.auth.Require(auth.PermShiftOpen, http.HandlerFunc(h.current)))
	mux.Handle("POST /api/shifts/{id}/close", h.auth.Require(auth.PermShiftClose, http.HandlerFunc(h.close)))
	mux.Handle("GET /api/shifts/{id}", h.auth.Require(auth.PermHistoryView, http.HandlerFunc(h.get)))
}

func (h *Handler) open(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.UserFrom(r.Context())
	var in OpenInput
	if !decode(w, r, &in) {
		return
	}
	sh, err := h.svc.Open(u.ID, u.BranchID, in)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, sh)
}

func (h *Handler) current(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.UserFrom(r.Context())
	sh, err := h.svc.Current(u.ID)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, sh)
}

func (h *Handler) close(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	u, _ := auth.UserFrom(r.Context())
	var in CloseInput
	if !decode(w, r, &in) {
		return
	}
	sh, err := h.svc.Close(id, u.ID, in)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, sh)
}

func (h *Handler) get(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	sh, err := h.svc.Shift(id)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	u, _ := auth.UserFrom(r.Context())
	allowed := u.Role == auth.RoleOwner ||
		(u.Role == auth.RoleKepalaToko && u.BranchID == sh.BranchID) ||
		(u.Role == auth.RoleKasir && u.ID == sh.CashierID)
	if !allowed {
		writeError(w, http.StatusForbidden, "tidak berwenang untuk shift ini")
		return
	}
	writeJSON(w, http.StatusOK, sh)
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
	case errors.Is(err, ErrNotFound), errors.Is(err, ErrNoOpenShift), errors.Is(err, ErrRegisterNotFound):
		writeError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, ErrNotOwner):
		writeError(w, http.StatusForbidden, err.Error())
	case errors.Is(err, ErrRegisterInactive), errors.Is(err, ErrCashierBusy), errors.Is(err, ErrRegisterBusy),
		errors.Is(err, ErrAlreadyClosed), errors.Is(err, ErrHeldSales):
		writeError(w, http.StatusConflict, err.Error())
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
