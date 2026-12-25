package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gin-gonic/gin"

	"github.com/Dvorinka/crowsnest/internal/blobstore"
	apperrors "github.com/Dvorinka/crowsnest/internal/errors"
	"github.com/Dvorinka/crowsnest/internal/store"
	"github.com/Dvorinka/crowsnest/internal/telemetry"
)

var deletionStoreOrder = []string{"postgres", "clickhouse", "tsdb", "blobs"}

func validDeletionText(raw string) (string, bool) {
	v := strings.TrimSpace(raw)
	if v == "" || utf8.RuneCountInString(v) > 200 || strings.ContainsRune(v, 0) {
		return "", false
	}
	return v, true
}

func actorLabel(u store.User) string {
	if strings.TrimSpace(u.Email) != "" {
		return strings.TrimSpace(u.Email)
	}
	return strings.TrimSpace(u.ID)
}

func requireDeletionAdmin(c *gin.Context) bool {
	if !requireProjectWrite(c) {
		return false
	}
	return requireWorkspaceRole(c, "owner", "admin")
}

func initialDeletionStores(now time.Time) []store.DeletionStoreProgress {
	out := make([]store.DeletionStoreProgress, 0, len(deletionStoreOrder))
	for _, name := range deletionStoreOrder {
		out = append(out, store.DeletionStoreProgress{
			Store: name, Status: "pending", UpdatedAt: now,
		})
	}
	return out
}

func resetDeletionStores(existing []store.DeletionStoreProgress, now time.Time) []store.DeletionStoreProgress {
	previous := map[string]store.DeletionStoreProgress{}
	for _, p := range existing {
		previous[p.Store] = p
	}
	out := make([]store.DeletionStoreProgress, 0, len(deletionStoreOrder))
	for _, name := range deletionStoreOrder {
		out = append(out, store.DeletionStoreProgress{
			Store:     name,
			Status:    "pending",
			Deleted:   previous[name].Deleted,
			UpdatedAt: now,
		})
	}
	return out
}

func deletionOverallStatus(stores []store.DeletionStoreProgress) string {
	pending, done, failed := 0, 0, 0
	for _, p := range stores {
		switch p.Status {
		case "done":
			done++
		case "failed":
			failed++
		default:
			pending++
		}
	}
	switch {
	case pending > 0:
		return "pending"
	case failed == 0 && len(stores) > 0:
		return "completed"
	case done == 0 && failed > 0:
		return "failed"
	case done > 0 && failed > 0:
		return "partial"
	default:
		return "pending"
	}
}

func deletionCleanText(s string) string {
	s = strings.Join(strings.Fields(strings.TrimSpace(s)), " ")
	runes := []rune(s)
	if len(runes) > 300 {
		return string(runes[:297]) + "..."
	}
	return s
}

type deletionStoreOutcome struct {
	status  string
	deleted int64
	detail  string
	errText string
}

func deletionDone(deleted int64, detail string) deletionStoreOutcome {
	return deletionStoreOutcome{status: "done", deleted: deleted, detail: detail}
}

func deletionFailed(deleted int64, detail, errText string) deletionStoreOutcome {
	return deletionStoreOutcome{status: "failed", deleted: deleted, detail: detail, errText: errText}
}

type deletionExecution struct {
	h               *handlers
	projectID       string
	distinctID      string
	sessions        []string
	sessionsLoaded  bool
	attachmentPaths []string
}

func appendUniqueString(list []string, value string) []string {
	if value == "" {
		return list
	}
	for _, item := range list {
		if item == value {
			return list
		}
	}
	return append(list, value)
}

// localReplaySessionsForDistinct scans this project's replay blobs through the
// configured blob store when ClickHouse is not configured or unavailable.
func (x *deletionExecution) localReplaySessionsForDistinct(ctx context.Context) ([]string, error) {
	blobs := x.h.blobStore()
	proj := safeReplayPathID(x.projectID)
	if proj == "" {
		return nil, nil
	}
	keys, err := blobs.List(ctx, "replays/"+proj+"/")
	if err != nil {
		if errors.Is(err, blobstore.ErrNotFound) {
			return nil, nil
		}
		return nil, err
	}
	seen := map[string]bool{}
	out := []string{}
	for _, key := range keys {
		rest := strings.TrimPrefix(key, "replays/"+proj+"/")
		sessionID, _, ok := strings.Cut(rest, "/")
		if !ok || sessionID == "" || seen[sessionID] {
			continue
		}
		eventsList, err := readReplayChunkEventsStore(ctx, blobs, x.projectID, sessionID)
		if err != nil {
			continue
		}
		if distinctFromReplayEvents(eventsList) == x.distinctID {
			seen[sessionID] = true
			out = append(out, sessionID)
			if len(out) >= 200 {
				break
			}
		}
	}
	return out, nil
}

