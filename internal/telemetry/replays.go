package telemetry

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/ClickHouse/clickhouse-go/v2/lib/driver"

	"github.com/Dvorinka/crowsnest/internal/store"
)

// ReplaySessionSummary is one recorded browser session row from
// session_replay_events.
type ReplaySessionSummary struct {
	ProjectID      string    `json:"-"`
	SessionID      string    `json:"sessionId"`
	DistinctID     string    `json:"distinctId"`
	PersonID       string    `json:"personId"`
	StartedAt      time.Time `json:"startedAt"`
	EndedAt        time.Time `json:"endedAt"`
	DurationMs     int64     `json:"durationMs"`
	PageCount      int       `json:"pageCount"`
	ClickCount     int       `json:"clickCount"`
	ErrorCount     int       `json:"errorCount"`
	RageClickCount int       `json:"rageClickCount"`
	Browser        string    `json:"browser"`
	Device         string    `json:"device"`
	Country        string    `json:"country"`
	ChunkCount     int       `json:"chunkCount"`
}

type replayInsertRow struct {
	ProjectID      string    `ch:"ProjectId"`
	SessionID      string    `ch:"SessionId"`
	DistinctID     string    `ch:"DistinctId"`
	PersonID       string    `ch:"PersonId"`
	StartedAt      time.Time `ch:"StartedAt"`
	EndedAt        time.Time `ch:"EndedAt"`
	DurationMs     uint64    `ch:"DurationMs"`
	PageCount      uint32    `ch:"PageCount"`
	ClickCount     uint32    `ch:"ClickCount"`
	ErrorCount     uint32    `ch:"ErrorCount"`
	RageClickCount uint32    `ch:"RageClickCount"`
	Browser        string    `ch:"Browser"`
	Device         string    `ch:"Device"`
	Country        string    `ch:"Country"`
	ChunkCount     uint32    `ch:"ChunkCount"`
}

type replayQueryRow struct {
	SessionID      string    `ch:"SessionId"`
	DistinctID     string    `ch:"DistinctIdOut"`
	PersonID       string    `ch:"PersonIdOut"`
	StartedAt      time.Time `ch:"StartedAtOut"`
	EndedAt        time.Time `ch:"EndedAtOut"`
	DurationMs     uint64    `ch:"DurationMsOut"`
	PageCount      uint32    `ch:"PageCountOut"`
	ClickCount     uint32    `ch:"ClickCountOut"`
	ErrorCount     uint32    `ch:"ErrorCountOut"`
	RageClickCount uint32    `ch:"RageClickCountOut"`
	Browser        string    `ch:"BrowserOut"`
	Device         string    `ch:"DeviceOut"`
	Country        string    `ch:"CountryOut"`
	ChunkCount     uint32    `ch:"ChunkCountOut"`
}

func (r replayQueryRow) summary() ReplaySessionSummary {
	return ReplaySessionSummary{
		SessionID: r.SessionID, DistinctID: r.DistinctID, PersonID: r.PersonID,
		StartedAt: r.StartedAt.UTC(), EndedAt: r.EndedAt.UTC(),
		DurationMs: int64(r.DurationMs), PageCount: int(r.PageCount), ClickCount: int(r.ClickCount),
		ErrorCount: int(r.ErrorCount), RageClickCount: int(r.RageClickCount),
		Browser: r.Browser, Device: r.Device, Country: r.Country, ChunkCount: int(r.ChunkCount),
	}
}

const replaySessionSelect = `SELECT
	SessionId,
	argMax(DistinctId, EndedAt) AS DistinctIdOut,
	argMax(PersonId, EndedAt) AS PersonIdOut,
	argMax(StartedAt, EndedAt) AS StartedAtOut,
	max(EndedAt) AS EndedAtOut,
	argMax(DurationMs, EndedAt) AS DurationMsOut,
	argMax(PageCount, EndedAt) AS PageCountOut,
	argMax(ClickCount, EndedAt) AS ClickCountOut,
	argMax(ErrorCount, EndedAt) AS ErrorCountOut,
	argMax(RageClickCount, EndedAt) AS RageClickCountOut,
	argMax(Browser, EndedAt) AS BrowserOut,
	argMax(Device, EndedAt) AS DeviceOut,
	argMax(Country, EndedAt) AS CountryOut,
	argMax(ChunkCount, EndedAt) AS ChunkCountOut
FROM session_replay_events`

