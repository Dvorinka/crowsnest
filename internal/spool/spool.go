// Package spool provides a crash-safe, append-only local disk spool for
// ingest batches. Every acknowledged Append fsyncs its framed record before
// returning, and Drain commits consumed offsets atomically so a process kill
// never drops an acknowledged batch.
package spool

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/prometheus/prometheus/tsdb/fileutil"
)

const (
	magic         uint32 = 0x434e5350 // "CNSP"
	headerSize           = 4 + 4 + 4 + 2
	maxStreamLen         = 1024
	maxPayloadLen        = 32 << 20
	segmentLimit  int64  = 16 << 20 // rotate after 16 MiB per segment
	metaFileName         = "commit.meta"
)

var (
	ErrFull    = errors.New("spool is full")
	ErrCorrupt = errors.New("spool record checksum mismatch")
	ErrClosed  = errors.New("spool is closed")
	ErrInvalid = errors.New("invalid spool record")
)

type Offset struct {
	Segment uint64
	Pos     int64
}

type Record struct {
	Offset  Offset
	Stream  string
	Payload []byte
}

type Stats struct {
	Accepted     uint64
	Dropped      uint64
	Drained      uint64
	PendingBytes int64
	Segments     int
}

type Spool struct {
	dir        string
	maxBytes   int64
	rotateSize int64

	drainMu    sync.Mutex
	mu         sync.Mutex
	closed     bool
	active     *os.File
	activeID   uint64
	activeSz   int64
	commit     Offset
	totalSz    int64
	segments   []uint64

	// Group-commit fsync state: writers append under mu, then wait until
	// syncedSeq >= their writeSeq (at most one Sync runs at a time).
	writeSeq   uint64
	syncMu     sync.Mutex
	syncCond   *sync.Cond
	syncActive bool
	syncedSeq  uint64
	syncedID   uint64
	syncedPos  int64
	syncErrSeq uint64
	syncErr    error

	accepted atomic.Uint64
	dropped  atomic.Uint64
	drained  atomic.Uint64
	pending  atomic.Int64
}

// Open opens or initializes a disk spool at dir with a total size cap of maxBytes.
// Any torn trailing partial frame left behind by a crash is truncated cleanly.
func Open(dir string, maxBytes int64) (*Spool, error) {
	return openWithRotate(dir, maxBytes, segmentLimit)
}

func openWithRotate(dir string, maxBytes, rotateSize int64) (*Spool, error) {
	if maxBytes <= 0 {
		return nil, errors.New("spool maxBytes must be positive")
	}
	if rotateSize <= 0 {
		rotateSize = segmentLimit
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	s := &Spool{dir: dir, maxBytes: maxBytes, rotateSize: rotateSize}
	s.syncCond = sync.NewCond(&s.syncMu)
	commit, err := readCommitMeta(filepath.Join(dir, metaFileName))
	if err != nil {
		return nil, err
	}
	s.commit = commit

	segs, err := listSegments(dir)
	if err != nil {
		return nil, err
	}
	for _, id := range segs {
		p := s.segPath(id)
		validEnd, err := repairSegment(p)
		if err != nil {
			return nil, err
		}
		s.segments = append(s.segments, id)
		s.totalSz += validEnd
	}
	if len(s.segments) == 0 {
		startID := uint64(1)
		if s.commit.Segment > 0 {
			startID = s.commit.Segment
		}
		f, err := os.OpenFile(s.segPath(startID), os.O_CREATE|os.O_RDWR, 0o600)
		if err != nil {
			return nil, err
		}
		if err := syncDir(dir); err != nil {
			_ = f.Close()
			return nil, err
		}
		s.active = f
		s.activeID = startID
		s.segments = []uint64{startID}
	} else {
		lastID := s.segments[len(s.segments)-1]
		f, err := os.OpenFile(s.segPath(lastID), os.O_RDWR, 0o600)
		if err != nil {
			return nil, err
		}
		info, err := f.Stat()
		if err != nil {
			_ = f.Close()
			return nil, err
		}
		if _, err := f.Seek(info.Size(), io.SeekStart); err != nil {
			_ = f.Close()
			return nil, err
		}
		s.active = f
		s.activeID = lastID
		s.activeSz = info.Size()
		s.syncedID = lastID
		s.syncedPos = info.Size()
	}
	if s.syncedID == 0 {
		s.syncedID = s.activeID
	}
	s.recomputePendingLocked()
	return s, nil
}

func (s *Spool) segPath(id uint64) string {
	return filepath.Join(s.dir, fmt.Sprintf("seg-%06d.log", id))
}

func listSegments(dir string) ([]uint64, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var ids []uint64
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if !strings.HasPrefix(name, "seg-") || !strings.HasSuffix(name, ".log") {
			continue
		}
		raw := strings.TrimSuffix(strings.TrimPrefix(name, "seg-"), ".log")
		id, err := strconv.ParseUint(raw, 10, 64)
		if err != nil || id == 0 {
			continue
		}
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	return ids, nil
}

func readCommitMeta(path string) (Offset, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return Offset{Segment: 1, Pos: 0}, nil
	}
	if err != nil {
		return Offset{}, err
	}
	if len(data) != 16 {
		return Offset{Segment: 1, Pos: 0}, nil
	}
	return Offset{
		Segment: binary.BigEndian.Uint64(data[0:8]),
		Pos:     int64(binary.BigEndian.Uint64(data[8:16])),
	}, nil
}

