package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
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

func TestHealthHandler(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	rec := httptest.NewRecorder()
	healthHandler(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
}
