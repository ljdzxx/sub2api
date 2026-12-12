package service

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/google/uuid"
)

const (
	defaultDistillationWindowMinutes             = 30
	minDistillationWindowMinutes                 = 5
	maxDistillationWindowMinutes                 = 240
	defaultDistillationScanIntervalMinutes       = 5
	minDistillationScanIntervalMinutes           = 1
	maxDistillationScanIntervalMinutes           = 60
	defaultDistillationCooldownMinutes           = 15
	minDistillationCooldownMinutes               = 1
	maxDistillationCooldownMinutes               = 240
	defaultDistillationMinRequests               = 60
	minDistillationMinRequests                   = 5
	maxDistillationMinRequests                   = 100000
	defaultDistillationScoreThreshold            = 60.0
	defaultDistillationMinMatchedFeatures        = 2
	defaultDistillationStrikeWindowHours         = 24
	defaultDistillationThrottleRPM                 = 10
	defaultDistillationThrottleConcurrency         = 1
	defaultDistillationThrottleDurationMinutes     = 60
	defaultDistillationCircuitBreakStrikeThreshold = 2
	defaultDistillationCircuitBreakDurationMinutes = 120
	defaultDistillationDisableKeyStrikeThreshold   = 2
	defaultDistillationBanStrikeThreshold          = 3
	defaultDistillationHitRetentionDays          = 90
	defaultDistillationNonHitRetentionDays       = 3
	maxDistillationNonHitRetentionDays           = 30

	distillationCleanupInterval       = 6 * time.Hour
	defaultDistillationStartupDelay   = 10 * time.Second
	defaultDistillationExpiryInterval = 30 * time.Second
	distillationScanLeaderKey         = "risk:distillation_audit:leader"
	distillationScanLeaderTTL         = 2 * time.Minute
)

func DefaultDistillationScriptUAKeywords() []string {
	return []string{
		"python-httpx",
		"python-requests",
		"openai-python",
		"anthropic-python",
		"go-http-client",
		"axios",
		"node-fetch",
		"undici",
		"curl/",
		"okhttp",
		"aiohttp",
	}
}

func DefaultDistillationFeatureThresholds() DistillationFeatureThresholds {
	return DistillationFeatureThresholds{
		LowCacheHitEnabled:       true,
		LowCacheHitWeight:        35,
		MaxCacheHitPercent:       8,
		MinTokensForCacheEval:    10000,
		HighDutyCycleEnabled:     true,
		HighDutyCycleWeight:      25,
		MinDutyCyclePercent:      80,
		HighSyncRatioEnabled:     true,
		HighSyncRatioWeight:      15,
		MinSyncRatioPercent:      70,
		ScriptUANoSessionEnabled: true,
		ScriptUANoSessionWeight:  15,
		MinScriptUARatioPercent:  70,
		MinNoSessionRatioPercent: 80,
		ScriptUAKeywords:         DefaultDistillationScriptUAKeywords(),
		BatchOutputEnabled:       true,
		BatchOutputWeight:        10,
		MinAvgOutputTokens:       800,
		HighRPMThreshold:         15,
	}
}

func defaultDistillationAuditConfig() DistillationAuditConfig {
	return DistillationAuditConfig{
		Enabled:                     false,
		Mode:                        DistillationAuditModeObserve,
		WindowMinutes:               defaultDistillationWindowMinutes,
		ScanIntervalMinutes:         defaultDistillationScanIntervalMinutes,
		CooldownMinutes:             defaultDistillationCooldownMinutes,
		MinRequests:                 defaultDistillationMinRequests,
		ScoreThreshold:              defaultDistillationScoreThreshold,
		MinMatchedFeatures:          defaultDistillationMinMatchedFeatures,
		RecordNonHits:               false,
		AllGroups:                   true,
		GroupIDs:                    []int64{},
		ExcludedAccountIDs:          []int64{},
		AllowlistUserIDs:            []int64{},
		RelayUserIDs:                []int64{},
		ModelFilter:                 ContentModerationModelFilter{Type: ContentModerationModelFilterAll, Models: []string{}},
		Features:                    DefaultDistillationFeatureThresholds(),
		StrikeWindowHours:           defaultDistillationStrikeWindowHours,
		AutoThrottleEnabled:         true,
		ThrottleRPM:                 defaultDistillationThrottleRPM,
		ThrottleConcurrency:         defaultDistillationThrottleConcurrency,
		ThrottleDurationMinutes:     defaultDistillationThrottleDurationMinutes,
		CircuitBreakEnabled:         true,
		CircuitBreakStrikeThreshold: defaultDistillationCircuitBreakStrikeThreshold,
		CircuitBreakDurationMinutes: defaultDistillationCircuitBreakDurationMinutes,
		DisableKeyEnabled:           true,
		DisableKeyStrikeThreshold:   defaultDistillationDisableKeyStrikeThreshold,
		AutoBanEnabled:              true,
		BanStrikeThreshold:          defaultDistillationBanStrikeThreshold,
		EmailOnHit:                  false,
		HitRetentionDays:            defaultDistillationHitRetentionDays,
		NonHitRetentionDays:         defaultDistillationNonHitRetentionDays,
	}
}

type DistillationEvaluation struct {
	Flagged         bool
	RiskLevel       string
	RiskScore       float64
	HighestFeature  string
	MatchedFeatures []string
	FeatureScores   map[string]float64
	Metrics         DistillationMetricsSnapshot
}

type DistillationAuditService struct {
	settingRepo          SettingRepository
	repo                 DistillationAuditRepository
	groupRepo            GroupRepository
	userRepo             UserRepository
	apiKeyRepo           APIKeyRepository
	authCacheInvalidator APIKeyAuthCacheInvalidator
	emailService         *EmailService
	leaderLock           LeaderLockCache
	fpRateCache          DistillationFingerprintRateCache
	db                   *sql.DB
	instanceID           string

	configMu sync.Mutex
	scanMu   sync.Mutex

	runtimePolicy atomic.Pointer[distillationRuntimePolicy]

	trafficMu            sync.Mutex
	trafficBuffer        map[distillationTrafficBucketKey]*DistillationTrafficBucketDelta
	trafficFlushInterval time.Duration

	fpRateMu        sync.Mutex
	localFPRPM      map[distillationFPKey]localFPRPMWindow
	localFPInflight map[distillationFPKey]int

	scanning             atomic.Bool
	loopStarted          atomic.Bool
	immediateScanPending atomic.Bool
	nextScanUnixNano     atomic.Int64

	totalScans          atomic.Int64
	autoScans           atomic.Int64
	manualScans         atomic.Int64
	totalEvaluatedUsers atomic.Int64
	totalHits           atomic.Int64
	totalThrottled      atomic.Int64
	totalCircuitBroken  atomic.Int64
	totalKeysDisabled   atomic.Int64
	totalBanned         atomic.Int64
	totalRestored       atomic.Int64
	scanErrors          atomic.Int64

	lastScanMu         sync.RWMutex
	lastScanAt         time.Time
	lastScanSource     string
	lastScanDurationMS int64
	lastScanCandidates int
	lastScanHits       int
	lastScanError      string

	lastCleanupAt     atomic.Int64
	lastCleanupHit    atomic.Int64
	lastCleanupNonHit atomic.Int64

	startupDelay          time.Duration
	throttleCheckInterval time.Duration

	startOnce sync.Once
	stopOnce  sync.Once
	stopCh    chan struct{}
	wakeCh    chan struct{}
	wg        sync.WaitGroup
}

func NewDistillationAuditService(
	settingRepo SettingRepository,
	repo DistillationAuditRepository,
	groupRepo GroupRepository,
	userRepo UserRepository,
	apiKeyRepo APIKeyRepository,
	authCacheInvalidator APIKeyAuthCacheInvalidator,
	emailService *EmailService,
) *DistillationAuditService {
	return &DistillationAuditService{
		settingRepo:           settingRepo,
		repo:                  repo,
		groupRepo:             groupRepo,
		userRepo:              userRepo,
		apiKeyRepo:            apiKeyRepo,
		authCacheInvalidator:  authCacheInvalidator,
		emailService:          emailService,
		instanceID:            uuid.NewString(),
		startupDelay:          defaultDistillationStartupDelay,
		throttleCheckInterval: defaultDistillationExpiryInterval,
		trafficFlushInterval:  defaultDistillationTrafficFlushInterval,
		stopCh:                make(chan struct{}),
		wakeCh:                make(chan struct{}, 1),
	}
}

func (s *DistillationAuditService) SetLeaderLock(cache LeaderLockCache, db *sql.DB) {
	if s == nil {
		return
	}
	s.leaderLock = cache
	s.db = db
}

func (s *DistillationAuditService) Start() {
	if s == nil || s.settingRepo == nil || s.repo == nil {
		return
	}
	s.startOnce.Do(func() {
		initCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		s.refreshRuntimePolicy(initCtx)
		cancel()
		SetActiveDistillationTrafficRecorder(s)

		s.loopStarted.Store(true)
		s.wg.Add(4)
		go func() {
			defer s.wg.Done()
			defer s.loopStarted.Store(false)
			s.scanLoop()
		}()
		go func() {
			defer s.wg.Done()
			s.throttleExpiryLoop()
		}()
		go func() {
			defer s.wg.Done()
			s.trafficFlushLoop()
		}()
		go func() {
			defer s.wg.Done()
			s.cleanupLoop()
		}()
	})
}

func (s *DistillationAuditService) Stop() {
	if s == nil {
		return
	}
	s.stopOnce.Do(func() {
		if s.stopCh != nil {
			close(s.stopCh)
		}
	})
	s.wg.Wait()
	activeDistillationTrafficRecorder.CompareAndSwap(s, nil)
}

func (s *DistillationAuditService) scanLoop() {
	initialDelay := s.startupDelay
	if initialDelay <= 0 {
		initialDelay = defaultDistillationStartupDelay
	}
	s.refreshScheduledNextScan(initialDelay)
	timer := time.NewTimer(initialDelay)
	defer timer.Stop()

	stopAndDrainTimer := func() {
		if !timer.Stop() {
			select {
			case <-timer.C:
			default:
			}
		}
	}

	for {
		select {
		case <-s.stopCh:
			s.nextScanUnixNano.Store(0)
			return
		case <-s.wakeCh:
			stopAndDrainTimer()
			if s.immediateScanPending.Swap(false) {
				s.runPeriodicTick()
				interval := s.nextScanInterval()
				s.refreshScheduledNextScan(interval)
				timer.Reset(interval)
				continue
			}
			waitDur, shouldRunNow := s.computeWakeWaitDuration()
			if shouldRunNow {
				s.runPeriodicTick()
				interval := s.nextScanInterval()
				s.refreshScheduledNextScan(interval)
				timer.Reset(interval)
			} else {
				timer.Reset(waitDur)
			}
		case <-timer.C:
			s.immediateScanPending.Store(false)
			s.runPeriodicTick()
			interval := s.nextScanInterval()
			s.refreshScheduledNextScan(interval)
			timer.Reset(interval)
		}
	}
}

