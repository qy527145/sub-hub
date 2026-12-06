package store

import (
	"database/sql"
	"errors"
	"time"

	"golang.org/x/crypto/bcrypt"
)

func (s *Store) GetAdminByUsername(username string) (*AdminUser, error) {
	var u AdminUser
	var mustChange int
	var created string
	err := s.db.QueryRow(
		"SELECT id, username, password_hash, must_change_password, created_at FROM admin_users WHERE username = ?",
		username,
	).Scan(&u.ID, &u.Username, &u.PasswordHash, &mustChange, &created)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	u.MustChangePassword = mustChange != 0
	u.CreatedAt = parseTime(created)
	return &u, nil
}

func (s *Store) GetAdminByID(id int64) (*AdminUser, error) {
	var u AdminUser
	var mustChange int
	var created string
	err := s.db.QueryRow(
		"SELECT id, username, password_hash, must_change_password, created_at FROM admin_users WHERE id = ?", id,
	).Scan(&u.ID, &u.Username, &u.PasswordHash, &mustChange, &created)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	u.MustChangePassword = mustChange != 0
	u.CreatedAt = parseTime(created)
	return &u, nil
}

func (s *Store) CheckPassword(id int64, password string) bool {
	var hash string
	if err := s.db.QueryRow("SELECT password_hash FROM admin_users WHERE id = ?", id).Scan(&hash); err != nil {
		return false
	}
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) == nil
}

func (s *Store) SetPassword(id int64, password string) error {
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(
		"UPDATE admin_users SET password_hash = ?, must_change_password = 0 WHERE id = ?",
		string(hash), id,
	)
	return err
}

func (s *Store) CreateSession(userID int64, ttl time.Duration) (string, error) {
	token := RandomToken(32)
	now := time.Now().UTC().Truncate(time.Second)
	_, err := s.db.Exec(
		"INSERT INTO sessions(token_hash, user_id, expires_at, created_at, last_seen_at) VALUES(?, ?, ?, ?, ?)",
		HashToken(token), userID, formatTime(now.Add(ttl)), formatTime(now), formatTime(now),
	)
	if err != nil {
		return "", err
	}
	return token, nil
}

// SessionUser resolves a session token and refreshes last_seen_at.
func (s *Store) SessionUser(token string) (*AdminUser, error) {
	if token == "" {
		return nil, ErrNotFound
	}
	var userID int64
	var expires string
	err := s.db.QueryRow(
		"SELECT user_id, expires_at FROM sessions WHERE token_hash = ?",
		HashToken(token),
	).Scan(&userID, &expires)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if parseTime(expires).Before(time.Now()) {
		s.DeleteSession(token)
		return nil, ErrNotFound
	}
	now := formatTime(time.Now())
	s.db.Exec("UPDATE sessions SET last_seen_at = ? WHERE token_hash = ?", now, HashToken(token))
	return s.GetAdminByID(userID)
}

func (s *Store) DeleteSession(token string) {
	s.db.Exec("DELETE FROM sessions WHERE token_hash = ?", HashToken(token))
}

func (s *Store) DeleteExpiredSessions() {
	s.db.Exec("DELETE FROM sessions WHERE expires_at < ?", formatTime(time.Now()))
}

func (s *Store) DeleteUserSessions(userID int64, exceptToken string) {
	if exceptToken != "" {
		s.db.Exec("DELETE FROM sessions WHERE user_id = ? AND token_hash <> ?", userID, HashToken(exceptToken))
		return
	}
	s.db.Exec("DELETE FROM sessions WHERE user_id = ?", userID)
}

func (s *Store) GetSetting(key, fallback string) string {
	var value string
	if err := s.db.QueryRow("SELECT value FROM settings WHERE key = ?", key).Scan(&value); err != nil {
		return fallback
	}
	return value
}

func (s *Store) GetSettings() (map[string]string, error) {
	rows, err := s.db.Query("SELECT key, value FROM settings")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return nil, err
		}
		out[k] = v
	}
	return out, rows.Err()
}

func (s *Store) SetSetting(key, value string) error {
	_, err := s.db.Exec(
		"INSERT INTO settings(key, value) VALUES(?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value",
		key, value,
	)
	return err
}

func (s *Store) UpdateSettings(values map[string]string) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for k, v := range values {
		if _, err := tx.Exec(
			"INSERT INTO settings(key, value) VALUES(?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value",
			k, v,
		); err != nil {
			return err
		}
	}
	return tx.Commit()
}
