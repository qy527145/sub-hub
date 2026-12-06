package store

import (
	"database/sql"
	"errors"
	"time"
)

const planColumns = `id, name, price_cents, currency, quota_bytes, duration_days, reset_period,
	description, enabled, created_at, updated_at`

func scanPlan(sc interface{ Scan(...any) error }) (*Plan, error) {
	var p Plan
	var enabled int
	var created, updated string
	err := sc.Scan(&p.ID, &p.Name, &p.PriceCents, &p.Currency, &p.QuotaBytes, &p.DurationDays,
		&p.ResetPeriod, &p.Description, &enabled, &created, &updated)
	if err != nil {
		return nil, err
	}
	p.Enabled = enabled != 0
	p.CreatedAt = parseTime(created)
	p.UpdatedAt = parseTime(updated)
	return &p, nil
}

func (s *Store) CreatePlan(p *Plan) (int64, error) {
	now := time.Now()
	if p.Currency == "" {
		p.Currency = "CNY"
	}
	if p.ResetPeriod == "" {
		p.ResetPeriod = "none"
	}
	res, err := s.db.Exec(`INSERT INTO plans(name, price_cents, currency, quota_bytes, duration_days,
		reset_period, description, enabled, created_at, updated_at) VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		p.Name, p.PriceCents, p.Currency, p.QuotaBytes, p.DurationDays, p.ResetPeriod, p.Description,
		boolInt(p.Enabled), formatTime(now), formatTime(now))
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func (s *Store) UpdatePlan(p *Plan) error {
	if p.ResetPeriod == "" {
		p.ResetPeriod = "none"
	}
	res, err := s.db.Exec(`UPDATE plans SET name = ?, price_cents = ?, currency = ?, quota_bytes = ?,
		duration_days = ?, reset_period = ?, description = ?, enabled = ?, updated_at = ? WHERE id = ?`,
		p.Name, p.PriceCents, p.Currency, p.QuotaBytes, p.DurationDays, p.ResetPeriod, p.Description,
		boolInt(p.Enabled), formatTime(time.Now()), p.ID)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) GetPlan(id int64) (*Plan, error) {
	row := s.db.QueryRow("SELECT "+planColumns+" FROM plans WHERE id = ?", id)
	p, err := scanPlan(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return p, err
}

func (s *Store) ListPlans() ([]Plan, error) {
	rows, err := s.db.Query("SELECT " + planColumns + " FROM plans ORDER BY price_cents, id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Plan
	for rows.Next() {
		p, err := scanPlan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *p)
	}
	if out == nil {
		out = []Plan{}
	}
	return out, rows.Err()
}

func (s *Store) DeletePlan(id int64) error {
	res, err := s.db.Exec("DELETE FROM plans WHERE id = ?", id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}
