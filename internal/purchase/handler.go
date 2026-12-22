package purchase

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

// Handler memasang endpoint supplier, PO, dan penerimaan barang dari PO. Supplier dan PO dikelola peran dengan
// hak purchase.manage (Kepala Toko cabangnya, Owner semua cabang). Penerimaan menambah stok sehingga butuh
// stock.receive (Kepala Toko) dan hanya untuk PO cabangnya sendiri.
type Handler struct {
	svc  *Service
	auth *auth.Handler
}

func NewHandler(svc *Service, authH *auth.Handler) *Handler { return &Handler{svc: svc, auth: authH} }

func (h *Handler) Register(mux *http.ServeMux) {
	buy := func(f http.HandlerFunc) http.Handler { return h.auth.Require(auth.PermPurchase, f) }
	mux.Handle("POST /api/suppliers", buy(h.createSupplier))
	mux.Handle("GET /api/suppliers", buy(h.listSuppliers))
	mux.Handle("GET /api/suppliers/{id}", buy(h.getSupplier))
	mux.Handle("PATCH /api/suppliers/{id}", buy(h.updateSupplier))
	mux.Handle("POST /api/purchases", buy(h.create))
	mux.Handle("GET /api/purchases", buy(h.list))
	mux.Handle("GET /api/purchases/{id}", buy(h.get))
	mux.Handle("POST /api/purchases/{id}/send", buy(h.send))
	mux.Handle("POST /api/purchases/{id}/cancel", buy(h.cancel))
	mux.Handle("POST /api/purchases/{id}/receipts", h.auth.Require(auth.PermStockReceive, http.HandlerFunc(h.receive)))
}

func (h *Handler) createSupplier(w http.ResponseWriter, r *http.Request) {
	var in SupplierInput
	if !decode(w, r, &in) {
		return
	}
	sp, err := h.svc.CreateSupplier(in)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, sp)
}

func (h *Handler) getSupplier(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	sp, err := h.svc.Supplier(id)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, sp)
}

func (h *Handler) updateSupplier(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var in SupplierUpdate
	if !decode(w, r, &in) {
		return
	}
	sp, err := h.svc.UpdateSupplier(id, in)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, sp)
}

// listSuppliers mendukung q (cari nama) dan active (true/false).
func (h *Handler) listSuppliers(w http.ResponseWriter, r *http.Request) {
	p, ok := readPage(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	p.Query = q.Get("q")
	if v := q.Get("active"); v != "" {
		b, err := strconv.ParseBool(v)
		if err != nil {
			writeError(w, http.StatusBadRequest, "active harus true atau false")
			return
		}
		p.Active = &b
	}
	items, total, err := h.svc.Suppliers(p)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "total": total})
}

func (h *Handler) create(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.UserFrom(r.Context())
	var in PurchaseInput
	if !decode(w, r, &in) {
		return
	}
	branchID := u.BranchID
	if u.Role == auth.RoleOwner {
		if in.BranchID == nil || *in.BranchID <= 0 {
			writeError(w, http.StatusBadRequest, "branch_id wajib diisi")
			return
		}
		branchID = *in.BranchID
	} else if branchID == 0 {
		writeError(w, http.StatusForbidden, "pengguna tidak terikat cabang")
		return
	} else if in.BranchID != nil && *in.BranchID != branchID {
		writeError(w, http.StatusForbidden, "tidak berwenang untuk cabang ini")
		return
	}
	p, err := h.svc.Create(branchID, u.ID, in)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, p)
}

func (h *Handler) get(w http.ResponseWriter, r *http.Request) {
	p, ok := h.owned(w, r)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, p)
}

func (h *Handler) send(w http.ResponseWriter, r *http.Request) {
	h.change(w, r, h.svc.Send)
}

func (h *Handler) cancel(w http.ResponseWriter, r *http.Request) {
	h.change(w, r, h.svc.Cancel)
}

