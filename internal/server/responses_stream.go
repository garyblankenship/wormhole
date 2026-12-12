package server

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/garyblankenship/wormhole/v4/types"
)

type responsesLiveTool struct {
	index     int
	item      responsesOutputItem
	arguments strings.Builder
	input     customInputDecoder
}

func (p *proxy) streamResponses(w http.ResponseWriter, r *http.Request, execution responsesExecution) {
	p.streamResponsesWithLimits(w, r, execution, responsesStreamLimits{bytes: maxResponsesRetainedBytes, items: maxResponsesOutputItems})
}

func (p *proxy) streamResponsesWithLimits(w http.ResponseWriter, r *http.Request, execution responsesExecution, limits responsesStreamLimits) {
	model := execution.model
	if _, ok := w.(http.Flusher); !ok {
		writeError(w, http.StatusInternalServerError, "streaming_unsupported", "Streaming not supported", "api_error")
		return
	}
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	if ctx.Err() != nil {
		return
	}
	stream, err := execution.builder.Stream(ctx)
	if err != nil {
		p.logger.Error("responses stream creation failed", "error", types.SafeErrorValue(err), "model", types.SafeLogString(model))
		writeUpstreamError(w, err)
		return
	}
	if ctx.Err() != nil {
		return
	}
	flusher := newStreamResponseWriter(w, cancel)
	defer flusher.clearDeadline()
	w = flusher
	responseID := fmt.Sprintf("resp_wh-%d", time.Now().UnixNano())
	messageID := fmt.Sprintf("msg_wh-%d", time.Now().UnixNano())
	createdAt := time.Now().Unix()
	outputIndex := 0
	messageIndex := -1
	textIndex, refusalIndex := -1, -1
	nextContentIndex := 0
	var text, refusal strings.Builder
	budget := responsesStreamBudget{limits: limits}
	toolDeltas := newStreamToolState()
	tools := map[int]*responsesLiveTool{}
	toolOrder := []int{}
	var usage *types.Usage
	var finishReason types.FinishReason
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.WriteHeader(http.StatusOK)
	sse := responsesSSEWriter{w: w, cancel: cancel, ctx: ctx}
	sse.write(responsesEvent{Type: "response.created", Response: &responsesEnvelope{ID: responseID, Object: "response", CreatedAt: createdAt, Status: "in_progress", Model: model, Output: []responsesOutputItem{}, Error: nil, IncompleteDetails: nil}})
	if sse.err != nil {
		return
	}
	flusher.Flush()
	failLimit := func() {
		writeResponsesLimitFailure(&sse, responseID, model, createdAt)
		if sse.err == nil {
			flusher.Flush()
		}
		cancel()
	}
	openMessage := func() bool {
		if messageIndex >= 0 {
			return true
		}
		if outputIndex >= limits.items {
			return false
		}
		messageIndex = outputIndex
		outputIndex++
		item := responsesOutputItem{ID: messageID, Type: "message", Status: "in_progress", Role: "assistant", Content: []responsesOutputText{}}
		sse.write(responsesEvent{Type: "response.output_item.added", OutputIndex: &messageIndex, Item: &item})
		return true
	}
	for chunk, open := receiveStreamChunk(ctx, stream); open; chunk, open = receiveStreamChunk(ctx, stream) {
		if ctx.Err() != nil || sse.err != nil {
			return
		}
		if chunk.Error != nil {
			writeResponsesFailure(&sse, responseID, model, createdAt, chunk.Error)
			if sse.err == nil {
				flusher.Flush()
			}
			return
		}
		if content := chunk.Content(); content != "" {
			if budget.reserve(len(content)) != nil || !openMessage() {
				failLimit()
				return
			}
			if textIndex < 0 {
				textIndex = nextContentIndex
				nextContentIndex++
				part := responsesOutputText{Type: "output_text", Text: "", Annotations: []any{}}
				sse.write(responsesEvent{Type: "response.content_part.added", OutputIndex: &messageIndex, ContentIndex: &textIndex, ItemID: messageID, Part: &part})
			}
			text.WriteString(content)
			sse.write(responsesEvent{Type: "response.output_text.delta", OutputIndex: &messageIndex, ContentIndex: &textIndex, ItemID: messageID, Delta: content})
		}
		if chunk.Refusal != "" {
			if budget.reserve(len(chunk.Refusal)) != nil || !openMessage() {
				failLimit()
				return
			}
			if refusalIndex < 0 {
				refusalIndex = nextContentIndex
				nextContentIndex++
				part := responsesOutputText{Type: "refusal", Refusal: ""}
				sse.write(responsesEvent{Type: "response.content_part.added", OutputIndex: &messageIndex, ContentIndex: &refusalIndex, ItemID: messageID, Part: &part})
			}
			refusal.WriteString(chunk.Refusal)
			sse.write(responsesEvent{Type: "response.refusal.delta", OutputIndex: &messageIndex, ContentIndex: &refusalIndex, ItemID: messageID, Delta: chunk.Refusal})
		}
		liveDeltas := chunk.Delta != nil && len(chunk.Delta.ToolCalls) > 0
		fragments := chunkToolFragments(chunk)
		if toolDeltas.live && !liveDeltas {
			fragments = nil // Terminal tool aggregates were already streamed.
		}
		for _, fragment := range fragments {
			deltas, err := budget.toolDelta(ctx, toolDeltas, fragment, liveDeltas)
			if err != nil {
				if ctx.Err() == nil {
					failLimit()
				}
				return
			}
			for _, delta := range deltas {
				live := tools[*delta.Index]
				if live == nil {
					if outputIndex >= limits.items {
						failLimit()
						return
					}
					item := completedToolOutput(types.ToolCall{ID: delta.ID, Name: delta.Function.Name}, outputIndex, execution.customTools[delta.Function.Name])
					item.Status = "in_progress"
					item.Arguments = ""
					item.Input = ""
					live = &responsesLiveTool{index: outputIndex, item: item}
					tools[*delta.Index] = live
					toolOrder = append(toolOrder, *delta.Index)
					outputIndex++
					sse.write(responsesEvent{Type: "response.output_item.added", OutputIndex: &live.index, Item: &live.item})
				}
				live.arguments.WriteString(delta.Function.Arguments)
				if live.item.Type == "custom_tool_call" {
					if inputDelta := live.input.append(delta.Function.Arguments); inputDelta != "" {
						sse.write(responsesEvent{Type: "response.custom_tool_call_input.delta", OutputIndex: &live.index, ItemID: live.item.ID, Delta: inputDelta})
					}
				} else if delta.Function.Arguments != "" {
					sse.write(responsesEvent{Type: "response.function_call_arguments.delta", OutputIndex: &live.index, ItemID: live.item.ID, Delta: delta.Function.Arguments})
				}
			}
			if ctx.Err() != nil || sse.err != nil {
				return
			}
		}
		if chunk.Usage != nil {
			usage = chunk.Usage
		}
		if chunk.FinishReason != nil {
			finishReason = *chunk.FinishReason
		}
		if sse.err != nil {
			return
		}
		flusher.Flush()
	}
	if ctx.Err() != nil || sse.err != nil {
		return
	}
	status, incompleteDetails := responsesStatus(finishReason)
	outputs := make([]responsesOutputItem, outputIndex)
	if messageIndex >= 0 {
		item := responsesOutputItem{ID: messageID, Type: "message", Status: status, Role: "assistant", Content: make([]responsesOutputText, nextContentIndex)}
		if textIndex >= 0 {
			part := responsesOutputText{Type: "output_text", Text: text.String(), Annotations: []any{}}
			item.Content[textIndex] = part
			sse.write(responsesEvent{Type: "response.output_text.done", OutputIndex: &messageIndex, ContentIndex: &textIndex, ItemID: messageID, Text: text.String()})
			sse.write(responsesEvent{Type: "response.content_part.done", OutputIndex: &messageIndex, ContentIndex: &textIndex, ItemID: messageID, Part: &part})
		}
		if refusalIndex >= 0 {
			part := responsesOutputText{Type: "refusal", Refusal: refusal.String()}
			item.Content[refusalIndex] = part
			sse.write(responsesEvent{Type: "response.refusal.done", OutputIndex: &messageIndex, ContentIndex: &refusalIndex, ItemID: messageID, Refusal: refusal.String()})
			sse.write(responsesEvent{Type: "response.content_part.done", OutputIndex: &messageIndex, ContentIndex: &refusalIndex, ItemID: messageID, Part: &part})
		}
		outputs[messageIndex] = item
		sse.write(responsesEvent{Type: "response.output_item.done", OutputIndex: &messageIndex, Item: &item})
	}
	for _, key := range toolOrder {
		if ctx.Err() != nil || sse.err != nil {
			return
		}
		live := tools[key]
		live.item.Status = status
		if live.item.Type == "custom_tool_call" {
			input := live.input.final(live.arguments.String())
			emitted := live.input.decoded.String()
			if strings.HasPrefix(input, emitted) && len(input) > len(emitted) {
				sse.write(responsesEvent{Type: "response.custom_tool_call_input.delta", OutputIndex: &live.index, ItemID: live.item.ID, Delta: input[len(emitted):]})
			}
			live.item.Input = input
			sse.write(responsesEvent{Type: "response.custom_tool_call_input.done", OutputIndex: &live.index, ItemID: live.item.ID, Input: live.item.Input})
		} else {
			live.item.Arguments = live.arguments.String()
			sse.write(responsesEvent{Type: "response.function_call_arguments.done", OutputIndex: &live.index, ItemID: live.item.ID, Arguments: live.item.Arguments})
		}
		outputs[live.index] = live.item
		sse.write(responsesEvent{Type: "response.output_item.done", OutputIndex: &live.index, Item: &live.item})
	}
	if ctx.Err() != nil || sse.err != nil {
		return
	}
	completed := responsesEnvelope{ID: responseID, Object: "response", CreatedAt: createdAt, Status: status, Model: model, Output: outputs, Usage: toResponsesUsage(usage), Error: nil, IncompleteDetails: incompleteDetails}
	eventType := "response.completed"
	if status == "incomplete" {
		eventType = "response.incomplete"
	}
	sse.write(responsesEvent{Type: eventType, Response: &completed})
	if sse.err == nil {
		flusher.Flush()
	}
}
