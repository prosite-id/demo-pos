package main

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"app/internal/auth"
)

func TestHealthHandler(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	rec := httptest.NewRecorder()
	healthHandler(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
}

func TestMuxRoutes(t *testing.T) {
	store, _ := auth.NewStore("")
	svc, err := auth.NewService(store, "0123456789abcdef0123456789abcdef")
	if err != nil {
		t.Fatal(err)
	}
	mux := newMux(svc)
	for path, want := range map[string]int{"/healthz": http.StatusOK, "/api/auth/me": http.StatusUnauthorized, "/api/users": http.StatusUnauthorized} {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != want {
			t.Errorf("%s: got %d, want %d", path, rec.Code, want)
		}
	}
}
