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
	accounts       []service.ContentModerationExcludedAccount
	users          []service.DistillationUserSummary
	logs           []service.DistillationAuditLog
	deletedFPUser  int64
	deletedFPValue string
}

func (r *distillationHandlerStubRepo) UpsertTrafficBuckets(_ context.Context, _ []service.DistillationTrafficBucketDelta) error {
	return nil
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

func (r *distillationHandlerStubRepo) ListActiveFingerprintPenalties(_ context.Context, _ time.Time, _ int) ([]service.DistillationFingerprintPenalty, error) {
	return []service.DistillationFingerprintPenalty{}, nil
}

func (r *distillationHandlerStubRepo) DeleteExpiredFingerprintPenalties(_ context.Context, _ time.Time) (int64, error) {
	return 0, nil
}

func (r *distillationHandlerStubRepo) DeleteFingerprintPenalty(_ context.Context, userID int64, fingerprint string) error {
	r.deletedFPUser = userID
	r.deletedFPValue = fingerprint
	return nil
}

func (r *distillationHandlerStubRepo) DeleteFingerprintPenaltiesByUser(_ context.Context, _ int64) (int, error) {
	return 0, nil
}

func (r *distillationHandlerStubRepo) SearchUsers(_ context.Context, _ string, _ int) ([]service.DistillationUserSummary, error) {
	return r.users, nil
}

func (r *distillationHandlerStubRepo) ListUsersByIDs(_ context.Context, ids []int64) ([]service.DistillationUserSummary, error) {
	byID := map[int64]service.DistillationUserSummary{}
	for _, u := range r.users {
		byID[u.ID] = u
	}
	out := make([]service.DistillationUserSummary, 0, len(ids))
	for _, id := range ids {
		if u, ok := byID[id]; ok {
			out = append(out, u)
		}
	}
	return out, nil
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
		users: []service.DistillationUserSummary{
			{ID: 501, Email: "vip-exempt@example.com", Status: "active"},
			{ID: 601, Email: "relay-hub@example.com", Status: "active"},
		},
		logs: []service.DistillationAuditLog{
			{
				ID:                1,
				WindowMinutes:     30,
				UserEmail:         "script@example.com",
				ClientFingerprint: "tpl:1122334455667788",
				FingerprintSource: service.DistillationFPSourceTemplate,
				Flagged:           true,
				Action:            service.DistillationAuditActionFPThrottle,
				RiskLevel:         service.DistillationRiskHigh,
				RiskScore:         75,
				ScoreThreshold:    60,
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
	router.GET("/users/search", h.SearchUsers)
	router.POST("/users/:user_id/restore", h.RestoreUser)

	// 1. UpdateConfig (including allowlist_user_ids and relay_user_ids)
	payload := map[string]any{
		"enabled":              true,
		"mode":                 "enforce",
		"window_minutes":       45,
		"min_requests":         80,
		"excluded_account_ids": []int64{19},
		"allowlist_user_ids":   []int64{501},
		"relay_user_ids":       []int64{601},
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
	require.Contains(t, rec.Body.String(), `"vip-exempt@example.com"`)
	require.Contains(t, rec.Body.String(), `"relay-hub@example.com"`)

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
	require.Contains(t, rec.Body.String(), `"tpl:1122334455667788"`)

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

	// 6. SearchUsers
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/users/search?search=relay", nil))
	require.Equal(t, http.StatusOK, rec.Code)
	require.Contains(t, rec.Body.String(), `"relay-hub@example.com"`)

	// 7. RestoreUser single sub-fingerprint
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/users/601/restore?fingerprint=tpl:1122334455667788", nil))
	require.Equal(t, http.StatusOK, rec.Code)
	require.Equal(t, int64(601), repo.deletedFPUser)
	require.Equal(t, "tpl:1122334455667788", repo.deletedFPValue)
}
