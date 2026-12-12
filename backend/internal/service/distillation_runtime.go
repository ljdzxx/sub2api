package service

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	DistillationRateLimitErrorCode = "distillation_rate_limit_exceeded"

	defaultDistillationTrafficFlushInterval = 2 * time.Second
)

var activeDistillationTrafficRecorder atomic.Pointer[DistillationAuditService]

// SetActiveDistillationTrafficRecorder registers the active DistillationAuditService
// to receive asynchronous usage-log sub-fingerprint samples.
func SetActiveDistillationTrafficRecorder(svc *DistillationAuditService) {
	activeDistillationTrafficRecorder.Store(svc)
}

// RecordDistillationTrafficFromContext records a completed LLM request's sub-fingerprint
// metrics into the active DistillationAuditService's in-memory minute-bucket buffer.
func RecordDistillationTrafficFromContext(ctx context.Context, usageLog *UsageLog) {
	svc := activeDistillationTrafficRecorder.Load()
	if svc == nil || usageLog == nil {
		return
	}
	fp, ok := DistillationClientFingerprintFromContext(ctx)
	if !ok || fp.Fingerprint == "" {
		return
	}
	svc.RecordTrafficUsageLog(usageLog, fp)
}

type DistillationIngressDecision struct {
	Allowed    bool
	StatusCode int
	ErrorCode  string
	Message    string
}

type distillationFPKey struct {
	UserID      int64
	Fingerprint string
}

type distillationRuntimePolicy struct {
	riskControlEnabled bool
	enabled            bool
	mode               string
	immuneAllowlist    map[int64]struct{}
	cyberAllowlist     map[int64]struct{}
	relayUsers         map[int64]struct{}
	fpPenalties        map[distillationFPKey]DistillationFingerprintPenalty
}

type distillationTrafficBucketKey struct {
	BucketMinuteUnix int64
	UserID           int64
	Fingerprint      string
	APIKeyID         int64
	GroupID          int64
	AccountID        int64
	Model            string
}

type localFPRPMWindow struct {
	minute int64
	count  int
}

func (s *DistillationAuditService) SetFingerprintRateCache(cache DistillationFingerprintRateCache) {
	if s == nil {
		return
	}
	s.fpRateCache = cache
}