func (x *deletionExecution) discoverReplaySessions(ctx context.Context) error {
	if x.sessionsLoaded {
		return nil
	}
	tel := x.h.telemetry
	if tel != nil && tel.Enabled() && tel.Available(ctx) {
		sessions, err := tel.ReplaySessionsByDistinctID(ctx, x.projectID, x.distinctID, 200)
		if err != nil {
			return err
		}
		for _, session := range sessions {
			x.sessions = appendUniqueString(x.sessions, session.SessionID)
		}
		x.sessionsLoaded = true
		return nil
	}
	if strings.TrimSpace(x.h.dataDir) == "" && x.h.blobs == nil {
		x.sessionsLoaded = true
		return nil
	}
	ids, err := x.localReplaySessionsForDistinct(ctx)
	if err != nil {
		return err
	}
	for _, sessionID := range ids {
		x.sessions = appendUniqueString(x.sessions, sessionID)
	}
	x.sessionsLoaded = true
	return nil
}

func (h *handlers) deletionPostgres(ctx context.Context, scoped *store.Store, x *deletionExecution) deletionStoreOutcome {
	if scoped == nil {
		return deletionFailed(0, "", "local store is unavailable")
	}
	res, err := scoped.DeletePersonPostgres(ctx, x.distinctID)
	if err != nil {
		return deletionFailed(0, "", err.Error())
	}
	for _, path := range res.OrphanedAttachmentBlobs {
		x.attachmentPaths = appendUniqueString(x.attachmentPaths, path)
	}
	detail := fmt.Sprintf("deleted %d rows (app events %d, issue users %d, error events %d, release sessions %d, attachments %d)",
		res.Total(), res.AppEvents, res.IssueUsers, res.ErrorEvents, res.ReleaseSessions, res.Attachments)
	return deletionDone(res.Total(), detail)
}

func (h *handlers) deletionClickHouse(ctx context.Context, x *deletionExecution) deletionStoreOutcome {
	tel := h.telemetry
	if tel == nil || !tel.Enabled() {
		return deletionDone(0, "not configured")
	}
	if !tel.Available(ctx) {
		err := tel.Err()
		if err == nil {
			err = telemetry.ErrUnavailable
		}
		return deletionFailed(0, "", err.Error())
	}
	if err := x.discoverReplaySessions(ctx); err != nil {
		return deletionFailed(0, "", "could not list replay sessions: "+err.Error())
	}
	counts, err := tel.DeleteProductPerson(ctx, x.projectID, x.distinctID)
	if err != nil {
		return deletionFailed(0, "", err.Error())
	}
	replayDeleted, err := tel.DeleteReplaySessionsByDistinctID(ctx, x.projectID, x.distinctID)
	sessions := counts.Sessions + replayDeleted
	deleted := counts.Events + counts.Persons + sessions
	if err != nil {
		detail := fmt.Sprintf("deleted %d events, %d persons, %d sessions before error", counts.Events, counts.Persons, sessions)
		return deletionFailed(deleted, detail, err.Error())
	}
	detail := fmt.Sprintf("deleted %d events, %d persons, %d sessions", counts.Events, counts.Persons, sessions)
	return deletionDone(deleted, detail)
}

func (h *handlers) deletionTSDB(ctx context.Context, x *deletionExecution) deletionStoreOutcome {
	if h.metrics == nil {
		return deletionDone(0, "not configured")
	}
	var total int64
	for _, labelName := range []string{"distinct_id", "user_id"} {
		deleted, err := h.metrics.DeleteSeriesByLabel(ctx, x.projectID, labelName, x.distinctID)
		if err != nil {
			detail := fmt.Sprintf("deleted %d series before error", total)
			return deletionFailed(total, detail, err.Error())
		}
		total += int64(deleted)
	}
	return deletionDone(total, fmt.Sprintf("deleted %d series", total))
}

