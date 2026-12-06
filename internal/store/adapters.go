package store

import (
	"database/sql"
	"errors"
	"time"
)

func (s *Store) CreateAdapter(a *Adapter) (int64, error) {
	now := time.Now()
	if a.Slug == "" {
		a.Slug = a.Name
	}
	res, err := s.db.Exec(`INSERT INTO custom_adapters(name, slug, description, script, enabled, created_at, updated_at)
		VALUES(?, ?, ?, ?, ?, ?, ?)`,
		a.Name, a.Slug, a.Description, a.Script, boolInt(a.Enabled), formatTime(now), formatTime(now))
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func (s *Store) UpdateAdapter(a *Adapter) error {
	res, err := s.db.Exec(`UPDATE custom_adapters SET name = ?, slug = ?, description = ?, script = ?,
		enabled = ?, updated_at = ? WHERE id = ?`,
		a.Name, a.Slug, a.Description, a.Script, boolInt(a.Enabled), formatTime(time.Now()), a.ID)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) GetAdapter(id int64) (*Adapter, error) {
	var a Adapter
	var enabled int
	var created, updated string
	err := s.db.QueryRow(`SELECT id, name, slug, description, script, enabled, created_at, updated_at
		FROM custom_adapters WHERE id = ?`, id).
		Scan(&a.ID, &a.Name, &a.Slug, &a.Description, &a.Script, &enabled, &created, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	a.Enabled = enabled != 0
	a.CreatedAt = parseTime(created)
	a.UpdatedAt = parseTime(updated)
	return &a, nil
}

func (s *Store) ListAdapters() ([]Adapter, error) {
	rows, err := s.db.Query(`SELECT id, name, slug, description, script, enabled, created_at, updated_at
		FROM custom_adapters ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Adapter
	for rows.Next() {
		var a Adapter
		var enabled int
		var created, updated string
		if err := rows.Scan(&a.ID, &a.Name, &a.Slug, &a.Description, &a.Script, &enabled, &created, &updated); err != nil {
			return nil, err
		}
		a.Enabled = enabled != 0
		a.CreatedAt = parseTime(created)
		a.UpdatedAt = parseTime(updated)
		out = append(out, a)
	}
	if out == nil {
		out = []Adapter{}
	}
	return out, rows.Err()
}

func (s *Store) DeleteAdapter(id int64) error {
	res, err := s.db.Exec("DELETE FROM custom_adapters WHERE id = ?", id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}
