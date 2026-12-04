package wormhole

import "github.com/garyblankenship/wormhole/v4/types"

// ToolRunError exposes reported usage on a failed tool run through errors.As.
type ToolRunError = types.ToolRunError

type toolRunUsage struct{ types.OperationUsage }

func (u *toolRunUsage) record(response *types.TextResponse, err error) {
	u.Calls++
	var reported *types.Usage
	if response != nil {
		reported = response.Usage
	}
	if reported == nil && err != nil {
		if incomplete, ok := types.AsIncompleteGenerationError(err); ok {
			reported = incomplete.Usage
		}
	}
	if reported != nil {
		u.CallsWithUsage++
		u.Reported = mergeUsage(u.Reported, reported)
	}
}

func (u *toolRunUsage) finish(response *types.TextResponse, err error) (*types.TextResponse, error) {
	if u.Calls == 0 {
		return response, err
	}
	if err != nil {
		return nil, &ToolRunError{OperationUsage: &u.OperationUsage, Err: err}
	}
	// A middleware or custom provider may retain its final response.
	result := *response
	result.OperationUsage = &u.OperationUsage
	return &result, nil
}

// Idempotent callers receive their own counts while retaining the original cause.
func cloneToolRunError(err error) error {
	if run, ok := err.(*ToolRunError); ok {
		return &ToolRunError{OperationUsage: run.OperationUsage.Clone(), Err: run.Err}
	}
	return err
}

// mergeUsage sums independent calls. The accumulator owns its nested counters.
func mergeUsage(current, next *types.Usage) *types.Usage {
	if next == nil {
		return current
	}
	if current == nil {
		return types.CloneUsage(next)
	}
	current.PromptTokens += next.PromptTokens
	current.CompletionTokens += next.CompletionTokens
	current.TotalTokens += next.TotalTokens
	current.CacheReadTokens += next.CacheReadTokens
	current.CacheWriteTokens += next.CacheWriteTokens
	current.ReasoningTokens += next.ReasoningTokens
	if next.CacheWriteTokensByTTL != nil {
		if current.CacheWriteTokensByTTL == nil {
			current.CacheWriteTokensByTTL = make(map[string]int)
		}
		for ttl, tokens := range next.CacheWriteTokensByTTL {
			current.CacheWriteTokensByTTL[ttl] += tokens
		}
	}
	return current
}
