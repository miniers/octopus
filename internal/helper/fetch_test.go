package helper

import (
	"context"
	"strings"
	"testing"

	"github.com/bestruirui/octopus/internal/model"
	"github.com/bestruirui/octopus/internal/transformer/outbound"
)

func TestFetchModelsBedrockReturnsUnsupportedError(t *testing.T) {
	channel := model.Channel{
		Type:     outbound.OutboundTypeBedrock,
		BaseUrls: []model.BaseUrl{{URL: "https://bedrock-runtime.us-east-1.amazonaws.com"}},
	}

	models, err := FetchModels(context.Background(), channel)
	if err == nil {
		t.Fatalf("expected error, got models=%v", models)
	}
	if !strings.Contains(strings.ToLower(err.Error()), "not supported") {
		t.Fatalf("unexpected error: %v", err)
	}
}