func (s *DistillationAuditService) throttleExpiryLoop() {
	interval := s.throttleCheckInterval
	if interval <= 0 {
		interval = defaultDistillationExpiryInterval
	}
	timer := time.NewTimer(interval)
	defer timer.Stop()

	for {
		select {
		case <-s.stopCh:
			return
		case <-timer.C:
			s.runThrottleExpiryOnce()
			timer.Reset(interval)
		}
	}
}

func (s *DistillationAuditService) runThrottleExpiryOnce() {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	release, acquired := tryAcquireSingletonLeaderLock(
		ctx, s.leaderLock, s.db, distillationScanLeaderKey+":expiry", s.instanceID, 30*time.Second,
	)
	if acquired {
		s.expireDueThrottles(ctx)
		release()
	}
	s.refreshRuntimePolicy(ctx)
}

func (s *DistillationAuditService) isAutoScanActiveSnapshot() (*DistillationAuditConfig, bool) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if !s.isRiskControlEnabled(ctx) {
		return nil, false
	}
	cfg, err := s.loadStoredConfig(ctx)
	if err != nil || cfg == nil || !cfg.Enabled || cfg.Mode == DistillationAuditModeOff {
		return cfg, false
	}
	return cfg, true
}

func (s *DistillationAuditService) refreshScheduledNextScan(delay time.Duration) {
	if _, active := s.isAutoScanActiveSnapshot(); !active {
		s.nextScanUnixNano.Store(0)
		return
	}
	s.nextScanUnixNano.Store(time.Now().Add(delay).UnixNano())
}

func (s *DistillationAuditService) computeWakeWaitDuration() (time.Duration, bool) {
	cfg, active := s.isAutoScanActiveSnapshot()
	interval := time.Duration(defaultDistillationScanIntervalMinutes) * time.Minute
	if cfg != nil && cfg.ScanIntervalMinutes > 0 {
		interval = time.Duration(cfg.ScanIntervalMinutes) * time.Minute
	}
	if !active {
		s.nextScanUnixNano.Store(0)
		return interval, false
	}
	s.lastScanMu.RLock()
	lastAt := s.lastScanAt
	s.lastScanMu.RUnlock()

	if lastAt.IsZero() {
		return 0, true
	}
	dueAt := lastAt.Add(interval)
	remaining := time.Until(dueAt)
	if remaining <= 0 {
		return 0, true
	}
	s.nextScanUnixNano.Store(dueAt.UnixNano())
	return remaining, false
}

func (s *DistillationAuditService) nextScanInterval() time.Duration {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	cfg, err := s.loadStoredConfig(ctx)
	if err != nil || cfg == nil || cfg.ScanIntervalMinutes <= 0 {
		return time.Duration(defaultDistillationScanIntervalMinutes) * time.Minute
	}
	return time.Duration(cfg.ScanIntervalMinutes) * time.Minute
}

func (s *DistillationAuditService) runPeriodicTick() {
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	release, acquired := tryAcquireSingletonLeaderLock(
		ctx, s.leaderLock, s.db, distillationScanLeaderKey, s.instanceID, distillationScanLeaderTTL,
	)
	if !acquired {
		return
	}
	defer release()

	s.expireDueThrottles(ctx)

	if !s.isRiskControlEnabled(ctx) {
		s.nextScanUnixNano.Store(0)
		return
	}
	cfg, err := s.loadStoredConfig(ctx)
	if err != nil || cfg == nil || !cfg.Enabled || cfg.Mode == DistillationAuditModeOff {
		s.nextScanUnixNano.Store(0)
		return
	}
	if _, err := s.executeScan(ctx, cfg, false); err != nil {
		slog.Warn("distillation_audit.periodic_scan_failed", "error", err)
	}
}

func (s *DistillationAuditService) cleanupLoop() {
	timer := time.NewTimer(5 * time.Minute)
	defer timer.Stop()

	for {
		select {
		case <-s.stopCh:
			return
		case <-timer.C:
			s.runCleanupOnce()
			timer.Reset(distillationCleanupInterval)
		}
	}
}

func (s *DistillationAuditService) runCleanupOnce() {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	release, acquired := tryAcquireSingletonLeaderLock(
		ctx, s.leaderLock, s.db, distillationScanLeaderKey+":cleanup", s.instanceID, time.Minute,
	)
	if !acquired {
		return
	}
	defer release()

	cfg, err := s.loadStoredConfig(ctx)
	if err != nil || cfg == nil {
		return
	}
	now := time.Now()
	hitBefore := now.Add(-time.Duration(cfg.HitRetentionDays) * 24 * time.Hour)
	nonHitBefore := now.Add(-time.Duration(cfg.NonHitRetentionDays) * 24 * time.Hour)
	res, err := s.repo.DeleteExpiredLogs(ctx, hitBefore, nonHitBefore)
	if err != nil {
		slog.Warn("distillation_audit.cleanup_failed", "error", err)
		return
	}
	if res != nil {
		s.lastCleanupAt.Store(res.FinishedAt.UnixNano())
		s.lastCleanupHit.Store(res.DeletedHit)
		s.lastCleanupNonHit.Store(res.DeletedNonHit)
	}
}

func (s *DistillationAuditService) GetConfig(ctx context.Context) (*DistillationAuditConfigView, error) {
	cfg, err := s.loadStoredConfig(ctx)
	if err != nil {
		return nil, err
	}
	return s.buildConfigView(ctx, cfg)
}

func (s *DistillationAuditService) UpdateConfig(
	ctx context.Context,
	input UpdateDistillationAuditConfigInput,
) (*DistillationAuditConfigView, error) {
	if s == nil || s.settingRepo == nil {
		return nil, infraerrors.InternalServer("SETTING_SERVICE_UNAVAILABLE", "系统设置仓储不可用")
	}
	s.configMu.Lock()
	defer s.configMu.Unlock()

	cfg, err := s.loadStoredConfig(ctx)
	if err != nil {
		return nil, err
	}
	wasActive := cfg.Enabled && cfg.Mode != DistillationAuditModeOff

	if input.Enabled != nil {
		cfg.Enabled = *input.Enabled
	}
	if input.Mode != nil {
		mode := strings.ToLower(strings.TrimSpace(*input.Mode))
		switch mode {
		case DistillationAuditModeOff, DistillationAuditModeObserve, DistillationAuditModeEnforce:
			cfg.Mode = mode
		default:
			return nil, infraerrors.BadRequest("INVALID_DISTILLATION_MODE", "无效的蒸馏审计模式")
		}
	}
	if input.WindowMinutes != nil {
		cfg.WindowMinutes = *input.WindowMinutes
	}
	if input.ScanIntervalMinutes != nil {
		cfg.ScanIntervalMinutes = *input.ScanIntervalMinutes
	}
	if input.CooldownMinutes != nil {
		cfg.CooldownMinutes = *input.CooldownMinutes
	}
	if input.MinRequests != nil {
		cfg.MinRequests = *input.MinRequests
	}
	if input.ScoreThreshold != nil {
		cfg.ScoreThreshold = *input.ScoreThreshold
	}
	if input.MinMatchedFeatures != nil {
		cfg.MinMatchedFeatures = *input.MinMatchedFeatures
	}
	if input.RecordNonHits != nil {
		cfg.RecordNonHits = *input.RecordNonHits
	}
	if input.AllGroups != nil {
		cfg.AllGroups = *input.AllGroups
	}
	if input.GroupIDs != nil {
		groupIDs := normalizeInt64IDs(*input.GroupIDs)
		if err := s.validateGroupIDs(ctx, groupIDs); err != nil {
			return nil, err
		}
		cfg.GroupIDs = groupIDs
	}
	if input.ExcludedAccountIDs != nil {
		cfg.ExcludedAccountIDs = normalizeExcludedAccountIDs(*input.ExcludedAccountIDs)
	}
	if input.AllowlistUserIDs != nil {
		cfg.AllowlistUserIDs = normalizeInt64IDs(*input.AllowlistUserIDs)
	}
	if input.RelayUserIDs != nil {
		cfg.RelayUserIDs = normalizeInt64IDs(*input.RelayUserIDs)
	}
	if input.ModelFilter != nil {
		if err := validateDistillationModelFilter(*input.ModelFilter); err != nil {
			return nil, err
		}
		cfg.ModelFilter = normalizeContentModerationModelFilter(*input.ModelFilter)
	}
	if input.Features != nil {
		cfg.Features = *input.Features
	}
	if input.StrikeWindowHours != nil {
		cfg.StrikeWindowHours = *input.StrikeWindowHours
	}
	if input.AutoThrottleEnabled != nil {
		cfg.AutoThrottleEnabled = *input.AutoThrottleEnabled
	}
	if input.ThrottleRPM != nil {
		cfg.ThrottleRPM = *input.ThrottleRPM
	}
	if input.ThrottleConcurrency != nil {
		cfg.ThrottleConcurrency = *input.ThrottleConcurrency
	}
	if input.ThrottleDurationMinutes != nil {
		cfg.ThrottleDurationMinutes = *input.ThrottleDurationMinutes
	}
	if input.CircuitBreakEnabled != nil {
		cfg.CircuitBreakEnabled = *input.CircuitBreakEnabled
	}
	if input.CircuitBreakStrikeThreshold != nil {
		cfg.CircuitBreakStrikeThreshold = *input.CircuitBreakStrikeThreshold
	}
	if input.CircuitBreakDurationMinutes != nil {
		cfg.CircuitBreakDurationMinutes = *input.CircuitBreakDurationMinutes
	}
	if input.DisableKeyEnabled != nil {
		cfg.DisableKeyEnabled = *input.DisableKeyEnabled
	}
	if input.DisableKeyStrikeThreshold != nil {
		cfg.DisableKeyStrikeThreshold = *input.DisableKeyStrikeThreshold
	}
	if input.AutoBanEnabled != nil {
		cfg.AutoBanEnabled = *input.AutoBanEnabled
	}
	if input.BanStrikeThreshold != nil {
		cfg.BanStrikeThreshold = *input.BanStrikeThreshold
	}
	if input.EmailOnHit != nil {
		cfg.EmailOnHit = *input.EmailOnHit
	}
	if input.HitRetentionDays != nil {
		cfg.HitRetentionDays = *input.HitRetentionDays
	}
	if input.NonHitRetentionDays != nil {
		cfg.NonHitRetentionDays = *input.NonHitRetentionDays
	}

	normalizeDistillationConfig(cfg)

	raw, err := json.Marshal(cfg)
	if err != nil {
		return nil, fmt.Errorf("marshal distillation audit config: %w", err)
	}
	if err := s.settingRepo.Set(ctx, SettingKeyDistillationAuditConfig, string(raw)); err != nil {
		return nil, fmt.Errorf("save distillation audit config: %w", err)
	}

	if s.repo != nil && len(cfg.AllowlistUserIDs) > 0 {
		for _, uid := range cfg.AllowlistUserIDs {
			_, _ = s.repo.DeleteFingerprintPenaltiesByUser(ctx, uid)
		}
	}
	s.refreshRuntimePolicy(ctx)

	nowActive := cfg.Enabled && cfg.Mode != DistillationAuditModeOff && s.isRiskControlEnabled(ctx)
	if nowActive {
		if !wasActive || s.autoScans.Load() == 0 {
			s.immediateScanPending.Store(true)
			if s.loopStarted.Load() {
				s.nextScanUnixNano.Store(time.Now().Add(200 * time.Millisecond).UnixNano())
			}
		}
	} else {
		s.immediateScanPending.Store(false)
		s.nextScanUnixNano.Store(0)
	}

	select {
	case s.wakeCh <- struct{}{}:
	default:
	}

	return s.buildConfigView(ctx, cfg)
}

