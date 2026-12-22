package main

import (
	"log"
	"net/http"
	"os"

	"app/internal/auth"
)

func healthHandler(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte("ok"))
}

// newMux merakit rute API; dipisah dari main agar bisa dites.
func newMux(svc *auth.Service) *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", healthHandler)
	auth.NewHandler(svc).Register(mux)
	return mux
}

func main() {
	store, err := auth.NewStore(os.Getenv("AUTH_USERS_FILE"))
	if err != nil {
		log.Fatalf("buka penyimpanan pengguna: %v", err)
	}
	svc, err := auth.NewService(store, os.Getenv("AUTH_SECRET"))
	if err != nil {
		log.Fatalf("konfigurasi auth: %v", err)
	}
	if name, pass := os.Getenv("AUTH_OWNER_USERNAME"), os.Getenv("AUTH_OWNER_PASSWORD"); name != "" {
		if err := svc.EnsureOwner(name, pass); err != nil {
			log.Fatalf("buat akun owner awal: %v", err)
		}
	}
	addr := ":" + envOr("PORT", "8080")
	log.Printf("API mendengarkan di %s", addr)
	log.Fatal(http.ListenAndServe(addr, newMux(svc)))
}

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}
