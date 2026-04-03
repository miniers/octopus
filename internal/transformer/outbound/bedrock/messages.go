package bedrock

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"strings"
	"time"

	eventstream "github.com/aws/aws-sdk-go-v2/aws/protocol/eventstream"
	v4 "github.com/aws/aws-sdk-go-v2/aws/signer/v4"
	credentials "github.com/aws/aws-sdk-go-v2/credentials"
	anthropicModel "github.com/bestruirui/octopus/internal/transformer/inbound/anthropic"
	"github.com/bestruirui/octopus/internal/transformer/model"
	authropic "github.com/bestruirui/octopus/internal/transformer/outbound/authropic"
)

const (
	bedrockAnthropicVersion = "bedrock-2023-05-31"
	bedrockService          = "bedrock-runtime"
)

type MessagesOutbound struct {
	anthropic *authropic.MessageOutbound
}

func NewMessagesOutbound() *MessagesOutbound {
	return &MessagesOutbound{anthropic: &authropic.MessageOutbound{}}
}

func (o *MessagesOutbound) TransformRequest(ctx context.Context, request *model.InternalLLMRequest, baseURL, key string) (*http.Request, error) {
	if request == nil {
		return nil, fmt.Errorf("request is nil")
	}
	parsedURL, err := url.Parse(strings.TrimSuffix(baseURL, "/"))
	if err != nil {
		return nil, fmt.Errorf("failed to parse base url: %w", err)
	}
	region, err := parseBedrockAuth(key, parsedURL.Host)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(request.Model) == "" {
		return nil, fmt.Errorf("bedrock model is required")
	}
	payload := authropic.BuildAnthropicRequest(request)
	payload.Model = request.Model
	payload.AnthropicVersion = bedrockAnthropicVersion
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal bedrock request: %w", err)
	}
	invokePath := path.Join(parsedURL.Path, "model", request.Model, "invoke-model")
	if request.Stream != nil && *request.Stream {
		invokePath = path.Join(parsedURL.Path, "model", request.Model, "invoke-with-response-stream")
	}
	if !strings.HasPrefix(invokePath, "/") {
		invokePath = "/" + invokePath
	}
	parsedURL.Path = invokePath
	parsedURL.RawQuery = ""
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, parsedURL.String(), bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("failed to create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	if request.Stream != nil && *request.Stream {
		req.Header.Set("Accept", "application/vnd.amazon.eventstream")
		req.Header.Set("X-Amzn-Bedrock-Accept", "application/json")
	} else {
		req.Header.Set("Accept", "application/json")
	}
	if err := signRequest(ctx, req, body, key, region); err != nil {
		return nil, err
	}
	return req, nil
}

func (o *MessagesOutbound) TransformResponse(ctx context.Context, response *http.Response) (*model.InternalLLMResponse, error) {
	if response == nil {
		return nil, fmt.Errorf("response is nil")
	}
	body, err := io.ReadAll(response.Body)
	if err != nil {
		return nil, fmt.Errorf("failed to read response body: %w", err)
	}
	if len(body) == 0 {
		return nil, fmt.Errorf("response body is empty")
	}
	if response.StatusCode >= 400 {
		return nil, fmt.Errorf("HTTP error %d: %s", response.StatusCode, string(body))
	}
	return o.anthropic.TransformResponse(ctx, &http.Response{StatusCode: response.StatusCode, Body: io.NopCloser(bytes.NewReader(body))})
}

func (o *MessagesOutbound) TransformStream(ctx context.Context, eventData []byte) (*model.InternalLLMResponse, error) {
	if len(eventData) == 0 {
		return nil, nil
	}
	var outer struct {
		Chunk *struct {
			Bytes []byte `json:"bytes"`
		} `json:"chunk,omitempty"`
		ModelStreamErrorException *struct {
			Message string `json:"message"`
		} `json:"modelStreamErrorException,omitempty"`
		ValidationException *struct {
			Message string `json:"message"`
		} `json:"validationException,omitempty"`
		InternalServerException *struct {
			Message string `json:"message"`
		} `json:"internalServerException,omitempty"`
	}
	if err := json.Unmarshal(eventData, &outer); err != nil {
		return nil, fmt.Errorf("failed to unmarshal bedrock event wrapper: %w", err)
	}
	if outer.ModelStreamErrorException != nil {
		return nil, fmt.Errorf("bedrock stream error: %s", outer.ModelStreamErrorException.Message)
	}
	if outer.ValidationException != nil {
		return nil, fmt.Errorf("bedrock validation error: %s", outer.ValidationException.Message)
	}
	if outer.InternalServerException != nil {
		return nil, fmt.Errorf("bedrock internal error: %s", outer.InternalServerException.Message)
	}
	if outer.Chunk == nil || len(outer.Chunk.Bytes) == 0 {
		return nil, nil
	}
	return o.anthropic.TransformStream(ctx, outer.Chunk.Bytes)
}