// RecordTrafficUsageLog aggregates one usage row into the in-memory minute bucket buffer.
// Exempt users in AllowlistUserIDs ("免死金牌") are skipped immediately with zero allocation.
func (s *DistillationAuditService) RecordTrafficUsageLog(usageLog *UsageLog, fp DistillationClientFingerprint) {
	if s == nil || usageLog == nil || usageLog.UserID <= 0 {
		return
	}
	fpVal := strings.TrimSpace(fp.Fingerprint)
	if fpVal == "" {
		return
	}
	if usageLog.ImageCount > 0 || usageLog.VideoCount > 0 {
		return
	}
	reqType := usageLog.EffectiveRequestType()
	if reqType == RequestTypeCyberBlocked {
		return
	}

	if policy := s.runtimePolicy.Load(); policy != nil {
		if _, immune := policy.immuneAllowlist[usageLog.UserID]; immune {
			return
		}
	}

	ts := usageLog.CreatedAt
	if ts.IsZero() {
		ts = time.Now().UTC()
	} else {
		ts = ts.UTC()
	}
	bucketMin := ts.Truncate(time.Minute)

	model := strings.TrimSpace(usageLog.RequestedModel)
	if model == "" {
		model = strings.TrimSpace(usageLog.Model)
	}
	var groupID int64
	if usageLog.GroupID != nil && *usageLog.GroupID > 0 {
		groupID = *usageLog.GroupID
	}
	var endpoint, ua string
	if usageLog.InboundEndpoint != nil {
		endpoint = strings.TrimSpace(*usageLog.InboundEndpoint)
	}
	if usageLog.UserAgent != nil {
		ua = strings.TrimSpace(*usageLog.UserAgent)
	}

	isSync := 0
	if reqType == RequestTypeSync || (reqType == RequestTypeUnknown && !usageLog.Stream) {
		isSync = 1
	}
	isNoSession := 0
	if usageLog.SessionID == nil || strings.TrimSpace(*usageLog.SessionID) == "" {
		isNoSession = 1
	}
	var durMS float64
	if usageLog.DurationMs != nil && *usageLog.DurationMs > 0 {
		durMS = float64(*usageLog.DurationMs)
	}

	key := distillationTrafficBucketKey{
		BucketMinuteUnix: bucketMin.Unix(),
		UserID:           usageLog.UserID,
		Fingerprint:      fpVal,
		APIKeyID:         usageLog.APIKeyID,
		GroupID:          groupID,
		AccountID:        usageLog.AccountID,
		Model:            model,
	}

	s.trafficMu.Lock()
	if s.trafficBuffer == nil {
		s.trafficBuffer = make(map[distillationTrafficBucketKey]*DistillationTrafficBucketDelta, 64)
	}
	entry, exists := s.trafficBuffer[key]
	if !exists {
		entry = &DistillationTrafficBucketDelta{
			BucketMinute:      bucketMin,
			UserID:            usageLog.UserID,
			ClientFingerprint: fpVal,
			FingerprintSource: strings.TrimSpace(fp.Source),
			APIKeyID:          usageLog.APIKeyID,
			GroupID:           groupID,
			AccountID:         usageLog.AccountID,
			Model:             model,
			Endpoint:          endpoint,
			UserAgent:         ua,
		}
		s.trafficBuffer[key] = entry
	} else {
		if entry.FingerprintSource == "" && fp.Source != "" {
			entry.FingerprintSource = strings.TrimSpace(fp.Source)
		}
		if entry.Endpoint == "" && endpoint != "" {
			entry.Endpoint = endpoint
		}
		if entry.UserAgent == "" && ua != "" {
			entry.UserAgent = ua
		}
	}
	entry.RequestCount++
	entry.SyncRequests += isSync
	entry.NoSessionRequests += isNoSession
	entry.InputTokens += int64(usageLog.InputTokens)
	entry.OutputTokens += int64(usageLog.OutputTokens)
	entry.CacheCreationTokens += int64(usageLog.CacheCreationTokens)
	entry.CacheReadTokens += int64(usageLog.CacheReadTokens)
	entry.DurationMSSum += durMS
	entry.DurationMSSqSum += durMS * durMS
	entry.TotalCost += usageLog.TotalCost
	s.trafficMu.Unlock()
}

// FlushTrafficBuckets flushes any pending in-memory minute buckets to PostgreSQL.
func (s *DistillationAuditService) FlushTrafficBuckets(ctx context.Context) error {
	if s == nil || s.repo == nil {
		return nil
	}
	s.trafficMu.Lock()
	if len(s.trafficBuffer) == 0 {
		s.trafficMu.Unlock()
		return nil
	}
	pending := s.trafficBuffer
	s.trafficBuffer = make(map[distillationTrafficBucketKey]*DistillationTrafficBucketDelta, 64)
	s.trafficMu.Unlock()

	policy := s.runtimePolicy.Load()
	deltas := make([]DistillationTrafficBucketDelta, 0, len(pending))
	for _, item := range pending {
		if item == nil || item.RequestCount <= 0 {
			continue
		}
		if policy != nil {
			if _, immune := policy.immuneAllowlist[item.UserID]; immune {
				continue
			}
		}
		deltas = append(deltas, *item)
	}
	if len(deltas) == 0 {
		return nil
	}
	if err := s.repo.UpsertTrafficBuckets(ctx, deltas); err != nil {
		slog.Warn("distillation_audit.flush_traffic_buckets_failed", "buckets", len(deltas), "error", err)
		return err
	}
	return nil
}

