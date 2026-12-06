package store

import (
	"time"
)

func (s *Store) Dashboard() (*Dashboard, error) {
	var d Dashboard
	now := time.Now()
	nowStr := formatTime(now)
	today := now.UTC().Format("2006-01-02")

	count := func(query string, args ...any) int {
		var n int
		_ = s.db.QueryRow(query, args...).Scan(&n)
		return n
	}
	sum := func(query string, args ...any) int64 {
		var n int64
		_ = s.db.QueryRow(query, args...).Scan(&n)
		return n
	}

	d.Stats.Upstreams = count("SELECT COUNT(*) FROM upstreams")
	d.Stats.UpstreamsHealthy = count("SELECT COUNT(*) FROM upstreams WHERE enabled = 1 AND last_error = ''")
	d.Stats.Nodes = count("SELECT COALESCE(SUM(node_count), 0) FROM upstreams WHERE enabled = 1")
	d.Stats.Profiles = count("SELECT COUNT(*) FROM profiles")
	d.Stats.Recipients = count("SELECT COUNT(*) FROM recipients")
	d.Stats.RecipientsActive = count(`SELECT COUNT(*) FROM recipients WHERE enabled = 1
		AND (expires_at IS NULL OR expires_at > ?)
		AND (quota_bytes = 0 OR used_bytes < quota_bytes)`, nowStr)
	d.Stats.RecipientsBlocked = count(`SELECT COUNT(*) FROM recipients WHERE enabled = 1 AND
		((expires_at IS NOT NULL AND expires_at <= ?) OR (quota_bytes > 0 AND used_bytes >= quota_bytes))`, nowStr)
	d.Stats.TrafficTotal = sum("SELECT COALESCE(SUM(traffic_bytes), 0) FROM usage_daily")
	d.Stats.TrafficToday = sum("SELECT COALESCE(SUM(traffic_bytes), 0) FROM usage_daily WHERE day = ?", today)
	d.Stats.DeliveredTotal = sum("SELECT COALESCE(SUM(delivered_bytes), 0) FROM usage_daily")
	d.Stats.RevenueCents = sum("SELECT COALESCE(SUM(amount_cents), 0) FROM orders WHERE status = 'paid'")

	start := now.UTC().AddDate(0, 0, -13)
	rows, err := s.db.Query(`SELECT day, SUM(traffic_bytes), SUM(delivered_bytes), SUM(requests)
		FROM usage_daily WHERE day >= ? GROUP BY day ORDER BY day`, start.Format("2006-01-02"))
	if err != nil {
		return nil, err
	}
	byDay := map[string]DailyUsage{}
	for rows.Next() {
		var day string
		var u DailyUsage
		if err := rows.Scan(&day, &u.TrafficBytes, &u.DeliveredBytes, &u.Requests); err != nil {
			rows.Close()
			return nil, err
		}
		u.Day = day
		byDay[day] = u
	}
	rows.Close()
	for i := 0; i < 14; i++ {
		day := start.AddDate(0, 0, i).Format("2006-01-02")
		u, ok := byDay[day]
		if !ok {
			u = DailyUsage{Day: day}
		}
		d.Daily = append(d.Daily, u)
	}

	logs, err := s.AccessLogs(8, 0)
	if err != nil {
		return nil, err
	}
	d.RecentAccess = logs.Items
	if d.Top, err = s.TopRecipients(5); err != nil {
		return nil, err
	}
	if d.Alerts, err = s.QuotaAlerts(8); err != nil {
		return nil, err
	}
	if d.Upstreams, err = s.UpstreamHealth(); err != nil {
		return nil, err
	}
	return &d, nil
}
