package discovery

import (
	"bytes"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garyblankenship/wormhole/v4/types"
)

func TestModelCacheOversizedSetIsMemoryOnly(t *testing.T) {
	t.Parallel()

	for _, existing := range []bool{false, true} {
		name := "missing shard"
		if existing {
			name = "preserve ambiguous shard"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			cache := newFileBackedCache(t)
			t.Cleanup(func() { require.NoError(t, cache.Close()) })
			provider := "size-limit-provider"
			path := cache.getProviderFilePath(provider)
			original := []byte("user data at a cache-shaped path")
			if existing {
				require.NoError(t, os.WriteFile(path, original, 0o600))
			}
			writes := 0
			cache.writeShard = func(string, []byte) error {
				writes++
				return nil
			}
			models := testModels(provider)
			models[0].Name = strings.Repeat("x", maxProviderShardVerificationSize)

			cache.Set(provider, models)
			assert.Zero(t, writes, "oversized entries must not reach persistent storage")
			cached, fresh := cache.Get(provider)
			require.True(t, fresh)
			require.Len(t, cached, 1)
			assert.Equal(t, models[0].Name, cached[0].Name)

			cache.Clear()
			cached, fresh = cache.Get(provider)
			assert.False(t, fresh)
			assert.Empty(t, cached)
			if existing {
				data, err := os.ReadFile(path)
				require.NoError(t, err)
				assert.Equal(t, original, data)
			} else {
				assert.NoFileExists(t, path)
			}
		})
	}
}

func TestModelCacheOversizedShardDoesNotResurrectAfterClear(t *testing.T) {
	t.Parallel()

	for _, legacy := range []bool{false, true} {
		name := "current"
		if legacy {
			name = "legacy"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			cache := newFileBackedCache(t)
			t.Cleanup(func() { require.NoError(t, cache.Close()) })
			provider := "oversized-shard-provider"
			path := cache.getProviderFilePath(provider)
			if legacy {
				path = cache.getLegacyProviderFilePath(provider)
			}
			data, err := json.Marshal(CacheEntry{
				SchemaVersion: cacheSchemaVersion,
				Models:        testModels(provider),
				Timestamp:     time.Now(),
				Provider:      provider,
			})
			require.NoError(t, err)
			data = append(data, bytes.Repeat([]byte(" "), maxProviderShardVerificationSize-len(data)+1)...)
			require.NoError(t, os.WriteFile(path, data, 0o600))

			cached, fresh := cache.Get(provider)
			assert.False(t, fresh)
			assert.Empty(t, cached)
			cache.Clear()
			cached, fresh = cache.Get(provider)
			assert.False(t, fresh)
			assert.Empty(t, cached)
			preserved, err := os.ReadFile(path)
			require.NoError(t, err)
			assert.True(t, bytes.Equal(data, preserved), "Clear must preserve the oversized file")
			assert.Zero(t, cache.Size())
		})
	}
}

func TestModelCacheShardSizeBoundary(t *testing.T) {
	t.Parallel()

	cache := newFileBackedCache(t)
	t.Cleanup(func() { require.NoError(t, cache.Close()) })
	provider := "boundary-provider"
	entry := &CacheEntry{
		SchemaVersion: cacheSchemaVersion,
		Models:        []*types.ModelInfo{{ID: "boundary-model"}},
		Timestamp:     time.Now(),
		Provider:      provider,
	}
	data, err := json.MarshalIndent(entry, "", "  ")
	require.NoError(t, err)
	entry.Models[0].ID += strings.Repeat("x", maxProviderShardVerificationSize-len(data))

	require.NoError(t, cache.persistEntry(provider, entry))
	path := cache.getProviderFilePath(provider)
	info, err := os.Stat(path)
	require.NoError(t, err)
	require.EqualValues(t, maxProviderShardVerificationSize, info.Size())
	cached, fresh := cache.Get(provider)
	require.True(t, fresh)
	require.Len(t, cached, 1)
	assert.Equal(t, entry.Models[0].ID, cached[0].ID)

	cache.Clear()
	assert.NoFileExists(t, path)
	cached, fresh = cache.Get(provider)
	assert.False(t, fresh)
	assert.Empty(t, cached)
}
