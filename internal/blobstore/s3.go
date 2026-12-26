package blobstore

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"
)

const (
	s3Service       = "s3"
	s3ListBodyLimit = 64 << 20
	s3MaxPages      = 1_000_000
)

type s3Config struct {
	access    string
	secret    string
	host      string
	bucket    string
	region    string
	pathStyle bool
	insecure  bool
}

type S3Store struct {
	access    string
	secret    string
	host      string
	bucket    string
	region    string
	pathStyle bool
	scheme    string
	client    *http.Client
}

func parseS3URL(raw string) (*s3Config, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "s3" || u.User == nil || u.Host == "" || u.Hostname() == "" {
		return nil, errors.New("invalid blob URL: expected s3://access:secret@host/bucket")
	}
	access := u.User.Username()
	secret, hasSecret := u.User.Password()
	if access == "" || !hasSecret || secret == "" {
		return nil, errors.New("invalid blob URL: access and secret are required")
	}
	bucket := strings.TrimPrefix(u.Path, "/")
	if bucket == "" || strings.ContainsAny(bucket, "/\\\x00\r\n") || bucket == "." || bucket == ".." {
		return nil, errors.New("invalid blob URL: bucket is required")
	}
	q := u.Query()
	region := strings.TrimSpace(q.Get("region"))
	if region == "" {
		region = "us-east-1"
	}
	pathStyle, err := parseQueryBool(q, "path_style", true)
	if err != nil {
		return nil, fmt.Errorf("invalid blob URL: %w", err)
	}
	insecure, err := parseQueryBool(q, "insecure", false)
	if err != nil {
		return nil, fmt.Errorf("invalid blob URL: %w", err)
	}
	return &s3Config{
		access: access, secret: secret, host: u.Host, bucket: bucket,
		region: region, pathStyle: pathStyle, insecure: insecure,
	}, nil
}

func newS3Store(cfg *s3Config) *S3Store {
	scheme := "https"
	skipVerify := false
	if cfg.insecure {
		scheme = "http"
		skipVerify = true
	}
	transport := &http.Transport{
		Proxy: http.ProxyFromEnvironment,
		TLSClientConfig: &tls.Config{
			MinVersion:         tls.VersionTLS12,
			InsecureSkipVerify: skipVerify,
		},
	}
	return &S3Store{
		access: cfg.access, secret: cfg.secret, host: cfg.host, bucket: cfg.bucket,
		region: cfg.region, pathStyle: cfg.pathStyle, scheme: scheme,
		client: &http.Client{Timeout: 2 * time.Minute, Transport: transport},
	}
}

func (s *S3Store) safeError(op string, err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, context.Canceled) {
		return fmt.Errorf("s3 %s: %w", op, context.Canceled)
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return fmt.Errorf("s3 %s: %w", op, context.DeadlineExceeded)
	}
	if errors.Is(err, ErrNotFound) {
		return fmt.Errorf("s3 %s: %w", op, ErrNotFound)
	}
	msg := err.Error()
	var ue *url.Error
	if errors.As(err, &ue) && ue.Err != nil {
		msg = ue.Err.Error()
	}
	for _, secret := range []string{s.secret, s.access, s.bucket} {
		if secret != "" {
			msg = strings.ReplaceAll(msg, secret, "[redacted]")
		}
	}
	return fmt.Errorf("s3 %s: %s", op, msg)
}

func (s *S3Store) endpointHost() string {
	if s.pathStyle {
		return s.host
	}
	host, port, err := net.SplitHostPort(s.host)
	if err == nil {
		return s.bucket + "." + host + ":" + port
	}
	return s.bucket + "." + s.host
}

func (s *S3Store) newRequest(ctx context.Context, method, key string, query url.Values, body []byte) (*http.Request, error) {
	host := s.endpointHost()
	var escapedURI, decodedPath string
	if s.pathStyle {
		escapedURI = "/" + awsEncode(s.bucket, true)
		decodedPath = "/" + s.bucket
		if key != "" {
			escapedURI += "/" + awsEncode(key, false)
			decodedPath += "/" + key
		}
	} else {
		escapedURI = "/"
		decodedPath = "/"
		if key != "" {
			escapedURI += awsEncode(key, false)
			decodedPath += key
		}
	}
	canonicalQuery := ""
	if len(query) > 0 {
		canonicalQuery = canonicalQueryString(query)
	}
	u := &url.URL{Scheme: s.scheme, Host: host, Path: decodedPath, RawPath: escapedURI}
	if canonicalQuery != "" {
		u.RawQuery = canonicalQuery
	}
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, u.String(), reader)
	if err != nil {
		return nil, err
	}
	req.Host = host
	if body != nil {
		req.Header.Set("Content-Type", "application/octet-stream")
	}
	payloadHash := sha256Hex(body)
	s.sign(req, escapedURI, canonicalQuery, payloadHash, time.Now().UTC())
	return req, nil
}

