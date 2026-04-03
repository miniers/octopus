package relay

import (
	"encoding/json"
	"net/url"
	"strings"

	"github.com/bestruirui/octopus/internal/op"
	transformerModel "github.com/bestruirui/octopus/internal/transformer/model"
)

const (
	bedrockContext1MBeta       = "context-1m-2025-08-07"
	bedrockInterleavedThinking = "interleaved-thinking-2025-05-14"
	optimizerActionThinking    = "thinking"
	optimizerActionCache       = "cache_injection"
)

type rectifierRetryState struct {
	thinkingSignatureRetried bool
	thinkingBudgetRetried    bool
}

func cloneInternalRequest(req *transformerModel.InternalLLMRequest) (*transformerModel.InternalLLMRequest, error) {
	if req == nil {
		return nil, nil
	}
	data, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}
	var cloned transformerModel.InternalLLMRequest
	if err := json.Unmarshal(data, &cloned); err != nil {
		return nil, err
	}

	cloned.RawRequest = append([]byte(nil), req.RawRequest...)
	if req.Query != nil {
		cloned.Query = cloneURLValues(req.Query)
	}
	cloned.RawAPIFormat = req.RawAPIFormat
	cloned.TransformOptions = req.TransformOptions
	cloned.AdaptiveThinking = req.AdaptiveThinking
	cloned.ReasoningBudget = cloneInt64Ptr(req.ReasoningBudget)
	cloned.AnthropicBeta = append([]string(nil), req.AnthropicBeta...)
	if req.Include != nil {
		cloned.Include = append([]string(nil), req.Include...)
	}
	if req.TransformerMetadata != nil {
		cloned.TransformerMetadata = make(map[string]string, len(req.TransformerMetadata))
		for k, v := range req.TransformerMetadata {
			cloned.TransformerMetadata[k] = v
		}
	}
	if req.Metadata != nil {
		cloned.Metadata = make(map[string]string, len(req.Metadata))
		for k, v := range req.Metadata {
			cloned.Metadata[k] = v
		}
	}
	if req.EmbeddingInput != nil {
		embeddingInput := *req.EmbeddingInput
		if req.EmbeddingInput.Single != nil {
			single := *req.EmbeddingInput.Single
			embeddingInput.Single = &single
		}
		if req.EmbeddingInput.Multiple != nil {
			embeddingInput.Multiple = append([]string(nil), req.EmbeddingInput.Multiple...)
		}
		cloned.EmbeddingInput = &embeddingInput
	}
	for i := range req.Messages {
		copyMessageHelperFields(&cloned.Messages[i], &req.Messages[i])
	}
	for i := range req.Tools {
		cloned.Tools[i].CacheControl = cloneCacheControl(req.Tools[i].CacheControl)
	}
	return &cloned, nil
}

func copyMessageHelperFields(dst, src *transformerModel.Message) {
	if dst == nil || src == nil {
		return
	}
	if src.Content.Content != nil {
		content := *src.Content.Content
		dst.Content.Content = &content
	} else {
		dst.Content.Content = nil
	}
	if src.Content.MultipleContent != nil {
		dst.Content.MultipleContent = append([]transformerModel.MessageContentPart(nil), src.Content.MultipleContent...)
	}
	if src.ToolCalls != nil {
		dst.ToolCalls = append([]transformerModel.ToolCall(nil), src.ToolCalls...)
	}
	if src.MessageIndex != nil {
		messageIndex := *src.MessageIndex
		dst.MessageIndex = &messageIndex
	}
	if src.ToolCallName != nil {
		toolCallName := *src.ToolCallName
		dst.ToolCallName = &toolCallName
	}
	if src.ToolCallIsError != nil {
		toolCallIsError := *src.ToolCallIsError
		dst.ToolCallIsError = &toolCallIsError
	}
	dst.CacheControl = cloneCacheControl(src.CacheControl)
	for i := range src.Content.MultipleContent {
		dst.Content.MultipleContent[i].CacheControl = cloneCacheControl(src.Content.MultipleContent[i].CacheControl)
	}
	for i := range src.ToolCalls {
		dst.ToolCalls[i].CacheControl = cloneCacheControl(src.ToolCalls[i].CacheControl)
	}
}

func cloneCacheControl(src *transformerModel.CacheControl) *transformerModel.CacheControl {
	if src == nil {
		return nil
	}
	clone := *src
	return &clone
}

