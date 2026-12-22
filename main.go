package main

import (
	"log"
	"net/http"
	"os"
	"time"

	"app/db"
)

func healthHandler(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte("ok"))
}

func env(nama, bawaan string) string {
	if v := os.Getenv(nama); v != "" {
		return v
	}
	return bawaan
}

// newServer membangun http.Server dengan timeout dan batas header agar tahan slowloris.
func newServer(addr string, h http.Handler) *http.Server {
	return &http.Server{
		Addr:              addr,
		Handler:           h,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    1 << 16,
	}
}

func main() {
	conn, err := db.Open(env("DB_PATH", "pos.db"))
	if err != nil {
		log.Fatal(err)
	}
	defer conn.Close()
	if err := db.Migrate(conn); err != nil {
		log.Fatal(err)
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", healthHandler)
	addr := ":" + env("PORT", "8080")
	log.Printf("POS Modern API di %s", addr)
	log.Fatal(newServer(addr, mux).ListenAndServe())
}
