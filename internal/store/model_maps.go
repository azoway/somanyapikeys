package store

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
)

func (s *Store) ListModelMaps(ctx context.Context) ([]ModelMap, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	rows, err := s.db.QueryContext(ctx, `
SELECT m.id, m.client_model, m.target_model, m.endpoint_id, COALESCE(e.name,''),
       m.enabled, m.note, m.created_at, m.updated_at
FROM model_maps m
LEFT JOIN endpoints e ON e.id = m.endpoint_id AND m.endpoint_id > 0
ORDER BY m.client_model ASC, m.endpoint_id ASC`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []ModelMap
	for rows.Next() {
		m, err := scanModelMap(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func (s *Store) GetModelMap(ctx context.Context, id int64) (*ModelMap, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	row := s.db.QueryRowContext(ctx, `
SELECT m.id, m.client_model, m.target_model, m.endpoint_id, COALESCE(e.name,''),
       m.enabled, m.note, m.created_at, m.updated_at
FROM model_maps m
LEFT JOIN endpoints e ON e.id = m.endpoint_id AND m.endpoint_id > 0
WHERE m.id = ?`, id)
	m, err := scanModelMap(row)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &m, nil
}

// ResolveModelMap returns target model for client model + endpoint.
// Priority (first hit wins):
//  1. exact match, endpoint-scoped
//  2. exact match, global (endpoint_id=0)
//  3. client_model="*" wildcard, endpoint-scoped
//  4. client_model="*" wildcard, global
//
// Empty string if no map. "*" is a catch-all fallback, not a partial pattern.
func (s *Store) ResolveModelMap(ctx context.Context, clientModel string, endpointID int64) (string, error) {
	clientModel = strings.TrimSpace(clientModel)
	if clientModel == "" {
		return "", nil
	}
	s.mu.RLock()
	defer s.mu.RUnlock()

	lookup := func(cm string, epID int64) (string, error) {
		var target string
		err := s.db.QueryRowContext(ctx, `
SELECT target_model FROM model_maps
WHERE enabled = 1 AND client_model = ? AND endpoint_id = ?
LIMIT 1`, cm, epID).Scan(&target)
		if err == sql.ErrNoRows {
			return "", nil
		}
		if err != nil {
			return "", err
		}
		return target, nil
	}

	// 1) exact + endpoint-scoped
	if endpointID > 0 {
		if t, err := lookup(clientModel, endpointID); err != nil {
			return "", err
		} else if t != "" {
			return t, nil
		}
	}
	// 2) exact + global
	if t, err := lookup(clientModel, 0); err != nil {
		return "", err
	} else if t != "" {
		return t, nil
	}
	// 3–4) "*" wildcard fallback (skip if client already asked for literal "*")
	if clientModel != "*" {
		if endpointID > 0 {
			if t, err := lookup("*", endpointID); err != nil {
				return "", err
			} else if t != "" {
				return t, nil
			}
		}
		if t, err := lookup("*", 0); err != nil {
			return "", err
		} else if t != "" {
			return t, nil
		}
	}
	return "", nil
}

func (s *Store) CreateModelMap(ctx context.Context, clientModel, targetModel string, endpointID int64, note string) (*ModelMap, error) {
	clientModel = strings.TrimSpace(clientModel)
	targetModel = strings.TrimSpace(targetModel)
	note = strings.TrimSpace(note)
	if clientModel == "" || targetModel == "" {
		return nil, fmt.Errorf("client_model and target_model required")
	}
	if endpointID < 0 {
		endpointID = 0
	}
	if endpointID > 0 {
		ep, err := s.GetEndpoint(ctx, endpointID)
		if err != nil {
			return nil, err
		}
		if ep == nil {
			return nil, fmt.Errorf("endpoint not found")
		}
	}
	ts := fmtTime(nowUTC())
	s.mu.Lock()
	defer s.mu.Unlock()
	res, err := s.db.ExecContext(ctx, `
INSERT INTO model_maps (client_model, target_model, endpoint_id, enabled, note, created_at, updated_at)
VALUES (?, ?, ?, 1, ?, ?, ?)`, clientModel, targetModel, endpointID, note, ts, ts)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			return nil, fmt.Errorf("mapping already exists for this client_model and endpoint")
		}
		return nil, err
	}
	id, _ := res.LastInsertId()
	s.invalidateCandidateCache()
	return s.getModelMapUnlocked(ctx, id)
}

// ModelMapImportItem is one row for batch map import.
type ModelMapImportItem struct {
	ClientModel string `json:"client_model"`
	TargetModel string `json:"target_model"`
	EndpointID  int64  `json:"endpoint_id"`
	Note        string `json:"note"`
}

// ModelMapImportResult summarizes batch upsert.
type ModelMapImportResult struct {
	Inserted int      `json:"inserted"`
	Updated  int      `json:"updated"`
	Skipped  int      `json:"skipped"`
	Invalid  int      `json:"invalid"`
	Errors   []string `json:"errors,omitempty"`
}

// ImportModelMaps upserts mappings (ON CONFLICT client_model+endpoint_id).
func (s *Store) ImportModelMaps(ctx context.Context, items []ModelMapImportItem) (*ModelMapImportResult, error) {
	res := &ModelMapImportResult{}
	if len(items) == 0 {
		return res, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	ts := fmtTime(nowUTC())
	for _, it := range items {
		cm := strings.TrimSpace(it.ClientModel)
		tm := strings.TrimSpace(it.TargetModel)
		note := strings.TrimSpace(it.Note)
		ep := it.EndpointID
		if ep < 0 {
			ep = 0
		}
		if cm == "" || tm == "" {
			res.Invalid++
			if len(res.Errors) < 20 {
				res.Errors = append(res.Errors, "client_model and target_model required")
			}
			continue
		}
		if ep > 0 {
			var n int
			if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM endpoints WHERE id = ?`, ep).Scan(&n); err != nil {
				return nil, err
			}
			if n == 0 {
				res.Invalid++
				if len(res.Errors) < 20 {
					res.Errors = append(res.Errors, fmt.Sprintf("endpoint %d not found for %s", ep, cm))
				}
				continue
			}
		}
		// try update existing
		r, err := tx.ExecContext(ctx, `
UPDATE model_maps SET target_model = ?, note = ?, enabled = 1, updated_at = ?
WHERE client_model = ? AND endpoint_id = ?`, tm, note, ts, cm, ep)
		if err != nil {
			res.Invalid++
			if len(res.Errors) < 20 {
				res.Errors = append(res.Errors, err.Error())
			}
			continue
		}
		n, _ := r.RowsAffected()
		if n > 0 {
			res.Updated++
			continue
		}
		_, err = tx.ExecContext(ctx, `
INSERT INTO model_maps (client_model, target_model, endpoint_id, enabled, note, created_at, updated_at)
VALUES (?, ?, ?, 1, ?, ?, ?)`, cm, tm, ep, note, ts, ts)
		if err != nil {
			res.Invalid++
			if len(res.Errors) < 20 {
				res.Errors = append(res.Errors, err.Error())
			}
			continue
		}
		res.Inserted++
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	s.invalidateCandidateCache()
	return res, nil
}

// GatewayModel is a client-facing model entry for GET /v1/models aggregation.
type GatewayModel struct {
	ID      string `json:"id"`
	Object  string `json:"object"`
	OwnedBy string `json:"owned_by"`
	// Source is "map" or "discovered"
	Source string `json:"source,omitempty"`
}

// ListGatewayModels returns unique client-facing model ids from maps + discovered models.
func (s *Store) ListGatewayModels(ctx context.Context) ([]GatewayModel, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	seen := map[string]GatewayModel{}

	// Enabled maps: expose client_model as the public id
	rows, err := s.db.QueryContext(ctx, `
SELECT client_model FROM model_maps WHERE enabled = 1 ORDER BY id ASC`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			_ = rows.Close()
			return nil, err
		}
		id = strings.TrimSpace(id)
		// "*" is a catch-all rewrite rule, not a listable public model id.
		if id == "" || id == "*" {
			continue
		}
		if _, ok := seen[id]; !ok {
			seen[id] = GatewayModel{ID: id, Object: "model", OwnedBy: "gateway", Source: "map"}
		}
	}
	_ = rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	// Discovered models from enabled endpoints
	rows, err = s.db.QueryContext(ctx, `
SELECT DISTINCT dm.model_id, COALESCE(dm.owned_by,'')
FROM discovered_models dm
JOIN endpoints e ON e.id = dm.endpoint_id
WHERE e.enabled = 1
ORDER BY dm.model_id ASC`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id, owned string
		if err := rows.Scan(&id, &owned); err != nil {
			_ = rows.Close()
			return nil, err
		}
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		if _, ok := seen[id]; !ok {
			if owned == "" {
				owned = "upstream"
			}
			seen[id] = GatewayModel{ID: id, Object: "model", OwnedBy: owned, Source: "discovered"}
		}
	}
	_ = rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	out := make([]GatewayModel, 0, len(seen))
	for _, m := range seen {
		out = append(out, m)
	}
	// stable-ish: sort by id
	for i := 0; i < len(out); i++ {
		for j := i + 1; j < len(out); j++ {
			if out[j].ID < out[i].ID {
				out[i], out[j] = out[j], out[i]
			}
		}
	}
	return out, nil
}

func (s *Store) getModelMapUnlocked(ctx context.Context, id int64) (*ModelMap, error) {
	// caller may hold write lock; use direct query without re-locking
	row := s.db.QueryRowContext(ctx, `
SELECT m.id, m.client_model, m.target_model, m.endpoint_id, COALESCE(e.name,''),
       m.enabled, m.note, m.created_at, m.updated_at
FROM model_maps m
LEFT JOIN endpoints e ON e.id = m.endpoint_id AND m.endpoint_id > 0
WHERE m.id = ?`, id)
	m, err := scanModelMap(row)
	if err != nil {
		return nil, err
	}
	return &m, nil
}

func (s *Store) UpdateModelMap(ctx context.Context, id int64, target *string, endpointID *int64, enabled *bool, note *string) error {
	cur, err := s.GetModelMap(ctx, id)
	if err != nil {
		return err
	}
	if cur == nil {
		return fmt.Errorf("not found")
	}
	tgt := cur.TargetModel
	ep := cur.EndpointID
	en := cur.Enabled
	nt := cur.Note
	if target != nil {
		tgt = strings.TrimSpace(*target)
		if tgt == "" {
			return fmt.Errorf("target_model empty")
		}
	}
	if endpointID != nil {
		ep = *endpointID
		if ep < 0 {
			ep = 0
		}
		if ep > 0 {
			e, err := s.GetEndpoint(ctx, ep)
			if err != nil {
				return err
			}
			if e == nil {
				return fmt.Errorf("endpoint not found")
			}
		}
	}
	if enabled != nil {
		en = *enabled
	}
	if note != nil {
		nt = strings.TrimSpace(*note)
	}
	enI := 0
	if en {
		enI = 1
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	_, err = s.db.ExecContext(ctx, `
UPDATE model_maps SET target_model = ?, endpoint_id = ?, enabled = ?, note = ?, updated_at = ?
WHERE id = ?`, tgt, ep, enI, nt, fmtTime(nowUTC()), id)
	if err != nil && strings.Contains(strings.ToLower(err.Error()), "unique") {
		return fmt.Errorf("mapping conflict for this client_model and endpoint")
	}
	if err == nil {
		s.invalidateCandidateCache()
	}
	return err
}

func (s *Store) DeleteModelMap(ctx context.Context, id int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	res, err := s.db.ExecContext(ctx, `DELETE FROM model_maps WHERE id = ?`, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return fmt.Errorf("not found")
	}
	s.invalidateCandidateCache()
	return nil
}
