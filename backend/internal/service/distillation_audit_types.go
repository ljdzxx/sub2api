package service

import (
	"context"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
)

const (
	DistillationAuditModeOff     = "off"
	DistillationAuditModeObserve = "observe"
	DistillationAuditModeEnforce = "enforce"

	DistillationAuditActionNone           = "none"
	DistillationAuditActionObserve        = "observe"
	DistillationAuditActionAllowlistSkip  = "allowlist_skip"
	DistillationAuditActionFPThrottle     = "fp_throttle"
	DistillationAuditActionFPCircuitBreak = "fp_circuit_break"
	DistillationAuditActionThrottle       = "throttle"
	DistillationAuditActionDisableKey     = "disable_key"
	DistillationAuditActionBanUser        = "ban_user"

	DistillationFPSourceExplicitUser    = "explicit_user"
	DistillationFPSourceTemplate        = "template"
	DistillationFPSourceMultiTurn       = "multi_turn"
	DistillationFPSourceStatelessBucket = "stateless_bucket"
	DistillationFPSourceFPRotation      = "fp_rotation"
	DistillationFPSourceLegacy          = "legacy"

	DistillationFPPenaltyLevelThrottled     = 1
	DistillationFPPenaltyLevelCircuitBroken = 2

	DistillationRiskLow      = "low"
	DistillationRiskMedium   = "medium"
	DistillationRiskHigh     = "high"
	DistillationRiskCritical = "critical"

	DistillationFeatureLowCacheHit        = "low_cache_hit"
	DistillationFeatureHighDutyCycle      = "high_duty_cycle"
	DistillationFeatureHighSyncRatio      = "high_sync_ratio"
	DistillationFeatureScriptUANoSession  = "script_ua_no_session"
	DistillationFeatureBatchOutputProfile = "batch_output_profile"

	DistillationPenaltyLevelThrottled   = 1
	DistillationPenaltyLevelKeyDisabled = 2
	DistillationPenaltyLevelBanned      = 3
)

type DistillationFeatureThresholds struct {
	LowCacheHitEnabled       bool     `json:"low_cache_hit_enabled"`
	LowCacheHitWeight        float64  `json:"low_cache_hit_weight"`
	MaxCacheHitPercent       float64  `json:"max_cache_hit_percent"`
	MinTokensForCacheEval    int64    `json:"min_tokens_for_cache_eval"`
	HighDutyCycleEnabled     bool     `json:"high_duty_cycle_enabled"`
	HighDutyCycleWeight      float64  `json:"high_duty_cycle_weight"`
	MinDutyCyclePercent      float64  `json:"min_duty_cycle_percent"`
	HighSyncRatioEnabled     bool     `json:"high_sync_ratio_enabled"`
	HighSyncRatioWeight      float64  `json:"high_sync_ratio_weight"`
	MinSyncRatioPercent      float64  `json:"min_sync_ratio_percent"`
	ScriptUANoSessionEnabled bool     `json:"script_ua_no_session_enabled"`
	ScriptUANoSessionWeight  float64  `json:"script_ua_no_session_weight"`
	MinScriptUARatioPercent  float64  `json:"min_script_ua_ratio_percent"`
	MinNoSessionRatioPercent float64  `json:"min_no_session_ratio_percent"`
	ScriptUAKeywords         []string `json:"script_ua_keywords"`
	BatchOutputEnabled       bool     `json:"batch_output_enabled"`
	BatchOutputWeight        float64  `json:"batch_output_weight"`
	MinAvgOutputTokens       float64  `json:"min_avg_output_tokens"`
	HighRPMThreshold         float64  `json:"high_rpm_threshold"`
}

type DistillationUserSummary struct {
	ID       int64  `json:"id"`
	Email    string `json:"email"`
	Username string `json:"username,omitempty"`
	Status   string `json:"status"`
	Role     string `json:"role,omitempty"`
}

