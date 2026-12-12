package openai

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garyblankenship/wormhole/v4/types"
)

// responseFunctionCallToToolCall must flag a malformed tool-call arguments JSON
// (ArgsInvalid + nil Arguments + parse error) on the Responses-API parse path,
// matching the Chat-transform contract enforced via types.MarkArgsError.
func TestResponseFunctionCallToToolCall_MalformedArgs(t *testing.T) {
	t.Parallel()

	tc := responseFunctionCallToToolCall(responsesOutputItem{
		CallID:    "call_1",
		Name:      "do_thing",
		Arguments: `{"x": `, // truncated -> invalid JSON
	})

	assert.Equal(t, "call_1", tc.ID)
	assert.Equal(t, "do_thing", tc.Name)
	assert.True(t, tc.ArgsInvalid, "malformed args must set ArgsInvalid")
	assert.Nil(t, tc.Arguments, "malformed args must clear Arguments to nil")
	assert.NotEmpty(t, tc.ArgsParseError, "malformed args must record parse error")
	require.NotNil(t, tc.Function)
	assert.Equal(t, `{"x": `, tc.Function.Arguments, "raw fragment retained on Function.Arguments")
}

func TestResponseFunctionCallToToolCall_ValidArgs(t *testing.T) {
	t.Parallel()

	tc := responseFunctionCallToToolCall(responsesOutputItem{
		CallID:    "call_2",
		Name:      "do_thing",
		Arguments: `{"x":1}`,
	})

	assert.Equal(t, "call_2", tc.ID)
	assert.False(t, tc.ArgsInvalid)
	assert.Empty(t, tc.ArgsParseError)
	require.NotNil(t, tc.Arguments)
	assert.Equal(t, json.Number("1"), tc.Arguments["x"])
}

func TestResponseFunctionCallToToolCall_EmptyArgsAndIDFallback(t *testing.T) {
	t.Parallel()

	tc := responseFunctionCallToToolCall(responsesOutputItem{
		ID:        "id_fallback",
		Name:      "do_thing",
		Arguments: "",
	})

	assert.Equal(t, "id_fallback", tc.ID, "CallID empty -> falls back to ID")
	assert.False(t, tc.ArgsInvalid)
	assert.Empty(t, tc.ArgsParseError)
	assert.Equal(t, map[string]any{}, tc.Arguments, "empty args -> empty map (emptyVal)")
}

func TestResponsesTextIncludesAllMessages(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, topLevel, want string
	}{
		{name: "native-output-items", want: "Alpha beta."},
		{name: "top-level-output-text", topLevel: "authoritative", want: "authoritative"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			provider := &Provider{}
			response := &responsesResponse{
				OutputText: tc.topLevel,
				Output: []responsesOutputItem{
					{Type: responsesItemMessage, Content: []responsesContentPart{{Type: responsesContentOutputText, Text: "Alpha "}}},
					{Type: "reasoning", Summary: []responsesContentPart{{Type: "summary_text", Text: "Checked the ledger."}}},
					{Type: responsesItemFunctionCall, CallID: "lookup-b", Name: "ledger_lookup"},
					{Type: responsesItemMessage, Content: []responsesContentPart{{Type: responsesContentOutputText, Text: "beta."}}},
				},
			}
			got := provider.transformResponsesTextResponse(response)
			require.Equal(t, tc.want, got.Text)
			require.NotNil(t, got.Thinking)
			require.Equal(t, "Checked the ledger.", got.Thinking.Content)
			require.Len(t, got.ToolCalls, 1)
			require.Equal(t, "lookup-b", got.ToolCalls[0].ID)
			require.Equal(t, types.FinishReasonToolCalls, got.FinishReason)
		})
	}
}

func TestResponsesIncompleteTakesPriorityOverToolCalls(t *testing.T) {
	t.Parallel()
	p := &Provider{}
	for _, tc := range []struct {
		name, detail, itemStatus string
		want                     types.FinishReason
	}{
		{"limit", `"status":"incomplete","incomplete_details":{"reason":"max_output_tokens"},`, "completed", types.FinishReasonLength},
		{"filter", `"incomplete_details":{"reason":"content_filter"},`, "completed", types.FinishReasonContentFilter},
		{"unknown", `"incomplete_details":{"reason":"other"},`, "completed", types.FinishReasonIncomplete},
		{"status only", `"status":"incomplete",`, "completed", types.FinishReasonIncomplete},
		{"unfinished item", "", "incomplete", types.FinishReasonIncomplete},
		{"pending item", "", "in_progress", types.FinishReasonIncomplete},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := `{` + tc.detail + `"output":[{"type":"function_call","status":"` + tc.itemStatus + `","name":"run","call_id":"one","arguments":"{}"}]}`
			var response responsesResponse
			require.NoError(t, json.Unmarshal([]byte(raw), &response))
			out := p.transformResponsesTextResponse(&response)
			require.Len(t, out.ToolCalls, 1)
			assert.Equal(t, tc.want, out.FinishReason)
			chunk, err := p.parseResponsesStreamChunk([]byte(`{"type":"response.incomplete","response":` + raw + `}`))
			require.NoError(t, err)
			require.NotNil(t, chunk)
			require.Len(t, chunk.ToolCalls, 1)
			require.NotNil(t, chunk.FinishReason)
			assert.Equal(t, tc.want, *chunk.FinishReason)
		})
	}
	for _, event := range []string{`{"type":"response.incomplete"}`, `{"type":"response.incomplete","response":{}}`} {
		chunk, err := p.parseResponsesStreamChunk([]byte(event))
		require.NoError(t, err)
		require.NotNil(t, chunk)
		require.NotNil(t, chunk.FinishReason)
		assert.Equal(t, types.FinishReasonIncomplete, *chunk.FinishReason)
	}
}
