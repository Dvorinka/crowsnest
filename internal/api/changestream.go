package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

const changeStreamPollInterval = 500 * time.Millisecond

// streamChangeEvents is an SSE stream of new change events for the resolved
// project. Contract:
//
//	GET /api/v1/change-events/stream?environment=<name>&since=<RFC3339>
//	Accept: text/event-stream
//
// Event "connected" carries {projectId, time, since}. Event "change" carries
// one ChangeEvent JSON object (id, entityId, kind, title, version,
// environment, meta, occurredAt, createdAt). A ": keepalive" comment is sent
// every 15 seconds. Events are created after the connection's cursor; pass
// since to replay from a timestamp. The stream stops when the client closes.
func (h *handlers) streamChangeEvents(c *gin.Context) {
	if h.entities == nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Change events are unavailable.")
		return
	}
	flusher, ok := c.Writer.(http.Flusher)
	if !ok {
		fail(c, http.StatusInternalServerError, "streaming_unsupported", "Streaming is not supported by this response writer.")
		return
	}
	ctx := c.Request.Context()
	projectID := projectOf(c)
	environment := strings.TrimSpace(c.Query("environment"))
	cursorTime := time.Now().UTC()
	cursorID := ""
	if raw := strings.TrimSpace(c.Query("since")); raw != "" {
		parsed, err := time.Parse(time.RFC3339Nano, raw)
		if err != nil {
			fail(c, http.StatusBadRequest, "invalid_since", "Use an RFC3339 timestamp for since.")
			return
		}
		cursorTime = parsed.UTC()
	}

	c.Header("Content-Type", "text/event-stream")
	c.Header("Cache-Control", "no-cache")
	c.Header("Connection", "keep-alive")
	c.Header("X-Accel-Buffering", "no")
	c.Status(http.StatusOK)

	writeEvent := func(event string, payload any) bool {
		raw, err := json.Marshal(payload)
		if err != nil {
			return false
		}
		if _, err := fmt.Fprintf(c.Writer, "event: %s\ndata: %s\n\n", event, raw); err != nil {
			return false
		}
		flusher.Flush()
		return true
	}
	if !writeEvent("connected", gin.H{"projectId": projectID, "time": time.Now().UTC(), "since": cursorTime}) {
		return
	}

	poll := time.NewTicker(changeStreamPollInterval)
	defer poll.Stop()
	keepalive := time.NewTicker(15 * time.Second)
	defer keepalive.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-keepalive.C:
			if _, err := fmt.Fprint(c.Writer, ": keepalive\n\n"); err != nil {
				return
			}
			flusher.Flush()
		case <-poll.C:
			for {
				events, err := h.entities.ChangeEventsAfter(ctx, cursorTime, cursorID, environment, 100)
				if err != nil {
					if ctx.Err() != nil {
						return
					}
					if !writeEvent("error", gin.H{"message": "Could not read change events."}) {
						return
					}
					return
				}
				if len(events) == 0 {
					break
				}
				for _, event := range events {
					if !writeEvent("change", event) {
						return
					}
					cursorTime = event.CreatedAt.UTC()
					cursorID = event.ID
				}
				if len(events) < 100 {
					break
				}
			}
		}
	}
}
