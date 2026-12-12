package wormhole

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/garyblankenship/wormhole/v4/types"
)

func TestRemoveIdempotencyEntryOnlyRemovesCurrentEntry(t *testing.T) {
	t.Parallel()

	stale := &idempotencyEntry{}
	current := &idempotencyEntry{}
	client := &Wormhole{
		idempotencyCache: map[string]*idempotencyEntry{
			"request": current,
		},
	}

	client.removeIdempotencyEntry("request", stale)
	if got := client.idempotencyCache["request"]; got != current {
		t.Fatalf("cache entry after stale removal = %p, want current entry %p", got, current)
	}

	client.removeIdempotencyEntry("request", current)
	if _, ok := client.idempotencyCache["request"]; ok {
		t.Fatal("current cache entry was not removed")
	}
}

func TestIdempotencyInFlightEntryDoesNotExpire(t *testing.T) {
	t.Parallel()

	now := time.Unix(1, 0)
	ttl := time.Second
	client := &Wormhole{idempotencyCache: make(map[string]*idempotencyEntry)}

	first, created, err := client.loadOrCreateIdempotencyEntry("same", now)
	if err != nil {
		t.Fatal(err)
	}
	if !created {
		t.Fatal("first entry was not created")
	}
	if first.state != idempotencyInFlight {
		t.Fatalf("first entry state = %v, want in-flight", first.state)
	}

	duplicate, created, err := client.loadOrCreateIdempotencyEntry("same", now.Add(2*ttl))
	if err != nil {
		t.Fatal(err)
	}
	if created {
		t.Fatal("in-flight entry was replaced after the response TTL elapsed")
	}
	if duplicate != first {
		t.Fatalf("duplicate entry = %p, want original in-flight entry %p", duplicate, first)
	}
}

func TestIdempotencyTTLStartsAtSuccessfulCompletion(t *testing.T) {
	t.Parallel()

	now := time.Unix(1, 0)
	ttl := time.Second
	client := &Wormhole{idempotencyCache: make(map[string]*idempotencyEntry)}

	first, created, err := client.loadOrCreateIdempotencyEntry("same", now)
	if err != nil {
		t.Fatal(err)
	}
	if !created {
		t.Fatal("first entry was not created")
	}
	completedAt := now.Add(2 * ttl)
	client.completeIdempotencyEntry(first, completedAt, ttl)

	duplicate, created, err := client.loadOrCreateIdempotencyEntry("same", completedAt.Add(ttl-time.Nanosecond))
	if err != nil {
		t.Fatal(err)
	}
	if created || duplicate != first {
		t.Fatal("completed response was not retained for its full post-completion TTL")
	}

	replacement, created, err := client.loadOrCreateIdempotencyEntry("same", completedAt.Add(ttl))
	if err != nil {
		t.Fatal(err)
	}
	if !created || replacement == first {
		t.Fatal("completed response was not replaced after its post-completion TTL")
	}
}

