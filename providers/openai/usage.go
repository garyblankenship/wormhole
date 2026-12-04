package openai

func readTokenCount(raw map[string]any, key string, destination *int, reported *bool) {
	if value, ok := raw[key].(float64); ok {
		*destination = int(value)
		*reported = true
	}
}

func responsesUsageReported(raw map[string]any) bool {
	reported := false
	var count int
	for _, name := range []string{"input_tokens", "output_tokens", "total_tokens"} {
		readTokenCount(raw, name, &count, &reported)
	}
	if details, ok := raw["input_tokens_details"].(map[string]any); ok {
		readTokenCount(details, "cached_tokens", &count, &reported)
	}
	if details, ok := raw["output_tokens_details"].(map[string]any); ok {
		readTokenCount(details, "reasoning_tokens", &count, &reported)
	}
	return reported
}
