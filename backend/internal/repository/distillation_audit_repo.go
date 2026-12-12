package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/lib/pq"
)

const distillationEnforceActionsSQL = "('fp_throttle', 'fp_circuit_break', 'throttle', 'disable_key', 'ban_user')"

type distillationAuditRepository struct {
	db *sql.DB
}

func NewDistillationAuditRepository(db *sql.DB) service.DistillationAuditRepository {
	return &distillationAuditRepository{db: db}
}

func (r *distillationAuditRepository) UpsertTrafficBuckets(
	ctx context.Context,
	buckets []service.DistillationTrafficBucketDelta,
) error {
	if r == nil || r.db == nil || len(buckets) == 0 {
		return nil
	}
	const chunkSize = 400
	for start := 0; start < len(buckets); start += chunkSize {
		end := start + chunkSize
		if end > len(buckets) {
			end = len(buckets)
		}
		batch := buckets[start:end]
		if err := r.upsertTrafficBucketChunk(ctx, batch); err != nil {
			return err
		}
	}
	return nil
}

func (r *distillationAuditRepository) upsertTrafficBucketChunk(
	ctx context.Context,
	batch []service.DistillationTrafficBucketDelta,
) error {
	const colsPerRow = 19
	args := make([]any, 0, len(batch)*colsPerRow)
	var valuesBuilder strings.Builder
	for i, b := range batch {
		if i > 0 {
			valuesBuilder.WriteString(", ")
		}
		base := i*colsPerRow + 1
		fmt.Fprintf(
			&valuesBuilder,
			"($%d, $%d, $%d, $%d, $%d, $%d, $%d, $%d, $%d, $%d, $%d, $%d, $%d, $%d, $%d, $%d, $%d, $%d, $%d, NOW())",
			base, base+1, base+2, base+3, base+4, base+5, base+6, base+7, base+8, base+9,
			base+10, base+11, base+12, base+13, base+14, base+15, base+16, base+17, base+18,
		)
		args = append(args,
			b.BucketMinute.UTC().Truncate(time.Minute),
			b.UserID,
			truncateString(b.ClientFingerprint, 96),
			truncateString(b.FingerprintSource, 32),
			b.APIKeyID,
			b.GroupID,
			b.AccountID,
			truncateString(b.Model, 255),
			truncateString(b.Endpoint, 128),
			truncateString(b.UserAgent, 512),
			b.RequestCount,
			b.SyncRequests,
			b.NoSessionRequests,
			b.InputTokens,
			b.OutputTokens,
			b.CacheCreationTokens,
			b.CacheReadTokens,
			b.DurationMSSum,
			b.DurationMSSqSum,
		)
		_ = b.TotalCost
	}

	// Include total_cost cleanly as 20th parameter per row
	args = args[:0]
	valuesBuilder.Reset()
	const fullColsPerRow = 20
	for i, b := range batch {
		if i > 0 {
			valuesBuilder.WriteString(", ")
		}
		base := i*fullColsPerRow + 1
		fmt.Fprintf(
			&valuesBuilder,
			"($%d, $%d, $%d, $%d, $%d, $%d, $%d, $%d, $%d, $%d, $%d, $%d, $%d, $%d, $%d, $%d, $%d, $%d, $%d, $%d, NOW())",
			base, base+1, base+2, base+3, base+4, base+5, base+6, base+7, base+8, base+9,
			base+10, base+11, base+12, base+13, base+14, base+15, base+16, base+17, base+18, base+19,
		)
		args = append(args,
			b.BucketMinute.UTC().Truncate(time.Minute),
			b.UserID,
			truncateString(b.ClientFingerprint, 96),
			truncateString(b.FingerprintSource, 32),
			b.APIKeyID,
			b.GroupID,
			b.AccountID,
			truncateString(b.Model, 255),
			truncateString(b.Endpoint, 128),
			truncateString(b.UserAgent, 512),
			b.RequestCount,
			b.SyncRequests,
			b.NoSessionRequests,
			b.InputTokens,
			b.OutputTokens,
			b.CacheCreationTokens,
			b.CacheReadTokens,
			b.DurationMSSum,
			b.DurationMSSqSum,
			b.TotalCost,
		)
	}

	query := `
INSERT INTO distillation_traffic_buckets (
    bucket_minute, user_id, client_fingerprint, fingerprint_source,
    api_key_id, group_id, account_id, model, endpoint, user_agent,
    request_count, sync_requests, no_session_requests,
    input_tokens, output_tokens, cache_creation_tokens, cache_read_tokens,
    duration_ms_sum, duration_ms_sq_sum, total_cost, updated_at
) VALUES ` + valuesBuilder.String() + `
ON CONFLICT (bucket_minute, user_id, client_fingerprint, api_key_id, group_id, account_id, model)
DO UPDATE SET
    fingerprint_source    = COALESCE(NULLIF(EXCLUDED.fingerprint_source, ''), distillation_traffic_buckets.fingerprint_source),
    endpoint              = COALESCE(NULLIF(EXCLUDED.endpoint, ''), distillation_traffic_buckets.endpoint),
    user_agent            = COALESCE(NULLIF(EXCLUDED.user_agent, ''), distillation_traffic_buckets.user_agent),
    request_count         = distillation_traffic_buckets.request_count + EXCLUDED.request_count,
    sync_requests         = distillation_traffic_buckets.sync_requests + EXCLUDED.sync_requests,
    no_session_requests   = distillation_traffic_buckets.no_session_requests + EXCLUDED.no_session_requests,
    input_tokens          = distillation_traffic_buckets.input_tokens + EXCLUDED.input_tokens,
    output_tokens         = distillation_traffic_buckets.output_tokens + EXCLUDED.output_tokens,
    cache_creation_tokens = distillation_traffic_buckets.cache_creation_tokens + EXCLUDED.cache_creation_tokens,
    cache_read_tokens     = distillation_traffic_buckets.cache_read_tokens + EXCLUDED.cache_read_tokens,
    duration_ms_sum       = distillation_traffic_buckets.duration_ms_sum + EXCLUDED.duration_ms_sum,
    duration_ms_sq_sum    = distillation_traffic_buckets.duration_ms_sq_sum + EXCLUDED.duration_ms_sq_sum,
    total_cost            = distillation_traffic_buckets.total_cost + EXCLUDED.total_cost,
    updated_at            = NOW()`

	if _, err := r.db.ExecContext(ctx, query, args...); err != nil {
		return fmt.Errorf("upsert distillation traffic buckets: %w", err)
	}
	return nil
}