func (s *DistillationAuditService) trafficFlushLoop() {
	interval := s.trafficFlushInterval
	if interval <= 0 {
		interval = defaultDistillationTrafficFlushInterval
	}
	timer := time.NewTimer(interval)
	defer timer.Stop()

	for {
		select {
		case <-s.stopCh:
			flushCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			_ = s.FlushTrafficBuckets(flushCtx)
			cancel()
			return
		case <-timer.C:
			flushCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			_ = s.FlushTrafficBuckets(flushCtx)
			cancel()
			timer.Reset(interval)
		}
	}
}

func (s *DistillationAuditService) refreshRuntimePolicy(ctx context.Context) {
	if s == nil {
		return
	}
	cfg, err := s.loadStoredConfig(ctx)
	if err != nil || cfg == nil {
		return
	}
	riskEnabled := s.isRiskControlEnabled(ctx)
	immuneMap := make(map[int64]struct{}, len(cfg.AllowlistUserIDs))
	for _, uid := range cfg.AllowlistUserIDs {
		if uid > 0 {
			immuneMap[uid] = struct{}{}
		}
	}
	relayMap := make(map[int64]struct{}, len(cfg.RelayUserIDs))
	for _, uid := range cfg.RelayUserIDs {
		if uid > 0 {
			if _, immune := immuneMap[uid]; !immune {
				relayMap[uid] = struct{}{}
			}
		}
	}
	cyberMap := s.loadAllowlistedUsers(ctx)

	fpMap := make(map[distillationFPKey]DistillationFingerprintPenalty)
	if s.repo != nil {
		now := time.Now().UTC()
		if activeList, lErr := s.repo.ListActiveFingerprintPenalties(ctx, now, 2000); lErr == nil {
			for _, p := range activeList {
				if p.UserID <= 0 || p.ClientFingerprint == "" {
					continue
				}
				if _, immune := immuneMap[p.UserID]; immune {
					continue
				}
				fpMap[distillationFPKey{UserID: p.UserID, Fingerprint: p.ClientFingerprint}] = p
			}
		}
	}

	s.runtimePolicy.Store(&distillationRuntimePolicy{
		riskControlEnabled: riskEnabled,
		enabled:            cfg.Enabled,
		mode:               cfg.Mode,
		immuneAllowlist:    immuneMap,
		cyberAllowlist:     cyberMap,
		relayUsers:         relayMap,
		fpPenalties:        fpMap,
	})
}

