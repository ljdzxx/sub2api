//go:build unit

package handler

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/model"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func newGatewayPassthroughHandler(t *testing.T, rules ...*model.ErrorPassthroughRule) *GatewayHandler {
	t.Helper()
	repo := &errorPassthroughRepoStub{rules: rules}
	return &GatewayHandler{
		errorPassthroughService: service.NewErrorPassthroughService(repo, nil),
	}
}

func TestGatewayCCFailoverExhausted_PassthroughAndDefaultMapping(t *testing.T) {
	gin.SetMode(gin.TestMode)
	upstreamMsg := "输入存在违规内容，移除破甲，逆向等不被支持的功能后开启新对话重试。"
	upstreamBody := []byte(`{"error":{"code":403,"message":"` + upstreamMsg + `"}}`)

	t.Run("default_mapping_maps_403_to_502_and_records_ops_upstream_error", func(t *testing.T) {
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", bytes.NewReader(nil))

		h := &GatewayHandler{}
		h.handleCCFailoverExhausted(c, &service.UpstreamFailoverError{
			StatusCode:   http.StatusForbidden,
			ResponseBody: upstreamBody,
		}, service.PlatformGemini, false)

		require.Equal(t, http.StatusBadGateway, rec.Code)
		require.Equal(t, "upstream_error", gjson.Get(rec.Body.String(), "error.type").String())
		require.Equal(t, "Upstream access forbidden, please contact administrator", gjson.Get(rec.Body.String(), "error.message").String())

		recordedStatus, ok := c.Get(service.OpsUpstreamStatusCodeKey)
		require.True(t, ok)
		require.Equal(t, http.StatusForbidden, recordedStatus)
		recordedMsg, ok := c.Get(service.OpsUpstreamErrorMessageKey)
		require.True(t, ok)
		require.Equal(t, upstreamMsg, recordedMsg)
	})

	t.Run("passthrough_rule_matches_platform_and_returns_upstream_403_message", func(t *testing.T) {
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", bytes.NewReader(nil))

		h := newGatewayPassthroughHandler(t, &model.ErrorPassthroughRule{
			ID:              1,
			Name:            "gemini content violation passthrough",
			Enabled:         true,
			Priority:        0,
			ErrorCodes:      []int{http.StatusForbidden},
			Keywords:        []string{"输入存在违规内容"},
			MatchMode:       model.MatchModeAll,
			Platforms:       []string{model.PlatformGemini},
			PassthroughCode: true,
			PassthroughBody: true,
			SkipMonitoring:  true,
		})

		h.handleCCFailoverExhausted(c, &service.UpstreamFailoverError{
			StatusCode:   http.StatusForbidden,
			ResponseBody: upstreamBody,
		}, service.PlatformGemini, false)

		require.Equal(t, http.StatusForbidden, rec.Code)
		require.Equal(t, "upstream_error", gjson.Get(rec.Body.String(), "error.type").String())
		require.Equal(t, upstreamMsg, gjson.Get(rec.Body.String(), "error.message").String())

		skipVal, exists := c.Get(service.OpsSkipPassthroughKey)
		require.True(t, exists)
		require.Equal(t, true, skipVal)
	})

	t.Run("passthrough_rule_custom_code_and_message_with_streaming_started", func(t *testing.T) {
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", bytes.NewReader(nil))

		customCode := http.StatusUnprocessableEntity
		customMsg := "Content rejected by upstream safety filter"
		h := newGatewayPassthroughHandler(t, &model.ErrorPassthroughRule{
			ID:              2,
			Name:            "custom gemini 403",
			Enabled:         true,
			Priority:        0,
			ErrorCodes:      []int{http.StatusForbidden},
			Keywords:        []string{"违规内容"},
			MatchMode:       model.MatchModeAll,
			Platforms:       []string{model.PlatformGemini},
			PassthroughCode: false,
			ResponseCode:    &customCode,
			PassthroughBody: false,
			CustomMessage:   &customMsg,
		})

		h.handleCCFailoverExhausted(c, &service.UpstreamFailoverError{
			StatusCode:   http.StatusForbidden,
			ResponseBody: upstreamBody,
		}, service.PlatformGemini, true)

		require.Contains(t, rec.Body.String(), `data: {"error":{"type":"upstream_error"`)
		require.Contains(t, rec.Body.String(), customMsg)
		streamErr, ok := service.GetOpsStreamError(c)
		require.True(t, ok)
		require.Equal(t, customCode, streamErr.IntendedStatus)
		require.Equal(t, customMsg, streamErr.Message)
	})

	t.Run("streaming_started_with_forwarded_content_does_not_append_duplicate_error_frame", func(t *testing.T) {
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", bytes.NewReader(nil))

		forwarded := `data: {"error":{"message":"Overloaded","type":"overloaded_error"}}` + "\n\n"
		_, err := c.Writer.Write([]byte(forwarded))
		require.NoError(t, err)

		h := &GatewayHandler{}
		h.handleCCFailoverExhausted(c, &service.UpstreamFailoverError{
			StatusCode:   http.StatusForbidden,
			ResponseBody: upstreamBody,
		}, service.PlatformGemini, true)

		require.Equal(t, forwarded, rec.Body.String())
		streamErr, ok := service.GetOpsStreamError(c)
		require.True(t, ok)
		require.Equal(t, http.StatusBadGateway, streamErr.IntendedStatus)
		require.Equal(t, "upstream_error", streamErr.ErrType)
	})

	t.Run("streaming_started_with_existing_ops_stream_error_preserves_original_marker", func(t *testing.T) {
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", bytes.NewReader(nil))

		forwarded := `data: {"error":{"message":"Overloaded","type":"overloaded_error"}}` + "\n\n"
		_, err := c.Writer.Write([]byte(forwarded))
		require.NoError(t, err)
		service.MarkOpsStreamError(c, "overloaded_error", "Overloaded", http.StatusServiceUnavailable)

		h := &GatewayHandler{}
		h.handleCCFailoverExhausted(c, &service.UpstreamFailoverError{
			StatusCode:   http.StatusForbidden,
			ResponseBody: upstreamBody,
		}, service.PlatformGemini, true)

		require.Equal(t, forwarded, rec.Body.String())
		streamErr, ok := service.GetOpsStreamError(c)
		require.True(t, ok)
		require.Equal(t, "Overloaded", streamErr.Message)
		require.Equal(t, "overloaded_error", streamErr.ErrType)
		require.Equal(t, http.StatusServiceUnavailable, streamErr.IntendedStatus)
	})
}