func writeCommitMeta(dir string, off Offset) error {
	var buf [16]byte
	binary.BigEndian.PutUint64(buf[0:8], off.Segment)
	binary.BigEndian.PutUint64(buf[8:16], uint64(off.Pos))
	tmp := filepath.Join(dir, metaFileName+".tmp")
	final := filepath.Join(dir, metaFileName)
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.Write(buf[:]); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp, final); err != nil {
		return err
	}
	return syncDir(dir)
}

func syncDir(dir string) error {
	d, err := fileutil.OpenDir(dir)
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}

// repairSegment scans frames from offset 0 and truncates any incomplete or
// torn trailing frame caused by an unclean shutdown.
func repairSegment(path string) (int64, error) {
	f, err := os.OpenFile(path, os.O_RDWR, 0o600)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return 0, err
	}
	var pos int64
	var hdr [headerSize]byte
	for pos < info.Size() {
		if info.Size()-pos < headerSize {
			break
		}
		if _, err := f.ReadAt(hdr[:], pos); err != nil {
			break
		}
		if binary.BigEndian.Uint32(hdr[0:4]) != magic {
			break
		}
		payloadLen := binary.BigEndian.Uint32(hdr[4:8])
		wantCRC := binary.BigEndian.Uint32(hdr[8:12])
		streamLen := binary.BigEndian.Uint16(hdr[12:14])
		if streamLen > maxStreamLen || payloadLen > maxPayloadLen {
			break
		}
		frameLen := int64(headerSize) + int64(streamLen) + int64(payloadLen)
		if pos+frameLen > info.Size() {
			break
		}
		body := make([]byte, int(streamLen)+int(payloadLen))
		if _, err := f.ReadAt(body, pos+headerSize); err != nil {
			break
		}
		if crc32.ChecksumIEEE(body) != wantCRC {
			break
		}
		pos += frameLen
	}
	if pos < info.Size() {
		if err := f.Truncate(pos); err != nil {
			return 0, err
		}
		if err := f.Sync(); err != nil {
			return 0, err
		}
	}
	return pos, nil
}

func (s *Spool) recomputePendingLocked() {
	var pending int64
	for _, id := range s.segments {
		if id < s.commit.Segment {
			continue
		}
		info, err := os.Stat(s.segPath(id))
		if err != nil {
			continue
		}
		sz := info.Size()
		if id == s.commit.Segment {
			if sz > s.commit.Pos {
				pending += sz - s.commit.Pos
			}
		} else {
			pending += sz
		}
	}
	s.pending.Store(pending)
}

