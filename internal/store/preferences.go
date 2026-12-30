package store

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

// UserPreferences is the stored preference blob for one user and project. The
// API normalizes the shape before storing; UpdatedAt is zero when the user has
// never saved preferences for this project.
type UserPreferences struct {
	Prefs     json.RawMessage
	UpdatedAt time.Time
}

// Preferences returns one user's saved preferences in the project pinned or
// attached to the store. Missing rows return ErrNotFound.
func (s *Store) Preferences(ctx context.Context, userID string) (UserPreferences, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return UserPreferences{}, err
	}
	var out UserPreferences
	err = s.db.QueryRow(ctx, `
		SELECT prefs, updated_at FROM user_preferences
		WHERE user_id = $1 AND project_id = $2`, userID, projectID).
		Scan(&out.Prefs, &out.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return UserPreferences{}, ErrNotFound
	}
	return out, err
}

// SavePreferences upserts one user's preferences for the project and returns
// the stored row. The project must exist; the foreign key fails closed.
func (s *Store) SavePreferences(ctx context.Context, userID string, prefs json.RawMessage) (UserPreferences, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return UserPreferences{}, err
	}
	if len(prefs) == 0 {
		prefs = json.RawMessage(`{}`)
	}
	var out UserPreferences
	err = s.db.QueryRow(ctx, `
		INSERT INTO user_preferences (user_id, project_id, prefs, updated_at)
		VALUES ($1, $2, $3::jsonb, now())
		ON CONFLICT (user_id, project_id)
		DO UPDATE SET prefs = EXCLUDED.prefs, updated_at = now()
		RETURNING prefs, updated_at`, userID, projectID, string(prefs)).
		Scan(&out.Prefs, &out.UpdatedAt)
	return out, err
}

// DeletePreferences removes one user's saved preferences for the project so the
// next read returns defaults. A missing row is not an error.
func (s *Store) DeletePreferences(ctx context.Context, userID string) error {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(ctx, `DELETE FROM user_preferences WHERE user_id = $1 AND project_id = $2`, userID, projectID)
	return err
}
