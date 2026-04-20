package relay

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/bestruirui/octopus/internal/helper"
	dbmodel "github.com/bestruirui/octopus/internal/model"
	"github.com/bestruirui/octopus/internal/op"
	"github.com/bestruirui/octopus/internal/relay/balancer"
	"github.com/bestruirui/octopus/internal/server/resp"
	"github.com/bestruirui/octopus/internal/transformer/inbound"
	"github.com/bestruirui/octopus/internal/transformer/model"
	"github.com/bestruirui/octopus/internal/transformer/outbound"
	outboundBedrock "github.com/bestruirui/octopus/internal/transformer/outbound/bedrock"
	"github.com/bestruirui/octopus/internal/utils/log"
	"github.com/gin-gonic/gin"
	"github.com/tmaxmax/go-sse"
)

// Handler 处理入站请求并转发到上游服务
func Handler(inboundType inbound.InboundType, c *gin.Context) {
	// 解析请求
	internalRequest, inAdapter, err := parseRequest(inboundType, c)
	if err != nil {
		return
	}
	supportedModels := c.GetString("supported_models")
	if supportedModels != "" {
		supportedModelsArray := strings.Split(supportedModels, ",")
		if !slices.Contains(supportedModelsArray, internalRequest.Model) {
			resp.Error(c, http.StatusBadRequest, "model not allowed for this API key")
			return
		}
	}

	requestModel := internalRequest.Model
	apiKeyID := c.GetInt("api_key_id")

	// 获取通道分组
	group, err := op.GroupGetMap(requestModel, c.Request.Context())
	if err != nil {
		resp.Error(c, http.StatusNotFound, "model not found")
		return
	}

	// 创建迭代器（策略排序 + 粘性优先）
	iter := balancer.NewIterator(group, apiKeyID, requestModel)
	if iter.Len() == 0 {
		resp.Error(c, http.StatusServiceUnavailable, "no available channel")
		return
	}

	// 初始化 Metrics
	metrics := NewRelayMetrics(apiKeyID, requestModel, group.ID, internalRequest)

	// 创建活跃请求记录（实时日志）
	metrics.CreateActiveLog()

	// 请求级上下文
	req := &relayRequest{
		c:               c,
		inAdapter:       inAdapter,
		internalRequest: internalRequest,
		metrics:         metrics,
		apiKeyID:        apiKeyID,
		requestModel:    requestModel,
		iter:            iter,
	}

	var lastErr error

	for iter.Next() {
		select {
		case <-c.Request.Context().Done():
			log.Infof("request context canceled, stopping retry")
			metrics.Save(c.Request.Context(), false, context.Canceled, iter.Attempts())
			return
		default:
		}

		item := iter.Item()

		// 获取通道
		channel, err := op.ChannelGet(item.ChannelID, c.Request.Context())
		if err != nil {
			log.Warnf("failed to get channel %d: %v", item.ChannelID, err)
			iter.Skip(item.ChannelID, 0, fmt.Sprintf("channel_%d", item.ChannelID), fmt.Sprintf("channel not found: %v", err))
			lastErr = err
			continue
		}
		if !channel.Enabled {
			iter.Skip(channel.ID, 0, channel.Name, "channel disabled")
			continue
		}

		usedKey := channel.GetChannelKey()
		if usedKey.ChannelKey == "" {
			iter.Skip(channel.ID, 0, channel.Name, "no available key")
			continue
		}

		// 熔断检查
		if iter.SkipCircuitBreak(channel.ID, usedKey.ID, channel.Name) {
			continue
		}

		// 出站适配器（Zen 渠道按模型动态选择协议）
		outAdapter := outbound.GetForModel(channel.Type, internalRequest.Model)
		if outAdapter == nil {
			iter.Skip(channel.ID, usedKey.ID, channel.Name, fmt.Sprintf("unsupported channel type: %d", channel.Type))
			continue
		}

		// 类型兼容性检查
		if internalRequest.IsEmbeddingRequest() && !outbound.IsEmbeddingChannelType(channel.Type) {
			iter.Skip(channel.ID, usedKey.ID, channel.Name, "channel type not compatible with embedding request")
			continue
		}
		if internalRequest.IsChatRequest() && !outbound.IsChatChannelType(channel.Type) {
			iter.Skip(channel.ID, usedKey.ID, channel.Name, "channel type not compatible with chat request")
			continue
		}

		// 设置实际模型
		internalRequest.Model = item.ModelName

		// 应用模型映射
		if len(channel.ModelMapping) > 0 {
			for _, mapping := range channel.ModelMapping {
				if mapping.From == internalRequest.Model {
					internalRequest.Model = mapping.To
					log.Infof("model mapping applied: %s -> %s", mapping.From, mapping.To)
					break
				}
			}
		}

		log.Infof("request model %s, mode: %d, forwarding to channel: %s model: %s (attempt %d/%d, sticky=%t)",
			requestModel, group.Mode, channel.Name, internalRequest.Model,
			iter.Index()+1, iter.Len(), iter.IsSticky())

		// 构造尝试级上下文 -- 只写变化的 4 个字段
		ra := &relayAttempt{
			relayRequest:         req,
			outAdapter:           outAdapter,
			channel:              channel,
			usedKey:              usedKey,
			firstTokenTimeOutSec: group.FirstTokenTimeOut,
		}

		retryCount := item.RetryCount
		if retryCount < 0 {
			retryCount = 0
		}
		retryInterval := item.RetryInterval
		if retryInterval < 0 {
			retryInterval = 0
		}

		for attemptIndex := 0; attemptIndex <= retryCount; attemptIndex++ {
			if attemptIndex > 0 {
				log.Warnf("retrying group item %d on channel=%d model=%s (%d/%d), wait=%dms", item.ID, item.ChannelID, item.ModelName, attemptIndex, retryCount, retryInterval)
				if retryInterval > 0 {
					select {
					case <-c.Request.Context().Done():
						metrics.Save(c.Request.Context(), false, context.Canceled, iter.Attempts())
						return
					case <-time.After(time.Duration(retryInterval) * time.Millisecond):
					}
				}
			}

			result := ra.attempt()
			if result.Success {
				metrics.Save(c.Request.Context(), true, nil, iter.Attempts())
				return
			}
			if result.Written {
				metrics.Save(c.Request.Context(), false, result.Err, iter.Attempts())
				return
			}
			lastErr = result.Err
		}
	}

	// 所有通道都失败
	metrics.Save(c.Request.Context(), false, lastErr, iter.Attempts())
	resp.Error(c, http.StatusBadGateway, "all channels failed")
}

