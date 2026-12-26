// Package blobstore stores opaque byte blobs behind a tiny interface.
// Local disk is the default; an S3-compatible store is selected by URL.
package blobstore

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

var (
	// ErrNotFound is returned when a key does not exist.
	ErrNotFound = errors.New("blob not found")
	// ErrInvalidKey is returned for keys that are not safe relative slash paths.
	ErrInvalidKey = errors.New("invalid blob key")
)

// Store is the minimal blob store contract shared by local disk and S3.
type Store interface {
	Put(ctx context.Context, key string, data []byte) error
	Get(ctx context.Context, key string) ([]byte, error)
	Delete(ctx context.Context, key string) error
	DeletePrefix(ctx context.Context, prefix string) error
	List(ctx context.Context, prefix string) ([]string, error)
}

// ObjectVersion describes one stored blob and its modification time.
type ObjectVersion struct {
	Key      string
	Modified time.Time
}

// AgedStore is an optional capability for stores that can report object
// modification times, used by retention sweepers. Stores without it are left
// untouched rather than guessed at.
type AgedStore interface {
	ListModified(ctx context.Context, prefix string) ([]ObjectVersion, error)
}

// Local returns the default local-disk store rooted at dataDir.
func Local(dataDir string) *LocalStore {
	root := strings.TrimSpace(dataDir)
	if root == "" {
		root = os.TempDir()
	}
	return &LocalStore{root: filepath.Clean(root)}
}

// Open selects the store from rawURL. An empty URL keeps the local disk
// default under dataDir; an s3:// URL selects the S3-compatible store.
func Open(dataDir, rawURL string) (Store, error) {
	raw := strings.TrimSpace(rawURL)
	if raw == "" {
		return Local(dataDir), nil
	}
	cfg, err := parseS3URL(raw)
	if err != nil {
		return nil, err
	}
	return newS3Store(cfg), nil
}

// RedactURL returns a log-safe endpoint string that never includes
// credentials, the bucket name, or query parameters.
func RedactURL(rawURL string) string {
	raw := strings.TrimSpace(rawURL)
	if raw == "" {
		return "local disk"
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" || u.Hostname() == "" {
		return "invalid blob URL"
	}
	host := u.Hostname()
	if port := u.Port(); port != "" {
		host = net.JoinHostPort(host, port)
	}
	return u.Scheme + "://" + host
}

func validateKey(key string) error {
	if err := validateRelative(key, false, false); err != nil {
		return fmt.Errorf("%w: %v", ErrInvalidKey, err)
	}
	return nil
}

func validatePrefix(prefix string) error {
	if err := validateRelative(prefix, true, true); err != nil {
		return fmt.Errorf("%w: %v", ErrInvalidKey, err)
	}
	return nil
}

func validateRelative(raw string, allowEmpty, allowTrailingSlash bool) error {
	if raw == "" {
		if allowEmpty {
			return nil
		}
		return errors.New("key is empty")
	}
	if strings.ContainsRune(raw, 0) {
		return errors.New("key contains NUL")
	}
	if strings.ContainsRune(raw, '\\') {
		return errors.New("key must use forward slashes")
	}
	if strings.HasPrefix(raw, "/") {
		return errors.New("key must be relative")
	}
	check := raw
	if allowTrailingSlash && strings.HasSuffix(check, "/") {
		check = strings.TrimSuffix(check, "/")
		if check == "" {
			return errors.New("key must not be root")
		}
	} else if strings.HasSuffix(check, "/") {
		return errors.New("key must not end with slash")
	}
	for _, seg := range strings.Split(check, "/") {
		if seg == "" {
			return errors.New("key has an empty segment")
		}
		if seg == "." || seg == ".." {
			return errors.New("key has a relative segment")
		}
	}
	return nil
}

func parseQueryBool(q url.Values, name string, def bool) (bool, error) {
	if !q.Has(name) {
		return def, nil
	}
	raw := strings.TrimSpace(q.Get(name))
	if raw == "" {
		return false, fmt.Errorf("invalid %s option", name)
	}
	switch strings.ToLower(raw) {
	case "1", "true":
		return true, nil
	case "0", "false":
		return false, nil
	default:
		if b, err := strconv.ParseBool(raw); err == nil {
			return b, nil
		}
		return false, fmt.Errorf("invalid %s option", name)
	}
}
