package anthropic

import (
	"bytes"
	"encoding/json"
)

// Anthropic API types

type messageResponse struct {
	ID         string        `json:"id"`
	Type       string        `json:"type"`
	Role       string        `json:"role"`
	Content    []contentPart `json:"content"`
	Model      string        `json:"model"`
	StopReason string        `json:"stop_reason"`
	Usage      messageUsage  `json:"usage"`
}

type contentPart struct {
	Type      string            `json:"type"`
	Text      string            `json:"text,omitempty"`
	Thinking  string            `json:"thinking,omitempty"`
	Signature string            `json:"signature,omitempty"`
	ID        string            `json:"id,omitempty"`
	Name      string            `json:"name,omitempty"`
	Citations []json.RawMessage `json:"citations,omitempty"`
	Input     toolInput         `json:"input,omitempty"`
}

type toolInput map[string]any

func (input *toolInput) UnmarshalJSON(data []byte) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	return decoder.Decode((*map[string]any)(input))
}

type messageUsage struct {
	InputTokens              int            `json:"input_tokens"`
	OutputTokens             int            `json:"output_tokens"`
	CacheReadInputTokens     int            `json:"cache_read_input_tokens"`
	CacheCreationInputTokens int            `json:"cache_creation_input_tokens"`
	CacheCreation            map[string]int `json:"cache_creation,omitempty"`
	Raw                      map[string]any `json:"-"`
}

type streamEvent struct {
	Type string `json:"type"`
}

type messageStartEvent struct {
	Type    string          `json:"type"`
	Message messageResponse `json:"message"`
}

type contentBlockDeltaEvent struct {
	Type  string `json:"type"`
	Index int    `json:"index"`
	Delta struct {
		Type        string          `json:"type"`
		Text        string          `json:"text"`
		Thinking    string          `json:"thinking"`
		Signature   string          `json:"signature"`
		Citation    json.RawMessage `json:"citation"`
		PartialJSON string          `json:"partial_json"` // input_json_delta tool-arg fragment
	} `json:"delta"`
}
type messageDeltaEvent struct {
	Type  string        `json:"type"`
	Usage *messageUsage `json:"usage,omitempty"`
	Delta struct {
		StopReason string       `json:"stop_reason,omitempty"`
		Usage      messageUsage `json:"usage,omitempty"`
	} `json:"delta"`
}

type contentBlockStartEvent struct {
	Type         string `json:"type"`
	Index        int    `json:"index"`
	ContentBlock struct {
		Type string `json:"type"` // "tool_use" for tool calls
		ID   string `json:"id"`
		Name string `json:"name"`
	} `json:"content_block"`
}

func (u *messageUsage) UnmarshalJSON(data []byte) error {
	type plain messageUsage
	var decoded plain
	if err := json.Unmarshal(data, &decoded); err != nil {
		return err
	}
	*u = messageUsage(decoded)
	return json.Unmarshal(data, &u.Raw)
}
