package store

import (
	"context"
	"time"
)

// RuntimeSetting is one persisted instance runtime setting override. The value
// is stored sealed; callers decrypt it with CROWSNEST_SECRET_KEY.
type RuntimeSetting struct {
	Key         string    `json:"key"`
	SealedValue string    `json:"-"`
	UpdatedAt   time.Time `json:"updatedAt"`
	UpdatedBy   string    `json:"updatedBy"`
}

// ListRuntimeSettings returns every persisted runtime setting override,
// ordered by key. These are instance-wide, not tenant-scoped.
func (s *Store) ListRuntimeSettings(ctx context.Context) ([]RuntimeSetting, error) {
	rows, err := s.db.Query(ctx, `SELECT key, sealed_value, updated_at, updated_by FROM runtime_settings ORDER BY key`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []RuntimeSetting{}
	for rows.Next() {
		var r RuntimeSetting
		if err := rows.Scan(&r.Key, &r.SealedValue, &r.UpdatedAt, &r.UpdatedBy); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// UpsertRuntimeSetting stores the sealed value for one runtime setting.
func (s *Store) UpsertRuntimeSetting(ctx context.Context, key, sealedValue, actor string) error {
	_, err := s.db.Exec(ctx, `
		INSERT INTO runtime_settings (key, sealed_value, updated_by, updated_at)
		VALUES ($1, $2, $3, now())
		ON CONFLICT (key) DO UPDATE SET sealed_value = EXCLUDED.sealed_value, updated_by = EXCLUDED.updated_by, updated_at = now()`,
		key, sealedValue, actor)
	return err
}

// DeleteRuntimeSetting removes one persisted override and reports whether a
// row existed.
func (s *Store) DeleteRuntimeSetting(ctx context.Context, key string) (bool, error) {
	tag, err := s.db.Exec(ctx, `DELETE FROM runtime_settings WHERE key = $1`, key)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() > 0, nil
}
