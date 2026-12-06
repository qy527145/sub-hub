package store

import (
	"database/sql"
	"errors"
	"time"
)

const profileColumns = `id, name, slug, description, upstream_ids, include_regex, exclude_regex,
	include_types, exclude_types, rename_rules, prefix, dedupe, target, token, enabled, created_at, updated_at`

func scanProfile(sc interface{ Scan(...any) error }) (*Profile, error) {
	var p Profile
	var upstreams, includeTypes, excludeTypes, rules string
	var dedupe, enabled int
	var created, updated string
	err := sc.Scan(
		&p.ID, &p.Name, &p.Slug, &p.Description, &upstreams, &p.IncludeRegex, &p.ExcludeRegex,
		&includeTypes, &excludeTypes, &rules, &p.Prefix, &dedupe, &p.Target, &p.Token, &enabled,
		&created, &updated,
	)
	if err != nil {
		return nil, err
	}
	p.UpstreamIDs = jsonArray[int64](upstreams)
	p.IncludeTypes = jsonArray[string](includeTypes)
	p.ExcludeTypes = jsonArray[string](excludeTypes)
	p.RenameRules = jsonArray[RenameRule](rules)
	p.Dedupe = dedupe != 0
	p.Enabled = enabled != 0
	p.CreatedAt = parseTime(created)
	p.UpdatedAt = parseTime(updated)
	p.UpstreamCount = len(p.UpstreamIDs)
	return &p, nil
}

func (s *Store) CreateProfile(p *Profile) (int64, error) {
	now := time.Now()
	if p.Slug == "" {
		p.Slug = p.Name
	}
	if p.Target == "" {
		p.Target = "auto"
	}
	if p.Token == "" {
		p.Token = RandomToken(24)
	}
	res, err := s.db.Exec(`INSERT INTO profiles(
		name, slug, description, upstream_ids, include_regex, exclude_regex, include_types, exclude_types,
		rename_rules, prefix, dedupe, target, token, enabled, created_at, updated_at
	) VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		p.Name, p.Slug, p.Description, jsonString(p.UpstreamIDs), p.IncludeRegex, p.ExcludeRegex,
		jsonString(p.IncludeTypes), jsonString(p.ExcludeTypes), jsonString(p.RenameRules), p.Prefix,
		boolInt(p.Dedupe), p.Target, p.Token, boolInt(p.Enabled), formatTime(now), formatTime(now),
	)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func (s *Store) UpdateProfile(p *Profile) error {
	if p.Target == "" {
		p.Target = "auto"
	}
	res, err := s.db.Exec(`UPDATE profiles SET
		name = ?, slug = ?, description = ?, upstream_ids = ?, include_regex = ?, exclude_regex = ?,
		include_types = ?, exclude_types = ?, rename_rules = ?, prefix = ?, dedupe = ?, target = ?,
		enabled = ?, updated_at = ? WHERE id = ?`,
		p.Name, p.Slug, p.Description, jsonString(p.UpstreamIDs), p.IncludeRegex, p.ExcludeRegex,
		jsonString(p.IncludeTypes), jsonString(p.ExcludeTypes), jsonString(p.RenameRules), p.Prefix,
		boolInt(p.Dedupe), p.Target, boolInt(p.Enabled), formatTime(time.Now()), p.ID,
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

func (s *Store) GetProfile(id int64) (*Profile, error) {
	row := s.db.QueryRow("SELECT "+profileColumns+" FROM profiles WHERE id = ?", id)
	p, err := scanProfile(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return p, err
}

func (s *Store) GetProfileByToken(token string) (*Profile, error) {
	row := s.db.QueryRow("SELECT "+profileColumns+" FROM profiles WHERE token = ?", token)
	p, err := scanProfile(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return p, err
}

func (s *Store) ListProfiles() ([]Profile, error) {
	rows, err := s.db.Query("SELECT " + profileColumns + " FROM profiles ORDER BY id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Profile
	for rows.Next() {
		p, err := scanProfile(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *p)
	}
	if out == nil {
		out = []Profile{}
	}
	return out, rows.Err()
}

func (s *Store) DeleteProfile(id int64) error {
	res, err := s.db.Exec("DELETE FROM profiles WHERE id = ?", id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) RotateProfileToken(id int64) (string, error) {
	token := RandomToken(24)
	_, err := s.db.Exec("UPDATE profiles SET token = ?, updated_at = ? WHERE id = ?", token, formatTime(time.Now()), id)
	return token, err
}

func (s *Store) CountRecipientsForProfile(profileID int64) (int, error) {
	var n int
	err := s.db.QueryRow("SELECT COUNT(*) FROM recipients WHERE profile_id = ?", profileID).Scan(&n)
	return n, err
}
