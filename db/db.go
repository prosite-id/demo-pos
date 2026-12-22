// Package db membuka basis data SQLite dan menjalankan migrasi skema.
package db

import (
	"database/sql"
	"embed"
	"fmt"
	"sort"
	"strings"

	_ "modernc.org/sqlite"
)

//go:embed migrations/*.sql
var migrasiFS embed.FS

// Open membuka SQLite pada dsn (path berkas atau ":memory:") dengan foreign key aktif.
func Open(dsn string) (*sql.DB, error) {
	conn, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	// Satu koneksi: pragma foreign_keys berlaku per koneksi, dan ":memory:" per koneksi.
	conn.SetMaxOpenConns(1)
	if _, err := conn.Exec("PRAGMA foreign_keys = ON"); err != nil {
		conn.Close()
		return nil, err
	}
	return conn, nil
}

// Migrate menjalankan migrasi yang belum tercatat di schema_migrations, berurutan menurut nama berkas.
func Migrate(conn *sql.DB) error {
	if _, err := conn.Exec(`CREATE TABLE IF NOT EXISTS schema_migrations (nama TEXT PRIMARY KEY)`); err != nil {
		return err
	}
	entri, err := migrasiFS.ReadDir("migrations")
	if err != nil {
		return err
	}
	var nama []string
	for _, e := range entri {
		if strings.HasSuffix(e.Name(), ".sql") {
			nama = append(nama, e.Name())
		}
	}
	sort.Strings(nama)

	for _, n := range nama {
		var ada int
		if err := conn.QueryRow(`SELECT COUNT(*) FROM schema_migrations WHERE nama = ?`, n).Scan(&ada); err != nil {
			return err
		}
		if ada > 0 {
			continue
		}
		isi, err := migrasiFS.ReadFile("migrations/" + n)
		if err != nil {
			return err
		}
		tx, err := conn.Begin()
		if err != nil {
			return err
		}
		if _, err := tx.Exec(string(isi)); err != nil {
			tx.Rollback()
			return fmt.Errorf("migrasi %s: %w", n, err)
		}
		if _, err := tx.Exec(`INSERT INTO schema_migrations (nama) VALUES (?)`, n); err != nil {
			tx.Rollback()
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	return nil
}
