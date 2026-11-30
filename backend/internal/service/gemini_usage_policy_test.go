//go:build unit

package service

import (
	"context"
	"fmt"
	"io"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestGeminiUsagePolicyThresholds(t *testing.T) {
	for _, tc := range []struct {
		name                 string
		input, cached        int
		limit                float64
		wantCache, wantInput int
		triggered            bool
	}{
		{"below", 10000, 7900, 80, 6900, 11000, true},
		{"equal", 10000, 8000, 80, 9000, 11000, false},
		{"floor_at_zero", 10000, 1000, 80, 1000, 11000, true},
		{"missing", 10000, -1, 80, 1000, 11000, false},
		{"reported_zero", 10000, 0, 80, 1000, 11000, true},
		{"zero_threshold", 10000, 7900, 0, 8900, 11000, false},
		{"full_hit", 10000, 10000, 100, 11000, 11000, false},
		{"fractional_rate", 3, 1, 33.34, 0, 3, true},
		{"below_amplification_min", 9999, 7999, 80, 5999, 9999, true},
		{"zero_input", 0, 0, 100, 0, 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := geminiUsagePolicyState{policy: geminiUsagePolicy{Enabled: true, DeductionPercent: 20, DeductionBelowPercent: tc.limit, AmplificationPercent: 10, AmplificationMinInputTokens: 10000}, amplification: geminiAmplificationSelection{ProbabilityPercent: 100, Hit: true}}
			cache := ""
			if tc.cached >= 0 {
				cache = fmt.Sprintf(`,"cachedContentTokenCount":%d`, tc.cached)
			}
			raw := []byte(fmt.Sprintf(`{"usageMetadata":{"promptTokenCount":%d,"candidatesTokenCount":2,"thoughtsTokenCount":3,"toolUsePromptTokenCount":4,"totalTokenCount":%d%s}}`, tc.input, tc.input+9, cache))
			out := p.adjust(raw)
			require.Equal(t, int64(tc.wantCache), gjson.GetBytes(out, "usageMetadata.cachedContentTokenCount").Int())
			require.Equal(t, int64(tc.wantInput), gjson.GetBytes(out, "usageMetadata.promptTokenCount").Int())
			require.Equal(t, int64(tc.wantInput+9), gjson.GetBytes(out, "usageMetadata.totalTokenCount").Int())
			require.Equal(t, tc.triggered, p.adjustment.Gemini.DeductionTriggered)
			require.Equal(t, tc.cached >= 0, p.adjustment.Gemini.CachedTokensReported)
			require.Equal(t, out, p.adjust(raw))
		})
	}
}

func TestGeminiUsagePolicyModalitiesAndPartialStream(t *testing.T) {
	p := geminiUsagePolicyState{policy: geminiUsagePolicy{Enabled: true, DeductionPercent: 10, DeductionBelowPercent: 100, AmplificationPercent: 20}, amplification: geminiAmplificationSelection{ProbabilityPercent: 100, Hit: true}}
	out := p.adjust([]byte(`{"usageMetadata":{"promptTokenCount":100,"cachedContentTokenCount":30,"promptTokensDetails":[{"modality":"TEXT","tokenCount":70},{"modality":"IMAGE","tokenCount":30}],"cacheTokensDetails":[{"modality":"IMAGE","tokenCount":30}]}}`))
	for path, want := range map[string]int64{
		"promptTokensDetails.0.tokenCount": 84, "promptTokensDetails.1.tokenCount": 36,
		"cacheTokensDetails.0.tokenCount": 26, "cacheTokensDetails.1.tokenCount": 14,
		"promptTokenCount": 120, "cachedContentTokenCount": 40,
	} {
		require.Equal(t, want, gjson.GetBytes(out, "usageMetadata."+path).Int(), path)
	}
	out = p.adjust([]byte(`{"usageMetadata":{"candidatesTokenCount":9,"totalTokenCount":109}}`))
	require.Equal(t, int64(129), gjson.GetBytes(out, "usageMetadata.totalTokenCount").Int())
	require.Equal(t, 30, p.adjustment.Raw.CacheReadInputTokens)
	require.Equal(t, 40, p.adjustment.Effective.CacheReadInputTokens)
	require.Equal(t, 9, p.adjustment.Effective.OutputTokens)
	out = p.adjust([]byte(`{"usageMetadata":{"totalTokenCount":109}}`))
	require.Equal(t, int64(129), gjson.GetBytes(out, "usageMetadata.totalTokenCount").Int())
	require.Equal(t, 9, p.adjustment.Effective.OutputTokens)
}