func (h *handlers) deletionBlobs(ctx context.Context, x *deletionExecution) deletionStoreOutcome {
	if strings.TrimSpace(h.dataDir) == "" && h.blobs == nil {
		return deletionDone(0, "not configured")
	}
	if err := x.discoverReplaySessions(ctx); err != nil {
		return deletionFailed(0, "", "could not list replay sessions: "+err.Error())
	}
	blobs := h.blobStore()
	var sessionsRemoved int64
	var attachmentsRemoved int64
	chunksRemoved := 0
	for _, sessionID := range x.sessions {
		prefix, err := replayBlobPrefix(x.projectID, sessionID)
		if err != nil {
			continue
		}
		keys, err := blobs.List(ctx, prefix)
		if err != nil && !errors.Is(err, blobstore.ErrNotFound) {
			return deletionFailed(sessionsRemoved+attachmentsRemoved, "", err.Error())
		}
		if len(keys) == 0 {
			continue
		}
		chunksRemoved += countReplayChunksStore(ctx, blobs, x.projectID, sessionID)
		if err := h.removeReplaySessionBlobs(ctx, x.projectID, sessionID); err != nil {
			return deletionFailed(sessionsRemoved+attachmentsRemoved, "", err.Error())
		}
		sessionsRemoved++
	}
	for _, rel := range x.attachmentPaths {
		abs, err := apperrors.ResolveAttachmentPath(h.dataDir, rel)
		if err != nil {
			return deletionFailed(sessionsRemoved+attachmentsRemoved, "", err.Error())
		}
		if err := os.Remove(abs); err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return deletionFailed(sessionsRemoved+attachmentsRemoved, "", err.Error())
		}
		attachmentsRemoved++
	}
	total := sessionsRemoved + attachmentsRemoved
	if total == 0 {
		return deletionDone(0, "no matching replay or attachment blobs")
	}
	detail := fmt.Sprintf("removed %d replay sessions", sessionsRemoved)
	if chunksRemoved > 0 {
		detail += fmt.Sprintf(" (%d chunks)", chunksRemoved)
	}
	if attachmentsRemoved > 0 {
		detail += fmt.Sprintf(" and %d attachment files", attachmentsRemoved)
	}
	return deletionDone(total, detail)
}

func (h *handlers) executeDeletionStore(ctx context.Context, scoped *store.Store, x *deletionExecution, storeName string) deletionStoreOutcome {
	switch storeName {
	case "postgres":
		return h.deletionPostgres(ctx, scoped, x)
	case "clickhouse":
		return h.deletionClickHouse(ctx, x)
	case "tsdb":
		return h.deletionTSDB(ctx, x)
	case "blobs":
		return h.deletionBlobs(ctx, x)
	default:
		return deletionFailed(0, "", "unknown store")
	}
}

func (h *handlers) queueDeletionAudit(ctx context.Context, req store.DeletionRequest, actor store.User, operation string) {
	if h.store == nil {
		return
	}
	payload := map[string]any{
		"requestId":   req.ID,
		"distinctId":  req.DistinctID,
		"status":      req.Status,
		"stores":      req.Stores,
		"operation":   operation,
		"requestedBy": req.RequestedBy,
		"actorUserId": actor.ID,
		"actorEmail":  actor.Email,
	}
	if err := h.store.QueueEvent(ctx, "privacy.delete", "project", req.ProjectID, payload); err != nil && h.log != nil {
		h.log.Warn("queue deletion audit event", "err", err, "request", req.ID)
	}
}

func (h *handlers) runDeletion(ctx context.Context, scoped *store.Store, req store.DeletionRequest, actor store.User, operation string) (store.DeletionRequest, error) {
	previous := map[string]store.DeletionStoreProgress{}
	for _, p := range req.Stores {
		previous[p.Store] = p
	}
	x := &deletionExecution{h: h, projectID: req.ProjectID, distinctID: req.DistinctID}
	var persistErr error
	for i := range req.Stores {
		name := req.Stores[i].Store
		outcome := h.executeDeletionStore(ctx, scoped, x, name)
		req.Stores[i] = store.DeletionStoreProgress{
			Store:     name,
			Status:    outcome.status,
			Deleted:   previous[name].Deleted + outcome.deleted,
			Detail:    deletionCleanText(outcome.detail),
			Error:     deletionCleanText(outcome.errText),
			UpdatedAt: time.Now().UTC(),
		}
		req.Status = deletionOverallStatus(req.Stores)
		if req.Status == "pending" {
			req.CompletedAt = nil
		} else {
			completed := time.Now().UTC()
			req.CompletedAt = &completed
		}
		saved, err := scoped.UpdateDeletionRequest(ctx, req)
		if err != nil {
			persistErr = err
			if h.log != nil {
				h.log.Warn("persist deletion progress", "err", err, "request", req.ID, "store", name)
			}
			continue
		}
		req = saved
		persistErr = nil
	}
	h.queueDeletionAudit(ctx, req, actor, operation)
	return req, persistErr
}

