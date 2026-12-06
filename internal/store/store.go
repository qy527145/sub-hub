package store

import (
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"
	_ "modernc.org/sqlite"
)

// Store owns the SQLite database. All times are stored as RFC3339 UTC
// strings so the file stays readable and portable.
type Store struct {
	db   *sql.DB
	path string
}

func Open(path string) (*Store, error) {
	if path == "" {
		path = "data/subhub.db"
	}
	if path != ":memory:" && !strings.Contains(path, "mode=memory") {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return nil, fmt.Errorf("create data dir: %w", err)
		}
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	// A single pooled connection keeps per-connection PRAGMAs (notably
	// foreign_keys) in effect and avoids SQLite write-lock contention. SubHub
	// is a single-operator app; request-level concurrency is not DB-bound.
	db.SetMaxOpenConns(1)
	db.SetConnMaxLifetime(0)

	stmts := []string{
		"PRAGMA foreign_keys = ON",
		"PRAGMA busy_timeout = 5000",
		"PRAGMA synchronous = NORMAL",
	}
	if path != ":memory:" && !strings.Contains(path, "mode=memory") {
		stmts = append(stmts, "PRAGMA journal_mode = WAL")
	}
	for _, stmt := range stmts {
		if _, err := db.Exec(stmt); err != nil {
			db.Close()
			return nil, fmt.Errorf("%s: %w", stmt, err)
		}
	}

	s := &Store{db: db, path: path}
	if err := s.migrate(); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) Close() error { return s.db.Close() }

func (s *Store) DB() *sql.DB { return s.db }

func (s *Store) Path() string { return s.path }

