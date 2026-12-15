package service

import (
	"bytes"
	"encoding/json"
	"strings"
)

func (a *Account) geminiNativeModel(requested string) string {
	if a.Type == AccountTypeAPIKey || a.Type == AccountTypeServiceAccount {
		return a.GetMappedModel(requested)
	}
	return requested
}

func isGemini4NativeModel(model string) bool {
	name := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(model)), "models/")
	return strings.HasPrefix(name, "gemini-4-") || strings.HasPrefix(name, "gemini-4.")
}

// PreserveGeminiSignaturesOnBindingMiss 缓存未命中不代表发生了账号切换。
// Antigravity 的非 API Key 账号走独立的 ForwardGemini 路径。
func (a *Account) PreserveGeminiSignaturesOnBindingMiss(model string) bool {
	if a.Platform == PlatformAntigravity && a.Type != AccountTypeAPIKey {
		return false
	}
	return isGemini4NativeModel(a.geminiNativeModel(model))
}

// Gemini 4 原生历史只修补每个模型步骤的首个函数调用，不重排调用或工具结果。
// https://aistudio.google.com/docs/whats-new-gemini-4-neon?generate-content=true
func normalizeGemini4NativeRequest(body []byte) []byte {
	var payload map[string]any
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber() // 工具参数中的大整数不能经 float64 转换。
	if dec.Decode(&payload) != nil || len(bytes.TrimSpace(body[dec.InputOffset():])) != 0 {
		return body
	}
	changed := removeEmptyGeminiContents(payload)
	for _, key := range []string{"generationConfig", "generation_config"} {
		cfg, _ := payload[key].(map[string]any)
		before := len(cfg)
		for _, field := range []string{"temperature", "topP", "top_p", "topK", "top_k", "candidateCount", "candidate_count"} {
			delete(cfg, field)
		}
		changed = changed || len(cfg) != before
	}
	contents, _ := payload["contents"].([]any)
	for _, entry := range contents {
		content, _ := entry.(map[string]any)
		parts, _ := content["parts"].([]any)
		for _, item := range parts {
			part, _ := item.(map[string]any)
			_, camel := part["functionCall"].(map[string]any)
			_, snake := part["function_call"].(map[string]any)
			if !camel && !snake {
				continue
			}
			sig, _ := part["thoughtSignature"].(string)
			alt, _ := part["thought_signature"].(string)
			if strings.TrimSpace(sig) == "" && strings.TrimSpace(alt) == "" {
				key := "thoughtSignature"
				if _, ok := part["thought_signature"]; ok || (snake && part[key] == nil) {
					key = "thought_signature"
				}
				part[key] = geminiDummyThoughtSignature
				changed = true
			}
			break // 同一 Content 的后续并行调用保持原样。
		}
	}
	if !changed {
		return body
	}
	result, err := json.Marshal(payload)
	if err != nil {
		return body
	}
	return result
}
