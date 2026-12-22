package main

import (
	"log"
	"net/http"
	"os"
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

// newMux merakit rute API; dipisah dari main agar bisa dites.
func newMux(svc *auth.Service, branches *branch.Service, products *product.Service, shifts *shift.Service, sales *sale.Service, stocks *stock.Service, purchases *purchase.Service, promos *promo.Service, reports *report.Service, audits *audit.Service) *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", healthHandler)
	authH := auth.NewHandler(svc)
	authH.Register(mux)
	branch.NewHandler(branches, authH).Register(mux)
	product.NewHandler(products, authH).Register(mux)
	shift.NewHandler(shifts, authH).Register(mux)
	sale.NewHandler(sales, authH).Register(mux)
	stock.NewHandler(stocks, authH).Register(mux)
	purchase.NewHandler(purchases, authH).Register(mux)
	promo.NewHandler(promos, authH).Register(mux)
	report.NewHandler(reports, authH).Register(mux)
	audit.NewHandler(audits, authH).Register(mux)
	return mux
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

	svc, err := auth.NewService(auth.NewStore(conn), os.Getenv("AUTH_SECRET"))
	if err != nil {
		log.Fatalf("konfigurasi auth: %v", err)
	}
	svc.SetClientIPHeader(os.Getenv("AUTH_CLIENT_IP_HEADER"))
	if name, pass := os.Getenv("AUTH_OWNER_USERNAME"), os.Getenv("AUTH_OWNER_PASSWORD"); name != "" {
		if err := svc.EnsureOwner(name, pass); err != nil {
			log.Fatalf("buat akun owner awal: %v", err)
		}
	}

	addr := ":" + env("PORT", "8080")
	log.Printf("POS Modern API di %s", addr)
	branches := branch.NewService(branch.NewStore(conn))
	products := product.NewService(product.NewStore(conn))
	shifts := shift.NewService(shift.NewStore(conn))
	sales := sale.NewService(sale.NewStore(conn))
	stocks := stock.NewService(stock.NewStore(conn))
	purchases := purchase.NewService(purchase.NewStore(conn))
	promos := promo.NewService(promo.NewStore(conn))
	reports := report.NewService(report.NewStore(conn))
	audits := audit.NewService(audit.NewStore(conn))
	log.Fatal(newServer(addr, newMux(svc, branches, products, shifts, sales, stocks, purchases, promos, reports, audits)).ListenAndServe())
}
