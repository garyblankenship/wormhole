package discovery

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/garyblankenship/wormhole/v4/types"
)

func TestAuditConcurrentCachePublicationKeepsDiskAndMemoryAligned(t *testing.T) {
	t.Parallel()
	cache := newFileBackedCache(t)
	started, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	cache.writeShard = func(path string, data []byte) error {
		once.Do(func() { close(started); <-release })
		return writeShardAtomic(path, data)
	}
	first, second := make(chan struct{}), make(chan struct{})
	go func() { cache.Set("test", testModels("first")); close(first) }()
	<-started
	go func() { cache.Set("test", testModels("second")); close(second) }()
	close(release)
	<-first
	<-second
	data, err := os.ReadFile(cache.getProviderFilePath("test"))
	if err != nil {
		t.Fatal(err)
	}
	var disk CacheEntry
	if err := json.Unmarshal(data, &disk); err != nil {
		t.Fatal(err)
	}
	cache.memoryMu.RLock()
	memory := cache.memory["test"]
	cache.memoryMu.RUnlock()
	if disk.Models[0].ID != memory.Models[0].ID || !disk.Timestamp.Equal(memory.Timestamp) {
		t.Fatalf("disk %s %v != memory %s %v", disk.Models[0].ID, disk.Timestamp, memory.Models[0].ID, memory.Timestamp)
	}
}

func TestAuditCacheGetRechecksMemoryAfterWaitingForProvider(t *testing.T) {
	t.Parallel()
	cache := newFileBackedCache(t)
	cache.Set("test", testModels("old"))
	cache.memoryMu.Lock()
	delete(cache.memory, "test")
	cache.memoryMu.Unlock()
	lock := cache.getProviderLock("test")
	lock.Lock()
	done := make(chan struct{})
	result := make(chan []*types.ModelInfo, 1)
	go func() {
		models, _ := cache.Get("test")
		result <- models
		close(done)
	}()
	requireLifecycleReaderActive(t, cache, done)
	cache.memoryMu.Lock()
	cache.memory["test"] = &CacheEntry{Models: testModels("new"), Timestamp: time.Now()}
	cache.memoryMu.Unlock()
	lock.Unlock()
	<-done
	if got := <-result; len(got) != 1 || got[0].ID != "new-model" {
		t.Fatalf("Get returned stale data: %v", got)
	}
}

type auditBlockedFetcher struct {
	started chan struct{}
	release chan struct{}
}

func (f *auditBlockedFetcher) Name() string { return "audit" }
func (f *auditBlockedFetcher) FetchModels(ctx context.Context) ([]*types.ModelInfo, error) {
	close(f.started)
	select {
	case <-f.release:
		return testModels("audit"), nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}
func TestAuditClearInvalidatesInflightFetch(t *testing.T) {
	t.Parallel()
	f := &auditBlockedFetcher{started: make(chan struct{}), release: make(chan struct{})}
	svc := NewDiscoveryService(DiscoveryConfig{DisableBackgroundRefresh: true, EnableFileCache: true, FileCachePath: filepath.Join(t.TempDir(), "models.json")}, f)
	t.Cleanup(func() { _ = svc.Stop() })
	done := make(chan error, 1)
	go func() { _, err := svc.fetchModels(context.Background(), "audit", false); done <- err }()
	<-f.started
	svc.ClearCache()
	close(f.release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if svc.cache.Size() != 0 {
		t.Fatal("clear was undone by an in-flight fetch")
	}
	if _, err := os.Stat(svc.cache.getProviderFilePath("audit")); !os.IsNotExist(err) {
		t.Fatalf("clear was undone on disk: %v", err)
	}
}
func TestAuditPersistenceFailureKeepsMemoryAndReturnsError(t *testing.T) {
	t.Parallel()
	cache := newFileBackedCache(t)
	want := errors.New("write failed")
	cache.writeShard = func(string, []byte) error { return want }
	cache.Set("test", testModels("test"))
	got, fresh := cache.Get("test")
	if !fresh || len(got) != 1 {
		t.Fatal("memory cache unavailable after failed persistence")
	}
	cache.memoryMu.RLock()
	entry := cache.memory["test"]
	cache.memoryMu.RUnlock()
	if err := cache.persistEntry("test", entry); !errors.Is(err, want) {
		t.Fatalf("persistence error = %v", err)
	}
}
