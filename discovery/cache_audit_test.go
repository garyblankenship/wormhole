package discovery

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/garyblankenship/wormhole/v4/types"
)

func TestAuditInvalidCachePathDisablesPersistence(t *testing.T) {
	t.Parallel()
	for _, path := range []string{"", "../bad", "bad\x00path"} {
		c := NewModelCache(DiscoveryConfig{FileCachePath: path, EnableFileCache: true, CacheTTL: time.Hour})
		if c.enableFileCache {
			t.Fatalf("file cache enabled for %q", path)
		}
		c.Set("audit", testModels("new"))
		c.Clear()
		if _, ok := c.Get("audit"); ok {
			t.Fatal("clear retained memory")
		}
	}
}

func TestAuditClearLegacyOwnership(t *testing.T) {
	t.Parallel()
	for _, kind := range []string{"valid", "unknown", "ambiguous", "unversioned", "missing-provider", "symlink"} {
		t.Run(kind, func(t *testing.T) {
			t.Parallel()
			c := newFileBackedCache(t)
			entry := &CacheEntry{Provider: "audit", Timestamp: time.Now(), Models: testModels("audit")}
			if kind == "missing-provider" {
				entry.Provider = ""
			}
			data, err := json.Marshal(FileCache{Version: "1", Updated: time.Now(), Entries: map[string]*CacheEntry{"audit": entry}})
			if err != nil {
				t.Fatal(err)
			}
			if kind == "unversioned" {
				data, err = json.Marshal(FileCache{Entries: map[string]*CacheEntry{"audit": entry}})
				if err != nil {
					t.Fatal(err)
				}
			}
			if kind == "unknown" {
				data = append(data[:len(data)-1], []byte(",\"other\":true}")...)
			}
			if kind == "ambiguous" {
				data = []byte(`{"entries":{}}`)
			}
			path := c.filePath
			if kind == "symlink" {
				target := filepath.Join(filepath.Dir(path), "target")
				if err := os.WriteFile(target, data, 0600); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(target, path); err != nil {
					t.Fatal(err)
				}
			} else if err := os.WriteFile(path, data, 0600); err != nil {
				t.Fatal(err)
			}
			c.Clear()
			_, err = os.Lstat(path)
			if kind == "valid" && !os.IsNotExist(err) {
				t.Fatalf("valid file remains: %v", err)
			}
			if kind != "valid" && err != nil {
				t.Fatalf("ambiguous file removed: %v", err)
			}
			if _, ok := c.Get("audit"); ok {
				t.Fatal("clear reloaded a preserved legacy file")
			}
		})
	}
}

func TestAuditAcquisitionFloorSurvivesCleanup(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"failed", "oversized"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				c := newFileBackedCache(t)
				c.memoryTTL = time.Minute
				c.Set("audit", testModels("old"))
				<-time.After(time.Second)
				if mode == "failed" {
					c.writeShard = func(string, []byte) error { return errors.New("write failed") }
				}
				models := testModels("new")
				if mode == "oversized" {
					models = []*types.ModelInfo{{ID: strings.Repeat("x", maxProviderShardVerificationSize)}}
				}
				c.Set("audit", models)
				<-time.After(time.Minute)
				c.cleanupExpired()
				if c.Size() != 0 {
					t.Fatal("expired catalog remains in memory")
				}
				if models, ok := c.Get("audit"); ok {
					t.Fatalf("older file promoted: %v", models)
				}
			})
		})
	}
}

func TestAuditLargeLegacyFallsBackAndRemains(t *testing.T) {
	t.Parallel()
	c := newFileBackedCache(t)
	f, err := os.Create(c.filePath)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(maxLegacyCacheSize + 1); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	if _, ok := c.Get("audit"); ok {
		t.Fatal("oversized legacy file loaded")
	}
	c.Clear()
	if _, err := os.Stat(c.filePath); err != nil {
		t.Fatalf("oversized file removed: %v", err)
	}
}

func TestModelCacheClearPreservesAmbiguousShards(t *testing.T) {
	t.Parallel()
	const identity = `{"schema_version":1,"provider":"foo"`
	const timestamp = `,"timestamp":"2026-01-01T00:00:00Z"`
	for name, contents := range map[string]string{
		"foreign file":      identity + `,"notes":"keep"}`,
		"missing models":    identity + timestamp + `}`,
		"null models":       identity + timestamp + `,"models":null}`,
		"missing timestamp": identity + `,"models":[]}`,
		"zero timestamp":    identity + `,"timestamp":"0001-01-01T00:00:00Z","models":[]}`,
		"unknown field":     identity + timestamp + `,"models":[],"notes":"keep"}`,
		"trailing object":   identity + timestamp + `,"models":[]} {}`,
	} {
		t.Run(name, func(t *testing.T) {
			c := newFileBackedCache(t)
			paths := []string{c.getLegacyProviderFilePath("foo"), c.getProviderFilePath("foo")}
			for _, path := range paths {
				if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			c.Clear()
			for _, path := range paths {
				if got, err := os.ReadFile(path); err != nil || string(got) != contents {
					t.Fatalf("Clear changed %s: got %q, error = %v", path, got, err)
				}
			}
		})
	}
}
