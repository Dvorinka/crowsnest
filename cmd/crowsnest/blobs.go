package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/Dvorinka/crowsnest/internal/blobstore"
)

const blobsUsage = `usage:
  crowsnest blobs copy --from DIR --to URL [--prefix PREFIX] [--dry-run]

Copies files from a local data directory into a blob store, keeping keys
relative to DIR with forward slashes. --to accepts an s3:// URL or a local
directory path (also local:// or file://). Re-runs skip keys already present
and keys recorded in DIR/.crowsnest-blob-copy.state. --dry-run prints counts
and writes nothing.`

const blobCopyStateFile = ".crowsnest-blob-copy.state"

func openBlobStore(cfg config, log *slog.Logger) (blobstore.Store, error) {
	store, err := blobstore.Open(cfg.dataDir, cfg.blobURL)
	if err != nil {
		return nil, fmt.Errorf("blob store: %w", err)
	}
	if log != nil {
		log.Info("blob store configured", "endpoint", blobstore.RedactURL(cfg.blobURL))
	}
	return store, nil
}

func blobsCommand(ctx context.Context, args []string, stdout io.Writer) error {
	if len(args) == 0 {
		return errors.New(blobsUsage)
	}
	switch args[0] {
	case "copy":
		return blobsCopyCommand(ctx, args[1:], stdout)
	default:
		return fmt.Errorf("unknown blobs command %q\n%s", args[0], blobsUsage)
	}
}

func openBlobDestination(raw string) (blobstore.Store, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, errors.New("destination URL is required")
	}
	switch {
	case strings.HasPrefix(raw, "s3://"):
		return blobstore.Open("", raw)
	case strings.HasPrefix(raw, "local://"):
		dir := strings.TrimPrefix(raw, "local://")
		if dir == "" {
			return nil, errors.New("destination local path is required")
		}
		return blobstore.Local(dir), nil
	case strings.HasPrefix(raw, "local:"):
		dir := strings.TrimPrefix(raw, "local:")
		if dir == "" {
			return nil, errors.New("destination local path is required")
		}
		return blobstore.Local(dir), nil
	case strings.HasPrefix(raw, "file://"):
		u, err := url.Parse(raw)
		if err != nil || u.Path == "" {
			return nil, errors.New("destination file URL is invalid")
		}
		return blobstore.Local(u.Path), nil
	default:
		return blobstore.Local(raw), nil
	}
}

type blobCopyState struct {
	Version         int      `json:"version"`
	DestinationHash string   `json:"destinationHash"`
	Prefix          string   `json:"prefix,omitempty"`
	Completed       []string `json:"completed"`
}

func blobDestinationHash(raw string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(raw)))
	return hex.EncodeToString(sum[:])
}

func loadBlobCopyState(path, destHash, prefix string) (blobCopyState, error) {
	state := blobCopyState{Version: 1, DestinationHash: destHash, Prefix: prefix, Completed: []string{}}
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return state, nil
	}
	if err != nil {
		return state, fmt.Errorf("read blob copy state: %w", err)
	}
	var loaded blobCopyState
	if err := json.Unmarshal(raw, &loaded); err != nil {
		return blobCopyState{Version: 1, DestinationHash: destHash, Prefix: prefix, Completed: []string{}}, nil
	}
	if loaded.DestinationHash != destHash || loaded.Prefix != prefix {
		return state, nil
	}
	loaded.Version = 1
	if loaded.Completed == nil {
		loaded.Completed = []string{}
	}
	return loaded, nil
}

func saveBlobCopyState(path string, state blobCopyState) error {
	state.Version = 1
	raw, err := json.Marshal(state)
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, blobCopyStateFile+".tmp-*")
	if err != nil {
		return fmt.Errorf("write blob copy state: %w", err)
	}
	tmpName := tmp.Name()
	cleanup := func() { _ = os.Remove(tmpName) }
	if _, err := tmp.Write(raw); err != nil {
		_ = tmp.Close()
		cleanup()
		return fmt.Errorf("write blob copy state: %w", err)
	}
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		cleanup()
		return fmt.Errorf("write blob copy state: %w", err)
	}
	if err := tmp.Close(); err != nil {
		cleanup()
		return fmt.Errorf("write blob copy state: %w", err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		cleanup()
		return fmt.Errorf("write blob copy state: %w", err)
	}
	return nil
}

