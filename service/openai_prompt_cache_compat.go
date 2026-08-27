package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
)

const (
	openAIPromptCacheKeyPrefix = "napi-pc-v1:"
	openAIPromptCacheImplicit  = "implicit"
	openAIPromptCacheExplicit  = "explicit"
)

type OpenAIPromptCacheCompatResult struct {
	Applied      bool
	PrefixTokens int
	Mode         string
	KeyGenerated bool
}

type openAIPromptCachePolicy struct {
	MinimumTokens int
	Explicit      bool
}

type openAIPromptCacheFixedMessage struct {
	Role   string   `json:"role"`
	Blocks []string `json:"blocks"`
}

type openAIPromptCacheDescriptor struct {
	Version   int                             `json:"version"`
	UserID    int                             `json:"user_id"`
	Model     string                          `json:"model"`
	Messages  []openAIPromptCacheFixedMessage `json:"messages"`
	Tools     []dto.ToolCallRequest           `json:"tools,omitempty"`
	Functions any                             `json:"functions,omitempty"`
	Mode      string                          `json:"mode"`
}

func openAIPromptCachePolicyForModel(model string) (openAIPromptCachePolicy, bool) {
	switch strings.TrimSpace(model) {
	case "gpt-5.5":
		return openAIPromptCachePolicy{MinimumTokens: 2048}, true
	case "gpt-5.6", "gpt-5.6-sol", "gpt-5.6-terra", "gpt-5.6-luna":
		return openAIPromptCachePolicy{MinimumTokens: 1024, Explicit: true}, true
	default:
		return openAIPromptCachePolicy{}, false
	}
}

func promptCacheRawFieldProvided(raw json.RawMessage) bool {
	return len(raw) > 0
}

func promptCacheContentHasBreakpoint(content any) bool {
	switch value := content.(type) {
	case []dto.MediaContent:
		for _, part := range value {
			if promptCacheRawFieldProvided(part.PromptCacheBreakpoint) {
				return true
			}
		}
		return false
	case []any:
		for _, item := range value {
			switch part := item.(type) {
			case dto.MediaContent:
				if promptCacheRawFieldProvided(part.PromptCacheBreakpoint) {
					return true
				}
			case map[string]any:
				if _, exists := part["prompt_cache_breakpoint"]; exists {
					return true
				}
			}
		}
		return false
	}

	raw, err := common.Marshal(content)
	if err != nil {
		return false
	}
	var parts []map[string]json.RawMessage
	if err := common.Unmarshal(raw, &parts); err != nil {
		return false
	}
	for _, part := range parts {
		if _, exists := part["prompt_cache_breakpoint"]; exists {
			return true
		}
	}
	return false
}

func promptCacheRequestHasBreakpoint(messages []dto.Message) bool {
	for _, message := range messages {
		if promptCacheContentHasBreakpoint(message.Content) {
			return true
		}
	}
	return false
}

func promptCachePureTextBlocks(content any) ([]string, bool) {
	switch value := content.(type) {
	case string:
		if strings.TrimSpace(value) == "" {
			return nil, false
		}
		return []string{value}, true
	case []dto.MediaContent:
		blocks := make([]string, 0, len(value))
		for _, part := range value {
			if part.Type != dto.ContentTypeText || strings.TrimSpace(part.Text) == "" {
				return nil, false
			}
			blocks = append(blocks, part.Text)
		}
		return blocks, len(blocks) > 0
	case []any:
		blocks := make([]string, 0, len(value))
		for _, item := range value {
			switch part := item.(type) {
			case dto.MediaContent:
				if part.Type != dto.ContentTypeText || strings.TrimSpace(part.Text) == "" {
					return nil, false
				}
				blocks = append(blocks, part.Text)
			case map[string]any:
				contentType, typeOK := part["type"].(string)
				text, textOK := part["text"].(string)
				if !typeOK || contentType != dto.ContentTypeText || !textOK || strings.TrimSpace(text) == "" {
					return nil, false
				}
				blocks = append(blocks, text)
			default:
				return nil, false
			}
		}
		return blocks, len(blocks) > 0
	default:
		return nil, false
	}
}

func extractOpenAIPromptCacheFixedPrefix(messages []dto.Message) ([]openAIPromptCacheFixedMessage, int, bool) {
	fixed := make([]openAIPromptCacheFixedMessage, 0)
	lastFixedIndex := -1
	leading := true
	for index, message := range messages {
		role := strings.TrimSpace(message.Role)
		isFixed := role == "system" || role == "developer"
		if !isFixed {
			leading = false
			continue
		}
		if !leading {
			return nil, -1, false
		}
		blocks, ok := promptCachePureTextBlocks(message.Content)
		if !ok {
			return nil, -1, false
		}
		fixed = append(fixed, openAIPromptCacheFixedMessage{Role: role, Blocks: blocks})
		lastFixedIndex = index
	}
	return fixed, lastFixedIndex, len(fixed) > 0
}

func normalizePromptCacheRawJSON(raw json.RawMessage) (any, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	var value any
	if err := common.Unmarshal(raw, &value); err != nil {
		return nil, err
	}
	return value, nil
}