func (s *DistillationAuditService) GetStatus(ctx context.Context) (*DistillationAuditRuntimeStatus, error) {
	cfg, err := s.loadStoredConfig(ctx)
	if err != nil {
		return nil, err
	}
	riskEnabled := s.isRiskControlEnabled(ctx)
	schedulerActive := s.loopStarted.Load() && riskEnabled && cfg.Enabled && cfg.Mode != DistillationAuditModeOff
	status := &DistillationAuditRuntimeStatus{
		Enabled:                    cfg.Enabled,
		RiskControlEnabled:         riskEnabled,
		SchedulerActive:            schedulerActive,
		Mode:                       cfg.Mode,
		WindowMinutes:              cfg.WindowMinutes,
		ScanIntervalMinutes:        cfg.ScanIntervalMinutes,
		Scanning:                   s.scanning.Load(),
		TotalScans:                 s.totalScans.Load(),
		AutoScans:                  s.autoScans.Load(),
		ManualScans:                s.manualScans.Load(),
		TotalEvaluatedUsers:        s.totalEvaluatedUsers.Load(),
		TotalHits:                  s.totalHits.Load(),
		TotalThrottled:             s.totalThrottled.Load(),
		TotalCircuitBroken:         s.totalCircuitBroken.Load(),
		TotalKeysDisabled:          s.totalKeysDisabled.Load(),
		TotalBanned:                s.totalBanned.Load(),
		TotalRestored:              s.totalRestored.Load(),
		ScanErrors:                 s.scanErrors.Load(),
		ActivePenalties:            []DistillationAuditPenalty{},
		ActiveFingerprintPenalties: []DistillationFingerprintPenalty{},
	}
	if schedulerActive {
		if nextNano := s.nextScanUnixNano.Load(); nextNano > 0 {
			t := time.Unix(0, nextNano).UTC()
			status.NextScanAt = &t
		}
	}

	s.lastScanMu.RLock()
	if !s.lastScanAt.IsZero() {
		t := s.lastScanAt
		status.LastScanAt = &t
	}
	status.LastScanSource = s.lastScanSource
	status.LastScanDurationMS = s.lastScanDurationMS
	status.LastScanCandidates = s.lastScanCandidates
	status.LastScanHits = s.lastScanHits
	status.LastScanError = s.lastScanError
	s.lastScanMu.RUnlock()

	if cleanupNano := s.lastCleanupAt.Load(); cleanupNano > 0 {
		t := time.Unix(0, cleanupNano)
		status.LastCleanupAt = &t
		status.LastCleanupDeletedHit = s.lastCleanupHit.Load()
		status.LastCleanupDeletedNonHit = s.lastCleanupNonHit.Load()
	}

	if s.repo != nil {
		s.expireDueThrottles(ctx)
		if penalties, pErr := s.repo.ListActivePenalties(ctx, 100); pErr == nil && len(penalties) > 0 {
			status.ActivePenalties = penalties
			for _, p := range penalties {
				switch p.Level {
				case DistillationPenaltyLevelThrottled:
					status.ActiveThrottledCount++
				case DistillationPenaltyLevelKeyDisabled:
					status.ActiveKeyDisabledCount++
				case DistillationPenaltyLevelBanned:
					status.ActiveBannedCount++
				}
			}
		}
		if fpPenalties, fpErr := s.repo.ListActiveFingerprintPenalties(ctx, time.Now().UTC(), 200); fpErr == nil && len(fpPenalties) > 0 {
			status.ActiveFingerprintPenalties = fpPenalties
			for _, fp := range fpPenalties {
				if fp.Level >= DistillationFPPenaltyLevelCircuitBroken {
					status.ActiveFPCircuitBrokenCount++
				} else {
					status.ActiveFPThrottledCount++
				}
			}
		}
	}
	return status, nil
}

func (s *DistillationAuditService) ListLogs(
	ctx context.Context,
	filter DistillationAuditLogFilter,
) ([]DistillationAuditLog, *pagination.PaginationResult, error) {
	if s == nil || s.repo == nil {
		return []DistillationAuditLog{}, &pagination.PaginationResult{Page: 1, PageSize: 20}, nil
	}
	return s.repo.ListLogs(ctx, filter)
}

func (s *DistillationAuditService) SearchAccounts(
	ctx context.Context,
	filter ContentModerationAccountSearchFilter,
) ([]ContentModerationExcludedAccount, error) {
	if s == nil || s.repo == nil {
		return []ContentModerationExcludedAccount{}, nil
	}
	filter.GroupIDs = normalizeInt64IDs(filter.GroupIDs)
	if !filter.AllGroups && len(filter.GroupIDs) == 0 {
		return []ContentModerationExcludedAccount{}, nil
	}
	items, err := s.repo.SearchExcludedAccounts(ctx, filter)
	if err != nil {
		return nil, err
	}
	if items == nil {
		return []ContentModerationExcludedAccount{}, nil
	}
	return items, nil
}

func (s *DistillationAuditService) SearchUsers(
	ctx context.Context,
	keyword string,
	limit int,
) ([]DistillationUserSummary, error) {
	if s == nil || s.repo == nil {
		return []DistillationUserSummary{}, nil
	}
	items, err := s.repo.SearchUsers(ctx, strings.TrimSpace(keyword), limit)
	if err != nil {
		return nil, err
	}
	if items == nil {
		return []DistillationUserSummary{}, nil
	}
	return items, nil
}

// RunManualScan triggers an immediate sliding-window scan (works even if automatic background scanning is disabled,
// evaluating under the currently configured mode; if mode == off, evaluates in observe mode so admins can preview).
func (s *DistillationAuditService) RunManualScan(ctx context.Context) (*DistillationAuditScanResult, error) {
	if s == nil || s.repo == nil {
		return nil, infraerrors.InternalServer("DISTILLATION_AUDIT_UNAVAILABLE", "蒸馏审计服务不可用")
	}
	cfg, err := s.loadStoredConfig(ctx)
	if err != nil {
		return nil, err
	}
	s.expireDueThrottles(ctx)
	return s.executeScan(ctx, cfg, true)
}

func (s *DistillationAuditService) RestoreUser(
	ctx context.Context,
	userID int64,
) (*DistillationAuditRestoreUserResult, error) {
	return s.RestoreUserFingerprint(ctx, userID, "")
}

func (s *DistillationAuditService) RestoreUserFingerprint(
	ctx context.Context,
	userID int64,
	fingerprint string,
) (*DistillationAuditRestoreUserResult, error) {
	if s == nil {
		return nil, infraerrors.InternalServer("DISTILLATION_AUDIT_UNAVAILABLE", "蒸馏审计服务不可用")
	}
	if userID <= 0 {
		return nil, infraerrors.BadRequest("INVALID_USER_ID", "用户 ID 无效")
	}
	fp := strings.TrimSpace(fingerprint)
	if fp != "" {
		if s.repo != nil {
			if err := s.repo.DeleteFingerprintPenalty(ctx, userID, fp); err != nil {
				return nil, err
			}
		}
		s.fpRateMu.Lock()
		delete(s.localFPRPM, distillationFPKey{UserID: userID, Fingerprint: fp})
		delete(s.localFPInflight, distillationFPKey{UserID: userID, Fingerprint: fp})
		s.fpRateMu.Unlock()

		s.refreshRuntimePolicy(ctx)
		s.totalRestored.Add(1)

		userStatus := StatusActive
		if s.userRepo != nil {
			if u, uErr := s.userRepo.GetByID(ctx, userID); uErr == nil && u != nil {
				userStatus = u.Status
			}
		}
		return &DistillationAuditRestoreUserResult{
			UserID:               userID,
			ClientFingerprint:    fp,
			Status:               userStatus,
			RestoredAPIKeyIDs:    []int64{},
			RestoredFingerprints: 1,
		}, nil
	}

	if s.userRepo == nil {
		return nil, infraerrors.InternalServer("DISTILLATION_USER_REPOSITORY_UNAVAILABLE", "用户仓储不可用")
	}
	user, err := s.userRepo.GetByID(ctx, userID)
	if err != nil {
		if errors.Is(err, ErrUserNotFound) {
			return nil, infraerrors.NotFound("USER_NOT_FOUND", "用户不存在")
		}
		return nil, fmt.Errorf("get distillation restore user: %w", err)
	}

	var penalty *DistillationAuditPenalty
	if s.repo != nil {
		penalty, err = s.repo.GetPenaltyByUserID(ctx, userID)
		if err != nil {
			return nil, fmt.Errorf("get distillation penalty for restore: %w", err)
		}
	}

	var fields UserUpdateFields
	restoredLimits := false
	if user.Status != StatusActive {
		user.Status = StatusActive
		fields.Status = true
	}
	if penalty != nil {
		if penalty.AppliedRPMLimit != nil && user.RPMLimit == *penalty.AppliedRPMLimit {
			user.RPMLimit = penalty.OriginalRPMLimit
			fields.RPMLimit = true
			restoredLimits = true
		}
		if penalty.AppliedConcurrency != nil && user.Concurrency == *penalty.AppliedConcurrency {
			user.Concurrency = penalty.OriginalConcurrency
			fields.Concurrency = true
			restoredLimits = true
		}
	}
	if !fields.IsEmpty() {
		if err := s.userRepo.Update(ctx, user, fields); err != nil {
			return nil, fmt.Errorf("update distillation restore user: %w", err)
		}
	}

	restoredKeyIDs := make([]int64, 0)
	if penalty != nil && s.apiKeyRepo != nil && len(penalty.DisabledAPIKeyIDs) > 0 {
		for _, keyID := range penalty.DisabledAPIKeyIDs {
			if keyID <= 0 {
				continue
			}
			key, kErr := s.apiKeyRepo.GetByID(ctx, keyID)
			if kErr != nil || key == nil || key.UserID != userID {
				continue
			}
			if key.Status == StatusAPIKeyDisabled {
				key.Status = StatusAPIKeyActive
				if uErr := s.apiKeyRepo.Update(ctx, key, APIKeyUpdateFields{Status: true}); uErr == nil {
					restoredKeyIDs = append(restoredKeyIDs, keyID)
				}
			}
		}
	}

	restoredFPs := 0
	if s.repo != nil {
		if penalty != nil {
			_ = s.repo.DeletePenalty(ctx, userID)
		}
		if n, dErr := s.repo.DeleteFingerprintPenaltiesByUser(ctx, userID); dErr == nil {
			restoredFPs = n
		}
	}
	s.fpRateMu.Lock()
	for k := range s.localFPRPM {
		if k.UserID == userID {
			delete(s.localFPRPM, k)
		}
	}
	for k := range s.localFPInflight {
		if k.UserID == userID {
			delete(s.localFPInflight, k)
		}
	}
	s.fpRateMu.Unlock()

	if s.authCacheInvalidator != nil {
		s.authCacheInvalidator.InvalidateAuthCacheByUserID(ctx, userID)
	}
	s.refreshRuntimePolicy(ctx)
	s.totalRestored.Add(1)

	return &DistillationAuditRestoreUserResult{
		UserID:               userID,
		Status:               user.Status,
		RestoredLimits:       restoredLimits,
		RestoredAPIKeyIDs:    restoredKeyIDs,
		RestoredFingerprints: restoredFPs,
	}, nil
}

