//go:build unit

package service

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
	"github.com/stretchr/testify/require"
)

type distillationTestSettingRepo struct {
	SettingRepository
	mu     sync.Mutex
	values map[string]string
}

func (r *distillationTestSettingRepo) GetValue(_ context.Context, key string) (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	v, ok := r.values[key]
	if !ok {
		return "", ErrSettingNotFound
	}
	return v, nil
}

func (r *distillationTestSettingRepo) Set(_ context.Context, key, value string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.values[key] = value
	return nil
}

type distillationTestRepo struct {
	DistillationAuditRepository
	mu              sync.Mutex
	aggregates      []DistillationUserWindowAggregate
	logs            []DistillationAuditLog
	penalties       map[int64]*DistillationAuditPenalty
	recentCooldown  bool
	priorFlagCounts map[int64]int
}

func newDistillationTestRepo() *distillationTestRepo {
	return &distillationTestRepo{
		penalties:       map[int64]*DistillationAuditPenalty{},
		priorFlagCounts: map[int64]int{},
	}
}

func (r *distillationTestRepo) AggregateUserWindows(_ context.Context, _ DistillationWindowQueryParams) ([]DistillationUserWindowAggregate, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]DistillationUserWindowAggregate, len(r.aggregates))
	copy(out, r.aggregates)
	return out, nil
}

func (r *distillationTestRepo) CreateLog(_ context.Context, log *DistillationAuditLog) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	log.ID = int64(len(r.logs) + 1)
	log.CreatedAt = time.Now().UTC()
	r.logs = append(r.logs, *log)
	if log.Flagged && log.UserID != nil && log.Action != DistillationAuditActionAllowlistSkip {
		r.priorFlagCounts[*log.UserID]++
	}
	return nil
}

func (r *distillationTestRepo) ListLogs(_ context.Context, _ DistillationAuditLogFilter) ([]DistillationAuditLog, *pagination.PaginationResult, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]DistillationAuditLog, len(r.logs))
	copy(out, r.logs)
	return out, &pagination.PaginationResult{Total: int64(len(out)), Page: 1, PageSize: 20}, nil
}

func (r *distillationTestRepo) HasRecentFlaggedByUserSince(_ context.Context, _ int64, _ time.Time) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.recentCooldown, nil
}

func (r *distillationTestRepo) CountFlaggedByUserSince(_ context.Context, userID int64, _ time.Time) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.priorFlagCounts[userID], nil
}

func (r *distillationTestRepo) GetPenaltyByUserID(_ context.Context, userID int64) (*DistillationAuditPenalty, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	p, ok := r.penalties[userID]
	if !ok || p == nil {
		return nil, nil
	}
	clone := *p
	clone.DisabledAPIKeyIDs = append([]int64{}, p.DisabledAPIKeyIDs...)
	return &clone, nil
}

func (r *distillationTestRepo) UpsertPenalty(_ context.Context, penalty *DistillationAuditPenalty) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	clone := *penalty
	clone.DisabledAPIKeyIDs = append([]int64{}, penalty.DisabledAPIKeyIDs...)
	r.penalties[penalty.UserID] = &clone
	return nil
}

func (r *distillationTestRepo) DeletePenalty(_ context.Context, userID int64) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.penalties, userID)
	return nil
}

func (r *distillationTestRepo) ListActivePenalties(_ context.Context, _ int) ([]DistillationAuditPenalty, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]DistillationAuditPenalty, 0, len(r.penalties))
	for _, p := range r.penalties {
		out = append(out, *p)
	}
	return out, nil
}

func (r *distillationTestRepo) ListExpiredThrottlePenalties(_ context.Context, now time.Time) ([]DistillationAuditPenalty, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]DistillationAuditPenalty, 0)
	for _, p := range r.penalties {
		if p.Level == DistillationPenaltyLevelThrottled && p.ThrottleExpiresAt != nil && !p.ThrottleExpiresAt.After(now) {
			out = append(out, *p)
		}
	}
	return out, nil
}

type distillationTestUserRepo struct {
	UserRepository
	mu    sync.Mutex
	users map[int64]*User
}