func cloneURLValues(v url.Values) url.Values {
	cp := make(url.Values, len(v))
	for k, vals := range v {
		cp[k] = append([]string(nil), vals...)
	}
	return cp
}

func cloneInt64Ptr(v *int64) *int64 {
	if v == nil {
		return nil
	}
	vv := *v
	return &vv
}

func int64Ptr(v int64) *int64 {
	return &v
}

func appendAnthropicBeta(req *transformerModel.InternalLLMRequest, beta string) {
	if req == nil || beta == "" {
		return
	}
	for _, existing := range req.AnthropicBeta {
		if existing == beta {
			return
		}
	}
	req.AnthropicBeta = append(req.AnthropicBeta, beta)
}

func shouldRectifyThinkingSignature(msg string) bool {
	lower := strings.ToLower(msg)
	if lower == "" {
		return false
	}
	if strings.Contains(lower, "invalid") && strings.Contains(lower, "signature") && strings.Contains(lower, "thinking") && strings.Contains(lower, "block") {
		return true
	}
	if strings.Contains(lower, "must start with a thinking block") {
		return true
	}
	if strings.Contains(lower, "expected") && (strings.Contains(lower, "thinking") || strings.Contains(lower, "redacted_thinking")) && strings.Contains(lower, "found") && strings.Contains(lower, "tool_use") {
		return true
	}
	if strings.Contains(lower, "signature") && strings.Contains(lower, "field required") {
		return true
	}
	if strings.Contains(lower, "signature") && strings.Contains(lower, "extra inputs are not permitted") {
		return true
	}
	if (strings.Contains(lower, "thinking") || strings.Contains(lower, "redacted_thinking")) && strings.Contains(lower, "cannot be modified") {
		return true
	}
	return false
}

func shouldRectifyThinkingBudget(msg string) bool {
	lower := strings.ToLower(msg)
	if lower == "" {
		return false
	}
	hasBudgetRef := strings.Contains(lower, "budget_tokens") || strings.Contains(lower, "budget tokens")
	hasThinkingRef := strings.Contains(lower, "thinking")
	has1024Constraint := strings.Contains(lower, "greater than or equal to 1024") || strings.Contains(lower, ">= 1024") || (strings.Contains(lower, "1024") && strings.Contains(lower, "input should be"))
	return hasBudgetRef && hasThinkingRef && has1024Constraint
}

func rectifyThinkingSignature(req *transformerModel.InternalLLMRequest) bool {
	if req == nil {
		return false
	}
	applied := false
	for i := range req.Messages {
		msg := &req.Messages[i]
		if msg.Role != "assistant" {
			continue
		}
		if msg.ReasoningContent != nil {
			msg.ReasoningContent = nil
			applied = true
		}
		if msg.Reasoning != nil {
			msg.Reasoning = nil
			applied = true
		}
		if msg.ReasoningSignature != nil {
			msg.ReasoningSignature = nil
			applied = true
		}
	}
	if len(req.Messages) == 0 {
		return applied
	}
	for i := len(req.Messages) - 1; i >= 0; i-- {
		msg := req.Messages[i]
		if msg.Role != "assistant" || len(msg.ToolCalls) == 0 {
			continue
		}
		req.ReasoningEffort = ""
		req.ReasoningBudget = nil
		req.AdaptiveThinking = false
		return true
	}
	return applied
}

func rectifyThinkingBudget(req *transformerModel.InternalLLMRequest) bool {
	if req == nil || req.AdaptiveThinking {
		return false
	}
	applied := false
	if req.ReasoningEffort != "high" {
		req.ReasoningEffort = "high"
		applied = true
	}
	const targetBudget int64 = 32000
	if req.ReasoningBudget == nil || *req.ReasoningBudget != targetBudget {
		req.ReasoningBudget = int64Ptr(targetBudget)
		applied = true
	}
	const minMaxTokens int64 = 64000
	if req.MaxTokens == nil {
		req.MaxTokens = int64Ptr(minMaxTokens)
		applied = true
	} else if *req.MaxTokens < minMaxTokens {
		req.MaxTokens = int64Ptr(minMaxTokens)
		applied = true
	}
	if req.MaxCompletionTokens != nil && *req.MaxCompletionTokens < minMaxTokens {
		req.MaxCompletionTokens = int64Ptr(minMaxTokens)
		applied = true
	}
	return applied
}

