package relay

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/bestruirui/octopus/internal/model"
	"github.com/bestruirui/octopus/internal/op"
	"github.com/bestruirui/octopus/internal/price"
	transformerModel "github.com/bestruirui/octopus/internal/transformer/model"
	"github.com/bestruirui/octopus/internal/utils/log"
	"github.com/bestruirui/octopus/internal/utils/snowflake"
)

// RelayMetrics 负责最终的日志收集与持久化
type RelayMetrics struct {
	ID           int64
	APIKeyID     int
	RequestModel string
	GroupID      int
	StartTime    time.Time

	// 首 Token 时间
	FirstTokenTime time.Time

	// 请求和响应内容
	InternalRequest  *transformerModel.InternalLLMRequest
	InternalResponse *transformerModel.InternalLLMResponse

	// 统计指标
	ActualModel string
	Stats       model.StatsMetrics

	// Bedrock optimizer 命中的动作
	OptimizerActions []string

	// 是否已创建活跃记录
	activeCreated bool
}

func NewRelayMetrics(apiKeyID int, requestModel string, groupID int, req *transformerModel.InternalLLMRequest) *RelayMetrics {
	return &RelayMetrics{
		ID:              snowflake.GenerateID(),
		APIKeyID:        apiKeyID,
		RequestModel:    requestModel,
		GroupID:         groupID,
		StartTime:       time.Now(),
		InternalRequest: req,
	}
}

// CreateActiveLog 创建活跃请求记录（请求开始时调用）
func (m *RelayMetrics) CreateActiveLog() {
	if m.activeCreated {
		return
	}

	relayLog := model.RelayLog{
		ID:               m.ID,
		Time:             m.StartTime.Unix(),
		APIKeyID:         m.APIKeyID,
		RequestModelName: m.RequestModel,
		Status:           model.RelayStatusPending,
		OptimizerActions: append([]string(nil), m.OptimizerActions...),
	}

	op.RelayLogActiveCreate(relayLog)
	m.activeCreated = true
}

func (m *RelayMetrics) SetOptimizerActions(actions []string) {
	if len(actions) == 0 {
		return
	}
	m.OptimizerActions = append([]string(nil), actions...)
	op.RelayLogActiveUpdate(m.ID, func(log *model.RelayLog) {
		log.OptimizerActions = append([]string(nil), actions...)
	})
}

func (m *RelayMetrics) SetRunning(channelName string, channelID int, actualModel string) {
	m.ActualModel = actualModel
	op.RelayLogActiveSetRunning(m.ID, channelName, channelID, actualModel)
}

func (m *RelayMetrics) UpdateActiveTokens(inputTokens, outputTokens int) {
	op.RelayLogActiveUpdateTokens(m.ID, inputTokens, outputTokens)
}

func (m *RelayMetrics) SetFirstTokenTime(t time.Time) {
	m.FirstTokenTime = t
	ftut := int(t.Sub(m.StartTime).Milliseconds())
	op.RelayLogActiveUpdateFtut(m.ID, ftut)
}

func (m *RelayMetrics) SetInternalResponse(resp *transformerModel.InternalLLMResponse, actualModel string, discount float64) {
	m.InternalResponse = resp
	m.ActualModel = actualModel

	if resp == nil || resp.Usage == nil {
		return
	}

	usage := resp.Usage
	m.Stats.InputToken = usage.PromptTokens
	m.Stats.OutputToken = usage.CompletionTokens

	modelPrice := price.GetLLMPrice(actualModel)
	if modelPrice == nil {
		return
	}
	if usage.PromptTokensDetails == nil {
		usage.PromptTokensDetails = &transformerModel.PromptTokensDetails{
			CachedTokens: 0,
		}
	}
	if usage.AnthropicUsage {
		m.Stats.InputCost = (float64(usage.PromptTokensDetails.CachedTokens)*modelPrice.CacheRead +
			float64(usage.PromptTokens)*modelPrice.Input +
			float64(usage.CacheCreationInputTokens)*modelPrice.CacheWrite) * 1e-6 * discount
	} else {
		m.Stats.InputCost = (float64(usage.PromptTokensDetails.CachedTokens)*modelPrice.CacheRead + float64(usage.PromptTokens-usage.PromptTokensDetails.CachedTokens)*modelPrice.Input) * 1e-6 * discount
	}
	m.Stats.OutputCost = float64(usage.CompletionTokens) * modelPrice.Output * 1e-6 * discount
}

