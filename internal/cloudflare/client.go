// Package cloudflare is a minimal client for the Cloudflare REST API.
// It is used by the `crowsnest cf` command to publish a domain's detected
// DNS records to Cloudflare. Authentication is via the CLOUDFLARE_API_TOKEN
// environment variable (an API token with DNS edit permissions).
package cloudflare

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

const baseURL = "https://api.cloudflare.com/client/v4"

// Client is a Cloudflare API client.
type Client struct {
	http  *http.Client
	token string
	base  string
}

// NewClient creates a client authenticated with CLOUDFLARE_API_TOKEN.
// CLOUDFLARE_API_URL optionally overrides the API base URL for local fakes.
func NewClient() (*Client, error) {
	return NewClientWithConfig(os.Getenv("CLOUDFLARE_API_TOKEN"), os.Getenv("CLOUDFLARE_API_URL"), nil)
}

// NewClientWithConfig creates a client with an explicit token, optional API
// base URL override, and optional HTTP client.
func NewClientWithConfig(token, apiBase string, httpClient *http.Client) (*Client, error) {
	token = strings.TrimSpace(token)
	if token == "" {
		return nil, errors.New("CLOUDFLARE_API_TOKEN is required for Cloudflare commands")
	}
	if strings.TrimSpace(apiBase) == "" {
		apiBase = baseURL
	}
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 30 * time.Second}
	}
	return &Client{
		http:  httpClient,
		token: token,
		base:  strings.TrimRight(apiBase, "/"),
	}, nil
}

// baseURL exposes the base URL for testing/overrides.
func (c *Client) BaseURL() string { return c.base }

// DNSRecord mirrors the Cloudflare DNS record shape.
type DNSRecord struct {
	ID         string `json:"id,omitempty"`
	Type       string `json:"type"`
	Name       string `json:"name"`
	Content    string `json:"content"`
	TTL        int    `json:"ttl,omitempty"`
	Priority   int    `json:"priority,omitempty"`
	Proxied    *bool  `json:"proxied,omitempty"`
	Comment    string `json:"comment,omitempty"`
	CreatedOn  string `json:"created_on,omitempty"`
	ModifiedOn string `json:"modified_on,omitempty"`
}

// DNSData is the parsed DNS detection shape reused from intel.DNSRecord.
type DNSData struct {
	Type     string `json:"type"`
	Name     string `json:"name"`
	Value    string `json:"value"`
	TTL      uint32 `json:"ttl"`
	Priority int    `json:"priority,omitempty"`
}

// Zone is a Cloudflare zone.
type Zone struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Status string `json:"status"`
	// NameServers are the authoritative nameservers for the zone.
	NameServers []string `json:"name_servers"`
}

// apiResponse is the standard Cloudflare envelope.
type apiResponse struct {
	Success    bool            `json:"success"`
	Errors     []apiError      `json:"errors"`
	Messages   []apiMessage    `json:"messages"`
	Result     json.RawMessage `json:"result,omitempty"`
	ResultInfo *resultInfo     `json:"result_info,omitempty"`
}

type apiError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type apiMessage struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type resultInfo struct {
	Count      int `json:"count"`
	TotalCount int `json:"total_count"`
	Page       int `json:"page"`
	PerPage    int `json:"per_page"`
}

func (c *Client) doEnvelope(ctx context.Context, method, path string, body interface{}) (apiResponse, error) {
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return apiResponse{}, fmt.Errorf("marshal request: %w", err)
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, rd)
	if err != nil {
		return apiResponse{}, fmt.Errorf("create request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return apiResponse{}, fmt.Errorf("request %s %s: %w", method, path, err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return apiResponse{}, fmt.Errorf("read response: %w", err)
	}
	var env apiResponse
	if err := json.Unmarshal(raw, &env); err != nil {
		return apiResponse{}, fmt.Errorf("parse response %s %s (status %d): %w", method, path, resp.StatusCode, err)
	}
	if !env.Success {
		msgs := make([]string, 0, len(env.Errors))
		for _, e := range env.Errors {
			msgs = append(msgs, fmt.Sprintf("code %d: %s", e.Code, e.Message))
		}
		if len(msgs) == 0 {
			msgs = append(msgs, fmt.Sprintf("status %d", resp.StatusCode))
		}
		return apiResponse{}, errors.New("cloudflare api: " + strings.Join(msgs, "; "))
	}
	return env, nil
}

func (c *Client) do(ctx context.Context, method, path string, body interface{}, out interface{}) error {
	env, err := c.doEnvelope(ctx, method, path, body)
	if err != nil {
		return err
	}
	if out == nil {
		return nil
	}
	if len(env.Result) == 0 {
		return nil
	}
	return json.Unmarshal(env.Result, out)
}

// listPaged walks Cloudflare result pages until the reported total is reached.
func listPaged[T any](ctx context.Context, c *Client, path string) ([]T, error) {
	const perPage = 100
	var all []T
	for page := 1; page <= 1000; page++ {
		env, err := c.doEnvelope(ctx, "GET", fmt.Sprintf("%s?page=%d&per_page=%d", path, page, perPage), nil)
		if err != nil {
			return nil, err
		}
		var batch []T
		if len(env.Result) > 0 {
			if err := json.Unmarshal(env.Result, &batch); err != nil {
				return nil, err
			}
		}
		all = append(all, batch...)
		if len(batch) == 0 || env.ResultInfo == nil {
			break
		}
		if env.ResultInfo.TotalCount > 0 && len(all) >= env.ResultInfo.TotalCount {
			break
		}
		if env.ResultInfo.PerPage > 0 && len(batch) < env.ResultInfo.PerPage {
			break
		}
	}
	return all, nil
}

