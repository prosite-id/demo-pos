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

// pragmaDSN dipasang lewat DSN agar berlaku di setiap koneksi pool, termasuk koneksi yang dibuka ulang.
const pragmaDSN = "_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)"

// Open membuka SQLite pada path berkas atau ":memory:". Foreign key dan busy_timeout aktif di
// setiap koneksi; berkas memakai mode WAL.
func Open(path string) (*sql.DB, error) {
	dsn := "file::memory:?" + pragmaDSN
	memori := path == ":memory:"
	if !memori {
		esc := strings.NewReplacer("%", "%25", "?", "%3f", "#", "%23").Replace(path)
		dsn = "file:" + esc + "?" + pragmaDSN + "&_pragma=journal_mode(WAL)"
	}
	conn, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	if memori {
		// Basis data memori hidup per koneksi, jadi pool dibatasi satu koneksi.
		conn.SetMaxOpenConns(1)
	}
	if err := conn.Ping(); err != nil {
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