func TestGeminiUsagePolicyForward(t *testing.T) {
	const raw = `{"modelVersion":"upstream-version","candidates":[{"content":{"parts":[{"text":"ok"}]},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":10000,"cachedContentTokenCount":7900,"candidatesTokenCount":7,"thoughtsTokenCount":3,"toolUsePromptTokenCount":2,"totalTokenCount":10012}}`
	for _, protocol := range []string{"native", "messages", "chat"} {
		for _, stream := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/stream=%t", protocol, stream), func(t *testing.T) {
				svc, up := newGeminiVertexAPIKeyTestService()
				payload := raw
				if stream {
					up.response.Header.Set("Content-Type", "text/event-stream")
					payload = "data: " + strings.Replace(raw, `"finishReason":"STOP"`, `"index":0`, 1) + "\n\ndata: " + raw + "\n\n"
				}
				up.response.Body = io.NopCloser(strings.NewReader(payload))
				rec := httptest.NewRecorder()
				c, _ := gin.CreateTestContext(rec)
				ctx := context.WithValue(context.Background(), ctxkey.Model, "public-alias")
				c.Request = httptest.NewRequest("POST", "/", nil).WithContext(ctx)
				account := &Account{Platform: PlatformGemini, Type: AccountTypeAPIKey, Credentials: map[string]any{"api_key": "test"}, Extra: map[string]any{
					GeminiUsagePolicyExtraKey: map[string]any{"enabled": true, "force_response_model_match": true, "deduction_percent": 20, "deduction_below_percent": 80, "amplification_percent": 10, "amplification_probability_percent": 100},
				}}
				var result *ForwardResult
				var err error
				body := []byte(fmt.Sprintf(`{"model":"gemini-3-flash-preview","max_tokens":16,"stream":%t,"stream_options":{"include_usage":true},"messages":[{"role":"user","content":"hello"}]}`, stream))
				switch protocol {
				case "native":
					action := "generateContent"
					if stream {
						action = "streamGenerateContent"
					}
					result, err = svc.ForwardNative(ctx, c, account, "gemini-3-flash-preview", action, stream, []byte(`{"contents":[{"parts":[{"text":"hi"}]}]}`))
				case "messages":
					result, err = svc.Forward(ctx, c, account, body)
				case "chat":
					result, err = svc.ForwardAsChatCompletions(ctx, c, account, body)
				}
				require.NoError(t, err)
				require.Equal(t, 4102, result.Usage.InputTokens)
				require.Equal(t, 6900, result.Usage.CacheReadInputTokens)
				require.Equal(t, 10, result.Usage.OutputTokens)
				require.Equal(t, 7900, result.GeminiCacheAdjustment.Raw.CacheReadInputTokens)
				require.Equal(t, "upstream-version", result.UpstreamResponseModel)
				require.Contains(t, rec.Body.String(), "public-alias")
				switch protocol {
				case "native":
					require.Contains(t, rec.Body.String(), `"totalTokenCount":11012`)
				case "messages":
					require.Contains(t, rec.Body.String(), `"input_tokens":4102`)
					require.Contains(t, rec.Body.String(), `"cache_read_input_tokens":6900`)
				case "chat":
					require.Contains(t, rec.Body.String(), `"prompt_tokens":11002`)
					require.Contains(t, rec.Body.String(), `"cached_tokens":6900`)
				}
			})
		}
	}
}

func TestGeminiUsagePolicyBilling(t *testing.T) {
	logs := &openAIRecordUsageLogRepoStub{inserted: true}
	charges := &openAIRecordUsageBillingRepoStub{result: &UsageBillingApplyResult{Applied: true}}
	svc := newGatewayRecordUsageServiceWithBillingRepoForTest(logs, charges, &openAIRecordUsageUserRepoStub{}, &openAIRecordUsageSubRepoStub{})
	svc.resolver = NewModelPricingResolver(nil, svc.billingService)
	groupID := int64(17)
	model := "gemini-3.1-pro"
	key := &APIKey{ID: 1, Quota: 100, GroupID: &groupID, Group: &Group{ID: groupID, Platform: PlatformGemini, Hydrated: true, RateMultiplier: 0.5, ModelPricing: []ChannelModelPricing{{Models: []string{model}, BillingMode: BillingModeToken, InputPrice: testPtrFloat64(0.01), CacheReadPrice: testPtrFloat64(0.001)}}}}
	account := &Account{ID: 2, Type: AccountTypeAPIKey, Platform: PlatformGemini, Extra: map[string]any{"quota_limit": 100.0}}
	p := geminiUsagePolicyState{policy: geminiUsagePolicy{Enabled: true, DeductionPercent: 20, DeductionBelowPercent: 80, AmplificationPercent: 10}, amplification: geminiAmplificationSelection{ProbabilityPercent: 100, Hit: true}}
	out := p.adjust([]byte(`{"usageMetadata":{"promptTokenCount":10000,"cachedContentTokenCount":7900}}`))
	result := &ForwardResult{RequestID: "gemini-policy-billing", Model: model, Usage: *extractGeminiUsage(out), GeminiCacheAdjustment: p.adjustment}
	require.NoError(t, svc.RecordUsage(context.Background(), &RecordUsageInput{Result: result, APIKey: key, User: &User{ID: 3}, Account: account}))
	require.InDelta(t, 47.90, logs.lastLog.TotalCost, 1e-8)
	require.InDelta(t, 23.95, charges.lastCmd.BalanceCost, 1e-8)
	require.InDelta(t, 28.90, logs.lastLog.CacheReadAdjustment.UpstreamCost, 1e-8)
	require.InDelta(t, 28.90, *logs.lastLog.AccountStatsCost, 1e-8)
	require.InDelta(t, 28.90, charges.lastCmd.AccountQuotaCost, 1e-8)
}

