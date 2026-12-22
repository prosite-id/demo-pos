package branch

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"

	"app/internal/auth"
)

// Handler memasang endpoint cabang dan mesin kasir. Membaca boleh bagi semua pengguna terautentikasi
// (selain Owner hanya untuk cabangnya sendiri); mengubah hanya bagi peran dengan hak branch.manage (Owner).
type Handler struct {
	svc  *Service
	auth *auth.Handler
}

func NewHandler(svc *Service, authH *auth.Handler) *Handler { return &Handler{svc: svc, auth: authH} }

func (h *Handler) Register(mux *http.ServeMux) {
	read := func(f http.HandlerFunc) http.Handler { return h.auth.Authenticated(f) }
	manage := func(f http.HandlerFunc) http.Handler { return h.auth.Require(auth.PermBranchManage, f) }
	mux.Handle("GET /api/branches", read(h.listBranches))
	mux.Handle("POST /api/branches", manage(h.createBranch))
	mux.Handle("GET /api/branches/{id}", read(h.getBranch))
	mux.Handle("PATCH /api/branches/{id}", manage(h.updateBranch))
	mux.Handle("POST /api/branches/{id}/activate", manage(h.setBranchActive(true)))
	mux.Handle("POST /api/branches/{id}/deactivate", manage(h.setBranchActive(false)))
	mux.Handle("GET /api/branches/{id}/registers", read(h.listRegisters))
	mux.Handle("POST /api/branches/{id}/registers", manage(h.createRegister))
	mux.Handle("GET /api/registers/{id}", read(h.getRegister))
	mux.Handle("PATCH /api/registers/{id}", manage(h.updateRegister))
	mux.Handle("POST /api/registers/{id}/activate", manage(h.setRegisterActive(true)))
	mux.Handle("POST /api/registers/{id}/deactivate", manage(h.setRegisterActive(false)))
}

// canRead melaporkan apakah pengguna boleh melihat data cabang itu; bila tidak, menjawab 403.
func canRead(w http.ResponseWriter, r *http.Request, branchID int64) bool {
	u, _ := auth.UserFrom(r.Context())
	if u.Role == auth.RoleOwner || u.BranchID == branchID {
		return true
	}
	writeError(w, http.StatusForbidden, "tidak berwenang untuk cabang ini")
	return false
}

func (h *Handler) listBranches(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.UserFrom(r.Context())
	only := u.BranchID
	if u.Role == auth.RoleOwner {
		only = 0
	}
	list, err := h.svc.Branches(only)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (h *Handler) createBranch(w http.ResponseWriter, r *http.Request) {
	var in NewBranch
	if !decode(w, r, &in) {
		return
	}
	b, err := h.svc.CreateBranch(in)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, b)
}

func (h *Handler) getBranch(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok || !canRead(w, r, id) {
		return
	}
	b, err := h.svc.Branch(id)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, b)
}

func (h *Handler) updateBranch(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var in BranchPatch
	if !decode(w, r, &in) {
		return
	}
	b, err := h.svc.UpdateBranch(id, in)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, b)
}

func (h *Handler) setBranchActive(active bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(w, r)
		if !ok {
			return
		}
		if err := h.svc.SetBranchActive(id, active); err != nil {
			writeServiceError(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

func (h *Handler) listRegisters(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok || !canRead(w, r, id) {
		return
	}
	list, err := h.svc.Registers(id)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (h *Handler) createRegister(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var in NewRegister
	if !decode(w, r, &in) {
		return
	}
	reg, err := h.svc.CreateRegister(id, in)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, reg)
}

func (h *Handler) getRegister(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	reg, err := h.svc.Register(id)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	if !canRead(w, r, reg.BranchID) {
		return
	}
	writeJSON(w, http.StatusOK, reg)
}

func (h *Handler) updateRegister(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var in RegisterPatch
	if !decode(w, r, &in) {
		return
	}
	reg, err := h.svc.UpdateRegister(id, in)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, reg)
}

func (h *Handler) setRegisterActive(active bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(w, r)
		if !ok {
			return
		}
		if err := h.svc.SetRegisterActive(id, active); err != nil {
			writeServiceError(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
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
	case errors.Is(err, ErrNotFound), errors.Is(err, ErrRegisterNotFound):
		writeError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, ErrCodeTaken), errors.Is(err, ErrLastBranch), errors.Is(err, ErrOpenShift), errors.Is(err, ErrBranchInactive):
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
