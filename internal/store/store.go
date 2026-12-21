// Package store is the SQLite persistence layer (WAL, single writer connection).
package store

import (
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

var ErrNotFound = errors.New("not found")

// Store wraps the SQLite database.
type Store struct {
	db *sql.DB
}

type dbtx interface {
	Exec(query string, args ...any) (sql.Result, error)
	Query(query string, args ...any) (*sql.Rows, error)
	QueryRow(query string, args ...any) *sql.Row
}

// DefaultSettings are inserted on first run and merged into reads so new keys
// ship with sensible defaults without a migration.
var DefaultSettings = map[string]string{
	"store_name":               "TOKO",
	"legal_name":               "Nama Toko Anda",
	"tagline":                  "Katalog Produk Online",
	"wa_number":                "6281234567890",
	"wa_display":               "+62 812-3456-7890",
	"wa_greeting":              "Halo TOKO, saya ingin memesan produk berikut:",
	"wa_hours":                 "Senin–Sabtu, 09.00–17.00 WIB",
	"marketplace_name":         "Shopee",
	"marketplace_url":          "https://shopee.co.id/tokocontoh",
	"hero_eyebrow":             "Katalog Resmi · 2026",
	"hero_title":               "Produk Favorit, Siap Dipesan Hari Ini.",
	"hero_copy":                "Semua produk pilihan kami lengkap dengan harga, status stok, dan varian yang jelas. Pesan langsung via WhatsApp atau checkout aman di Shopee — tanpa perlu membuat akun.",
	"city":                     "Jakarta Selatan",
	"email":                    "halo@tokocontoh.id",
	"instagram_url":            "https://instagram.com/tokocontoh",
	"tiktok_url":               "https://tiktok.com/@tokocontoh",
	"seo_default_title":        "",
	"seo_default_description":  "",
	"analytics_retention_days": "90",
}

// SettingKeys lists editable settings in display order.
var SettingKeys = []string{
	"store_name", "legal_name", "tagline", "city", "email",
	"wa_number", "wa_display", "wa_greeting", "wa_hours",
	"marketplace_name", "marketplace_url",
	"hero_eyebrow", "hero_title", "hero_copy",
	"instagram_url", "tiktok_url",
	"seo_default_title", "seo_default_description",
	"analytics_retention_days",
}

// Open opens (and if needed creates) the SQLite database with WAL + busy timeout.
func Open(path string) (*Store, error) {
	if dir := filepath.Dir(path); dir != "." && dir != "" {
		if err := os.MkdirAll(dir, 0o750); err != nil {
			return nil, fmt.Errorf("create db dir: %w", err)
		}
	}
	dsn := "file:" + filepath.ToSlash(path) + "?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)&_pragma=synchronous(NORMAL)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	// One connection keeps writes serialised (no SQLITE_BUSY) and RAM low.
	db.SetMaxOpenConns(1)
	if err := db.Ping(); err != nil {
		db.Close()
		return nil, err
	}
	return &Store{db: db}, nil
}

func (s *Store) Close() error { return s.db.Close() }

// DB exposes the handle (used by the tracker for batched transactions).
func (s *Store) DB() *sql.DB { return s.db }

// Migrate applies embedded SQL migrations that have not been applied yet.
func (s *Store) Migrate(fsys fs.FS) error {
	if _, err := s.db.Exec(`CREATE TABLE IF NOT EXISTS schema_migrations (
		version TEXT PRIMARY KEY,
		applied_at TEXT NOT NULL DEFAULT (datetime('now'))
	)`); err != nil {
		return err
	}
	entries, err := fs.ReadDir(fsys, "migrations")
	if err != nil {
		return err
	}
	var names []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".sql") {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	for _, name := range names {
		var n int
		if err := s.db.QueryRow(`SELECT COUNT(*) FROM schema_migrations WHERE version = ?`, name).Scan(&n); err != nil {
			return err
		}
		if n > 0 {
			continue
		}
		body, err := fs.ReadFile(fsys, "migrations/"+name)
		if err != nil {
			return err
		}
		tx, err := s.db.Begin()
		if err != nil {
			return err
		}
		if _, err := tx.Exec(string(body)); err != nil {
			tx.Rollback()
			return fmt.Errorf("migration %s: %w", name, err)
		}
		if _, err := tx.Exec(`INSERT INTO schema_migrations(version) VALUES (?)`, name); err != nil {
			tx.Rollback()
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	return nil
}

// SeedDefaultSettings inserts default setting rows if they do not exist yet.
func (s *Store) SeedDefaultSettings() error {
	for k, v := range DefaultSettings {
		if _, err := s.db.Exec(`INSERT INTO settings(key, value) VALUES (?, ?) ON CONFLICT(key) DO NOTHING`, k, v); err != nil {
			return err
		}
	}
	return nil
}

// Settings returns all settings merged over defaults.
func (s *Store) Settings() (map[string]string, error) {
	out := make(map[string]string, len(DefaultSettings))
	for k, v := range DefaultSettings {
		out[k] = v
	}
	rows, err := s.db.Query(`SELECT key, value FROM settings`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return nil, err
		}
		out[k] = v
	}
	return out, rows.Err()
}

// SaveSettings upserts the given keys.
func (s *Store) SaveSettings(values map[string]string) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for k, v := range values {
		if _, err := tx.Exec(`INSERT INTO settings(key, value) VALUES (?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`, k, strings.TrimSpace(v)); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// Health pings the database.
func (s *Store) Health() error {
	var one int
	return s.db.QueryRow(`SELECT 1`).Scan(&one)
}

func nowUTC() string { return time.Now().UTC().Format("2006-01-02 15:04:05") }

func isUniqueErr(err error) bool {
	return err != nil && strings.Contains(err.Error(), "UNIQUE constraint failed")
}

// parseID converts a numeric string to int64 (0 when invalid).
func parseID(s string) int64 {
	n, _ := strconv.ParseInt(strings.TrimSpace(s), 10, 64)
	return n
}
