package discovery

import (
	"bytes"
	"encoding/json"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// maxProviderShardVerificationSize bounds shard persistence, loading, and
// ownership verification. Larger files remain untouched and are never loaded.
const maxProviderShardVerificationSize = 32 * 1024 * 1024

// Legacy monoliths can contain multiple providers, but must remain bounded.
const maxLegacyCacheSize = 64 * 1024 * 1024

// Clear removes all cached entries
func (c *ModelCache) Clear() {
	c.muClosed.Lock()
	defer c.muClosed.Unlock()

	c.clearGen++
	c.clearedAt = time.Now()

	c.memoryMu.Lock()
	for k := range c.memory {
		delete(c.memory, k)
	}
	c.memoryMu.Unlock()
	if c.enableFileCache {
		// Remove monolithic file for backward compatibility
		if c.ownsLegacyFile() {
			if err := os.Remove(c.filePath); err != nil && !os.IsNotExist(err) {
				// Log warning - file removal failed for unexpected reason
				log.Printf("warning: failed to remove cache file %s: %v", c.filePath, err) // #nosec G304 - path validated via ValidatePath
			}
		}
		// Remove provider-specific files
		c.clearProviderFiles()
	}
}

// ownsLegacyFile requires the legacy format and rejects unknown or ambiguous data.
func (c *ModelCache) ownsLegacyFile() bool {
	info, err := os.Lstat(c.filePath)
	if err != nil || !info.Mode().IsRegular() {
		return false
	}
	data, err := readBoundedCacheFile(c.filePath, maxLegacyCacheSize)
	if err != nil {
		return false
	}
	var fileCache FileCache
	if !decodeOwnedCacheFile(data, &fileCache) || fileCache.Version != "1" || fileCache.Updated.IsZero() || len(fileCache.Entries) == 0 {
		return false
	}
	for provider, entry := range fileCache.Entries {
		if provider == "" || entry == nil || entry.Timestamp.IsZero() || entry.Provider != provider || entry.Models == nil {
			return false
		}
	}
	return true
}

// Deletion requires a single known document, even when the read path could
// tolerate extra fields from another writer.
func decodeOwnedCacheFile(data []byte, target any) bool {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	return decoder.Decode(target) == nil && decoder.Decode(new(json.RawMessage)) == io.EOF
}

// clearProviderFiles removes only provider-specific cache files whose complete
// contents prove they belong to this cache. Prefix matching alone is unsafe:
// the cache directory can contain unrelated user files with the same prefix.
func (c *ModelCache) clearProviderFiles() {
	dir := filepath.Dir(c.filePath)
	base := filepath.Base(c.filePath)
	ext := filepath.Ext(base)
	if ext != "" {
		base = strings.TrimSuffix(base, ext)
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		log.Printf("warning: failed to list provider cache directory %s: %v", dir, err) // #nosec G304 - path validated via ValidatePath
		return
	}
	for _, entry := range entries {
		if !isProviderCacheFilename(entry.Name(), base, ext) || entry.Type()&os.ModeSymlink != 0 {
			continue
		}
		info, err := entry.Info()
		if err != nil || !info.Mode().IsRegular() {
			continue
		}

		path := filepath.Join(dir, entry.Name())
		if !c.ownsProviderShard(path) {
			continue
		}
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			log.Printf("warning: failed to remove provider cache file %s: %v", path, err) // #nosec G304 - path validated via ValidatePath
		}
	}
}

func isProviderCacheFilename(name, base, ext string) bool {
	return strings.HasPrefix(name, base+"-") && strings.HasSuffix(name, ext)
}

// ownsProviderShard returns true only for a complete, current-schema shard
// whose embedded provider identity maps back to this exact current or legacy
// filename. It deliberately treats malformed and ambiguous files as user data.
func (c *ModelCache) ownsProviderShard(path string) bool {
	data, err := readCacheFile(path)
	if err != nil {
		return false
	}
	var entry CacheEntry
	if !decodeOwnedCacheFile(data, &entry) || entry.SchemaVersion != cacheSchemaVersion ||
		entry.Provider == "" || entry.Timestamp.IsZero() || entry.Models == nil {
		return false
	}

	cleanedPath := filepath.Clean(path)
	return cleanedPath == filepath.Clean(c.getProviderFilePath(entry.Provider)) ||
		cleanedPath == filepath.Clean(c.getLegacyProviderFilePath(entry.Provider))
}

// Size returns the number of entries in the memory cache
func (c *ModelCache) Size() int {
	c.memoryMu.RLock()
	defer c.memoryMu.RUnlock()
	return len(c.memory)
}

// StartCleanup starts a background goroutine that periodically removes expired entries.
// A nonpositive interval disables cleanup.
func (c *ModelCache) StartCleanup(interval time.Duration) {
	if !c.admitCleanup(interval) {
		return
	}
	go func() {
		defer c.wg.Done()
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				c.cleanupExpired()
			case <-c.stopCh:
				return
			}
		}
	}()
}

// admitCleanup reserves a cleanup worker while lifecycle admission is held so
// Close cannot begin waiting before the worker is accounted for.
func (c *ModelCache) admitCleanup(interval time.Duration) bool {
	if interval <= 0 {
		return false
	}
	c.muClosed.RLock()
	defer c.muClosed.RUnlock()

	if c.closed {
		return false
	}
	c.wg.Add(1)
	return true
}

// Close stops the cleanup goroutine and waits for it to finish
func (c *ModelCache) Close() error {
	c.muClosed.Lock()
	c.closed = true
	c.muClosed.Unlock()

	c.stopOnce.Do(func() {
		close(c.stopCh)
		c.wg.Wait()
	})
	return nil
}

// cleanupExpired removes expired entries from the memory cache
func (c *ModelCache) cleanupExpired() {
	c.memoryMu.Lock()
	defer c.memoryMu.Unlock()
	now := time.Now()
	for k, entry := range c.memory {
		if !c.memoryEntryFresh(entry, now) {
			delete(c.memory, k)
		}
	}
	// Once the acquisition itself has expired, every older disk copy has
	// expired too. No provider history is needed beyond that point.
	for provider, acquired := range c.acquisitionFloor {
		if now.Sub(acquired) > c.fileTTL {
			delete(c.acquisitionFloor, provider)
		}
	}
}
