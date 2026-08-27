package service

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/stretchr/testify/require"
)

func installOpenAIPromptCacheRatioFixtures(t *testing.T) {
	t.Helper()
	originalCache := ratio_setting.CacheRatio2JSONString()
	originalCreate := ratio_setting.CreateCacheRatio2JSONString()
	t.Cleanup(func() {
		require.NoError(t, ratio_setting.UpdateCacheRatioByJSONString(originalCache))
		require.NoError(t, ratio_setting.UpdateCreateCacheRatioByJSONString(originalCreate))
	})
	require.NoError(t, ratio_setting.UpdateCacheRatioByJSONString(`{
		"gpt-5.5":0.1,
		"gpt-5.6":0.1,
		"gpt-5.6-sol":0.1,
		"gpt-5.6-terra":0.1,
		"gpt-5.6-luna":0.1
	}`))
	require.NoError(t, ratio_setting.UpdateCreateCacheRatioByJSONString(`{
		"gpt-5.6":1.25,
		"gpt-5.6-sol":1.25,
		"gpt-5.6-terra":1.25,
		"gpt-5.6-luna":1.25
	}`))
}

func promptCacheCompatRequest(model, fixed, dynamic string) *dto.GeneralOpenAIRequest {
	return &dto.GeneralOpenAIRequest{
		Model: model,
		Messages: []dto.Message{
			{Role: "developer", Content: fixed},
			{Role: "user", Content: dynamic},
		},
	}
}

func promptCacheCompatLongPrefix() string {
	return strings.Repeat("stable prompt cache prefix content ", 3000)
}

func promptCacheKeyString(t *testing.T, raw json.RawMessage) string {
	t.Helper()
	var key string
	require.NoError(t, common.Unmarshal(raw, &key))
	return key
}

func countPromptCacheBreakpoints(messages []dto.Message) int {
	count := 0
	for i := range messages {
		for _, part := range messages[i].ParseContent() {
			if len(part.PromptCacheBreakpoint) > 0 {
				count++
			}
		}
	}
	return count
}

func TestApplyOpenAIPromptCacheCompatGPT55GeneratesOnlyStableKey(t *testing.T) {
	installOpenAIPromptCacheRatioFixtures(t)
	req := promptCacheCompatRequest("gpt-5.5", promptCacheCompatLongPrefix(), "first question")
	result := ApplyOpenAIPromptCacheCompat(context.Background(), 42, "gpt-5.5", req)

	require.True(t, result.Applied)
	require.True(t, result.KeyGenerated)
	require.GreaterOrEqual(t, result.PrefixTokens, 2048)
	require.Equal(t, "implicit", result.Mode)
	require.Regexp(t, `^napi-pc-v1:[0-9a-f]{64}$`, promptCacheKeyString(t, req.PromptCacheKey))
	require.Empty(t, req.PromptCacheOptions)
	require.Zero(t, countPromptCacheBreakpoints(req.Messages))
}

func TestApplyOpenAIPromptCacheCompatGPT56AddsExplicitBreakpoint(t *testing.T) {
	installOpenAIPromptCacheRatioFixtures(t)
	req := promptCacheCompatRequest("gpt-5.6-terra", promptCacheCompatLongPrefix(), "first question")
	result := ApplyOpenAIPromptCacheCompat(context.Background(), 42, "gpt-5.6-terra", req)

	require.True(t, result.Applied)
	require.True(t, result.KeyGenerated)
	require.GreaterOrEqual(t, result.PrefixTokens, 1024)
	require.Equal(t, "explicit", result.Mode)
	require.JSONEq(t, `{"mode":"explicit"}`, string(req.PromptCacheOptions))
	require.Equal(t, 1, countPromptCacheBreakpoints(req.Messages))

	converted, err := ChatCompletionsRequestToResponsesRequest(req)
	require.NoError(t, err)
	require.Empty(t, converted.Instructions)
	var input []map[string]any
	require.NoError(t, common.Unmarshal(converted.Input, &input))
	require.Equal(t, "developer", input[0]["role"])
}

