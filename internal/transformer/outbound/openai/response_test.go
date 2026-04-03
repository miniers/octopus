package openai

import (
	"encoding/json"
	"testing"

	transformermodel "github.com/bestruirui/octopus/internal/transformer/model"
)

func TestConvertToolsToResponsesUsesDefaultObjectSchemaForEmptyParameters(t *testing.T) {
	tools := []transformermodel.Tool{{
		Type: "function",
		Function: transformermodel.Function{
			Name: "CronList",
		},
	}}

	got := convertToolsToResponses(tools)
	if len(got) != 1 {
		t.Fatalf("expected 1 tool, got %d", len(got))
	}

	if got[0].Parameters["type"] != "object" {
		t.Fatalf("expected type=object, got %#v", got[0].Parameters["type"])
	}
	properties, ok := got[0].Parameters["properties"].(map[string]any)
	if !ok {
		t.Fatalf("expected properties map, got %#v", got[0].Parameters["properties"])
	}
	if len(properties) != 0 {
		t.Fatalf("expected empty properties, got %#v", properties)
	}
	required, ok := got[0].Parameters["required"].([]any)
	if !ok {
		t.Fatalf("expected required array, got %#v", got[0].Parameters["required"])
	}
	if len(required) != 0 {
		t.Fatalf("expected empty required array, got %#v", required)
	}
}

func TestNormalizeToolsForOpenAIDefaultsEmptyParameters(t *testing.T) {
	tools := []transformermodel.Tool{{
		Type: "function",
		Function: transformermodel.Function{
			Name: "CronList",
		},
	}}

	got := normalizeToolsForOpenAI(tools)
	if len(got) != 1 {
		t.Fatalf("expected 1 tool, got %d", len(got))
	}

	var params map[string]any
	if err := json.Unmarshal(got[0].Function.Parameters, &params); err != nil {
		t.Fatalf("expected valid normalized parameters json, got error: %v", err)
	}
	if params["type"] != "object" {
		t.Fatalf("expected type=object, got %#v", params["type"])
	}
	required, ok := params["required"].([]any)
	if !ok || len(required) != 0 {
		t.Fatalf("expected empty required array, got %#v", params["required"])
	}
}

func TestConvertToolsToResponsesRemovesNullArrayKeywords(t *testing.T) {
	tools := []transformermodel.Tool{{
		Type: "function",
		Function: transformermodel.Function{
			Name: "CronList",
			Parameters: json.RawMessage(`{
				"type": "object",
				"required": null,
				"properties": {
					"nested": {
						"type": "object",
						"required": null,
						"properties": {
							"value": {"type": "string"}
						}
					}
				}
			}`),
		},
	}}

	got := convertToolsToResponses(tools)
	if len(got) != 1 {
		t.Fatalf("expected 1 tool, got %d", len(got))
	}

	required, ok := got[0].Parameters["required"].([]any)
	if !ok {
		t.Fatalf("expected top-level required array, got %#v", got[0].Parameters["required"])
	}
	if len(required) != 0 {
		t.Fatalf("expected empty top-level required array, got %#v", required)
	}

	properties, ok := got[0].Parameters["properties"].(map[string]any)
	if !ok {
		t.Fatalf("expected properties map, got %#v", got[0].Parameters["properties"])
	}
	nested, ok := properties["nested"].(map[string]any)
	if !ok {
		t.Fatalf("expected nested schema map, got %#v", properties["nested"])
	}
	if _, exists := nested["required"]; exists {
		t.Fatalf("expected nested required to be removed, got %#v", nested["required"])
	}
}

func TestConvertToolsToResponsesPreservesValidArrayKeywords(t *testing.T) {
	tools := []transformermodel.Tool{{
		Type: "function",
		Function: transformermodel.Function{
			Name: "CronList",
			Parameters: json.RawMessage(`{
				"type": "object",
				"required": ["cron"],
				"properties": {
					"cron": {
						"type": ["string", "null"],
						"enum": ["daily", "hourly"]
					}
				}
			}`),
		},
	}}

	got := convertToolsToResponses(tools)
	if len(got) != 1 {
		t.Fatalf("expected 1 tool, got %d", len(got))
	}

	required, ok := got[0].Parameters["required"].([]any)
	if !ok {
		t.Fatalf("expected required array, got %#v", got[0].Parameters["required"])
	}
	if len(required) != 1 || required[0] != "cron" {
		t.Fatalf("unexpected required value: %#v", required)
	}

	properties := got[0].Parameters["properties"].(map[string]any)
	cron := properties["cron"].(map[string]any)
	types, ok := cron["type"].([]any)
	if !ok {
		t.Fatalf("expected type array, got %#v", cron["type"])
	}
	if len(types) != 2 || types[0] != "string" || types[1] != "null" {
		t.Fatalf("unexpected type value: %#v", types)
	}
	enum, ok := cron["enum"].([]any)
	if !ok {
		t.Fatalf("expected enum array, got %#v", cron["enum"])
	}
	if len(enum) != 2 || enum[0] != "daily" || enum[1] != "hourly" {
		t.Fatalf("unexpected enum value: %#v", enum)
	}
}
