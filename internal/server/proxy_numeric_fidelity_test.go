package server

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/garyblankenship/wormhole/v4/types"
)

func TestProxyPreservesSchemaAndToolHistoryNumbers(t *testing.T) {
	const number = "9007199254740993"
	tests := []struct {
		name, path, body string
	}{
		{
			name: "chat completions",
			path: "/v1/chat/completions",
			body: `{"model":"gpt-test","messages":[{"role":"assistant","tool_calls":[{"id":"call_1","type":"function","function":{"name":"lookup","arguments":"{\"n\":9007199254740993}"}}]}],"tools":[{"type":"function","function":{"name":"lookup","parameters":{"type":"object","properties":{"n":{"type":"integer","enum":[9007199254740993]}}}}}],"response_format":{"type":"json_schema","json_schema":{"name":"result","schema":{"type":"integer","enum":[9007199254740993]}}}}`,
		},
		{
			name: "responses",
			path: "/v1/responses",
			body: `{"model":"gpt-test","input":[{"type":"function_call","call_id":"call_1","name":"lookup","arguments":"{\"n\":9007199254740993}"}],"tools":[{"type":"function","name":"lookup","parameters":{"type":"object","properties":{"n":{"type":"integer","enum":[9007199254740993]}}}}]}`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			provider := newCapturingTextProvider("openai")
			rec := performRequest(newCapturingTestProxy(provider), http.MethodPost, tt.path, tt.body)
			require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
			request := provider.lastRequest()
			require.Len(t, request.Tools, 1)
			schema, err := json.Marshal(request.Tools[0].InputSchema)
			require.NoError(t, err)
			require.Contains(t, string(schema), number)
			if tt.name == "chat completions" {
				format, err := json.Marshal(request.ResponseFormat)
				require.NoError(t, err)
				require.Contains(t, string(format), number)
			}
			require.Len(t, request.Messages, 1)
			assistant, ok := request.Messages[0].(*types.AssistantMessage)
			require.True(t, ok)
			require.Len(t, assistant.ToolCalls, 1)
			require.Equal(t, json.Number(number), assistant.ToolCalls[0].Arguments["n"])
		})
	}
}

func TestProxyRejectsTrailingToolArgumentsOnBothRoutes(t *testing.T) {
	tests := []struct{ path, body string }{
		{"/v1/chat/completions", `{"model":"gpt-test","messages":[{"role":"assistant","tool_calls":[{"id":"call_1","type":"function","function":{"name":"lookup","arguments":"{} {}"}}]}]}`},
		{"/v1/responses", `{"model":"gpt-test","input":[{"type":"function_call","call_id":"call_1","name":"lookup","arguments":"{} {}"}]}`},
	}
	for _, tt := range tests {
		t.Run(tt.path, func(t *testing.T) {
			provider := newCapturingTextProvider("openai")
			rec := performRequest(newCapturingTestProxy(provider), http.MethodPost, tt.path, tt.body)
			require.Equal(t, http.StatusBadRequest, rec.Code)
			require.Empty(t, provider.lastRequest().Model)
		})
	}
}
