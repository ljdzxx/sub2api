//go:build unit

package service

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestGemini4NativeForwardMappedModel(t *testing.T) {
	const input = `{"contents":[
        {"role":"user","parts":[]},
        {"role":"model","parts":[{"text":"plan"},{"functionCall":{"name":"a"},"thoughtSignature":"real"},{"functionCall":{"name":"b"}}]},
        {"role":"user","parts":[{"functionResponse":{"name":"a","response":{"topP":1}}},{"functionResponse":{"name":"b","response":{}}}]},
        {"role":"model","parts":[{"functionCall":{"name":"c"}},{"functionCall":{"name":"d"}}]}
    ],"generationConfig":{"temperature":0.5,"topP":0.8,"topK":30,"candidateCount":1,"maxOutputTokens":400,"thinkingConfig":{"thinkingLevel":"high"}}}`
	for _, tc := range []struct {
		requested, mapped string
		v4                bool
	}{
		{"gemini-3.1-pro-preview-customtools", "gemini-4-neon", true},
		{"gemini-4-neon", "gemini-3.1-pro-preview", false},
		{"gemini-2.5-flash", "gemini-2.5-flash", false},
	} {
		t.Run(tc.mapped, func(t *testing.T) {
			account := geminiSignalTestAccount()
			account.Credentials["model_mapping"] = map[string]any{tc.requested: tc.mapped}
			require.Equal(t, tc.v4, account.PreserveGeminiSignaturesOnBindingMiss(tc.requested))
			upstream := &queuedHTTPUpstreamStub{responses: []*http.Response{{StatusCode: 200, Header: http.Header{"Content-Type": {"text/event-stream"}}, Body: io.NopCloser(strings.NewReader(geminiSignalTestStopSSE))}}}
			svc := &GeminiMessagesCompatService{httpUpstream: upstream, cfg: &config.Config{}}
			c, _ := newAntigravityCompatContext(http.MethodPost, "/v1beta/models/"+tc.requested+":streamGenerateContent", []byte(input))
			_, err := svc.ForwardNative(context.Background(), c, account, tc.requested, "streamGenerateContent", true, []byte(input))
			require.NoError(t, err)
			require.Len(t, upstream.requestBodies, 1)
			sent := gjson.ParseBytes(upstream.requestBodies[0])
			require.Equal(t, "real", sent.Get("contents.0.parts.1.thoughtSignature").String())
			require.JSONEq(t, gjson.Get(input, "contents.2").Raw, sent.Get("contents.1").Raw)
			require.Equal(t, geminiDummyThoughtSignature, sent.Get("contents.2.parts.0.thoughtSignature").String())
			require.Equal(t, !tc.v4, sent.Get("contents.0.parts.2.thoughtSignature").Exists())
			require.Equal(t, !tc.v4, sent.Get("contents.2.parts.1.thoughtSignature").Exists())
			want := gjson.Get(input, "generationConfig").Raw
			if tc.v4 {
				want = `{"maxOutputTokens":400,"thinkingConfig":{"thinkingLevel":"high"}}`
			}
			require.JSONEq(t, want, sent.Get("generationConfig").Raw)
		})
	}
}

func TestGemini4NativeHistory(t *testing.T) {
	untouched := []byte(`{ "contents":[{"role":"model","parts":[{"functionCall":{},"thoughtSignature":"A"},{"functionCall":{}},{"functionCall":{},"thoughtSignature":"B"}]}] }`)
	require.Equal(t, untouched, normalizeGemini4NativeRequest(untouched))
	body := []byte(`{"generation_config":{"top_p":1,"top_k":2,"candidate_count":1,"temperature":0,"max_output_tokens":99},"contents":[{"parts":[{"function_call":{"args":{"id":9007199254740993}},"thought_signature":"A"},{"function_call":{}}]},{"parts":[{"function_call":{}}]}]}`)
	got := normalizeGemini4NativeRequest(body)
	require.Equal(t, got, normalizeGemini4NativeRequest(got))
	require.JSONEq(t, `{"max_output_tokens":99}`, gjson.GetBytes(got, "generation_config").Raw)
	require.Equal(t, "9007199254740993", gjson.GetBytes(got, "contents.0.parts.0.function_call.args.id").Raw)
	require.Equal(t, "A", gjson.GetBytes(got, "contents.0.parts.0.thought_signature").String())
	require.False(t, gjson.GetBytes(got, "contents.0.parts.0.thoughtSignature").Exists())
	require.Equal(t, geminiDummyThoughtSignature, gjson.GetBytes(got, "contents.1.parts.0.thought_signature").String())
}
