package store

import "context"

// DeleteEventsByDistinctID removes the project's app_events and issue_users
// rows for one distinct ID and returns how many app_events rows were deleted.
// Replay indexes and product events live in ClickHouse and are removed by the
// telemetry service.
func (s *Store) DeleteEventsByDistinctID(ctx context.Context, distinctID string) (int64, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return 0, err
	}
	tag, err := s.db.Exec(ctx, `
		DELETE FROM app_events WHERE project_id = $1 AND distinct_id = $2`, projectID, distinctID)
	if err != nil {
		return 0, err
	}
	if _, err := s.db.Exec(ctx, `
		DELETE FROM issue_users WHERE project_id = $1 AND distinct_id = $2`, projectID, distinctID); err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}