func collectBlobCopyFiles(sourceDir, prefix string) ([]string, error) {
	keys := []string{}
	err := filepath.WalkDir(sourceDir, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		rel, err := filepath.Rel(sourceDir, path)
		if err != nil {
			return err
		}
		slash := filepath.ToSlash(rel)
		if slash == blobCopyStateFile || strings.HasPrefix(d.Name(), blobCopyStateFile+".tmp-") {
			return nil
		}
		if prefix != "" && !strings.HasPrefix(slash, prefix) {
			return nil
		}
		keys = append(keys, slash)
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Strings(keys)
	return keys, nil
}

func blobsCopyCommand(ctx context.Context, args []string, stdout io.Writer) error {
	var from, to, prefix string
	var fromSet, toSet, prefixSet, dryRun bool
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--dry-run":
			dryRun = true
		case arg == "--from" || arg == "--to" || arg == "--prefix":
			if i+1 >= len(args) {
				return errors.New(blobsUsage)
			}
			i++
			switch arg {
			case "--from":
				if fromSet {
					return errors.New(blobsUsage)
				}
				from, fromSet = args[i], true
			case "--to":
				if toSet {
					return errors.New(blobsUsage)
				}
				to, toSet = args[i], true
			case "--prefix":
				if prefixSet {
					return errors.New(blobsUsage)
				}
				prefix, prefixSet = args[i], true
			}
		case strings.HasPrefix(arg, "--from="):
			if fromSet {
				return errors.New(blobsUsage)
			}
			from, fromSet = strings.TrimPrefix(arg, "--from="), true
		case strings.HasPrefix(arg, "--to="):
			if toSet {
				return errors.New(blobsUsage)
			}
			to, toSet = strings.TrimPrefix(arg, "--to="), true
		case strings.HasPrefix(arg, "--prefix="):
			if prefixSet {
				return errors.New(blobsUsage)
			}
			prefix, prefixSet = strings.TrimPrefix(arg, "--prefix="), true
		default:
			return fmt.Errorf("unknown argument %q\n%s", arg, blobsUsage)
		}
	}
	from = strings.TrimSpace(from)
	to = strings.TrimSpace(to)
	if !fromSet || from == "" || !toSet || to == "" {
		return errors.New(blobsUsage)
	}
	sourceInfo, err := os.Stat(from)
	if err != nil {
		return fmt.Errorf("source directory: %w", err)
	}
	if !sourceInfo.IsDir() {
		return errors.New("source path must be a directory")
	}
	dest, err := openBlobDestination(to)
	if err != nil {
		return err
	}
	keys, err := collectBlobCopyFiles(from, prefix)
	if err != nil {
		return fmt.Errorf("scan source directory: %w", err)
	}
	existing, err := dest.List(ctx, prefix)
	if err != nil {
		return fmt.Errorf("list destination blobs: %w", err)
	}
	destHash := blobDestinationHash(to)
	statePath := filepath.Join(from, blobCopyStateFile)
	state, err := loadBlobCopyState(statePath, destHash, prefix)
	if err != nil {
		return err
	}
	skip := map[string]bool{}
	for _, key := range existing {
		skip[key] = true
	}
	for _, key := range state.Completed {
		skip[key] = true
	}
	skipped, toCopy := 0, 0
	for _, key := range keys {
		if skip[key] {
			skipped++
			continue
		}
		toCopy++
	}
	if dryRun {
		_, err = fmt.Fprintf(stdout, "dry run: %d to copy, %d already present, %d total\n", toCopy, skipped, len(keys))
		return err
	}
	copied := 0
	for _, key := range keys {
		if err := ctx.Err(); err != nil {
			return err
		}
		if skip[key] {
			continue
		}
		data, err := os.ReadFile(filepath.Join(from, filepath.FromSlash(key)))
		if err != nil {
			return fmt.Errorf("read source %s: %w", key, err)
		}
		if err := dest.Put(ctx, key, data); err != nil {
			return fmt.Errorf("copy %s: %w", key, err)
		}
		copied++
		skip[key] = true
		state.Completed = append(state.Completed, key)
		if err := saveBlobCopyState(statePath, state); err != nil {
			return err
		}
	}
	_, err = fmt.Fprintf(stdout, "copied %d files, skipped %d, total %d\n", copied, skipped, len(keys))
	return err
}