func (s *DistillationAuditService) executeScan(
	ctx context.Context,
	cfg *DistillationAuditConfig,
	manual bool,
) (*DistillationAuditScanResult, error) {
	s.scanMu.Lock()
	defer s.scanMu.Unlock()

	s.scanning.Store(true)
	defer s.scanning.Store(false)

	started := time.Now()
	windowEnd := started.UTC()
	windowStart := windowEnd.Add(-time.Duration(cfg.WindowMinutes) * time.Minute)

	scanSource := "auto"
	if manual {
		scanSource = "manual"
	}

	effectiveMode := cfg.Mode
	if manual && effectiveMode == DistillationAuditModeOff {
		effectiveMode = DistillationAuditModeObserve
	}
	enforceMode := effectiveMode == DistillationAuditModeEnforce

	// Flush buffered sub-fingerprint traffic buckets so the scan evaluates up-to-date live metrics.
	_ = s.FlushTrafficBuckets(ctx)

	immuneSet := make(map[int64]struct{}, len(cfg.AllowlistUserIDs))
	for _, uid := range cfg.AllowlistUserIDs {
		if uid > 0 {
			immuneSet[uid] = struct{}{}
		}
	}
	relaySet := make(map[int64]struct{}, len(cfg.RelayUserIDs))
	for _, uid := range cfg.RelayUserIDs {
		if uid > 0 {
			if _, immune := immuneSet[uid]; !immune {
				relaySet[uid] = struct{}{}
			}
		}
	}

	candidates, err := s.repo.AggregateUserWindows(ctx, DistillationWindowQueryParams{
		WindowStart:        windowStart,
		WindowEnd:          windowEnd,
		MinRequests:        cfg.MinRequests,
		AllGroups:          cfg.AllGroups,
		GroupIDs:           cfg.GroupIDs,
		ExcludedAccountIDs: cfg.ExcludedAccountIDs,
		AllowlistUserIDs:   cfg.AllowlistUserIDs,
		RelayUserIDs:       cfg.RelayUserIDs,
		ModelFilter:        cfg.ModelFilter,
		ScriptUAKeywords:   cfg.Features.ScriptUAKeywords,
		Limit:              500,
	})
	durationMS := time.Since(started).Milliseconds()
	if err != nil {
		s.scanErrors.Add(1)
		s.recordLastScan(started, scanSource, durationMS, 0, 0, err.Error())
		return nil, err
	}

	allowlist := s.loadAllowlistedUsers(ctx)
	evalDurInt := int(durationMS)
	thresholdSnapshot := DistillationThresholdSnapshot{
		MinRequests:        cfg.MinRequests,
		ScoreThreshold:     cfg.ScoreThreshold,
		MinMatchedFeatures: cfg.MinMatchedFeatures,
		Features:           cfg.Features,
	}

	res := &DistillationAuditScanResult{
		WindowStart:    windowStart,
		WindowEnd:      windowEnd,
		FlaggedRecords: []DistillationAuditLog{},
	}

	evaluatedCount := 0
	for _, agg := range candidates {
		// Non-relay exemption allowlist ("免死金牌"): skip distillation audit completely.
		if _, immune := immuneSet[agg.UserID]; immune {
			continue
		}
		evaluatedCount++

		effectiveWinStart := windowStart
		effectiveWinMinutes := cfg.WindowMinutes
		if !agg.EffectiveWindowStart.IsZero() && agg.EffectiveWindowStart.After(windowStart) && agg.EffectiveWindowStart.Before(windowEnd) {
			effectiveWinStart = agg.EffectiveWindowStart
			effectiveWinMinutes = int(math.Ceil(windowEnd.Sub(effectiveWinStart).Minutes()))
			if effectiveWinMinutes < 1 {
				effectiveWinMinutes = 1
			}
		}

		eval := EvaluateDistillationAggregate(agg, cfg, effectiveWinMinutes)
		if !eval.Flagged && !cfg.RecordNonHits {
			continue
		}

		fp := strings.TrimSpace(agg.ClientFingerprint)
		isSubFingerprint := fp != "" && fp != "legacy:user"
		_, isRelayUser := relaySet[agg.UserID]

		// Cooldown deduplication prevents repeated strikes within the same overlapping window.
		// Sub-fingerprint mode scopes cooldown to (user_id, client_fingerprint) so one end-user's
		// penalty cooldown behind a relay never shields a different offending end-user.
		if eval.Flagged && cfg.CooldownMinutes > 0 {
			since := started.Add(-time.Duration(cfg.CooldownMinutes) * time.Minute)
			var (
				recent bool
				rErr   error
			)
			if isSubFingerprint {
				recent, rErr = s.repo.HasRecentFlaggedFingerprintSince(ctx, agg.UserID, fp, since, enforceMode)
			} else {
				recent, rErr = s.repo.HasRecentFlaggedByUserSince(ctx, agg.UserID, since, enforceMode)
			}
			if rErr == nil && recent {
				continue
			}
		}

		uid := agg.UserID
		entry := &DistillationAuditLog{
			WindowStart:       effectiveWinStart,
			WindowEnd:         windowEnd,
			WindowMinutes:     effectiveWinMinutes,
			UserID:            &uid,
			UserEmail:         agg.UserEmail,
			UserStatus:        agg.UserStatus,
			ClientFingerprint: fp,
			FingerprintSource: strings.TrimSpace(agg.FingerprintSource),
			IsRelayUser:       isRelayUser,
			APIKeyID:          agg.TopAPIKeyID,
			APIKeyName:        agg.TopAPIKeyName,
			GroupID:           agg.TopGroupID,
			GroupName:         agg.TopGroupName,
			Provider:          agg.TopProvider,
			Model:             agg.TopModel,
			Endpoint:          agg.TopEndpoint,
			UserAgent:         agg.TopUserAgent,
			Mode:              effectiveMode,
			Action:            DistillationAuditActionNone,
			Flagged:           eval.Flagged,
			RiskLevel:         eval.RiskLevel,
			HighestFeature:    eval.HighestFeature,
			RiskScore:         eval.RiskScore,
			ScoreThreshold:    cfg.ScoreThreshold,
			MatchedFeatures:   eval.MatchedFeatures,
			FeatureScores:     eval.FeatureScores,
			MetricsSnapshot:   eval.Metrics,
			ThresholdSnapshot: thresholdSnapshot,
			EvalDurationMS:    &evalDurInt,
		}

		var (
			penaltyToSave   *DistillationAuditPenalty
			fpPenaltyToSave *DistillationFingerprintPenalty
		)
		if eval.Flagged {
			res.Hits++
			s.totalHits.Add(1)

			_, isAllowlisted := allowlist[agg.UserID]
			if isAllowlisted || agg.UserRole == RoleAdmin {
				entry.Action = DistillationAuditActionAllowlistSkip
				entry.ActionDetail = "风控白名单或管理员豁免，仅记录不执行处罚"
			} else {
				priorStrikes := 0
				distinctFPs := 1
				if agg.DistinctFingerprints > 1 {
					distinctFPs = agg.DistinctFingerprints
				}
				if cfg.StrikeWindowHours > 0 {
					strikeSince := started.Add(-time.Duration(cfg.StrikeWindowHours) * time.Hour)
					if isSubFingerprint {
						if n, cErr := s.repo.CountFlaggedFingerprintByUserSince(ctx, agg.UserID, fp, strikeSince, enforceMode); cErr == nil {
							priorStrikes = n
						}
						if enforceMode {
							if d, dErr := s.repo.CountDistinctFlaggedFingerprintsByUserSince(ctx, agg.UserID, fp, strikeSince); dErr == nil && d > distinctFPs {
								distinctFPs = d
							}
						}
					} else {
						if n, cErr := s.repo.CountFlaggedByUserSince(ctx, agg.UserID, strikeSince, enforceMode); cErr == nil {
							priorStrikes = n
						}
					}
				}
				fpStrikes := priorStrikes + 1
				entry.StrikeCount = fpStrikes

				if enforceMode {
					penaltyToSave, fpPenaltyToSave = s.applyGraduatedEnforcement(
						ctx, cfg, agg, entry, isRelayUser, isSubFingerprint, fpStrikes, distinctFPs, started,
					)
					if entry.AutoBanned {
						res.Banned++
						s.totalBanned.Add(1)
					} else if entry.KeyDisabled {
						res.KeysDisabled++
						s.totalKeysDisabled.Add(1)
					} else if entry.Action == DistillationAuditActionFPCircuitBreak {
						res.CircuitBroken++
						s.totalCircuitBroken.Add(1)
					} else if entry.AutoThrottled {
						res.Throttled++
						s.totalThrottled.Add(1)
					}
				} else {
					entry.Action = DistillationAuditActionObserve
					entry.ActionDetail = "观察模式命中，未执行自动限制"
				}

				s.sendHitEmails(ctx, cfg, entry)
			}
		}

		if err := s.repo.CreateLog(ctx, entry); err != nil {
			slog.Warn("distillation_audit.create_log_failed", "user_id", agg.UserID, "error", err)
			continue
		}
		if penaltyToSave != nil {
			logID := entry.ID
			penaltyToSave.LastLogID = &logID
			if pErr := s.repo.UpsertPenalty(ctx, penaltyToSave); pErr != nil {
				slog.Warn("distillation_audit.upsert_penalty_failed", "user_id", agg.UserID, "error", pErr)
			}
			entry.PenaltyLevel = penaltyToSave.Level
		}
		if fpPenaltyToSave != nil {
			logID := entry.ID
			fpPenaltyToSave.LastLogID = &logID
			if fpErr := s.repo.UpsertFingerprintPenalty(ctx, fpPenaltyToSave); fpErr != nil {
				slog.Warn("distillation_audit.upsert_fp_penalty_failed", "user_id", agg.UserID, "fp", fpPenaltyToSave.ClientFingerprint, "error", fpErr)
			}
			if entry.PenaltyLevel < fpPenaltyToSave.Level {
				entry.PenaltyLevel = fpPenaltyToSave.Level
			}
		}
		if entry.Flagged {
			res.FlaggedRecords = append(res.FlaggedRecords, *entry)
		}
	}

	res.Candidates = evaluatedCount
	s.refreshRuntimePolicy(ctx)

	totalDur := time.Since(started).Milliseconds()
	res.DurationMS = totalDur
	s.totalScans.Add(1)
	if manual {
		s.manualScans.Add(1)
	} else {
		s.autoScans.Add(1)
	}
	s.totalEvaluatedUsers.Add(int64(evaluatedCount))
	s.recordLastScan(started, scanSource, totalDur, evaluatedCount, res.Hits, "")
	return res, nil
}

