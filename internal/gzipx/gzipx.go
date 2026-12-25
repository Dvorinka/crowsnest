// Package gzipx provides a bounded pool of reusable gzip readers for hot
// ingest paths. Readers are reset to a tiny empty stream before returning to
// the pool so the compressed request body is never retained while idle.
package gzipx

import (
	"bytes"
	"compress/gzip"
	"errors"
	"io"
	"math"
	"sync"
	"sync/atomic"
)

// ErrTooLarge is returned when decompressed output exceeds the caller limit.
var ErrTooLarge = errors.New("gzip: decompressed payload exceeds limit")

var (
	errNilReader = errors.New("gzipx: nil reader")
	errClosed    = errors.New("gzipx: reader is closed")
)

// maxIdleReaders bounds how many gzip.Reader decompressors (each with a flate
// window) stay pooled at once. Excess readers are dropped for GC.
const maxIdleReaders = 32

// emptyGzip is a valid empty gzip member used to clear a pooled reader while
// releasing any reference to the caller's input buffer.
var emptyGzip = []byte{
	0x1f, 0x8b, 0x08, 0x00,
	0x00, 0x00, 0x00, 0x00,
	0x00, 0xff,
	0x03, 0x00,
	0x00, 0x00, 0x00, 0x00,
	0x00, 0x00, 0x00, 0x00,
}

var (
	readerPool = sync.Pool{New: func() any { return &Reader{} }}
	idleCount  atomic.Int32
)

// Reader is a pooled gzip reader. Close returns it for reuse; do not use it
// after Close.
type Reader struct {
	zr    *gzip.Reader
	empty bytes.Reader
}

// NewReader returns a pooled gzip reader reading from r. On error r is not
// retained and the reader is not checked out.
func NewReader(r io.Reader) (*Reader, error) {
	if r == nil {
		return nil, errNilReader
	}
	rd := readerPool.Get().(*Reader)
	if rd.zr == nil {
		zr, err := gzip.NewReader(r)
		if err != nil {
			return nil, err
		}
		rd.zr = zr
		return rd, nil
	}
	releaseIdleSlot()
	if err := rd.zr.Reset(r); err != nil {
		// Reset can leave the decompressor in an error state; recycle it
		// defensively before reporting the error.
		rd.recycle()
		return nil, err
	}
	return rd, nil
}

// Reset retargets the reader at r without releasing ownership of the reader.
func (rd *Reader) Reset(r io.Reader) error {
	if rd == nil || rd.zr == nil {
		return errClosed
	}
	if r == nil {
		return errNilReader
	}
	return rd.zr.Reset(r)
}

// Read implements io.Reader.
func (rd *Reader) Read(p []byte) (int, error) {
	if rd == nil || rd.zr == nil {
		return 0, errClosed
	}
	return rd.zr.Read(p)
}

// ReadAll decompresses the reader into memory and fails with ErrTooLarge when
// the output would exceed maxBytes. maxBytes must be non-negative.
func (rd *Reader) ReadAll(maxBytes int64) ([]byte, error) {
	if rd == nil || rd.zr == nil {
		return nil, errClosed
	}
	if maxBytes < 0 {
		maxBytes = 0
	}
	limit := maxBytes
	if limit < math.MaxInt64 {
		limit++
	}
	out, err := io.ReadAll(io.LimitReader(rd, limit))
	if err != nil {
		return nil, err
	}
	if int64(len(out)) > maxBytes {
		return nil, ErrTooLarge
	}
	return out, nil
}

// ReadAll opens a pooled reader for r, decompresses all output up to maxBytes,
// and closes the reader. Errors from the gzip header or stream are returned
// unwrapped; oversized output returns ErrTooLarge.
func ReadAll(r io.Reader, maxBytes int64) ([]byte, error) {
	rd, err := NewReader(r)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rd.Close() }()
	return rd.ReadAll(maxBytes)
}

// Close releases the gzip reader back to the pool. It does not close the
// underlying io.Reader.
func (rd *Reader) Close() error {
	if rd == nil || rd.zr == nil {
		return nil
	}
	err := rd.zr.Close()
	rd.recycle()
	return err
}

func (rd *Reader) recycle() {
	if rd == nil || rd.zr == nil {
		return
	}
	rd.empty.Reset(emptyGzip)
	if err := rd.zr.Reset(&rd.empty); err == nil && claimIdleSlot() {
		readerPool.Put(rd)
		return
	}
	// Drop the reader instead of keeping an unbounded or dirty instance.
	rd.zr = nil
}

func claimIdleSlot() bool {
	for {
		n := idleCount.Load()
		if n >= maxIdleReaders {
			return false
		}
		if idleCount.CompareAndSwap(n, n+1) {
			return true
		}
	}
}

func releaseIdleSlot() {
	for {
		n := idleCount.Load()
		if n <= 0 {
			return
		}
		if idleCount.CompareAndSwap(n, n-1) {
			return
		}
	}
}
