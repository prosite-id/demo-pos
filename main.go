package main

import (
	"log"
	"net/http"
	"os"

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
	log.Fatal(http.ListenAndServe(addr, mux))
}