func (s *DistillationAuditService) applyGraduatedEnforcement(
	ctx context.Context,
	cfg *DistillationAuditConfig,
	agg DistillationUserWindowAggregate,
	entry *DistillationAuditLog,
	isRelayUser bool,
	isSubFingerprint bool,
	fpStrikes int,
	distinctFPs int,
	now time.Time,
) (*DistillationAuditPenalty, *DistillationFingerprintPenalty) {
	if s.userRepo == nil {
		entry.Action = DistillationAuditActionObserve
		entry.ActionDetail = "用户仓储未注入，降级为仅记录"
		return nil, nil
	}
	user, err := s.userRepo.GetByID(ctx, agg.UserID)
	if err != nil || user == nil {
		slog.Warn("distillation_audit.get_user_failed", "user_id", agg.UserID, "error", err)
		entry.Action = DistillationAuditActionObserve
		entry.ActionDetail = "读取用户信息失败，未执行自动处置"
		return nil, nil
	}
	if user.IsAdmin() {
		entry.Action = DistillationAuditActionAllowlistSkip
		entry.ActionDetail = "管理员账号自动豁免处罚"
		return nil, nil
	}

	// Sub-Fingerprint-First Enforcement (Option 2):
	//  - Single offending sub-fingerprint (or ANY hit under a protected Relay Account):
	//    Tier 1 precision throttles ONLY (user_id, client_fingerprint);
	//    Tier 2 circuit-breaks ONLY (user_id, client_fingerprint) with HTTP 429;
	//    NEVER disables API keys or bans the account for relay stations or single-terminal hits.
	//  - Non-Relay Account rotating across multiple distinct sub-fingerprints:
	//    Escalates to Disable Triggering API Key (>= DisableKeyStrikeThreshold distinct FPs)
	//    and Auto-Ban User Account (>= BanStrikeThreshold distinct FPs).
	if isSubFingerprint {
		fp := strings.TrimSpace(agg.ClientFingerprint)
		buildFPCircuitBreak := func() *DistillationFingerprintPenalty {
			zero := 0
			dur := cfg.CircuitBreakDurationMinutes
			if dur <= 0 {
				dur = defaultDistillationCircuitBreakDurationMinutes
			}
			tNow := now.UTC()
			return &DistillationFingerprintPenalty{
				UserID:             user.ID,
				UserEmail:          user.Email,
				UserStatus:         user.Status,
				ClientFingerprint:  fp,
				FingerprintSource:  strings.TrimSpace(agg.FingerprintSource),
				IsRelayUser:        isRelayUser,
				Level:              DistillationFPPenaltyLevelCircuitBroken,
				AppliedRPMLimit:    &zero,
				AppliedConcurrency: &zero,
				StrikeCount:        fpStrikes,
				SampleAPIKeyID:     agg.TopAPIKeyID,
				SampleAPIKeyName:   agg.TopAPIKeyName,
				SampleModel:        agg.TopModel,
				SampleUserAgent:    agg.TopUserAgent,
				ThrottledAt:        tNow,
				ExpiresAt:          tNow.Add(time.Duration(dur) * time.Minute),
			}
		}

		// Account-level multi-fingerprint rotation escalation (strictly skipped for Relay Accounts)
		if !isRelayUser {
			existingPenalty, _ := s.repo.GetPenaltyByUserID(ctx, agg.UserID)
			accountPenalty := &DistillationAuditPenalty{
				UserID:              user.ID,
				UserEmail:           user.Email,
				UserStatus:          user.Status,
				OriginalRPMLimit:    user.RPMLimit,
				OriginalConcurrency: user.Concurrency,
				DisabledAPIKeyIDs:   []int64{},
			}
			if existingPenalty != nil {
				accountPenalty.OriginalRPMLimit = existingPenalty.OriginalRPMLimit
				accountPenalty.OriginalConcurrency = existingPenalty.OriginalConcurrency
				accountPenalty.AppliedRPMLimit = existingPenalty.AppliedRPMLimit
				accountPenalty.AppliedConcurrency = existingPenalty.AppliedConcurrency
				accountPenalty.DisabledAPIKeyIDs = append([]int64{}, existingPenalty.DisabledAPIKeyIDs...)
				accountPenalty.ThrottledAt = existingPenalty.ThrottledAt
				accountPenalty.ThrottleExpiresAt = existingPenalty.ThrottleExpiresAt
			}

			if cfg.AutoBanEnabled && cfg.BanStrikeThreshold > 0 && distinctFPs >= cfg.BanStrikeThreshold {
				if user.Status != StatusDisabled {
					user.Status = StatusDisabled
					if uErr := s.userRepo.Update(ctx, user, UserUpdateFields{Status: true}); uErr != nil {
						slog.Warn("distillation_audit.ban_user_failed", "user_id", user.ID, "error", uErr)
						entry.Action = DistillationAuditActionObserve
						entry.ActionDetail = "自动禁用账号写库失败"
						return nil, nil
					}
				}
				if s.authCacheInvalidator != nil {
					s.authCacheInvalidator.InvalidateAuthCacheByUserID(ctx, user.ID)
				}
				accountPenalty.Level = DistillationPenaltyLevelBanned
				accountPenalty.UserStatus = StatusDisabled
				entry.UserStatus = StatusDisabled
				entry.StrikeCount = distinctFPs
				entry.Action = DistillationAuditActionBanUser
				entry.AutoBanned = true
				entry.ActionDetail = fmt.Sprintf(
					"三级对抗封号：非中转账号在周期内轮换 %d/%d 个不同子指纹继续蒸馏，已自动封禁账号",
					distinctFPs, cfg.BanStrikeThreshold,
				)
				return accountPenalty, nil
			}

			if cfg.DisableKeyEnabled && cfg.DisableKeyStrikeThreshold > 0 && distinctFPs >= cfg.DisableKeyStrikeThreshold &&
				agg.TopAPIKeyID != nil && *agg.TopAPIKeyID > 0 && s.apiKeyRepo != nil {
				keyID := *agg.TopAPIKeyID
				key, kErr := s.apiKeyRepo.GetByID(ctx, keyID)
				if kErr == nil && key != nil && key.UserID == user.ID {
					if key.Status != StatusAPIKeyDisabled {
						key.Status = StatusAPIKeyDisabled
						if uErr := s.apiKeyRepo.Update(ctx, key, APIKeyUpdateFields{Status: true}); uErr != nil {
							slog.Warn("distillation_audit.disable_key_failed", "api_key_id", keyID, "error", uErr)
						} else {
							accountPenalty.DisabledAPIKeyIDs = appendUniqueInt64(accountPenalty.DisabledAPIKeyIDs, keyID)
							entry.KeyDisabled = true
						}
					} else {
						accountPenalty.DisabledAPIKeyIDs = appendUniqueInt64(accountPenalty.DisabledAPIKeyIDs, keyID)
						entry.KeyDisabled = true
					}
				}
				if s.authCacheInvalidator != nil {
					s.authCacheInvalidator.InvalidateAuthCacheByUserID(ctx, user.ID)
				}
				if entry.KeyDisabled {
					accountPenalty.Level = DistillationPenaltyLevelKeyDisabled
					entry.StrikeCount = distinctFPs
					entry.Action = DistillationAuditActionDisableKey
					keyLabel := entry.APIKeyName
					if keyLabel == "" {
						keyLabel = fmt.Sprintf("#%d", keyID)
					}
					fpBlock := buildFPCircuitBreak()
					entry.ActionDetail = fmt.Sprintf(
						"多指纹对抗升级：检测到 %d/%d 个不同子指纹轮换蒸馏，已禁用 API Key「%s」并熔断当前子指纹 %s",
						distinctFPs, cfg.DisableKeyStrikeThreshold, keyLabel, fp,
					)
					return accountPenalty, fpBlock
				}
			}
		}

		// Tier 2: Sub-Fingerprint Circuit Break (same sub-fingerprint repeated hit)
		if cfg.CircuitBreakEnabled && cfg.CircuitBreakStrikeThreshold > 0 && fpStrikes >= cfg.CircuitBreakStrikeThreshold {
			fpBlock := buildFPCircuitBreak()
			entry.Action = DistillationAuditActionFPCircuitBreak
			relayNote := "不影响同账号其他终端"
			if isRelayUser {
				relayNote = "中转保护生效，不封 Key 不封号，不影响其他终端"
			}
			entry.ActionDetail = fmt.Sprintf(
				"二级子指纹熔断：子指纹 %s 累计命中 %d/%d 次，已精准拦截 %d 分钟（HTTP 429，%s）",
				fp, fpStrikes, cfg.CircuitBreakStrikeThreshold, cfg.CircuitBreakDurationMinutes, relayNote,
			)
			return nil, fpBlock
		}

		// Tier 1: Sub-Fingerprint Dynamic Throttle
		if cfg.AutoThrottleEnabled {
			rpm := cfg.ThrottleRPM
			conc := cfg.ThrottleConcurrency
			tNow := now.UTC()
			fpThrottle := &DistillationFingerprintPenalty{
				UserID:             user.ID,
				UserEmail:          user.Email,
				UserStatus:         user.Status,
				ClientFingerprint:  fp,
				FingerprintSource:  strings.TrimSpace(agg.FingerprintSource),
				IsRelayUser:        isRelayUser,
				Level:              DistillationFPPenaltyLevelThrottled,
				AppliedRPMLimit:    &rpm,
				AppliedConcurrency: &conc,
				StrikeCount:        fpStrikes,
				SampleAPIKeyID:     agg.TopAPIKeyID,
				SampleAPIKeyName:   agg.TopAPIKeyName,
				SampleModel:        agg.TopModel,
				SampleUserAgent:    agg.TopUserAgent,
				ThrottledAt:        tNow,
				ExpiresAt:          tNow.Add(time.Duration(cfg.ThrottleDurationMinutes) * time.Minute),
			}
			entry.Action = DistillationAuditActionFPThrottle
			entry.AutoThrottled = true
			relayNote := "不影响同账号其他终端"
			if isRelayUser {
				relayNote = "中转保护生效，不影响其他下游用户"
			}
			entry.ActionDetail = fmt.Sprintf(
				"一级子指纹精准限速：仅限制子指纹 %s 为 RPM≤%d、并发≤%d（持续 %d 分钟自动恢复，%s）",
				fp, cfg.ThrottleRPM, cfg.ThrottleConcurrency, cfg.ThrottleDurationMinutes, relayNote,
			)
			return nil, fpThrottle
		}

		entry.Action = DistillationAuditActionObserve
		entry.ActionDetail = "未开启子指纹限流或熔断动作，仅记录风险"
		return nil, nil
	}

	existingPenalty, _ := s.repo.GetPenaltyByUserID(ctx, agg.UserID)
	penalty := &DistillationAuditPenalty{
		UserID:              user.ID,
		UserEmail:           user.Email,
		UserStatus:          user.Status,
		OriginalRPMLimit:    user.RPMLimit,
		OriginalConcurrency: user.Concurrency,
		DisabledAPIKeyIDs:   []int64{},
	}
	if existingPenalty != nil {
		penalty.OriginalRPMLimit = existingPenalty.OriginalRPMLimit
		penalty.OriginalConcurrency = existingPenalty.OriginalConcurrency
		penalty.AppliedRPMLimit = existingPenalty.AppliedRPMLimit
		penalty.AppliedConcurrency = existingPenalty.AppliedConcurrency
		penalty.DisabledAPIKeyIDs = append([]int64{}, existingPenalty.DisabledAPIKeyIDs...)
		penalty.ThrottledAt = existingPenalty.ThrottledAt
		penalty.ThrottleExpiresAt = existingPenalty.ThrottleExpiresAt
	}

	if !isRelayUser {
		// Legacy Tier 3: Account Auto-Ban
		if cfg.AutoBanEnabled && cfg.BanStrikeThreshold > 0 && entry.StrikeCount >= cfg.BanStrikeThreshold {
			if user.Status != StatusDisabled {
				user.Status = StatusDisabled
				if uErr := s.userRepo.Update(ctx, user, UserUpdateFields{Status: true}); uErr != nil {
					slog.Warn("distillation_audit.ban_user_failed", "user_id", user.ID, "error", uErr)
					entry.Action = DistillationAuditActionObserve
					entry.ActionDetail = "自动禁用账号写库失败"
					return nil, nil
				}
			}
			if s.authCacheInvalidator != nil {
				s.authCacheInvalidator.InvalidateAuthCacheByUserID(ctx, user.ID)
			}
			penalty.Level = DistillationPenaltyLevelBanned
			penalty.UserStatus = StatusDisabled
			entry.UserStatus = StatusDisabled
			entry.Action = DistillationAuditActionBanUser
			entry.AutoBanned = true
			entry.ActionDetail = fmt.Sprintf("三级处置：累计命中 %d/%d 次，已自动封禁账号", entry.StrikeCount, cfg.BanStrikeThreshold)
			return penalty, nil
		}

		// Legacy Tier 2: Triggering API Key Disable (+ keep/apply throttle)
		if cfg.DisableKeyEnabled && cfg.DisableKeyStrikeThreshold > 0 && entry.StrikeCount >= cfg.DisableKeyStrikeThreshold &&
			agg.TopAPIKeyID != nil && *agg.TopAPIKeyID > 0 && s.apiKeyRepo != nil {
			keyID := *agg.TopAPIKeyID
			key, kErr := s.apiKeyRepo.GetByID(ctx, keyID)
			if kErr == nil && key != nil && key.UserID == user.ID {
				if key.Status != StatusAPIKeyDisabled {
					key.Status = StatusAPIKeyDisabled
					if uErr := s.apiKeyRepo.Update(ctx, key, APIKeyUpdateFields{Status: true}); uErr != nil {
						slog.Warn("distillation_audit.disable_key_failed", "api_key_id", keyID, "error", uErr)
					} else {
						penalty.DisabledAPIKeyIDs = appendUniqueInt64(penalty.DisabledAPIKeyIDs, keyID)
						entry.KeyDisabled = true
					}
				} else {
					penalty.DisabledAPIKeyIDs = appendUniqueInt64(penalty.DisabledAPIKeyIDs, keyID)
					entry.KeyDisabled = true
				}
			}
			if cfg.AutoThrottleEnabled {
				s.applyThrottleToUser(ctx, cfg, user, penalty, now)
				entry.AutoThrottled = true
			}
			if s.authCacheInvalidator != nil {
				s.authCacheInvalidator.InvalidateAuthCacheByUserID(ctx, user.ID)
			}
			if entry.KeyDisabled {
				penalty.Level = DistillationPenaltyLevelKeyDisabled
				entry.Action = DistillationAuditActionDisableKey
				keyLabel := entry.APIKeyName
				if keyLabel == "" {
					keyLabel = fmt.Sprintf("#%d", keyID)
				}
				entry.ActionDetail = fmt.Sprintf("二级处置：累计命中 %d/%d 次，已禁用 API Key「%s」", entry.StrikeCount, cfg.DisableKeyStrikeThreshold, keyLabel)
				if entry.AutoThrottled {
					entry.ActionDetail += fmt.Sprintf(" 并维持限速 (RPM≤%d, 并发≤%d)", cfg.ThrottleRPM, cfg.ThrottleConcurrency)
				}
				return penalty, nil
			}
		}
	}

	// Legacy Tier 1: Dynamic RPM & Concurrency Throttling
	if cfg.AutoThrottleEnabled {
		applied := s.applyThrottleToUser(ctx, cfg, user, penalty, now)
		if applied {
			if s.authCacheInvalidator != nil {
				s.authCacheInvalidator.InvalidateAuthCacheByUserID(ctx, user.ID)
			}
			if penalty.Level < DistillationPenaltyLevelThrottled {
				penalty.Level = DistillationPenaltyLevelThrottled
			}
			entry.Action = DistillationAuditActionThrottle
			entry.AutoThrottled = true
			entry.ActionDetail = fmt.Sprintf(
				"一级处置：动态限速 RPM≤%d、并发≤%d（持续 %d 分钟自动恢复）",
				cfg.ThrottleRPM, cfg.ThrottleConcurrency, cfg.ThrottleDurationMinutes,
			)
			return penalty, nil
		}
	}

	entry.Action = DistillationAuditActionObserve
	entry.ActionDetail = "未开启可用处置动作，仅记录风险"
	return nil, nil
}

