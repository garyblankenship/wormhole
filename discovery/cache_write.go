package discovery

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"time"

	"github.com/garyblankenship/wormhole/v4/types"
)

// saveToFile persists models independently while retaining lifecycle ownership.
func (c *ModelCache) saveToFile(provider string, models []*types.ModelInfo) {
	c.muClosed.RLock()
	defer c.muClosed.RUnlock()
	if c.closed {
		return
	}
	lock := c.getProviderLock(provider)
	lock.Lock()
	defer lock.Unlock()
	entry := &CacheEntry{SchemaVersion: cacheSchemaVersion, Models: models, Timestamp: time.Now(), Provider: provider}
	if err := c.persistEntry(provider, entry); err != nil {
		log.Print("warning: failed to persist model cache")
	}
}

// persistEntry requires the provider lock and retains the entry's acquisition time.
func (c *ModelCache) persistEntry(provider string, entry *CacheEntry) error {
	data, err := json.MarshalIndent(entry, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal cache entry: %w", err)
	}
	if len(data) > maxProviderShardVerificationSize {
		return fmt.Errorf("cache entry exceeds %d bytes", maxProviderShardVerificationSize)
	}
	providerPath := c.getProviderFilePath(provider)
	if err := os.MkdirAll(filepath.Dir(providerPath), 0750); err != nil {
		return fmt.Errorf("create cache directory: %w", err)
	}
	if err := c.writeShard(providerPath, data); err != nil {
		return fmt.Errorf("write cache shard: %w", err)
	}
	return nil
}
