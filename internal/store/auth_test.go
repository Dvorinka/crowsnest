package store

import (
	"errors"
	"testing"

	"github.com/Dvorinka/crowsnest/internal/testdb"
)

func TestConcurrentOwnerSetup(t *testing.T) {
	s := New(testdb.New(t))
	start := make(chan struct{})
	results := make(chan error, 2)
	for _, email := range []string{"owner1@example.com", "owner2@example.com"} {
		go func() {
			<-start
			_, err := s.CreateOwner(t.Context(), email, "Owner", "test-password-hash")
			results <- err
		}()
	}
	close(start)
	a, b := <-results, <-results
	if !(a == nil && errors.Is(b, ErrExists) || b == nil && errors.Is(a, ErrExists)) {
		t.Fatalf("want one created owner and one conflict, got %v and %v", a, b)
	}
}