func countOpenAIPromptCachePrefixTokens(ctx context.Context, model string, messages []openAIPromptCacheFixedMessage, tools []dto.ToolCallRequest, functions json.RawMessage) (int, error) {
	var material strings.Builder
	for _, message := range messages {
		for _, block := range message.Blocks {
			material.WriteString(block)
			material.WriteByte('\n')
		}
	}
	if len(tools) > 0 {
		toolsJSON, err := common.Marshal(tools)
		if err != nil {
			return 0, err
		}
		material.Write(toolsJSON)
	}
	if len(functions) > 0 {
		functionsValue, err := normalizePromptCacheRawJSON(functions)
		if err != nil {
			return 0, err
		}
		functionsJSON, err := common.Marshal(functionsValue)
		if err != nil {
			return 0, err
		}
		material.Write(functionsJSON)
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	tokens := CountTextTokenContext(ctx, material.String(), model)
	if tokens <= 0 {
		if err := ctx.Err(); err != nil {
			return 0, err
		}
		return 0, errors.New("prompt cache token count unavailable")
	}
	return tokens, nil
}

func buildOpenAIPromptCacheKey(userID int, model string, mode string, messages []openAIPromptCacheFixedMessage, tools []dto.ToolCallRequest, functions json.RawMessage) (json.RawMessage, error) {
	functionsValue, err := normalizePromptCacheRawJSON(functions)
	if err != nil {
		return nil, err
	}
	descriptor := openAIPromptCacheDescriptor{
		Version:   1,
		UserID:    userID,
		Model:     model,
		Messages:  messages,
		Tools:     tools,
		Functions: functionsValue,
		Mode:      mode,
	}
	encoded, err := common.Marshal(descriptor)
	if err != nil {
		return nil, err
	}
	digest := sha256.Sum256(encoded)
	return common.Marshal(openAIPromptCacheKeyPrefix + hex.EncodeToString(digest[:]))
}

func setOpenAIPromptCacheBreakpoint(message *dto.Message, blocks []string) error {
	breakpoint, err := common.Marshal(map[string]string{"mode": openAIPromptCacheExplicit})
	if err != nil {
		return err
	}
	content := make([]dto.MediaContent, 0, len(blocks))
	for index, text := range blocks {
		part := dto.MediaContent{Type: dto.ContentTypeText, Text: text}
		if index == len(blocks)-1 {
			part.PromptCacheBreakpoint = breakpoint
		}
		content = append(content, part)
	}
	message.SetMediaContent(content)
	return nil
}

func ApplyOpenAIPromptCacheCompat(ctx context.Context, userID int, billingModel string, request *dto.GeneralOpenAIRequest) OpenAIPromptCacheCompatResult {
	result := OpenAIPromptCacheCompatResult{}
	if request == nil || userID <= 0 {
		return result
	}
	policy, ok := openAIPromptCachePolicyForModel(request.Model)
	if !ok {
		return result
	}
	mode := openAIPromptCacheImplicit
	if policy.Explicit {
		mode = openAIPromptCacheExplicit
	}
	result.Mode = mode

	if _, ok := ratio_setting.GetCacheRatio(billingModel); !ok {
		return result
	}
	if policy.Explicit {
		if _, ok := ratio_setting.GetCreateCacheRatio(billingModel); !ok {
			return result
		}
	}
	if promptCacheRawFieldProvided(request.PromptCacheOptions) ||
		promptCacheRawFieldProvided(request.PromptCacheRetention) ||
		promptCacheRequestHasBreakpoint(request.Messages) {
		return result
	}

	fixed, lastFixedIndex, ok := extractOpenAIPromptCacheFixedPrefix(request.Messages)
	if !ok {
		return result
	}
	prefixTokens, err := countOpenAIPromptCachePrefixTokens(ctx, request.Model, fixed, request.Tools, request.Functions)
	if err != nil {
		return result
	}
	result.PrefixTokens = prefixTokens
	if prefixTokens < policy.MinimumTokens {
		return result
	}

	keyGenerated := !promptCacheRawFieldProvided(request.PromptCacheKey)
	var generatedKey json.RawMessage
	if keyGenerated {
		generatedKey, err = buildOpenAIPromptCacheKey(userID, request.Model, mode, fixed, request.Tools, request.Functions)
		if err != nil {
			return result
		}
	}

	if policy.Explicit {
		options, marshalErr := common.Marshal(map[string]string{"mode": openAIPromptCacheExplicit})
		if marshalErr != nil {
			return result
		}
		lastBlocks := fixed[len(fixed)-1].Blocks
		if err := setOpenAIPromptCacheBreakpoint(&request.Messages[lastFixedIndex], lastBlocks); err != nil {
			return result
		}
		request.PromptCacheOptions = options
	}
	if keyGenerated {
		request.PromptCacheKey = generatedKey
	}
	if !policy.Explicit && !keyGenerated {
		return result
	}

	result.Applied = true
	result.KeyGenerated = keyGenerated
	return result
}
