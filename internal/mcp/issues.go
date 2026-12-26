package mcp

import (
	"context"
	"fmt"
	"net/url"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Dvorinka/crowsnest/internal/store"
)

func errInvalidArgument(msg string) error { return fmt.Errorf("invalid argument: %s", msg) }

func storeIssueFilter(in listIssuesInput, limit int) store.IssueFilter {
	return store.IssueFilter{Status: in.Status, Environment: in.Environment, Release: in.Release, Level: in.Level, Search: in.Search, Cursor: in.Cursor, Limit: limit}
}

type listIssuesInput struct {
	Status      string `json:"status,omitempty" jsonschema:"issue status filter: unresolved, resolved, ignored or regressed"`
	Environment string `json:"environment,omitempty" jsonschema:"exact environment filter"`
	Release     string `json:"release,omitempty" jsonschema:"exact release filter"`
	Level       string `json:"level,omitempty" jsonschema:"exact level filter"`
	Search      string `json:"search,omitempty" jsonschema:"substring search in issue title or culprit"`
	Cursor      string `json:"cursor,omitempty" jsonschema:"opaque cursor from a previous list_issues response"`
	Limit       int    `json:"limit,omitempty" jsonschema:"maximum issues, from 1 to 100; defaults to 50"`
}

func (s *server) listIssues(ctx context.Context, _ *sdkmcp.CallToolRequest, in listIssuesInput) (*sdkmcp.CallToolResult, map[string]any, error) {
	if err := s.authorizeRead(ctx, "monitors:read", "issues"); err != nil {
		return nil, nil, err
	}
	limit := in.Limit
	if limit == 0 {
		limit = 50
	}
	if limit < 1 || limit > 100 {
		return nil, nil, errInvalidArgument("limit must be between 1 and 100")
	}
	switch in.Status {
	case "", "unresolved", "resolved", "ignored", "regressed":
	default:
		return nil, nil, errInvalidArgument("status must be unresolved, resolved, ignored or regressed")
	}
	issues, next, err := s.store.ListIssues(ctx, storeIssueFilter(in, limit))
	if err != nil {
		return nil, nil, err
	}
	return nil, markUntrusted(map[string]any{
		"issues": issues, "nextCursor": next, "count": len(issues),
		"uiUrl": s.uiURL("/issues"),
		"links": map[string]any{"ui": s.uiURL("/issues")},
	}, "issues[].title", "issues[].culprit", "issues[].tags"), nil
}

type getIssueInput struct {
	ID         string `json:"id" jsonschema:"issue id from list_issues"`
	EventLimit int    `json:"eventLimit,omitempty" jsonschema:"maximum recent error events, from 1 to 100; defaults to 20"`
}

func issueEventProjection(e store.ErrorEvent) map[string]any {
	return map[string]any{
		"id": e.ID, "eventId": e.EventID, "message": e.Message, "culprit": e.Culprit,
		"exceptionType": e.ExceptionType, "exceptionValue": e.ExceptionValue,
		"level": e.Level, "environment": e.Environment, "release": e.Release,
		"receivedAt": e.ReceivedAt, "occurredAt": e.OccurredAt, "untrusted": true,
	}
}

func issueEventUntrustedFields(prefix string) []string {
	return []string{
		prefix + "message", prefix + "culprit", prefix + "exceptionType", prefix + "exceptionValue",
	}
}

func (s *server) getIssue(ctx context.Context, _ *sdkmcp.CallToolRequest, in getIssueInput) (*sdkmcp.CallToolResult, map[string]any, error) {
	if err := s.authorizeRead(ctx, "monitors:read", "issues"); err != nil {
		return nil, nil, err
	}
	if in.ID == "" {
		return nil, nil, errInvalidArgument("id is required")
	}
	issue, err := s.store.GetIssue(ctx, in.ID)
	if err != nil {
		return nil, nil, err
	}
	limit := in.EventLimit
	if limit == 0 {
		limit = 20
	}
	if limit < 1 || limit > 100 {
		return nil, nil, errInvalidArgument("eventLimit must be between 1 and 100")
	}
	events, err := s.store.ListErrorEvents(ctx, issue.ID, limit)
	if err != nil {
		return nil, nil, err
	}
	eventRows := make([]map[string]any, 0, len(events))
	for _, e := range events {
		eventRows = append(eventRows, issueEventProjection(e))
	}
	out := map[string]any{
		"issue": issue, "events": eventRows, "eventCount": len(eventRows),
		"uiUrl": s.uiURL("/issues/" + url.PathEscape(issue.ID)),
		"links": map[string]any{"ui": s.uiURL("/issues/" + url.PathEscape(issue.ID)), "events": s.uiURL("/issues/" + url.PathEscape(issue.ID))},
	}
	if len(events) == limit {
		out["eventsTruncated"] = true
		out["continuation"] = map[string]any{
			"resource": "crowsnest://issue/" + url.PathEscape(issue.ID) + "/events?limit=" + fmt.Sprint(limit),
		}
	}
	fields := append([]string{"issue.title", "issue.culprit"}, issueEventUntrustedFields("events[].")...)
	return nil, markUntrusted(out, fields...), nil
}