func (s *DistillationAuditService) applyThrottleToUser(
	ctx context.Context,
	cfg *DistillationAuditConfig,
	user *User,
	penalty *DistillationAuditPenalty,
	now time.Time,
) bool {
	var fields UserUpdateFields
	if cfg.ThrottleRPM > 0 && (user.RPMLimit == 0 || user.RPMLimit > cfg.ThrottleRPM) {
		user.RPMLimit = cfg.ThrottleRPM
		fields.RPMLimit = true
		rpmCopy := cfg.ThrottleRPM
		penalty.AppliedRPMLimit = &rpmCopy
	} else if penalty.AppliedRPMLimit != nil && user.RPMLimit == *penalty.AppliedRPMLimit {
		// Already throttled at target RPM; refresh expiration window.
	}
	if cfg.ThrottleConcurrency > 0 && (user.Concurrency <= 0 || user.Concurrency > cfg.ThrottleConcurrency) {
		user.Concurrency = cfg.ThrottleConcurrency
		fields.Concurrency = true
		concCopy := cfg.ThrottleConcurrency
		penalty.AppliedConcurrency = &concCopy
	}
	if !fields.IsEmpty() {
		if err := s.userRepo.Update(ctx, user, fields); err != nil {
			slog.Warn("distillation_audit.throttle_user_failed", "user_id", user.ID, "error", err)
			return false
		}
	}
	tNow := now.UTC()
	exp := tNow.Add(time.Duration(cfg.ThrottleDurationMinutes) * time.Minute)
	penalty.ThrottledAt = &tNow
	penalty.ThrottleExpiresAt = &exp
	return true
}

func (s *DistillationAuditService) expireDueThrottles(ctx context.Context) {
	if s == nil || s.repo == nil {
		return
	}
	now := time.Now().UTC()
	if deletedFP, fpErr := s.repo.DeleteExpiredFingerprintPenalties(ctx, now); fpErr == nil && deletedFP > 0 {
		s.totalRestored.Add(deletedFP)
	}
	if s.userRepo == nil {
		return
	}
	expired, err := s.repo.ListExpiredThrottlePenalties(ctx, now)
	if err != nil || len(expired) == 0 {
		return
	}
	for _, p := range expired {
		user, uErr := s.userRepo.GetByID(ctx, p.UserID)
		if uErr == nil && user != nil {
			var fields UserUpdateFields
			if p.AppliedRPMLimit != nil && user.RPMLimit == *p.AppliedRPMLimit {
				user.RPMLimit = p.OriginalRPMLimit
				fields.RPMLimit = true
			}
			if p.AppliedConcurrency != nil && user.Concurrency == *p.AppliedConcurrency {
				user.Concurrency = p.OriginalConcurrency
				fields.Concurrency = true
			}
			if !fields.IsEmpty() {
				if err := s.userRepo.Update(ctx, user, fields); err != nil {
					slog.Warn("distillation_audit.expire_throttle_restore_failed", "user_id", p.UserID, "error", err)
					continue
				}
				if s.authCacheInvalidator != nil {
					s.authCacheInvalidator.InvalidateAuthCacheByUserID(ctx, p.UserID)
				}
			}
		}
		if err := s.repo.DeletePenalty(ctx, p.UserID); err == nil {
			s.totalRestored.Add(1)
		}
	}
}