func (r *distillationAuditRepository) AggregateUserWindows(
	ctx context.Context,
	params service.DistillationWindowQueryParams,
) ([]service.DistillationUserWindowAggregate, error) {
	if r == nil || r.db == nil {
		return []service.DistillationUserWindowAggregate{}, nil
	}
	if !params.AllGroups && len(params.GroupIDs) == 0 {
		return []service.DistillationUserWindowAggregate{}, nil
	}
	modelType := strings.ToLower(strings.TrimSpace(params.ModelFilter.Type))
	normalizedModels := normalizeLowerTrimmedSlice(params.ModelFilter.Models)
	if modelType == "include" && len(normalizedModels) == 0 {
		return []service.DistillationUserWindowAggregate{}, nil
	}

	minReq := params.MinRequests
	if minReq < 1 {
		minReq = 1
	}
	limit := params.Limit
	if limit <= 0 {
		limit = 500
	}
	if limit > 2000 {
		limit = 2000
	}

	tbWhere := []string{
		"tb.bucket_minute >= date_trunc('minute', $1::timestamptz)",
		"tb.bucket_minute < $2",
	}
	ulWhere := []string{
		"ul.created_at >= $1",
		"ul.created_at < $2",
		"ul.image_count = 0",
		"ul.video_count = 0",
		"ul.request_type <> 4",
	}
	args := []any{params.WindowStart, params.WindowEnd}
	addArg := func(v any) int {
		args = append(args, v)
		return len(args)
	}

	if len(params.AllowlistUserIDs) > 0 {
		idx := addArg(pq.Array(params.AllowlistUserIDs))
		tbWhere = append(tbWhere, fmt.Sprintf("NOT (tb.user_id = ANY($%d))", idx))
		ulWhere = append(ulWhere, fmt.Sprintf("NOT (ul.user_id = ANY($%d))", idx))
	}
	if !params.AllGroups {
		idx := addArg(pq.Array(params.GroupIDs))
		tbWhere = append(tbWhere, fmt.Sprintf("tb.group_id = ANY($%d)", idx))
		ulWhere = append(ulWhere, fmt.Sprintf("ul.group_id = ANY($%d)", idx))
	}
	if len(params.ExcludedAccountIDs) > 0 {
		idx := addArg(pq.Array(params.ExcludedAccountIDs))
		tbWhere = append(tbWhere, fmt.Sprintf("NOT (tb.account_id = ANY($%d))", idx))
		ulWhere = append(ulWhere, fmt.Sprintf("NOT (ul.account_id = ANY($%d))", idx))
	}
	switch modelType {
	case "include":
		idx := addArg(pq.Array(normalizedModels))
		tbWhere = append(tbWhere, fmt.Sprintf("LOWER(tb.model) = ANY($%d)", idx))
		ulWhere = append(ulWhere, fmt.Sprintf("LOWER(COALESCE(NULLIF(ul.requested_model, ''), ul.model)) = ANY($%d)", idx))
	case "exclude":
		if len(normalizedModels) > 0 {
			idx := addArg(pq.Array(normalizedModels))
			tbWhere = append(tbWhere, fmt.Sprintf("NOT (LOWER(tb.model) = ANY($%d))", idx))
			ulWhere = append(ulWhere, fmt.Sprintf("NOT (LOWER(COALESCE(NULLIF(ul.requested_model, ''), ul.model)) = ANY($%d))", idx))
		}
	}

	uaPatterns := buildScriptUALikePatterns(params.ScriptUAKeywords)
	tbScriptUAExpr := "(BTRIM(tb.user_agent) = '')"
	ulScriptUAExpr := "(ul.user_agent IS NULL OR BTRIM(ul.user_agent) = '')"
	if len(uaPatterns) > 0 {
		idx := addArg(pq.Array(uaPatterns))
		tbScriptUAExpr = fmt.Sprintf("(BTRIM(tb.user_agent) = '' OR LOWER(tb.user_agent) LIKE ANY($%d))", idx)
		ulScriptUAExpr = fmt.Sprintf("(ul.user_agent IS NULL OR BTRIM(ul.user_agent) = '' OR LOWER(ul.user_agent) LIKE ANY($%d))", idx)
	}

	evasionRelayExclusion := "TRUE"
	if len(params.RelayUserIDs) > 0 {
		relayIdx := addArg(pq.Array(params.RelayUserIDs))
		evasionRelayExclusion = fmt.Sprintf("NOT (tb.user_id = ANY($%d))", relayIdx)
	}

	minReqIdx := addArg(minReq)
	limitIdx := addArg(limit)

	tbWhereSQL := strings.Join(tbWhere, " AND ")
	ulWhereSQL := strings.Join(ulWhere, " AND ")

	query := fmt.Sprintf(`
WITH recent_fp_hits AS (
    SELECT user_id, client_fingerprint, MAX(window_end) AS last_window_end
    FROM distillation_audit_logs
    WHERE flagged = TRUE
      AND action IN %s
      AND window_end > $1
      AND window_end < $2
    GROUP BY user_id, client_fingerprint
),
recent_user_hits AS (
    SELECT user_id, MAX(window_end) AS last_window_end
    FROM distillation_audit_logs
    WHERE flagged = TRUE
      AND action IN %s
      AND window_end > $1
      AND window_end < $2
    GROUP BY user_id
),
bucketed_users AS (
    SELECT DISTINCT tb.user_id
    FROM distillation_traffic_buckets tb
    WHERE tb.bucket_minute >= date_trunc('minute', $1::timestamptz)
      AND tb.bucket_minute < $2
),
fp_agg AS (
    SELECT
        tb.user_id,
        tb.client_fingerprint::text AS client_fingerprint,
        COALESCE(MAX(NULLIF(tb.fingerprint_source, '')), '')::text AS fingerprint_source,
        1::int AS distinct_fingerprints,
        GREATEST($1::timestamptz, COALESCE(MAX(rh.last_window_end), $1::timestamptz)) AS effective_window_start,
        COALESCE(SUM(tb.request_count), 0)::int AS request_count,
        COUNT(DISTINCT tb.bucket_minute)::int AS active_minutes,
        COUNT(DISTINCT NULLIF(tb.api_key_id, 0))::int AS distinct_api_keys,
        COUNT(DISTINCT NULLIF(tb.model, ''))::int AS distinct_models,
        COALESCE(SUM(tb.input_tokens), 0)::bigint AS input_tokens,
        COALESCE(SUM(tb.output_tokens), 0)::bigint AS output_tokens,
        COALESCE(SUM(tb.cache_creation_tokens), 0)::bigint AS cache_creation_tokens,
        COALESCE(SUM(tb.cache_read_tokens), 0)::bigint AS cache_read_tokens,
        COALESCE(SUM(tb.sync_requests), 0)::int AS sync_requests,
        COALESCE(SUM(tb.no_session_requests), 0)::int AS no_session_requests,
        COALESCE(SUM(CASE WHEN %s THEN tb.request_count ELSE 0 END), 0)::int AS script_ua_requests,
        CASE WHEN SUM(tb.request_count) > 0 THEN SUM(tb.output_tokens)::float8 / SUM(tb.request_count)::float8 ELSE 0 END AS avg_output_tokens,
        CASE WHEN SUM(tb.request_count) > 0 THEN SUM(tb.duration_ms_sum) / SUM(tb.request_count)::float8 ELSE 0 END AS avg_duration_ms,
        CASE WHEN SUM(tb.request_count) > 0 THEN SQRT(GREATEST(0, (SUM(tb.duration_ms_sq_sum) / SUM(tb.request_count)::float8) - POWER(SUM(tb.duration_ms_sum) / SUM(tb.request_count)::float8, 2))) ELSE 0 END AS stddev_duration_ms,
        COALESCE(SUM(tb.total_cost), 0)::float8 AS total_cost,
        (ARRAY_AGG(tb.api_key_id ORDER BY tb.request_count DESC) FILTER (WHERE tb.api_key_id > 0))[1] AS top_api_key_id,
        (ARRAY_AGG(tb.group_id ORDER BY tb.request_count DESC) FILTER (WHERE tb.group_id > 0))[1] AS top_group_id,
        COALESCE((ARRAY_AGG(tb.model ORDER BY tb.request_count DESC) FILTER (WHERE tb.model <> ''))[1], '')::text AS top_model,
        COALESCE((ARRAY_AGG(tb.endpoint ORDER BY tb.request_count DESC) FILTER (WHERE tb.endpoint <> ''))[1], '')::text AS top_endpoint,
        COALESCE((ARRAY_AGG(tb.user_agent ORDER BY tb.request_count DESC) FILTER (WHERE tb.user_agent <> ''))[1], '')::text AS top_user_agent
    FROM distillation_traffic_buckets tb
    LEFT JOIN recent_fp_hits rh ON rh.user_id = tb.user_id AND rh.client_fingerprint = tb.client_fingerprint
    WHERE %s
      AND (rh.last_window_end IS NULL OR tb.bucket_minute > date_trunc('minute', rh.last_window_end))
    GROUP BY tb.user_id, tb.client_fingerprint
    HAVING COALESCE(SUM(tb.request_count), 0) >= $%d
),
evasion_agg AS (
    SELECT
        tb.user_id,
        'evasion:multi_fp'::text AS client_fingerprint,
        'fp_rotation'::text AS fingerprint_source,
        COUNT(DISTINCT tb.client_fingerprint)::int AS distinct_fingerprints,
        GREATEST($1::timestamptz, COALESCE(MAX(ruh.last_window_end), $1::timestamptz)) AS effective_window_start,
        COALESCE(SUM(tb.request_count), 0)::int AS request_count,
        COUNT(DISTINCT tb.bucket_minute)::int AS active_minutes,
        COUNT(DISTINCT NULLIF(tb.api_key_id, 0))::int AS distinct_api_keys,
        COUNT(DISTINCT NULLIF(tb.model, ''))::int AS distinct_models,
        COALESCE(SUM(tb.input_tokens), 0)::bigint AS input_tokens,
        COALESCE(SUM(tb.output_tokens), 0)::bigint AS output_tokens,
        COALESCE(SUM(tb.cache_creation_tokens), 0)::bigint AS cache_creation_tokens,
        COALESCE(SUM(tb.cache_read_tokens), 0)::bigint AS cache_read_tokens,
        COALESCE(SUM(tb.sync_requests), 0)::int AS sync_requests,
        COALESCE(SUM(tb.no_session_requests), 0)::int AS no_session_requests,
        COALESCE(SUM(CASE WHEN %s THEN tb.request_count ELSE 0 END), 0)::int AS script_ua_requests,
        CASE WHEN SUM(tb.request_count) > 0 THEN SUM(tb.output_tokens)::float8 / SUM(tb.request_count)::float8 ELSE 0 END AS avg_output_tokens,
        CASE WHEN SUM(tb.request_count) > 0 THEN SUM(tb.duration_ms_sum) / SUM(tb.request_count)::float8 ELSE 0 END AS avg_duration_ms,
        CASE WHEN SUM(tb.request_count) > 0 THEN SQRT(GREATEST(0, (SUM(tb.duration_ms_sq_sum) / SUM(tb.request_count)::float8) - POWER(SUM(tb.duration_ms_sum) / SUM(tb.request_count)::float8, 2))) ELSE 0 END AS stddev_duration_ms,
        COALESCE(SUM(tb.total_cost), 0)::float8 AS total_cost,
        (ARRAY_AGG(tb.api_key_id ORDER BY tb.request_count DESC) FILTER (WHERE tb.api_key_id > 0))[1] AS top_api_key_id,
        (ARRAY_AGG(tb.group_id ORDER BY tb.request_count DESC) FILTER (WHERE tb.group_id > 0))[1] AS top_group_id,
        COALESCE((ARRAY_AGG(tb.model ORDER BY tb.request_count DESC) FILTER (WHERE tb.model <> ''))[1], '')::text AS top_model,
        COALESCE((ARRAY_AGG(tb.endpoint ORDER BY tb.request_count DESC) FILTER (WHERE tb.endpoint <> ''))[1], '')::text AS top_endpoint,
        COALESCE((ARRAY_AGG(tb.user_agent ORDER BY tb.request_count DESC) FILTER (WHERE tb.user_agent <> ''))[1], '')::text AS top_user_agent
    FROM distillation_traffic_buckets tb
    LEFT JOIN recent_user_hits ruh ON ruh.user_id = tb.user_id
    WHERE %s
      AND %s
      AND (ruh.last_window_end IS NULL OR tb.bucket_minute > date_trunc('minute', ruh.last_window_end))
      AND NOT EXISTS (SELECT 1 FROM fp_agg fa WHERE fa.user_id = tb.user_id)
    GROUP BY tb.user_id
    HAVING COUNT(DISTINCT tb.client_fingerprint) >= 8
       AND COALESCE(SUM(tb.request_count), 0) >= $%d
),
legacy_agg AS (
    SELECT
        ul.user_id,
        'legacy:user'::text AS client_fingerprint,
        'legacy'::text AS fingerprint_source,
        1::int AS distinct_fingerprints,
        GREATEST($1::timestamptz, COALESCE(MAX(ruh.last_window_end), $1::timestamptz)) AS effective_window_start,
        COUNT(*)::int AS request_count,
        COUNT(DISTINCT date_trunc('minute', ul.created_at))::int AS active_minutes,
        COUNT(DISTINCT ul.api_key_id)::int AS distinct_api_keys,
        COUNT(DISTINCT COALESCE(NULLIF(ul.requested_model, ''), ul.model))::int AS distinct_models,
        COALESCE(SUM(ul.input_tokens), 0)::bigint AS input_tokens,
        COALESCE(SUM(ul.output_tokens), 0)::bigint AS output_tokens,
        COALESCE(SUM(ul.cache_creation_tokens), 0)::bigint AS cache_creation_tokens,
        COALESCE(SUM(ul.cache_read_tokens), 0)::bigint AS cache_read_tokens,
        COUNT(*) FILTER (WHERE ul.request_type = 1 OR (ul.request_type = 0 AND ul.stream = FALSE))::int AS sync_requests,
        COUNT(*) FILTER (WHERE ul.session_id IS NULL OR BTRIM(ul.session_id) = '')::int AS no_session_requests,
        COUNT(*) FILTER (WHERE %s)::int AS script_ua_requests,
        COALESCE(AVG(ul.output_tokens), 0)::float8 AS avg_output_tokens,
        COALESCE(AVG(ul.duration_ms), 0)::float8 AS avg_duration_ms,
        COALESCE(STDDEV_POP(ul.duration_ms), 0)::float8 AS stddev_duration_ms,
        COALESCE(SUM(ul.total_cost), 0)::float8 AS total_cost,
        MODE() WITHIN GROUP (ORDER BY ul.api_key_id) AS top_api_key_id,
        MODE() WITHIN GROUP (ORDER BY ul.group_id) FILTER (WHERE ul.group_id IS NOT NULL) AS top_group_id,
        COALESCE(MODE() WITHIN GROUP (ORDER BY COALESCE(NULLIF(ul.requested_model, ''), ul.model)), '')::text AS top_model,
        COALESCE(MODE() WITHIN GROUP (ORDER BY COALESCE(ul.inbound_endpoint, '')), '')::text AS top_endpoint,
        COALESCE(MODE() WITHIN GROUP (ORDER BY COALESCE(ul.user_agent, '')), '')::text AS top_user_agent
    FROM usage_logs ul
    LEFT JOIN recent_user_hits ruh ON ruh.user_id = ul.user_id
    WHERE %s
      AND (ruh.last_window_end IS NULL OR ul.created_at > ruh.last_window_end)
      AND NOT EXISTS (SELECT 1 FROM bucketed_users bu WHERE bu.user_id = ul.user_id)
    GROUP BY ul.user_id
    HAVING COUNT(*) >= $%d
),
combined_agg AS (
    SELECT * FROM fp_agg
    UNION ALL
    SELECT * FROM evasion_agg
    UNION ALL
    SELECT * FROM legacy_agg
    ORDER BY request_count DESC, user_id ASC
    LIMIT $%d
)
SELECT
    agg.user_id,
    agg.client_fingerprint,
    agg.fingerprint_source,
    agg.distinct_fingerprints,
    agg.effective_window_start,
    COALESCE(u.email, ''),
    COALESCE(u.status, ''),
    COALESCE(u.role, ''),
    agg.request_count,
    agg.active_minutes,
    agg.distinct_api_keys,
    agg.distinct_models,
    agg.input_tokens,
    agg.output_tokens,
    agg.cache_creation_tokens,
    agg.cache_read_tokens,
    agg.sync_requests,
    agg.no_session_requests,
    agg.script_ua_requests,
    agg.avg_output_tokens,
    agg.avg_duration_ms,
    agg.stddev_duration_ms,
    agg.total_cost,
    agg.top_api_key_id,
    COALESCE(ak.name, ''),
    agg.top_group_id,
    COALESCE(g.name, ''),
    COALESCE(g.platform, ''),
    agg.top_model,
    agg.top_endpoint,
    agg.top_user_agent
FROM combined_agg agg
LEFT JOIN users u ON u.id = agg.user_id
LEFT JOIN api_keys ak ON ak.id = agg.top_api_key_id
LEFT JOIN groups g ON g.id = agg.top_group_id
ORDER BY agg.request_count DESC, agg.user_id ASC, agg.client_fingerprint ASC`,
		distillationEnforceActionsSQL,
		distillationEnforceActionsSQL,
		tbScriptUAExpr,
		tbWhereSQL,
		minReqIdx,
		tbScriptUAExpr,
		tbWhereSQL,
		evasionRelayExclusion,
		minReqIdx,
		ulScriptUAExpr,
		ulWhereSQL,
		minReqIdx,
		limitIdx,
	)

	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("aggregate distillation user windows: %w", err)
	}
	defer func() { _ = rows.Close() }()

	items := make([]service.DistillationUserWindowAggregate, 0)
	for rows.Next() {
		var item service.DistillationUserWindowAggregate
		var topAPIKeyID, topGroupID sql.NullInt64
		if err := rows.Scan(
			&item.UserID,
			&item.ClientFingerprint,
			&item.FingerprintSource,
			&item.DistinctFingerprints,
			&item.EffectiveWindowStart,
			&item.UserEmail,
			&item.UserStatus,
			&item.UserRole,
			&item.RequestCount,
			&item.ActiveMinutes,
			&item.DistinctAPIKeys,
			&item.DistinctModels,
			&item.InputTokens,
			&item.OutputTokens,
			&item.CacheCreationTokens,
			&item.CacheReadTokens,
			&item.SyncRequests,
			&item.NoSessionRequests,
			&item.ScriptUARequests,
			&item.AvgOutputTokens,
			&item.AvgDurationMS,
			&item.StddevDurationMS,
			&item.TotalCost,
			&topAPIKeyID,
			&item.TopAPIKeyName,
			&topGroupID,
			&item.TopGroupName,
			&item.TopProvider,
			&item.TopModel,
			&item.TopEndpoint,
			&item.TopUserAgent,
		); err != nil {
			return nil, fmt.Errorf("scan distillation user window aggregate: %w", err)
		}
		if topAPIKeyID.Valid && topAPIKeyID.Int64 > 0 {
			v := topAPIKeyID.Int64
			item.TopAPIKeyID = &v
		}
		if topGroupID.Valid && topGroupID.Int64 > 0 {
			v := topGroupID.Int64
			item.TopGroupID = &v
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate distillation user window aggregates: %w", err)
	}
	return items, nil
}

