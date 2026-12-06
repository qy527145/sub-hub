package store

import (
	"database/sql"
	"errors"
	"strings"
	"time"
)

const recipientColumns = `r.id, r.profile_id, COALESCE(p.name, ''), r.name, r.token, r.report_key, r.enabled,
	r.quota_bytes, r.used_bytes, r.reset_period, r.last_reset_at, r.expires_at, r.note, r.access_count,
	r.delivered_bytes, r.last_access_at, r.last_ip, r.created_at, r.updated_at`

func scanRecipient(sc interface{ Scan(...any) error }) (*Recipient, error) {
	var r Recipient
	var enabled int
	var lastReset, created, updated string
	var expires, lastAccess sql.NullString
	err := sc.Scan(
		&r.ID, &r.ProfileID, &r.ProfileName, &r.Name, &r.Token, &r.ReportKey, &enabled,
		&r.QuotaBytes, &r.UsedBytes, &r.ResetPeriod, &lastReset, &expires, &r.Note, &r.AccessCount,
		&r.DeliveredBytes, &lastAccess, &r.LastIP, &created, &updated,
	)
	if err != nil {
		return nil, err
	}
	r.Enabled = enabled != 0
	r.LastResetAt = parseTime(lastReset)
	r.ExpiresAt = scanNullTime(expires)
	r.LastAccessAt = scanNullTime(lastAccess)
	r.CreatedAt = parseTime(created)
	r.UpdatedAt = parseTime(updated)
	return &r, nil
}

