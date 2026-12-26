package spool

import (
	"context"
	"fmt"
	"testing"
)

func BenchmarkSpoolAppendDrain(b *testing.B) {
	dir := b.TempDir()
	sp, err := Open(dir, 64<<20)
	if err != nil {
		b.Fatal(err)
	}
	defer func() { _ = sp.Close() }()

	const batch = 8
	payloads := make([][]byte, batch)
	for i := range payloads {
		payloads[i] = []byte(fmt.Sprintf(`{"source":"bench","seq":%d,"message":"append and drain benchmark payload"}`, i))
	}
	ctx := context.Background()
	drained := 0

	b.ReportAllocs()
	b.SetBytes(int64(batch * len(payloads[0])))
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		for _, payload := range payloads {
			if _, err := sp.Append("events", payload); err != nil {
				b.Fatalf("append: %v", err)
			}
		}
		n, err := sp.Drain(ctx, func(Record) error { return nil })
		if err != nil {
			b.Fatalf("drain: %v", err)
		}
		drained += n
		if n != batch {
			b.Fatalf("drained %d records, want %d", n, batch)
		}
	}
	b.StopTimer()
	if drained != b.N*batch {
		b.Fatalf("drained total %d, want %d", drained, b.N*batch)
	}
}