// CheckIngressRequest performs ultra-fast sub-fingerprint rate limiting & circuit breaking
// at gateway ingress. Unaffected users and sibling users behind the same relay/API key
// pass in nanoseconds with zero DB or Redis calls.
func (s *DistillationAuditService) CheckIngressRequest(
	ctx context.Context,
	userID int64,
	userRole string,
	fp DistillationClientFingerprint,
	trackConcurrency bool,
) DistillationIngressDecision {
	if s == nil || userID <= 0 || userRole == RoleAdmin {
		return DistillationIngressDecision{Allowed: true}
	}
	fpVal := strings.TrimSpace(fp.Fingerprint)
	if fpVal == "" {
		return DistillationIngressDecision{Allowed: true}
	}

	policy := s.runtimePolicy.Load()
	if policy == nil || !policy.riskControlEnabled || !policy.enabled || policy.mode != DistillationAuditModeEnforce {
		return DistillationIngressDecision{Allowed: true}
	}
	if _, immune := policy.immuneAllowlist[userID]; immune {
		return DistillationIngressDecision{Allowed: true}
	}
	if _, cyberExempt := policy.cyberAllowlist[userID]; cyberExempt {
		return DistillationIngressDecision{Allowed: true}
	}

	key := distillationFPKey{UserID: userID, Fingerprint: fpVal}
	penalty, exists := policy.fpPenalties[key]
	if !exists {
		return DistillationIngressDecision{Allowed: true}
	}
	now := time.Now().UTC()
	if !penalty.ExpiresAt.IsZero() && !now.Before(penalty.ExpiresAt) {
		return DistillationIngressDecision{Allowed: true}
	}

	// Tier 2: Sub-Fingerprint Circuit Break (temporary 429 block for this sub-terminal only)
	if penalty.Level >= DistillationFPPenaltyLevelCircuitBroken ||
		(penalty.AppliedRPMLimit != nil && *penalty.AppliedRPMLimit <= 0) {
		return DistillationIngressDecision{
			Allowed:    false,
			StatusCode: http.StatusTooManyRequests,
			ErrorCode:  DistillationRateLimitErrorCode,
			Message:    "Request temporarily blocked for this client fingerprint due to automated batch distillation protection. Other clients on this account are unaffected.",
		}
	}

	// Tier 1: Sub-Fingerprint Dynamic Throttle (Concurrency + RPM)
	var releaseConcurrency func()
	if trackConcurrency && ctx != nil && penalty.AppliedConcurrency != nil && *penalty.AppliedConcurrency > 0 {
		acquired, release := s.tryAcquireFPConcurrency(key, *penalty.AppliedConcurrency)
		if !acquired {
			return DistillationIngressDecision{
				Allowed:    false,
				StatusCode: http.StatusTooManyRequests,
				ErrorCode:  DistillationRateLimitErrorCode,
				Message:    fmt.Sprintf("Concurrent request limit (%d) exceeded for this client pattern due to automated batch traffic throttling.", *penalty.AppliedConcurrency),
			}
		}
		releaseConcurrency = release
	}

	if penalty.AppliedRPMLimit != nil && *penalty.AppliedRPMLimit > 0 {
		currentRPM := s.incrementFingerprintRPM(ctx, key)
		if currentRPM > *penalty.AppliedRPMLimit {
			if releaseConcurrency != nil {
				releaseConcurrency()
			}
			return DistillationIngressDecision{
				Allowed:    false,
				StatusCode: http.StatusTooManyRequests,
				ErrorCode:  DistillationRateLimitErrorCode,
				Message:    fmt.Sprintf("Rate limit (%d RPM) exceeded for this client pattern due to automated batch traffic throttling.", *penalty.AppliedRPMLimit),
			}
		}
	}

	if releaseConcurrency != nil && ctx != nil {
		context.AfterFunc(ctx, releaseConcurrency)
	}
	return DistillationIngressDecision{Allowed: true}
}

func (s *DistillationAuditService) tryAcquireFPConcurrency(key distillationFPKey, limit int) (bool, func()) {
	s.fpRateMu.Lock()
	if s.localFPInflight == nil {
		s.localFPInflight = make(map[distillationFPKey]int)
	}
	cur := s.localFPInflight[key]
	if cur >= limit {
		s.fpRateMu.Unlock()
		return false, nil
	}
	s.localFPInflight[key] = cur + 1
	s.fpRateMu.Unlock()

	var once sync.Once
	release := func() {
		once.Do(func() {
			s.fpRateMu.Lock()
			next := s.localFPInflight[key] - 1
			if next <= 0 {
				delete(s.localFPInflight, key)
			} else {
				s.localFPInflight[key] = next
			}
			s.fpRateMu.Unlock()
		})
	}
	return true, release
}

func (s *DistillationAuditService) incrementFingerprintRPM(ctx context.Context, key distillationFPKey) int {
	if s.fpRateCache != nil && ctx != nil {
		if count, err := s.fpRateCache.IncrementFingerprintRPM(ctx, key.UserID, key.Fingerprint); err == nil && count > 0 {
			return count
		}
	}
	nowMin := time.Now().UTC().Unix() / 60
	s.fpRateMu.Lock()
	defer s.fpRateMu.Unlock()
	if s.localFPRPM == nil {
		s.localFPRPM = make(map[distillationFPKey]localFPRPMWindow)
	}
	if len(s.localFPRPM) > 4096 {
		for k, w := range s.localFPRPM {
			if w.minute < nowMin-1 {
				delete(s.localFPRPM, k)
			}
		}
	}
	win := s.localFPRPM[key]
	if win.minute != nowMin {
		win = localFPRPMWindow{minute: nowMin, count: 1}
	} else {
		win.count++
	}
	s.localFPRPM[key] = win
	return win.count
}