func (r *distillationAuditRepository) CreateLog(ctx context.Context, log *service.DistillationAuditLog) error {
	if r == nil || r.db == nil || log == nil {
		return nil
	}
	matchedFeatures := log.MatchedFeatures
	if matchedFeatures == nil {
		matchedFeatures = []string{}
	}
	matchedRaw, err := json.Marshal(matchedFeatures)
	if err != nil {
		return fmt.Errorf("marshal distillation matched features: %w", err)
	}
	featureScores := log.FeatureScores
	if featureScores == nil {
		featureScores = map[string]float64{}
	}
	scoresRaw, err := json.Marshal(featureScores)
	if err != nil {
		return fmt.Errorf("marshal distillation feature scores: %w", err)
	}
	metricsRaw, err := json.Marshal(log.MetricsSnapshot)
	if err != nil {
		return fmt.Errorf("marshal distillation metrics snapshot: %w", err)
	}
	thresholdsRaw, err := json.Marshal(log.ThresholdSnapshot)
	if err != nil {
		return fmt.Errorf("marshal distillation threshold snapshot: %w", err)
	}

	var userID, apiKeyID, groupID any
	if log.UserID != nil && *log.UserID > 0 {
		userID = *log.UserID
	}
	if log.APIKeyID != nil && *log.APIKeyID > 0 {
		apiKeyID = *log.APIKeyID
	}
	if log.GroupID != nil && *log.GroupID > 0 {
		groupID = *log.GroupID
	}

	err = r.db.QueryRowContext(ctx, `
INSERT INTO distillation_audit_logs (
    window_start, window_end, window_minutes,
    user_id, user_email, client_fingerprint, fingerprint_source, is_relay_user,
    api_key_id, api_key_name, group_id, group_name,
    provider, model, endpoint, user_agent,
    mode, action, action_detail, flagged, risk_level, highest_feature,
    risk_score, score_threshold,
    matched_features, feature_scores, metrics_snapshot, threshold_snapshot,
    strike_count, auto_throttled, key_disabled, auto_banned, email_sent, eval_duration_ms
) VALUES (
    $1, $2, $3,
    $4, $5, $6, $7, $8,
    $9, $10, $11, $12,
    $13, $14, $15, $16,
    $17, $18, $19, $20, $21, $22,
    $23, $24,
    $25::jsonb, $26::jsonb, $27::jsonb, $28::jsonb,
    $29, $30, $31, $32, $33, $34
) RETURNING id, created_at`,
		log.WindowStart, log.WindowEnd, log.WindowMinutes,
		userID, log.UserEmail, truncateString(log.ClientFingerprint, 96), truncateString(log.FingerprintSource, 32), log.IsRelayUser,
		apiKeyID, log.APIKeyName, groupID, log.GroupName,
		log.Provider, log.Model, log.Endpoint, log.UserAgent,
		log.Mode, log.Action, log.ActionDetail, log.Flagged, log.RiskLevel, log.HighestFeature,
		log.RiskScore, log.ScoreThreshold,
		string(matchedRaw), string(scoresRaw), string(metricsRaw), string(thresholdsRaw),
		log.StrikeCount, log.AutoThrottled, log.KeyDisabled, log.AutoBanned, log.EmailSent, nullableIntPtr(log.EvalDurationMS),
	).Scan(&log.ID, &log.CreatedAt)
	if err != nil {
		return fmt.Errorf("insert distillation audit log: %w", err)
	}
	return nil
}

