package metrics

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"

	"github.com/prometheus/common/model"
	"github.com/prometheus/prometheus/model/labels"
	"github.com/prometheus/prometheus/tsdb/chunkenc"
)

// DeleteSeriesByLabel removes every series in one project that has labelName
// equal to labelValue across the full retention range. It counts and returns
// the number of matching series before applying tombstones. The project label
// is always added internally and can never be targeted by callers.
func (s *Store) DeleteSeriesByLabel(ctx context.Context, projectID, labelName, labelValue string) (int, error) {
	if s == nil {
		return 0, errors.New("metrics store is not configured")
	}
	if strings.TrimSpace(projectID) == "" {
		return 0, fmt.Errorf("%w: project id is required", ErrBadQuery)
	}
	labelName = strings.TrimSpace(labelName)
	if labelName == "" || labelName == ProjectLabel || !model.LegacyValidation.IsValidLabelName(labelName) {
		return 0, fmt.Errorf("%w: invalid label name", ErrBadQuery)
	}
	if s.remote {
		return 0, errors.New("metrics store is remote; series deletion is not supported")
	}
	if s.db == nil {
		return 0, errors.New("metrics tsdb is not open")
	}
	matcher, err := labels.NewMatcher(labels.MatchEqual, labelName, labelValue)
	if err != nil {
		return 0, fmt.Errorf("%w: %v", ErrBadQuery, err)
	}
	projectMatcher, err := labels.NewMatcher(labels.MatchEqual, ProjectLabel, projectID)
	if err != nil {
		return 0, fmt.Errorf("%w: %v", ErrBadQuery, err)
	}
	matchers := []*labels.Matcher{matcher, projectMatcher}
	mint, maxt := int64(math.MinInt64), int64(math.MaxInt64)

	q, err := s.db.Querier(mint, maxt)
	if err != nil {
		return 0, err
	}
	ss := q.Select(ctx, false, nil, matchers...)
	count := 0
	for ss.Next() {
		yi := ss.At().Iterator(nil)
		if yi.Next() != chunkenc.ValNone {
			count++
		}
	}
	if err := ss.Err(); err != nil {
		_ = q.Close()
		return 0, err
	}
	if err := q.Close(); err != nil {
		return 0, err
	}
	if count == 0 {
		return 0, nil
	}
	if err := s.db.Delete(ctx, mint, maxt, matchers...); err != nil {
		return 0, err
	}
	return count, nil
}
