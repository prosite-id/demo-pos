package product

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

// Handler memasang endpoint master produk dan stok minimum. Membaca produk boleh bagi semua pengguna
// terautentikasi (Kasir butuh scan/cari); mengubah produk dan harga hanya Owner (product.manage,
// price.manage). Stok per cabang butuh stock.view dan dibatasi ke cabang pengguna (Owner: semua).
type Handler struct {
	svc  *Service
	auth *auth.Handler
}

func NewHandler(svc *Service, authH *auth.Handler) *Handler { return &Handler{svc: svc, auth: authH} }

func (h *Handler) Register(mux *http.ServeMux) {
	read := func(f http.HandlerFunc) http.Handler { return h.auth.Authenticated(f) }
	manage := func(f http.HandlerFunc) http.Handler { return h.auth.Require(auth.PermProductManage, f) }
	stock := func(f http.HandlerFunc) http.Handler { return h.auth.Require(auth.PermStockView, f) }
	mux.Handle("GET /api/products", read(h.listProducts))
	mux.Handle("POST /api/products", manage(h.createProduct))
	mux.Handle("POST /api/products/import", manage(h.importProducts))
	mux.Handle("GET /api/products/barcode/{code}", read(h.getByBarcode))
	mux.Handle("GET /api/products/{id}", read(h.getProduct))
	mux.Handle("PATCH /api/products/{id}", manage(h.updateProduct))
	mux.Handle("POST /api/products/{id}/activate", manage(h.setActive(true)))
	mux.Handle("POST /api/products/{id}/deactivate", manage(h.setActive(false)))
	mux.Handle("GET /api/branches/{id}/stock", stock(h.listStock))
	mux.Handle("PUT /api/branches/{id}/stock/{product_id}/minimum", manage(h.setMinimum))
}

// productView menambahkan harga beli, yang hanya boleh dilihat peran pengelola harga atau pembelian.
type productView struct {
	Product
	PurchasePrice *int64 `json:"purchase_price,omitempty"`
}

func viewFor(r *http.Request, p Product) productView {
	u, _ := auth.UserFrom(r.Context())
	v := productView{Product: p}
	if u.Role.Can(auth.PermPriceManage) || u.Role.Can(auth.PermPurchase) {
		v.PurchasePrice = &p.PurchasePrice
	}
	return v
}

func (h *Handler) listProducts(w http.ResponseWriter, r *http.Request) {
	f, ok := listFilter(w, r)
	if !ok {
		return
	}
	// Produk nonaktif hanya dibuka untuk pengelola produk; peran lain selalu hanya melihat yang aktif.
	u, _ := auth.UserFrom(r.Context())
	f.IncludeInactive = r.URL.Query().Get("include_inactive") == "true" && u.Role.Can(auth.PermProductManage)
	list, total, err := h.svc.Products(f)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	items := make([]productView, len(list))
	for i, p := range list {
		items[i] = viewFor(r, p)
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "total": total})
}

func (h *Handler) createProduct(w http.ResponseWriter, r *http.Request) {
	var in NewProduct
	if !decode(w, r, &in) {
		return
	}
	if !requirePerm(w, r, auth.PermPriceManage) {
		return
	}
	p, err := h.svc.CreateProduct(in)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, viewFor(r, p))
}