func (s *Spool) rotateLocked() error {
	// Flush prior frames on the outgoing segment so concurrent group-commit
	// waiters targeting it are durable before s.active switches files.
	if s.active != nil {
		if err := s.active.Sync(); err != nil {
			return err
		}
		s.syncMu.Lock()
		s.syncedSeq = s.writeSeq
		s.syncedID = s.activeID
		s.syncedPos = s.activeSz
		s.syncErr = nil
		s.syncErrSeq = 0
		s.syncCond.Broadcast()
		s.syncMu.Unlock()
	}
	nextID := s.activeID + 1
	nextFile, err := os.OpenFile(s.segPath(nextID), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	if err := syncDir(s.dir); err != nil {
		_ = nextFile.Close()
		return err
	}
	if s.active != nil {
		_ = s.active.Close()
	}
	s.active = nextFile
	s.activeID = nextID
	s.activeSz = 0
	s.segments = append(s.segments, nextID)
	s.syncMu.Lock()
	s.syncedID = nextID
	s.syncedPos = 0
	s.syncMu.Unlock()
	return nil
}

// Append writes one record durably (group-commit fsync) before returning its Offset.
func (s *Spool) Append(stream string, payload []byte) (Offset, error) {
	if len(stream) == 0 || len(stream) > maxStreamLen || len(payload) > maxPayloadLen {
		s.dropped.Add(1)
		return Offset{}, ErrInvalid
	}
	frame := make([]byte, headerSize+len(stream)+len(payload))
	binary.BigEndian.PutUint32(frame[0:4], magic)
	binary.BigEndian.PutUint32(frame[4:8], uint32(len(payload)))
	copy(frame[headerSize:], stream)
	copy(frame[headerSize+len(stream):], payload)
	crc := crc32.ChecksumIEEE(frame[headerSize:])
	binary.BigEndian.PutUint32(frame[8:12], crc)
	binary.BigEndian.PutUint16(frame[12:14], uint16(len(stream)))

	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return Offset{}, ErrClosed
	}
	if s.totalSz+int64(len(frame)) > s.maxBytes {
		s.mu.Unlock()
		s.dropped.Add(1)
		return Offset{}, ErrFull
	}
	if s.activeSz > 0 && s.activeSz+int64(len(frame)) > s.rotateSize {
		if err := s.rotateLocked(); err != nil {
			s.mu.Unlock()
			return Offset{}, err
		}
	}
	pos := s.activeSz
	segID := s.activeID
	if _, err := s.active.Write(frame); err != nil {
		s.mu.Unlock()
		return Offset{}, err
	}
	s.activeSz += int64(len(frame))
	s.totalSz += int64(len(frame))
	s.writeSeq++
	mySeq := s.writeSeq
	s.mu.Unlock()

	if err := s.waitSynced(mySeq); err != nil {
		return Offset{}, err
	}
	s.accepted.Add(1)
	s.pending.Add(int64(len(frame)))
	return Offset{Segment: segID, Pos: pos}, nil
}

func (s *Spool) waitSynced(mySeq uint64) error {
	s.syncMu.Lock()
	defer s.syncMu.Unlock()
	for s.syncedSeq < mySeq {
		if s.syncActive {
			s.syncCond.Wait()
			continue
		}
		if s.syncErr != nil && mySeq <= s.syncErrSeq {
			return s.syncErr
		}
		// Become the group-commit leader for all currently written frames.
		s.syncActive = true
		s.syncMu.Unlock()

		s.mu.Lock()
		targetSeq := s.writeSeq
		targetID := s.activeID
		targetPos := s.activeSz
		f := s.active
		closed := s.closed
		s.mu.Unlock()

		var err error
		if !closed && f != nil {
			err = f.Sync()
		}

		s.syncMu.Lock()
		s.syncActive = false
		if err != nil {
			s.syncErr = err
			s.syncErrSeq = targetSeq
			s.syncCond.Broadcast()
			return err
		}
		if targetSeq > s.syncedSeq {
			s.syncedSeq = targetSeq
		}
		if targetID > s.syncedID || (targetID == s.syncedID && targetPos > s.syncedPos) {
			s.syncedID = targetID
			s.syncedPos = targetPos
		}
		s.syncErr = nil
		s.syncErrSeq = 0
		s.syncCond.Broadcast()
	}
	return nil
}