func (h *handlers) createDeletionRequest(c *gin.Context) {
	if !requireDeletionAdmin(c) {
		return
	}
	var body struct {
		DistinctID string `json:"distinctId"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		fail(c, http.StatusBadRequest, "invalid_json", "Send distinctId as a JSON string.")
		return
	}
	distinctID, ok := validDeletionText(body.DistinctID)
	if !ok {
		fail(c, http.StatusBadRequest, "invalid_distinct_id", "Use a distinctId between 1 and 200 characters.")
		return
	}
	if h.store == nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Local event storage is unavailable.")
		return
	}
	projectID := projectOf(c)
	actor := userOf(c)
	scoped := h.store.ForProject(projectID)
	now := time.Now().UTC()
	created, err := scoped.CreateDeletionRequest(c.Request.Context(), store.DeletionRequest{
		ProjectID:   projectID,
		DistinctID:  distinctID,
		Status:      "pending",
		RequestedBy: actorLabel(actor),
		Stores:      initialDeletionStores(now),
	})
	if err != nil {
		if h.log != nil {
			h.log.Error("create deletion request", "err", err, "project", projectID)
		}
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not create the deletion request.")
		return
	}
	final, err := h.runDeletion(c.Request.Context(), scoped, created, actor, "create")
	if err != nil {
		if h.log != nil {
			h.log.Error("save deletion progress", "err", err, "request", created.ID)
		}
		fail(c, http.StatusServiceUnavailable, "unavailable", "Deletion ran but progress could not be saved. Retry the request.")
		return
	}
	c.JSON(http.StatusCreated, final)
}

func (h *handlers) listDeletionRequests(c *gin.Context) {
	if !requireDeletionAdmin(c) {
		return
	}
	if h.store == nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Local event storage is unavailable.")
		return
	}
	requests, err := h.store.ForProject(projectOf(c)).ListDeletionRequests(c.Request.Context())
	if err != nil {
		if h.log != nil {
			h.log.Error("list deletion requests", "err", err, "project", projectOf(c))
		}
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not list deletion requests.")
		return
	}
	if requests == nil {
		requests = []store.DeletionRequest{}
	}
	c.JSON(http.StatusOK, gin.H{"requests": requests})
}

func (h *handlers) getDeletionRequest(c *gin.Context) {
	if !requireDeletionAdmin(c) {
		return
	}
	id, ok := validDeletionText(c.Param("id"))
	if !ok {
		fail(c, http.StatusBadRequest, "invalid_id", "Use a deletion request id up to 200 characters.")
		return
	}
	if h.store == nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Local event storage is unavailable.")
		return
	}
	req, err := h.store.ForProject(projectOf(c)).GetDeletionRequest(c.Request.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		fail(c, http.StatusNotFound, "not_found", "That deletion request does not exist.")
		return
	}
	if err != nil {
		if h.log != nil {
			h.log.Error("get deletion request", "err", err, "project", projectOf(c))
		}
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not load the deletion request.")
		return
	}
	c.JSON(http.StatusOK, req)
}

func (h *handlers) retryDeletionRequest(c *gin.Context) {
	if !requireDeletionAdmin(c) {
		return
	}
	id, ok := validDeletionText(c.Param("id"))
	if !ok {
		fail(c, http.StatusBadRequest, "invalid_id", "Use a deletion request id up to 200 characters.")
		return
	}
	if h.store == nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Local event storage is unavailable.")
		return
	}
	ctx := c.Request.Context()
	projectID := projectOf(c)
	scoped := h.store.ForProject(projectID)
	req, err := scoped.GetDeletionRequest(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		fail(c, http.StatusNotFound, "not_found", "That deletion request does not exist.")
		return
	}
	if err != nil {
		if h.log != nil {
			h.log.Error("get deletion request for retry", "err", err, "project", projectID)
		}
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not load the deletion request.")
		return
	}
	req.Status = "pending"
	req.CompletedAt = nil
	req.Stores = resetDeletionStores(req.Stores, time.Now().UTC())
	pending, err := scoped.UpdateDeletionRequest(ctx, req)
	if err != nil {
		if h.log != nil {
			h.log.Error("mark deletion retry pending", "err", err, "request", req.ID)
		}
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not start the deletion retry.")
		return
	}
	final, err := h.runDeletion(ctx, scoped, pending, userOf(c), "retry")
	if err != nil {
		if h.log != nil {
			h.log.Error("save deletion retry progress", "err", err, "request", req.ID)
		}
		fail(c, http.StatusServiceUnavailable, "unavailable", "Deletion ran but progress could not be saved. Retry the request.")
		return
	}
	c.JSON(http.StatusOK, final)
}