// attempt 统一管理一次通道尝试的完整生命周期
func (ra *relayAttempt) attempt() attemptResult {
	span := ra.iter.StartAttempt(ra.channel.ID, ra.usedKey.ID, ra.channel.Name)

	// 转发请求
	statusCode, fwdErr := ra.forward()

	// 更新 channel key 状态
	ra.usedKey.StatusCode = statusCode
	ra.usedKey.LastUseTimeStamp = time.Now().Unix()

	if fwdErr == nil {
		// ====== 成功 ======
		ra.collectResponse()
		ra.usedKey.TotalCost += ra.metrics.Stats.InputCost + ra.metrics.Stats.OutputCost
		op.ChannelKeyUpdate(ra.usedKey)

		span.End(dbmodel.AttemptSuccess, statusCode, "")

		// Channel 维度统计
		op.StatsChannelUpdate(ra.channel.ID, dbmodel.StatsMetrics{
			WaitTime:       span.Duration().Milliseconds(),
			RequestSuccess: 1,
		})

		// 熔断器：记录成功
		balancer.RecordSuccess(ra.channel.ID, ra.usedKey.ID, ra.internalRequest.Model)
		// 会话保持：更新粘性记录
		balancer.SetSticky(ra.apiKeyID, ra.requestModel, ra.channel.ID, ra.usedKey.ID)

		return attemptResult{Success: true}
	}

	// ====== 失败 ======
	op.ChannelKeyUpdate(ra.usedKey)
	span.End(dbmodel.AttemptFailed, statusCode, fwdErr.Error())

	// Channel 维度统计
	op.StatsChannelUpdate(ra.channel.ID, dbmodel.StatsMetrics{
		WaitTime:      span.Duration().Milliseconds(),
		RequestFailed: 1,
	})

	// 熔断器：记录失败
	balancer.RecordFailure(ra.channel.ID, ra.usedKey.ID, ra.internalRequest.Model)

	written := ra.c.Writer.Written()
	if written {
		ra.collectResponse()
	}
	return attemptResult{
		Success: false,
		Written: written,
		Err:     fmt.Errorf("channel %s failed: %v", ra.channel.Name, fwdErr),
	}
}

