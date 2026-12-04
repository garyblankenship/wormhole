package ollama

import "encoding/json"

// Ollama reports token counters at the top level. Track their presence so an
// explicitly reported zero remains distinguishable from missing usage.
func (r *chatResponse) UnmarshalJSON(data []byte) error {
	type wireResponse chatResponse
	var response wireResponse
	if err := json.Unmarshal(data, &response); err != nil {
		return err
	}
	present, err := hasTokenCounts(data)
	if err != nil {
		return err
	}
	*r = chatResponse(response)
	r.hasUsage = present
	return nil
}

func (r *streamResponse) UnmarshalJSON(data []byte) error {
	type wireResponse streamResponse
	var response wireResponse
	if err := json.Unmarshal(data, &response); err != nil {
		return err
	}
	present, err := hasTokenCounts(data)
	if err != nil {
		return err
	}
	*r = streamResponse(response)
	r.hasUsage = present
	return nil
}

func hasTokenCounts(data []byte) (bool, error) {
	var counts struct {
		PromptEvalCount *int `json:"prompt_eval_count"`
		EvalCount       *int `json:"eval_count"`
	}
	if err := json.Unmarshal(data, &counts); err != nil {
		return false, err
	}
	return counts.PromptEvalCount != nil || counts.EvalCount != nil, nil
}