const replayInsertColumns = "ProjectId, SessionId, DistinctId, PersonId, StartedAt, EndedAt, DurationMs, PageCount, ClickCount, ErrorCount, RageClickCount, Browser, Device, Country, ChunkCount"

// UpsertReplaySession writes a session index row. ReplacingMergeTree(EndedAt)
// keeps the version with the latest EndedAt per (ProjectId, StartedAt, SessionId).
// The project is taken from rec.ProjectID, falling back to the request project
// carried in context.
func (s *Service) UpsertReplaySession(ctx context.Context, rec ReplaySessionSummary) error {
	if s == nil || !s.Enabled() {
		return ErrDisabled
	}
	if !s.Available(ctx) {
		return s.Err()
	}
	projectID := rec.ProjectID
	if projectID == "" {
		if pid, ok := store.ProjectFromContext(ctx); ok {
			projectID = pid
		}
	}
	if strings.TrimSpace(projectID) == "" {
		return errors.New("telemetry: replay session project id is required")
	}
	if rec.SessionID == "" {
		return errors.New("telemetry: replay session id is required")
	}
	if rec.StartedAt.IsZero() {
		if rec.EndedAt.IsZero() {
			rec.StartedAt = time.Now().UTC()
		} else {
			rec.StartedAt = rec.EndedAt.UTC()
		}
	}
	if rec.EndedAt.IsZero() {
		rec.EndedAt = rec.StartedAt
	}
	rec.StartedAt = rec.StartedAt.UTC()
	rec.EndedAt = rec.EndedAt.UTC()
	if rec.DurationMs < 0 {
		rec.DurationMs = 0
	}
	if rec.PageCount < 0 {
		rec.PageCount = 0
	}
	if rec.ClickCount < 0 {
		rec.ClickCount = 0
	}
	if rec.ErrorCount < 0 {
		rec.ErrorCount = 0
	}
	if rec.RageClickCount < 0 {
		rec.RageClickCount = 0
	}
	if rec.ChunkCount < 0 {
		rec.ChunkCount = 0
	}
	if rec.PersonID == "" && rec.DistinctID != "" {
		rec.PersonID = PersonID(projectID, rec.DistinctID)
	}
	wctx, cancel := context.WithTimeout(ctx, productAnalyticsWriteTimeout)
	defer cancel()
	row := replayInsertRow{
		ProjectID: projectID, SessionID: rec.SessionID, DistinctID: rec.DistinctID, PersonID: rec.PersonID,
		StartedAt: rec.StartedAt, EndedAt: rec.EndedAt, DurationMs: uint64(rec.DurationMs),
		PageCount: uint32(rec.PageCount), ClickCount: uint32(rec.ClickCount),
		ErrorCount: uint32(rec.ErrorCount), RageClickCount: uint32(rec.RageClickCount),
		Browser: rec.Browser, Device: rec.Device, Country: rec.Country, ChunkCount: uint32(rec.ChunkCount),
	}
	batch, err := s.write.PrepareBatch(wctx, "INSERT INTO session_replay_events ("+replayInsertColumns+")")
	if err != nil {
		return fmt.Errorf("telemetry: prepare session_replay_events insert: %w", err)
	}
	if err := batch.AppendStruct(&row); err != nil {
		return fmt.Errorf("telemetry: append session_replay_events row: %w", err)
	}
	if err := batch.Send(); err != nil {
		return fmt.Errorf("telemetry: insert session_replay_events: %w", err)
	}
	return nil
}

