-- 安全审计：蒸馏审计子终端指纹识别、分钟级流量分桶与子指纹精准限流状态

ALTER TABLE distillation_audit_logs
    ADD COLUMN IF NOT EXISTS client_fingerprint VARCHAR(96) NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS fingerprint_source VARCHAR(32) NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS is_relay_user BOOLEAN NOT NULL DEFAULT FALSE;

CREATE INDEX IF NOT EXISTS idx_distillation_audit_logs_user_fp_created_at
    ON distillation_audit_logs(user_id, client_fingerprint, created_at DESC);

CREATE TABLE IF NOT EXISTS distillation_traffic_buckets (
    bucket_minute         TIMESTAMPTZ NOT NULL,
    user_id               BIGINT NOT NULL,
    client_fingerprint    VARCHAR(96) NOT NULL,
    fingerprint_source    VARCHAR(32) NOT NULL DEFAULT '',
    api_key_id            BIGINT NOT NULL DEFAULT 0,
    group_id              BIGINT NOT NULL DEFAULT 0,
    account_id            BIGINT NOT NULL DEFAULT 0,
    model                 VARCHAR(255) NOT NULL DEFAULT '',
    endpoint              VARCHAR(128) NOT NULL DEFAULT '',
    user_agent            VARCHAR(512) NOT NULL DEFAULT '',
    request_count         INT NOT NULL DEFAULT 0,
    sync_requests         INT NOT NULL DEFAULT 0,
    no_session_requests   INT NOT NULL DEFAULT 0,
    input_tokens          BIGINT NOT NULL DEFAULT 0,
    output_tokens         BIGINT NOT NULL DEFAULT 0,
    cache_creation_tokens BIGINT NOT NULL DEFAULT 0,
    cache_read_tokens     BIGINT NOT NULL DEFAULT 0,
    duration_ms_sum       DOUBLE PRECISION NOT NULL DEFAULT 0,
    duration_ms_sq_sum    DOUBLE PRECISION NOT NULL DEFAULT 0,
    total_cost            DOUBLE PRECISION NOT NULL DEFAULT 0,
    updated_at            TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (bucket_minute, user_id, client_fingerprint, api_key_id, group_id, account_id, model)
);

CREATE INDEX IF NOT EXISTS idx_distillation_traffic_buckets_minute
    ON distillation_traffic_buckets(bucket_minute DESC);

CREATE INDEX IF NOT EXISTS idx_distillation_traffic_buckets_user_minute
    ON distillation_traffic_buckets(user_id, bucket_minute DESC);

CREATE TABLE IF NOT EXISTS distillation_fingerprint_penalties (
    user_id               BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    client_fingerprint    VARCHAR(96) NOT NULL,
    fingerprint_source    VARCHAR(32) NOT NULL DEFAULT '',
    is_relay_user         BOOLEAN NOT NULL DEFAULT FALSE,
    level                 INT NOT NULL DEFAULT 1,
    applied_rpm_limit     INT,
    applied_concurrency   INT,
    strike_count          INT NOT NULL DEFAULT 1,
    sample_api_key_id     BIGINT,
    sample_api_key_name   VARCHAR(100) NOT NULL DEFAULT '',
    sample_model          VARCHAR(255) NOT NULL DEFAULT '',
    sample_user_agent     VARCHAR(512) NOT NULL DEFAULT '',
    throttled_at          TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    expires_at            TIMESTAMPTZ NOT NULL,
    last_log_id           BIGINT REFERENCES distillation_audit_logs(id) ON DELETE SET NULL,
    created_at            TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at            TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (user_id, client_fingerprint)
);

CREATE INDEX IF NOT EXISTS idx_distillation_fp_penalties_expires
    ON distillation_fingerprint_penalties(expires_at);