func (r *distillationAuditRepository) ListLogs(
	ctx context.Context,
	filter service.DistillationAuditLogFilter,
) ([]service.DistillationAuditLog, *pagination.PaginationResult, error) {
	if r == nil || r.db == nil {
		return []service.DistillationAuditLog{}, &pagination.PaginationResult{Page: 1, PageSize: 20}, nil
	}
	where, args := buildDistillationAuditLogWhere(filter)
	whereSQL := "WHERE " + strings.Join(where, " AND ")

	var total int64
	if err := r.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM distillation_audit_logs l "+whereSQL, args...).Scan(&total); err != nil {
		return nil, nil, fmt.Errorf("count distillation audit logs: %w", err)
	}

	params := filter.Pagination
	if params.Page <= 0 {
		params.Page = 1
	}
	if params.PageSize <= 0 {
		params.PageSize = 20
	}
	if params.PageSize > 100 {
		params.PageSize = 100
	}

	queryArgs := append([]any{}, args...)
	queryArgs = append(queryArgs, params.Limit(), params.Offset())
	rows, err := r.db.QueryContext(ctx, `
SELECT
    l.id, l.window_start, l.window_end, l.window_minutes,
    l.user_id, l.user_email, COALESCE(u.status, ''),
    l.client_fingerprint, l.fingerprint_source, l.is_relay_user,
    GREATEST(COALESCE(p.level, 0), COALESCE(fp.level, 0)),
    l.api_key_id, l.api_key_name, l.group_id, l.group_name,
    l.provider, l.model, l.endpoint, l.user_agent,
    l.mode, l.action, l.action_detail, l.flagged, l.risk_level, l.highest_feature,
    l.risk_score, l.score_threshold,
    l.matched_features, l.feature_scores, l.metrics_snapshot, l.threshold_snapshot,
    l.strike_count, l.auto_throttled, l.key_disabled, l.auto_banned, l.email_sent,
    l.eval_duration_ms, l.created_at
FROM distillation_audit_logs l
LEFT JOIN users u ON u.id = l.user_id
LEFT JOIN distillation_audit_penalties p ON p.user_id = l.user_id
LEFT JOIN distillation_fingerprint_penalties fp ON fp.user_id = l.user_id AND fp.client_fingerprint = l.client_fingerprint AND fp.expires_at > NOW()
`+whereSQL+`
ORDER BY l.created_at DESC, l.id DESC
LIMIT $`+fmt.Sprint(len(queryArgs)-1)+` OFFSET $`+fmt.Sprint(len(queryArgs)),
		queryArgs...,
	)
	if err != nil {
		return nil, nil, fmt.Errorf("list distillation audit logs: %w", err)
	}
	defer func() { _ = rows.Close() }()

	items := make([]service.DistillationAuditLog, 0)
	for rows.Next() {
		var item service.DistillationAuditLog
		var userID, apiKeyID, groupID, evalDur sql.NullInt64
		var matchedRaw, scoresRaw, metricsRaw, thresholdsRaw []byte
		if err := rows.Scan(
			&item.ID, &item.WindowStart, &item.WindowEnd, &item.WindowMinutes,
			&userID, &item.UserEmail, &item.UserStatus,
			&item.ClientFingerprint, &item.FingerprintSource, &item.IsRelayUser,
			&item.PenaltyLevel,
			&apiKeyID, &item.APIKeyName, &groupID, &item.GroupName,
			&item.Provider, &item.Model, &item.Endpoint, &item.UserAgent,
			&item.Mode, &item.Action, &item.ActionDetail, &item.Flagged, &item.RiskLevel, &item.HighestFeature,
			&item.RiskScore, &item.ScoreThreshold,
			&matchedRaw, &scoresRaw, &metricsRaw, &thresholdsRaw,
			&item.StrikeCount, &item.AutoThrottled, &item.KeyDisabled, &item.AutoBanned, &item.EmailSent,
			&evalDur, &item.CreatedAt,
		); err != nil {
			return nil, nil, fmt.Errorf("scan distillation audit log: %w", err)
		}
		if userID.Valid {
			v := userID.Int64
			item.UserID = &v
		}
		if apiKeyID.Valid {
			v := apiKeyID.Int64
			item.APIKeyID = &v
		}
		if groupID.Valid {
			v := groupID.Int64
			item.GroupID = &v
		}
		if evalDur.Valid {
			v := int(evalDur.Int64)
			item.EvalDurationMS = &v
		}
		item.MatchedFeatures = []string{}
		_ = json.Unmarshal(matchedRaw, &item.MatchedFeatures)
		item.FeatureScores = map[string]float64{}
		_ = json.Unmarshal(scoresRaw, &item.FeatureScores)
		_ = json.Unmarshal(metricsRaw, &item.MetricsSnapshot)
		_ = json.Unmarshal(thresholdsRaw, &item.ThresholdSnapshot)
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, nil, fmt.Errorf("iterate distillation audit logs: %w", err)
	}

	pages := 0
	if params.PageSize > 0 && total > 0 {
		pages = int((total + int64(params.PageSize) - 1) / int64(params.PageSize))
	}
	return items, &pagination.PaginationResult{
		Total:    total,
		Page:     params.Page,
		PageSize: params.PageSize,
		Pages:    pages,
	}, nil
}