func (m *RelayMetrics) Save(ctx context.Context, success bool, err error, attempts []model.ChannelAttempt) {
	duration := time.Since(m.StartTime)

	finalStatus := model.RelayStatusFailed
	if success {
		finalStatus = model.RelayStatusSuccess
	}

	channelID, channelName := finalChannel(attempts)
	actualModel := m.ActualModel
	if actualModel == "" {
		actualModel = m.RequestModel
	}

	finalLog := model.RelayLog{
		ID:               m.ID,
		Time:             m.StartTime.Unix(),
		APIKeyID:         m.APIKeyID,
		RequestModelName: m.RequestModel,
		ChannelName:      channelName,
		ChannelId:        channelID,
		ActualModelName:  actualModel,
		UseTime:          int(duration.Milliseconds()),
		Attempts:         attempts,
		TotalAttempts:    len(attempts),
		Status:           finalStatus,
		OptimizerActions: append([]string(nil), m.OptimizerActions...),
	}

	if !m.FirstTokenTime.IsZero() {
		finalLog.Ftut = int(m.FirstTokenTime.Sub(m.StartTime).Milliseconds())
	}

	if m.InternalResponse != nil && m.InternalResponse.Usage != nil {
		finalLog.InputTokens = int(m.InternalResponse.Usage.PromptTokens)
		finalLog.OutputTokens = int(m.InternalResponse.Usage.CompletionTokens)
		finalLog.Cost = m.Stats.InputCost + m.Stats.OutputCost
	}

	if m.InternalRequest != nil {
		if reqJSON, jsonErr := json.Marshal(m.InternalRequest); jsonErr == nil {
			finalLog.RequestContent = string(reqJSON)
		}
	}

	if m.InternalResponse != nil {
		respForLog := m.filterResponseForLog(m.InternalResponse)
		if respJSON, jsonErr := json.Marshal(respForLog); jsonErr == nil {
			if m.InternalResponse.Usage != nil && m.InternalResponse.Usage.AnthropicUsage {
				respStr := string(respJSON)
				old := `"usage":{`
				insert := fmt.Sprintf(`"usage":{"cache_creation_input_tokens":%d,`, m.InternalResponse.Usage.CacheCreationInputTokens)
				respJSON = []byte(strings.Replace(respStr, old, insert, 1))
			}
			finalLog.ResponseContent = string(respJSON)
		}
	}

	if err != nil {
		finalLog.Error = err.Error()
	}

	op.RelayLogActiveRemove(m.ID, finalLog)

	globalStats := model.StatsMetrics{
		WaitTime:    duration.Milliseconds(),
		InputToken:  m.Stats.InputToken,
		OutputToken: m.Stats.OutputToken,
		InputCost:   m.Stats.InputCost,
		OutputCost:  m.Stats.OutputCost,
	}
	if success {
		globalStats.RequestSuccess = 1
	} else {
		globalStats.RequestFailed = 1
	}

	op.StatsTotalUpdate(globalStats)
	op.StatsHourlyUpdate(globalStats)
	op.StatsDailyUpdate(context.Background(), globalStats)
	op.StatsAPIKeyUpdate(m.APIKeyID, globalStats)
	op.StatsChannelUpdate(channelID, globalStats)

	log.Infof("relay complete: model=%s, group=%d, channel=%d(%s), success=%t, duration=%dms, input_token=%d, output_token=%d, input_cost=%f, output_cost=%f, total_cost=%f, attempts=%d",
		m.RequestModel, m.GroupID, channelID, channelName, success, duration.Milliseconds(),
		m.Stats.InputToken, m.Stats.OutputToken,
		m.Stats.InputCost, m.Stats.OutputCost, m.Stats.InputCost+m.Stats.OutputCost,
		len(attempts))

	persistCtx := context.Background()
	if ctx != nil {
		persistCtx = context.WithoutCancel(ctx)
	}

	if logErr := op.RelayLogAdd(persistCtx, finalLog); logErr != nil {
		log.Warnf("failed to save relay log: %v", logErr)
	}
	if m.GroupID > 0 {
		if backfillErr := op.GroupItemsTouchRelayResult(m.GroupID, attempts, success, err, time.Now(), persistCtx); backfillErr != nil {
			log.Warnf("failed to update group item relay result: %v", backfillErr)
		}
	}
}

func finalChannel(attempts []model.ChannelAttempt) (int, string) {
	var lastID int
	var lastName string
	for i := len(attempts) - 1; i >= 0; i-- {
		a := attempts[i]
		if a.Status == model.AttemptSuccess {
			return a.ChannelID, a.ChannelName
		}
		if a.Status == model.AttemptFailed && lastID == 0 {
			lastID = a.ChannelID
			lastName = a.ChannelName
		}
	}
	return lastID, lastName
}

func (m *RelayMetrics) filterResponseForLog(resp *transformerModel.InternalLLMResponse) *transformerModel.InternalLLMResponse {
	if resp == nil {
		return nil
	}

	filterMsg := func(msg *transformerModel.Message) *transformerModel.Message {
		if msg == nil {
			return nil
		}
		c := *msg
		c.Images = nil
		if len(c.Content.MultipleContent) > 0 {
			parts := make([]transformerModel.MessageContentPart, 0, len(c.Content.MultipleContent))
			for _, p := range c.Content.MultipleContent {
				if p.Type == "image_url" && p.ImageURL != nil {
					parts = append(parts, transformerModel.MessageContentPart{
						Type:     "image_url",
						ImageURL: &transformerModel.ImageURL{URL: "[image data omitted for storage]"},
					})
				} else {
					parts = append(parts, p)
				}
			}
			c.Content = transformerModel.MessageContent{Content: c.Content.Content, MultipleContent: parts}
		}
		if c.Audio != nil && c.Audio.Data != "" {
			a := *c.Audio
			a.Data = "[audio data omitted for storage]"
			c.Audio = &a
		}
		return &c
	}

	filtered := *resp
	filtered.Choices = make([]transformerModel.Choice, len(resp.Choices))
	for i, choice := range resp.Choices {
		filtered.Choices[i] = choice
		filtered.Choices[i].Message = filterMsg(choice.Message)
		filtered.Choices[i].Delta = filterMsg(choice.Delta)
	}
	return &filtered
}
