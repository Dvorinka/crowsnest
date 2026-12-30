package telemetry

import (
	"context"
	"fmt"
)

// insertCopyPersons writes copied identity profiles and distinct ID mappings to
// the ClickHouse persons tables. ReplacingMergeTree keeps the newest LastSeenAt
// version when a resumed run rewrites a batch.
func (s *Service) insertCopyPersons(ctx context.Context, persons []PersonRecord, distincts []PersonDistinctRecord) error {
	if s == nil || !s.Enabled() {
		return ErrDisabled
	}
	if !s.Available(ctx) {
		return s.Err()
	}
	wctx, cancel := context.WithTimeout(ctx, productAnalyticsWriteTimeout)
	defer cancel()
	if len(persons) > 0 {
		batch, err := s.write.PrepareBatch(wctx, "INSERT INTO persons ("+personsInsertColumns+")")
		if err != nil {
			return fmt.Errorf("telemetry: prepare persons copy insert: %w", err)
		}
		for _, p := range persons {
			props := p.Properties
			if props == nil {
				props = map[string]string{}
			}
			row := personInsertRow{
				ProjectID: p.ProjectID, PersonID: p.PersonID, Properties: props, DistinctIDs: p.DistinctIDs,
				FirstSeenAt: p.FirstSeenAt.UTC(), LastSeenAt: p.LastSeenAt.UTC(),
			}
			if err := batch.AppendStruct(&row); err != nil {
				return fmt.Errorf("telemetry: append persons copy row: %w", err)
			}
		}
		if err := batch.Send(); err != nil {
			return fmt.Errorf("telemetry: insert persons copy rows: %w", err)
		}
	}
	if len(distincts) > 0 {
		batch, err := s.write.PrepareBatch(wctx, "INSERT INTO person_distinct_ids ("+personDistinctIDsInsertCols+")")
		if err != nil {
			return fmt.Errorf("telemetry: prepare person_distinct_ids copy insert: %w", err)
		}
		for _, d := range distincts {
			row := personDistinctIDInsertRow{
				ProjectID: d.ProjectID, DistinctID: d.DistinctID, PersonID: d.PersonID,
				FirstSeenAt: d.FirstSeenAt.UTC(), LastSeenAt: d.LastSeenAt.UTC(),
			}
			if err := batch.AppendStruct(&row); err != nil {
				return fmt.Errorf("telemetry: append person_distinct_ids copy row: %w", err)
			}
		}
		if err := batch.Send(); err != nil {
			return fmt.Errorf("telemetry: insert person_distinct_ids copy rows: %w", err)
		}
	}
	return nil
}