type DistillationAuditConfig struct {
	Enabled                     bool                          `json:"enabled"`
	Mode                        string                        `json:"mode"`
	WindowMinutes               int                           `json:"window_minutes"`
	ScanIntervalMinutes         int                           `json:"scan_interval_minutes"`
	CooldownMinutes             int                           `json:"cooldown_minutes"`
	MinRequests                 int                           `json:"min_requests"`
	ScoreThreshold              float64                       `json:"score_threshold"`
	MinMatchedFeatures          int                           `json:"min_matched_features"`
	RecordNonHits               bool                          `json:"record_non_hits"`
	AllGroups                   bool                          `json:"all_groups"`
	GroupIDs                    []int64                       `json:"group_ids"`
	ExcludedAccountIDs          []int64                       `json:"excluded_account_ids"`
	AllowlistUserIDs            []int64                       `json:"allowlist_user_ids"`
	RelayUserIDs                []int64                       `json:"relay_user_ids"`
	ModelFilter                 ContentModerationModelFilter  `json:"model_filter"`
	Features                    DistillationFeatureThresholds `json:"features"`
	StrikeWindowHours           int                           `json:"strike_window_hours"`
	AutoThrottleEnabled         bool                          `json:"auto_throttle_enabled"`
	ThrottleRPM                 int                           `json:"throttle_rpm"`
	ThrottleConcurrency         int                           `json:"throttle_concurrency"`
	ThrottleDurationMinutes     int                           `json:"throttle_duration_minutes"`
	CircuitBreakEnabled         bool                          `json:"circuit_break_enabled"`
	CircuitBreakStrikeThreshold int                           `json:"circuit_break_strike_threshold"`
	CircuitBreakDurationMinutes int                           `json:"circuit_break_duration_minutes"`
	DisableKeyEnabled           bool                          `json:"disable_key_enabled"`
	DisableKeyStrikeThreshold   int                           `json:"disable_key_strike_threshold"`
	AutoBanEnabled              bool                          `json:"auto_ban_enabled"`
	BanStrikeThreshold          int                           `json:"ban_strike_threshold"`
	EmailOnHit                  bool                          `json:"email_on_hit"`
	HitRetentionDays            int                           `json:"hit_retention_days"`
	NonHitRetentionDays         int                           `json:"non_hit_retention_days"`
}

type DistillationAuditConfigView struct {
	DistillationAuditConfig
	ExcludedAccounts []ContentModerationExcludedAccount `json:"excluded_accounts"`
	AllowlistUsers   []DistillationUserSummary          `json:"allowlist_users"`
	RelayUsers       []DistillationUserSummary          `json:"relay_users"`
}

type UpdateDistillationAuditConfigInput struct {
	Enabled                     *bool                          `json:"enabled"`
	Mode                        *string                        `json:"mode"`
	WindowMinutes               *int                           `json:"window_minutes"`
	ScanIntervalMinutes         *int                           `json:"scan_interval_minutes"`
	CooldownMinutes             *int                           `json:"cooldown_minutes"`
	MinRequests                 *int                           `json:"min_requests"`
	ScoreThreshold              *float64                       `json:"score_threshold"`
	MinMatchedFeatures          *int                           `json:"min_matched_features"`
	RecordNonHits               *bool                          `json:"record_non_hits"`
	AllGroups                   *bool                          `json:"all_groups"`
	GroupIDs                    *[]int64                       `json:"group_ids"`
	ExcludedAccountIDs          *[]int64                       `json:"excluded_account_ids"`
	AllowlistUserIDs            *[]int64                       `json:"allowlist_user_ids"`
	RelayUserIDs                *[]int64                       `json:"relay_user_ids"`
	ModelFilter                 *ContentModerationModelFilter  `json:"model_filter"`
	Features                    *DistillationFeatureThresholds `json:"features"`
	StrikeWindowHours           *int                           `json:"strike_window_hours"`
	AutoThrottleEnabled         *bool                          `json:"auto_throttle_enabled"`
	ThrottleRPM                 *int                           `json:"throttle_rpm"`
	ThrottleConcurrency         *int                           `json:"throttle_concurrency"`
	ThrottleDurationMinutes     *int                           `json:"throttle_duration_minutes"`
	CircuitBreakEnabled         *bool                          `json:"circuit_break_enabled"`
	CircuitBreakStrikeThreshold *int                           `json:"circuit_break_strike_threshold"`
	CircuitBreakDurationMinutes *int                           `json:"circuit_break_duration_minutes"`
	DisableKeyEnabled           *bool                          `json:"disable_key_enabled"`
	DisableKeyStrikeThreshold   *int                           `json:"disable_key_strike_threshold"`
	AutoBanEnabled              *bool                          `json:"auto_ban_enabled"`
	BanStrikeThreshold          *int                           `json:"ban_strike_threshold"`
	EmailOnHit                  *bool                          `json:"email_on_hit"`
	HitRetentionDays            *int                           `json:"hit_retention_days"`
	NonHitRetentionDays         *int                           `json:"non_hit_retention_days"`
}