// Drain reads unconsumed records in order, calls fn for each, commits the
// updated offset durably, and deletes fully drained rotated segments.
func (s *Spool) Drain(ctx context.Context, fn func(Record) error) (int, error) {
	s.drainMu.Lock()
	defer s.drainMu.Unlock()
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return 0, ErrClosed
	}
	if fn == nil {
		s.mu.Unlock()
		return 0, ErrInvalid
	}
	commit := s.commit
	segs := append([]uint64(nil), s.segments...)
	activeID := s.activeID
	s.syncMu.Lock()
	syncedID, syncedPos := s.syncedID, s.syncedPos
	s.syncMu.Unlock()
	s.mu.Unlock()

	consumed := 0
	var hdr [headerSize]byte
	for _, segID := range segs {
		if segID < commit.Segment || segID > syncedID {
			continue
		}
		path := s.segPath(segID)
		f, err := os.Open(path)
		if err != nil {
			return consumed, err
		}
		info, err := f.Stat()
		if err != nil {
			_ = f.Close()
			return consumed, err
		}
		limit := info.Size()
		if segID == syncedID && syncedPos < limit {
			limit = syncedPos
		}
		var pos int64
		if segID == commit.Segment {
			pos = commit.Pos
		}
		for pos < limit {
			if err := ctx.Err(); err != nil {
				_ = f.Close()
				return consumed, err
			}
			if _, err := f.ReadAt(hdr[:], pos); err != nil {
				_ = f.Close()
				return consumed, err
			}
			if binary.BigEndian.Uint32(hdr[0:4]) != magic {
				_ = f.Close()
				return consumed, ErrCorrupt
			}
			payloadLen := binary.BigEndian.Uint32(hdr[4:8])
			wantCRC := binary.BigEndian.Uint32(hdr[8:12])
			streamLen := binary.BigEndian.Uint16(hdr[12:14])
			frameLen := int64(headerSize) + int64(streamLen) + int64(payloadLen)
			body := make([]byte, int(streamLen)+int(payloadLen))
			if _, err := f.ReadAt(body, pos+headerSize); err != nil {
				_ = f.Close()
				return consumed, err
			}
			if crc32.ChecksumIEEE(body) != wantCRC {
				_ = f.Close()
				return consumed, ErrCorrupt
			}
			rec := Record{
				Offset:  Offset{Segment: segID, Pos: pos},
				Stream:  string(body[:streamLen]),
				Payload: append([]byte(nil), body[streamLen:]...),
			}
			if err := fn(rec); err != nil {
				_ = f.Close()
				return consumed, err
			}
			pos += frameLen
			next := Offset{Segment: segID, Pos: pos}
			if err := writeCommitMeta(s.dir, next); err != nil {
				_ = f.Close()
				return consumed, err
			}
			s.mu.Lock()
			s.commit = next
			s.mu.Unlock()
			commit = next
			s.drained.Add(1)
			consumed++
		}
		_ = f.Close()
		if segID < activeID && limit == info.Size() {
			next := Offset{Segment: segID + 1, Pos: 0}
			if err := writeCommitMeta(s.dir, next); err != nil {
				return consumed, err
			}
			s.mu.Lock()
			if err := os.Remove(path); err == nil {
				s.totalSz -= info.Size()
				if s.totalSz < 0 {
					s.totalSz = 0
				}
				s.segments = removeSeg(s.segments, segID)
			}
			s.commit = next
			s.mu.Unlock()
			commit = next
		}
	}
	s.mu.Lock()
	s.recomputePendingLocked()
	s.mu.Unlock()
	return consumed, nil
}