func TestIdempotencySweeperSkipsInFlight(t *testing.T) {
	t.Parallel()

	client := &Wormhole{idempotencyCache: make(map[string]*idempotencyEntry)}
	inFlight, created, err := client.loadOrCreateIdempotencyEntry("in-flight", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if !created {
		t.Fatal("in-flight entry was not created")
	}

	completed, created, err := client.loadOrCreateIdempotencyEntry("completed", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if !created {
		t.Fatal("completed entry was not created")
	}
	client.completeIdempotencyEntry(completed, time.Now().Add(-time.Second), time.Nanosecond)

	client.sweepIdempotencyCache()

	client.idempotencyMu.Lock()
	defer client.idempotencyMu.Unlock()
	if client.idempotencyCache["in-flight"] != inFlight {
		t.Fatal("sweeper removed in-flight entry")
	}
	if _, ok := client.idempotencyCache["completed"]; ok {
		t.Fatal("sweeper retained expired completed entry")
	}
}

func TestIdempotencyCompletionAndSweepRace(t *testing.T) {
	t.Parallel()

	const iterations = 100
	client := &Wormhole{idempotencyCache: make(map[string]*idempotencyEntry)}

	for i := 0; i < iterations; i++ {
		key := "same"
		entry, created, err := client.loadOrCreateIdempotencyEntry(key, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		if !created {
			t.Fatal("entry was not created")
		}

		var wg sync.WaitGroup
		wg.Add(2)
		go func() {
			defer wg.Done()
			client.completeIdempotencyEntry(entry, time.Now(), time.Hour)
		}()
		go func() {
			defer wg.Done()
			client.sweepIdempotencyCache()
		}()
		wg.Wait()

		client.idempotencyMu.Lock()
		current := client.idempotencyCache[key]
		client.idempotencyMu.Unlock()
		if current != entry {
			t.Fatalf("iteration %d: completed entry was swept", i)
		}
		client.removeIdempotencyEntry(key, entry)
	}
}

func TestIdempotencyClearDuringFlightDoesNotStrandWaiters(t *testing.T) {
	t.Parallel()

	client := &Wormhole{idempotencyCache: make(map[string]*idempotencyEntry)}
	old, created, err := client.loadOrCreateIdempotencyEntry("same", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if !created {
		t.Fatal("old entry was not created")
	}

	waiterDone := make(chan struct{})
	go func() {
		<-old.ready
		close(waiterDone)
	}()

	client.ClearIdempotencyCache()
	current, created, err := client.loadOrCreateIdempotencyEntry("same", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if !created || current == old {
		t.Fatal("clear did not permit a new idempotency entry")
	}

	old.payload = []byte(`"old response"`)
	client.completeIdempotencyEntry(old, time.Now(), time.Hour)
	close(old.ready)

	select {
	case <-waiterDone:
	case <-time.After(time.Second):
		t.Fatal("waiter on cleared in-flight entry was stranded")
	}

	client.idempotencyMu.Lock()
	defer client.idempotencyMu.Unlock()
	if client.idempotencyCache["same"] != current {
		t.Fatal("cleared owner overwrote the newer current entry")
	}
}

func TestIdempotencyUnsafeResponseReplayDoesNotRepeatEffect(t *testing.T) {
	for _, opaque := range []any{func() {}, make(chan int)} {
		client := New(WithIdempotencyKey("unsafe-replay"), WithDiscovery(false))
		calls := 0
		generate := func(context.Context) (*types.StructuredResponse, error) {
			calls++
			return &types.StructuredResponse{Metadata: map[string]any{"opaque": opaque}}, nil
		}
		owner, err := executeTrackedRequest(context.Background(), client, "structured", "request", generate)
		if err != nil || owner == nil {
			t.Fatalf("owner = %v, error = %v", owner, err)
		}
		for range 2 {
			duplicate, err := executeTrackedRequest(context.Background(), client, "structured", "request", generate)
			if duplicate != nil || err == nil || !strings.Contains(err.Error(), "cannot be safely replayed") {
				t.Fatalf("duplicate = %v, error = %v", duplicate, err)
			}
		}
		if calls != 1 {
			t.Fatalf("provider calls = %d, want 1", calls)
		}
		_ = client.Shutdown(context.Background())
	}
}

func TestIdempotencyTextReplayIsDetached(t *testing.T) {
	client := New(WithIdempotencyKey("text-replay"), WithDiscovery(false))
	t.Cleanup(func() { _ = client.Shutdown(context.Background()) })
	calls := 0
	generate := func(context.Context) (*types.TextResponse, error) {
		calls++
		return &types.TextResponse{Metadata: map[string]any{"items": []any{"original"}}}, nil
	}
	owner, err := executeTrackedRequest(context.Background(), client, "text", "request", generate)
	if err != nil {
		t.Fatal(err)
	}
	owner.Metadata["items"].([]any)[0] = "owner mutation"
	first, err := executeTrackedRequest(context.Background(), client, "text", "request", generate)
	if err != nil {
		t.Fatal(err)
	}
	if got := first.Metadata["items"].([]any)[0]; got != "original" {
		t.Fatalf("first item = %q", got)
	}
	first.Metadata["items"].([]any)[0] = "follower mutation"
	second, err := executeTrackedRequest(context.Background(), client, "text", "request", generate)
	if err != nil {
		t.Fatal(err)
	}
	if got := second.Metadata["items"].([]any)[0]; got != "original" {
		t.Fatalf("second item = %q", got)
	}
	if calls != 1 {
		t.Fatalf("provider calls = %d, want 1", calls)
	}
}

func TestIdempotencyTextCannotReplayOpaqueMetadata(t *testing.T) {
	client := New(WithIdempotencyKey("opaque-text"), WithDiscovery(false))
	t.Cleanup(func() { _ = client.Shutdown(context.Background()) })
	calls := 0
	generate := func(context.Context) (*types.TextResponse, error) {
		calls++
		return &types.TextResponse{Metadata: map[string]any{"channel": make(chan int)}}, nil
	}
	owner, err := executeTrackedRequest(context.Background(), client, "text", "request", generate)
	if err != nil || owner == nil {
		t.Fatalf("owner = %v, error = %v", owner, err)
	}
	duplicate, err := executeTrackedRequest(context.Background(), client, "text", "request", generate)
	if err == nil || duplicate != nil || calls != 1 {
		t.Fatalf("duplicate = %v, error = %v, calls = %d", duplicate, err, calls)
	}
}