// parseRequest 解析并验证入站请求
func parseRequest(inboundType inbound.InboundType, c *gin.Context) (*model.InternalLLMRequest, model.Inbound, error) {
	body, err := io.ReadAll(c.Request.Body)
	if err != nil {
		resp.Error(c, http.StatusInternalServerError, err.Error())
		return nil, nil, err
	}

	inAdapter := inbound.Get(inboundType)
	internalRequest, err := inAdapter.TransformRequest(c.Request.Context(), body)
	if err != nil {
		resp.Error(c, http.StatusInternalServerError, err.Error())
		return nil, nil, err
	}

	// Pass through the original query parameters
	internalRequest.Query = c.Request.URL.Query()

	if err := internalRequest.Validate(); err != nil {
		resp.Error(c, http.StatusBadRequest, err.Error())
		return nil, nil, err
	}

	return internalRequest, inAdapter, nil
}

// forward 转发请求到上游服务
func (ra *relayAttempt) forward() (int, error) {
	ctx := ra.c.Request.Context()
	requestForAttempt := ra.internalRequest
	var err error
	if ra.channel.Type == outbound.OutboundTypeBedrock {
		optimizerConfig := op.GetOptimizerConfig()
		if optimizerConfig.Enabled && (optimizerConfig.Thinking || optimizerConfig.CacheInjection) {
			requestForAttempt, err = cloneInternalRequest(ra.internalRequest)
			if err != nil {
				return 0, fmt.Errorf("failed to clone request: %w", err)
			}
			if requestForAttempt == nil {
				requestForAttempt = ra.internalRequest
			}
			optimizerActions := applyBedrockOptimizers(requestForAttempt, optimizerConfig)
			if len(optimizerActions) > 0 {
				ra.metrics.SetOptimizerActions(optimizerActions)
			}
		}
	}

	for {
		outboundRequest, err := ra.outAdapter.TransformRequest(
			ctx,
			requestForAttempt,
			ra.channel.GetBaseUrl(),
			ra.usedKey.ChannelKey,
		)
		if err != nil {
			log.Warnf("failed to create request: %v", err)
			return 0, fmt.Errorf("failed to create request: %w", err)
		}
		ra.copyHeaders(outboundRequest)
		if ra.channel.Type == outbound.OutboundTypeBedrock {
			if signer, ok := ra.outAdapter.(*outboundBedrock.MessagesOutbound); ok {
				if err := signer.SignBuiltRequest(ctx, outboundRequest, ra.usedKey.ChannelKey); err != nil {
					return 0, fmt.Errorf("failed to sign bedrock request: %w", err)
				}
			}
		}
		response, err := ra.sendRequest(outboundRequest)
		if err != nil {
			return 0, fmt.Errorf("failed to send request: %w", err)
		}
		if response.StatusCode < 200 || response.StatusCode >= 300 {
			body, readErr := io.ReadAll(response.Body)
			response.Body.Close()
			if readErr != nil {
				return 0, fmt.Errorf("failed to read response body: %w", readErr)
			}
			if nextRequest, retried := ra.tryRectifyAndRetry(requestForAttempt, string(body)); retried {
				requestForAttempt = nextRequest
				continue
			}
			return 0, fmt.Errorf("upstream error: %d: %s", response.StatusCode, string(body))
		}
		defer response.Body.Close()

		isStream := requestForAttempt.Stream != nil && *requestForAttempt.Stream
		ra.internalRequest = requestForAttempt
		ra.metrics.SetRunning(ra.channel.Name, ra.channel.ID, ra.internalRequest.Model)
		if isStream {
			if err := ra.handleStreamResponse(ctx, response); err != nil {
				return 0, err
			}
			return response.StatusCode, nil
		}
		if err := ra.handleResponse(ctx, response); err != nil {
			return 0, err
		}
		return response.StatusCode, nil
	}
}

func (ra *relayAttempt) tryRectifyAndRetry(req *model.InternalLLMRequest, errorMessage string) (*model.InternalLLMRequest, bool) {
	if req == nil || ra.channel.Type != outbound.OutboundTypeAnthropic {
		return nil, false
	}
	cfg := op.GetRectifierConfig()
	if !cfg.Enabled {
		return nil, false
	}
	if cfg.ThinkingSignature && !ra.retryState.thinkingSignatureRetried && shouldRectifyThinkingSignature(errorMessage) {
		nextReq, err := cloneInternalRequest(req)
		if err == nil && rectifyThinkingSignature(nextReq) {
			ra.retryState.thinkingSignatureRetried = true
			return nextReq, true
		}
	}
	if cfg.ThinkingBudget && !ra.retryState.thinkingBudgetRetried && shouldRectifyThinkingBudget(errorMessage) {
		nextReq, err := cloneInternalRequest(req)
		if err == nil && rectifyThinkingBudget(nextReq) {
			ra.retryState.thinkingBudgetRetried = true
			return nextReq, true
		}
	}
	return nil, false
}

