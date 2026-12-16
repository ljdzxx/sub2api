//go:build unit

package admin

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type transferGroupKeysAdminServiceStub struct {
	service.AdminService
	sourceID int64
	targetID int64
	calls    int
	result   *service.TransferGroupAPIKeysResult
	err      error
}

func (s *transferGroupKeysAdminServiceStub) TransferGroupAPIKeys(_ context.Context, sourceGroupID, targetGroupID int64) (*service.TransferGroupAPIKeysResult, error) {
	s.calls++
	s.sourceID = sourceGroupID
	s.targetID = targetGroupID
	if s.err != nil {
		return nil, s.err
	}
	return s.result, nil
}

func setupTransferGroupKeysRouter(svc service.AdminService) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	h := NewGroupHandler(svc, nil, nil)
	r.POST("/api/v1/admin/groups/:id/transfer-api-keys", h.TransferGroupAPIKeys)
	return r
}

func TestTransferGroupAPIKeysHandler_Success(t *testing.T) {
	svc := &transferGroupKeysAdminServiceStub{
		result: &service.TransferGroupAPIKeysResult{
			MigratedKeys:  5,
			AffectedUsers: 3,
		},
	}
	r := setupTransferGroupKeysRouter(svc)

	req := httptest.NewRequest(http.MethodPost, "/api/v1/admin/groups/12/transfer-api-keys", bytes.NewBufferString(`{"target_group_id":34}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()

	r.ServeHTTP(rec, req)

	require.Equal(t, http.StatusOK, rec.Code)
	require.Equal(t, 1, svc.calls)
	require.Equal(t, int64(12), svc.sourceID)
	require.Equal(t, int64(34), svc.targetID)
	require.Contains(t, rec.Body.String(), `"migrated_keys":5`)
	require.Contains(t, rec.Body.String(), `"affected_users":3`)
}

func TestTransferGroupAPIKeysHandler_InvalidParams(t *testing.T) {
	for _, tc := range []struct {
		name string
		path string
		body string
	}{
		{name: "invalid source id", path: "/api/v1/admin/groups/abc/transfer-api-keys", body: `{"target_group_id":2}`},
		{name: "zero source id", path: "/api/v1/admin/groups/0/transfer-api-keys", body: `{"target_group_id":2}`},
		{name: "missing target_group_id", path: "/api/v1/admin/groups/1/transfer-api-keys", body: `{}`},
		{name: "negative target_group_id", path: "/api/v1/admin/groups/1/transfer-api-keys", body: `{"target_group_id":-1}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc := &transferGroupKeysAdminServiceStub{}
			r := setupTransferGroupKeysRouter(svc)
			req := httptest.NewRequest(http.MethodPost, tc.path, bytes.NewBufferString(tc.body))
			req.Header.Set("Content-Type", "application/json")
			rec := httptest.NewRecorder()

			r.ServeHTTP(rec, req)

			require.Equal(t, http.StatusBadRequest, rec.Code)
			require.Zero(t, svc.calls)
		})
	}
}

func TestTransferGroupAPIKeysHandler_ServiceError(t *testing.T) {
	svc := &transferGroupKeysAdminServiceStub{
		err: infraerrors.BadRequest("GROUP_PLATFORM_MISMATCH", "target group platform must match source group platform"),
	}
	r := setupTransferGroupKeysRouter(svc)

	req := httptest.NewRequest(http.MethodPost, "/api/v1/admin/groups/12/transfer-api-keys", bytes.NewBufferString(`{"target_group_id":34}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()

	r.ServeHTTP(rec, req)

	require.Equal(t, http.StatusBadRequest, rec.Code)
	require.Contains(t, rec.Body.String(), "GROUP_PLATFORM_MISMATCH")
}
