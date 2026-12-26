package telemetry

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/ClickHouse/clickhouse-go/v2"
)

// ProductEvent is one normalized product analytics event written to ClickHouse.
type ProductEvent struct {
	EventID           string
	ProjectID         string
	WorkspaceID       string
	Event             string
	DistinctID        string
	PersonID          string
	Timestamp         time.Time
	Properties        map[string]string
	SetProperties     map[string]string
	SetOnceProperties map[string]string
	AliasDistinctID   string
	Source            string
}

// PersonID returns the deterministic person identifier for a project-scoped
// distinct ID: "per_" + hex(sha256(projectID + NUL + distinctID)[:8]).
func PersonID(projectID, distinctID string) string {
	sum := sha256.Sum256([]byte(projectID + "\x00" + distinctID))
	return "per_" + hex.EncodeToString(sum[:8])
}

type productEventInsertRow struct {
	EventID           string            `ch:"EventId"`
	ProjectID         string            `ch:"ProjectId"`
	WorkspaceID       string            `ch:"WorkspaceId"`
	Timestamp         time.Time         `ch:"Timestamp"`
	Event             string            `ch:"Event"`
	DistinctID        string            `ch:"DistinctId"`
	PersonID          string            `ch:"PersonId"`
	Properties        map[string]string `ch:"Properties"`
	Source            string            `ch:"Source"`
	IngestDedupeToken string            `ch:"IngestDedupeToken"`
}

type personInsertRow struct {
	ProjectID   string            `ch:"ProjectId"`
	PersonID    string            `ch:"PersonId"`
	Properties  map[string]string `ch:"Properties"`
	DistinctIDs []string          `ch:"DistinctIds"`
	FirstSeenAt time.Time         `ch:"FirstSeenAt"`
	LastSeenAt  time.Time         `ch:"LastSeenAt"`
}

type personDistinctIDInsertRow struct {
	ProjectID   string    `ch:"ProjectId"`
	DistinctID  string    `ch:"DistinctId"`
	PersonID    string    `ch:"PersonId"`
	FirstSeenAt time.Time `ch:"FirstSeenAt"`
	LastSeenAt  time.Time `ch:"LastSeenAt"`
}

type personDistinctIDState struct {
	DistinctID  string    `ch:"DistinctId"`
	PersonID    string    `ch:"ResolvedPersonId"`
	FirstSeenAt time.Time `ch:"FirstSeen"`
	LastSeenAt  time.Time `ch:"LastSeen"`
}

type personStateRow struct {
	PersonID    string            `ch:"PersonId"`
	Properties  map[string]string `ch:"Props"`
	DistinctIDs []string          `ch:"DistinctIdsList"`
	FirstSeenAt time.Time         `ch:"FirstSeen"`
	LastSeenAt  time.Time         `ch:"LastSeen"`
}

type personBatchState struct {
	projectID  string
	personID   string
	properties map[string]string
	setOnce    map[string]string
	distincts  []string
	distinct   map[string]struct{}
	firstSeen  time.Time
	lastSeen   time.Time
}

type distinctBatchState struct {
	projectID  string
	distinctID string
	firstSeen  time.Time
	lastSeen   time.Time
}

const (
	productEventsInsertColumns   = "EventId, ProjectId, WorkspaceId, Timestamp, Event, DistinctId, PersonId, Properties, Source, IngestDedupeToken"
	personsInsertColumns         = "ProjectId, PersonId, Properties, DistinctIds, FirstSeenAt, LastSeenAt"
	personDistinctIDsInsertCols  = "ProjectId, DistinctId, PersonId, FirstSeenAt, LastSeenAt"
	productInsertTimeout         = 15 * time.Second
	productAnalyticsWriteTimeout = 20 * time.Second
)