func (r *distillationAuditRepository) HasRecentFlaggedByUserSince(ctx context.Context, userID int64, since time.Time, enforceOnly bool) (bool, error) {
	if r == nil || r.db == nil || userID <= 0 {
		return false, nil
	}
	query := `
SELECT EXISTS (
    SELECT 1 FROM distillation_audit_logs
    WHERE user_id = $1 AND flagged = TRUE AND created_at >= $2
)`
	if enforceOnly {
		query = `
SELECT EXISTS (
    SELECT 1 FROM distillation_audit_logs
    WHERE user_id = $1
      AND flagged = TRUE
      AND action IN ` + distillationEnforceActionsSQL + `
      AND created_at >= $2
)`
	}
	var exists bool
	err := r.db.QueryRowContext(ctx, query, userID, since).Scan(&exists)
	if err != nil {
		return false, fmt.Errorf("check recent flagged distillation log: %w", err)
	}
	return exists, nil
}

func (r *distillationAuditRepository) CountFlaggedByUserSince(ctx context.Context, userID int64, since time.Time, enforceOnly bool) (int, error) {
	if r == nil || r.db == nil || userID <= 0 {
		return 0, nil
	}
	var count int
	var err error
	if enforceOnly {
		err = r.db.QueryRowContext(ctx, `
SELECT COUNT(*)
FROM distillation_audit_logs
WHERE user_id = $1
  AND flagged = TRUE
  AND action IN `+distillationEnforceActionsSQL+`
  AND created_at >= $2
`, userID, since).Scan(&count)
	} else {
		err = r.db.QueryRowContext(ctx, `
SELECT COUNT(*)
FROM distillation_audit_logs
WHERE user_id = $1 AND flagged = TRUE AND action <> $3 AND created_at >= $2
`, userID, since, service.DistillationAuditActionAllowlistSkip).Scan(&count)
	}
	if err != nil {
		return 0, fmt.Errorf("count flagged distillation logs: %w", err)
	}
	return count, nil
}

func (r *distillationAuditRepository) HasRecentFlaggedFingerprintSince(
	ctx context.Context,
	userID int64,
	fingerprint string,
	since time.Time,
	enforceOnly bool,
) (bool, error) {
	if r == nil || r.db == nil || userID <= 0 {
		return false, nil
	}
	fingerprint = strings.TrimSpace(fingerprint)
	if fingerprint == "" {
		return r.HasRecentFlaggedByUserSince(ctx, userID, since, enforceOnly)
	}
	query := `
SELECT EXISTS (
    SELECT 1 FROM distillation_audit_logs
    WHERE user_id = $1 AND client_fingerprint = $2 AND flagged = TRUE AND created_at >= $3
)`
	if enforceOnly {
		query = `
SELECT EXISTS (
    SELECT 1 FROM distillation_audit_logs
    WHERE user_id = $1
      AND client_fingerprint = $2
      AND flagged = TRUE
      AND action IN ` + distillationEnforceActionsSQL + `
      AND created_at >= $3
)`
	}
	var exists bool
	if err := r.db.QueryRowContext(ctx, query, userID, fingerprint, since).Scan(&exists); err != nil {
		return false, fmt.Errorf("check recent flagged distillation fingerprint: %w", err)
	}
	return exists, nil
}

func (r *distillationAuditRepository) CountFlaggedFingerprintByUserSince(
	ctx context.Context,
	userID int64,
	fingerprint string,
	since time.Time,
	enforceOnly bool,
) (int, error) {
	if r == nil || r.db == nil || userID <= 0 {
		return 0, nil
	}
	fingerprint = strings.TrimSpace(fingerprint)
	if fingerprint == "" {
		return r.CountFlaggedByUserSince(ctx, userID, since, enforceOnly)
	}
	var count int
	var err error
	if enforceOnly {
		err = r.db.QueryRowContext(ctx, `
SELECT COUNT(*)
FROM distillation_audit_logs
WHERE user_id = $1
  AND client_fingerprint = $2
  AND flagged = TRUE
  AND action IN `+distillationEnforceActionsSQL+`
  AND created_at >= $3
`, userID, fingerprint, since).Scan(&count)
	} else {
		err = r.db.QueryRowContext(ctx, `
SELECT COUNT(*)
FROM distillation_audit_logs
WHERE user_id = $1
  AND client_fingerprint = $2
  AND flagged = TRUE
  AND action <> $4
  AND created_at >= $3
`, userID, fingerprint, since, service.DistillationAuditActionAllowlistSkip).Scan(&count)
	}
	if err != nil {
		return 0, fmt.Errorf("count flagged distillation fingerprint logs: %w", err)
	}
	return count, nil
}

func (r *distillationAuditRepository) CountDistinctFlaggedFingerprintsByUserSince(
	ctx context.Context,
	userID int64,
	currentFingerprint string,
	since time.Time,
) (int, error) {
	if r == nil || r.db == nil || userID <= 0 {
		return 0, nil
	}
	currentFingerprint = strings.TrimSpace(currentFingerprint)
	var count int
	err := r.db.QueryRowContext(ctx, `
SELECT COUNT(DISTINCT fp)
FROM (
    SELECT NULLIF(BTRIM(client_fingerprint), '') AS fp
    FROM distillation_audit_logs
    WHERE user_id = $1
      AND flagged = TRUE
      AND action IN `+distillationEnforceActionsSQL+`
      AND created_at >= $2
      AND client_fingerprint <> ''
      AND client_fingerprint <> 'legacy:user'
    UNION
    SELECT NULLIF(BTRIM($3::text), '') AS fp
) t
WHERE fp IS NOT NULL AND fp <> 'legacy:user'`,
		userID, since, currentFingerprint,
	).Scan(&count)
	if err != nil {
		return 0, fmt.Errorf("count distinct flagged fingerprints: %w", err)
	}
	return count, nil
}

