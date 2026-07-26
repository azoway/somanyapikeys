package store

import (
	"context"
	"database/sql"
	"strings"
)

// ReplaceDiscoveredModels replaces the cached model list for one endpoint.
func (s *Store) ReplaceDiscoveredModels(ctx context.Context, endpointID int64, models []DiscoveredModel) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `DELETE FROM discovered_models WHERE endpoint_id = ?`, endpointID); err != nil {
		return err
	}
	ts := fmtTime(nowUTC())
	stmt, err := tx.PrepareContext(ctx, `
INSERT INTO discovered_models (endpoint_id, model_id, owned_by, object, raw_json, discovered_at)
VALUES (?, ?, ?, ?, ?, ?)`)
	if err != nil {
		return err
	}
	defer func() { _ = stmt.Close() }()
	for _, m := range models {
		mid := strings.TrimSpace(m.ModelID)
		if mid == "" {
			continue
		}
		obj := m.Object
		if obj == "" {
			obj = "model"
		}
		if _, err := stmt.ExecContext(ctx, endpointID, mid, m.OwnedBy, obj, "", ts); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	s.invalidateCandidateCache()
	return nil
}

func (s *Store) ListDiscoveredModels(ctx context.Context, endpointID int64) ([]DiscoveredModel, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	q := `
SELECT d.id, d.endpoint_id, COALESCE(e.name,''), COALESCE(e.base_url,''),
       d.model_id, d.owned_by, d.object, d.discovered_at
FROM discovered_models d
LEFT JOIN endpoints e ON e.id = d.endpoint_id`
	args := []any{}
	if endpointID > 0 {
		q += ` WHERE d.endpoint_id = ?`
		args = append(args, endpointID)
	}
	q += ` ORDER BY d.endpoint_id ASC, d.model_id ASC`
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []DiscoveredModel
	for rows.Next() {
		var m DiscoveredModel
		var discovered sql.NullString
		if err := rows.Scan(&m.ID, &m.EndpointID, &m.EndpointName, &m.EndpointURL,
			&m.ModelID, &m.OwnedBy, &m.Object, &discovered); err != nil {
			return nil, err
		}
		if t := parseTimePtr(discovered); t != nil {
			m.DiscoveredAt = *t
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func (s *Store) CountDiscoveredModels(ctx context.Context, endpointID int64) (int64, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var n int64
	var err error
	if endpointID > 0 {
		err = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM discovered_models WHERE endpoint_id = ?`, endpointID).Scan(&n)
	} else {
		err = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM discovered_models`).Scan(&n)
	}
	return n, err
}
