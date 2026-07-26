package store

import (
	"context"
	"log/slog"
	"strings"
)

// migrateLegacyEncRecords re-seals every readable enc:v1 record to enc:v2 in one
// transaction, covering the three surfaces that store sealed values: api_keys,
// access_keys, and the admin-token meta row. Runs once per open; a second start
// finds zero enc:v1 rows and commits nothing. No-op when encryption is off or
// the enc:v2 key is unavailable (no salt).
//
// A row that no longer decrypts is skipped with a warning instead of failing the
// open: such a row is exactly as unreadable after startup as before, and it must
// not hold every healthy row hostage.
func (s *Store) migrateLegacyEncRecords(ctx context.Context, log *slog.Logger) error {
	kc := s.crypto.get()
	if kc == nil || kc.v2 == nil {
		return nil
	}
	if log == nil {
		log = slog.Default()
	}

	surfaces := []struct {
		name      string
		selectSQL string
		updateSQL string
	}{
		{"api_keys",
			`SELECT id, key_value FROM api_keys WHERE key_value LIKE ?`,
			`UPDATE api_keys SET key_value = ? WHERE id = ?`},
		{"access_keys",
			`SELECT id, key_value FROM access_keys WHERE key_value LIKE ?`,
			`UPDATE access_keys SET key_value = ? WHERE id = ?`},
		{"meta",
			`SELECT key, value FROM meta WHERE key = '` + MetaAdminToken + `' AND value LIKE ?`,
			`UPDATE meta SET value = ? WHERE key = ?`},
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	counts := make(map[string]int, len(surfaces))
	total, skipped := 0, 0
	for _, sf := range surfaces {
		// Single connection: collect the candidate rows first, then update —
		// never execute while a rows cursor is open.
		type encRow struct {
			id  any // int64 for table rows, string for the meta key
			val string
		}
		rows, err := tx.QueryContext(ctx, sf.selectSQL, encPrefixV1+"%")
		if err != nil {
			return err
		}
		var todo []encRow
		for rows.Next() {
			var r encRow
			if err := rows.Scan(&r.id, &r.val); err != nil {
				_ = rows.Close()
				return err
			}
			todo = append(todo, r)
		}
		err = rows.Err()
		_ = rows.Close()
		if err != nil {
			return err
		}
		for _, r := range todo {
			// LIKE is case-insensitive for ASCII; only the exact prefix is enc:v1.
			if !strings.HasPrefix(r.val, encPrefixV1) {
				continue
			}
			plain, err := s.crypto.open(r.val)
			if err != nil {
				skipped++
				log.Warn("enc:v1 record no longer decrypts; leaving it as-is",
					"table", sf.name, "id", r.id, "err", err)
				continue
			}
			sealed, err := s.crypto.seal(plain)
			if err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, sf.updateSQL, sealed, r.id); err != nil {
				return err
			}
			counts[sf.name]++
			total++
		}
	}
	if total == 0 {
		return nil // nothing to commit, and no log spam on every healthy start
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	log.Info("re-sealed legacy enc:v1 records to enc:v2",
		"api_keys", counts["api_keys"],
		"access_keys", counts["access_keys"],
		"meta", counts["meta"],
		"skipped", skipped)
	return nil
}
