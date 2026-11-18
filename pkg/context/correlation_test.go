package context

import (
	"context"
	"regexp"
	"sync"
	"testing"
)

var uuidV4 = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)

func TestCorrelationID_RoundTrip(t *testing.T) {
	ctx := WithCorrelationID(context.Background(), "abc-123")

	if got := CorrelationID(ctx); got != "abc-123" {
		t.Fatalf("CorrelationID = %q, want %q", got, "abc-123")
	}
}

func TestCorrelationID_Empty(t *testing.T) {
	var nilCtx context.Context

	cases := []struct {
		name string
		ctx  context.Context
	}{
		{name: "background", ctx: context.Background()},
		{name: "nil", ctx: nilCtx},
		{name: "empty id", ctx: WithCorrelationID(context.Background(), "")},
		{name: "string key", ctx: context.WithValue(context.Background(), "correlation_id", "spoof")}, //nolint:staticcheck // SA1029: строковый ключ не читается
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := CorrelationID(c.ctx); got != "" {
				t.Fatalf("CorrelationID = %q, want empty", got)
			}
		})
	}
}

func TestWithCorrelationID_EmptyKeepsOuter(t *testing.T) {
	ctx := WithCorrelationID(WithCorrelationID(context.Background(), "first"), "")

	if got := CorrelationID(ctx); got != "first" {
		t.Fatalf("CorrelationID = %q, want %q", got, "first")
	}
}

func TestWithCorrelationID_NilContext(t *testing.T) {
	var nilCtx context.Context

	if got := CorrelationID(WithCorrelationID(nilCtx, "x")); got != "x" {
		t.Fatalf("CorrelationID = %q, want %q", got, "x")
	}
}

func TestEnsureCorrelationID_KeepsExisting(t *testing.T) {
	base := WithCorrelationID(context.Background(), "keep")

	ctx, id := EnsureCorrelationID(base)

	if id != "keep" || CorrelationID(ctx) != "keep" {
		t.Fatalf("EnsureCorrelationID = %q / %q, want keep", id, CorrelationID(ctx))
	}

	if ctx != base {
		t.Fatal("EnsureCorrelationID must return the same ctx when id is present")
	}
}

func TestEnsureCorrelationID_GeneratesUUIDv4(t *testing.T) {
	ctx, id := EnsureCorrelationID(context.Background())

	if !uuidV4.MatchString(id) {
		t.Fatalf("id %q is not UUIDv4", id)
	}

	if got := CorrelationID(ctx); got != id {
		t.Fatalf("CorrelationID = %q, want %q", got, id)
	}
}

func TestNewCorrelationID_UniqueConcurrent(t *testing.T) {
	const n = 1000

	var (
		mu   sync.Mutex
		seen = make(map[string]struct{}, n)
		wg   sync.WaitGroup
	)

	for range n {
		wg.Go(func() {
			id := NewCorrelationID()

			mu.Lock()
			seen[id] = struct{}{}
			mu.Unlock()
		})
	}

	wg.Wait()

	if len(seen) != n {
		t.Fatalf("unique ids = %d, want %d", len(seen), n)
	}
}