func (s *DistillationAuditService) sendHitEmails(
	ctx context.Context,
	cfg *DistillationAuditConfig,
	entry *DistillationAuditLog,
) {
	if s == nil || s.emailService == nil || strings.TrimSpace(entry.UserEmail) == "" {
		return
	}
	if !cfg.EmailOnHit && !entry.AutoBanned {
		return
	}
	siteName := s.siteName(ctx)
	var subject, body string
	if entry.AutoBanned {
		subject = fmt.Sprintf("[%s] 账户已被禁用（反蒸馏风控） / Account Disabled", sanitizeEmailHeader(siteName))
		body = fmt.Sprintf(
			"您好 %s，\n\n您的账户因连续触发反蒸馏高频批处理风控策略（风险评分 %.1f / %.1f，累计命中 %d 次）已被系统自动禁用。\n统计窗口：%d 分钟，请求数：%d，缓存命中率：%.1f%%。\n如有疑问请联系站点管理员。\n",
			emailRecipientName(entry.UserEmail),
			entry.RiskScore, entry.ScoreThreshold, entry.StrikeCount,
			entry.WindowMinutes, entry.MetricsSnapshot.RequestCount, entry.MetricsSnapshot.CacheHitPercent,
		)
	} else {
		subject = fmt.Sprintf("[%s] 账户风控提醒（蒸馏审计） / Risk Control Notice", sanitizeEmailHeader(siteName))
		body = fmt.Sprintf(
			"您好 %s，\n\n您的账户在最近 %d 分钟内的调用特征触发了反蒸馏风控预警（风险评分 %.1f / %.1f，处置结果：%s）。\n请求数：%d，缓存命中率：%.1f%%，持续饱和度：%.1f%%。\n请避免使用无上下文批量脚本高频刷取模型，持续触发可能导致密钥或账号被禁用。\n",
			emailRecipientName(entry.UserEmail),
			entry.WindowMinutes, entry.RiskScore, entry.ScoreThreshold, entry.ActionDetail,
			entry.MetricsSnapshot.RequestCount, entry.MetricsSnapshot.CacheHitPercent, entry.MetricsSnapshot.DutyCyclePercent,
		)
	}
	if err := s.emailService.SendEmail(ctx, entry.UserEmail, subject, body); err != nil {
		slog.Warn("distillation_audit.send_email_failed", "email", entry.UserEmail, "error", err)
		return
	}
	entry.EmailSent = true
}

func EvaluateDistillationAggregate(
	agg DistillationUserWindowAggregate,
	cfg *DistillationAuditConfig,
	windowMinutes int,
) DistillationEvaluation {
	if windowMinutes <= 0 {
		windowMinutes = defaultDistillationWindowMinutes
	}
	reqCount := agg.RequestCount
	totalInputSide := agg.InputTokens + agg.CacheCreationTokens + agg.CacheReadTokens
	cacheHitPct := 0.0
	if totalInputSide > 0 {
		cacheHitPct = roundDistillationMetric(float64(agg.CacheReadTokens) * 100.0 / float64(totalInputSide))
	}
	dutyCyclePct := roundDistillationMetric(math.Min(100, float64(agg.ActiveMinutes)*100.0/float64(windowMinutes)))
	syncPct := 0.0
	noSessionPct := 0.0
	scriptUAPct := 0.0
	if reqCount > 0 {
		syncPct = roundDistillationMetric(float64(agg.SyncRequests) * 100.0 / float64(reqCount))
		noSessionPct = roundDistillationMetric(float64(agg.NoSessionRequests) * 100.0 / float64(reqCount))
		scriptUAPct = roundDistillationMetric(float64(agg.ScriptUARequests) * 100.0 / float64(reqCount))
	}
	avgRPM := roundDistillationMetric(float64(reqCount) / float64(windowMinutes))

	metrics := DistillationMetricsSnapshot{
		RequestCount:        reqCount,
		WindowMinutes:       windowMinutes,
		AvgRPM:              avgRPM,
		ActiveMinutes:       agg.ActiveMinutes,
		DutyCyclePercent:    dutyCyclePct,
		InputTokens:         agg.InputTokens,
		OutputTokens:        agg.OutputTokens,
		CacheCreationTokens: agg.CacheCreationTokens,
		CacheReadTokens:     agg.CacheReadTokens,
		TotalInputSide:      totalInputSide,
		CacheHitPercent:     cacheHitPct,
		SyncRequests:        agg.SyncRequests,
		SyncRatioPercent:    syncPct,
		NoSessionRequests:   agg.NoSessionRequests,
		NoSessionPercent:    noSessionPct,
		ScriptUARequests:    agg.ScriptUARequests,
		ScriptUAPercent:     scriptUAPct,
		AvgOutputTokens:     roundDistillationMetric(agg.AvgOutputTokens),
		AvgDurationMS:       roundDistillationMetric(agg.AvgDurationMS),
		StddevDurationMS:    roundDistillationMetric(agg.StddevDurationMS),
		DistinctAPIKeys:     agg.DistinctAPIKeys,
		DistinctModels:      agg.DistinctModels,
		TotalCost:           agg.TotalCost,
	}

	f := cfg.Features
	featureScores := map[string]float64{
		DistillationFeatureLowCacheHit:        0,
		DistillationFeatureHighDutyCycle:      0,
		DistillationFeatureHighSyncRatio:      0,
		DistillationFeatureScriptUANoSession:  0,
		DistillationFeatureBatchOutputProfile: 0,
	}
	matched := make([]string, 0, 5)
	totalScore := 0.0
	highestFeature := ""
	highestFeatureScore := -1.0

	recordHit := func(feature string, weight float64) {
		featureScores[feature] = weight
		matched = append(matched, feature)
		totalScore += weight
		if weight > highestFeatureScore {
			highestFeatureScore = weight
			highestFeature = feature
		}
	}

	if f.LowCacheHitEnabled && totalInputSide >= f.MinTokensForCacheEval && cacheHitPct <= f.MaxCacheHitPercent {
		recordHit(DistillationFeatureLowCacheHit, f.LowCacheHitWeight)
	}
	if f.HighDutyCycleEnabled && dutyCyclePct >= f.MinDutyCyclePercent {
		recordHit(DistillationFeatureHighDutyCycle, f.HighDutyCycleWeight)
	}
	if f.HighSyncRatioEnabled && syncPct >= f.MinSyncRatioPercent {
		recordHit(DistillationFeatureHighSyncRatio, f.HighSyncRatioWeight)
	}
	if f.ScriptUANoSessionEnabled && scriptUAPct >= f.MinScriptUARatioPercent && noSessionPct >= f.MinNoSessionRatioPercent {
		recordHit(DistillationFeatureScriptUANoSession, f.ScriptUANoSessionWeight)
	}
	if f.BatchOutputEnabled && ((f.MinAvgOutputTokens > 0 && metrics.AvgOutputTokens >= f.MinAvgOutputTokens) ||
		(f.HighRPMThreshold > 0 && avgRPM >= f.HighRPMThreshold)) {
		recordHit(DistillationFeatureBatchOutputProfile, f.BatchOutputWeight)
	}

	totalScore = roundDistillationMetric(totalScore)
	flagged := reqCount >= cfg.MinRequests &&
		len(matched) >= cfg.MinMatchedFeatures &&
		totalScore >= cfg.ScoreThreshold

	riskLevel := DistillationRiskLow
	if flagged {
		if totalScore >= math.Max(85, cfg.ScoreThreshold+20) {
			riskLevel = DistillationRiskCritical
		} else {
			riskLevel = DistillationRiskHigh
		}
	} else if totalScore >= cfg.ScoreThreshold*0.6 {
		riskLevel = DistillationRiskMedium
	}

	return DistillationEvaluation{
		Flagged:         flagged,
		RiskLevel:       riskLevel,
		RiskScore:       totalScore,
		HighestFeature:  highestFeature,
		MatchedFeatures: matched,
		FeatureScores:   featureScores,
		Metrics:         metrics,
	}
}

func (s *DistillationAuditService) loadStoredConfig(ctx context.Context) (*DistillationAuditConfig, error) {
	cfg := defaultDistillationAuditConfig()
	if s == nil || s.settingRepo == nil {
		normalizeDistillationConfig(&cfg)
		return &cfg, nil
	}
	raw, err := s.settingRepo.GetValue(ctx, SettingKeyDistillationAuditConfig)
	if err != nil {
		if errors.Is(err, ErrSettingNotFound) {
			normalizeDistillationConfig(&cfg)
			return &cfg, nil
		}
		return nil, fmt.Errorf("get distillation audit config: %w", err)
	}
	if strings.TrimSpace(raw) != "" {
		if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
			slog.Warn("distillation_audit.unmarshal_config_failed", "error", err)
		}
	}
	normalizeDistillationConfig(&cfg)
	return &cfg, nil
}

func (s *DistillationAuditService) buildConfigView(
	ctx context.Context,
	cfg *DistillationAuditConfig,
) (*DistillationAuditConfigView, error) {
	excluded := make([]ContentModerationExcludedAccount, 0, len(cfg.ExcludedAccountIDs))
	if len(cfg.ExcludedAccountIDs) > 0 && s != nil && s.repo != nil {
		fetched, err := s.repo.ListExcludedAccountsByIDs(ctx, cfg.ExcludedAccountIDs)
		if err == nil {
			byID := make(map[int64]ContentModerationExcludedAccount, len(fetched))
			for _, item := range fetched {
				byID[item.ID] = item
			}
			for _, id := range cfg.ExcludedAccountIDs {
				if item, ok := byID[id]; ok {
					excluded = append(excluded, item)
				} else {
					excluded = append(excluded, ContentModerationExcludedAccount{ID: id, Name: fmt.Sprintf("#%d", id)})
				}
			}
		}
	}
	return &DistillationAuditConfigView{
		DistillationAuditConfig: *cfg,
		ExcludedAccounts:        excluded,
		AllowlistUsers:          s.resolveUserSummaries(ctx, cfg.AllowlistUserIDs),
		RelayUsers:              s.resolveUserSummaries(ctx, cfg.RelayUserIDs),
	}, nil
}

