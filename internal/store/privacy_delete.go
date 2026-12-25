package store

import (
	"context"
	"strings"
	"time"
)

// PersonDeleteResult counts rows removed for one distinct ID in Postgres.
type PersonDeleteResult struct {
	AppEvents               int64
	IssueUsers              int64
	ErrorEvents             int64
	ReleaseSessions         int64
	Attachments             int64
	OrphanedAttachmentBlobs []string
}

// Total is the number of rows deleted or scrubbed in Postgres.
func (r PersonDeleteResult) Total() int64 {
	return r.AppEvents + r.IssueUsers + r.ErrorEvents + r.ReleaseSessions + r.Attachments
}

const errorEventDistinctPredicate = `(
	EXISTS (
		SELECT 1 FROM jsonb_each_text(
			CASE WHEN jsonb_typeof(user_context) = 'object' THEN user_context ELSE '{}'::jsonb END
		) AS kv WHERE kv.value = $2
	)
	OR EXISTS (
		SELECT 1 FROM jsonb_each_text(
			CASE WHEN jsonb_typeof(tags) = 'object' THEN tags ELSE '{}'::jsonb END
		) AS kv WHERE kv.value = $2
	)
)`

// DeletePersonPostgres removes the resolved project's local rows for one
// distinct ID: app events, issue user links, release sessions, matching error
// event rows and their attachment metadata. Attachment blob paths that no
// longer have any metadata reference are returned so the blobs store can
// delete the local files.
func (s *Store) DeletePersonPostgres(ctx context.Context, distinctID string) (PersonDeleteResult, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return PersonDeleteResult{}, err
	}
	distinctID = strings.TrimSpace(distinctID)
	if distinctID == "" || strings.ContainsRune(distinctID, 0) {
		return PersonDeleteResult{}, ErrInvalid
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return PersonDeleteResult{}, err
	}
	defer tx.Rollback(ctx)

	var out PersonDeleteResult
	tag, err := tx.Exec(ctx, `DELETE FROM app_events WHERE project_id = $1 AND distinct_id = $2`, projectID, distinctID)
	if err != nil {
		return PersonDeleteResult{}, err
	}
	out.AppEvents = tag.RowsAffected()

	tag, err = tx.Exec(ctx, `DELETE FROM issue_users WHERE project_id = $1 AND distinct_id = $2`, projectID, distinctID)
	if err != nil {
		return PersonDeleteResult{}, err
	}
	out.IssueUsers = tag.RowsAffected()

	tag, err = tx.Exec(ctx, `DELETE FROM release_sessions WHERE project_id = $1 AND distinct_id = $2`, projectID, distinctID)
	if err != nil {
		return PersonDeleteResult{}, err
	}
	out.ReleaseSessions = tag.RowsAffected()

	rows, err := tx.Query(ctx, `
		SELECT DISTINCT event_id FROM error_events
		WHERE project_id = $1 AND `+errorEventDistinctPredicate, projectID, distinctID)
	if err != nil {
		return PersonDeleteResult{}, err
	}
	eventIDs := []string{}
	for rows.Next() {
		var eventID string
		if err := rows.Scan(&eventID); err != nil {
			rows.Close()
			return PersonDeleteResult{}, err
		}
		eventIDs = append(eventIDs, eventID)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return PersonDeleteResult{}, err
	}
	if len(eventIDs) > 0 {
		attachmentRows, err := tx.Query(ctx, `
			DELETE FROM error_attachments
			WHERE project_id = $1 AND event_id = ANY($2::text[])
			RETURNING blob_path`, projectID, eventIDs)
		if err != nil {
			return PersonDeleteResult{}, err
		}
		paths := map[string]struct{}{}
		for attachmentRows.Next() {
			var path string
			if err := attachmentRows.Scan(&path); err != nil {
				attachmentRows.Close()
				return PersonDeleteResult{}, err
			}
			out.Attachments++
			if strings.TrimSpace(path) != "" {
				paths[path] = struct{}{}
			}
		}
		attachmentRows.Close()
		if err := attachmentRows.Err(); err != nil {
			return PersonDeleteResult{}, err
		}
		if len(paths) > 0 {
			candidates := make([]string, 0, len(paths))
			for path := range paths {
				candidates = append(candidates, path)
			}
			referenced := map[string]struct{}{}
			refRows, err := tx.Query(ctx, `
				SELECT DISTINCT blob_path FROM error_attachments
				WHERE blob_path = ANY($1::text[])`, candidates)
			if err != nil {
				return PersonDeleteResult{}, err
			}
			for refRows.Next() {
				var path string
				if err := refRows.Scan(&path); err != nil {
					refRows.Close()
					return PersonDeleteResult{}, err
				}
				referenced[path] = struct{}{}
			}
			refRows.Close()
			if err := refRows.Err(); err != nil {
				return PersonDeleteResult{}, err
			}
			for _, path := range candidates {
				if _, ok := referenced[path]; !ok {
					out.OrphanedAttachmentBlobs = append(out.OrphanedAttachmentBlobs, path)
				}
			}
		}
		tag, err = tx.Exec(ctx, `
			DELETE FROM error_events
			WHERE project_id = $1 AND event_id = ANY($2::text[])`, projectID, eventIDs)
		if err != nil {
			return PersonDeleteResult{}, err
		}
		out.ErrorEvents = tag.RowsAffected()
	}
	if err := tx.Commit(ctx); err != nil {
		return PersonDeleteResult{}, err
	}
	return out, nil
}
