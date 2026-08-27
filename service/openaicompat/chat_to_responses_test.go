package openaicompat

import (
	"encoding/json"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/dto"
	"github.com/stretchr/testify/require"
)

func TestChatCompletionsRequestToResponsesRequestPreservesServiceTier(t *testing.T) {
	stream := false
	req := &dto.GeneralOpenAIRequest{
		Model: "gpt-5",
		Messages: []dto.Message{
			{
				Role:    "user",
				Content: "hello",
			},
		},
		Stream:      &stream,
		ServiceTier: json.RawMessage(`"priority"`),
	}

	responsesReq, err := ChatCompletionsRequestToResponsesRequest(req)
	if err != nil {
		t.Fatalf("ChatCompletionsRequestToResponsesRequest returned error: %v", err)
	}
	if responsesReq.ServiceTier != "priority" {
		t.Fatalf("expected service_tier to be preserved as priority, got %q", responsesReq.ServiceTier)
	}
}

func TestChatCompletionsRequestToResponsesRequestIgnoresInvalidServiceTier(t *testing.T) {
	stream := false
	req := &dto.GeneralOpenAIRequest{
		Model: "gpt-5",
		Messages: []dto.Message{
			{
				Role:    "user",
				Content: "hello",
			},
		},
		Stream:      &stream,
		ServiceTier: json.RawMessage(`{"tier":"priority"}`),
	}

	responsesReq, err := ChatCompletionsRequestToResponsesRequest(req)
	if err != nil {
		t.Fatalf("ChatCompletionsRequestToResponsesRequest returned error: %v", err)
	}
	if responsesReq.ServiceTier != "" {
		t.Fatalf("expected invalid service_tier shape to be ignored, got %q", responsesReq.ServiceTier)
	}
}

func TestChatCompletionsRequestToResponsesRequestPreservesPromptCacheFields(t *testing.T) {
	req := &dto.GeneralOpenAIRequest{
		Model:                "gpt-5.6",
		Messages:             []dto.Message{{Role: "user", Content: "hello"}},
		PromptCacheKey:       json.RawMessage(`"caller-key"`),
		PromptCacheRetention: json.RawMessage(`"24h"`),
		PromptCacheOptions:   json.RawMessage(`{"mode":"implicit","ttl":"30m"}`),
	}

	responsesReq, err := ChatCompletionsRequestToResponsesRequest(req)
	require.NoError(t, err)
	require.JSONEq(t, `"caller-key"`, string(responsesReq.PromptCacheKey))
	require.JSONEq(t, `"24h"`, string(responsesReq.PromptCacheRetention))
	require.JSONEq(t, `{"mode":"implicit","ttl":"30m"}`, string(responsesReq.PromptCacheOptions))
}

func TestChatCompletionsRequestToResponsesRequestKeepsBreakpointDeveloperMessageInInput(t *testing.T) {
	req := &dto.GeneralOpenAIRequest{
		Model: "gpt-5.6",
		Messages: []dto.Message{
			{
				Role: "developer",
				Content: []any{map[string]any{
					"type":                    "text",
					"text":                    "stable instructions",
					"prompt_cache_breakpoint": map[string]any{"mode": "explicit"},
				}},
			},
			{Role: "user", Content: "dynamic question"},
		},
	}

	responsesReq, err := ChatCompletionsRequestToResponsesRequest(req)
	require.NoError(t, err)
	require.Empty(t, responsesReq.Instructions)

	var input []map[string]any
	require.NoError(t, common.Unmarshal(responsesReq.Input, &input))
	require.Len(t, input, 2)
	require.Equal(t, "developer", input[0]["role"])
	content, ok := input[0]["content"].([]any)
	require.True(t, ok)
	require.Len(t, content, 1)
	block, ok := content[0].(map[string]any)
	require.True(t, ok)
	require.Equal(t, "input_text", block["type"])
	require.Equal(t, map[string]any{"mode": "explicit"}, block["prompt_cache_breakpoint"])
}

func TestChatCompletionsRequestToResponsesRequestKeepsWholeFixedPrefixWithBreakpointInInput(t *testing.T) {
	req := &dto.GeneralOpenAIRequest{
		Model: "gpt-5.6",
		Messages: []dto.Message{
			{Role: "system", Content: "first stable instructions"},
			{
				Role: "developer",
				Content: []any{map[string]any{
					"type":                    "text",
					"text":                    "second stable instructions",
					"prompt_cache_breakpoint": map[string]any{"mode": "explicit"},
				}},
			},
			{Role: "user", Content: "dynamic question"},
		},
	}

	responsesReq, err := ChatCompletionsRequestToResponsesRequest(req)
	require.NoError(t, err)
	require.Empty(t, responsesReq.Instructions)

	var input []map[string]any
	require.NoError(t, common.Unmarshal(responsesReq.Input, &input))
	require.Len(t, input, 3)
	require.Equal(t, "system", input[0]["role"])
	require.Equal(t, "developer", input[1]["role"])
	require.Equal(t, "user", input[2]["role"])
}

func TestChatCompletionsRequestToResponsesRequestKeepsOrdinarySystemAsInstructions(t *testing.T) {
	req := &dto.GeneralOpenAIRequest{
		Model: "gpt-5.6",
		Messages: []dto.Message{
			{Role: "system", Content: "stable instructions"},
			{Role: "user", Content: "dynamic question"},
		},
	}

	responsesReq, err := ChatCompletionsRequestToResponsesRequest(req)
	require.NoError(t, err)
	require.JSONEq(t, `"stable instructions"`, string(responsesReq.Instructions))

	var input []map[string]any
	require.NoError(t, common.Unmarshal(responsesReq.Input, &input))
	require.Len(t, input, 1)
	require.Equal(t, "user", input[0]["role"])
}