func (s *DistillationAuditService) resolveUserSummaries(ctx context.Context, ids []int64) []DistillationUserSummary {
	out := make([]DistillationUserSummary, 0, len(ids))
	if len(ids) == 0 {
		return out
	}
	byID := make(map[int64]DistillationUserSummary, len(ids))
	if s != nil && s.repo != nil {
		if fetched, err := s.repo.ListUsersByIDs(ctx, ids); err == nil {
			for _, u := range fetched {
				byID[u.ID] = u
			}
		}
	}
	for _, id := range ids {
		if item, ok := byID[id]; ok {
			out = append(out, item)
			continue
		}
		if s != nil && s.userRepo != nil {
			if u, err := s.userRepo.GetByID(ctx, id); err == nil && u != nil {
				out = append(out, DistillationUserSummary{
					ID:       u.ID,
					Email:    u.Email,
					Username: u.Username,
					Status:   u.Status,
					Role:     u.Role,
				})
				continue
			}
		}
		out = append(out, DistillationUserSummary{ID: id, Email: fmt.Sprintf("UID #%d", id), Status: StatusActive})
	}
	return out
}

func (s *DistillationAuditService) validateGroupIDs(ctx context.Context, groupIDs []int64) error {
	if len(groupIDs) == 0 || s == nil || s.groupRepo == nil {
		return nil
	}
	for _, id := range groupIDs {
		if _, err := s.groupRepo.GetByID(ctx, id); err != nil {
			return infraerrors.BadRequest("INVALID_GROUP_ID", fmt.Sprintf("分组 #%d 不存在", id))
		}
	}
	return nil
}

func (s *DistillationAuditService) isRiskControlEnabled(ctx context.Context) bool {
	if s == nil || s.settingRepo == nil {
		return false
	}
	raw, err := s.settingRepo.GetValue(ctx, SettingKeyRiskControlEnabled)
	if err != nil {
		return false
	}
	return strings.TrimSpace(raw) == "true"
}

func (s *DistillationAuditService) loadAllowlistedUsers(ctx context.Context) map[int64]struct{} {
	if s == nil || s.settingRepo == nil {
		return map[int64]struct{}{}
	}
	raw, err := s.settingRepo.GetValue(ctx, SettingKeyCyberPolicyUserAllowlist)
	if err != nil || strings.TrimSpace(raw) == "" {
		return map[int64]struct{}{}
	}
	parsed, err := ParseCyberPolicyUserAllowlist(raw)
	if err != nil || parsed == nil {
		return map[int64]struct{}{}
	}
	return parsed
}

func (s *DistillationAuditService) siteName(ctx context.Context) string {
	if s != nil && s.settingRepo != nil {
		if v, err := s.settingRepo.GetValue(ctx, SettingKeySiteName); err == nil && strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return "Sub2API"
}

func (s *DistillationAuditService) recordLastScan(at time.Time, source string, durationMS int64, candidates, hits int, errMsg string) {
	s.lastScanMu.Lock()
	defer s.lastScanMu.Unlock()
	s.lastScanAt = at
	s.lastScanSource = source
	s.lastScanDurationMS = durationMS
	s.lastScanCandidates = candidates
	s.lastScanHits = hits
	s.lastScanError = errMsg
}

func validateDistillationModelFilter(filter ContentModerationModelFilter) error {
	switch strings.ToLower(strings.TrimSpace(filter.Type)) {
	case "", ContentModerationModelFilterAll, ContentModerationModelFilterInclude, ContentModerationModelFilterExclude:
		return nil
	default:
		return infraerrors.BadRequest("INVALID_MODEL_FILTER", "无效的模型过滤模式")
	}
}

func normalizeDistillationConfig(cfg *DistillationAuditConfig) {
	if cfg == nil {
		return
	}
	switch cfg.Mode {
	case DistillationAuditModeOff, DistillationAuditModeObserve, DistillationAuditModeEnforce:
	default:
		cfg.Mode = DistillationAuditModeObserve
	}
	cfg.WindowMinutes = clampInt(cfg.WindowMinutes, minDistillationWindowMinutes, maxDistillationWindowMinutes, defaultDistillationWindowMinutes)
	cfg.ScanIntervalMinutes = clampInt(cfg.ScanIntervalMinutes, minDistillationScanIntervalMinutes, maxDistillationScanIntervalMinutes, defaultDistillationScanIntervalMinutes)
	cfg.CooldownMinutes = clampInt(cfg.CooldownMinutes, minDistillationCooldownMinutes, maxDistillationCooldownMinutes, defaultDistillationCooldownMinutes)
	cfg.MinRequests = clampInt(cfg.MinRequests, minDistillationMinRequests, maxDistillationMinRequests, defaultDistillationMinRequests)
	if cfg.ScoreThreshold < 5 || cfg.ScoreThreshold > 200 {
		cfg.ScoreThreshold = defaultDistillationScoreThreshold
	}
	cfg.MinMatchedFeatures = clampInt(cfg.MinMatchedFeatures, 1, 5, defaultDistillationMinMatchedFeatures)
	cfg.GroupIDs = normalizeInt64IDs(cfg.GroupIDs)
	cfg.ExcludedAccountIDs = normalizeExcludedAccountIDs(cfg.ExcludedAccountIDs)
	cfg.AllowlistUserIDs = normalizeInt64IDs(cfg.AllowlistUserIDs)
	cfg.RelayUserIDs = excludeInt64IDs(normalizeInt64IDs(cfg.RelayUserIDs), cfg.AllowlistUserIDs)
	cfg.ModelFilter = normalizeContentModerationModelFilter(cfg.ModelFilter)

	cfg.Features.LowCacheHitWeight = clampFloat(cfg.Features.LowCacheHitWeight, 0, 100)
	cfg.Features.MaxCacheHitPercent = clampFloat(cfg.Features.MaxCacheHitPercent, 0, 100)
	if cfg.Features.MinTokensForCacheEval < 0 {
		cfg.Features.MinTokensForCacheEval = 0
	}
	cfg.Features.HighDutyCycleWeight = clampFloat(cfg.Features.HighDutyCycleWeight, 0, 100)
	cfg.Features.MinDutyCyclePercent = clampFloat(cfg.Features.MinDutyCyclePercent, 1, 100)
	cfg.Features.HighSyncRatioWeight = clampFloat(cfg.Features.HighSyncRatioWeight, 0, 100)
	cfg.Features.MinSyncRatioPercent = clampFloat(cfg.Features.MinSyncRatioPercent, 1, 100)
	cfg.Features.ScriptUANoSessionWeight = clampFloat(cfg.Features.ScriptUANoSessionWeight, 0, 100)
	cfg.Features.MinScriptUARatioPercent = clampFloat(cfg.Features.MinScriptUARatioPercent, 1, 100)
	cfg.Features.MinNoSessionRatioPercent = clampFloat(cfg.Features.MinNoSessionRatioPercent, 1, 100)
	cfg.Features.ScriptUAKeywords = normalizeDistillationKeywords(cfg.Features.ScriptUAKeywords)
	cfg.Features.BatchOutputWeight = clampFloat(cfg.Features.BatchOutputWeight, 0, 100)
	if cfg.Features.MinAvgOutputTokens < 0 {
		cfg.Features.MinAvgOutputTokens = 0
	}
	if cfg.Features.HighRPMThreshold < 0 {
		cfg.Features.HighRPMThreshold = 0
	}

	cfg.StrikeWindowHours = clampInt(cfg.StrikeWindowHours, 1, 720, defaultDistillationStrikeWindowHours)
	cfg.ThrottleRPM = clampInt(cfg.ThrottleRPM, 1, 5000, defaultDistillationThrottleRPM)
	cfg.ThrottleConcurrency = clampInt(cfg.ThrottleConcurrency, 1, 200, defaultDistillationThrottleConcurrency)
	cfg.ThrottleDurationMinutes = clampInt(cfg.ThrottleDurationMinutes, 5, 10080, defaultDistillationThrottleDurationMinutes)
	cfg.CircuitBreakStrikeThreshold = clampInt(cfg.CircuitBreakStrikeThreshold, 1, 100, defaultDistillationCircuitBreakStrikeThreshold)
	cfg.CircuitBreakDurationMinutes = clampInt(cfg.CircuitBreakDurationMinutes, 5, 10080, defaultDistillationCircuitBreakDurationMinutes)
	cfg.DisableKeyStrikeThreshold = clampInt(cfg.DisableKeyStrikeThreshold, 1, 100, defaultDistillationDisableKeyStrikeThreshold)
	cfg.BanStrikeThreshold = clampInt(cfg.BanStrikeThreshold, 1, 100, defaultDistillationBanStrikeThreshold)
	cfg.HitRetentionDays = clampInt(cfg.HitRetentionDays, 1, 3650, defaultDistillationHitRetentionDays)
	cfg.NonHitRetentionDays = clampInt(cfg.NonHitRetentionDays, 1, maxDistillationNonHitRetentionDays, defaultDistillationNonHitRetentionDays)
}

func excludeInt64IDs(ids []int64, excluded []int64) []int64 {
	if len(ids) == 0 || len(excluded) == 0 {
		return ids
	}
	exSet := make(map[int64]struct{}, len(excluded))
	for _, id := range excluded {
		exSet[id] = struct{}{}
	}
	out := make([]int64, 0, len(ids))
	for _, id := range ids {
		if _, skip := exSet[id]; !skip {
			out = append(out, id)
		}
	}
	return out
}

func normalizeDistillationKeywords(raw []string) []string {
	if raw == nil {
		return DefaultDistillationScriptUAKeywords()
	}
	seen := make(map[string]struct{}, len(raw))
	out := make([]string, 0, len(raw))
	for _, item := range raw {
		v := strings.ToLower(strings.TrimSpace(item))
		if v == "" {
			continue
		}
		if _, ok := seen[v]; ok {
			continue
		}
		seen[v] = struct{}{}
		out = append(out, v)
		if len(out) >= 100 {
			break
		}
	}
	return out
}

func clampInt(v, minV, maxV, defaultV int) int {
	if v <= 0 {
		return defaultV
	}
	if v < minV {
		return minV
	}
	if v > maxV {
		return maxV
	}
	return v
}

func clampFloat(v, minV, maxV float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return minV
	}
	if v < minV {
		return minV
	}
	if v > maxV {
		return maxV
	}
	return v
}

func roundDistillationMetric(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return math.Round(v*100) / 100
}

func appendUniqueInt64(slice []int64, val int64) []int64 {
	for _, item := range slice {
		if item == val {
			return slice
		}
	}
	return append(slice, val)
}
