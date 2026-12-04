package gemini

import (
	"encoding/json"
	"testing"

	"github.com/garyblankenship/wormhole/v4/types"
)

func TestGeminiUsagePresence(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name     string
		metadata any
		absent   bool
		want     bool
	}{
		{name: "absent", absent: true},
		{name: "null"},
		{name: "empty", metadata: map[string]any{}},
		{name: "null count", metadata: map[string]any{"promptTokenCount": nil}},
		{name: "zero", metadata: map[string]any{"promptTokenCount": 0}, want: true},
		{name: "positive", metadata: map[string]any{"promptTokenCount": 3}, want: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			payload := map[string]any{
				"candidates": []any{map[string]any{"content": map[string]any{"parts": []any{
					map[string]any{"text": "created"},
					map[string]any{"inlineData": map[string]any{"mimeType": "image/png", "data": "aW1hZ2U="}},
				}}}},
			}
			if !tc.absent {
				payload["usageMetadata"] = tc.metadata
			}
			body, err := json.Marshal(payload)
			if err != nil {
				t.Fatal(err)
			}
			var wire geminiTextResponse
			if err := json.Unmarshal(body, &wire); err != nil {
				t.Fatal(err)
			}
			provider := New("", types.ProviderConfig{})
			text, err := provider.transformTextResponse(&wire)
			if err != nil {
				t.Fatal(err)
			}
			image, err := provider.transformImagesResponse(&wire, "model")
			if err != nil {
				t.Fatal(err)
			}
			if (text.Usage != nil) != tc.want || (image.Usage != nil) != tc.want {
				t.Fatalf("text usage=%#v image usage=%#v want presence %v", text.Usage, image.Usage, tc.want)
			}
			chunks, _, err := provider.parseStreamEvent(string(body))
			if err != nil {
				t.Fatal(err)
			}
			var usage *types.Usage
			for _, chunk := range chunks {
				if chunk.Usage != nil {
					usage = chunk.Usage
				}
			}
			if (usage != nil) != tc.want {
				t.Fatalf("stream usage=%#v want presence %v", usage, tc.want)
			}
			encoded, err := json.Marshal(image)
			if err != nil {
				t.Fatal(err)
			}
			var fields map[string]any
			if err := json.Unmarshal(encoded, &fields); err != nil {
				t.Fatal(err)
			}
			if _, present := fields["usage"]; present != tc.want {
				t.Fatalf("image JSON usage presence=%v", present)
			}
		})
	}
}

func TestGeminiEmptyTrailingUsageDoesNotReportSnapshot(t *testing.T) {
	t.Parallel()
	provider := New("", types.ProviderConfig{})
	var snapshot *types.Usage
	for _, metadata := range []map[string]any{{"promptTokenCount": 4}, {}} {
		body, err := json.Marshal(map[string]any{"usageMetadata": metadata})
		if err != nil {
			t.Fatal(err)
		}
		chunks, _, err := provider.parseStreamEvent(string(body))
		if err != nil {
			t.Fatal(err)
		}
		for _, chunk := range chunks {
			if chunk.Usage != nil {
				snapshot = chunk.Usage
			}
		}
	}
	if snapshot == nil || snapshot.PromptTokens != 4 {
		t.Fatalf("snapshot=%#v", snapshot)
	}
}