func (s *S3Store) sign(req *http.Request, canonicalURI, canonicalQuery, payloadHash string, now time.Time) {
	amzDate := now.Format("20060102T150405Z")
	date := now.Format("20060102")
	canonicalHeaders := "host:" + req.Host + "\n" +
		"x-amz-content-sha256:" + payloadHash + "\n" +
		"x-amz-date:" + amzDate + "\n"
	signedHeaders := "host;x-amz-content-sha256;x-amz-date"
	canonicalRequest := req.Method + "\n" +
		canonicalURI + "\n" +
		canonicalQuery + "\n" +
		canonicalHeaders + "\n" +
		signedHeaders + "\n" +
		payloadHash
	scope := date + "/" + s.region + "/" + s3Service + "/aws4_request"
	stringToSign := "AWS4-HMAC-SHA256\n" + amzDate + "\n" + scope + "\n" + sha256Hex([]byte(canonicalRequest))
	signingKey := deriveSigningKey(s.secret, date, s.region, s3Service)
	signature := hex.EncodeToString(hmacSHA256(signingKey, []byte(stringToSign)))
	req.Header.Set("X-Amz-Date", amzDate)
	req.Header.Set("X-Amz-Content-Sha256", payloadHash)
	req.Header.Set("Authorization", "AWS4-HMAC-SHA256 Credential="+s.access+"/"+scope+
		", SignedHeaders="+signedHeaders+", Signature="+signature)
}

func deriveSigningKey(secret, date, region, service string) []byte {
	kDate := hmacSHA256([]byte("AWS4"+secret), []byte(date))
	kRegion := hmacSHA256(kDate, []byte(region))
	kService := hmacSHA256(kRegion, []byte(service))
	return hmacSHA256(kService, []byte("aws4_request"))
}

func hmacSHA256(key, data []byte) []byte {
	h := hmac.New(sha256.New, key)
	h.Write(data)
	return h.Sum(nil)
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func awsEncode(raw string, encodeSlash bool) string {
	const hexDigits = "0123456789ABCDEF"
	var b strings.Builder
	for i := 0; i < len(raw); i++ {
		c := raw[i]
		if (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') ||
			c == '-' || c == '_' || c == '.' || c == '~' || (!encodeSlash && c == '/') {
			b.WriteByte(c)
			continue
		}
		b.WriteByte('%')
		b.WriteByte(hexDigits[c>>4])
		b.WriteByte(hexDigits[c&0x0f])
	}
	return b.String()
}

func canonicalQueryString(q url.Values) string {
	type pair struct{ k, v string }
	pairs := make([]pair, 0, len(q))
	for k, vals := range q {
		ek := awsEncode(k, true)
		if len(vals) == 0 {
			pairs = append(pairs, pair{ek, ""})
			continue
		}
		for _, v := range vals {
			pairs = append(pairs, pair{ek, awsEncode(v, true)})
		}
	}
	sort.Slice(pairs, func(i, j int) bool {
		if pairs[i].k == pairs[j].k {
			return pairs[i].v < pairs[j].v
		}
		return pairs[i].k < pairs[j].k
	})
	parts := make([]string, len(pairs))
	for i, p := range pairs {
		parts[i] = p.k + "=" + p.v
	}
	return strings.Join(parts, "&")
}

func (s *S3Store) request(ctx context.Context, method, key string, query url.Values, body []byte, op string) (*http.Response, error) {
	req, err := s.newRequest(ctx, method, key, query, body)
	if err != nil {
		return nil, s.safeError(op, err)
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return nil, s.safeError(op, err)
	}
	return resp, nil
}

func (s *S3Store) Put(ctx context.Context, key string, data []byte) error {
	if err := validateKey(key); err != nil {
		return err
	}
	resp, err := s.request(ctx, http.MethodPut, key, nil, data, "put")
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("s3 put: unexpected status %d", resp.StatusCode)
	}
	return nil
}

func (s *S3Store) Get(ctx context.Context, key string) ([]byte, error) {
	if err := validateKey(key); err != nil {
		return nil, err
	}
	resp, err := s.request(ctx, http.MethodGet, key, nil, nil, "get")
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
		return nil, fmt.Errorf("s3 get: %w", ErrNotFound)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
		return nil, fmt.Errorf("s3 get: unexpected status %d", resp.StatusCode)
	}
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, s.safeError("get", err)
	}
	return data, nil
}

func (s *S3Store) Delete(ctx context.Context, key string) error {
	if err := validateKey(key); err != nil {
		return err
	}
	resp, err := s.request(ctx, http.MethodDelete, key, nil, nil, "delete")
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode == http.StatusNotFound || (resp.StatusCode >= 200 && resp.StatusCode < 300) {
		return nil
	}
	return fmt.Errorf("s3 delete: unexpected status %d", resp.StatusCode)
}

