package handler

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

type alphaSearchUpstream struct {
	service.HTTPUpstream
	successAccount int64
	calls          []int64
	model          string
}

const alphaSearchSuccess = `{"output":"search result"}`

func alphaSearchRejection(accountID int64) string {
	return fmt.Sprintf(`{ "error": {"message": "rejected by %d"} }`+"\n", accountID)
}

func (u *alphaSearchUpstream) Do(req *http.Request, _ string, accountID int64, _ int) (*http.Response, error) {
	u.calls = append(u.calls, accountID)
	bodyBytes, err := io.ReadAll(req.Body)
	if err != nil {
		return nil, err
	}
	u.model = gjson.GetBytes(bodyBytes, "model").String()
	status, contentType, body := http.StatusBadRequest, "application/problem+json", alphaSearchRejection(accountID)
	if accountID == u.successAccount {
		status, contentType, body = http.StatusOK, "application/json", alphaSearchSuccess
	}
	return &http.Response{
		StatusCode: status,
		Header:     http.Header{"Content-Type": {contentType}},
		Body:       io.NopCloser(strings.NewReader(body)),
	}, nil
}

func TestAlphaSearchBadRequestFailover(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, tc := range []struct {
		name           string
		accountCount   int
		successAccount int64
		maxSwitches    int
		firstType      string
		wantCalls      []int64
		wantStatus     int
		wantBody       string
	}{
		{"next account succeeds", 2, 2, 2, service.AccountTypeAPIKey, []int64{1, 2}, http.StatusOK, alphaSearchSuccess},
		{"single account", 1, 0, 2, service.AccountTypeAPIKey, []int64{1}, http.StatusBadRequest, alphaSearchRejection(1)},
		{"all accounts reject", 2, 0, 3, service.AccountTypeAPIKey, []int64{1, 2}, http.StatusBadRequest, alphaSearchRejection(2)},
		{"switch limit", 3, 3, 1, service.AccountTypeAPIKey, []int64{1, 2}, http.StatusBadRequest, alphaSearchRejection(2)},
		{"oauth passes through", 2, 2, 2, service.AccountTypeOAuth, []int64{1}, http.StatusBadRequest, alphaSearchRejection(1)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo := &openAIWSFailoverHandlerAccountRepoStub{}
			for i := 1; i <= tc.accountCount; i++ {
				account := newPinnedCodexAccount(int64(i), service.StatusActive, true, false)
				account.Concurrency = 0
				account.Credentials["pool_mode"] = true
				account.Credentials["pool_mode_retry_status_codes"] = []any{400}
				repo.accounts = append(repo.accounts, account)
			}
			if tc.firstType == service.AccountTypeOAuth {
				repo.accounts[0].Type = tc.firstType
				repo.accounts[0].Credentials = map[string]any{"access_token": "oauth-token", "chatgpt_account_id": "chatgpt-account"}
			}
			cfg := &config.Config{RunMode: config.RunModeSimple}
			upstream := &alphaSearchUpstream{successAccount: tc.successAccount}
			usage := &openAIWSUsageHandlerUsageLogRepoStub{created: make(chan *service.UsageLog, 4)}
			billing := service.NewBillingCacheService(nil, nil, nil, nil, nil, nil, cfg, nil)
			t.Cleanup(billing.Stop)
			gateway := service.NewOpenAIGatewayService(repo, usage, nil, nil, nil, nil, nil, cfg,
				nil, nil, service.NewBillingService(cfg, nil), service.NewRateLimitService(repo, nil, cfg, nil, nil), billing, upstream,
				&service.DeferredService{}, nil, nil, nil, nil, nil, nil, nil)
			h := NewOpenAIGatewayHandler(gateway, service.NewConcurrencyService(nil), billing, &service.APIKeyService{}, nil, nil, nil, nil, cfg)
			h.maxAccountSwitches = tc.maxSwitches
			rec := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(rec)
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/alpha/search", strings.NewReader(`{"model":"gpt-5.6-sol","commands":{"search_query":[{"q":"news"}]}}`))
			group := &service.Group{ID: 42, Platform: service.PlatformOpenAI}
			c.Set(string(middleware.ContextKeyAPIKey), &service.APIKey{ID: 1, GroupID: &group.ID, Group: group, User: &service.User{ID: 2}})
			c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 2})

			h.AlphaSearch(c)

			require.Equal(t, tc.wantCalls, upstream.calls)
			require.Equal(t, tc.wantStatus, rec.Code)
			require.Equal(t, tc.wantBody, rec.Body.String())
			require.Empty(t, repo.rateLimitedIDs)
			if tc.wantStatus == http.StatusOK {
				require.Len(t, usage.created, 1)
				require.Equal(t, tc.successAccount, (<-usage.created).AccountID)
				require.Equal(t, "application/json", rec.Header().Get("Content-Type"))
			} else {
				require.Empty(t, usage.created)
				require.Equal(t, "application/problem+json", rec.Header().Get("Content-Type"))
			}
		})
	}
}

type mappedModelAccountRepo struct {
	openAIWSFailoverHandlerAccountRepoStub
}