// ListReplaySessions returns replay sessions for a project whose StartedAt lies
// within [start, end], optionally filtered to sessions with errors or rage
// clicks. The latest version per session is selected by argMax(EndedAt).
func (s *Service) ListReplaySessions(ctx context.Context, projectID string, start, end time.Time, errorsOnly bool, limit int) ([]ReplaySessionSummary, error) {
	if s == nil || !s.Enabled() || s.read == nil {
		return nil, ErrDisabled
	}
	if !s.Available(ctx) {
		return nil, s.Err()
	}
	if strings.TrimSpace(projectID) == "" {
		return nil, errors.New("telemetry: project id is required")
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	where := `ProjectId = ? AND StartedAt >= ? AND StartedAt <= ?`
	args := []any{projectID, start.UTC(), end.UTC()}
	having := ""
	if errorsOnly {
		having = `argMax(ErrorCount, EndedAt) > 0 OR argMax(RageClickCount, EndedAt) > 0`
	}
	return s.queryReplaySessions(ctx, where, having, args, limit)
}

// GetReplaySession loads one replay session index row. It returns
// ErrPersonNotFound when the session does not exist for the project.
func (s *Service) GetReplaySession(ctx context.Context, projectID, sessionID string) (ReplaySessionSummary, error) {
	if s == nil || !s.Enabled() || s.read == nil {
		return ReplaySessionSummary{}, ErrDisabled
	}
	if !s.Available(ctx) {
		return ReplaySessionSummary{}, s.Err()
	}
	if strings.TrimSpace(projectID) == "" {
		return ReplaySessionSummary{}, errors.New("telemetry: project id is required")
	}
	if sessionID == "" {
		return ReplaySessionSummary{}, ErrPersonNotFound
	}
	qctx, cancel := s.readContext(ctx, 10*time.Second)
	defer cancel()
	query := replaySessionSelect + ` WHERE ProjectId = ? AND SessionId = ? GROUP BY SessionId LIMIT 1`
	var rows []replayQueryRow
	if err := s.read.Select(qctx, &rows, query, projectID, sessionID); err != nil {
		return ReplaySessionSummary{}, fmt.Errorf("telemetry: get replay session: %w", err)
	}
	if len(rows) == 0 {
		return ReplaySessionSummary{}, ErrPersonNotFound
	}
	return rows[0].summary(), nil
}

// ReplaySessionsByDistinctID returns replay sessions for a distinct ID,
// including sessions recorded under a canonical person ID or an alias mapped to
// the same person.
func (s *Service) ReplaySessionsByDistinctID(ctx context.Context, projectID, distinctID string, limit int) ([]ReplaySessionSummary, error) {
	if s == nil || !s.Enabled() || s.read == nil {
		return nil, ErrDisabled
	}
	if !s.Available(ctx) {
		return nil, s.Err()
	}
	if strings.TrimSpace(projectID) == "" {
		return nil, errors.New("telemetry: project id is required")
	}
	if distinctID == "" {
		return []ReplaySessionSummary{}, nil
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	pids, distincts, err := s.resolveProjectIdentity(ctx, s.read, projectID, distinctID)
	if err != nil {
		return nil, err
	}
	return s.listReplaySessionsForIdentity(ctx, projectID, pids, distincts, limit)
}

func (s *Service) listReplaySessionsForIdentity(ctx context.Context, projectID string, pids, distincts []string, limit int) ([]ReplaySessionSummary, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	args := []any{projectID}
	pred := identityPredicate(pids, distincts, &args)
	if pred == "" {
		return []ReplaySessionSummary{}, nil
	}
	where := `ProjectId = ? AND ` + pred
	return s.queryReplaySessions(ctx, where, "", args, limit)
}

func (s *Service) queryReplaySessions(ctx context.Context, where, having string, args []any, limit int) ([]ReplaySessionSummary, error) {
	qctx, cancel := s.readContext(ctx, 10*time.Second)
	defer cancel()
	query := replaySessionSelect + ` WHERE ` + where + ` GROUP BY SessionId`
	if having != "" {
		query += ` HAVING ` + having
	}
	query += ` ORDER BY EndedAtOut DESC, SessionId ASC LIMIT ?`
	allArgs := make([]any, 0, len(args)+1)
	allArgs = append(allArgs, args...)
	allArgs = append(allArgs, limit)
	var rows []replayQueryRow
	if err := s.read.Select(qctx, &rows, query, allArgs...); err != nil {
		return nil, fmt.Errorf("telemetry: list replay sessions: %w", err)
	}
	out := make([]ReplaySessionSummary, 0, len(rows))
	for _, r := range rows {
		out = append(out, r.summary())
	}
	return out, nil
}

// DeleteReplaySessionsByDistinctID deletes replay index rows for a distinct ID
// and its resolved person/aliases. It returns the number of rows counted before
// the mutation.
func (s *Service) DeleteReplaySessionsByDistinctID(ctx context.Context, projectID, distinctID string) (int64, error) {
	if s == nil || !s.Enabled() {
		return 0, ErrDisabled
	}
	if !s.Available(ctx) {
		return 0, s.Err()
	}
	if strings.TrimSpace(projectID) == "" || distinctID == "" {
		return 0, errors.New("telemetry: project id and distinct id are required")
	}
	pids, distincts, err := s.resolveProjectIdentity(ctx, s.write, projectID, distinctID)
	if err != nil {
		return 0, err
	}
	args := []any{projectID}
	pred := identityPredicate(pids, distincts, &args)
	if pred == "" {
		return 0, nil
	}
	wctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	var count uint64
	if err := s.write.QueryRow(wctx, `SELECT uniqExact(SessionId) FROM session_replay_events WHERE ProjectId = ? AND `+pred, args...).Scan(&count); err != nil {
		return 0, fmt.Errorf("telemetry: count replay sessions: %w", err)
	}
	if err := s.write.Exec(wctx, `ALTER TABLE session_replay_events DELETE WHERE ProjectId = ? AND `+pred+` SETTINGS mutations_sync = 2`, args...); err != nil {
		return 0, fmt.Errorf("telemetry: delete replay sessions: %w", err)
	}
	return int64(count), nil
}

// resolveProjectIdentity resolves a distinct ID to its canonical person ID and
// all distinct IDs mapped to that person, including the deterministic person ID
// derived from the requested distinct ID.
func (s *Service) resolveProjectIdentity(ctx context.Context, conn driver.Conn, projectID, distinctID string) (pids []string, distincts []string, err error) {
	qctx, cancel := s.queryContextFor(ctx, conn, 10*time.Second)
	defer cancel()
	var mapped string
	query := `SELECT argMax(PersonId, LastSeenAt) FROM person_distinct_ids WHERE ProjectId = ? AND DistinctId = ?`
	if err := conn.QueryRow(qctx, query, projectID, distinctID).Scan(&mapped); err != nil {
		return nil, nil, fmt.Errorf("telemetry: resolve distinct id: %w", err)
	}
	pidSet := map[string]struct{}{PersonID(projectID, distinctID): {}, distinctID: {}}
	distinctSet := map[string]struct{}{distinctID: {}}
	loadMapped := func(pid string) ([]string, error) {
		listQuery := `SELECT groupUniqArray(DistinctId) AS DistinctIds FROM (
			SELECT DistinctId, argMax(PersonId, LastSeenAt) AS ResolvedPersonId
			FROM person_distinct_ids
			WHERE ProjectId = ?
			GROUP BY DistinctId
		) WHERE ResolvedPersonId = ?`
		var rows []struct {
			DistinctIDs []string `ch:"DistinctIds"`
		}
		if err := conn.Select(qctx, &rows, listQuery, projectID, pid); err != nil {
			return nil, err
		}
		if len(rows) == 0 {
			return nil, nil
		}
		return rows[0].DistinctIDs, nil
	}
	lookupPID := mapped
	if lookupPID == "" {
		// The requested value may itself be a person ID.
		lookupPID = distinctID
	}
	if lookupPID != "" {
		ids, err := loadMapped(lookupPID)
		if err != nil {
			return nil, nil, fmt.Errorf("telemetry: resolve mapped distinct ids: %w", err)
		}
		if len(ids) > 0 {
			if mapped == "" {
				mapped = distinctID
			}
			pidSet[mapped] = struct{}{}
			for _, id := range ids {
				if id != "" {
					distinctSet[id] = struct{}{}
				}
			}
		} else if mapped != "" {
			pidSet[mapped] = struct{}{}
		}
	}
	return sortedKeys(pidSet), sortedKeys(distinctSet), nil
}

func (s *Service) queryContextFor(ctx context.Context, conn driver.Conn, timeout time.Duration) (context.Context, context.CancelFunc) {
	if s.read != nil && conn == s.read && s.ownRead {
		return s.readContext(ctx, timeout)
	}
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	return context.WithTimeout(ctx, timeout)
}

func identityPredicate(pids, distincts []string, args *[]any) string {
	parts := make([]string, 0, 2)
	if len(pids) > 0 {
		parts = append(parts, "PersonId IN ("+sqlPlaceholders(len(pids))+")")
		for _, v := range pids {
			*args = append(*args, v)
		}
	}
	if len(distincts) > 0 {
		parts = append(parts, "DistinctId IN ("+sqlPlaceholders(len(distincts))+")")
		for _, v := range distincts {
			*args = append(*args, v)
		}
	}
	if len(parts) == 0 {
		return ""
	}
	return "(" + strings.Join(parts, " OR ") + ")"
}