// copyHeaders 复制请求头，过滤 hop-by-hop 头
func (ra *relayAttempt) copyHeaders(outboundRequest *http.Request) {
	for key, values := range ra.c.Request.Header {
		if hopByHopHeaders[strings.ToLower(key)] {
			continue
		}
		for _, value := range values {
			outboundRequest.Header.Set(key, value)
		}
	}
	if len(ra.channel.CustomHeader) > 0 {
		for _, header := range ra.channel.CustomHeader {
			outboundRequest.Header.Set(header.HeaderKey, header.HeaderValue)
		}
	}
}

// sendRequest 发送 HTTP 请求
func (ra *relayAttempt) sendRequest(req *http.Request) (*http.Response, error) {
	httpClient, err := helper.ChannelHttpClient(ra.channel)
	if err != nil {
		log.Warnf("failed to get http client: %v", err)
		return nil, err
	}

	response, err := httpClient.Do(req)
	if err != nil {
		log.Warnf("failed to send request: %v", err)
		return nil, err
	}

	return response, nil
}

// handleStreamResponse 处理流式响应
func (ra *relayAttempt) handleStreamResponse(ctx context.Context, response *http.Response) error {
	if ra.channel.Type == outbound.OutboundTypeBedrock {
		return ra.handleBedrockStreamResponse(ctx, response)
	}
	if ct := response.Header.Get("Content-Type"); ct != "" && !strings.Contains(strings.ToLower(ct), "text/event-stream") {
		body, _ := io.ReadAll(io.LimitReader(response.Body, 16*1024))
		return fmt.Errorf("upstream returned non-SSE content-type %q for stream request: %s", ct, string(body))
	}

	// 设置 SSE 响应头
	ra.c.Header("Content-Type", "text/event-stream")
	ra.c.Header("Cache-Control", "no-cache")
	ra.c.Header("Connection", "keep-alive")
	ra.c.Header("X-Accel-Buffering", "no")

	firstToken := true
	chunkCount := 0
	const updateInterval = 10 // 每 10 个 chunk 更新一次活跃日志

	type sseReadResult struct {
		data string
		err  error
	}
	results := make(chan sseReadResult, 1)
	stopReading := make(chan struct{})
	go func() {
		defer close(results)
		readCfg := &sse.ReadConfig{MaxEventSize: maxSSEEventSize}
		for ev, err := range sse.Read(response.Body, readCfg) {
			if err != nil {
				select {
				case results <- sseReadResult{err: err}:
				case <-stopReading:
				}
				return
			}
			select {
			case results <- sseReadResult{data: ev.Data}:
			case <-stopReading:
				return
			}
		}
	}()
	defer close(stopReading)

	var firstTokenTimer *time.Timer
	var firstTokenC <-chan time.Time
	if firstToken && ra.firstTokenTimeOutSec > 0 {
		firstTokenTimer = time.NewTimer(time.Duration(ra.firstTokenTimeOutSec) * time.Second)
		firstTokenC = firstTokenTimer.C
		defer func() {
			if firstTokenTimer != nil {
				firstTokenTimer.Stop()
			}
		}()
	}

	for {
		select {
		case <-ctx.Done():
			log.Infof("client disconnected, stopping stream")
			return nil
		case <-firstTokenC:
			log.Warnf("first token timeout (%ds), switching channel", ra.firstTokenTimeOutSec)
			_ = response.Body.Close()
			return fmt.Errorf("first token timeout (%ds)", ra.firstTokenTimeOutSec)
		case r, ok := <-results:
			if !ok {
				log.Infof("stream end")
				return nil
			}
			if r.err != nil {
				log.Warnf("failed to read event: %v", r.err)
				return fmt.Errorf("failed to read stream event: %w", r.err)
			}

			data, err := ra.transformStreamData(ctx, r.data)
			if err != nil {
				log.Warnf("failed to transform stream data: %v", err)
				return fmt.Errorf("failed to transform stream data: %w", err)
			}
			if len(data) == 0 {
				continue
			}
			if firstToken {
				ra.metrics.SetFirstTokenTime(time.Now())
				firstToken = false
				if firstTokenTimer != nil {
					if !firstTokenTimer.Stop() {
						select {
						case <-firstTokenTimer.C:
						default:
						}
					}
					firstTokenTimer = nil
					firstTokenC = nil
				}
			}

			if _, err := ra.c.Writer.Write(data); err != nil {
				log.Infof("client disconnected during stream write: %v", err)
				return nil
			}
			ra.c.Writer.Flush()

			// 定期更新活跃日志的 chunk 计数
			chunkCount++
			if chunkCount%updateInterval == 0 {
				ra.metrics.UpdateActiveTokens(0, chunkCount)
			}
		}
	}
}