type listBucketResult struct {
	XMLName     xml.Name `xml:"ListBucketResult"`
	IsTruncated bool     `xml:"IsTruncated"`
	Contents    []struct {
		Key string `xml:"Key"`
	} `xml:"Contents"`
	NextContinuationToken string `xml:"NextContinuationToken"`
}

// ListModified returns matching keys with S3 LastModified timestamps.
func (s *S3Store) ListModified(ctx context.Context, prefix string) ([]ObjectVersion, error) {
	if err := validatePrefix(prefix); err != nil {
		return nil, err
	}
	out := []ObjectVersion{}
	token := ""
	seen := map[string]bool{}
	for page := 0; ; page++ {
		if page >= s3MaxPages {
			return nil, errors.New("s3 list: too many pages")
		}
		q := url.Values{}
		q.Set("list-type", "2")
		if prefix != "" {
			q.Set("prefix", prefix)
		}
		if token != "" {
			q.Set("continuation-token", token)
		}
		resp, err := s.request(ctx, http.MethodGet, "", q, nil, "list")
		if err != nil {
			return nil, err
		}
		raw, readErr := io.ReadAll(io.LimitReader(resp.Body, s3ListBodyLimit+1))
		_ = resp.Body.Close()
		if readErr != nil {
			return nil, s.safeError("list", readErr)
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return nil, fmt.Errorf("s3 list: unexpected status %d", resp.StatusCode)
		}
		if len(raw) > s3ListBodyLimit {
			return nil, errors.New("s3 list: response too large")
		}
		var parsed listBucketAgedResult
		if err := xml.Unmarshal(raw, &parsed); err != nil {
			return nil, errors.New("s3 list: invalid response")
		}
		for _, item := range parsed.Contents {
			if item.Key != "" {
				out = append(out, ObjectVersion{Key: item.Key, Modified: item.LastModified.UTC()})
			}
		}
		if !parsed.IsTruncated {
			break
		}
		next := parsed.NextContinuationToken
		if next == "" || seen[next] {
			return nil, errors.New("s3 list: incomplete pagination")
		}
		seen[next] = true
		token = next
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out, nil
}

type listBucketAgedResult struct {
	XMLName     xml.Name `xml:"ListBucketResult"`
	IsTruncated bool     `xml:"IsTruncated"`
	Contents    []struct {
		Key          string    `xml:"Key"`
		LastModified time.Time `xml:"LastModified"`
	} `xml:"Contents"`
	NextContinuationToken string `xml:"NextContinuationToken"`
}

var _ AgedStore = (*S3Store)(nil)

func (s *S3Store) List(ctx context.Context, prefix string) ([]string, error) {
	if err := validatePrefix(prefix); err != nil {
		return nil, err
	}
	keys := []string{}
	token := ""
	seen := map[string]bool{}
	for page := 0; ; page++ {
		if page >= s3MaxPages {
			return nil, errors.New("s3 list: too many pages")
		}
		q := url.Values{}
		q.Set("list-type", "2")
		if prefix != "" {
			q.Set("prefix", prefix)
		}
		if token != "" {
			q.Set("continuation-token", token)
		}
		resp, err := s.request(ctx, http.MethodGet, "", q, nil, "list")
		if err != nil {
			return nil, err
		}
		raw, readErr := io.ReadAll(io.LimitReader(resp.Body, s3ListBodyLimit+1))
		_ = resp.Body.Close()
		if readErr != nil {
			return nil, s.safeError("list", readErr)
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return nil, fmt.Errorf("s3 list: unexpected status %d", resp.StatusCode)
		}
		if len(raw) > s3ListBodyLimit {
			return nil, errors.New("s3 list: response too large")
		}
		var out listBucketResult
		if err := xml.Unmarshal(raw, &out); err != nil {
			return nil, errors.New("s3 list: invalid response")
		}
		for _, item := range out.Contents {
			if item.Key != "" {
				keys = append(keys, item.Key)
			}
		}
		if !out.IsTruncated {
			break
		}
		next := out.NextContinuationToken
		if next == "" || seen[next] {
			return nil, errors.New("s3 list: incomplete pagination")
		}
		seen[next] = true
		token = next
	}
	sort.Strings(keys)
	return keys, nil
}

func (s *S3Store) DeletePrefix(ctx context.Context, prefix string) error {
	if err := validatePrefix(prefix); err != nil {
		return err
	}
	keys, err := s.List(ctx, prefix)
	if err != nil {
		return err
	}
	// Delete keys in the returned order; S3 ListObjectsV2 returns lexical keys.
	sort.Strings(keys)
	for _, key := range keys {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := s.Delete(ctx, key); err != nil {
			return err
		}
	}
	return nil
}
