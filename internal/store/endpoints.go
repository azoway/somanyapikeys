package store

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
)

func (s *Store) ListEndpoints(ctx context.Context) ([]Endpoint, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	rows, err := s.db.QueryContext(ctx, `
SELECT id, name, base_url, is_system, enabled, created_at, updated_at
FROM endpoints ORDER BY is_system DESC, id ASC`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []Endpoint
	for rows.Next() {
		e, err := scanEndpoint(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

func (s *Store) GetEndpoint(ctx context.Context, id int64) (*Endpoint, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	row := s.db.QueryRowContext(ctx, `
SELECT id, name, base_url, is_system, enabled, created_at, updated_at
FROM endpoints WHERE id = ?`, id)
	e, err := scanEndpoint(row)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &e, nil
}

func (s *Store) CreateEndpoint(ctx context.Context, name, baseURL string) (*Endpoint, error) {
	base, err := ValidateEndpointURL(ctx, baseURL, s.allowPrivateEndpoints())
	if err != nil {
		return nil, err
	}
	name = strings.TrimSpace(name)
	if name == "" {
		name = base
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	ts := fmtTime(nowUTC())
	res, err := s.db.ExecContext(ctx, `
INSERT INTO endpoints (name, base_url, is_system, enabled, created_at, updated_at)
VALUES (?, ?, 0, 1, ?, ?)`, name, base, ts, ts)
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			return nil, fmt.Errorf("endpoint already exists: %s", base)
		}
		return nil, err
	}
	id, _ := res.LastInsertId()
	s.invalidateCandidateCache()
	return s.getEndpointUnlocked(ctx, id)
}

func (s *Store) getEndpointUnlocked(ctx context.Context, id int64) (*Endpoint, error) {
	row := s.db.QueryRowContext(ctx, `
SELECT id, name, base_url, is_system, enabled, created_at, updated_at
FROM endpoints WHERE id = ?`, id)
	e, err := scanEndpoint(row)
	if err != nil {
		return nil, err
	}
	return &e, nil
}

func (s *Store) UpdateEndpoint(ctx context.Context, id int64, name *string, enabled *bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	ep, err := s.getEndpointUnlocked(ctx, id)
	if err != nil {
		return err
	}
	if ep == nil {
		return fmt.Errorf("endpoint not found")
	}
	n := ep.Name
	en := ep.Enabled
	if name != nil {
		n = strings.TrimSpace(*name)
	}
	if enabled != nil {
		en = *enabled
	}
	enInt := 0
	if en {
		enInt = 1
	}
	_, err = s.db.ExecContext(ctx, `UPDATE endpoints SET name = ?, enabled = ?, updated_at = ? WHERE id = ?`,
		n, enInt, fmtTime(nowUTC()), id)
	if err == nil {
		s.invalidateCandidateCache()
	}
	return err
}

func (s *Store) DeleteEndpoint(ctx context.Context, id int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	ep, err := s.getEndpointUnlocked(ctx, id)
	if err != nil {
		return err
	}
	if ep == nil {
		return fmt.Errorf("endpoint not found")
	}
	if ep.IsSystem {
		return fmt.Errorf("cannot delete system endpoint")
	}
	var n int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM api_keys WHERE endpoint_id = ?`, id).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		return fmt.Errorf("endpoint still has %d keys; reassign or delete them first", n)
	}
	_, err = s.db.ExecContext(ctx, `DELETE FROM endpoints WHERE id = ?`, id)
	if err == nil {
		s.invalidateCandidateCache()
	}
	return err
}

func (s *Store) DefaultEndpointID(ctx context.Context) (int64, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var id int64
	err := s.db.QueryRowContext(ctx, `SELECT id FROM endpoints WHERE base_url = ? LIMIT 1`, DefaultNVIDIABase).Scan(&id)
	if err == sql.ErrNoRows {
		err = s.db.QueryRowContext(ctx, `SELECT id FROM endpoints ORDER BY is_system DESC, id ASC LIMIT 1`).Scan(&id)
	}
	return id, err
}