func (o *MessagesOutbound) SignBuiltRequest(ctx context.Context, req *http.Request, key string) error {
	if req == nil {
		return fmt.Errorf("request is nil")
	}
	body := []byte{}
	if req.GetBody != nil {
		rc, err := req.GetBody()
		if err != nil {
			return fmt.Errorf("failed to clone request body: %w", err)
		}
		defer rc.Close()
		body, err = io.ReadAll(rc)
		if err != nil {
			return fmt.Errorf("failed to read request body: %w", err)
		}
	}
	region := extractRegionFromHost(req.URL.Host)
	if region == "" {
		return fmt.Errorf("failed to infer aws region from host %q", req.URL.Host)
	}
	return signRequest(ctx, req, body, key, region)
}

func DecodeBedrockStreamEvent(reader io.Reader, payloadBuf []byte) ([]byte, error) {
	decoder := eventstream.NewDecoder()
	msg, err := decoder.Decode(reader, payloadBuf)
	if err != nil {
		return nil, err
	}
	return msg.Payload, nil
}

func signRequest(ctx context.Context, req *http.Request, body []byte, rawKey, region string) error {
	accessKey, secretKey, sessionToken, err := parseBedrockCredentialFields(rawKey)
	if err != nil {
		return err
	}
	hash := sha256.Sum256(body)
	payloadHash := hex.EncodeToString(hash[:])
	creds, err := credentials.NewStaticCredentialsProvider(accessKey, secretKey, sessionToken).Retrieve(ctx)
	if err != nil {
		return fmt.Errorf("failed to load bedrock credentials: %w", err)
	}
	signer := v4.NewSigner()
	if err := signer.SignHTTP(ctx, creds, req, payloadHash, bedrockService, region, time.Now()); err != nil {
		return fmt.Errorf("failed to sign bedrock request: %w", err)
	}
	return nil
}

func parseBedrockAuth(rawKey, host string) (region string, err error) {
	_, _, _, err = parseBedrockCredentialFields(rawKey)
	if err != nil {
		return "", err
	}
	region = extractRegionFromHost(host)
	if region == "" {
		return "", fmt.Errorf("failed to infer aws region from host %q", host)
	}
	return region, nil
}

func parseBedrockCredentialFields(raw string) (accessKey, secretKey, sessionToken string, err error) {
	parts := strings.Split(raw, "|")
	if len(parts) < 2 {
		return "", "", "", fmt.Errorf("bedrock channel key must be ACCESS_KEY|SECRET_KEY|SESSION_TOKEN(optional)")
	}
	accessKey = strings.TrimSpace(parts[0])
	secretKey = strings.TrimSpace(parts[1])
	if len(parts) > 2 {
		sessionToken = strings.TrimSpace(strings.Join(parts[2:], "|"))
	}
	if accessKey == "" || secretKey == "" {
		return "", "", "", fmt.Errorf("bedrock channel key must include access key and secret key")
	}
	return accessKey, secretKey, sessionToken, nil
}

var bedrockHostRegionPattern = regexp.MustCompile(`bedrock-runtime[.-]([a-z0-9-]+)\.`)

func extractRegionFromHost(host string) string {
	matches := bedrockHostRegionPattern.FindStringSubmatch(host)
	if len(matches) == 2 {
		return matches[1]
	}
	return ""
}

func BuildAnthropicBedrockRequest(req *model.InternalLLMRequest) *anthropicModel.MessageRequest {
	payload := authropic.BuildAnthropicRequest(req)
	payload.AnthropicVersion = bedrockAnthropicVersion
	return payload
}
