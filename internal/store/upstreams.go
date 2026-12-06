package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

const upstreamColumns = `id, name, url, fallback_urls, source, content, format, adapter_id, enabled,
	user_agent, headers, proxy_url, insecure, refresh_interval, sort_order, notes,
	cache_body, cache_content_type, cache_etag, cache_last_modified, cache_nodes, node_count,
	last_fetched_at, last_error, last_status, last_format, created_at, updated_at,
	api_config, api_status, api_secrets`

func scanUpstreamRow(sc interface{ Scan(...any) error }) (*Upstream, error) {
	var u Upstream
	var fallback, headers string
	var apiConfig, apiStatus string
	var adapter sql.NullInt64
	var enabled, insecure int
	var lastFetched sql.NullString
	var createdAt, updatedAt string
	err := sc.Scan(
		&u.ID, &u.Name, &u.URL, &fallback, &u.Source, &u.Content, &u.Format, &adapter, &enabled,
		&u.UserAgent, &headers, &u.ProxyURL, &insecure, &u.RefreshInterval, &u.SortOrder, &u.Notes,
		&u.CacheBody, &u.CacheContentType, &u.CacheETag, &u.CacheLastMod, &u.CacheNodes, &u.NodeCount,
		&lastFetched, &u.LastError, &u.LastStatus, &u.LastFormat, &createdAt, &updatedAt,
		&apiConfig, &apiStatus, &u.APISecrets,
	)
	if err != nil {
		return nil, err
	}
	u.FallbackURLs = jsonArray[string](fallback)
	u.Headers = jsonMap(headers)
	u.Enabled = enabled != 0
	u.Insecure = insecure != 0
	if adapter.Valid {
		v := adapter.Int64
		u.AdapterID = &v
	}
	u.LastFetchedAt = scanNullTime(lastFetched)
	u.CreatedAt = parseTime(createdAt)
	u.UpdatedAt = parseTime(updatedAt)
	_ = json.Unmarshal([]byte(apiConfig), &u.APIConfig)
	_ = json.Unmarshal([]byte(apiStatus), &u.APIStatus)
	if u.FallbackURLs == nil {
		u.FallbackURLs = []string{}
	}
	if u.Headers == nil {
		u.Headers = map[string]string{}
	}
	return &u, nil
}