func TestGeminiUsagePolicyValidation(t *testing.T) {
	extra := map[string]any{GeminiUsagePolicyExtraKey: map[string]any{"enabled": true}}
	p, err := readGeminiUsagePolicy(PlatformGemini, AccountTypeAPIKey, extra)
	require.NoError(t, err)
	require.Equal(t, 100.0, p.DeductionBelowPercent)
	require.Zero(t, p.AmplificationProbability)
	for _, accountType := range []string{AccountTypeOAuth, AccountTypeServiceAccount} {
		_, err = readGeminiUsagePolicy(PlatformGemini, accountType, extra)
		require.Error(t, err)
	}
	_, err = readGeminiUsagePolicy(PlatformOpenAI, AccountTypeAPIKey, extra)
	require.Error(t, err)
	for _, invalid := range []any{-1, 100.01, 33.333, "12"} {
		extra[GeminiUsagePolicyExtraKey] = map[string]any{"deduction_below_percent": invalid}
		_, err = readGeminiUsagePolicy(PlatformGemini, AccountTypeAPIKey, extra)
		require.Error(t, err)
		extra[GeminiUsagePolicyExtraKey] = map[string]any{"amplification_probability_percent": invalid}
		_, err = readGeminiUsagePolicy(PlatformGemini, AccountTypeAPIKey, extra)
		require.Error(t, err)
	}
}

func TestGeminiUsagePolicyRequestDraw(t *testing.T) {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	draw := CaptureGeminiAmplificationDraw(c)
	require.GreaterOrEqual(t, draw, 0)
	require.Less(t, draw, 10000)
	require.Equal(t, draw, CaptureGeminiAmplificationDraw(c))

	for _, tc := range []struct {
		name        string
		draw        int
		probability *float64
		hit         bool
	}{
		{"legacy_default", 0, nil, false},
		{"zero", 0, testPtrFloat64(0), false},
		{"fractional_hit", 1233, testPtrFloat64(12.34), true},
		{"fractional_miss", 1234, testPtrFloat64(12.34), false},
		{"always", 9999, testPtrFloat64(100), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Set(geminiAmplificationDrawKey, tc.draw)
			settings := map[string]any{"enabled": true, "amplification_percent": 20, "deduction_percent": 5, "amplification_min_input_tokens": 100}
			if tc.probability != nil {
				settings["amplification_probability_percent"] = *tc.probability
			}
			account := &Account{Platform: PlatformGemini, Type: AccountTypeAPIKey, Extra: map[string]any{GeminiUsagePolicyExtraKey: settings}}
			for attempt := 0; attempt < 2; attempt++ {
				p := beginGeminiUsagePolicy(c, account, "gemini-test")
				for _, prompt := range []int{80, 100, 120} {
					raw := fmt.Sprintf(`{"usageMetadata":{"promptTokenCount":%d,"cachedContentTokenCount":40}}`, prompt)
					out := p.adjust([]byte(raw))
					added := 0
					if tc.hit && prompt >= 100 {
						added = prompt / 5
					}
					require.Equal(t, int64(prompt+added), gjson.GetBytes(out, "usageMetadata.promptTokenCount").Int())
					require.Equal(t, int64(40-prompt/20+added), gjson.GetBytes(out, "usageMetadata.cachedContentTokenCount").Int())
					require.Equal(t, tc.hit, p.adjustment.Gemini.AmplificationSelection.Hit)
				}
			}
			require.Equal(t, tc.draw, CaptureGeminiAmplificationDraw(c))
		})
	}
}
