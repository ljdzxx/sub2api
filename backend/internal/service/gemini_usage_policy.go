package service

import (
	"bytes"
	"encoding/json"
	"math"
	"math/rand/v2"

	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

const GeminiUsagePolicyExtraKey = "gemini_experimental_usage_policy"
const geminiAmplificationDrawKey = "gemini_cache_amplification_draw"

// CaptureGeminiAmplificationDraw samples once before routing. A retry or
// failover uses the same draw with the selected account's probability.
func CaptureGeminiAmplificationDraw(c *gin.Context) int {
	if draw, exists := c.Get(geminiAmplificationDrawKey); exists {
		return draw.(int)
	}
	draw := rand.IntN(10000)
	c.Set(geminiAmplificationDrawKey, draw)
	return draw
}

type geminiUsagePolicy struct {
	Enabled                     bool    `json:"enabled"`
	ForceResponseModelMatch     bool    `json:"force_response_model_match"`
	DeductionPercent            float64 `json:"deduction_percent"`
	DeductionBelowPercent       float64 `json:"deduction_below_percent"`
	AmplificationPercent        float64 `json:"amplification_percent"`
	AmplificationProbability    float64 `json:"amplification_probability_percent"`
	AmplificationMinInputTokens int64   `json:"amplification_min_input_tokens"`
}

func readGeminiUsagePolicy(platform, accountType string, extra map[string]any) (geminiUsagePolicy, error) {
	value, exists := extra[GeminiUsagePolicyExtraKey]
	if !exists {
		return geminiUsagePolicy{}, nil
	}
	if platform != PlatformGemini || accountType != AccountTypeAPIKey {
		return geminiUsagePolicy{}, infraerrors.BadRequest("INVALID_GEMINI_USAGE_POLICY", "Gemini usage policy requires a Gemini API key account")
	}
	p := geminiUsagePolicy{DeductionBelowPercent: 100}
	data, err := json.Marshal(value)
	if err == nil && len(data) > 0 && data[0] == '{' {
		dec := json.NewDecoder(bytes.NewReader(data))
		dec.DisallowUnknownFields()
		if dec.Decode(&p) == nil && validCacheReadPercent(p.DeductionPercent) && validCacheReadPercent(p.DeductionBelowPercent) && validCacheReadPercent(p.AmplificationPercent) && validCacheReadPercent(p.AmplificationProbability) && p.AmplificationMinInputTokens >= 0 {
			return p, nil
		}
	}
	return geminiUsagePolicy{}, infraerrors.BadRequest("INVALID_GEMINI_USAGE_POLICY", "invalid Gemini usage policy: percentages require 0-100 and up to two decimals; minimum input must be a nonnegative integer")
}

type geminiAmplificationSelection struct {
	ProbabilityPercent float64 `json:"probability_percent"`
	Hit                bool    `json:"hit"`
}

type GeminiCacheReadAudit struct {
	AmplificationSelection *geminiAmplificationSelection `json:"amplification_selection,omitempty"`
	ToolUsePromptTokens    int                           `json:"tool_use_prompt_tokens,omitempty"`
	CachedTokensReported   bool                          `json:"cached_tokens_reported"`
	DeductionBelowPercent  float64                       `json:"deduction_below_percent"`
	DeductionTriggered     bool                          `json:"deduction_triggered"`
}

// Each upstream attempt owns a new state. SSE frames are cumulative snapshots.
type geminiUsagePolicyState struct {
	amplification geminiAmplificationSelection
	policy        geminiUsagePolicy
	clientModel   string
	adjustment    *CacheReadAdjustment
}

func beginGeminiUsagePolicy(c *gin.Context, account *Account, model string) *geminiUsagePolicyState {
	p, _ := readGeminiUsagePolicy(account.Platform, account.Type, account.Extra)
	state := &geminiUsagePolicyState{clientModel: model}
	if p.Enabled {
		state.policy = p
		state.amplification = geminiAmplificationSelection{
			ProbabilityPercent: p.AmplificationProbability,
			Hit:                CaptureGeminiAmplificationDraw(c) < int(math.Round(p.AmplificationProbability*100)),
		}
		if p.ForceResponseModelMatch && c.Request != nil {
			ctx := c.Request.Context()
			if name, ok := RequestedPublicModelFromContext(ctx); ok {
				state.clientModel = name
			} else if name, ok := ctx.Value(ctxkey.Model).(string); ok && name != "" {
				state.clientModel = name
			}
		}
	}
	c.Set(GeminiUsagePolicyExtraKey, state)
	return state
}

func geminiPolicyState(c *gin.Context) *geminiUsagePolicyState {
	v, _ := c.Get(GeminiUsagePolicyExtraKey)
	s, _ := v.(*geminiUsagePolicyState)
	return s
}

func (s *geminiUsagePolicyState) adjust(data []byte) []byte {
	if s == nil || !s.policy.Enabled {
		return data
	}
	p := s.policy
	if p.ForceResponseModelMatch && s.clientModel != "" && (gjson.GetBytes(data, "modelVersion").Exists() || gjson.GetBytes(data, "candidates").IsArray() || gjson.GetBytes(data, "usageMetadata").IsObject()) {
		data, _ = sjson.SetBytes(data, "modelVersion", s.clientModel)
	}
	if p.DeductionPercent == 0 && p.AmplificationPercent == 0 {
		return data
	}
	meta := gjson.GetBytes(data, "usageMetadata")
	prompt, cache := meta.Get("promptTokenCount"), meta.Get("cachedContentTokenCount")
	// Some final SSE frames report only output counters. Reuse the last raw
	// input snapshot so the final response and billing retain the same input.
	if prompt.Type == gjson.Null && s.adjustment != nil && extractGeminiUsage(data) == nil {
		if n := meta.Get("totalTokenCount"); n.Type == gjson.Number {
			added := s.adjustment.Effective.InputTokens - s.adjustment.Raw.InputTokens
			data, _ = sjson.SetBytes(data, "usageMetadata.totalTokenCount", saturatingAddNonNegative(int(n.Int()), added))
		}
		return data
	}
	if prompt.Type == gjson.Null && s.adjustment != nil && (meta.Get("candidatesTokenCount").Exists() || meta.Get("thoughtsTokenCount").Exists()) {
		data, _ = sjson.SetBytes(data, "usageMetadata.promptTokenCount", s.adjustment.Raw.InputTokens)
		if s.adjustment.Gemini.ToolUsePromptTokens > 0 && !meta.Get("toolUsePromptTokenCount").Exists() {
			data, _ = sjson.SetBytes(data, "usageMetadata.toolUsePromptTokenCount", s.adjustment.Gemini.ToolUsePromptTokens)
		}
		if cache.Type == gjson.Null && s.adjustment.Gemini.CachedTokensReported {
			data, _ = sjson.SetBytes(data, "usageMetadata.cachedContentTokenCount", s.adjustment.Raw.CacheReadInputTokens)
		}
		meta = gjson.GetBytes(data, "usageMetadata")
		prompt, cache = meta.Get("promptTokenCount"), meta.Get("cachedContentTokenCount")
	}
	if prompt.Type != gjson.Number || prompt.Int() < 0 {
		if extractGeminiUsage(data) != nil {
			s.adjustment = nil
		}
		return data
	}
	total := int(prompt.Int())
	reported := cache.Type == gjson.Number
	cached := int(cache.Int())
	if (cache.Type != gjson.Null && !reported) || cached < 0 || cached > total {
		s.adjustment = nil
		return data
	}
	u := extractGeminiUsage(data)
	raw := OpenAIUsage{InputTokens: total, CacheReadInputTokens: cached, OutputTokens: u.OutputTokens, ImageOutputTokens: u.ImageOutputTokens}
	// C/T < threshold iff C < ceil(T * thresholdBP / 10000).
	bp := int(math.Round(p.DeductionBelowPercent * 100))
	limit := total/10000*bp + ((total%10000)*bp+9999)/10000
	triggered := reported && p.DeductionPercent > 0 && cached < limit
	afterDeduction := raw
	if triggered {
		afterDeduction = DeductOpenAICacheRead(raw, p.DeductionPercent)
	}
	effective := afterDeduction
	if s.amplification.Hit {
		effective = AmplifyOpenAICacheRead(afterDeduction, p.AmplificationPercent, p.AmplificationMinInputTokens)
	}
	s.adjustment = &CacheReadAdjustment{
		Version: 3, Percent: p.DeductionPercent, AmplificationPercent: p.AmplificationPercent,
		AmplificationMinInputTokens: p.AmplificationMinInputTokens, Raw: raw, Effective: effective,
		Gemini: &GeminiCacheReadAudit{AmplificationSelection: &s.amplification, CachedTokensReported: reported, DeductionBelowPercent: p.DeductionBelowPercent, DeductionTriggered: triggered, ToolUsePromptTokens: max(0, int(meta.Get("toolUsePromptTokenCount").Int()))},
	}
	added := effective.InputTokens - total
	if added > 0 {
		data, _ = sjson.SetBytes(data, "usageMetadata.promptTokenCount", effective.InputTokens)
		if n := meta.Get("totalTokenCount"); n.Type == gjson.Number {
			data, _ = sjson.SetBytes(data, "usageMetadata.totalTokenCount", saturatingAddNonNegative(int(n.Int()), added))
		}
	}
	if effective.CacheReadInputTokens != cached {
		data, _ = sjson.SetBytes(data, "usageMetadata.cachedContentTokenCount", effective.CacheReadInputTokens)
	}
	if added > 0 || afterDeduction.CacheReadInputTokens != cached {
		data = adjustGeminiModalities(data, meta, total, cached, afterDeduction.CacheReadInputTokens, added)
	}
	return data
}

// Gemini reports tool prompts outside promptTokenCount. Compatible protocols
// bill them as ordinary input, but they never enter the cache-rate denominator.
func (s *geminiUsagePolicyState) usage(data []byte) *ClaudeUsage {
	u := extractGeminiUsage(data)
	if u != nil && s != nil && s.adjustment != nil {
		u.InputTokens = saturatingAddNonNegative(u.InputTokens, s.adjustment.Gemini.ToolUsePromptTokens)
	}
	return u
}

type geminiModalityCount struct {
	Modality   string `json:"modality"`
	TokenCount int    `json:"tokenCount"`
}

func distributeGeminiModalities(details gjson.Result, before, after int) ([]geminiModalityCount, bool) {
	if !details.IsArray() {
		return nil, false
	}
	var rows []geminiModalityCount
	if json.Unmarshal([]byte(details.Raw), &rows) != nil {
		return nil, false
	}
	sum, allocated := 0, 0
	for i, row := range rows {
		if row.Modality == "" || row.TokenCount < 0 || row.TokenCount > before-sum {
			return nil, false
		}
		sum += row.TokenCount
		next := proportionalCacheTokens(sum, after, before)
		rows[i].TokenCount = next - allocated
		allocated = next
	}
	return rows, sum == before && allocated == after
}

func adjustGeminiModalities(data []byte, meta gjson.Result, total, cached, retained, added int) []byte {
	// Assign each synthetic cache token to the same modality in both input and cache.
	promptDetails := meta.Get("promptTokensDetails")
	increments, known := distributeGeminiModalities(promptDetails, total, added)
	if added > 0 && promptDetails.Exists() {
		if known {
			rows, _ := distributeGeminiModalities(promptDetails, total, total)
			for i := range rows {
				rows[i].TokenCount += increments[i].TokenCount
			}
			data, _ = sjson.SetBytes(data, "usageMetadata.promptTokensDetails", rows)
		} else {
			data, _ = sjson.DeleteBytes(data, "usageMetadata.promptTokensDetails")
		}
	}
	cacheDetails := meta.Get("cacheTokensDetails")
	if cacheDetails.Exists() {
		rows, ok := distributeGeminiModalities(cacheDetails, cached, retained)
		if !ok || (added > 0 && !known) {
			data, _ = sjson.DeleteBytes(data, "usageMetadata.cacheTokensDetails")
			return data
		}
		for _, inc := range increments {
			if inc.TokenCount == 0 {
				continue
			}
			idx := -1
			for i, row := range rows {
				if row.Modality == inc.Modality {
					idx = i
					break
				}
			}
			if idx >= 0 {
				rows[idx].TokenCount += inc.TokenCount
			} else {
				rows = append(rows, inc)
			}
		}
		data, _ = sjson.SetBytes(data, "usageMetadata.cacheTokensDetails", rows)
	}
	return data
}