func TestGatewayResponsesFailoverExhausted_PassthroughAndDefaultMapping(t *testing.T) {
	gin.SetMode(gin.TestMode)
	upstreamMsg := "输入存在违规内容，移除破甲，逆向等不被支持的功能后开启新对话重试。"
	upstreamBody := []byte(`{"error":{"code":403,"message":"` + upstreamMsg + `"}}`)

	t.Run("default_mapping_maps_403_to_502_and_records_ops_upstream_error", func(t *testing.T) {
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", bytes.NewReader(nil))

		h := &GatewayHandler{}
		h.handleResponsesFailoverExhausted(c, &service.UpstreamFailoverError{
			StatusCode:   http.StatusForbidden,
			ResponseBody: upstreamBody,
		}, service.PlatformGemini, false)

		require.Equal(t, http.StatusBadGateway, rec.Code)
		require.Equal(t, "upstream_error", gjson.Get(rec.Body.String(), "error.code").String())
		require.Equal(t, "Upstream access forbidden, please contact administrator", gjson.Get(rec.Body.String(), "error.message").String())

		recordedStatus, ok := c.Get(service.OpsUpstreamStatusCodeKey)
		require.True(t, ok)
		require.Equal(t, http.StatusForbidden, recordedStatus)
		recordedMsg, ok := c.Get(service.OpsUpstreamErrorMessageKey)
		require.True(t, ok)
		require.Equal(t, upstreamMsg, recordedMsg)
	})

	t.Run("passthrough_rule_matches_platform_and_returns_upstream_403_message", func(t *testing.T) {
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", bytes.NewReader(nil))

		h := newGatewayPassthroughHandler(t, &model.ErrorPassthroughRule{
			ID:              1,
			Name:            "gemini content violation passthrough",
			Enabled:         true,
			Priority:        0,
			ErrorCodes:      []int{http.StatusForbidden},
			Keywords:        []string{"输入存在违规内容"},
			MatchMode:       model.MatchModeAll,
			Platforms:       []string{model.PlatformGemini},
			PassthroughCode: true,
			PassthroughBody: true,
			SkipMonitoring:  true,
		})

		h.handleResponsesFailoverExhausted(c, &service.UpstreamFailoverError{
			StatusCode:   http.StatusForbidden,
			ResponseBody: upstreamBody,
		}, service.PlatformGemini, false)

		require.Equal(t, http.StatusForbidden, rec.Code)
		require.Equal(t, "upstream_error", gjson.Get(rec.Body.String(), "error.code").String())
		require.Equal(t, upstreamMsg, gjson.Get(rec.Body.String(), "error.message").String())

		skipVal, exists := c.Get(service.OpsSkipPassthroughKey)
		require.True(t, exists)
		require.Equal(t, true, skipVal)
	})

	t.Run("passthrough_rule_does_not_match_other_platform", func(t *testing.T) {
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", bytes.NewReader(nil))

		h := newGatewayPassthroughHandler(t, &model.ErrorPassthroughRule{
			ID:              1,
			Name:            "openai only rule",
			Enabled:         true,
			Priority:        0,
			ErrorCodes:      []int{http.StatusForbidden},
			Keywords:        []string{"输入存在违规内容"},
			MatchMode:       model.MatchModeAll,
			Platforms:       []string{model.PlatformOpenAI},
			PassthroughCode: true,
			PassthroughBody: true,
		})

		h.handleResponsesFailoverExhausted(c, &service.UpstreamFailoverError{
			StatusCode:   http.StatusForbidden,
			ResponseBody: upstreamBody,
		}, service.PlatformGemini, false)

		require.Equal(t, http.StatusBadGateway, rec.Code)
		require.Equal(t, "upstream_error", gjson.Get(rec.Body.String(), "error.code").String())
		require.Equal(t, "Upstream access forbidden, please contact administrator", gjson.Get(rec.Body.String(), "error.message").String())
	})
}
