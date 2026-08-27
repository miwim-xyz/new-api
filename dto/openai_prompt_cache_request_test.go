package dto

import (
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/require"
)

func TestOpenAIResponsesRequestPreservesPromptCacheFields(t *testing.T) {
	raw := []byte(`{
		"model":"gpt-5.6",
		"input":[{"role":"developer","content":[{"type":"input_text","text":"stable","prompt_cache_breakpoint":{"mode":"explicit"}}]}],
		"prompt_cache_key":"caller-key",
		"prompt_cache_options":{"mode":"explicit","ttl":"30m"},
		"prompt_cache_retention":"24h"
	}`)

	var req OpenAIResponsesRequest
	require.NoError(t, common.Unmarshal(raw, &req))
	encoded, err := common.Marshal(req)
	require.NoError(t, err)
	require.JSONEq(t, string(raw), string(encoded))
}

func TestChatPromptCacheFieldsPreserveExplicitEmptyValues(t *testing.T) {
	raw := []byte(`{
		"model":"gpt-5.6",
		"messages":[{"role":"developer","content":[{"type":"text","text":"stable","prompt_cache_breakpoint":{}}]}],
		"prompt_cache_key":"",
		"prompt_cache_options":{},
		"prompt_cache_retention":null
	}`)

	var req GeneralOpenAIRequest
	require.NoError(t, common.Unmarshal(raw, &req))
	encoded, err := common.Marshal(req)
	require.NoError(t, err)
	var payload map[string]any
	require.NoError(t, common.Unmarshal(encoded, &payload))
	require.Contains(t, payload, "prompt_cache_key")
	require.Equal(t, "", payload["prompt_cache_key"])
	require.Contains(t, payload, "prompt_cache_options")
	require.Equal(t, map[string]any{}, payload["prompt_cache_options"])
	require.Contains(t, payload, "prompt_cache_retention")
	require.Nil(t, payload["prompt_cache_retention"])

	messages, ok := payload["messages"].([]any)
	require.True(t, ok)
	message, ok := messages[0].(map[string]any)
	require.True(t, ok)
	content, ok := message["content"].([]any)
	require.True(t, ok)
	block, ok := content[0].(map[string]any)
	require.True(t, ok)
	require.Equal(t, map[string]any{}, block["prompt_cache_breakpoint"])
}
