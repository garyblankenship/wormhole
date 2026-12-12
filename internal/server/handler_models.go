package server

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"slices"
	"time"
)

func (p *proxy) handleListModels(w http.ResponseWriter, r *http.Request) {
	if r.URL.Query().Has("client_version") {
		writeJSON(w, http.StatusOK, struct {
			Models []any `json:"models"`
		}{Models: []any{}})
		return
	}

	providers := mergeProviderNames(p.wh.ConfiguredProviders(), p.wh.ModelDiscoveryProviders())
	var entries []ModelEntry
	failedCount := 0
	staleCount := 0
	ts := time.Now().Unix()

	for _, prov := range providers {
		result, err := p.wh.ListAvailableModelsWithStatus(r.Context(), prov)
		if err != nil {
			failedCount++
			continue
		}
		if result.Stale {
			staleCount++
		}
		for _, m := range result.Models {
			entries = append(entries, ModelEntry{
				ID:      fmt.Sprintf("%s/%s", prov, m.ID),
				Object:  "model",
				Created: ts,
				OwnedBy: prov,
			})
		}
	}

	for _, name := range slices.Sorted(maps.Keys(p.modelAliases)) {
		entries = append(entries, ModelEntry{
			ID: name, Object: "model", Created: ts, OwnedBy: p.modelAliases[name].provider,
		})
	}
	if entries == nil {
		entries = []ModelEntry{}
	}

	w.Header().Set("X-Wormhole-Discovery-Failed-Count", fmt.Sprintf("%d", failedCount))
	w.Header().Set("X-Wormhole-Discovery-Stale-Count", fmt.Sprintf("%d", staleCount))
	writeJSON(w, http.StatusOK, ModelListResponse{
		Object: "list",
		Data:   entries,
	})
}

func mergeProviderNames(groups ...[]string) []string {
	seen := make(map[string]bool)
	var providers []string
	for _, group := range groups {
		for _, provider := range group {
			if seen[provider] {
				continue
			}
			seen[provider] = true
			providers = append(providers, provider)
		}
	}
	return providers
}

func decodeRequestBody(w http.ResponseWriter, r *http.Request, dst any) error {
	r.Body = http.MaxBytesReader(w, r.Body, maxProxyRequestBodyBytes)
	decoder := json.NewDecoder(r.Body)
	if err := decoder.Decode(dst); err != nil {
		return err
	}
	if decoder.Decode(&struct{}{}) != io.EOF {
		return errors.New("request body must contain a single JSON value")
	}
	return nil
}

// decodePreciseJSON preserves numeric literals in the few raw JSON fields
// whose values must survive translation, without changing other consumers.
func decodePreciseJSON(data []byte, dst any) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	return decoder.Decode(dst)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	err := http.NewResponseController(w).SetWriteDeadline(time.Now().Add(streamWriteTimeout))
	if err != nil && !errors.Is(err, http.ErrNotSupported) {
		slog.Warn("failed to set proxy response deadline")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		slog.Warn("failed to write proxy response")
	}
}

func writeError(w http.ResponseWriter, status int, code, message, errType string) {
	writeJSON(w, status, ErrorResponse{
		Error: ErrorDetail{
			Message: message,
			Type:    errType,
			Code:    code,
		},
	})
}
