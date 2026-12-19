package jobs

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/Dvorinka/crowsnest/internal/testdb"
)

func TestConcurrentIdenticalEnqueueDeduplicates(t *testing.T) {
	pool := testdb.New(t)
	q := NewQueue(pool)
	ctx := context.Background()
	payload := map[string]string{"monitor_id": "mon_test"}
	const n = 16
	var wg sync.WaitGroup
	errs := make(chan error, n)
	for range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs <- q.Enqueue(ctx, "monitor.check", payload, time.Now(), 3)
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	var count int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM jobs WHERE kind = 'monitor.check' AND completed_at IS NULL`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("expected one deduplicated job, got %d", count)
	}
}
