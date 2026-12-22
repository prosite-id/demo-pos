package report

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	"app/internal/auth"
)

// Handler memasang endpoint laporan. Laporan memuat HPP dan laba kotor, jadi hanya Owner (report.view).
type Handler struct {
	svc  *Service
	auth *auth.Handler
}

func NewHandler(svc *Service, authH *auth.Handler) *Handler { return &Handler{svc: svc, auth: authH} }

func (h *Handler) Register(mux *http.ServeMux) {
	mux.Handle("GET /api/reports/sales", h.auth.Require(auth.PermReportView, http.HandlerFunc(h.sales)))
	mux.Handle("GET /api/reports/sales/export", h.auth.Require(auth.PermReportView, http.HandlerFunc(h.export)))
}

// query membaca from, to, branch_id, dan group_by dari query string.
func query(w http.ResponseWriter, r *http.Request) (Query, bool) {
	v := r.URL.Query()
	q := Query{From: v.Get("from"), To: v.Get("to"), GroupBy: v.Get("group_by")}
	if s := v.Get("branch_id"); s != "" {
		n, err := strconv.ParseInt(s, 10, 64)
		if err != nil || n <= 0 {
			writeError(w, http.StatusBadRequest, "branch_id tidak valid")
			return Query{}, false
		}
		q.BranchID = n
	}
	return q, true
}

func (h *Handler) sales(w http.ResponseWriter, r *http.Request) {
	q, ok := query(w, r)
	if !ok {
		return
	}
	rep, err := h.svc.Sales(q)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, rep)
}

// export mengunduh laporan yang sama dengan /sales sebagai CSV (bawaan) atau xlsx lewat ?format=.
func (h *Handler) export(w http.ResponseWriter, r *http.Request) {
	q, ok := query(w, r)
	if !ok {
		return
	}
	format := r.URL.Query().Get("format")
	if format == "" {
		format = FormatCSV
	}
	if format != FormatCSV && format != FormatXLSX {
		writeError(w, http.StatusBadRequest, "format harus csv atau xlsx")
		return
	}
	rep, err := h.svc.Sales(q)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	var body []byte
	ctype := "text/csv; charset=utf-8"
	if format == FormatXLSX {
		body, err = rep.XLSX()
		ctype = "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
	} else {
		body, err = rep.CSV()
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "kesalahan server")
		return
	}
	// Nama berkas hanya dari tanggal yang sudah divalidasi, jadi aman untuk header.
	w.Header().Set("Content-Type", ctype)
	w.Header().Set("Content-Disposition", `attachment; filename="laporan-penjualan-`+rep.From+`_`+rep.To+`.`+format+`"`)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write(body)
}

func writeServiceError(w http.ResponseWriter, err error) {
	var ve ValidationError
	switch {
	case errors.As(err, &ve):
		writeError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, ErrBranchNotFound):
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
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}
