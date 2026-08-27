package relay

import (
	"testing"

	"github.com/QuantumNous/new-api/constant"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/setting/model_setting"
	"github.com/stretchr/testify/require"
)

func TestShouldApplyOpenAIPromptCacheCompatIsOptInAndResponsesAdaptorScoped(t *testing.T) {
	settings := model_setting.GetGlobalSettings()
	original := settings.OpenAIPromptCacheCompatEnabled
	t.Cleanup(func() {
		settings.OpenAIPromptCacheCompatEnabled = original
	})

	openAIInfo := &relaycommon.RelayInfo{ChannelMeta: &relaycommon.ChannelMeta{ApiType: constant.APITypeOpenAI}}
	codexInfo := &relaycommon.RelayInfo{ChannelMeta: &relaycommon.ChannelMeta{ApiType: constant.APITypeCodex}}
	claudeInfo := &relaycommon.RelayInfo{ChannelMeta: &relaycommon.ChannelMeta{ApiType: constant.APITypeAnthropic}}

	settings.OpenAIPromptCacheCompatEnabled = false
	require.False(t, shouldApplyOpenAIPromptCacheCompat(openAIInfo))
	require.False(t, shouldApplyOpenAIPromptCacheCompat(codexInfo))

	settings.OpenAIPromptCacheCompatEnabled = true
	require.True(t, shouldApplyOpenAIPromptCacheCompat(openAIInfo))
	require.True(t, shouldApplyOpenAIPromptCacheCompat(codexInfo))
	require.False(t, shouldApplyOpenAIPromptCacheCompat(claudeInfo))
	require.False(t, shouldApplyOpenAIPromptCacheCompat(nil))
}