func (s *Store) CreateRecipient(r *Recipient) (int64, error) {
	now := time.Now()
	if r.Token == "" {
		r.Token = RandomToken(24)
	}
	if r.ReportKey == "" {
		r.ReportKey = RandomToken(20)
	}
	if r.ResetPeriod == "" {
		r.ResetPeriod = "none"
	}
	if r.LastResetAt.IsZero() {
		r.LastResetAt = now
	}
	res, err := s.db.Exec(`INSERT INTO recipients(
		profile_id, name, token, report_key, enabled, quota_bytes, used_bytes, reset_period,
		last_reset_at, expires_at, note, created_at, updated_at
	) VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		r.ProfileID, r.Name, r.Token, r.ReportKey, boolInt(r.Enabled), r.QuotaBytes, r.UsedBytes,
		r.ResetPeriod, formatTime(r.LastResetAt), nullTime(r.ExpiresAt), r.Note,
		formatTime(now), formatTime(now),
	)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func (s *Store) UpdateRecipient(r *Recipient) error {
	res, err := s.db.Exec(`UPDATE recipients SET
		profile_id = ?, name = ?, enabled = ?, quota_bytes = ?, reset_period = ?, expires_at = ?,
		note = ?, updated_at = ? WHERE id = ?`,
		r.ProfileID, r.Name, boolInt(r.Enabled), r.QuotaBytes, r.ResetPeriod, nullTime(r.ExpiresAt),
		r.Note, formatTime(time.Now()), r.ID,
	)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) GetRecipient(id int64) (*Recipient, error) {
	row := s.db.QueryRow(`SELECT `+recipientColumns+` FROM recipients r
		LEFT JOIN profiles p ON p.id = r.profile_id WHERE r.id = ?`, id)
	r, err := scanRecipient(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return r, err
}

func (s *Store) GetRecipientByToken(token string) (*Recipient, error) {
	row := s.db.QueryRow(`SELECT `+recipientColumns+` FROM recipients r
		LEFT JOIN profiles p ON p.id = r.profile_id WHERE r.token = ?`, token)
	r, err := scanRecipient(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return r, err
}

func (s *Store) GetRecipientByReportKey(key string) (*Recipient, error) {
	row := s.db.QueryRow(`SELECT `+recipientColumns+` FROM recipients r
		LEFT JOIN profiles p ON p.id = r.profile_id WHERE r.report_key = ?`, key)
	r, err := scanRecipient(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return r, err
}

func (s *Store) ListRecipients() ([]Recipient, error) {
	rows, err := s.db.Query(`SELECT ` + recipientColumns + ` FROM recipients r
		LEFT JOIN profiles p ON p.id = r.profile_id ORDER BY r.id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Recipient
	for rows.Next() {
		r, err := scanRecipient(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *r)
	}
	if out == nil {
		out = []Recipient{}
	}
	return out, rows.Err()
}

func (s *Store) DeleteRecipient(id int64) error {
	res, err := s.db.Exec("DELETE FROM recipients WHERE id = ?", id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) RotateRecipientKeys(id int64) (token, reportKey string, err error) {
	token = RandomToken(24)
	reportKey = RandomToken(20)
	_, err = s.db.Exec(`UPDATE recipients SET token = ?, report_key = ?, updated_at = ? WHERE id = ?`,
		token, reportKey, formatTime(time.Now()), id)
	return
}

func (s *Store) ResetRecipientTraffic(id int64) error {
	_, err := s.db.Exec(`UPDATE recipients SET used_bytes = 0, last_reset_at = ?, updated_at = ? WHERE id = ?`,
		formatTime(time.Now()), formatTime(time.Now()), id)
	return err
}

// ApplyPlan assigns a plan to a recipient, resets the usage window, extends the
// expiry from max(now, current expiry), and records a paid order in one
// transaction. It is used for both initial issue and renewal.
func (s *Store) ApplyPlan(recipientID int64, plan *Plan, note string) (*Order, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	var name string
	var expires sql.NullString
	err = tx.QueryRow("SELECT name, expires_at FROM recipients WHERE id = ?", recipientID).Scan(&name, &expires)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}

	now := time.Now().UTC().Truncate(time.Second)
	base := now
	if old := scanNullTime(expires); old != nil && old.After(now) {
		base = *old
	}
	var newExpiry *time.Time
	if plan.DurationDays > 0 {
		t := base.AddDate(0, 0, plan.DurationDays)
		newExpiry = &t
	}

	if _, err := tx.Exec(`UPDATE recipients SET quota_bytes = ?, used_bytes = 0, reset_period = ?,
		last_reset_at = ?, expires_at = ?, enabled = 1, updated_at = ? WHERE id = ?`,
		plan.QuotaBytes, plan.ResetPeriod, formatTime(now), nullTime(newExpiry), formatTime(now), recipientID,
	); err != nil {
		return nil, err
	}

	planID := plan.ID
	res, err := tx.Exec(`INSERT INTO orders(recipient_id, recipient_name, plan_id, plan_name, amount_cents,
		currency, status, note, created_at, paid_at) VALUES(?, ?, ?, ?, ?, ?, 'paid', ?, ?, ?)`,
		recipientID, name, planID, plan.Name, plan.PriceCents, plan.Currency, note,
		formatTime(now), formatTime(now))
	if err != nil {
		return nil, err
	}
	orderID, _ := res.LastInsertId()
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	order := &Order{
		ID: orderID, RecipientID: recipientID, RecipientName: name, PlanID: &planID, PlanName: plan.Name,
		AmountCents: plan.PriceCents, Currency: plan.Currency, Status: "paid", Note: note,
		CreatedAt: now, PaidAt: &now,
	}
	return order, nil
}

// AddTraffic atomically adds reported upload/download bytes to a recipient,
// keeps daily aggregates, and appends an audit row.
func (s *Store) AddTraffic(recipient *Recipient, upload, download int64, source string) error {
	if upload < 0 {
		upload = 0
	}
	if download < 0 {
		download = 0
	}
	total := upload + download
	now := time.Now().UTC()
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec("UPDATE recipients SET used_bytes = used_bytes + ?, updated_at = ? WHERE id = ?",
		total, formatTime(now), recipient.ID); err != nil {
		return err
	}
	if _, err := tx.Exec(`INSERT INTO usage_daily(day, recipient_id, traffic_bytes) VALUES(?, ?, ?)
		ON CONFLICT(day, recipient_id) DO UPDATE SET traffic_bytes = traffic_bytes + excluded.traffic_bytes`,
		now.Format("2006-01-02"), recipient.ID, total); err != nil {
		return err
	}
	if _, err := tx.Exec(`INSERT INTO traffic_reports(recipient_id, recipient_name, upload_bytes, download_bytes, source, created_at)
		VALUES(?, ?, ?, ?, ?, ?)`, recipient.ID, recipient.Name, upload, download, source, formatTime(now)); err != nil {
		return err
	}
	return tx.Commit()
}

// RecordAccess increments subscription access counters and daily aggregates.
func (s *Store) RecordAccess(id int64, ip string, delivered int64) error {
	now := time.Now().UTC()
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`UPDATE recipients SET access_count = access_count + 1,
		delivered_bytes = delivered_bytes + ?, last_access_at = ?, last_ip = ?, updated_at = ? WHERE id = ?`,
		delivered, formatTime(now), ip, formatTime(now), id); err != nil {
		return err
	}
	if _, err := tx.Exec(`INSERT INTO usage_daily(day, recipient_id, delivered_bytes, requests) VALUES(?, ?, ?, 1)
		ON CONFLICT(day, recipient_id) DO UPDATE SET
		delivered_bytes = delivered_bytes + excluded.delivered_bytes,
		requests = requests + 1`, now.Format("2006-01-02"), id, delivered); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) RecordOwnerAccess(profileID int64) {
	now := time.Now().UTC()
	s.db.Exec(`INSERT INTO usage_daily(day, recipient_id, requests) VALUES(?, 0, 1)
		ON CONFLICT(day, recipient_id) DO UPDATE SET requests = requests + 1`, now.Format("2006-01-02"))
	_ = profileID
}