func (h *Handler) change(w http.ResponseWriter, r *http.Request, fn func(int64) (Purchase, error)) {
	cur, ok := h.owned(w, r)
	if !ok {
		return
	}
	p, err := fn(cur.ID)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, p)
}

// list mendukung status, supplier_id, serta branch_id (hanya Owner; Kepala Toko selalu cabangnya).
func (h *Handler) list(w http.ResponseWriter, r *http.Request) {
	p, ok := readPage(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	if v := q.Get("status"); v != "" {
		switch v {
		case StatusDraft, StatusOrdered, StatusReceived, StatusCancelled:
			p.Status = v
		default:
			writeError(w, http.StatusBadRequest, "status tidak valid")
			return
		}
	}
	if v := q.Get("supplier_id"); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n <= 0 {
			writeError(w, http.StatusBadRequest, "supplier_id tidak valid")
			return
		}
		p.SupplierID = n
	}
	items, total, err := h.svc.Purchases(p)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "total": total})
}

func (h *Handler) receive(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.UserFrom(r.Context())
	if u.BranchID == 0 {
		writeError(w, http.StatusForbidden, "pengguna tidak terikat cabang")
		return
	}
	cur, ok := h.owned(w, r)
	if !ok {
		return
	}
	var in ReceiveInput
	if !decode(w, r, &in) {
		return
	}
	rc, err := h.svc.Receive(cur.ID, u.BranchID, u.ID, in)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, rc)
}

// owned memuat PO dari path dan memastikan pengguna boleh mengaksesnya: Owner semua cabang, lainnya cabangnya sendiri.
func (h *Handler) owned(w http.ResponseWriter, r *http.Request) (Purchase, bool) {
	id, ok := pathID(w, r)
	if !ok {
		return Purchase{}, false
	}
	p, err := h.svc.Purchase(id)
	if err != nil {
		writeServiceError(w, err)
		return Purchase{}, false
	}
	if u, _ := auth.UserFrom(r.Context()); u.Role != auth.RoleOwner && u.BranchID != p.BranchID {
		writeError(w, http.StatusForbidden, "tidak berwenang untuk PO ini")
		return Purchase{}, false
	}
	return p, true
}

func pathID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "id tidak valid")
		return 0, false
	}
	return id, true
}

// readPage membaca limit/offset dan, untuk daftar PO, membatasi cakupan cabang menurut peran: Kepala Toko hanya
// cabangnya (branch_id diabaikan); Owner boleh menyaring dengan branch_id, kosong = semua cabang.
// Daftar supplier tidak memakai BranchID.
func readPage(w http.ResponseWriter, r *http.Request) (Page, bool) {
	u, _ := auth.UserFrom(r.Context())
	q := r.URL.Query()
	p := Page{Limit: defaultLimit}
	if u.Role != auth.RoleOwner {
		p.BranchID = u.BranchID
		if p.BranchID == 0 {
			writeError(w, http.StatusForbidden, "pengguna tidak terikat cabang")
			return p, false
		}
	} else if v := q.Get("branch_id"); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n <= 0 {
			writeError(w, http.StatusBadRequest, "branch_id tidak valid")
			return p, false
		}
		p.BranchID = n
	}
	if v := q.Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > maxLimit {
			writeError(w, http.StatusBadRequest, "limit harus 1 sampai 200")
			return p, false
		}
		p.Limit = n
	}
	if v := q.Get("offset"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 {
			writeError(w, http.StatusBadRequest, "offset tidak valid")
			return p, false
		}
		p.Offset = n
	}
	return p, true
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
	case errors.Is(err, ErrProductUnavailable), errors.Is(err, ErrSupplierUnavailable), errors.Is(err, ErrBranchUnavailable):
		writeError(w, http.StatusUnprocessableEntity, err.Error())
	case errors.Is(err, ErrBadState), errors.Is(err, ErrOverReceived):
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