// importProducts menerima unggahan multipart (field "file": .xlsx atau .csv) berisi produk, harga, dan stok awal.
// Query: branch_id (wajib bila lembar memuat kolom stok) dan dry_run=true (hanya periksa, tidak menyimpan).
// Karena memuat harga dan menambah master produk, hanya pemegang product.manage dan price.manage (Owner).
// Ada baris salah: 422 dan tidak ada yang disimpan.
func (h *Handler) importProducts(w http.ResponseWriter, r *http.Request) {
	if !requirePerm(w, r, auth.PermPriceManage) {
		return
	}
	var opt ImportOptions
	q := r.URL.Query()
	opt.DryRun = q.Get("dry_run") == "true"
	if v := q.Get("branch_id"); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n <= 0 {
			writeError(w, http.StatusBadRequest, "branch_id tidak valid")
			return
		}
		opt.BranchID = n
	}
	u, _ := auth.UserFrom(r.Context())
	opt.UserID = u.ID

	r.Body = http.MaxBytesReader(w, r.Body, maxImportBytes+1<<16)
	data, ok := readUpload(w, r)
	if !ok {
		return
	}
	res, err := h.svc.Import(data, opt)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	if len(res.Errors) > 0 {
		writeJSON(w, http.StatusUnprocessableEntity, res)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// readUpload membaca isi part "file" dari permintaan multipart, maksimal maxImportBytes.
func readUpload(w http.ResponseWriter, r *http.Request) ([]byte, bool) {
	mr, err := r.MultipartReader()
	if err != nil {
		writeError(w, http.StatusBadRequest, "kirim berkas sebagai multipart/form-data dengan field file")
		return nil, false
	}
	for {
		part, err := mr.NextPart()
		if err != nil {
			writeError(w, http.StatusBadRequest, "field file tidak ditemukan")
			return nil, false
		}
		if part.FormName() != "file" {
			continue
		}
		data, err := io.ReadAll(io.LimitReader(part, maxImportBytes+1))
		if err != nil {
			writeError(w, http.StatusBadRequest, "gagal membaca unggahan")
			return nil, false
		}
		if len(data) > maxImportBytes {
			writeError(w, http.StatusRequestEntityTooLarge, "berkas maksimal 5 MiB")
			return nil, false
		}
		return data, true
	}
}

func (h *Handler) getProduct(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	p, err := h.svc.Product(id)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	// Produk nonaktif disembunyikan dari peran yang tidak mengelola produk.
	if u, _ := auth.UserFrom(r.Context()); !p.Active && !u.Role.Can(auth.PermProductManage) {
		writeServiceError(w, ErrNotFound)
		return
	}
	writeJSON(w, http.StatusOK, viewFor(r, p))
}

func (h *Handler) getByBarcode(w http.ResponseWriter, r *http.Request) {
	p, err := h.svc.ByBarcode(r.PathValue("code"))
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, viewFor(r, p))
}

func (h *Handler) updateProduct(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var in ProductPatch
	if !decode(w, r, &in) {
		return
	}
	if in.ChangesPrice() && !requirePerm(w, r, auth.PermPriceManage) {
		return
	}
	u, _ := auth.UserFrom(r.Context())
	p, err := h.svc.UpdateProduct(id, u.ID, in)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, viewFor(r, p))
}

func (h *Handler) setActive(active bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(w, r, "id")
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

// branchAllowed melaporkan apakah pengguna boleh mengakses data cabang itu; bila tidak, menjawab 403.
func branchAllowed(w http.ResponseWriter, r *http.Request, branchID int64) bool {
	u, _ := auth.UserFrom(r.Context())
	if u.Role == auth.RoleOwner || u.BranchID == branchID {
		return true
	}
	writeError(w, http.StatusForbidden, "tidak berwenang untuk cabang ini")
	return false
}

// listStock menampilkan stok cabang; low=true hanya yang di bawah batas minimum (peringatan stok menipis).
func (h *Handler) listStock(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok || !branchAllowed(w, r, id) {
		return
	}
	f, ok := listFilter(w, r)
	if !ok {
		return
	}
	f.LowOnly = r.URL.Query().Get("low") == "true"
	items, total, err := h.svc.Stock(id, f)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "total": total})
}

func (h *Handler) setMinimum(w http.ResponseWriter, r *http.Request) {
	branchID, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	productID, ok := pathID(w, r, "product_id")
	if !ok {
		return
	}
	var in struct {
		Minimum *int64 `json:"minimum"`
	}
	if !decode(w, r, &in) {
		return
	}
	if in.Minimum == nil {
		writeError(w, http.StatusBadRequest, "minimum wajib diisi")
		return
	}
	it, err := h.svc.SetMinimum(branchID, productID, *in.Minimum)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, it)
}

// requirePerm menjawab 403 bila pengguna tidak memegang hak perm.
func requirePerm(w http.ResponseWriter, r *http.Request, perm auth.Permission) bool {
	if u, _ := auth.UserFrom(r.Context()); !u.Role.Can(perm) {
		writeError(w, http.StatusForbidden, "peran tidak berwenang untuk aksi ini")
		return false
	}
	return true
}

// listFilter membaca q, category, limit, dan offset dari query string.
func listFilter(w http.ResponseWriter, r *http.Request) (ListFilter, bool) {
	q := r.URL.Query()
	f := ListFilter{Query: q.Get("q"), Category: q.Get("category"), Limit: defaultLimit}
	if v := q.Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > maxLimit {
			writeError(w, http.StatusBadRequest, "limit harus 1 sampai 200")
			return f, false
		}
		f.Limit = n
	}
	if v := q.Get("offset"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 {
			writeError(w, http.StatusBadRequest, "offset harus bilangan bulat 0 atau lebih")
			return f, false
		}
		f.Offset = n
	}
	return f, true
}

func pathID(w http.ResponseWriter, r *http.Request, name string) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue(name), 10, 64)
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
	case errors.Is(err, ErrNotFound), errors.Is(err, ErrBranchNotFound):
		writeError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, ErrSKUTaken), errors.Is(err, ErrBarcodeTaken):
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
