package settings

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"syscall"
	"time"
)

const (
	defaultEnvFilePath  = "/etc/crowsnest/crowsnest.env"
	maxEnvFileBackups   = 5
	envFileLockSuffix   = ".lock"
	envFileBackupMarker = ".bak."
)

var bareEnvValue = regexp.MustCompile(`^[A-Za-z0-9_./:@%+,=-]+$`)

// EnvFile manages one crowsnest ENV file atomically: per-file lock, 0600
// temporary file, fsync, rename over the target and bounded backups.
type EnvFile struct {
	Path string
}

// ReadManaged returns the parsed values for registry-managed keys present in
// the file. A missing file is not an error.
func (f EnvFile) ReadManaged() (map[string]string, error) {
	out := map[string]string{}
	if strings.TrimSpace(f.Path) == "" {
		return out, nil
	}
	info, err := os.Lstat(f.Path)
	if errors.Is(err, os.ErrNotExist) {
		return out, nil
	}
	if err != nil {
		return nil, err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return nil, fmt.Errorf("managed ENV file %s is a symlink; refusing to follow it", f.Path)
	}
	if info.IsDir() {
		return nil, fmt.Errorf("managed ENV path %s is a directory", f.Path)
	}
	data, err := os.ReadFile(f.Path)
	if err != nil {
		return nil, err
	}
	for _, line := range splitLines(string(data)) {
		if key, _, raw, ok := splitManagedLine(line); ok {
			out[key] = raw
		}
	}
	return out, nil
}

// Apply sets or removes managed keys. It preserves comments, ordering and
// unmanaged lines, and is atomic. When the resulting content is identical to
// the existing file, it does not rewrite or create a backup.
func (f EnvFile) Apply(set map[string]string, remove map[string]bool) error {
	if strings.TrimSpace(f.Path) == "" {
		return errors.New("managed ENV file path is empty")
	}
	dir := filepath.Dir(f.Path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("create managed ENV directory %s: %w", dir, err)
	}
	lock, err := os.OpenFile(f.Path+envFileLockSuffix, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return fmt.Errorf("lock managed ENV file: %w", err)
	}
	defer lock.Close()
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
		return fmt.Errorf("lock managed ENV file: %w", err)
	}
	defer func() { _ = syscall.Flock(int(lock.Fd()), syscall.LOCK_UN) }()

	oldContent := ""
	exists := false
	info, err := os.Lstat(f.Path)
	if err == nil {
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("managed ENV file %s is a symlink; refusing to write", f.Path)
		}
		if info.IsDir() {
			return fmt.Errorf("managed ENV path %s is a directory", f.Path)
		}
		raw, readErr := os.ReadFile(f.Path)
		if readErr != nil {
			return readErr
		}
		oldContent = string(raw)
		exists = true
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	newContent := renderEnvContent(oldContent, exists, set, remove)
	if exists && newContent == oldContent {
		if info.Mode().Perm() != 0o600 {
			if chmodErr := os.Chmod(f.Path, 0o600); chmodErr != nil {
				return fmt.Errorf("set managed ENV mode 0600: %w", chmodErr)
			}
		}
		return nil
	}
	if exists && oldContent != "" {
		if err := writeBackup(f.Path, oldContent); err != nil {
			return err
		}
	}
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(f.Path)+".tmp-*")
	if err != nil {
		return fmt.Errorf("create temporary ENV file: %w", err)
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.WriteString(newContent); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, f.Path); err != nil {
		return fmt.Errorf("replace managed ENV file: %w", err)
	}
	cleanup = false
	if d, err := os.Open(dir); err == nil {
		_ = d.Sync()
		_ = d.Close()
	}
	pruneBackups(f.Path)
	return nil
}

func splitLines(content string) []string {
	if content == "" {
		return nil
	}
	content = strings.TrimSuffix(content, "\n")
	lines := strings.Split(content, "\n")
	for i := range lines {
		lines[i] = strings.TrimSuffix(lines[i], "\r")
	}
	return lines
}

// splitManagedLine recognizes KEY=value and export KEY=value for registry keys.
func splitManagedLine(line string) (key, prefix, value string, ok bool) {
	trimmed := strings.TrimLeft(line, " \t")
	leading := line[:len(line)-len(trimmed)]
	body := trimmed
	if strings.HasPrefix(body, "export ") {
		prefix = leading + "export "
		body = strings.TrimPrefix(body, "export ")
	} else {
		prefix = leading
	}
	eq := strings.IndexByte(body, '=')
	if eq <= 0 {
		return "", "", "", false
	}
	candidate := strings.TrimSpace(body[:eq])
	if _, known := Lookup(candidate); !known {
		return "", "", "", false
	}
	return candidate, prefix, parseEnvValue(body[eq+1:]), true
}

func parseEnvValue(raw string) string {
	v := strings.TrimSpace(raw)
	if len(v) >= 2 && v[0] == '"' && v[len(v)-1] == '"' {
		inner := v[1 : len(v)-1]
		var b strings.Builder
		for i := 0; i < len(inner); i++ {
			if inner[i] == '\\' && i+1 < len(inner) {
				i++
				b.WriteByte(inner[i])
				continue
			}
			b.WriteByte(inner[i])
		}
		return b.String()
	}
	if len(v) >= 2 && v[0] == '\'' && v[len(v)-1] == '\'' {
		return v[1 : len(v)-1]
	}
	return v
}

func formatEnvValue(value string) string {
	if value != "" && bareEnvValue.MatchString(value) {
		return value
	}
	escaped := strings.ReplaceAll(value, `\`, `\\`)
	escaped = strings.ReplaceAll(escaped, `"`, `\"`)
	return `"` + escaped + `"`
}

func renderEnvContent(oldContent string, exists bool, set map[string]string, remove map[string]bool) string {
	lines := splitLines(oldContent)
	out := make([]string, 0, len(lines)+len(set))
	written := map[string]bool{}
	for _, line := range lines {
		key, prefix, _, ok := splitManagedLine(line)
		if !ok {
			out = append(out, line)
			continue
		}
		if written[key] {
			continue
		}
		if remove[key] {
			written[key] = true
			continue
		}
		if val, want := set[key]; want {
			written[key] = true
			out = append(out, prefix+key+"="+formatEnvValue(val))
			continue
		}
		out = append(out, line)
	}
	keys := make([]string, 0, len(set))
	for k := range set {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, key := range keys {
		if written[key] || remove[key] {
			continue
		}
		out = append(out, key+"="+formatEnvValue(set[key]))
		written[key] = true
	}
	if len(out) == 0 {
		return ""
	}
	return strings.Join(out, "\n") + "\n"
}

func writeBackup(path, content string) error {
	ts := time.Now().UTC().Format("20060102T150405.000000000")
	name := path + envFileBackupMarker + ts
	// O_EXCL avoids following a pre-created symlink in the ENV directory.
	f, err := os.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return fmt.Errorf("write managed ENV backup: %w", err)
	}
	if _, err := f.WriteString(content); err != nil {
		_ = f.Close()
		return fmt.Errorf("write managed ENV backup: %w", err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("write managed ENV backup: %w", err)
	}
	return nil
}

func pruneBackups(path string) {
	dir := filepath.Dir(path)
	prefix := filepath.Base(path) + envFileBackupMarker
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	var names []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasPrefix(e.Name(), prefix) {
			names = append(names, e.Name())
		}
	}
	if len(names) <= maxEnvFileBackups {
		return
	}
	sort.Strings(names)
	for _, name := range names[:len(names)-maxEnvFileBackups] {
		_ = os.Remove(filepath.Join(dir, name))
	}
}
