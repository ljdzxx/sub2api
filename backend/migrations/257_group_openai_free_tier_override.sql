ALTER TABLE groups
    ADD COLUMN IF NOT EXISTS openai_free_tier_override VARCHAR(16) NOT NULL DEFAULT ''
    CHECK (openai_free_tier_override IN ('', 'free_fast', 'free_ultrafast'));