// DrainBatch reads at most max records starting at the committed offset,
// passes them to fn without holding the writer lock, and advances the
// committed offset only when fn returns nil.
func (s *Spool) DrainBatch(ctx context.Context, max int, fn func([]Record) error) (int, error) {
	s.drainMu.Lock()
	defer s.drainMu.Unlock()
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return 0, ErrClosed
	}
	if fn == nil || max <= 0 {
		s.mu.Unlock()
		return 0, ErrInvalid
	}
	commit := s.commit
	segs := append([]uint64(nil), s.segments...)
	s.syncMu.Lock()
	syncedID, syncedPos := s.syncedID, s.syncedPos
	s.syncMu.Unlock()
	s.mu.Unlock()

	var batch []Record
	ends := make([]Offset, 0, max)
	sizes := map[uint64]int64{}
	var hdr [headerSize]byte
	for _, segID := range segs {
		if len(batch) >= max {
			break
		}
		if segID < commit.Segment || segID > syncedID {
			continue
		}
		path := s.segPath(segID)
		f, err := os.Open(path)
		if err != nil {
			return 0, err
		}
		info, err := f.Stat()
		if err != nil {
			_ = f.Close()
			return 0, err
		}
		sizes[segID] = info.Size()
		limit := info.Size()
		if segID == syncedID && syncedPos < limit {
			limit = syncedPos
		}
		var pos int64
		if segID == commit.Segment {
			pos = commit.Pos
		}
		for pos < limit && len(batch) < max {
			if err := ctx.Err(); err != nil {
				_ = f.Close()
				return 0, err
			}
			if _, err := f.ReadAt(hdr[:], pos); err != nil {
				_ = f.Close()
				return 0, err
			}
			if binary.BigEndian.Uint32(hdr[0:4]) != magic {
				_ = f.Close()
				return 0, ErrCorrupt
			}
			payloadLen := binary.BigEndian.Uint32(hdr[4:8])
			wantCRC := binary.BigEndian.Uint32(hdr[8:12])
			streamLen := binary.BigEndian.Uint16(hdr[12:14])
			frameLen := int64(headerSize) + int64(streamLen) + int64(payloadLen)
			body := make([]byte, int(streamLen)+int(payloadLen))
			if _, err := f.ReadAt(body, pos+headerSize); err != nil {
				_ = f.Close()
				return 0, err
			}
			if crc32.ChecksumIEEE(body) != wantCRC {
				_ = f.Close()
				return 0, ErrCorrupt
			}
			batch = append(batch, Record{
				Offset:  Offset{Segment: segID, Pos: pos},
				Stream:  string(body[:streamLen]),
				Payload: append([]byte(nil), body[streamLen:]...),
			})
			pos += frameLen
			ends = append(ends, Offset{Segment: segID, Pos: pos})
		}
		_ = f.Close()
	}
	if len(batch) == 0 {
		return 0, nil
	}
	// Run downstream insert without holding s.mu so HTTP appends never stall.
	if err := fn(batch); err != nil {
		return 0, err
	}
	next := ends[len(ends)-1]
	if err := writeCommitMeta(s.dir, next); err != nil {
		return 0, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.commit = next
	for _, segID := range append([]uint64(nil), s.segments...) {
		if segID >= s.activeID {
			continue
		}
		if segID < s.commit.Segment || (segID == s.commit.Segment && sizes[segID] > 0 && s.commit.Pos >= sizes[segID]) {
			if err := os.Remove(s.segPath(segID)); err == nil {
				s.totalSz -= sizes[segID]
				if s.totalSz < 0 {
					s.totalSz = 0
				}
				s.segments = removeSeg(s.segments, segID)
				if segID == s.commit.Segment {
					s.commit = Offset{Segment: segID + 1, Pos: 0}
					if err := writeCommitMeta(s.dir, s.commit); err != nil {
						return 0, err
					}
				}
			}
		}
	}
	s.drained.Add(uint64(len(batch)))
	s.recomputePendingLocked()
	return len(batch), nil
}

func removeSeg(segs []uint64, id uint64) []uint64 {
	out := segs[:0]
	for _, s := range segs {
		if s != id {
			out = append(out, s)
		}
	}
	return out
}

func (s *Spool) Stats() Stats {
	s.mu.Lock()
	segs := len(s.segments)
	s.mu.Unlock()
	return Stats{
		Accepted:     s.accepted.Load(),
		Dropped:      s.dropped.Load(),
		Drained:      s.drained.Load(),
		PendingBytes: s.pending.Load(),
		Segments:     segs,
	}
}

func (s *Spool) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil
	}
	s.closed = true
	if s.active != nil {
		err := s.active.Close()
		s.active = nil
		return err
	}
	return nil
}
