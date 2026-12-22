package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"app/db"
	"app/internal/audit"
	"app/internal/auth"
	"app/internal/branch"
	"app/internal/product"
	"app/internal/promo"
	"app/internal/purchase"
	"app/internal/report"
	"app/internal/sale"
	"app/internal/shift"
	"app/internal/stock"
)

func TestNewServerPunyaTimeout(t *testing.T) {
	s := newServer(":0", http.NewServeMux())
	if s.ReadHeaderTimeout <= 0 || s.ReadTimeout <= 0 || s.WriteTimeout <= 0 || s.IdleTimeout <= 0 {
		t.Fatal("semua timeout server harus diatur")
	}
	if s.MaxHeaderBytes <= 0 {
		t.Fatal("batas ukuran header harus diatur")
	}
}

func TestKonfigBackup(t *testing.T) {
	ambil := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

	dir, interval, simpan, err := konfigBackup(ambil(nil))
	if err != nil || dir != "" || interval != 24*time.Hour || simpan != 14 {
		t.Fatalf("bawaan salah: %q %v %d %v", dir, interval, simpan, err)
	}
	dir, interval, simpan, err = konfigBackup(ambil(map[string]string{"BACKUP_DIR": "/backup", "BACKUP_INTERVAL_HOURS": "6", "BACKUP_KEEP": "30"}))
	if err != nil || dir != "/backup" || interval != 6*time.Hour || simpan != 30 {
		t.Fatalf("nilai env salah: %q %v %d %v", dir, interval, simpan, err)
	}
	for _, m := range []map[string]string{
		{"BACKUP_INTERVAL_HOURS": "0"}, {"BACKUP_INTERVAL_HOURS": "abc"},
		{"BACKUP_KEEP": "0"}, {"BACKUP_KEEP": "-1"}, {"BACKUP_KEEP": "x"},
	} {
		if _, _, _, err := konfigBackup(ambil(m)); err == nil {
			t.Errorf("seharusnya ditolak: %v", m)
		}
	}
}

func TestHealthHandler(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	rec := httptest.NewRecorder()
	healthHandler(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
}

func TestMuxRoutes(t *testing.T) {
	conn, err := db.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if err := db.Migrate(conn); err != nil {
		t.Fatal(err)
	}
	svc, err := auth.NewService(auth.NewStore(conn), "0123456789abcdef0123456789abcdef")
	if err != nil {
		t.Fatal(err)
	}
	mux := newMux(svc, branch.NewService(branch.NewStore(conn)), product.NewService(product.NewStore(conn)),
		shift.NewService(shift.NewStore(conn)), sale.NewService(sale.NewStore(conn)), stock.NewService(stock.NewStore(conn)),
		purchase.NewService(purchase.NewStore(conn)), promo.NewService(promo.NewStore(conn)),
		report.NewService(report.NewStore(conn)), audit.NewService(audit.NewStore(conn)))
	for path, want := range map[string]int{
		"/healthz": http.StatusOK, "/api/auth/me": http.StatusUnauthorized, "/api/users": http.StatusUnauthorized,
		"/api/branches": http.StatusUnauthorized, "/api/registers/1": http.StatusUnauthorized,
		"/api/products": http.StatusUnauthorized, "/api/products/barcode/123": http.StatusUnauthorized,
		"/api/branches/1/stock": http.StatusUnauthorized, "/api/shifts/current": http.StatusUnauthorized,
		"/api/sales": http.StatusUnauthorized, "/api/sales/held": http.StatusUnauthorized, "/api/sales/1": http.StatusUnauthorized,
		"/api/stock/receipts": http.StatusUnauthorized, "/api/stock/opnames": http.StatusUnauthorized,
		"/api/stock/alerts": http.StatusUnauthorized,
		"/api/suppliers":    http.StatusUnauthorized, "/api/suppliers/1": http.StatusUnauthorized,
		"/api/purchases": http.StatusUnauthorized, "/api/purchases/1": http.StatusUnauthorized,
		"/api/promos": http.StatusUnauthorized, "/api/promos/active": http.StatusUnauthorized, "/api/promos/1": http.StatusUnauthorized,
		"/api/reports/sales": http.StatusUnauthorized, "/api/reports/sales/export": http.StatusUnauthorized,
		"/api/audit-logs": http.StatusUnauthorized,
	} {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != want {
			t.Errorf("%s: got %d, want %d", path, rec.Code, want)
		}
	}
}