type DistillationMetricsSnapshot struct {
	RequestCount        int     `json:"request_count"`
	WindowMinutes       int     `json:"window_minutes"`
	AvgRPM              float64 `json:"avg_rpm"`
	ActiveMinutes       int     `json:"active_minutes"`
	DutyCyclePercent    float64 `json:"duty_cycle_percent"`
	InputTokens         int64   `json:"input_tokens"`
	OutputTokens        int64   `json:"output_tokens"`
	CacheCreationTokens int64   `json:"cache_creation_tokens"`
	CacheReadTokens     int64   `json:"cache_read_tokens"`
	TotalInputSide      int64   `json:"total_input_side"`
	CacheHitPercent     float64 `json:"cache_hit_percent"`
	SyncRequests        int     `json:"sync_requests"`
	SyncRatioPercent    float64 `json:"sync_ratio_percent"`
	NoSessionRequests   int     `json:"no_session_requests"`
	NoSessionPercent    float64 `json:"no_session_percent"`
	ScriptUARequests    int     `json:"script_ua_requests"`
	ScriptUAPercent     float64 `json:"script_ua_percent"`
	AvgOutputTokens     float64 `json:"avg_output_tokens"`
	AvgDurationMS       float64 `json:"avg_duration_ms"`
	StddevDurationMS    float64 `json:"stddev_duration_ms"`
	DistinctAPIKeys     int     `json:"distinct_api_keys"`
	DistinctModels      int     `json:"distinct_models"`
	TotalCost           float64 `json:"total_cost"`
}

type DistillationThresholdSnapshot struct {
	MinRequests        int                           `json:"min_requests"`
	ScoreThreshold     float64                       `json:"score_threshold"`
	MinMatchedFeatures int                           `json:"min_matched_features"`
	Features           DistillationFeatureThresholds `json:"features"`
}

type DistillationAuditLog struct {
	ID                int64                         `json:"id"`
	WindowStart       time.Time                     `json:"window_start"`
	WindowEnd         time.Time                     `json:"window_end"`
	WindowMinutes     int                           `json:"window_minutes"`
	UserID            *int64                        `json:"user_id,omitempty"`
	UserEmail         string                        `json:"user_email"`
	UserStatus        string                        `json:"user_status,omitempty"`
	ClientFingerprint string                        `json:"client_fingerprint,omitempty"`
	FingerprintSource string                        `json:"fingerprint_source,omitempty"`
	IsRelayUser       bool                          `json:"is_relay_user,omitempty"`
	PenaltyLevel      int                           `json:"penalty_level,omitempty"`
	APIKeyID          *int64                        `json:"api_key_id,omitempty"`
	APIKeyName        string                        `json:"api_key_name"`
	GroupID           *int64                        `json:"group_id,omitempty"`
	GroupName         string                        `json:"group_name"`
	Provider          string                        `json:"provider"`
	Model             string                        `json:"model"`
	Endpoint          string                        `json:"endpoint"`
	UserAgent         string                        `json:"user_agent"`
	Mode              string                        `json:"mode"`
	Action            string                        `json:"action"`
	ActionDetail      string                        `json:"action_detail"`
	Flagged           bool                          `json:"flagged"`
	RiskLevel         string                        `json:"risk_level"`
	HighestFeature    string                        `json:"highest_feature"`
	RiskScore         float64                       `json:"risk_score"`
	ScoreThreshold    float64                       `json:"score_threshold"`
	MatchedFeatures   []string                      `json:"matched_features"`
	FeatureScores     map[string]float64            `json:"feature_scores"`
	MetricsSnapshot   DistillationMetricsSnapshot   `json:"metrics_snapshot"`
	ThresholdSnapshot DistillationThresholdSnapshot `json:"threshold_snapshot"`
	StrikeCount       int                           `json:"strike_count"`
	AutoThrottled     bool                          `json:"auto_throttled"`
	KeyDisabled       bool                          `json:"key_disabled"`
	AutoBanned        bool                          `json:"auto_banned"`
	EmailSent         bool                          `json:"email_sent"`
	EvalDurationMS    *int                          `json:"eval_duration_ms,omitempty"`
	CreatedAt         time.Time                     `json:"created_at"`
}