func (s *Store) CreateUpstream(u *Upstream) (int64, error) {
	now := time.Now()
	if u.Source == "" {
		u.Source = "url"
	}
	if u.Format == "" {
		u.Format = "auto"
	}
	res, err := s.db.Exec(`INSERT INTO upstreams(
		name, url, fallback_urls, source, content, format, adapter_id, enabled, user_agent, headers,
		proxy_url, insecure, refresh_interval, sort_order, notes, created_at, updated_at,
		api_config, api_status, api_secrets
	) VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		u.Name, u.URL, jsonString(u.FallbackURLs), u.Source, u.Content, u.Format, u.AdapterID,
		boolInt(u.Enabled), u.UserAgent, jsonString(u.Headers), u.ProxyURL, boolInt(u.Insecure),
		u.RefreshInterval, u.SortOrder, u.Notes, formatTime(now), formatTime(now),
		jsonString(u.APIConfig), jsonString(u.APIStatus), u.APISecrets,
	)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func (s *Store) UpdateUpstream(u *Upstream) error {
	if u.Source == "" {
		u.Source = "url"
	}
	if u.Format == "" {
		u.Format = "auto"
	}
	res, err := s.db.Exec(`UPDATE upstreams SET
		name = ?, url = ?, fallback_urls = ?, source = ?, content = ?, format = ?, adapter_id = ?,
		enabled = ?, user_agent = ?, headers = ?, proxy_url = ?, insecure = ?, refresh_interval = ?,
		sort_order = ?, notes = ?, updated_at = ?, api_config = ?, api_status = ?
		WHERE id = ?`,
		u.Name, u.URL, jsonString(u.FallbackURLs), u.Source, u.Content, u.Format, u.AdapterID,
		boolInt(u.Enabled), u.UserAgent, jsonString(u.Headers), u.ProxyURL, boolInt(u.Insecure),
		u.RefreshInterval, u.SortOrder, u.Notes, formatTime(time.Now()),
		jsonString(u.APIConfig), jsonString(u.APIStatus), u.ID,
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

func (s *Store) GetUpstream(id int64) (*Upstream, error) {
	row := s.db.QueryRow("SELECT "+upstreamColumns+" FROM upstreams WHERE id = ?", id)
	u, err := scanUpstreamRow(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return u, err
}

func (s *Store) ListUpstreams() ([]Upstream, error) {
	rows, err := s.db.Query("SELECT " + upstreamColumns + " FROM upstreams ORDER BY sort_order, id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Upstream
	for rows.Next() {
		u, err := scanUpstreamRow(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *u)
	}
	if out == nil {
		out = []Upstream{}
	}
	return out, rows.Err()
}

func (s *Store) ListEnabledUpstreams() ([]Upstream, error) {
	rows, err := s.db.Query("SELECT " + upstreamColumns + " FROM upstreams WHERE enabled = 1 ORDER BY sort_order, id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Upstream
	for rows.Next() {
		u, err := scanUpstreamRow(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *u)
	}
	if out == nil {
		out = []Upstream{}
	}
	return out, rows.Err()
}

func (s *Store) DeleteUpstream(id int64) error {
	res, err := s.db.Exec("DELETE FROM upstreams WHERE id = ?", id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) SaveUpstreamCache(id int64, body, contentType, etag, lastMod string, nodes string, nodeCount int, detectedFormat string, status int, fetchedAt time.Time) error {
	_, err := s.db.Exec(`UPDATE upstreams SET
		cache_body = ?, cache_content_type = ?, cache_etag = ?, cache_last_modified = ?, cache_nodes = ?,
		node_count = ?, last_fetched_at = ?, last_error = '', last_status = ?, last_format = ?, updated_at = ?
		WHERE id = ?`,
		body, contentType, etag, lastMod, nodes, nodeCount, formatTime(fetchedAt), status, detectedFormat,
		formatTime(time.Now()), id,
	)
	return err
}

func (s *Store) SaveUpstreamNotModified(id int64, status int, fetchedAt time.Time) error {
	_, err := s.db.Exec(`UPDATE upstreams SET
		last_fetched_at = ?, last_error = '', last_status = ?, updated_at = ? WHERE id = ?`,
		formatTime(fetchedAt), status, formatTime(time.Now()), id,
	)
	return err
}

func (s *Store) SaveUpstreamError(id int64, message string, status int, fetchedAt time.Time) error {
	_, err := s.db.Exec(`UPDATE upstreams SET
		last_fetched_at = ?, last_error = ?, last_status = ?, updated_at = ? WHERE id = ?`,
		formatTime(fetchedAt), message, status, formatTime(time.Now()), id,
	)
	return err
}

func (s *Store) UpstreamHealth() ([]UpstreamHealth, error) {
	rows, err := s.db.Query(`SELECT id, name, enabled, node_count, last_fetched_at, last_error, last_status
		FROM upstreams ORDER BY sort_order, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []UpstreamHealth
	for rows.Next() {
		var h UpstreamHealth
		var enabled int
		var last sql.NullString
		if err := rows.Scan(&h.ID, &h.Name, &enabled, &h.NodeCount, &last, &h.LastError, &h.LastStatus); err != nil {
			return nil, err
		}
		h.Enabled = enabled != 0
		h.LastFetchedAt = scanNullTime(last)
		out = append(out, h)
	}
	if out == nil {
		out = []UpstreamHealth{}
	}
	return out, rows.Err()
}

// ClearUpstreamCache drops the cached response and nodes, e.g. after the
// fetch URL or parser changes. The next refresh repopulates it.
func (s *Store) ClearUpstreamCache(id int64) error {
	_, err := s.db.Exec(`UPDATE upstreams SET cache_body = '', cache_content_type = '', cache_etag = '',
		cache_last_modified = '', cache_nodes = '[]', node_count = 0, last_fetched_at = NULL,
		last_error = '', last_status = 0, last_format = '', updated_at = ? WHERE id = ?`,
		formatTime(time.Now()), id)
	return err
}

// SaveUpstreamAuth persists rotated tokens and the non-secret status summary.
func (s *Store) SaveUpstreamAuth(id int64, secretsEnc string, status APIStatus) error {
	_, err := s.db.Exec(`UPDATE upstreams SET api_secrets = ?, api_status = ?, updated_at = ? WHERE id = ?`,
		secretsEnc, jsonString(status), formatTime(time.Now()), id)
	return err
}

func (s *Store) SaveUpstreamAPIStatus(id int64, status APIStatus) error {
	_, err := s.db.Exec(`UPDATE upstreams SET api_status = ?, updated_at = ? WHERE id = ?`,
		jsonString(status), formatTime(time.Now()), id)
	return err
}
