-- 安全审计：自动反蒸馏风控模块（滑动窗口特征评估记录与阶梯处置恢复状态）

CREATE TABLE IF NOT EXISTS distillation_audit_logs (
    id                  BIGSERIAL PRIMARY KEY,
    window_start        TIMESTAMPTZ NOT NULL,
    window_end          TIMESTAMPTZ NOT NULL,
    window_minutes      INT NOT NULL DEFAULT 30,
    user_id             BIGINT REFERENCES users(id) ON DELETE SET NULL,
    user_email          VARCHAR(255) NOT NULL DEFAULT '',
    api_key_id          BIGINT REFERENCES api_keys(id) ON DELETE SET NULL,
    api_key_name        VARCHAR(100) NOT NULL DEFAULT '',
    group_id            BIGINT REFERENCES groups(id) ON DELETE SET NULL,
    group_name          VARCHAR(255) NOT NULL DEFAULT '',
    provider            VARCHAR(64) NOT NULL DEFAULT '',
    model               VARCHAR(255) NOT NULL DEFAULT '',
    endpoint            VARCHAR(128) NOT NULL DEFAULT '',
    user_agent          VARCHAR(512) NOT NULL DEFAULT '',
    mode                VARCHAR(32) NOT NULL DEFAULT 'observe',
    action              VARCHAR(32) NOT NULL DEFAULT 'none',
    action_detail       TEXT NOT NULL DEFAULT '',
    flagged             BOOLEAN NOT NULL DEFAULT FALSE,
    risk_level          VARCHAR(32) NOT NULL DEFAULT 'low',
    highest_feature     VARCHAR(64) NOT NULL DEFAULT '',
    risk_score          DECIMAL(8, 2) NOT NULL DEFAULT 0,
    score_threshold     DECIMAL(8, 2) NOT NULL DEFAULT 60,
    matched_features    JSONB NOT NULL DEFAULT '[]'::jsonb,
    feature_scores      JSONB NOT NULL DEFAULT '{}'::jsonb,
    metrics_snapshot    JSONB NOT NULL DEFAULT '{}'::jsonb,
    threshold_snapshot  JSONB NOT NULL DEFAULT '{}'::jsonb,
    strike_count        INT NOT NULL DEFAULT 0,
    auto_throttled      BOOLEAN NOT NULL DEFAULT FALSE,
    key_disabled        BOOLEAN NOT NULL DEFAULT FALSE,
    auto_banned         BOOLEAN NOT NULL DEFAULT FALSE,
    email_sent          BOOLEAN NOT NULL DEFAULT FALSE,
    eval_duration_ms    INT,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_distillation_audit_logs_created_at
    ON distillation_audit_logs(created_at DESC);
CREATE INDEX IF NOT EXISTS idx_distillation_audit_logs_group_created_at
    ON distillation_audit_logs(group_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_distillation_audit_logs_flagged_created_at
    ON distillation_audit_logs(flagged, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_distillation_audit_logs_user_created_at
    ON distillation_audit_logs(user_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_distillation_audit_logs_action_created_at
    ON distillation_audit_logs(action, created_at DESC);

CREATE TABLE IF NOT EXISTS distillation_audit_penalties (
    user_id                BIGINT PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    level                  INT NOT NULL DEFAULT 1,
    original_rpm_limit     INT NOT NULL DEFAULT 0,
    original_concurrency   INT NOT NULL DEFAULT 5,
    applied_rpm_limit      INT,
    applied_concurrency    INT,
    disabled_api_key_ids   JSONB NOT NULL DEFAULT '[]'::jsonb,
    throttled_at           TIMESTAMPTZ,
    throttle_expires_at    TIMESTAMPTZ,
    last_log_id            BIGINT REFERENCES distillation_audit_logs(id) ON DELETE SET NULL,
    created_at             TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at             TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_distillation_audit_penalties_throttle_expires
    ON distillation_audit_penalties(throttle_expires_at)
    WHERE throttle_expires_at IS NOT NULL;
