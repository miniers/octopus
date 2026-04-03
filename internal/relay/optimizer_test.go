package relay

import (
	"testing"

	transformerModel "github.com/bestruirui/octopus/internal/transformer/model"
)

func strPtr(s string) *string { return &s }

func TestRectifyThinkingSignatureClearsReasoning(t *testing.T) {
	req := &transformerModel.InternalLLMRequest{
		Messages: []transformerModel.Message{{
			Role:               "assistant",
			ReasoningContent:   strPtr("chain"),
			ReasoningSignature: strPtr("sig"),
		}},
		ReasoningEffort: "high",
	}
	if !rectifyThinkingSignature(req) {
		t.Fatalf("expected rectifier to apply")
	}
	if req.Messages[0].ReasoningContent != nil || req.Messages[0].ReasoningSignature != nil {
		t.Fatalf("expected reasoning fields cleared")
	}
}

func TestRectifyThinkingBudgetRaisesBudgetAndMaxTokens(t *testing.T) {
	maxTokens := int64(1024)
	req := &transformerModel.InternalLLMRequest{MaxTokens: &maxTokens}
	if !rectifyThinkingBudget(req) {
		t.Fatalf("expected budget rectifier to apply")
	}
	if req.ReasoningBudget == nil || *req.ReasoningBudget != 32000 {
		t.Fatalf("unexpected budget: %#v", req.ReasoningBudget)
	}
	if req.MaxTokens == nil || *req.MaxTokens != 64000 {
		t.Fatalf("unexpected max_tokens: %#v", req.MaxTokens)
	}
}

func TestApplyThinkingOptimizerAdaptivePath(t *testing.T) {
	req := &transformerModel.InternalLLMRequest{Model: "anthropic.claude-sonnet-4-6-20250514-v1:0"}
	if !applyThinkingOptimizer(req) {
		t.Fatalf("expected optimizer to apply")
	}
	if !req.AdaptiveThinking || req.ReasoningEffort != "max" {
		t.Fatalf("expected adaptive max effort, got adaptive=%v effort=%q", req.AdaptiveThinking, req.ReasoningEffort)
	}
}

func TestApplyCacheInjectionAddsEphemeralControl(t *testing.T) {
	text := "hello"
	req := &transformerModel.InternalLLMRequest{
		Tools: []transformerModel.Tool{{Type: "function", Function: transformerModel.Function{Name: "tool"}}},
		Messages: []transformerModel.Message{
			{Role: "system", Content: transformerModel.MessageContent{Content: &text}},
			{Role: "assistant", Content: transformerModel.MessageContent{MultipleContent: []transformerModel.MessageContentPart{{Type: "text", Text: &text}}}},
		},
	}
	if !applyCacheInjection(req, "1h") {
		t.Fatalf("expected cache injection to apply")
	}
	if req.Tools[len(req.Tools)-1].CacheControl == nil {
		t.Fatalf("expected tool cache control")
	}
}

func TestCloneInternalRequestPreservesHelperFields(t *testing.T) {
	messageIndex := 7
	toolCallName := "lookup"
	toolCallIsError := true
	text := "hello"
	req := &transformerModel.InternalLLMRequest{
		Messages: []transformerModel.Message{{
			Role:            "tool",
			MessageIndex:    &messageIndex,
			ToolCallName:    &toolCallName,
			ToolCallIsError: &toolCallIsError,
			CacheControl:    &transformerModel.CacheControl{Type: "ephemeral", TTL: "1h"},
			Content: transformerModel.MessageContent{MultipleContent: []transformerModel.MessageContentPart{{
				Type:         "text",
				Text:         &text,
				CacheControl: &transformerModel.CacheControl{Type: "ephemeral", TTL: "5m"},
			}}},
			ToolCalls: []transformerModel.ToolCall{{
				ID:           "call_1",
				Type:         "function",
				CacheControl: &transformerModel.CacheControl{Type: "ephemeral", TTL: "1h"},
			}},
		}},
		Tools: []transformerModel.Tool{{
			Type:         "function",
			Function:     transformerModel.Function{Name: "lookup"},
			CacheControl: &transformerModel.CacheControl{Type: "ephemeral", TTL: "1h"},
		}},
	}

	cloned, err := cloneInternalRequest(req)
	if err != nil {
		t.Fatalf("unexpected clone error: %v", err)
	}
	if cloned == nil {
		t.Fatalf("expected cloned request")
	}
	if cloned.Messages[0].MessageIndex == nil || *cloned.Messages[0].MessageIndex != messageIndex {
		t.Fatalf("message index was not preserved: %#v", cloned.Messages[0].MessageIndex)
	}
	if cloned.Messages[0].ToolCallName == nil || *cloned.Messages[0].ToolCallName != toolCallName {
		t.Fatalf("tool call name was not preserved: %#v", cloned.Messages[0].ToolCallName)
	}
	if cloned.Messages[0].ToolCallIsError == nil || *cloned.Messages[0].ToolCallIsError != toolCallIsError {
		t.Fatalf("tool call error flag was not preserved: %#v", cloned.Messages[0].ToolCallIsError)
	}
	if cloned.Messages[0].CacheControl == nil || cloned.Messages[0].CacheControl.TTL != "1h" {
		t.Fatalf("message cache control was not preserved: %#v", cloned.Messages[0].CacheControl)
	}
	if cloned.Messages[0].Content.MultipleContent[0].CacheControl == nil || cloned.Messages[0].Content.MultipleContent[0].CacheControl.TTL != "5m" {
		t.Fatalf("content-part cache control was not preserved: %#v", cloned.Messages[0].Content.MultipleContent[0].CacheControl)
	}
	if cloned.Messages[0].ToolCalls[0].CacheControl == nil || cloned.Messages[0].ToolCalls[0].CacheControl.TTL != "1h" {
		t.Fatalf("tool-call cache control was not preserved: %#v", cloned.Messages[0].ToolCalls[0].CacheControl)
	}
	if cloned.Tools[0].CacheControl == nil || cloned.Tools[0].CacheControl.TTL != "1h" {
		t.Fatalf("tool cache control was not preserved: %#v", cloned.Tools[0].CacheControl)
	}

	cloned.Messages[0].CacheControl.TTL = "changed"
	if req.Messages[0].CacheControl.TTL != "1h" {
		t.Fatalf("expected clone cache control mutation to not affect source")
	}
}

func TestShouldRectifyThinkingSignatureIgnoresGenericInvalidRequest(t *testing.T) {
	if shouldRectifyThinkingSignature("invalid request") {
		t.Fatalf("generic invalid request must not trigger signature rectifier")
	}
}
