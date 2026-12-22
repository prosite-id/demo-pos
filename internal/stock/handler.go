package stock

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

// Handler memasang endpoint barang masuk, stok opname, transfer antar cabang, dan peringatan stok minimum.
// Mencatat penerimaan, opname, dan transfer hanya untuk peran dengan hak stock.receive/stock.opname/
// stock.transfer (Kepala Toko) dan selalu dari cabang miliknya. Membaca riwayat dan peringatan butuh stock.view: Kepala Toko cabangnya, Owner semua cabang.
type Handler struct {
	svc  *Service
	auth *auth.Handler
}

func NewHandler(svc *Service, authH *auth.Handler) *Handler { return &Handler{svc: svc, auth: authH} }

func (h *Handler) Register(mux *http.ServeMux) {
	mux.Handle("POST /api/stock/receipts", h.auth.Require(auth.PermStockReceive, http.HandlerFunc(h.receive)))
	mux.Handle("GET /api/stock/receipts/{id}", h.auth.Require(auth.PermStockView, http.HandlerFunc(h.getReceipt)))
	mux.Handle("GET /api/stock/receipts", h.auth.Require(auth.PermStockView, http.HandlerFunc(h.listReceipts)))
	mux.Handle("POST /api/stock/opnames", h.auth.Require(auth.PermStockOpname, http.HandlerFunc(h.opname)))
	mux.Handle("GET /api/stock/opnames", h.auth.Require(auth.PermStockView, http.HandlerFunc(h.listOpnames)))
	mux.Handle("GET /api/stock/alerts", h.auth.Require(auth.PermStockView, http.HandlerFunc(h.alerts)))
	mux.Handle("POST /api/stock/transfers", h.auth.Require(auth.PermStockTransfer, http.HandlerFunc(h.transfer)))
	mux.Handle("GET /api/stock/transfers/{id}", h.auth.Require(auth.PermStockView, http.HandlerFunc(h.getTransfer)))
	mux.Handle("GET /api/stock/transfers", h.auth.Require(auth.PermStockView, http.HandlerFunc(h.listTransfers)))
}

func (h *Handler) receive(w http.ResponseWriter, r *http.Request) {
	u, ok := writer(w, r)
	if !ok {
		return
	}
	var in ReceiptInput
	if !decode(w, r, &in) {
		return
	}
	rc, err := h.svc.Receive(u.BranchID, u.ID, in)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, rc)
}

func (h *Handler) opname(w http.ResponseWriter, r *http.Request) {
	u, ok := writer(w, r)
	if !ok {
		return
	}
	var in OpnameInput
	if !decode(w, r, &in) {
		return
	}
	items, err := h.svc.CountStock(u.BranchID, u.ID, in)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"items": items})
}

func (h *Handler) getReceipt(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "id tidak valid")
		return
	}
	rc, err := h.svc.Receipt(id)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	if u, _ := auth.UserFrom(r.Context()); u.Role != auth.RoleOwner && u.BranchID != rc.BranchID {
		writeError(w, http.StatusForbidden, "tidak berwenang untuk penerimaan ini")
		return
	}
	writeJSON(w, http.StatusOK, rc)
}

func (h *Handler) listReceipts(w http.ResponseWriter, r *http.Request) {
	p, ok := readPage(w, r)
	if !ok {
		return
	}
	items, total, err := h.svc.Receipts(p)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "total": total})
}

// listOpnames mendukung product_id untuk riwayat opname satu produk.
func (h *Handler) listOpnames(w http.ResponseWriter, r *http.Request) {
	p, ok := readPage(w, r)
	if !ok {
		return
	}
	if v := r.URL.Query().Get("product_id"); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n <= 0 {
			writeError(w, http.StatusBadRequest, "product_id tidak valid")
			return
		}
		p.ProductID = n
	}
	items, total, err := h.svc.Opnames(p)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "total": total})
}

// alerts menampilkan produk di bawah batas stok minimum, paling kritis dulu.
func (h *Handler) alerts(w http.ResponseWriter, r *http.Request) {
	p, ok := readPage(w, r)
	if !ok {
		return
	}
	items, total, err := h.svc.Alerts(p)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "total": total})
}

// writer mengembalikan pengguna penulis stok; ia wajib terikat cabang karena stok selalu per cabang.
func writer(w http.ResponseWriter, r *http.Request) (auth.User, bool) {
	u, _ := auth.UserFrom(r.Context())
	if u.BranchID == 0 {
		writeError(w, http.StatusForbidden, "pengguna tidak terikat cabang")
		return u, false
	}
	return u, true
}

// readPage membaca limit/offset dan membatasi cakupan cabang menurut peran: Kepala Toko hanya cabangnya
// (branch_id diabaikan); Owner boleh menyaring dengan branch_id, kosong = semua cabang.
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
	case errors.Is(err, ErrProductUnavailable), errors.Is(err, ErrProductNotFound), errors.Is(err, ErrSupplierUnavailable),
		errors.Is(err, ErrBranchUnavailable):
		writeError(w, http.StatusUnprocessableEntity, err.Error())
	case errors.Is(err, ErrInsufficientStock):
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
