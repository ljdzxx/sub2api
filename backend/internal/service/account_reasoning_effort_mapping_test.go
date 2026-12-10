//go:build unit

package service

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/openai_compat"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestAccountReasoningEffortMapping(t *testing.T) {
	account := rawChatCompletionsTestAccount()
	account.Credentials[accountReasoningEffortMappingKey] = map[string]any{"low": "medium", "medium": "high", "high": "xhigh"}
	const frame = `{"type":"response.create","reasoning":{"effort":"low"}}`
	body := []byte(frame)
	for _, tc := range []struct {
		name  string
		hooks *OpenAIWSIngressHooks
		want  string
	}{
		{"single lookup", nil, "medium"},
		{"group then account", &OpenAIWSIngressHooks{ReasoningEffortMappings: []ReasoningEffortMapping{{From: "low", To: "high"}}}, "xhigh"},
		{"group ceiling", &OpenAIWSIngressHooks{MaxReasoningEffort: "low"}, "low"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mapped, err := applyOpenAIWSReasoningEffortPolicy(body, tc.hooks, account)
			require.NoError(t, err)
			require.Equal(t, tc.want, gjson.GetBytes(mapped, "reasoning.effort").Str)
			require.Equal(t, frame, string(body))
		})
	}
	_, err := applyOpenAIWSReasoningEffortPolicy(body, &OpenAIWSIngressHooks{MaxReasoningEffort: "low", MaxReasoningEffortOverLimit: "deny"}, account)
	require.True(t, IsReasoningEffortPolicyDenied(err))
	for _, raw := range []string{`{"model":"gpt-5"}`, `{"reasoning":{"effort":"unknown"}}`, `{"reasoning_effort":"minimal"}`} {
		unmapped, err := mapAccountReasoningEffort([]byte(raw), account, "", "", "reasoning.effort")
		require.NoError(t, err)
		require.Equal(t, raw, string(unmapped))
	}
	account.Type = AccountTypeOAuth
	unmapped, err := mapAccountReasoningEffort(body, account, "", "", "reasoning.effort")
	require.NoError(t, err)
	require.Equal(t, body, unmapped)
	require.Error(t, validateAccountReasoningEffortMapping(account.Platform, account.Type, account.Credentials))
	account.Type = AccountTypeAPIKey
	require.NoError(t, validateAccountReasoningEffortMapping(account.Platform, account.Type, account.Credentials))
	for _, invalid := range []any{[]any{"high"}, map[string]any{"high": 1}, map[string]string{"high": "deny"}, map[string]string{"other": "low"}} {
		account.Credentials[accountReasoningEffortMappingKey] = invalid
		require.Error(t, validateAccountReasoningEffortMapping(account.Platform, account.Type, account.Credentials))
	}
}

func TestAccountReasoningEffortMappingRawChat(t *testing.T) {
	const raw = `{"model":"gpt-5.4","messages":[{"role":"user","content":"hello"}],"reasoning_effort":"low"}`
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(raw))
	account := rawChatCompletionsTestAccount()
	account.Extra = map[string]any{openai_compat.ExtraKeyResponsesSupported: false}
	account.Credentials[accountReasoningEffortMappingKey] = map[string]string{"low": "medium", "medium": "high"}
	upstream := &httpUpstreamRecorder{resp: &http.Response{
		StatusCode: http.StatusOK, Header: http.Header{"Content-Type": []string{"application/json"}},
		Body: io.NopCloser(strings.NewReader(`{"id":"c1","choices":[{"message":{"role":"assistant","content":"ok"}}],"usage":{"prompt_tokens":10,"completion_tokens":2}}`)),
	}}
	svc := &OpenAIGatewayService{cfg: rawChatCompletionsTestConfig(), httpUpstream: upstream}
	body := []byte(raw)
	result, err := svc.ForwardAsChatCompletions(context.Background(), c, account, body, "", "")
	require.NoError(t, err)
	require.Equal(t, "medium", gjson.GetBytes(upstream.lastBody, "reasoning_effort").Str)
	require.Equal(t, "medium", optionalStringValue(result.ReasoningEffort))
	require.Equal(t, raw, string(body))
}

func TestAccountDefaultReasoningEffortMapping(t *testing.T) {
	account := rawChatCompletionsTestAccount()
	rules := map[string]string{"-": "medium", "medium": "high"}
	account.Credentials[accountReasoningEffortMappingKey] = rules
	require.NoError(t, validateAccountReasoningEffortMapping(account.Platform, account.Type, account.Credentials))
	for _, tc := range []struct{ name, body, path, want string }{
		{"responses omitted", `{"input":"hi","reasoning":{"summary":"auto"}}`, "reasoning.effort", "medium"},
		{"chat omitted", `{"messages":[]}`, "reasoning_effort", "medium"},
		{"chat none", `{"reasoning_effort":"none"}`, "reasoning_effort", "medium"},
		{"explicit level", `{"reasoning":{"effort":"medium"}}`, "reasoning.effort", "high"},
		{"unknown level", `{"reasoning":{"effort":"auto"}}`, "reasoning.effort", "auto"},
		{"configuration update", `{"input":[{"type":"configuration_update","reasoning":{"effort":"high"}}]}`, "reasoning.effort", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := mapAccountReasoningEffort([]byte(tc.body), account, "", "", tc.path)
			require.NoError(t, err)
			require.Equal(t, tc.want, gjson.GetBytes(got, tc.path).Str)
			if tc.name == "responses omitted" {
				require.Equal(t, "auto", gjson.GetBytes(got, "reasoning.summary").Str)
			}
		})
	}
	rules["none"] = "low"
	frame, err := applyOpenAIWSReasoningEffortPolicy([]byte(`{"type":"response.create","reasoning":{"effort":"none"}}`), nil, account)
	require.NoError(t, err)
	require.Equal(t, "low", gjson.GetBytes(frame, "reasoning.effort").Str)
	frame, err = applyOpenAIWSReasoningEffortPolicy([]byte(`{"type":"response.create"}`), nil, account)
	require.NoError(t, err)
	require.Equal(t, "medium", gjson.GetBytes(frame, "reasoning.effort").Str)
	ctx := WithOpenAIReasoningEffortPolicyForMessages(context.Background(), []byte(`{"messages":[]}`), "low", nil, "downgrade")
	mapped, changed, err := applyMessagesReasoningEffortPolicy(ctx, account, []byte(`{"reasoning_effort":"high"}`), false, "reasoning_effort")
	require.NoError(t, err)
	require.True(t, changed)
	require.Equal(t, "low", gjson.GetBytes(mapped, "reasoning_effort").Str)
	rules["high"] = "-"
	require.Error(t, validateAccountReasoningEffortMapping(account.Platform, account.Type, account.Credentials))
}