func (ra *relayAttempt) handleBedrockStreamResponse(ctx context.Context, response *http.Response) error {
	ra.c.Header("Content-Type", "text/event-stream")
	ra.c.Header("Cache-Control", "no-cache")
	ra.c.Header("Connection", "keep-alive")
	ra.c.Header("X-Accel-Buffering", "no")

	firstToken := true
	chunkCount := 0
	const updateInterval = 10
	payloadBuf := make([]byte, 0, 64*1024)

	var firstTokenTimer *time.Timer
	var firstTokenC <-chan time.Time
	if firstToken && ra.firstTokenTimeOutSec > 0 {
		firstTokenTimer = time.NewTimer(time.Duration(ra.firstTokenTimeOutSec) * time.Second)
		firstTokenC = firstTokenTimer.C
		defer func() {
			if firstTokenTimer != nil {
				firstTokenTimer.Stop()
			}
		}()
	}

	for {
		select {
		case <-ctx.Done():
			log.Infof("client disconnected, stopping stream")
			return nil
		case <-firstTokenC:
			log.Warnf("first token timeout (%ds), switching channel", ra.firstTokenTimeOutSec)
			_ = response.Body.Close()
			return fmt.Errorf("first token timeout (%ds)", ra.firstTokenTimeOutSec)
		default:
		}

		payload, err := outboundBedrock.DecodeBedrockStreamEvent(response.Body, payloadBuf)
		if err != nil {
			if err == io.EOF {
				return nil
			}
			return fmt.Errorf("failed to read bedrock stream event: %w", err)
		}
		payloadBuf = payload[:0]
		data, err := ra.transformStreamData(ctx, string(payload))
		if err != nil {
			return fmt.Errorf("failed to transform stream data: %w", err)
		}
		if len(data) == 0 {
			continue
		}
		if firstToken {
			ra.metrics.SetFirstTokenTime(time.Now())
			firstToken = false
			if firstTokenTimer != nil {
				if !firstTokenTimer.Stop() {
					select {
					case <-firstTokenTimer.C:
					default:
					}
				}
				firstTokenTimer = nil
				firstTokenC = nil
			}
		}
		if _, err := ra.c.Writer.Write(data); err != nil {
			return nil
		}
		ra.c.Writer.Flush()
		chunkCount++
		if chunkCount%updateInterval == 0 {
			ra.metrics.UpdateActiveTokens(0, chunkCount)
		}
	}
}

// transformStreamData 转换流式数据
func (ra *relayAttempt) transformStreamData(ctx context.Context, data string) ([]byte, error) {
	internalStream, err := ra.outAdapter.TransformStream(ctx, []byte(data))
	if err != nil {
		log.Warnf("failed to transform stream: %v", err)
		return nil, err
	}
	if internalStream == nil {
		return nil, nil
	}

	inStream, err := ra.inAdapter.TransformStream(ctx, internalStream)
	if err != nil {
		log.Warnf("failed to transform stream: %v", err)
		return nil, err
	}

	return inStream, nil
}

// handleResponse 处理非流式响应
func (ra *relayAttempt) handleResponse(ctx context.Context, response *http.Response) error {
	internalResponse, err := ra.outAdapter.TransformResponse(ctx, response)
	if err != nil {
		log.Warnf("failed to transform response: %v", err)
		return fmt.Errorf("failed to transform outbound response: %w", err)
	}

	inResponse, err := ra.inAdapter.TransformResponse(ctx, internalResponse)
	if err != nil {
		log.Warnf("failed to transform response: %v", err)
		return fmt.Errorf("failed to transform inbound response: %w", err)
	}

	ra.c.Data(http.StatusOK, "application/json", inResponse)
	return nil
}

// collectResponse 收集响应信息
func (ra *relayAttempt) collectResponse() {
	internalResponse, err := ra.inAdapter.GetInternalResponse(ra.c.Request.Context())
	if err != nil || internalResponse == nil {
		return
	}

	discount := ra.channel.Discount
	if discount <= 0 {
		discount = 1.0
	}
	ra.metrics.SetInternalResponse(internalResponse, ra.internalRequest.Model, discount)
}