// InsertProductEvents writes product events and keeps the project-scoped
// identity tables (persons and person_distinct_ids) up to date. It is a no-op
// when ClickHouse is disabled or currently unavailable.
func (s *Service) InsertProductEvents(ctx context.Context, events []ProductEvent) error {
	if s == nil || !s.Enabled() || len(events) == 0 {
		return nil
	}
	if !s.Available(ctx) {
		return nil
	}
	wctx, cancel := context.WithTimeout(ctx, productAnalyticsWriteTimeout)
	defer cancel()

	normalized := make([]ProductEvent, 0, len(events))
	for _, ev := range events {
		if strings.TrimSpace(ev.ProjectID) == "" {
			return errors.New("telemetry: product event project id is required")
		}
		if ev.Timestamp.IsZero() {
			ev.Timestamp = time.Now().UTC()
		} else {
			ev.Timestamp = ev.Timestamp.UTC()
		}
		if ev.Properties == nil {
			ev.Properties = map[string]string{}
		}
		if ev.EventID == "" {
			ev.EventID = derivedEventID(ev)
		}
		normalized = append(normalized, ev)
	}
	token := productBatchToken(normalized)

	// Existing distinct ID mappings settle the canonical person ID.
	wanted := map[string]map[string]struct{}{}
	projectSet := func(project string) map[string]struct{} {
		set := wanted[project]
		if set == nil {
			set = map[string]struct{}{}
			wanted[project] = set
		}
		return set
	}
	for _, ev := range normalized {
		set := projectSet(ev.ProjectID)
		if ev.DistinctID != "" {
			set[ev.DistinctID] = struct{}{}
		}
		if ev.AliasDistinctID != "" {
			set[ev.AliasDistinctID] = struct{}{}
		}
	}
	existingMappings := map[string]personDistinctIDState{}
	for project, set := range wanted {
		if len(set) == 0 {
			continue
		}
		ids := sortedKeys(set)
		query := `SELECT DistinctId,
			argMax(PersonId, LastSeenAt) AS ResolvedPersonId,
			min(FirstSeenAt) AS FirstSeen,
			max(LastSeenAt) AS LastSeen
		FROM person_distinct_ids
		WHERE ProjectId = ? AND DistinctId IN (` + sqlPlaceholders(len(ids)) + `)
		GROUP BY DistinctId`
		args := make([]any, 0, len(ids)+1)
		args = append(args, project)
		for _, id := range ids {
			args = append(args, id)
		}
		var rows []personDistinctIDState
		if err := s.write.Select(wctx, &rows, query, args...); err != nil {
			return fmt.Errorf("telemetry: load distinct ids: %w", err)
		}
		for _, row := range rows {
			existingMappings[personKey(project, row.DistinctID)] = row
		}
	}

	resolved := map[string]string{}
	for k, row := range existingMappings {
		resolved[k] = row.PersonID
	}

	personStates := map[string]*personBatchState{}
	distinctStates := map[string]*distinctBatchState{}
	getPerson := func(project, pid string) *personBatchState {
		key := personKey(project, pid)
		st := personStates[key]
		if st == nil {
			st = &personBatchState{
				projectID:  project,
				personID:   pid,
				properties: map[string]string{},
				setOnce:    map[string]string{},
				distinct:   map[string]struct{}{},
			}
			personStates[key] = st
		}
		return st
	}
	getDistinct := func(project, distinctID string, ts time.Time) *distinctBatchState {
		key := personKey(project, distinctID)
		st := distinctStates[key]
		if st == nil {
			st = &distinctBatchState{projectID: project, distinctID: distinctID, firstSeen: ts, lastSeen: ts}
			distinctStates[key] = st
			return st
		}
		if ts.Before(st.firstSeen) {
			st.firstSeen = ts
		}
		if ts.After(st.lastSeen) {
			st.lastSeen = ts
		}
		return st
	}

	eventRows := make([]productEventInsertRow, 0, len(normalized))
	for _, ev := range normalized {
		pid := ev.PersonID
		if pid == "" && ev.DistinctID != "" {
			pid = resolved[personKey(ev.ProjectID, ev.DistinctID)]
		}
		if pid == "" && ev.DistinctID != "" {
			pid = PersonID(ev.ProjectID, ev.DistinctID)
		}
		if pid == "" {
			pid = PersonID(ev.ProjectID, ev.PersonID)
		}
		if ev.DistinctID != "" {
			resolved[personKey(ev.ProjectID, ev.DistinctID)] = pid
			getDistinct(ev.ProjectID, ev.DistinctID, ev.Timestamp)
		}
		if ev.AliasDistinctID != "" {
			resolved[personKey(ev.ProjectID, ev.AliasDistinctID)] = pid
			getDistinct(ev.ProjectID, ev.AliasDistinctID, ev.Timestamp)
		}

		eventRows = append(eventRows, productEventInsertRow{
			EventID: ev.EventID, ProjectID: ev.ProjectID, WorkspaceID: ev.WorkspaceID,
			Timestamp: ev.Timestamp, Event: ev.Event, DistinctID: ev.DistinctID, PersonID: pid,
			Properties: nonNilMap(ev.Properties), Source: ev.Source, IngestDedupeToken: token,
		})

		st := getPerson(ev.ProjectID, pid)
		if st.firstSeen.IsZero() || ev.Timestamp.Before(st.firstSeen) {
			st.firstSeen = ev.Timestamp
		}
		if st.lastSeen.IsZero() || ev.Timestamp.After(st.lastSeen) {
			st.lastSeen = ev.Timestamp
		}
		if ev.DistinctID != "" {
			if _, ok := st.distinct[ev.DistinctID]; !ok {
				st.distinct[ev.DistinctID] = struct{}{}
				st.distincts = append(st.distincts, ev.DistinctID)
			}
		}
		if ev.AliasDistinctID != "" {
			if _, ok := st.distinct[ev.AliasDistinctID]; !ok {
				st.distinct[ev.AliasDistinctID] = struct{}{}
				st.distincts = append(st.distincts, ev.AliasDistinctID)
			}
		}
		for k, v := range ev.SetOnceProperties {
			if _, ok := st.setOnce[k]; !ok {
				st.setOnce[k] = v
			}
		}
		for k, v := range ev.SetProperties {
			st.properties[k] = v
		}
	}

	// Load existing person state so set-once values and distinct IDs survive
	// out-of-order batches, then write merged replacement rows.
	existingPersons := map[string]personStateRow{}
	byProject := map[string]map[string]struct{}{}
	for _, st := range personStates {
		set := byProject[st.projectID]
		if set == nil {
			set = map[string]struct{}{}
			byProject[st.projectID] = set
		}
		set[st.personID] = struct{}{}
	}
	for project, set := range byProject {
		ids := sortedKeys(set)
		query := `SELECT PersonId,
			argMax(Properties, LastSeenAt) AS Props,
			argMax(DistinctIds, LastSeenAt) AS DistinctIdsList,
			min(FirstSeenAt) AS FirstSeen,
			max(LastSeenAt) AS LastSeen
		FROM persons
		WHERE ProjectId = ? AND PersonId IN (` + sqlPlaceholders(len(ids)) + `)
		GROUP BY PersonId`
		args := make([]any, 0, len(ids)+1)
		args = append(args, project)
		for _, id := range ids {
			args = append(args, id)
		}
		var rows []personStateRow
		if err := s.write.Select(wctx, &rows, query, args...); err != nil {
			return fmt.Errorf("telemetry: load person state: %w", err)
		}
		for _, row := range rows {
			existingPersons[personKey(project, row.PersonID)] = row
		}
	}

	personRows := make([]personInsertRow, 0, len(personStates))
	for key, st := range personStates {
		existing := existingPersons[key]
		props := map[string]string{}
		for k, v := range existing.Properties {
			props[k] = v
		}
		for k, v := range st.setOnce {
			if _, ok := props[k]; !ok {
				props[k] = v
			}
		}
		for k, v := range st.properties {
			props[k] = v
		}
		distincts := make([]string, 0, len(existing.DistinctIDs)+len(st.distincts))
		seen := map[string]struct{}{}
		for _, id := range existing.DistinctIDs {
			if id == "" {
				continue
			}
			if _, ok := seen[id]; ok {
				continue
			}
			seen[id] = struct{}{}
			distincts = append(distincts, id)
		}
		for _, id := range st.distincts {
			if _, ok := seen[id]; ok {
				continue
			}
			seen[id] = struct{}{}
			distincts = append(distincts, id)
		}
		firstSeen := st.firstSeen
		if !existing.FirstSeenAt.IsZero() && (firstSeen.IsZero() || existing.FirstSeenAt.Before(firstSeen)) {
			firstSeen = existing.FirstSeenAt
		}
		lastSeen := st.lastSeen
		if existing.LastSeenAt.After(lastSeen) {
			lastSeen = existing.LastSeenAt
		}
		personRows = append(personRows, personInsertRow{
			ProjectID: st.projectID, PersonID: st.personID, Properties: props, DistinctIDs: distincts,
			FirstSeenAt: firstSeen, LastSeenAt: lastSeen,
		})
	}
	sort.Slice(personRows, func(i, j int) bool {
		if personRows[i].ProjectID != personRows[j].ProjectID {
			return personRows[i].ProjectID < personRows[j].ProjectID
		}
		return personRows[i].PersonID < personRows[j].PersonID
	})

	distinctRows := make([]personDistinctIDInsertRow, 0, len(distinctStates))
	for key, st := range distinctStates {
		existing := existingMappings[key]
		firstSeen := st.firstSeen
		if !existing.FirstSeenAt.IsZero() && (firstSeen.IsZero() || existing.FirstSeenAt.Before(firstSeen)) {
			firstSeen = existing.FirstSeenAt
		}
		lastSeen := st.lastSeen
		if existing.LastSeenAt.After(lastSeen) {
			lastSeen = existing.LastSeenAt
		}
		pid := resolved[key]
		if pid == "" {
			pid = existing.PersonID
		}
		if pid == "" {
			pid = PersonID(st.projectID, st.distinctID)
		}
		distinctRows = append(distinctRows, personDistinctIDInsertRow{
			ProjectID: st.projectID, DistinctID: st.distinctID, PersonID: pid,
			FirstSeenAt: firstSeen, LastSeenAt: lastSeen,
		})
	}
	sort.Slice(distinctRows, func(i, j int) bool {
		if distinctRows[i].ProjectID != distinctRows[j].ProjectID {
			return distinctRows[i].ProjectID < distinctRows[j].ProjectID
		}
		return distinctRows[i].DistinctID < distinctRows[j].DistinctID
	})

	if len(eventRows) > 0 {
		insCtx := clickhouse.Context(wctx, clickhouse.WithSettings(clickhouse.Settings{"insert_deduplication_token": token}))
		batch, err := s.write.PrepareBatch(insCtx, "INSERT INTO product_events ("+productEventsInsertColumns+")")
		if err != nil {
			return fmt.Errorf("telemetry: prepare product_events insert: %w", err)
		}
		for i := range eventRows {
			if err := batch.AppendStruct(&eventRows[i]); err != nil {
				return fmt.Errorf("telemetry: append product_events row: %w", err)
			}
		}
		if err := batch.Send(); err != nil {
			return fmt.Errorf("telemetry: insert product_events: %w", err)
		}
	}
	if len(personRows) > 0 {
		batch, err := s.write.PrepareBatch(wctx, "INSERT INTO persons ("+personsInsertColumns+")")
		if err != nil {
			return fmt.Errorf("telemetry: prepare persons insert: %w", err)
		}
		for i := range personRows {
			if err := batch.AppendStruct(&personRows[i]); err != nil {
				return fmt.Errorf("telemetry: append persons row: %w", err)
			}
		}
		if err := batch.Send(); err != nil {
			return fmt.Errorf("telemetry: insert persons: %w", err)
		}
	}
	if len(distinctRows) > 0 {
		batch, err := s.write.PrepareBatch(wctx, "INSERT INTO person_distinct_ids ("+personDistinctIDsInsertCols+")")
		if err != nil {
			return fmt.Errorf("telemetry: prepare person_distinct_ids insert: %w", err)
		}
		for i := range distinctRows {
			if err := batch.AppendStruct(&distinctRows[i]); err != nil {
				return fmt.Errorf("telemetry: append person_distinct_ids row: %w", err)
			}
		}
		if err := batch.Send(); err != nil {
			return fmt.Errorf("telemetry: insert person_distinct_ids: %w", err)
		}
	}
	return nil
}

func derivedEventID(ev ProductEvent) string {
	clone := ev
	clone.EventID = ""
	raw, _ := json.Marshal(clone)
	sum := sha256.Sum256(raw)
	return "evt_" + hex.EncodeToString(sum[:12])
}

func productBatchToken(events []ProductEvent) string {
	raw, _ := json.Marshal(events)
	sum := sha256.Sum256(raw)
	return "product-events-" + hex.EncodeToString(sum[:16])
}

func personKey(projectID, value string) string {
	return projectID + "\x00" + value
}

func nonNilMap(in map[string]string) map[string]string {
	if in == nil {
		return map[string]string{}
	}
	return in
}

func sqlPlaceholders(n int) string {
	if n <= 0 {
		return ""
	}
	return strings.TrimSuffix(strings.Repeat("?,", n), ",")
}

func sortedKeys(set map[string]struct{}) []string {
	out := make([]string, 0, len(set))
	for k := range set {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