func (s *Store) migrate() error {
	var version int
	if err := s.db.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
		return err
	}
	migrations := []struct {
		version int
		stmts   []string
	}{
		{1, []string{schemaV1}},
		{2, []string{
			"ALTER TABLE upstreams ADD COLUMN api_config TEXT NOT NULL DEFAULT '{}'",
			"ALTER TABLE upstreams ADD COLUMN api_status TEXT NOT NULL DEFAULT '{}'",
			"ALTER TABLE upstreams ADD COLUMN api_secrets TEXT NOT NULL DEFAULT ''",
		}},
	}
	for _, m := range migrations {
		if version >= m.version {
			continue
		}
		tx, err := s.db.Begin()
		if err != nil {
			return err
		}
		for _, stmt := range m.stmts {
			if _, err := tx.Exec(stmt); err != nil {
				tx.Rollback()
				return fmt.Errorf("migration %d: %w", m.version, err)
			}
		}
		if _, err := tx.Exec(fmt.Sprintf("PRAGMA user_version = %d", m.version)); err != nil {
			tx.Rollback()
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	for key, value := range defaultSettings {
		if _, err := s.db.Exec("INSERT OR IGNORE INTO settings(key, value) VALUES(?, ?)", key, value); err != nil {
			return err
		}
	}
	return nil
}

const schemaV1 = `
CREATE TABLE IF NOT EXISTS admin_users (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	username TEXT NOT NULL UNIQUE,
	password_hash TEXT NOT NULL,
	must_change_password INTEGER NOT NULL DEFAULT 0,
	created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS sessions (
	token_hash TEXT PRIMARY KEY,
	user_id INTEGER NOT NULL REFERENCES admin_users(id) ON DELETE CASCADE,
	expires_at TEXT NOT NULL,
	created_at TEXT NOT NULL,
	last_seen_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_sessions_expires ON sessions(expires_at);

CREATE TABLE IF NOT EXISTS custom_adapters (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	name TEXT NOT NULL,
	slug TEXT NOT NULL UNIQUE,
	description TEXT NOT NULL DEFAULT '',
	script TEXT NOT NULL,
	enabled INTEGER NOT NULL DEFAULT 1,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS upstreams (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	name TEXT NOT NULL,
	url TEXT NOT NULL DEFAULT '',
	fallback_urls TEXT NOT NULL DEFAULT '[]',
	source TEXT NOT NULL DEFAULT 'url',
	content TEXT NOT NULL DEFAULT '',
	format TEXT NOT NULL DEFAULT 'auto',
	adapter_id INTEGER REFERENCES custom_adapters(id) ON DELETE SET NULL,
	enabled INTEGER NOT NULL DEFAULT 1,
	user_agent TEXT NOT NULL DEFAULT '',
	headers TEXT NOT NULL DEFAULT '{}',
	proxy_url TEXT NOT NULL DEFAULT '',
	insecure INTEGER NOT NULL DEFAULT 0,
	refresh_interval INTEGER NOT NULL DEFAULT 3600,
	sort_order INTEGER NOT NULL DEFAULT 0,
	notes TEXT NOT NULL DEFAULT '',
	cache_body TEXT NOT NULL DEFAULT '',
	cache_content_type TEXT NOT NULL DEFAULT '',
	cache_etag TEXT NOT NULL DEFAULT '',
	cache_last_modified TEXT NOT NULL DEFAULT '',
	cache_nodes TEXT NOT NULL DEFAULT '[]',
	node_count INTEGER NOT NULL DEFAULT 0,
	last_fetched_at TEXT,
	last_error TEXT NOT NULL DEFAULT '',
	last_status INTEGER NOT NULL DEFAULT 0,
	last_format TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_upstreams_sort ON upstreams(sort_order, id);

CREATE TABLE IF NOT EXISTS profiles (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	name TEXT NOT NULL,
	slug TEXT NOT NULL UNIQUE,
	description TEXT NOT NULL DEFAULT '',
	upstream_ids TEXT NOT NULL DEFAULT '[]',
	include_regex TEXT NOT NULL DEFAULT '',
	exclude_regex TEXT NOT NULL DEFAULT '',
	include_types TEXT NOT NULL DEFAULT '[]',
	exclude_types TEXT NOT NULL DEFAULT '[]',
	rename_rules TEXT NOT NULL DEFAULT '[]',
	prefix TEXT NOT NULL DEFAULT '',
	dedupe INTEGER NOT NULL DEFAULT 1,
	target TEXT NOT NULL DEFAULT 'auto',
	token TEXT NOT NULL UNIQUE,
	enabled INTEGER NOT NULL DEFAULT 1,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_profiles_token ON profiles(token);

CREATE TABLE IF NOT EXISTS recipients (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	profile_id INTEGER NOT NULL REFERENCES profiles(id) ON DELETE RESTRICT,
	name TEXT NOT NULL,
	token TEXT NOT NULL UNIQUE,
	report_key TEXT NOT NULL UNIQUE,
	enabled INTEGER NOT NULL DEFAULT 1,
	quota_bytes INTEGER NOT NULL DEFAULT 0,
	used_bytes INTEGER NOT NULL DEFAULT 0,
	reset_period TEXT NOT NULL DEFAULT 'none',
	last_reset_at TEXT NOT NULL,
	expires_at TEXT,
	note TEXT NOT NULL DEFAULT '',
	access_count INTEGER NOT NULL DEFAULT 0,
	delivered_bytes INTEGER NOT NULL DEFAULT 0,
	last_access_at TEXT,
	last_ip TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_recipients_token ON recipients(token);
CREATE INDEX IF NOT EXISTS idx_recipients_report ON recipients(report_key);
CREATE INDEX IF NOT EXISTS idx_recipients_profile ON recipients(profile_id);

CREATE TABLE IF NOT EXISTS plans (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	name TEXT NOT NULL,
	price_cents INTEGER NOT NULL DEFAULT 0,
	currency TEXT NOT NULL DEFAULT 'CNY',
	quota_bytes INTEGER NOT NULL DEFAULT 0,
	duration_days INTEGER NOT NULL DEFAULT 30,
	reset_period TEXT NOT NULL DEFAULT 'none',
	description TEXT NOT NULL DEFAULT '',
	enabled INTEGER NOT NULL DEFAULT 1,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS orders (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	recipient_id INTEGER NOT NULL DEFAULT 0,
	recipient_name TEXT NOT NULL DEFAULT '',
	plan_id INTEGER REFERENCES plans(id) ON DELETE SET NULL,
	plan_name TEXT NOT NULL DEFAULT '',
	amount_cents INTEGER NOT NULL DEFAULT 0,
	currency TEXT NOT NULL DEFAULT 'CNY',
	status TEXT NOT NULL DEFAULT 'paid',
	note TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	paid_at TEXT
);
CREATE INDEX IF NOT EXISTS idx_orders_created ON orders(created_at);

CREATE TABLE IF NOT EXISTS usage_daily (
	day TEXT NOT NULL,
	recipient_id INTEGER NOT NULL DEFAULT 0,
	traffic_bytes INTEGER NOT NULL DEFAULT 0,
	delivered_bytes INTEGER NOT NULL DEFAULT 0,
	requests INTEGER NOT NULL DEFAULT 0,
	PRIMARY KEY(day, recipient_id)
);
CREATE INDEX IF NOT EXISTS idx_usage_day ON usage_daily(day);

CREATE TABLE IF NOT EXISTS access_logs (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	recipient_id INTEGER,
	recipient_name TEXT NOT NULL DEFAULT '',
	profile_id INTEGER NOT NULL DEFAULT 0,
	profile_name TEXT NOT NULL DEFAULT '',
	ip TEXT NOT NULL DEFAULT '',
	user_agent TEXT NOT NULL DEFAULT '',
	format TEXT NOT NULL DEFAULT '',
	status INTEGER NOT NULL DEFAULT 0,
	bytes INTEGER NOT NULL DEFAULT 0,
	created_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_access_created ON access_logs(created_at);

CREATE TABLE IF NOT EXISTS traffic_reports (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	recipient_id INTEGER NOT NULL DEFAULT 0,
	recipient_name TEXT NOT NULL DEFAULT '',
	upload_bytes INTEGER NOT NULL DEFAULT 0,
	download_bytes INTEGER NOT NULL DEFAULT 0,
	source TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_traffic_created ON traffic_reports(created_at);

CREATE TABLE IF NOT EXISTS settings (
	key TEXT PRIMARY KEY,
	value TEXT NOT NULL DEFAULT ''
);
`

var defaultSettings = map[string]string{
	"site_name":           "SubHub",
	"public_base_url":     "",
	"default_user_agent":  "clash-verge/v2.0.0",
	"upstream_timeout":    "20",
	"http_proxy":          "",
	"auto_refresh":        "1",
	"refresh_interval":    "3600",
	"currency":            "CNY",
	"sub_update_interval": "24",
}

var ErrNotFound = errors.New("not found")
var ErrConflict = errors.New("conflict")

// EnsureAdmin creates the first admin account when none exists. It reports
// whether an account was created. Existing accounts are never modified.
func (s *Store) EnsureAdmin(username, password string) (bool, error) {
	if username == "" {
		username = "admin"
	}
	if password == "" {
		password = "admin123"
	}
	var count int
	if err := s.db.QueryRow("SELECT COUNT(*) FROM admin_users").Scan(&count); err != nil {
		return false, err
	}
	if count > 0 {
		return false, nil
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return false, err
	}
	mustChange := 0
	if password == "admin123" {
		mustChange = 1
	}
	_, err = s.db.Exec(
		"INSERT INTO admin_users(username, password_hash, must_change_password, created_at) VALUES(?, ?, ?, ?)",
		username, string(hash), mustChange, formatTime(time.Now()),
	)
	if err != nil {
		return false, err
	}
	return true, nil
}

func RandomToken(bytes int) string {
	if bytes <= 0 {
		bytes = 24
	}
	b := make([]byte, bytes)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

func HashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func formatTime(t time.Time) string {
	return t.UTC().Truncate(time.Second).Format(time.RFC3339)
}

func parseTime(s string) time.Time {
	t, _ := time.Parse(time.RFC3339, s)
	return t.UTC()
}

func nullTime(t *time.Time) any {
	if t == nil {
		return nil
	}
	return formatTime(*t)
}

func scanNullTime(ns sql.NullString) *time.Time {
	if !ns.Valid || ns.String == "" {
		return nil
	}
	t := parseTime(ns.String)
	return &t
}

func boolInt(v bool) int {
	if v {
		return 1
	}
	return 0
}

func jsonString(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return "null"
	}
	return string(b)
}

func jsonArray[T any](raw string) []T {
	if raw == "" {
		return []T{}
	}
	var v []T
	if err := json.Unmarshal([]byte(raw), &v); err != nil || v == nil {
		return []T{}
	}
	return v
}

func jsonMap(raw string) map[string]string {
	if raw == "" {
		return map[string]string{}
	}
	var v map[string]string
	if err := json.Unmarshal([]byte(raw), &v); err != nil || v == nil {
		return map[string]string{}
	}
	return v
}

func today() string {
	return time.Now().UTC().Format("2006-01-02")
}