func (r *mappedModelAccountRepo) ListModelAvailabilityCandidates(context.Context, *int64, []string, bool) ([]service.Account, error) {
	return r.accounts, nil
}

func TestOpenAIChannelMappedAccountSelection(t *testing.T) {
	gin.SetMode(gin.TestMode)
	const search = `{"model":"gpt-5.6-sol","commands":{"search_query":[{"q":"news"}]}}`
	for _, tc := range []struct {
		name, path, body string
		handle           func(*OpenAIGatewayHandler, *gin.Context)
		status           int
	}{
		{"search mapped only", "/v1/alpha/search", search, (*OpenAIGatewayHandler).AlphaSearch, 200},
		{"search unsupported", "/v1/alpha/search", search, (*OpenAIGatewayHandler).AlphaSearch, 404},
		{"search busy", "/v1/alpha/search", search, (*OpenAIGatewayHandler).AlphaSearch, 503},
		{"responses busy", "/v1/responses", `{"model":"gpt-6.3-astra","input":"hello"}`, (*OpenAIGatewayHandler).Responses, 503},
		{"chat busy", "/v1/chat/completions", `{"model":"gpt-5.6-sol","messages":[{"role":"user","content":"hello"}]}`, (*OpenAIGatewayHandler).ChatCompletions, 503},
		{"count busy", "/v1/messages/count_tokens", `{"model":"gpt-5.6-sol","messages":[{"role":"user","content":"hello"}]}`, (*OpenAIGatewayHandler).CountTokens, 503},
		{"images busy", "/v1/images/generations", `{"model":"gpt-image-1","prompt":"draw a cat"}`, (*OpenAIGatewayHandler).Images, 503},
		{"embeddings busy", "/v1/embeddings", `{"model":"gpt-5.6-sol","input":"hello"}`, (*OpenAIGatewayHandler).Embeddings, 503},
	} {
		t.Run(tc.name, func(t *testing.T) {
			source := gjson.Get(tc.body, "model").String()
			target := "gpt-6-luna"
			if tc.path == "/v1/images/generations" {
				target = "gpt-image-2"
			}
			group := &service.Group{ID: 42, Platform: service.PlatformOpenAI, AllowMessagesDispatch: true, AllowImageGeneration: true}
			channelSvc := service.NewChannelService(&openAIWSUsageHandlerChannelRepoStub{
				channels: []service.Channel{{
					ID: 5, Status: service.StatusActive, GroupIDs: []int64{group.ID},
					BillingModelSource: service.BillingModelSourceRequested,
					ModelMapping:       map[string]map[string]string{service.PlatformOpenAI: {source: target}},
				}},
				groupPlatforms: map[int64]string{group.ID: group.Platform},
			}, nil, nil, nil, nil)
			account := newPinnedCodexAccount(1, service.StatusActive, true, tc.status == 503)
			account.Concurrency = 0
			supported := target
			if tc.status == 404 {
				supported = source
			}
			account.Credentials["model_mapping"] = map[string]any{supported: supported}
			repo := &mappedModelAccountRepo{}
			repo.accounts = []service.Account{account}
			cfg := &config.Config{RunMode: config.RunModeSimple}
			upstream := &alphaSearchUpstream{successAccount: 1}
			usage := &openAIWSUsageHandlerUsageLogRepoStub{created: make(chan *service.UsageLog, 1)}
			billing := service.NewBillingCacheService(nil, nil, nil, nil, nil, nil, cfg, nil)
			t.Cleanup(billing.Stop)
			gateway := service.NewOpenAIGatewayService(repo, usage, nil, nil, nil, nil, nil, cfg,
				nil, nil, service.NewBillingService(cfg, nil), service.NewRateLimitService(repo, nil, cfg, nil, nil), billing, upstream,
				&service.DeferredService{}, nil, nil, nil, channelSvc, nil, nil, nil)
			h := NewOpenAIGatewayHandler(gateway, service.NewConcurrencyService(nil), billing, &service.APIKeyService{}, nil, nil, nil, nil, cfg)
			rec := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(rec)
			c.Request = httptest.NewRequest(http.MethodPost, tc.path, strings.NewReader(tc.body))
			c.Request.Header.Set("Content-Type", "application/json")
			c.Set(string(middleware.ContextKeyAPIKey), &service.APIKey{ID: 1, GroupID: &group.ID, Group: group, User: &service.User{ID: 2}})
			c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 2})
			tc.handle(h, c)
			require.Equal(t, tc.status, rec.Code, "%s", rec.Body.String())
			if tc.status == 200 {
				require.Equal(t, target, upstream.model)
				require.Len(t, usage.created, 1)
				log := <-usage.created
				require.Equal(t, source, log.RequestedModel)
				require.NotNil(t, log.UpstreamModel)
				require.Equal(t, target, *log.UpstreamModel)
			} else {
				require.Empty(t, upstream.calls)
				require.NotContains(t, rec.Body.String(), target)
				if tc.status == 404 {
					require.Contains(t, rec.Body.String(), source)
				}
			}
		})
	}
}