func applyThinkingOptimizer(req *transformerModel.InternalLLMRequest) bool {
	if req == nil {
		return false
	}
	modelName := strings.ToLower(req.Model)
	if modelName == "" || strings.Contains(modelName, "haiku") {
		return false
	}
	if strings.Contains(modelName, "opus-4-6") || strings.Contains(modelName, "sonnet-4-6") {
		changed := !req.AdaptiveThinking || req.ReasoningEffort != "max"
		req.AdaptiveThinking = true
		req.ReasoningEffort = "max"
		req.ReasoningBudget = nil
		appendAnthropicBeta(req, bedrockContext1MBeta)
		return changed || len(req.AnthropicBeta) > 0
	}
	var maxTokens int64 = 16384
	if req.MaxTokens != nil && *req.MaxTokens > 0 {
		maxTokens = *req.MaxTokens
	} else if req.MaxCompletionTokens != nil && *req.MaxCompletionTokens > 0 {
		maxTokens = *req.MaxCompletionTokens
	}
	budget := maxTokens - 1
	if budget < 1024 {
		budget = 1024
	}
	changed := req.ReasoningEffort != "high" || req.AdaptiveThinking
	req.AdaptiveThinking = false
	req.ReasoningEffort = "high"
	if req.ReasoningBudget == nil || *req.ReasoningBudget < budget {
		req.ReasoningBudget = int64Ptr(budget)
		changed = true
	}
	appendAnthropicBeta(req, bedrockInterleavedThinking)
	return changed || len(req.AnthropicBeta) > 0
}

func applyCacheInjection(req *transformerModel.InternalLLMRequest, ttl string) bool {
	if req == nil {
		return false
	}
	if ttl != "5m" && ttl != "1h" {
		ttl = "1h"
	}
	injected := 0
	upgrade := func(cc **transformerModel.CacheControl) bool {
		if *cc == nil {
			*cc = &transformerModel.CacheControl{Type: "ephemeral", TTL: ttl}
			return true
		}
		changed := (*cc).Type != "ephemeral" || (*cc).TTL != ttl
		(*cc).Type = "ephemeral"
		(*cc).TTL = ttl
		return changed
	}
	countExisting := 0
	for i := range req.Tools {
		if req.Tools[i].CacheControl != nil {
			countExisting++
			upgrade(&req.Tools[i].CacheControl)
		}
	}
	for i := range req.Messages {
		msg := &req.Messages[i]
		if msg.CacheControl != nil {
			countExisting++
			upgrade(&msg.CacheControl)
		}
		for j := range msg.Content.MultipleContent {
			if msg.Content.MultipleContent[j].CacheControl != nil {
				countExisting++
				upgrade(&msg.Content.MultipleContent[j].CacheControl)
			}
		}
		for j := range msg.ToolCalls {
			if msg.ToolCalls[j].CacheControl != nil {
				countExisting++
				upgrade(&msg.ToolCalls[j].CacheControl)
			}
		}
	}
	budget := 4 - countExisting
	if budget <= 0 {
		return false
	}
	if len(req.Tools) > 0 && budget > 0 {
		if upgrade(&req.Tools[len(req.Tools)-1].CacheControl) {
			injected++
			budget--
		}
	}
	if budget > 0 {
		for i := len(req.Messages) - 1; i >= 0 && budget > 0; i-- {
			msg := &req.Messages[i]
			if msg.Role == "system" {
				if upgrade(&msg.CacheControl) {
					injected++
					budget--
				}
				break
			}
		}
	}
	if budget > 0 {
		for i := len(req.Messages) - 1; i >= 0 && budget > 0; i-- {
			msg := &req.Messages[i]
			if msg.Role != "assistant" {
				continue
			}
			for j := len(msg.Content.MultipleContent) - 1; j >= 0; j-- {
				part := &msg.Content.MultipleContent[j]
				if part.Type == "thinking" {
					continue
				}
				if upgrade(&part.CacheControl) {
					injected++
					budget--
				}
				return injected > 0
			}
			if msg.Content.Content != nil {
				if upgrade(&msg.CacheControl) {
					injected++
				}
				return injected > 0
			}
		}
	}
	return injected > 0
}

func applyBedrockOptimizers(req *transformerModel.InternalLLMRequest, cfg op.OptimizerConfig) []string {
	if req == nil || !cfg.Enabled {
		return nil
	}
	actions := make([]string, 0, 2)
	if cfg.Thinking && applyThinkingOptimizer(req) {
		actions = append(actions, optimizerActionThinking)
	}
	if cfg.CacheInjection && applyCacheInjection(req, cfg.CacheTTL) {
		actions = append(actions, optimizerActionCache)
	}
	return actions
}
