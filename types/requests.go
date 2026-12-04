package types

// BaseRequest contains common request fields
type BaseRequest struct {
	Model             string         `json:"model"`
	Temperature       *float32       `json:"temperature,omitempty"`
	TopP              *float32       `json:"top_p,omitempty"`
	MaxTokens         *int           `json:"max_tokens,omitempty"`
	Stop              []string       `json:"stop,omitempty"`
	PresencePenalty   *float32       `json:"presence_penalty,omitempty"`
	FrequencyPenalty  *float32       `json:"frequency_penalty,omitempty"`
	Seed              *int           `json:"seed,omitempty"`
	ParallelToolCalls *bool          `json:"parallel_tool_calls,omitempty"`
	ProviderOptions   map[string]any `json:"-"`
	Reasoning         *Reasoning     `json:"reasoning,omitempty"`
}

// GetProviderOptions returns the provider-specific options. It exists so cache
// and idempotency key generators can fold ProviderOptions into the key even
// though the field carries json:"-" and never appears in the marshaled request.
func (b BaseRequest) GetProviderOptions() map[string]any {
	return b.ProviderOptions
}

// Reasoning describes provider-neutral reasoning controls for models that
// expose thinking, effort, or token-budget controls.
type Reasoning struct {
	Effort          ReasoningEffort `json:"effort,omitempty"`
	MaxTokens       int             `json:"max_tokens,omitempty"`
	Enabled         *bool           `json:"enabled,omitempty"`
	IncludeThoughts *bool           `json:"include_thoughts,omitempty"`
}

// ReasoningEffort is a provider-neutral effort hint.
type ReasoningEffort string

const (
	ReasoningEffortNone   ReasoningEffort = "none"
	ReasoningEffortLow    ReasoningEffort = "low"
	ReasoningEffortMedium ReasoningEffort = "medium"
	ReasoningEffortHigh   ReasoningEffort = "high"
)

// TextRequest represents a text generation request
type TextRequest struct {
	BaseRequest
	Messages       []Message   `json:"messages"`
	SystemPrompt   string      `json:"-"`
	Tools          []Tool      `json:"tools,omitempty"`
	ToolChoice     *ToolChoice `json:"tool_choice,omitempty"`
	ResponseFormat any         `json:"response_format,omitempty"`
}

// StructuredRequest represents a structured output request
type StructuredRequest struct {
	BaseRequest
	Messages     []Message      `json:"messages"`
	SystemPrompt string         `json:"-"`
	Schema       Schema         `json:"schema"`
	SchemaName   string         `json:"schema_name,omitempty"`
	Mode         StructuredMode `json:"mode,omitempty"`
	Tools        []Tool         `json:"tools,omitempty"`
	ToolChoice   *ToolChoice    `json:"tool_choice,omitempty"`
}

// StructuredMode defines how structured output is generated
type StructuredMode string

const (
	StructuredModeJSON   StructuredMode = "json"
	StructuredModeTools  StructuredMode = "tools"
	StructuredModeStrict StructuredMode = "strict"
)

// EmbeddingsRequest represents an embeddings request
type EmbeddingsRequest struct {
	Model           string                  `json:"model"`
	Input           []string                `json:"input"`
	Dimensions      *int                    `json:"dimensions,omitempty"`
	EncodingFormat  EmbeddingEncodingFormat `json:"encoding_format,omitempty"`
	ProviderOptions map[string]any          `json:"-"`
}

func (r EmbeddingsRequest) GetProviderOptions() map[string]any { return r.ProviderOptions }

// EmbeddingEncodingFormat controls how embedding vectors are represented in
// the normalized response.
type EmbeddingEncodingFormat string

const (
	EmbeddingEncodingFloat  EmbeddingEncodingFormat = "float"
	EmbeddingEncodingBase64 EmbeddingEncodingFormat = "base64"
)

// RerankRequest reranks documents by relevance to a query.
type RerankRequest struct {
	Model           string         `json:"model"`
	Query           string         `json:"query"`
	Documents       []string       `json:"documents"`
	TopN            *int           `json:"top_n,omitempty"`
	ProviderOptions map[string]any `json:"-"`
}

func (r RerankRequest) GetProviderOptions() map[string]any { return r.ProviderOptions }

// ImagesRequest represents an image generation request
type ImagesRequest struct {
	Model           string         `json:"model"`
	Prompt          string         `json:"prompt"`
	Size            string         `json:"size,omitempty"`
	Quality         string         `json:"quality,omitempty"`
	Style           string         `json:"style,omitempty"`
	N               int            `json:"n,omitempty"`
	ResponseFormat  string         `json:"response_format,omitempty"`
	ReferenceImages []ImageMedia   `json:"reference_images,omitempty"`
	ProviderOptions map[string]any `json:"-"`
}

func (r ImagesRequest) GetProviderOptions() map[string]any { return r.ProviderOptions }

// SpeechToTextRequest represents a speech-to-text request
type SpeechToTextRequest struct {
	Model       string   `json:"model"`
	Audio       []byte   `json:"-"`
	AudioFormat string   `json:"audio_format"`
	Language    string   `json:"language,omitempty"`
	Prompt      string   `json:"prompt,omitempty"`
	Temperature *float32 `json:"temperature,omitempty"`
}

// AudioRequestType represents the type of audio request
type AudioRequestType string

const (
	AudioRequestTypeTTS AudioRequestType = "tts"
	AudioRequestTypeSTT AudioRequestType = "stt"
)

// TextToSpeechRequest represents a text-to-speech request
type TextToSpeechRequest struct {
	Model           string         `json:"model"`
	Input           string         `json:"input"`
	Voice           string         `json:"voice,omitempty"`
	Speed           float32        `json:"speed,omitempty"`
	ResponseFormat  string         `json:"response_format,omitempty"`
	ProviderOptions map[string]any `json:"-"`
}

func (r TextToSpeechRequest) GetProviderOptions() map[string]any { return r.ProviderOptions }

// ImageRequest represents an image generation request (alias for ImagesRequest)
type ImageRequest = ImagesRequest

// AudioRequest represents a unified audio request
type AudioRequest struct {
	Type            AudioRequestType `json:"type"`
	Model           string           `json:"model"`
	Input           any              `json:"input,omitempty"`        // string for TTS, []byte for STT
	Voice           string           `json:"voice,omitempty"`        // TTS only
	Speed           float32          `json:"speed,omitempty"`        // TTS only
	Language        string           `json:"language,omitempty"`     // STT only
	AudioFormat     string           `json:"audio_format,omitempty"` // STT only
	Prompt          string           `json:"prompt,omitempty"`       // STT only
	Temperature     *float32         `json:"temperature,omitempty"`
	ResponseFormat  string           `json:"response_format,omitempty"`
	ProviderOptions map[string]any   `json:"-"`
}

func (r AudioRequest) GetProviderOptions() map[string]any { return r.ProviderOptions }