func (r *distillationAuditRepository) GetPenaltyByUserID(ctx context.Context, userID int64) (*service.DistillationAuditPenalty, error) {
	if r == nil || r.db == nil || userID <= 0 {
		return nil, nil
	}
	var p service.DistillationAuditPenalty
	var appliedRPM, appliedConc, lastLogID sql.NullInt64
	var throttledAt, expiresAt sql.NullTime
	var disabledRaw []byte
	err := r.db.QueryRowContext(ctx, `
SELECT
    p.user_id, COALESCE(u.email, ''), COALESCE(u.status, ''),
    p.level, p.original_rpm_limit, p.original_concurrency,
    p.applied_rpm_limit, p.applied_concurrency, p.disabled_api_key_ids,
    p.throttled_at, p.throttle_expires_at, p.last_log_id,
    p.created_at, p.updated_at
FROM distillation_audit_penalties p
LEFT JOIN users u ON u.id = p.user_id
WHERE p.user_id = $1`, userID).Scan(
		&p.UserID, &p.UserEmail, &p.UserStatus,
		&p.Level, &p.OriginalRPMLimit, &p.OriginalConcurrency,
		&appliedRPM, &appliedConc, &disabledRaw,
		&throttledAt, &expiresAt, &lastLogID,
		&p.CreatedAt, &p.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get distillation penalty by user: %w", err)
	}
	populateDistillationPenaltyNullables(&p, appliedRPM, appliedConc, lastLogID, throttledAt, expiresAt, disabledRaw)
	return &p, nil
}

func (r *distillationAuditRepository) UpsertPenalty(ctx context.Context, penalty *service.DistillationAuditPenalty) error {
	if r == nil || r.db == nil || penalty == nil || penalty.UserID <= 0 {
		return nil
	}
	disabledIDs := penalty.DisabledAPIKeyIDs
	if disabledIDs == nil {
		disabledIDs = []int64{}
	}
	disabledRaw, err := json.Marshal(disabledIDs)
	if err != nil {
		return fmt.Errorf("marshal disabled api key ids: %w", err)
	}
	var lastLogID any
	if penalty.LastLogID != nil && *penalty.LastLogID > 0 {
		lastLogID = *penalty.LastLogID
	}
	_, err = r.db.ExecContext(ctx, `
INSERT INTO distillation_audit_penalties (
    user_id, level, original_rpm_limit, original_concurrency,
    applied_rpm_limit, applied_concurrency, disabled_api_key_ids,
    throttled_at, throttle_expires_at, last_log_id, updated_at
) VALUES (
    $1, $2, $3, $4,
    $5, $6, $7::jsonb,
    $8, $9, $10, NOW()
)
ON CONFLICT (user_id) DO UPDATE SET
    level = EXCLUDED.level,
    original_rpm_limit = EXCLUDED.original_rpm_limit,
    original_concurrency = EXCLUDED.original_concurrency,
    applied_rpm_limit = EXCLUDED.applied_rpm_limit,
    applied_concurrency = EXCLUDED.applied_concurrency,
    disabled_api_key_ids = EXCLUDED.disabled_api_key_ids,
    throttled_at = EXCLUDED.throttled_at,
    throttle_expires_at = EXCLUDED.throttle_expires_at,
    last_log_id = EXCLUDED.last_log_id,
    updated_at = NOW()`,
		penalty.UserID, penalty.Level, penalty.OriginalRPMLimit, penalty.OriginalConcurrency,
		nullableIntPtr(penalty.AppliedRPMLimit), nullableIntPtr(penalty.AppliedConcurrency), string(disabledRaw),
		penalty.ThrottledAt, penalty.ThrottleExpiresAt, lastLogID,
	)
	if err != nil {
		return fmt.Errorf("upsert distillation penalty: %w", err)
	}
	return nil
}

func (r *distillationAuditRepository) DeletePenalty(ctx context.Context, userID int64) error {
	if r == nil || r.db == nil || userID <= 0 {
		return nil
	}
	_, err := r.db.ExecContext(ctx, "DELETE FROM distillation_audit_penalties WHERE user_id = $1", userID)
	if err != nil {
		return fmt.Errorf("delete distillation penalty: %w", err)
	}
	return nil
}

func (r *distillationAuditRepository) ListActivePenalties(ctx context.Context, limit int) ([]service.DistillationAuditPenalty, error) {
	if r == nil || r.db == nil {
		return []service.DistillationAuditPenalty{}, nil
	}
	if limit <= 0 {
		limit = 100
	}
	rows, err := r.db.QueryContext(ctx, `
SELECT
    p.user_id, COALESCE(u.email, ''), COALESCE(u.status, ''),
    p.level, p.original_rpm_limit, p.original_concurrency,
    p.applied_rpm_limit, p.applied_concurrency, p.disabled_api_key_ids,
    p.throttled_at, p.throttle_expires_at, p.last_log_id,
    p.created_at, p.updated_at
FROM distillation_audit_penalties p
LEFT JOIN users u ON u.id = p.user_id
ORDER BY p.level DESC, p.updated_at DESC
LIMIT $1`, limit)
	if err != nil {
		return nil, fmt.Errorf("list active distillation penalties: %w", err)
	}
	defer func() { _ = rows.Close() }()
	return scanDistillationPenalties(rows)
}

func (r *distillationAuditRepository) ListExpiredThrottlePenalties(ctx context.Context, now time.Time) ([]service.DistillationAuditPenalty, error) {
	if r == nil || r.db == nil {
		return []service.DistillationAuditPenalty{}, nil
	}
	rows, err := r.db.QueryContext(ctx, `
SELECT
    p.user_id, COALESCE(u.email, ''), COALESCE(u.status, ''),
    p.level, p.original_rpm_limit, p.original_concurrency,
    p.applied_rpm_limit, p.applied_concurrency, p.disabled_api_key_ids,
    p.throttled_at, p.throttle_expires_at, p.last_log_id,
    p.created_at, p.updated_at
FROM distillation_audit_penalties p
LEFT JOIN users u ON u.id = p.user_id
WHERE p.level = $1
  AND p.throttle_expires_at IS NOT NULL
  AND p.throttle_expires_at <= $2
ORDER BY p.throttle_expires_at ASC
LIMIT 200`, service.DistillationPenaltyLevelThrottled, now)
	if err != nil {
		return nil, fmt.Errorf("list expired throttle distillation penalties: %w", err)
	}
	defer func() { _ = rows.Close() }()
	return scanDistillationPenalties(rows)
}

func (r *distillationAuditRepository) UpsertFingerprintPenalty(
	ctx context.Context,
	penalty *service.DistillationFingerprintPenalty,
) error {
	if r == nil || r.db == nil || penalty == nil || penalty.UserID <= 0 || strings.TrimSpace(penalty.ClientFingerprint) == "" {
		return nil
	}
	var sampleAPIKeyID, lastLogID any
	if penalty.SampleAPIKeyID != nil && *penalty.SampleAPIKeyID > 0 {
		sampleAPIKeyID = *penalty.SampleAPIKeyID
	}
	if penalty.LastLogID != nil && *penalty.LastLogID > 0 {
		lastLogID = *penalty.LastLogID
	}
	_, err := r.db.ExecContext(ctx, `
INSERT INTO distillation_fingerprint_penalties (
    user_id, client_fingerprint, fingerprint_source, is_relay_user,
    level, applied_rpm_limit, applied_concurrency, strike_count,
    sample_api_key_id, sample_api_key_name, sample_model, sample_user_agent,
    throttled_at, expires_at, last_log_id, updated_at
) VALUES (
    $1, $2, $3, $4,
    $5, $6, $7, $8,
    $9, $10, $11, $12,
    $13, $14, $15, NOW()
)
ON CONFLICT (user_id, client_fingerprint) DO UPDATE SET
    fingerprint_source  = EXCLUDED.fingerprint_source,
    is_relay_user       = EXCLUDED.is_relay_user,
    level               = EXCLUDED.level,
    applied_rpm_limit   = EXCLUDED.applied_rpm_limit,
    applied_concurrency = EXCLUDED.applied_concurrency,
    strike_count        = EXCLUDED.strike_count,
    sample_api_key_id   = COALESCE(EXCLUDED.sample_api_key_id, distillation_fingerprint_penalties.sample_api_key_id),
    sample_api_key_name = COALESCE(NULLIF(EXCLUDED.sample_api_key_name, ''), distillation_fingerprint_penalties.sample_api_key_name),
    sample_model        = COALESCE(NULLIF(EXCLUDED.sample_model, ''), distillation_fingerprint_penalties.sample_model),
    sample_user_agent   = COALESCE(NULLIF(EXCLUDED.sample_user_agent, ''), distillation_fingerprint_penalties.sample_user_agent),
    throttled_at        = EXCLUDED.throttled_at,
    expires_at          = EXCLUDED.expires_at,
    last_log_id         = EXCLUDED.last_log_id,
    updated_at          = NOW()`,
		penalty.UserID,
		truncateString(strings.TrimSpace(penalty.ClientFingerprint), 96),
		truncateString(penalty.FingerprintSource, 32),
		penalty.IsRelayUser,
		penalty.Level,
		nullableIntPtr(penalty.AppliedRPMLimit),
		nullableIntPtr(penalty.AppliedConcurrency),
		penalty.StrikeCount,
		sampleAPIKeyID,
		truncateString(penalty.SampleAPIKeyName, 100),
		truncateString(penalty.SampleModel, 255),
		truncateString(penalty.SampleUserAgent, 512),
		penalty.ThrottledAt,
		penalty.ExpiresAt,
		lastLogID,
	)
	if err != nil {
		return fmt.Errorf("upsert distillation fingerprint penalty: %w", err)
	}
	return nil
}