func TestApplyOpenAIPromptCacheCompatStableKeyIsolation(t *testing.T) {
	installOpenAIPromptCacheRatioFixtures(t)
	fixed := promptCacheCompatLongPrefix()
	first := promptCacheCompatRequest("gpt-5.6-sol", fixed, "first dynamic question")
	second := promptCacheCompatRequest("gpt-5.6-sol", fixed, "different dynamic question")
	require.True(t, ApplyOpenAIPromptCacheCompat(context.Background(), 42, "gpt-5.6-sol", first).Applied)
	require.True(t, ApplyOpenAIPromptCacheCompat(context.Background(), 42, "gpt-5.6-sol", second).Applied)
	require.Equal(t, promptCacheKeyString(t, first.PromptCacheKey), promptCacheKeyString(t, second.PromptCacheKey))

	differentUser := promptCacheCompatRequest("gpt-5.6-sol", fixed, "first dynamic question")
	require.True(t, ApplyOpenAIPromptCacheCompat(context.Background(), 43, "gpt-5.6-sol", differentUser).Applied)
	require.NotEqual(t, promptCacheKeyString(t, first.PromptCacheKey), promptCacheKeyString(t, differentUser.PromptCacheKey))

	differentModel := promptCacheCompatRequest("gpt-5.6-luna", fixed, "first dynamic question")
	require.True(t, ApplyOpenAIPromptCacheCompat(context.Background(), 42, "gpt-5.6-luna", differentModel).Applied)
	require.NotEqual(t, promptCacheKeyString(t, first.PromptCacheKey), promptCacheKeyString(t, differentModel.PromptCacheKey))

	differentFixed := promptCacheCompatRequest("gpt-5.6-sol", fixed+" changed", "first dynamic question")
	require.True(t, ApplyOpenAIPromptCacheCompat(context.Background(), 42, "gpt-5.6-sol", differentFixed).Applied)
	require.NotEqual(t, promptCacheKeyString(t, first.PromptCacheKey), promptCacheKeyString(t, differentFixed.PromptCacheKey))

	differentTools := promptCacheCompatRequest("gpt-5.6-sol", fixed, "first dynamic question")
	differentTools.Tools = []dto.ToolCallRequest{{
		Type: "function",
		Function: dto.FunctionRequest{
			Name:       "lookup",
			Parameters: map[string]any{"type": "object"},
		},
	}}
	require.True(t, ApplyOpenAIPromptCacheCompat(context.Background(), 42, "gpt-5.6-sol", differentTools).Applied)
	require.NotEqual(t, promptCacheKeyString(t, first.PromptCacheKey), promptCacheKeyString(t, differentTools.PromptCacheKey))

	differentFunctions := promptCacheCompatRequest("gpt-5.6-sol", fixed, "first dynamic question")
	differentFunctions.Functions = json.RawMessage(`[{"name":"lookup","parameters":{"type":"object"}}]`)
	require.True(t, ApplyOpenAIPromptCacheCompat(context.Background(), 42, "gpt-5.6-sol", differentFunctions).Applied)
	require.NotEqual(t, promptCacheKeyString(t, first.PromptCacheKey), promptCacheKeyString(t, differentFunctions.PromptCacheKey))
}

func TestApplyOpenAIPromptCacheCompatPreservesCallerKeyAndCompletesGPT56Mode(t *testing.T) {
	installOpenAIPromptCacheRatioFixtures(t)
	req := promptCacheCompatRequest("gpt-5.6", promptCacheCompatLongPrefix(), "question")
	req.PromptCacheKey = json.RawMessage(`"caller-key"`)

	result := ApplyOpenAIPromptCacheCompat(context.Background(), 42, "gpt-5.6", req)
	require.True(t, result.Applied)
	require.False(t, result.KeyGenerated)
	require.JSONEq(t, `"caller-key"`, string(req.PromptCacheKey))
	require.JSONEq(t, `{"mode":"explicit"}`, string(req.PromptCacheOptions))
	require.Equal(t, 1, countPromptCacheBreakpoints(req.Messages))
}

