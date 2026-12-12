package middleware

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"sync"
	"time"

	"github.com/garyblankenship/wormhole/v4/types"
)

// Cache interface for middleware
type Cache interface {
	Get(key string) (any, bool)
	Set(key string, value any, ttl time.Duration)
	Delete(key string)
	Clear()
	Close() error
}

// MemoryCache implements an in-memory cache
type MemoryCache struct {
	mu        sync.RWMutex
	entries   map[string]*cacheEntry
	expiry    expirationHeap
	maxSize   int
	stopCh    chan struct{}
	wg        sync.WaitGroup
	closeOnce sync.Once
}

type cacheEntry struct {
	key        string
	value      any
	expiration time.Time
	heapIndex  int
}

// NewMemoryCache creates a new in-memory cache
func NewMemoryCache(maxSize int) *MemoryCache {
	cache := &MemoryCache{
		entries: make(map[string]*cacheEntry),
		maxSize: maxSize,
		stopCh:  make(chan struct{}),
	}

	// Start cleanup goroutine
	cache.wg.Add(1)
	go cache.cleanup()

	return cache
}

// Get retrieves a value from the cache
func (mc *MemoryCache) Get(key string) (any, bool) {
	mc.mu.RLock()
	defer mc.mu.RUnlock()

	entry, exists := mc.entries[key]
	if !exists {
		return nil, false
	}

	if time.Now().After(entry.expiration) {
		return nil, false
	}

	return entry.value, true
}

// Set stores a value in the cache
func (mc *MemoryCache) Set(key string, value any, ttl time.Duration) {
	mc.mu.Lock()
	defer mc.mu.Unlock()

	expiration := time.Now().Add(ttl)
	if entry, exists := mc.entries[key]; exists {
		entry.value = value
		entry.expiration = expiration
		mc.expiry.fix(entry)
		return
	}

	// Evict the earliest expiration, including expired entries still awaiting cleanup.
	if len(mc.entries) >= mc.maxSize {
		mc.evictOldest()
	}

	entry := &cacheEntry{key: key, value: value, expiration: expiration}
	mc.entries[key] = entry
	mc.expiry.add(entry)
}

// Delete removes a value from the cache
func (mc *MemoryCache) Delete(key string) {
	mc.mu.Lock()
	defer mc.mu.Unlock()

	if _, exists := mc.entries[key]; exists {
		mc.deleteLocked(key)
	}
}

// Clear removes all entries from the cache
func (mc *MemoryCache) Clear() {
	mc.mu.Lock()
	defer mc.mu.Unlock()

	mc.entries = make(map[string]*cacheEntry)
	mc.expiry = nil
}

func (mc *MemoryCache) evictOldest() {
	if len(mc.expiry) > 0 {
		mc.deleteLocked(mc.expiry[0].key)
	}
}

func (mc *MemoryCache) deleteLocked(key string) {
	entry := mc.entries[key]
	mc.expiry.remove(entry)
	delete(mc.entries, key)
}

func (mc *MemoryCache) cleanupExpiredLocked(now time.Time) {
	for len(mc.expiry) > 0 && now.After(mc.expiry[0].expiration) {
		mc.deleteLocked(mc.expiry[0].key)
	}
}

func (mc *MemoryCache) cleanup() {
	defer mc.wg.Done()
	ticker := time.NewTicker(5 * time.Minute)
	defer ticker.Stop()

	for {
		select {
		case <-ticker.C:
			mc.mu.Lock()
			now := time.Now()
			mc.cleanupExpiredLocked(now)
			mc.mu.Unlock()
		case <-mc.stopCh:
			return
		}
	}
}

// CacheKeyGenerator generates cache keys from requests
type CacheKeyGenerator func(req any) (string, error)

// DefaultCacheKeyGenerator hashes the request and provider-visible fields
// omitted by the default JSON representation.
func DefaultCacheKeyGenerator(req any) (string, error) {
	data, err := json.Marshal(req)
	if err != nil {
		return "", err
	}

	h := sha256.New()
	h.Write(data)
	if po, ok := req.(interface{ GetProviderOptions() map[string]any }); ok {
		if opts := po.GetProviderOptions(); len(opts) > 0 {
			ob, err := json.Marshal(opts)
			if err != nil {
				return "", err
			}
			h.Write(ob)
		}
	}
	// ToolResultMessage marshals to the OpenAI wire format. Other providers
	// also interpret the function name and error at each message position.
	type toolIdentity struct {
		Position int
		Function string
		Error    string
	}
	messages, systemPrompt := cacheMessageFields(req)
	if systemPrompt != "" {
		// Direct SDK requests can supply a prompt outside the message list.
		// Its JSON string encoding is distinct from options and tool metadata.
		if err := json.NewEncoder(h).Encode(systemPrompt); err != nil {
			return "", err
		}
	}
	var tools []toolIdentity
	for i, message := range messages {
		if result, ok := message.(*types.ToolResultMessage); ok && result != nil {
			tools = append(tools, toolIdentity{i, result.FunctionName, result.Error})
		}
	}
	if len(tools) > 0 {
		if err := json.NewEncoder(h).Encode(tools); err != nil {
			return "", err
		}
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func cacheMessageFields(req any) ([]types.Message, string) {
	switch r := req.(type) {
	case types.TextRequest:
		return r.Messages, r.SystemPrompt
	case *types.TextRequest:
		return r.Messages, r.SystemPrompt
	case types.StructuredRequest:
		return r.Messages, r.SystemPrompt
	case *types.StructuredRequest:
		return r.Messages, r.SystemPrompt
	case interface {
		CacheMessageFields() ([]types.Message, string)
	}:
		return r.CacheMessageFields()
	case interface{ CacheMessages() []types.Message }:
		return r.CacheMessages(), ""
	default:
		return nil, ""
	}
}

// CacheConfig holds cache middleware configuration
type CacheConfig struct {
	Cache         Cache
	TTL           time.Duration
	KeyGenerator  CacheKeyGenerator
	CacheableFunc func(req any) bool

	// CoordinateFills enables sharing of overlapping cache misses only when
	// FillIdentity supplies a nonempty identity and MaxConcurrentFills is positive.
	// It defaults to false: stochastic generation keeps independent misses.
	CoordinateFills bool
	// MaxConcurrentFills bounds distinct in-flight keys, not waiting callers.
	// At capacity, new keys bypass coordination and proceed independently.
	MaxConcurrentFills int
	// FillIdentity must identify the complete effective credential, tenant,
	// route and other context-dependent downstream behavior for this request.
	// When coordination is enabled, a nil callback or empty identity bypasses
	// both the stored cache and in-flight sharing.
	// A nonempty identity also partitions stored cache entries when coordination
	// is enabled, even when an in-flight capacity limit causes a bypass.
	// With client idempotency and WithProviderMiddleware, this callback also
	// runs before replay, on the original request and primary route. It must
	// deterministically identify the caller before other middleware runs.
	// Missing identities disable both replay and shared cache fills.
	// Its result is hashed before retention; never return raw secrets unless
	// hashing them in-process is acceptable to the caller's security policy.
	FillIdentity func(ctx context.Context, req any) string
}

// Close stops the cleanup goroutine and waits for it to finish
func (mc *MemoryCache) Close() error {
	mc.closeOnce.Do(func() {
		close(mc.stopCh)
		mc.wg.Wait()
	})
	return nil
}
