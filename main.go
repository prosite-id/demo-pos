package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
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

// konfigBackup membaca BACKUP_DIR (kosong = backup mati), BACKUP_INTERVAL_HOURS (bawaan 24)
// dan BACKUP_KEEP (bawaan 14). Nilai yang salah ditolak agar backup tidak mati diam-diam.
func konfigBackup(getenv func(string) string) (dir string, interval time.Duration, simpan int, err error) {
	dir = getenv("BACKUP_DIR")
	jam, simpan := 24, 14
	if v := getenv("BACKUP_INTERVAL_HOURS"); v != "" {
		if jam, err = strconv.Atoi(v); err != nil || jam < 1 {
			return "", 0, 0, fmt.Errorf("BACKUP_INTERVAL_HOURS harus bilangan bulat >= 1, dapat %q", v)
		}
	}
	if v := getenv("BACKUP_KEEP"); v != "" {
		if simpan, err = strconv.Atoi(v); err != nil || simpan < 1 {
			return "", 0, 0, fmt.Errorf("BACKUP_KEEP harus bilangan bulat >= 1, dapat %q", v)
		}
	}
	return dir, time.Duration(jam) * time.Hour, simpan, nil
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
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	backupDir, backupInterval, backupKeep, err := konfigBackup(os.Getenv)
	if err != nil {
		return err
	}
	conn, err := db.Open(env("DB_PATH", "pos.db"))
	if err != nil {
		return err
	}
	defer conn.Close()
	if err := db.Migrate(conn); err != nil {
		return err
	}
	// SIGTERM dikirim `docker stop`/systemd; menutup dengan rapi menjaga WAL SQLite tetap utuh.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	svc, err := auth.NewService(auth.NewStore(conn), os.Getenv("AUTH_SECRET"))
	if err != nil {
		return fmt.Errorf("konfigurasi auth: %w", err)
	}
	svc.SetClientIPHeader(os.Getenv("AUTH_CLIENT_IP_HEADER"))
	if name, pass := os.Getenv("AUTH_OWNER_USERNAME"), os.Getenv("AUTH_OWNER_PASSWORD"); name != "" {
		if err := svc.EnsureOwner(name, pass); err != nil {
			return fmt.Errorf("buat akun owner awal: %w", err)
		}
	}

	if backupDir != "" {
		backupSelesai := make(chan struct{})
		go func() {
			defer close(backupSelesai)
			db.JalankanBackup(ctx, conn, backupDir, backupInterval, backupKeep, log.Printf)
		}()
		// Dijalankan sebelum conn.Close (defer berlaku LIFO) agar backup yang sedang jalan tidak terputus.
		defer func() { stop(); <-backupSelesai }()
	} else {
		log.Print("BACKUP_DIR kosong: backup otomatis nonaktif")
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
	srv := newServer(addr, newMux(svc, branches, products, shifts, sales, stocks, purchases, promos, reports, audits))

	galat := make(chan error, 1)
	go func() { galat <- srv.ListenAndServe() }()
	select {
	case err := <-galat:
		return err
	case <-ctx.Done():
	}
	log.Print("sinyal berhenti diterima, menutup server")
	// Beri permintaan yang sedang berjalan (mis. transaksi) waktu selesai sebelum basis data ditutup.
	tutup, batal := context.WithTimeout(context.Background(), 20*time.Second)
	defer batal()
	if err := srv.Shutdown(tutup); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