func (s *Store) AddAccessLog(l *AccessLog) error {
	_, err := s.db.Exec(`INSERT INTO access_logs(recipient_id, recipient_name, profile_id, profile_name,
		ip, user_agent, format, status, bytes, created_at) VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		l.RecipientID, l.RecipientName, l.ProfileID, l.ProfileName, l.IP, truncate(l.UserAgent, 300),
		l.Format, l.Status, l.Bytes, formatTime(time.Now()))
	return err
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return strings.ToValidUTF8(s[:n], "") + "…"
}

func (s *Store) CountRecipients() (int, error) {
	var n int
	err := s.db.QueryRow("SELECT COUNT(*) FROM recipients").Scan(&n)
	return n, err
}

func (s *Store) RecipientCountsByProfile() (map[int64]int, error) {
	rows, err := s.db.Query("SELECT profile_id, COUNT(*) FROM recipients GROUP BY profile_id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]int{}
	for rows.Next() {
		var id int64
		var n int
		if err := rows.Scan(&id, &n); err != nil {
			return nil, err
		}
		out[id] = n
	}
	return out, rows.Err()
}

func (s *Store) CountActiveRecipients() (int, error) {
	var n int
	err := s.db.QueryRow(`SELECT COUNT(*) FROM recipients WHERE enabled = 1
		AND (expires_at IS NULL OR expires_at > ?)
		AND (quota_bytes = 0 OR used_bytes < quota_bytes)`, formatTime(time.Now())).Scan(&n)
	return n, err
}

// RecipientUsage returns the last N days of usage for one recipient.
func (s *Store) RecipientUsage(id int64, days int) ([]DailyUsage, error) {
	if days <= 0 || days > 365 {
		days = 30
	}
	start := time.Now().UTC().AddDate(0, 0, -days+1).Format("2006-01-02")
	rows, err := s.db.Query(`SELECT day, traffic_bytes, delivered_bytes, requests FROM usage_daily
		WHERE recipient_id = ? AND day >= ? ORDER BY day`, id, start)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []DailyUsage
	for rows.Next() {
		var d DailyUsage
		if err := rows.Scan(&d.Day, &d.TrafficBytes, &d.DeliveredBytes, &d.Requests); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	if out == nil {
		out = []DailyUsage{}
	}
	return out, rows.Err()
}

func (s *Store) TopRecipients(limit int) ([]TopRecipient, error) {
	if limit <= 0 {
		limit = 5
	}
	rows, err := s.db.Query(`SELECT r.id, r.name, COALESCE(p.name, ''), r.used_bytes, r.quota_bytes
		FROM recipients r LEFT JOIN profiles p ON p.id = r.profile_id
		ORDER BY r.used_bytes DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []TopRecipient
	for rows.Next() {
		var t TopRecipient
		if err := rows.Scan(&t.ID, &t.Name, &t.ProfileName, &t.UsedBytes, &t.QuotaBytes); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	if out == nil {
		out = []TopRecipient{}
	}
	return out, rows.Err()
}

// QuotaAlerts lists recipients at or above 90% of their quota.
func (s *Store) QuotaAlerts(limit int) ([]Recipient, error) {
	if limit <= 0 {
		limit = 10
	}
	rows, err := s.db.Query(`SELECT `+recipientColumns+` FROM recipients r
		LEFT JOIN profiles p ON p.id = r.profile_id
		WHERE r.enabled = 1 AND r.quota_bytes > 0 AND r.used_bytes * 10 >= r.quota_bytes * 9
		ORDER BY (r.used_bytes * 1.0 / r.quota_bytes) DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Recipient
	for rows.Next() {
		r, err := scanRecipient(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *r)
	}
	if out == nil {
		out = []Recipient{}
	}
	return out, rows.Err()
}

func (s *Store) AccessLogs(limit, offset int) (Page[AccessLog], error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	if offset < 0 {
		offset = 0
	}
	var total int64
	if err := s.db.QueryRow("SELECT COUNT(*) FROM access_logs").Scan(&total); err != nil {
		return Page[AccessLog]{}, err
	}
	rows, err := s.db.Query(`SELECT id, recipient_id, recipient_name, profile_id, profile_name, ip,
		user_agent, format, status, bytes, created_at FROM access_logs
		ORDER BY id DESC LIMIT ? OFFSET ?`, limit, offset)
	if err != nil {
		return Page[AccessLog]{}, err
	}
	defer rows.Close()
	items := []AccessLog{}
	for rows.Next() {
		var l AccessLog
		var rid sql.NullInt64
		var created string
		if err := rows.Scan(&l.ID, &rid, &l.RecipientName, &l.ProfileID, &l.ProfileName, &l.IP,
			&l.UserAgent, &l.Format, &l.Status, &l.Bytes, &created); err != nil {
			return Page[AccessLog]{}, err
		}
		if rid.Valid {
			v := rid.Int64
			l.RecipientID = &v
		}
		l.CreatedAt = parseTime(created)
		items = append(items, l)
	}
	return Page[AccessLog]{Items: items, Total: total, Limit: limit, Offset: offset}, rows.Err()
}

func (s *Store) TrafficReports(limit, offset int) (Page[TrafficReport], error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	if offset < 0 {
		offset = 0
	}
	var total int64
	if err := s.db.QueryRow("SELECT COUNT(*) FROM traffic_reports").Scan(&total); err != nil {
		return Page[TrafficReport]{}, err
	}
	rows, err := s.db.Query(`SELECT id, recipient_id, recipient_name, upload_bytes, download_bytes, source, created_at
		FROM traffic_reports ORDER BY id DESC LIMIT ? OFFSET ?`, limit, offset)
	if err != nil {
		return Page[TrafficReport]{}, err
	}
	defer rows.Close()
	items := []TrafficReport{}
	for rows.Next() {
		var t TrafficReport
		var created string
		if err := rows.Scan(&t.ID, &t.RecipientID, &t.RecipientName, &t.UploadBytes, &t.DownloadBytes, &t.Source, &created); err != nil {
			return Page[TrafficReport]{}, err
		}
		t.CreatedAt = parseTime(created)
		items = append(items, t)
	}
	return Page[TrafficReport]{Items: items, Total: total, Limit: limit, Offset: offset}, rows.Err()
}

func (s *Store) PruneLogs(before time.Time) error {
	cutoff := formatTime(before)
	if _, err := s.db.Exec("DELETE FROM access_logs WHERE created_at < ?", cutoff); err != nil {
		return err
	}
	if _, err := s.db.Exec("DELETE FROM traffic_reports WHERE created_at < ?", cutoff); err != nil {
		return err
	}
	return nil
}
