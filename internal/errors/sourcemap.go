package errors

import (
	"context"
	"encoding/json"
	"errors"
	"path"
	"strings"

	"github.com/Dvorinka/crowsnest/internal/blobstore"
	"github.com/Dvorinka/crowsnest/internal/store"
)

// SourceMap is a decoded version-3 JavaScript source map.
type SourceMap struct {
	Version        int      `json:"version"`
	File           string   `json:"file"`
	SourceRoot     string   `json:"sourceRoot"`
	Sources        []string `json:"sources"`
	SourcesContent []string `json:"sourcesContent"`
	Names          []string `json:"names"`
	Mappings       string   `json:"mappings"`

	lines [][]sourceMapSegment
}

type sourceMapSegment struct {
	genCol   int
	source   int
	origLine int
	origCol  int
	name     int
}

type sourceMapPosition struct {
	Found   bool
	Source  string
	Line    int // zero-based original line
	Column  int // zero-based original column
	Name    string
	Context string
	Pre     []string
	Post    []string
}

const base64Alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/"

func decodeVLQ(r *strings.Reader) (int, error) {
	var value, shift int
	for {
		ch, _, err := r.ReadRune()
		if err != nil {
			return 0, err
		}
		idx := strings.IndexRune(base64Alphabet, ch)
		if idx < 0 {
			return 0, errors.New("invalid base64 VLQ character")
		}
		continuation := idx & 32
		digit := idx & 31
		value |= digit << shift
		shift += 5
		if continuation == 0 {
			break
		}
		if shift > 60 {
			return 0, errors.New("VLQ value too large")
		}
	}
	if value&1 == 1 {
		value = -(value >> 1)
	} else {
		value = value >> 1
	}
	return value, nil
}

// ParseSourceMap decodes a version-3 source map and its VLQ mappings.
func ParseSourceMap(raw []byte) (*SourceMap, error) {
	var sm SourceMap
	if err := json.Unmarshal(raw, &sm); err != nil {
		return nil, err
	}
	if sm.Version != 3 {
		return nil, errors.New("unsupported source map version")
	}
	if len(sm.Sources) == 0 {
		return nil, errors.New("source map has no sources")
	}
	lines := strings.Split(sm.Mappings, ";")
	sm.lines = make([][]sourceMapSegment, len(lines))
	genCol, sourceIdx, origLine, origCol, nameIdx := 0, 0, 0, 0, 0
	for lineNo, line := range lines {
		genCol = 0
		if strings.TrimSpace(line) == "" {
			continue
		}
		for _, seg := range strings.Split(line, ",") {
			if seg == "" {
				continue
			}
			r := strings.NewReader(seg)
			vals := make([]int, 0, 5)
			for r.Len() > 0 {
				v, err := decodeVLQ(r)
				if err != nil {
					return nil, err
				}
				vals = append(vals, v)
			}
			if len(vals) < 1 {
				continue
			}
			genCol += vals[0]
			cur := sourceMapSegment{genCol: genCol, source: -1, origLine: -1, origCol: -1, name: -1}
			if len(vals) >= 4 {
				sourceIdx += vals[1]
				origLine += vals[2]
				origCol += vals[3]
				cur.source = sourceIdx
				cur.origLine = origLine
				cur.origCol = origCol
			}
			if len(vals) >= 5 {
				nameIdx += vals[4]
				cur.name = nameIdx
			}
			sm.lines[lineNo] = append(sm.lines[lineNo], cur)
		}
	}
	return &sm, nil
}