// ListZones returns all zones accessible to the token across API pages.
func (c *Client) ListZones(ctx context.Context) ([]Zone, error) {
	return listPaged[Zone](ctx, c, "/zones")
}

// FindZone returns the zone matching name exactly, or nil if none.
func (c *Client) FindZone(ctx context.Context, name string) (*Zone, error) {
	zones, err := c.ListZones(ctx)
	if err != nil {
		return nil, err
	}
	name = strings.ToLower(strings.TrimSuffix(name, "."))
	for i := range zones {
		if strings.ToLower(zones[i].Name) == name {
			return &zones[i], nil
		}
	}
	return nil, nil
}

// FindZoneForRecord returns the longest zone that is a suffix of recordName.
func (c *Client) FindZoneForRecord(ctx context.Context, recordName string) (*Zone, error) {
	zones, err := c.ListZones(ctx)
	if err != nil {
		return nil, err
	}
	recordName = strings.ToLower(strings.TrimSuffix(recordName, "."))
	var best *Zone
	for i := range zones {
		zn := strings.ToLower(zones[i].Name)
		if recordName == zn || strings.HasSuffix(recordName, "."+zn) {
			if best == nil || len(zn) > len(best.Name) {
				best = &zones[i]
			}
		}
	}
	return best, nil
}

// CreateZone creates a zone for name.
func (c *Client) CreateZone(ctx context.Context, name string) (*Zone, error) {
	var out Zone
	err := c.do(ctx, "POST", "/zones", map[string]interface{}{
		"name":    name,
		"account": map[string]string{},
		"type":    "full",
	}, &out)
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// ListDNSRecords returns all DNS records for a zone across API pages.
func (c *Client) ListDNSRecords(ctx context.Context, zoneID string) ([]DNSRecord, error) {
	return listPaged[DNSRecord](ctx, c, "/zones/"+zoneID+"/dns_records")
}

// DNSAction reports what UpsertDNSRecord would do for rec against existing
// records: "unchanged" (same name, type and content), "update" (exactly one
// same name and type, different content), or "create" (no match, or several
// same-name/type records where the changed one cannot be identified safely).
// It never deletes or modifies records.
func DNSAction(existing []DNSRecord, zoneName string, rec DNSRecord) (action string, match int) {
	name := RelativeName(zoneName, rec.Name)
	first := -1
	count := 0
	for i := range existing {
		if RelativeName(zoneName, existing[i].Name) == name && existing[i].Type == rec.Type {
			if existing[i].Content == rec.Content {
				return "unchanged", i
			}
			if first < 0 {
				first = i
			}
			count++
		}
	}
	switch count {
	case 0:
		return "create", -1
	case 1:
		return "update", first
	default:
		return "create", -1
	}
}

// UpsertDNSRecord creates or updates a DNS record matched by name+type+content.
// zoneName is used to normalize record names so "@" apex records compare
// correctly against their fully-qualified equivalents.
func (c *Client) UpsertDNSRecord(ctx context.Context, zoneID, zoneName string, rec DNSRecord) (*DNSRecord, error) {
	existing, err := c.ListDNSRecords(ctx, zoneID)
	if err != nil {
		return nil, err
	}
	action, match := DNSAction(existing, zoneName, rec)
	if action == "unchanged" {
		return &existing[match], nil
	}
	if action == "update" {
		upd := DNSRecord{
			Type:     rec.Type,
			Name:     rec.Name,
			Content:  rec.Content,
			TTL:      rec.TTL,
			Priority: rec.Priority,
			Proxied:  rec.Proxied,
			Comment:  rec.Comment,
		}
		var out DNSRecord
		err := c.do(ctx, "PATCH", "/zones/"+zoneID+"/dns_records/"+existing[match].ID, upd, &out)
		if err != nil {
			return nil, err
		}
		return &out, nil
	}
	// Create.
	var out DNSRecord
	err = c.do(ctx, "POST", "/zones/"+zoneID+"/dns_records", rec, &out)
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// DeleteDNSRecord deletes a DNS record by ID.
func (c *Client) DeleteDNSRecord(ctx context.Context, zoneID, recordID string) error {
	return c.do(ctx, "DELETE", "/zones/"+zoneID+"/dns_records/"+recordID, nil, nil)
}

// RelativeName returns a record name relative to the zone. The apex becomes
// "@" so it compares consistently with Cloudflare's storage.
func RelativeName(zoneName, recordName string) string {
	zn := strings.ToLower(strings.TrimSuffix(zoneName, "."))
	rn := strings.ToLower(strings.TrimSuffix(recordName, "."))
	if rn == zn {
		return "@"
	}
	if strings.HasSuffix(rn, "."+zn) {
		return strings.TrimSuffix(rn, "."+zn)
	}
	return rn
}

// ClampTTL returns a Cloudflare-valid TTL: 1 for automatic, otherwise clamped
// to [60, 86400] seconds.
func ClampTTL(ttl uint32) int {
	if ttl == 0 {
		return 1
	}
	if ttl < 60 {
		return 60
	}
	if ttl > 86400 {
		return 86400
	}
	return int(ttl)
}