func (r *distillationAuditRepository) DeleteFingerprintPenalty(ctx context.Context, userID int64, fingerprint string) error {
	if r == nil || r.db == nil || userID <= 0 || strings.TrimSpace(fingerprint) == "" {
		return nil
	}
	if _, err := r.db.ExecContext(ctx,
		"DELETE FROM distillation_fingerprint_penalties WHERE user_id = $1 AND client_fingerprint = $2",
		userID, strings.TrimSpace(fingerprint),
	); err != nil {
		return fmt.Errorf("delete distillation fingerprint penalty: %w", err)
	}
	return nil
}

func (r *distillationAuditRepository) DeleteFingerprintPenaltiesByUser(ctx context.Context, userID int64) (int, error) {
	if r == nil || r.db == nil || userID <= 0 {
		return 0, nil
	}
	res, err := r.db.ExecContext(ctx, "DELETE FROM distillation_fingerprint_penalties WHERE user_id = $1", userID)
	if err != nil {
		return 0, fmt.Errorf("delete distillation fingerprint penalties by user: %w", err)
	}
	affected, _ := res.RowsAffected()
	return int(affected), nil
}

func (r *distillationAuditRepository) ListActiveFingerprintPenalties(
	ctx context.Context,
	now time.Time,
	limit int,
) ([]service.DistillationFingerprintPenalty, error) {
	if r == nil || r.db == nil {
		return []service.DistillationFingerprintPenalty{}, nil
	}
	if limit <= 0 {
		limit = 500
	}
	rows, err := r.db.QueryContext(ctx, `
SELECT
    fp.user_id, COALESCE(u.email, ''), COALESCE(u.status, ''),
    fp.client_fingerprint, fp.fingerprint_source, fp.is_relay_user,
    fp.level, fp.applied_rpm_limit, fp.applied_concurrency, fp.strike_count,
    fp.sample_api_key_id, fp.sample_api_key_name, fp.sample_model, fp.sample_user_agent,
    fp.throttled_at, fp.expires_at, fp.last_log_id,
    fp.created_at, fp.updated_at
FROM distillation_fingerprint_penalties fp
LEFT JOIN users u ON u.id = fp.user_id
WHERE fp.expires_at > $1
ORDER BY fp.level DESC, fp.updated_at DESC
LIMIT $2`, now, limit)
	if err != nil {
		return nil, fmt.Errorf("list active distillation fingerprint penalties: %w", err)
	}
	defer func() { _ = rows.Close() }()

	items := make([]service.DistillationFingerprintPenalty, 0)
	for rows.Next() {
		var p service.DistillationFingerprintPenalty
		var appliedRPM, appliedConc, sampleKeyID, lastLogID sql.NullInt64
		if err := rows.Scan(
			&p.UserID, &p.UserEmail, &p.UserStatus,
			&p.ClientFingerprint, &p.FingerprintSource, &p.IsRelayUser,
			&p.Level, &appliedRPM, &appliedConc, &p.StrikeCount,
			&sampleKeyID, &p.SampleAPIKeyName, &p.SampleModel, &p.SampleUserAgent,
			&p.ThrottledAt, &p.ExpiresAt, &lastLogID,
			&p.CreatedAt, &p.UpdatedAt,
		); err != nil {
			return nil, fmt.Errorf("scan distillation fingerprint penalty: %w", err)
		}
		if appliedRPM.Valid {
			v := int(appliedRPM.Int64)
			p.AppliedRPMLimit = &v
		}
		if appliedConc.Valid {
			v := int(appliedConc.Int64)
			p.AppliedConcurrency = &v
		}
		if sampleKeyID.Valid && sampleKeyID.Int64 > 0 {
			v := sampleKeyID.Int64
			p.SampleAPIKeyID = &v
		}
		if lastLogID.Valid && lastLogID.Int64 > 0 {
			v := lastLogID.Int64
			p.LastLogID = &v
		}
		items = append(items, p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate distillation fingerprint penalties: %w", err)
	}
	return items, nil
}

func (r *distillationAuditRepository) DeleteExpiredFingerprintPenalties(ctx context.Context, now time.Time) (int64, error) {
	if r == nil || r.db == nil {
		return 0, nil
	}
	res, err := r.db.ExecContext(ctx, "DELETE FROM distillation_fingerprint_penalties WHERE expires_at <= $1", now)
	if err != nil {
		return 0, fmt.Errorf("delete expired distillation fingerprint penalties: %w", err)
	}
	affected, _ := res.RowsAffected()
	return affected, nil
}

func (r *distillationAuditRepository) DeleteExpiredLogs(
	ctx context.Context,
	hitBefore, nonHitBefore time.Time,
) (*service.DistillationAuditCleanupResult, error) {
	if r == nil || r.db == nil {
		return &service.DistillationAuditCleanupResult{FinishedAt: time.Now()}, nil
	}
	result := &service.DistillationAuditCleanupResult{}
	hitExec, err := r.db.ExecContext(ctx, `
DELETE FROM distillation_audit_logs
WHERE flagged = TRUE AND created_at < $1`, hitBefore)
	if err != nil {
		return nil, fmt.Errorf("delete expired hit distillation logs: %w", err)
	}
	result.DeletedHit, _ = hitExec.RowsAffected()

	nonHitExec, err := r.db.ExecContext(ctx, `
DELETE FROM distillation_audit_logs
WHERE flagged = FALSE AND created_at < $1`, nonHitBefore)
	if err != nil {
		return nil, fmt.Errorf("delete expired non-hit distillation logs: %w", err)
	}
	result.DeletedNonHit, _ = nonHitExec.RowsAffected()

	bucketCutoff := time.Now().UTC().Add(-48 * time.Hour)
	if bucketExec, bErr := r.db.ExecContext(ctx, `
DELETE FROM distillation_traffic_buckets
WHERE bucket_minute < $1`, bucketCutoff); bErr == nil {
		result.DeletedBuckets, _ = bucketExec.RowsAffected()
	}

	result.FinishedAt = time.Now()
	return result, nil
}

func (r *distillationAuditRepository) SearchExcludedAccounts(
	ctx context.Context,
	filter service.ContentModerationAccountSearchFilter,
) ([]service.ContentModerationExcludedAccount, error) {
	if r == nil || r.db == nil {
		return []service.ContentModerationExcludedAccount{}, nil
	}
	return (&contentModerationRepository{db: r.db}).SearchModerationAccounts(ctx, filter)
}

func (r *distillationAuditRepository) ListExcludedAccountsByIDs(
	ctx context.Context,
	ids []int64,
) ([]service.ContentModerationExcludedAccount, error) {
	if r == nil || r.db == nil {
		return []service.ContentModerationExcludedAccount{}, nil
	}
	return (&contentModerationRepository{db: r.db}).ListModerationAccountsByIDs(ctx, ids)
}

func (r *distillationAuditRepository) SearchUsers(
	ctx context.Context,
	keyword string,
	limit int,
) ([]service.DistillationUserSummary, error) {
	if r == nil || r.db == nil {
		return []service.DistillationUserSummary{}, nil
	}
	if limit <= 0 {
		limit = 20
	}
	if limit > 100 {
		limit = 100
	}
	kw := strings.TrimSpace(keyword)
	var (
		rows *sql.Rows
		err  error
	)
	if kw == "" {
		rows, err = r.db.QueryContext(ctx, `
SELECT id, COALESCE(email, ''), COALESCE(username, ''), COALESCE(status, ''), COALESCE(role, '')
FROM users
WHERE deleted_at IS NULL
ORDER BY id DESC
LIMIT $1`, limit)
	} else {
		like := "%" + escapeModerationLikePattern(kw) + "%"
		rows, err = r.db.QueryContext(ctx, `
SELECT id, COALESCE(email, ''), COALESCE(username, ''), COALESCE(status, ''), COALESCE(role, '')
FROM users
WHERE deleted_at IS NULL
  AND (
      email ILIKE $1 ESCAPE '\'
      OR username ILIKE $1 ESCAPE '\'
      OR CAST(id AS TEXT) ILIKE $1 ESCAPE '\'
  )
ORDER BY id ASC
LIMIT $2`, like, limit)
	}
	if err != nil {
		return nil, fmt.Errorf("search distillation users: %w", err)
	}
	defer func() { _ = rows.Close() }()
	return scanDistillationUserSummaries(rows)
}

func (r *distillationAuditRepository) ListUsersByIDs(
	ctx context.Context,
	ids []int64,
) ([]service.DistillationUserSummary, error) {
	if r == nil || r.db == nil || len(ids) == 0 {
		return []service.DistillationUserSummary{}, nil
	}
	rows, err := r.db.QueryContext(ctx, `
SELECT id, COALESCE(email, ''), COALESCE(username, ''), COALESCE(status, ''), COALESCE(role, '')
FROM users
WHERE id = ANY($1)
ORDER BY id ASC`, pq.Array(ids))
	if err != nil {
		return nil, fmt.Errorf("list distillation users by ids: %w", err)
	}
	defer func() { _ = rows.Close() }()
	return scanDistillationUserSummaries(rows)
}

func scanDistillationUserSummaries(rows *sql.Rows) ([]service.DistillationUserSummary, error) {
	items := make([]service.DistillationUserSummary, 0)
	for rows.Next() {
		var u service.DistillationUserSummary
		if err := rows.Scan(&u.ID, &u.Email, &u.Username, &u.Status, &u.Role); err != nil {
			return nil, fmt.Errorf("scan distillation user summary: %w", err)
		}
		items = append(items, u)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate distillation user summaries: %w", err)
	}
	return items, nil
}

func scanDistillationPenalties(rows *sql.Rows) ([]service.DistillationAuditPenalty, error) {
	items := make([]service.DistillationAuditPenalty, 0)
	for rows.Next() {
		var p service.DistillationAuditPenalty
		var appliedRPM, appliedConc, lastLogID sql.NullInt64
		var throttledAt, expiresAt sql.NullTime
		var disabledRaw []byte
		if err := rows.Scan(
			&p.UserID, &p.UserEmail, &p.UserStatus,
			&p.Level, &p.OriginalRPMLimit, &p.OriginalConcurrency,
			&appliedRPM, &appliedConc, &disabledRaw,
			&throttledAt, &expiresAt, &lastLogID,
			&p.CreatedAt, &p.UpdatedAt,
		); err != nil {
			return nil, fmt.Errorf("scan distillation penalty: %w", err)
		}
		populateDistillationPenaltyNullables(&p, appliedRPM, appliedConc, lastLogID, throttledAt, expiresAt, disabledRaw)
		items = append(items, p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate distillation penalties: %w", err)
	}
	return items, nil
}

func populateDistillationPenaltyNullables(
	p *service.DistillationAuditPenalty,
	appliedRPM, appliedConc, lastLogID sql.NullInt64,
	throttledAt, expiresAt sql.NullTime,
	disabledRaw []byte,
) {
	if appliedRPM.Valid {
		v := int(appliedRPM.Int64)
		p.AppliedRPMLimit = &v
	}
	if appliedConc.Valid {
		v := int(appliedConc.Int64)
		p.AppliedConcurrency = &v
	}
	if lastLogID.Valid {
		v := lastLogID.Int64
		p.LastLogID = &v
	}
	if throttledAt.Valid {
		t := throttledAt.Time
		p.ThrottledAt = &t
	}
	if expiresAt.Valid {
		t := expiresAt.Time
		p.ThrottleExpiresAt = &t
	}
	p.DisabledAPIKeyIDs = []int64{}
	_ = json.Unmarshal(disabledRaw, &p.DisabledAPIKeyIDs)
}

func buildDistillationAuditLogWhere(filter service.DistillationAuditLogFilter) ([]string, []any) {
	where := []string{"l.id IS NOT NULL"}
	args := make([]any, 0)
	add := func(expr string, value any) {
		args = append(args, value)
		where = append(where, fmt.Sprintf(expr, len(args)))
	}
	switch strings.ToLower(strings.TrimSpace(filter.Result)) {
	case "hit", "flagged":
		where = append(where, "l.flagged = TRUE")
	case "fp_throttle":
		where = append(where, "l.action = 'fp_throttle'")
	case "throttle", "throttled":
		where = append(where, "l.action IN ('throttle', 'fp_throttle')")
	case "fp_circuit_break", "circuit_break", "circuit_broken":
		where = append(where, "l.action = 'fp_circuit_break'")
	case "disable_key", "key_disabled":
		where = append(where, "l.action = 'disable_key'")
	case "ban", "ban_user", "banned":
		where = append(where, "l.action = 'ban_user'")
	case "observe":
		where = append(where, "l.action IN ('observe', 'allowlist_skip')")
	case "allowlist", "allowlist_skip":
		where = append(where, "l.action = 'allowlist_skip'")
	case "pass", "none":
		where = append(where, "l.flagged = FALSE")
	}
	if filter.GroupID != nil && *filter.GroupID > 0 {
		add("l.group_id = $%d", *filter.GroupID)
	}
	if search := strings.TrimSpace(filter.Search); search != "" {
		like := "%" + escapeModerationLikePattern(search) + "%"
		args = append(args, like, like, like, like, like, like, like)
		idx := len(args) - 6
		where = append(where, fmt.Sprintf(
			"(l.user_email ILIKE $%d ESCAPE '\\' OR CAST(COALESCE(l.user_id, 0) AS TEXT) ILIKE $%d ESCAPE '\\' OR l.api_key_name ILIKE $%d ESCAPE '\\' OR l.model ILIKE $%d ESCAPE '\\' OR l.user_agent ILIKE $%d ESCAPE '\\' OR l.client_fingerprint ILIKE $%d ESCAPE '\\' OR l.action_detail ILIKE $%d ESCAPE '\\')",
			idx, idx+1, idx+2, idx+3, idx+4, idx+5, idx+6,
		))
	}
	if filter.From != nil && !filter.From.IsZero() {
		add("l.created_at >= $%d", *filter.From)
	}
	if filter.To != nil && !filter.To.IsZero() {
		add("l.created_at <= $%d", *filter.To)
	}
	return where, args
}

func normalizeLowerTrimmedSlice(items []string) []string {
	if len(items) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(items))
	out := make([]string, 0, len(items))
	for _, item := range items {
		val := strings.ToLower(strings.TrimSpace(item))
		if val == "" {
			continue
		}
		if _, ok := seen[val]; ok {
			continue
		}
		seen[val] = struct{}{}
		out = append(out, val)
	}
	return out
}

func buildScriptUALikePatterns(keywords []string) []string {
	cleaned := normalizeLowerTrimmedSlice(keywords)
	if len(cleaned) == 0 {
		return nil
	}
	out := make([]string, 0, len(cleaned))
	for _, kw := range cleaned {
		out = append(out, "%"+escapeModerationLikePattern(kw)+"%")
	}
	return out
}