func (r *distillationTestUserRepo) GetByID(_ context.Context, id int64) (*User, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	u, ok := r.users[id]
	if !ok {
		return nil, ErrUserNotFound
	}
	clone := *u
	return &clone, nil
}

func (r *distillationTestUserRepo) Update(_ context.Context, user *User, fields UserUpdateFields) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	existing, ok := r.users[user.ID]
	if !ok {
		return ErrUserNotFound
	}
	if fields.Status {
		existing.Status = user.Status
	}
	if fields.RPMLimit {
		existing.RPMLimit = user.RPMLimit
	}
	if fields.Concurrency {
		existing.Concurrency = user.Concurrency
	}
	return nil
}

type distillationTestAPIKeyRepo struct {
	APIKeyRepository
	mu   sync.Mutex
	keys map[int64]*APIKey
}

func (r *distillationTestAPIKeyRepo) GetByID(_ context.Context, id int64) (*APIKey, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	k, ok := r.keys[id]
	if !ok {
		return nil, ErrAPIKeyNotFound
	}
	clone := *k
	return &clone, nil
}

func (r *distillationTestAPIKeyRepo) Update(_ context.Context, key *APIKey, fields APIKeyUpdateFields) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	existing, ok := r.keys[key.ID]
	if !ok {
		return ErrAPIKeyNotFound
	}
	if fields.Status {
		existing.Status = key.Status
	}
	return nil
}

type distillationTestInvalidator struct {
	APIKeyAuthCacheInvalidator
	mu      sync.Mutex
	userIDs []int64
}

func (i *distillationTestInvalidator) InvalidateAuthCacheByUserID(_ context.Context, userID int64) {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.userIDs = append(i.userIDs, userID)
}

func TestEvaluateDistillationAggregate_CodingAgentVsDistillationBatch(t *testing.T) {
	cfg := defaultDistillationAuditConfig()
	normalizeDistillationConfig(&cfg)

	// Heavy Coding Agent user: high RPM, fast duration, high prompt cache hit rate (88%), streaming, CLI UA, session IDs.
	codingAgent := DistillationUserWindowAggregate{
		UserID:              101,
		UserEmail:           "agent-dev@example.com",
		RequestCount:        150,
		ActiveMinutes:       22,
		InputTokens:         120000,
		CacheCreationTokens: 80000,
		CacheReadTokens:     1400000,
		OutputTokens:        45000,
		SyncRequests:        6,
		NoSessionRequests:   5,
		ScriptUARequests:    0,
		AvgOutputTokens:     300,
		AvgDurationMS:       1800,
	}
	evalAgent := EvaluateDistillationAggregate(codingAgent, &cfg, 30)
	require.False(t, evalAgent.Flagged, "coding agent with high cache reuse must not be flagged")
	require.Equal(t, DistillationRiskLow, evalAgent.RiskLevel)

	// Distillation batch worker: 120 requests in 30m, 28 active minutes, 1.5% cache hit, 95% sync, python-httpx without session, 1300 avg output tokens.
	distiller := DistillationUserWindowAggregate{
		UserID:              202,
		UserEmail:           "distiller@example.com",
		RequestCount:        120,
		ActiveMinutes:       28,
		InputTokens:         480000,
		CacheCreationTokens: 0,
		CacheReadTokens:     5000,
		OutputTokens:        156000,
		SyncRequests:        115,
		NoSessionRequests:   120,
		ScriptUARequests:    120,
		AvgOutputTokens:     1300,
		AvgDurationMS:       24500,
	}
	evalDistiller := EvaluateDistillationAggregate(distiller, &cfg, 30)
	require.True(t, evalDistiller.Flagged)
	require.Equal(t, DistillationRiskCritical, evalDistiller.RiskLevel)
	require.Equal(t, 100.0, evalDistiller.RiskScore)
	require.Equal(t, DistillationFeatureLowCacheHit, evalDistiller.HighestFeature)
	require.Len(t, evalDistiller.MatchedFeatures, 5)

	// Below MinRequests threshold: never flagged even when ratios match.
	smallSample := distiller
	smallSample.RequestCount = 20
	smallSample.SyncRequests = 20
	smallSample.NoSessionRequests = 20
	smallSample.ScriptUARequests = 20
	evalSmall := EvaluateDistillationAggregate(smallSample, &cfg, 30)
	require.False(t, evalSmall.Flagged)
}