type DistillationAuditPenalty struct {
	UserID              int64      `json:"user_id"`
	UserEmail           string     `json:"user_email"`
	UserStatus          string     `json:"user_status"`
	Level               int        `json:"level"`
	OriginalRPMLimit    int        `json:"original_rpm_limit"`
	OriginalConcurrency int        `json:"original_concurrency"`
	AppliedRPMLimit     *int       `json:"applied_rpm_limit,omitempty"`
	AppliedConcurrency  *int       `json:"applied_concurrency,omitempty"`
	DisabledAPIKeyIDs   []int64    `json:"disabled_api_key_ids"`
	ThrottledAt         *time.Time `json:"throttled_at,omitempty"`
	ThrottleExpiresAt   *time.Time `json:"throttle_expires_at,omitempty"`
	LastLogID           *int64     `json:"last_log_id,omitempty"`
	CreatedAt           time.Time  `json:"created_at"`
	UpdatedAt           time.Time  `json:"updated_at"`
}

type DistillationFingerprintPenalty struct {
	UserID             int64     `json:"user_id"`
	UserEmail          string    `json:"user_email"`
	UserStatus         string    `json:"user_status"`
	ClientFingerprint  string    `json:"client_fingerprint"`
	FingerprintSource  string    `json:"fingerprint_source"`
	IsRelayUser        bool      `json:"is_relay_user"`
	Level              int       `json:"level"`
	AppliedRPMLimit    *int      `json:"applied_rpm_limit,omitempty"`
	AppliedConcurrency *int      `json:"applied_concurrency,omitempty"`
	StrikeCount        int       `json:"strike_count"`
	SampleAPIKeyID     *int64    `json:"sample_api_key_id,omitempty"`
	SampleAPIKeyName   string    `json:"sample_api_key_name,omitempty"`
	SampleModel        string    `json:"sample_model,omitempty"`
	SampleUserAgent    string    `json:"sample_user_agent,omitempty"`
	ThrottledAt        time.Time `json:"throttled_at"`
	ExpiresAt          time.Time `json:"expires_at"`
	LastLogID          *int64    `json:"last_log_id,omitempty"`
	CreatedAt          time.Time `json:"created_at"`
	UpdatedAt          time.Time `json:"updated_at"`
}

type DistillationAuditLogFilter struct {
	Pagination pagination.PaginationParams
	Result     string
	GroupID    *int64
	Search     string
	From       *time.Time
	To         *time.Time
}