func TestApplyOpenAIPromptCacheCompatRespectsExplicitCallerConfiguration(t *testing.T) {
	installOpenAIPromptCacheRatioFixtures(t)
	tests := []struct {
		name   string
		mutate func(*dto.GeneralOpenAIRequest)
	}{
		{
			name: "options",
			mutate: func(req *dto.GeneralOpenAIRequest) {
				req.PromptCacheOptions = json.RawMessage(`{"mode":"implicit"}`)
			},
		},
		{
			name: "retention",
			mutate: func(req *dto.GeneralOpenAIRequest) {
				req.PromptCacheRetention = json.RawMessage(`"24h"`)
			},
		},
		{
			name: "breakpoint",
			mutate: func(req *dto.GeneralOpenAIRequest) {
				req.Messages[0].SetMediaContent([]dto.MediaContent{{
					Type:                  dto.ContentTypeText,
					Text:                  promptCacheCompatLongPrefix(),
					PromptCacheBreakpoint: json.RawMessage(`{"mode":"explicit"}`),
				}})
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := promptCacheCompatRequest("gpt-5.6-sol", promptCacheCompatLongPrefix(), "question")
			tt.mutate(req)
			before, err := common.Marshal(req)
			require.NoError(t, err)
			result := ApplyOpenAIPromptCacheCompat(context.Background(), 42, "gpt-5.6-sol", req)
			after, err := common.Marshal(req)
			require.NoError(t, err)
			require.False(t, result.Applied)
			require.JSONEq(t, string(before), string(after))
		})
	}
}

func TestApplyOpenAIPromptCacheCompatFailOpenSkipsIneligibleRequests(t *testing.T) {
	installOpenAIPromptCacheRatioFixtures(t)
	tests := []struct {
		name         string
		model        string
		billingModel string
		mutate       func(*dto.GeneralOpenAIRequest)
		ctx          context.Context
	}{
		{name: "short prefix", model: "gpt-5.6-sol", billingModel: "gpt-5.6-sol", mutate: func(req *dto.GeneralOpenAIRequest) { req.Messages[0].Content = "short" }},
		{name: "pro model", model: "gpt-5.5-pro", billingModel: "gpt-5.5-pro"},
		{name: "unknown variant", model: "gpt-5.6-preview", billingModel: "gpt-5.6-preview"},
		{name: "missing billing ratio", model: "gpt-5.6-sol", billingModel: "private-model-alias"},
		{name: "non text fixed content", model: "gpt-5.6-sol", billingModel: "gpt-5.6-sol", mutate: func(req *dto.GeneralOpenAIRequest) {
			req.Messages[0].Content = []any{map[string]any{"type": "image_url", "image_url": "https://example.com/image.png"}}
		}},
		{name: "later developer message", model: "gpt-5.6-sol", billingModel: "gpt-5.6-sol", mutate: func(req *dto.GeneralOpenAIRequest) {
			req.Messages = append(req.Messages, dto.Message{Role: "developer", Content: "late instructions"})
		}},
	}

	canceledCtx, cancel := context.WithCancel(context.Background())
	cancel()
	tests = append(tests, struct {
		name         string
		model        string
		billingModel string
		mutate       func(*dto.GeneralOpenAIRequest)
		ctx          context.Context
	}{name: "token count canceled", model: "gpt-5.6-sol", billingModel: "gpt-5.6-sol", ctx: canceledCtx})

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := promptCacheCompatRequest(tt.model, promptCacheCompatLongPrefix(), "question")
			if tt.mutate != nil {
				tt.mutate(req)
			}
			before, err := common.Marshal(req)
			require.NoError(t, err)
			ctx := tt.ctx
			if ctx == nil {
				ctx = context.Background()
			}
			result := ApplyOpenAIPromptCacheCompat(ctx, 42, tt.billingModel, req)
			after, err := common.Marshal(req)
			require.NoError(t, err)
			require.False(t, result.Applied)
			require.JSONEq(t, string(before), string(after))
		})
	}

	t.Run("missing authenticated user", func(t *testing.T) {
		req := promptCacheCompatRequest("gpt-5.6-sol", promptCacheCompatLongPrefix(), "question")
		before, err := common.Marshal(req)
		require.NoError(t, err)
		result := ApplyOpenAIPromptCacheCompat(context.Background(), 0, "gpt-5.6-sol", req)
		after, err := common.Marshal(req)
		require.NoError(t, err)
		require.False(t, result.Applied)
		require.JSONEq(t, string(before), string(after))
	})
}
