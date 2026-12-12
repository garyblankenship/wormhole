package discovery

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
)

var (
	errCachePathTraversal = errors.New("path traversal attempt detected")
	errInvalidCachePath   = errors.New("invalid path")
)

func expandPath(path string) (string, error) {
	expanded := path
	if strings.HasPrefix(path, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		expanded = filepath.Join(home, path[2:])
	}

	return validateCachePath(expanded)
}

func validateCachePath(path string) (string, error) {
	if path == "" || strings.Contains(path, "\x00") {
		return "", errInvalidCachePath
	}
	cleaned := filepath.Clean(path)
	if strings.Contains(cleaned, "..") {
		return "", errCachePathTraversal
	}
	return cleaned, nil
}
