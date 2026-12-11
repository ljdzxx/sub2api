//go:build unit

package admin

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type distillationHandlerStubRepo struct {
	service.DistillationAuditRepository
	accounts []service.ContentModerationExcludedAccount
	logs     []service.DistillationAuditLog
}

func (r *distillationHandlerStubRepo) AggregateUserWindows(_ context.Context, _ service.DistillationWindowQueryParams) ([]service.DistillationUserWindowAggregate, error) {
	return []service.DistillationUserWindowAggregate{}, nil
}

func (r *distillationHandlerStubRepo) ListLogs(_ context.Context, _ service.DistillationAuditLogFilter) ([]service.DistillationAuditLog, *pagination.PaginationResult, error) {
	return r.logs, &pagination.PaginationResult{Total: int64(len(r.logs)), Page: 1, PageSize: 20}, nil
}

func (r *distillationHandlerStubRepo) ListActivePenalties(_ context.Context, _ int) ([]service.DistillationAuditPenalty, error) {
	return []service.DistillationAuditPenalty{}, nil
}

func (r *distillationHandlerStubRepo) ListExpiredThrottlePenalties(_ context.Context, _ time.Time) ([]service.DistillationAuditPenalty, error) {
	return []service.DistillationAuditPenalty{}, nil
}

func (r *distillationHandlerStubRepo) SearchExcludedAccounts(_ context.Context, _ service.ContentModerationAccountSearchFilter) ([]service.ContentModerationExcludedAccount, error) {
	return r.accounts, nil
}

func (r *distillationHandlerStubRepo) ListExcludedAccountsByIDs(_ context.Context, ids []int64) ([]service.ContentModerationExcludedAccount, error) {
	byID := map[int64]service.ContentModerationExcludedAccount{}
	for _, a := range r.accounts {
		byID[a.ID] = a
	}
	out := make([]service.ContentModerationExcludedAccount, 0, len(ids))
	for _, id := range ids {
		if a, ok := byID[id]; ok {
			out = append(out, a)
		}
	}
	return out, nil
}

func TestDistillationAuditHandler_ConfigStatusLogsAndScan(t *testing.T) {
	gin.SetMode(gin.TestMode)

	settingRepo := &moderationAccountsHandlerSettingRepo{values: map[string]string{
		service.SettingKeyRiskControlEnabled: "true",
	}}
	repo := &distillationHandlerStubRepo{
		accounts: []service.ContentModerationExcludedAccount{
			{ID: 19, Name: "OpenAI Pool #19", Platform: "openai", Type: "oauth"},
		},
		logs: []service.DistillationAuditLog{
			{
				ID:             1,
				WindowMinutes:  30,
				UserEmail:      "script@example.com",
				Flagged:        true,
				Action:         service.DistillationAuditActionThrottle,
				RiskLevel:      service.DistillationRiskHigh,
				RiskScore:      75,
				ScoreThreshold: 60,
			},
		},
	}
	svc := service.NewDistillationAuditService(settingRepo, repo, nil, nil, nil, nil, nil)
	h := NewDistillationAuditHandler(svc)

	router := gin.New()
	router.GET("/config", h.GetConfig)
	router.PUT("/config", h.UpdateConfig)
	router.GET("/status", h.GetStatus)
	router.GET("/logs", h.ListLogs)
	router.POST("/scan", h.RunScan)
	router.GET("/accounts/search", h.SearchAccounts)

	// 1. UpdateConfig
	payload := map[string]any{
		"enabled":              true,
		"mode":                 "enforce",
		"window_minutes":       45,
		"min_requests":         80,
		"excluded_account_ids": []int64{19},
	}
	bodyBytes, err := json.Marshal(payload)
	require.NoError(t, err)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPut, "/config", bytes.NewReader(bodyBytes))
	req.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Contains(t, rec.Body.String(), `"window_minutes":45`)
	require.Contains(t, rec.Body.String(), `"OpenAI Pool #19"`)

	// 2. GetStatus
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/status", nil))
	require.Equal(t, http.StatusOK, rec.Code)
	require.Contains(t, rec.Body.String(), `"risk_control_enabled":true`)
	require.Contains(t, rec.Body.String(), `"mode":"enforce"`)

	// 3. ListLogs
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/logs?result=hit", nil))
	require.Equal(t, http.StatusOK, rec.Code)
	require.Contains(t, rec.Body.String(), `"script@example.com"`)

	// 4. RunScan
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/scan", nil))
	require.Equal(t, http.StatusOK, rec.Code)
	require.Contains(t, rec.Body.String(), `"candidates":0`)

	// 5. SearchAccounts
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/accounts/search?all_groups=true&search=19", nil))
	require.Equal(t, http.StatusOK, rec.Code)
	require.Contains(t, rec.Body.String(), `"OpenAI Pool #19"`)
}