type DistillationAuditRuntimeStatus struct {
	Enabled                    bool                             `json:"enabled"`
	RiskControlEnabled         bool                             `json:"risk_control_enabled"`
	SchedulerActive            bool                             `json:"scheduler_active"`
	Mode                       string                           `json:"mode"`
	WindowMinutes              int                              `json:"window_minutes"`
	ScanIntervalMinutes        int                              `json:"scan_interval_minutes"`
	Scanning                   bool                             `json:"scanning"`
	NextScanAt                 *time.Time                       `json:"next_scan_at,omitempty"`
	TotalScans                 int64                            `json:"total_scans"`
	AutoScans                  int64                            `json:"auto_scans"`
	ManualScans                int64                            `json:"manual_scans"`
	TotalEvaluatedUsers        int64                            `json:"total_evaluated_users"`
	TotalHits                  int64                            `json:"total_hits"`
	TotalThrottled             int64                            `json:"total_throttled"`
	TotalCircuitBroken         int64                            `json:"total_circuit_broken"`
	TotalKeysDisabled          int64                            `json:"total_keys_disabled"`
	TotalBanned                int64                            `json:"total_banned"`
	TotalRestored              int64                            `json:"total_restored"`
	ScanErrors                 int64                            `json:"scan_errors"`
	LastScanAt                 *time.Time                       `json:"last_scan_at,omitempty"`
	LastScanSource             string                           `json:"last_scan_source,omitempty"`
	LastScanDurationMS         int64                            `json:"last_scan_duration_ms"`
	LastScanCandidates         int                              `json:"last_scan_candidates"`
	LastScanHits               int                              `json:"last_scan_hits"`
	LastScanError              string                           `json:"last_scan_error,omitempty"`
	ActivePenalties            []DistillationAuditPenalty       `json:"active_penalties"`
	ActiveFingerprintPenalties []DistillationFingerprintPenalty `json:"active_fingerprint_penalties"`
	ActiveFPThrottledCount     int                              `json:"active_fp_throttled_count"`
	ActiveFPCircuitBrokenCount int                              `json:"active_fp_circuit_broken_count"`
	ActiveThrottledCount       int                              `json:"active_throttled_count"`
	ActiveKeyDisabledCount     int                              `json:"active_key_disabled_count"`
	ActiveBannedCount          int                              `json:"active_banned_count"`
	LastCleanupAt              *time.Time                       `json:"last_cleanup_at,omitempty"`
	LastCleanupDeletedHit      int64                            `json:"last_cleanup_deleted_hit"`
	LastCleanupDeletedNonHit   int64                            `json:"last_cleanup_deleted_non_hit"`
}

type DistillationAuditScanResult struct {
	WindowStart    time.Time              `json:"window_start"`
	WindowEnd      time.Time              `json:"window_end"`
	Candidates     int                    `json:"candidates"`
	Hits           int                    `json:"hits"`
	Throttled      int                    `json:"throttled"`
	CircuitBroken  int                    `json:"circuit_broken"`
	KeysDisabled   int                    `json:"keys_disabled"`
	Banned         int                    `json:"banned"`
	DurationMS     int64                  `json:"duration_ms"`
	FlaggedRecords []DistillationAuditLog `json:"flagged_records"`
}

type DistillationAuditRestoreUserResult struct {
	UserID               int64   `json:"user_id"`
	ClientFingerprint    string  `json:"client_fingerprint,omitempty"`
	Status               string  `json:"status"`
	RestoredLimits       bool    `json:"restored_limits"`
	RestoredAPIKeyIDs    []int64 `json:"restored_api_key_ids"`
	RestoredFingerprints int     `json:"restored_fingerprints"`
}

type DistillationAuditCleanupResult struct {
	DeletedHit     int64
	DeletedNonHit  int64
	DeletedBuckets int64
	FinishedAt     time.Time
}

type DistillationTrafficBucketDelta struct {
	BucketMinute        time.Time
	UserID              int64
	ClientFingerprint   string
	FingerprintSource   string
	APIKeyID            int64
	GroupID             int64
	AccountID           int64
	Model               string
	Endpoint            string
	UserAgent           string
	RequestCount        int
	SyncRequests        int
	NoSessionRequests   int
	InputTokens         int64
	OutputTokens        int64
	CacheCreationTokens int64
	CacheReadTokens     int64
	DurationMSSum       float64
	DurationMSSqSum     float64
	TotalCost           float64
}

type DistillationWindowQueryParams struct {
	WindowStart        time.Time
	WindowEnd          time.Time
	MinRequests        int
	AllGroups          bool
	GroupIDs           []int64
	ExcludedAccountIDs []int64
	AllowlistUserIDs   []int64
	RelayUserIDs       []int64
	ModelFilter        ContentModerationModelFilter
	ScriptUAKeywords   []string
	Limit              int
}