func TestDistillationAuditService_GraduatedEnforcementAndRestore(t *testing.T) {
	ctx := context.Background()
	settingRepo := &distillationTestSettingRepo{values: map[string]string{
		SettingKeyRiskControlEnabled: "true",
	}}
	auditRepo := newDistillationTestRepo()
	userRepo := &distillationTestUserRepo{
		users: map[int64]*User{
			42: {ID: 42, Email: "batch@example.com", Role: RoleUser, Status: StatusActive, RPMLimit: 0, Concurrency: 8},
		},
	}
	keyID := int64(701)
	keyRepo := &distillationTestAPIKeyRepo{
		keys: map[int64]*APIKey{
			keyID: {ID: keyID, UserID: 42, Name: "batch-key", Status: StatusAPIKeyActive},
		},
	}
	invalidator := &distillationTestInvalidator{}

	svc := NewDistillationAuditService(settingRepo, auditRepo, nil, userRepo, keyRepo, invalidator, nil)

	enabled := true
	mode := DistillationAuditModeEnforce
	throttleRPM := 6
	throttleConc := 1
	disableThreshold := 2
	banThreshold := 3
	_, err := svc.UpdateConfig(ctx, UpdateDistillationAuditConfigInput{
		Enabled:                   &enabled,
		Mode:                      &mode,
		ThrottleRPM:               &throttleRPM,
		ThrottleConcurrency:       &throttleConc,
		DisableKeyStrikeThreshold: &disableThreshold,
		BanStrikeThreshold:        &banThreshold,
	})
	require.NoError(t, err)

	auditRepo.aggregates = []DistillationUserWindowAggregate{
		{
			UserID:            42,
			UserEmail:         "batch@example.com",
			UserStatus:        StatusActive,
			RequestCount:      100,
			ActiveMinutes:     29,
			InputTokens:       300000,
			CacheReadTokens:   0,
			OutputTokens:      120000,
			SyncRequests:      95,
			NoSessionRequests: 100,
			ScriptUARequests:  100,
			AvgOutputTokens:   1200,
			TopAPIKeyID:       &keyID,
			TopAPIKeyName:     "batch-key",
			TopModel:          "claude-sonnet-4-6",
			TopEndpoint:       "/v1/messages",
			TopUserAgent:      "python-httpx/0.27.0",
		},
	}

	// Strike 1 -> Tier 1: Dynamic Throttling
	res1, err := svc.RunManualScan(ctx)
	require.NoError(t, err)
	require.Equal(t, 1, res1.Hits)
	require.Equal(t, 1, res1.Throttled)
	require.Equal(t, 0, res1.KeysDisabled)
	require.Equal(t, 0, res1.Banned)
	require.Equal(t, 6, userRepo.users[42].RPMLimit)
	require.Equal(t, 1, userRepo.users[42].Concurrency)
	require.Equal(t, StatusActive, userRepo.users[42].Status)
	require.Equal(t, StatusAPIKeyActive, keyRepo.keys[keyID].Status)

	// Strike 2 -> Tier 2: Disable triggering API Key (+ preserve original snapshot 0 / 8)
	res2, err := svc.RunManualScan(ctx)
	require.NoError(t, err)
	require.Equal(t, 1, res2.Hits)
	require.Equal(t, 1, res2.KeysDisabled)
	require.Equal(t, StatusAPIKeyDisabled, keyRepo.keys[keyID].Status)
	require.Equal(t, StatusActive, userRepo.users[42].Status)
	penalty2, err := auditRepo.GetPenaltyByUserID(ctx, 42)
	require.NoError(t, err)
	require.NotNil(t, penalty2)
	require.Equal(t, 0, penalty2.OriginalRPMLimit)
	require.Equal(t, 8, penalty2.OriginalConcurrency)
	require.Equal(t, []int64{keyID}, penalty2.DisabledAPIKeyIDs)

	// Strike 3 -> Tier 3: Auto-Ban User Account
	res3, err := svc.RunManualScan(ctx)
	require.NoError(t, err)
	require.Equal(t, 1, res3.Hits)
	require.Equal(t, 1, res3.Banned)
	require.Equal(t, StatusDisabled, userRepo.users[42].Status)

	// RestoreUser -> Unbans user, restores original RPM/Concurrency (0 and 8), re-enables disabled API key, clears penalty
	restored, err := svc.RestoreUser(ctx, 42)
	require.NoError(t, err)
	require.Equal(t, StatusActive, restored.Status)
	require.True(t, restored.RestoredLimits)
	require.Equal(t, []int64{keyID}, restored.RestoredAPIKeyIDs)
	require.Equal(t, StatusActive, userRepo.users[42].Status)
	require.Equal(t, 0, userRepo.users[42].RPMLimit)
	require.Equal(t, 8, userRepo.users[42].Concurrency)
	require.Equal(t, StatusAPIKeyActive, keyRepo.keys[keyID].Status)

	penaltyAfter, err := auditRepo.GetPenaltyByUserID(ctx, 42)
	require.NoError(t, err)
	require.Nil(t, penaltyAfter)
	require.NotEmpty(t, invalidator.userIDs)
}