// Position resolves a 1-based generated line and 1-based column to the
// original source location and inline source context.
func (sm *SourceMap) Position(line, column int) sourceMapPosition {
	if sm == nil || line < 1 || line > len(sm.lines) {
		return sourceMapPosition{}
	}
	segments := sm.lines[line-1]
	if len(segments) == 0 {
		return sourceMapPosition{}
	}
	col := column - 1
	if col < 0 {
		col = 0
	}
	var found *sourceMapSegment
	for i := range segments {
		seg := &segments[i]
		if seg.genCol > col {
			break
		}
		if seg.source >= 0 && seg.origLine >= 0 {
			found = seg
		}
	}
	if found == nil || found.source < 0 || found.source >= len(sm.Sources) || found.origLine < 0 {
		return sourceMapPosition{}
	}
	src := sm.Sources[found.source]
	if src == "" {
		return sourceMapPosition{}
	}
	if root := strings.TrimSpace(sm.SourceRoot); root != "" && !strings.Contains(src, "://") {
		if strings.HasSuffix(root, "/") {
			src = root + src
		} else {
			src = root + "/" + src
		}
	}
	src = path.Clean(strings.TrimLeft(strings.ReplaceAll(src, `\`, "/"), "/"))
	pos := sourceMapPosition{Found: true, Source: src, Line: found.origLine, Column: found.origCol}
	if found.name >= 0 && found.name < len(sm.Names) {
		pos.Name = sm.Names[found.name]
	}
	if found.source < len(sm.SourcesContent) && strings.TrimSpace(sm.SourcesContent[found.source]) != "" {
		rows := strings.Split(strings.ReplaceAll(sm.SourcesContent[found.source], "\r\n", "\n"), "\n")
		if found.origLine >= 0 && found.origLine < len(rows) {
			pos.Context = rows[found.origLine]
			from := found.origLine - 2
			if from < 0 {
				from = 0
			}
			pos.Pre = append([]string{}, rows[from:found.origLine]...)
			to := found.origLine + 3
			if to > len(rows) {
				to = len(rows)
			}
			if found.origLine+1 < to {
				pos.Post = append([]string{}, rows[found.origLine+1:to]...)
			}
		}
	}
	return pos
}

type artifactResolverEntry struct {
	artifact store.ReleaseArtifact
	base     string
	ref      ArtifactFileRef
	sm       *SourceMap
	smErr    error
	loaded   bool
}

// ArtifactResolver maps event frame filenames onto stored source maps and
// symbolication caches parsed maps for the lifetime of one drain pass.
type ArtifactResolver struct {
	ctx     context.Context
	blobs   blobstore.Store
	entries map[string][]*artifactResolverEntry
}

// NewArtifactResolver builds a resolver from the project's stored artifact
// rows. Missing or unreadable bundles are skipped without failing events.
func NewArtifactResolver(ctx context.Context, blobs blobstore.Store, artifacts []store.ReleaseArtifact) *ArtifactResolver {
	r := &ArtifactResolver{ctx: ctx, blobs: blobs, entries: map[string][]*artifactResolverEntry{}}
	if blobs == nil {
		return r
	}
	if r.ctx == nil {
		r.ctx = context.Background()
	}
	for _, art := range artifacts {
		if art.Kind != "" && art.Kind != "artifact_bundle" {
			continue
		}
		lookup, base, err := loadArtifactLookupBase(r.ctx, blobs, art.Path)
		if err != nil {
			continue
		}
		for minified, ref := range lookup.Minified {
			if ref.SourceMap == "" || !safePathComponent(ref.DebugID) {
				continue
			}
			e := &artifactResolverEntry{artifact: art, base: base, ref: ref}
			r.entries[minified] = append(r.entries[minified], e)
		}
	}
	return r
}

func (r *ArtifactResolver) find(filename, release string) *artifactResolverEntry {
	if r == nil || len(r.entries) == 0 {
		return nil
	}
	norm, err := NormalizeArtifactURL(filename)
	if err != nil {
		return nil
	}
	var candidates []*artifactResolverEntry
	if list, ok := r.entries[norm]; ok {
		candidates = append(candidates, list...)
	} else {
		bestLen := -1
		for key, list := range r.entries {
			if strings.HasSuffix(norm, "/"+key) || strings.HasSuffix(key, "/"+norm) {
				score := len(key)
				if score > bestLen {
					bestLen = score
					candidates = append([]*artifactResolverEntry{}, list...)
				}
			}
		}
	}
	if len(candidates) == 0 {
		return nil
	}
	if release != "" {
		for _, e := range candidates {
			if e.artifact.Release == release {
				return e
			}
		}
	}
	return candidates[0]
}

func (r *ArtifactResolver) sourceMap(e *artifactResolverEntry) (*SourceMap, error) {
	if e.loaded {
		return e.sm, e.smErr
	}
	e.loaded = true
	rel := path.Join("files", e.ref.SourceMap)
	raw, err := readArtifactFileFromBase(r.ctx, r.blobs, e.base, rel)
	if err != nil {
		e.smErr = err
		return nil, err
	}
	e.sm, e.smErr = ParseSourceMap(raw)
	return e.sm, e.smErr
}

func frameNumber(frame map[string]any, key string) (int, bool) {
	switch v := frame[key].(type) {
	case float64:
		return int(v), true
	case int:
		return v, true
	case int64:
		return int(v), true
	case json.Number:
		n, err := v.Int64()
		return int(n), err == nil
	default:
		return 0, false
	}
}

func frameString(frame map[string]any, key string) string {
	s, _ := frame[key].(string)
	return s
}

// SymbolicateStacktrace maps JS stack frames using stored artifacts. Frame
// filenames that cannot be mapped keep their raw values and are marked
// mapped=false; mapped frames keep raw_* fields and gain source context.
func (r *ArtifactResolver) SymbolicateStacktrace(stacktrace json.RawMessage, release string) (json.RawMessage, error) {
	var frames []map[string]any
	if err := json.Unmarshal(stacktrace, &frames); err != nil {
		return stacktrace, err
	}
	for _, frame := range frames {
		if frame == nil {
			continue
		}
		rawFilename := frameString(frame, "filename")
		rawFunction := frameString(frame, "function")
		rawLine, lineOK := frameNumber(frame, "lineno")
		rawCol, colOK := frameNumber(frame, "colno")
		if rv := frameString(frame, "raw_filename"); rv != "" {
			rawFilename = rv
			rawFunction = frameString(frame, "raw_function")
			if n, ok := frameNumber(frame, "raw_lineno"); ok {
				rawLine, lineOK = n, true
			}
			if n, ok := frameNumber(frame, "raw_colno"); ok {
				rawCol, colOK = n, true
			}
		}
		mapped := false
		if rawFilename != "" && lineOK && colOK && rawLine > 0 && rawCol > 0 {
			if entry := r.find(rawFilename, release); entry != nil {
				if sm, err := r.sourceMap(entry); err == nil {
					pos := sm.Position(rawLine, rawCol)
					if pos.Found {
						if _, ok := frame["raw_filename"]; !ok {
							frame["raw_filename"] = rawFilename
							frame["raw_lineno"] = rawLine
							frame["raw_colno"] = rawCol
							if rawFunction != "" {
								frame["raw_function"] = rawFunction
							}
						}
						frame["filename"] = pos.Source
						frame["lineno"] = pos.Line + 1
						frame["colno"] = pos.Column + 1
						if pos.Name != "" {
							frame["function"] = pos.Name
						}
						if pos.Context != "" {
							frame["context_line"] = pos.Context
						}
						if len(pos.Pre) > 0 {
							frame["pre_context"] = pos.Pre
						}
						if len(pos.Post) > 0 {
							frame["post_context"] = pos.Post
						}
						frame["debug_id"] = entry.ref.DebugID
						mapped = true
					}
				}
			}
		}
		frame["mapped"] = mapped
	}
	out, err := json.Marshal(frames)
	if err != nil {
		return stacktrace, err
	}
	return out, nil
}