type DistillationUserWindowAggregate struct {
	UserID               int64
	ClientFingerprint    string
	FingerprintSource    string
	DistinctFingerprints int
	EffectiveWindowStart time.Time
	UserEmail            string
	UserStatus           string
	UserRole             string
	RequestCount         int
	ActiveMinutes        int
	DistinctAPIKeys      int
	DistinctModels       int
	InputTokens          int64
	OutputTokens         int64
	CacheCreationTokens  int64
	CacheReadTokens      int64
	SyncRequests         int
	NoSessionRequests    int
	ScriptUARequests     int
	AvgOutputTokens      float64
	AvgDurationMS        float64
	StddevDurationMS     float64
	TotalCost            float64
	TopAPIKeyID          *int64
	TopAPIKeyName        string
	TopGroupID           *int64
	TopGroupName         string
	TopProvider          string
	TopModel             string
	TopEndpoint          string
	TopUserAgent         string
}

type DistillationFingerprintRateCache interface {
	IncrementFingerprintRPM(ctx context.Context, userID int64, fingerprint string) (int, error)
}

type DistillationAuditRepository interface {
	UpsertTrafficBuckets(ctx context.Context, buckets []DistillationTrafficBucketDelta) error
	AggregateUserWindows(ctx context.Context, params DistillationWindowQueryParams) ([]DistillationUserWindowAggregate, error)
	CreateLog(ctx context.Context, log *DistillationAuditLog) error
	ListLogs(ctx context.Context, filter DistillationAuditLogFilter) ([]DistillationAuditLog, *pagination.PaginationResult, error)
	HasRecentFlaggedByUserSince(ctx context.Context, userID int64, since time.Time, enforceOnly bool) (bool, error)
	CountFlaggedByUserSince(ctx context.Context, userID int64, since time.Time, enforceOnly bool) (int, error)
	HasRecentFlaggedFingerprintSince(ctx context.Context, userID int64, fingerprint string, since time.Time, enforceOnly bool) (bool, error)
	CountFlaggedFingerprintByUserSince(ctx context.Context, userID int64, fingerprint string, since time.Time, enforceOnly bool) (int, error)
	CountDistinctFlaggedFingerprintsByUserSince(ctx context.Context, userID int64, currentFingerprint string, since time.Time) (int, error)
	GetPenaltyByUserID(ctx context.Context, userID int64) (*DistillationAuditPenalty, error)
	UpsertPenalty(ctx context.Context, penalty *DistillationAuditPenalty) error
	DeletePenalty(ctx context.Context, userID int64) error
	ListActivePenalties(ctx context.Context, limit int) ([]DistillationAuditPenalty, error)
	ListExpiredThrottlePenalties(ctx context.Context, now time.Time) ([]DistillationAuditPenalty, error)
	UpsertFingerprintPenalty(ctx context.Context, penalty *DistillationFingerprintPenalty) error
	DeleteFingerprintPenalty(ctx context.Context, userID int64, fingerprint string) error
	DeleteFingerprintPenaltiesByUser(ctx context.Context, userID int64) (int, error)
	ListActiveFingerprintPenalties(ctx context.Context, now time.Time, limit int) ([]DistillationFingerprintPenalty, error)
	DeleteExpiredFingerprintPenalties(ctx context.Context, now time.Time) (int64, error)
	DeleteExpiredLogs(ctx context.Context, hitBefore, nonHitBefore time.Time) (*DistillationAuditCleanupResult, error)
	SearchExcludedAccounts(ctx context.Context, filter ContentModerationAccountSearchFilter) ([]ContentModerationExcludedAccount, error)
	ListExcludedAccountsByIDs(ctx context.Context, ids []int64) ([]ContentModerationExcludedAccount, error)
	SearchUsers(ctx context.Context, keyword string, limit int) ([]DistillationUserSummary, error)
	ListUsersByIDs(ctx context.Context, ids []int64) ([]DistillationUserSummary, error)
}