func TestDistillationAuditService_ThrottleAutoExpirationAndAllowlist(t *testing.T) {
	ctx := context.Background()
	settingRepo := &distillationTestSettingRepo{values: map[string]string{
		SettingKeyRiskControlEnabled:       "true",
		SettingKeyCyberPolicyUserAllowlist: "88",
	}}
	auditRepo := newDistillationTestRepo()
	userRepo := &distillationTestUserRepo{
		users: map[int64]*User{
			55: {ID: 55, Email: "throttled@example.com", Role: RoleUser, Status: StatusActive, RPMLimit: 10, Concurrency: 1},
			88: {ID: 88, Email: "trusted@example.com", Role: RoleUser, Status: StatusActive, RPMLimit: 0, Concurrency: 10},
		},
	}
	invalidator := &distillationTestInvalidator{}
	svc := NewDistillationAuditService(settingRepo, auditRepo, nil, userRepo, nil, invalidator, nil)

	appliedRPM := 10
	appliedConc := 1
	expiredAt := time.Now().UTC().Add(-2 * time.Minute)
	require.NoError(t, auditRepo.UpsertPenalty(ctx, &DistillationAuditPenalty{
		UserID:              55,
		Level:               DistillationPenaltyLevelThrottled,
		OriginalRPMLimit:    0,
		OriginalConcurrency: 6,
		AppliedRPMLimit:     &appliedRPM,
		AppliedConcurrency:  &appliedConc,
		ThrottleExpiresAt:   &expiredAt,
	}))

	// GetStatus expires due Tier-1 throttles automatically
	status, err := svc.GetStatus(ctx)
	require.NoError(t, err)
	require.Empty(t, status.ActivePenalties)
	require.Equal(t, 0, userRepo.users[55].RPMLimit)
	require.Equal(t, 6, userRepo.users[55].Concurrency)

	// Allowlisted user 88 is audited in enforce mode without penalties
	enabled := true
	mode := DistillationAuditModeEnforce
	_, err = svc.UpdateConfig(ctx, UpdateDistillationAuditConfigInput{Enabled: &enabled, Mode: &mode})
	require.NoError(t, err)

	auditRepo.aggregates = []DistillationUserWindowAggregate{
		{
			UserID:            88,
			UserEmail:         "trusted@example.com",
			UserStatus:        StatusActive,
			RequestCount:      120,
			ActiveMinutes:     29,
			InputTokens:       400000,
			CacheReadTokens:   0,
			SyncRequests:      110,
			NoSessionRequests: 120,
			ScriptUARequests:  120,
			AvgOutputTokens:   1000,
		},
	}
	scanRes, err := svc.RunManualScan(ctx)
	require.NoError(t, err)
	require.Equal(t, 1, scanRes.Hits)
	require.Equal(t, 0, scanRes.Throttled)
	require.Equal(t, 0, scanRes.Banned)
	require.Len(t, scanRes.FlaggedRecords, 1)
	require.Equal(t, DistillationAuditActionAllowlistSkip, scanRes.FlaggedRecords[0].Action)
	require.Equal(t, 10, userRepo.users[88].Concurrency)
}
