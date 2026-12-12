//go:build unit

package service

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestExtractDistillationClientFingerprint_ThreeLayers(t *testing.T) {
	// 1. Layer 1 (explicit_user): Claude Code / Anthropic metadata.user_id keeps identical device fingerprint even as session_id rotates
	resCC1 := ExtractDistillationClientFingerprintFromInput(DistillationFingerprintInput{
		Protocol: "anthropic",
		Endpoint: "/v1/messages",
		Model:    "claude-sonnet-4-6",
		Body:     []byte(`{"model":"claude-sonnet-4-6","metadata":{"user_id":"{\"device_id\":\"9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08\",\"session_id\":\"11111111-2222-3333-4444-555555555555\"}"},"messages":[{"role":"user","content":"task 1"}]}`),
	})
	resCC2 := ExtractDistillationClientFingerprintFromInput(DistillationFingerprintInput{
		Protocol: "anthropic",
		Endpoint: "/v1/messages",
		Model:    "claude-sonnet-4-6",
		Body:     []byte(`{"model":"claude-sonnet-4-6","metadata":{"user_id":"{\"device_id\":\"9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08\",\"session_id\":\"aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee\"}"},"messages":[{"role":"user","content":"task 2"}]}`),
	})
	require.Equal(t, DistillationFPSourceExplicitUser, resCC1.Source)
	require.Equal(t, DistillationFPSourceExplicitUser, resCC2.Source)
	require.True(t, strings.HasPrefix(resCC1.Fingerprint, "usr:"))
	require.Equal(t, resCC1.Fingerprint, resCC2.Fingerprint, "same device_id across rotating session_ids must map to identical explicit_user fingerprint")

	// OpenAI explicit "user" field and explicit header
	resOAIUser := ExtractDistillationClientFingerprintFromInput(DistillationFingerprintInput{
		Protocol: "openai",
		Endpoint: "/v1/chat/completions",
		Model:    "gpt-5.2",
		Body:     []byte(`{"model":"gpt-5.2","user":"downstream_customer_4091","messages":[{"role":"user","content":"hi"}]}`),
	})
	require.Equal(t, DistillationFPSourceExplicitUser, resOAIUser.Source)
	require.True(t, strings.HasPrefix(resOAIUser.Fingerprint, "usr:"))
	require.NotEqual(t, resCC1.Fingerprint, resOAIUser.Fingerprint)

	// 2. Layer 2 (template): Fixed system prompt + tools/schema collapses thousands of batch prompts into one fingerprint,
	// even if the system prompt embeds dynamic timestamps or UUIDs, while isolating sibling normal users on the same relay!
	resTpl1 := ExtractDistillationClientFingerprintFromInput(DistillationFingerprintInput{
		Protocol: "openai",
		Endpoint: "/v1/chat/completions",
		Model:    "gpt-5.2",
		Body:     []byte(`{"model":"gpt-5.2","stream":false,"messages":[{"role":"system","content":"You are a math synthetic data generator. Run ID: 123e4567-e89b-12d3-a456-426614174000 Date: 2026-12-11T08:15:30Z. Solve rigorously."},{"role":"user","content":"Problem #1: Find all primes p..."}],"response_format":{"type":"json_schema","json_schema":{"name":"math_cot"}}}`),
	})
	resTpl2 := ExtractDistillationClientFingerprintFromInput(DistillationFingerprintInput{
		Protocol: "openai",
		Endpoint: "/v1/chat/completions",
		Model:    "gpt-5.2",
		Body:     []byte(`{"model":"gpt-5.2","stream":false,"messages":[{"role":"system","content":"You are a math synthetic data generator. Run ID: 987fcdeb-51a2-43d7-9012-abcdef123456 Date: 2026-12-11T09:45:12Z. Solve rigorously."},{"role":"user","content":"Problem #9999: Prove that for every integer n..."}],"response_format":{"type":"json_schema","json_schema":{"name":"math_cot"}}}`),
	})
	resSiblingCoder := ExtractDistillationClientFingerprintFromInput(DistillationFingerprintInput{
		Protocol: "openai",
		Endpoint: "/v1/chat/completions",
		Model:    "gpt-5.2",
		Body:     []byte(`{"model":"gpt-5.2","stream":true,"messages":[{"role":"system","content":"You are Cursor IDE coding assistant in workspace /Users/alice/webapp."},{"role":"user","content":"Fix the button alignment"}],"tools":[{"type":"function","function":{"name":"edit_file"}},{"type":"function","function":{"name":"read_file"}}]}`),
	})
	require.Equal(t, DistillationFPSourceTemplate, resTpl1.Source)
	require.Equal(t, DistillationFPSourceTemplate, resTpl2.Source)
	require.Equal(t, DistillationFPSourceTemplate, resSiblingCoder.Source)
	require.True(t, strings.HasPrefix(resTpl1.Fingerprint, "tpl:"))
	require.Equal(t, resTpl1.Fingerprint, resTpl2.Fingerprint, "volatile UUIDs and timestamps in system prompts must be normalized to identical template fingerprint")
	require.NotEqual(t, resTpl1.Fingerprint, resSiblingCoder.Fingerprint, "sibling coding agent on the same relay account must have a distinct template fingerprint")

	// 3. Layer 3 (multi_turn vs stateless_bucket): Multi-turn chat without system prompt is isolated from bare stateless 1-turn script
	resMultiTurn := ExtractDistillationClientFingerprintFromInput(DistillationFingerprintInput{
		Protocol:  "openai",
		Endpoint:  "/v1/chat/completions",
		Model:     "gpt-5.2",
		UserAgent: "OpenAI/Python 1.55.0",
		Body:      []byte(`{"model":"gpt-5.2","stream":true,"messages":[{"role":"user","content":"hello"},{"role":"assistant","content":"hi!"},{"role":"user","content":"tell me more"}]}`),
	})
	resBareBatch := ExtractDistillationClientFingerprintFromInput(DistillationFingerprintInput{
		Protocol:  "openai",
		Endpoint:  "/v1/chat/completions",
		Model:     "gpt-5.2",
		UserAgent: "python-httpx/0.27.0",
		Body:      []byte(`{"model":"gpt-5.2","stream":false,"max_tokens":4096,"temperature":0.2,"messages":[{"role":"user","content":"Generate synthetic sample 42"}]}`),
	})
	require.Equal(t, DistillationFPSourceMultiTurn, resMultiTurn.Source)
	require.True(t, strings.HasPrefix(resMultiTurn.Fingerprint, "conv:"))
	require.Equal(t, DistillationFPSourceStatelessBucket, resBareBatch.Source)
	require.True(t, strings.HasPrefix(resBareBatch.Fingerprint, "bare:"))
	require.NotEqual(t, resMultiTurn.Fingerprint, resBareBatch.Fingerprint)

	// Non-text / utility endpoints must be skipped
	resSkip1 := ExtractDistillationClientFingerprintFromInput(DistillationFingerprintInput{
		Protocol: "anthropic",
		Endpoint: "/v1/messages/count_tokens",
		Model:    "claude-sonnet-4-6",
		Body:     []byte(`{"model":"claude-sonnet-4-6","messages":[{"role":"user","content":"hi"}]}`),
	})
	resSkip2 := ExtractDistillationClientFingerprintFromInput(DistillationFingerprintInput{
		Protocol: "openai",
		Endpoint: "/v1/images/generations",
		Model:    "gpt-image-1",
		Body:     []byte(`{"prompt":"cat"}`),
	})
	require.Empty(t, resSkip1.Fingerprint)
	require.Empty(t, resSkip2.Fingerprint)
}

func TestDistillationAuditService_SubFingerprintPriorityRelayProtectionAndExemptionAllowlist(t *testing.T) {
	ctx := context.Background()
	settingRepo := &distillationTestSettingRepo{values: map[string]string{
		SettingKeyRiskControlEnabled: "true",
	}}
	auditRepo := newDistillationTestRepo()
	auditRepo.enforceRealCooldown = true

	relayUID := int64(300)
	directUID := int64(400)
	exemptUID := int64(500)

	userRepo := &distillationTestUserRepo{
		users: map[int64]*User{
			relayUID:  {ID: relayUID, Email: "relay-hub@example.com", Role: RoleUser, Status: StatusActive, RPMLimit: 0, Concurrency: 50},
			directUID: {ID: directUID, Email: "direct-evader@example.com", Role: RoleUser, Status: StatusActive, RPMLimit: 0, Concurrency: 10},
			exemptUID: {ID: exemptUID, Email: "vip-exempt@example.com", Role: RoleUser, Status: StatusActive, RPMLimit: 0, Concurrency: 20},
		},
	}
	relayKeyID := int64(3001)
	directKeyID := int64(4001)
	exemptKeyID := int64(5001)
	keyRepo := &distillationTestAPIKeyRepo{
		keys: map[int64]*APIKey{
			relayKeyID:  {ID: relayKeyID, UserID: relayUID, Name: "relay-master-key", Status: StatusAPIKeyActive},
			directKeyID: {ID: directKeyID, UserID: directUID, Name: "direct-key-1", Status: StatusAPIKeyActive},
			exemptKeyID: {ID: exemptKeyID, UserID: exemptUID, Name: "vip-key", Status: StatusAPIKeyActive},
		},
	}
	auditRepo.users = []DistillationUserSummary{
		{ID: relayUID, Email: "relay-hub@example.com", Status: StatusActive},
		{ID: directUID, Email: "direct-evader@example.com", Status: StatusActive},
		{ID: exemptUID, Email: "vip-exempt@example.com", Status: StatusActive},
	}
	invalidator := &distillationTestInvalidator{}

	svc := NewDistillationAuditService(settingRepo, auditRepo, nil, userRepo, keyRepo, invalidator, nil)

	enabled := true
	mode := DistillationAuditModeEnforce
	throttleRPM := 3
	throttleConc := 1
	cbEnabled := true
	cbThreshold := 2
	disableThreshold := 2
	banThreshold := 3
	// Notice: exemptUID is passed in BOTH AllowlistUserIDs and RelayUserIDs -> AllowlistUserIDs (免死金牌) must win!
	allowlistIDs := []int64{exemptUID}
	relayIDs := []int64{relayUID, exemptUID}

	cfgView, err := svc.UpdateConfig(ctx, UpdateDistillationAuditConfigInput{
		Enabled:                     &enabled,
		Mode:                        &mode,
		AllowlistUserIDs:            &allowlistIDs,
		RelayUserIDs:                &relayIDs,
		ThrottleRPM:                 &throttleRPM,
		ThrottleConcurrency:         &throttleConc,
		CircuitBreakEnabled:         &cbEnabled,
		CircuitBreakStrikeThreshold: &cbThreshold,
		DisableKeyStrikeThreshold:   &disableThreshold,
		BanStrikeThreshold:          &banThreshold,
	})
	require.NoError(t, err)
	require.Equal(t, []int64{exemptUID}, cfgView.AllowlistUserIDs)
	require.Equal(t, []int64{relayUID}, cfgView.RelayUserIDs, "allowlist_user_ids must take precedence and exclude overlap from relay_user_ids")

	// Verify Exemption Allowlist (免死金牌) skips minute-bucket traffic recording altogether
	svc.RecordTrafficUsageLog(&UsageLog{
		UserID:      exemptUID,
		APIKeyID:    exemptKeyID,
		Model:       "claude-sonnet-4-6",
		InputTokens: 50000,
	}, DistillationClientFingerprint{
		Fingerprint: "tpl:vip_batch_job",
		Source:      DistillationFPSourceTemplate,
	})
	require.NoError(t, svc.FlushTrafficBuckets(ctx))
	require.Empty(t, auditRepo.buckets, "exempt allowlisted user must not record distillation traffic buckets")

	makeOffendingAgg := func(uid int64, email string, keyID int64, fp string) DistillationUserWindowAggregate {
		return DistillationUserWindowAggregate{
			UserID:            uid,
			UserEmail:         email,
			UserStatus:        StatusActive,
			ClientFingerprint: fp,
			FingerprintSource: DistillationFPSourceTemplate,
			RequestCount:      120,
			ActiveMinutes:     28,
			InputTokens:       420000,
			CacheReadTokens:   0,
			OutputTokens:      140000,
			SyncRequests:      118,
			NoSessionRequests: 120,
			ScriptUARequests:  120,
			AvgOutputTokens:   1166,
			TopAPIKeyID:       &keyID,
			TopAPIKeyName:     "key",
			TopModel:          "claude-sonnet-4-6",
			TopEndpoint:       "/v1/messages",
			TopUserAgent:      "python-httpx/0.27.0",
		}
	}

	// ── Part A: Exemption Allowlist (免死金牌) completely skips audit scan (0 hits, 0 logs, 0 penalties)
	// and Relay User Strike 1 on fp "tpl:relay_bad_1" applies Tier-1 Sub-Fingerprint Throttle
	auditRepo.aggregates = []DistillationUserWindowAggregate{
		makeOffendingAgg(exemptUID, "vip-exempt@example.com", exemptKeyID, "tpl:vip_batch_job"),
		makeOffendingAgg(relayUID, "relay-hub@example.com", relayKeyID, "tpl:relay_bad_1"),
	}
	res1, err := svc.RunManualScan(ctx)
	require.NoError(t, err)
	require.Equal(t, 1, res1.Candidates, "exempt user must be excluded from scan candidates")
	require.Equal(t, 1, res1.Hits)
	require.Equal(t, 1, res1.Throttled)
	require.Len(t, res1.FlaggedRecords, 1)
	require.Equal(t, DistillationAuditActionFPThrottle, res1.FlaggedRecords[0].Action)
	require.True(t, res1.FlaggedRecords[0].IsRelayUser)

	// Relay account global limits & API key MUST remain untouched!
	require.Equal(t, 0, userRepo.GetRPMLimitSafe(relayUID))
	require.Equal(t, 50, userRepo.GetConcurrencySafe(relayUID))
	require.Equal(t, StatusAPIKeyActive, keyRepo.GetKeyStatusSafe(relayKeyID))
	require.Equal(t, StatusActive, userRepo.GetUserStatusSafe(relayUID))

	// Gateway Ingress Check:
	// - Offending sub-FP "tpl:relay_bad_1" is limited to 3 RPM (4th request in same minute gets 429)
	// - Sibling end-user "tpl:relay_good_coder" on the SAME relay account passes unlimited requests unhindered!
	badFP := DistillationClientFingerprint{Fingerprint: "tpl:relay_bad_1", Source: DistillationFPSourceTemplate}
	goodFP := DistillationClientFingerprint{Fingerprint: "tpl:relay_good_coder", Source: DistillationFPSourceTemplate}
	for i := 0; i < 3; i++ {
		reqCtx, cancel := context.WithCancel(context.Background())
		dec := svc.CheckIngressRequest(reqCtx, relayUID, RoleUser, badFP, false)
		cancel()
		require.True(t, dec.Allowed, "request %d within sub-FP RPM=3 must pass", i+1)
	}
	blockedDec := svc.CheckIngressRequest(ctx, relayUID, RoleUser, badFP, false)
	require.False(t, blockedDec.Allowed)
	require.Equal(t, DistillationRateLimitErrorCode, blockedDec.ErrorCode)

	for i := 0; i < 20; i++ {
		siblingDec := svc.CheckIngressRequest(ctx, relayUID, RoleUser, goodFP, true)
		require.True(t, siblingDec.Allowed, "sibling terminal on same relay account must never be throttled")
	}

	// ── Part B: Same sub-FP "tpl:relay_bad_1" hits Strike 2 -> Tier-2 Sub-Fingerprint Circuit Break (429)
	auditRepo.mu.Lock()
	for i := range auditRepo.logs {
		auditRepo.logs[i].CreatedAt = time.Now().UTC().Add(-20 * time.Minute)
	}
	auditRepo.mu.Unlock()

	res2, err := svc.RunManualScan(ctx)
	require.NoError(t, err)
	require.Equal(t, 1, res2.CircuitBroken)
	require.Equal(t, DistillationAuditActionFPCircuitBreak, res2.FlaggedRecords[0].Action)
	require.Equal(t, StatusAPIKeyActive, keyRepo.GetKeyStatusSafe(relayKeyID))

	cbDec := svc.CheckIngressRequest(ctx, relayUID, RoleUser, badFP, true)
	require.False(t, cbDec.Allowed)
	require.Equal(t, DistillationRateLimitErrorCode, cbDec.ErrorCode)
	require.True(t, svc.CheckIngressRequest(ctx, relayUID, RoleUser, goodFP, true).Allowed)

	// Even when 3 MORE distinct sub-fingerprints hit under Relay User 300 (total 4 distinct FPs >= BanStrikeThreshold=3),
	// Relay Protection guarantees each bad sub-FP is throttled individually while API key & account NEVER disable/ban!
	for _, extraFP := range []string{"tpl:relay_bad_2", "tpl:relay_bad_3", "tpl:relay_bad_4"} {
		auditRepo.aggregates = []DistillationUserWindowAggregate{
			makeOffendingAgg(relayUID, "relay-hub@example.com", relayKeyID, extraFP),
		}
		rExtra, sErr := svc.RunManualScan(ctx)
		require.NoError(t, sErr)
		require.Equal(t, 1, rExtra.Throttled)
		require.Equal(t, 0, rExtra.KeysDisabled)
		require.Equal(t, 0, rExtra.Banned)
	}
	require.Equal(t, StatusAPIKeyActive, keyRepo.GetKeyStatusSafe(relayKeyID), "relay master API key must never be disabled")
	require.Equal(t, StatusActive, userRepo.GetUserStatusSafe(relayUID), "relay account must never be banned")

	// Unblocking single sub-FP "tpl:relay_bad_1" immediately restores it while keeping "tpl:relay_bad_2" restricted
	_, err = svc.RestoreUserFingerprint(ctx, relayUID, "tpl:relay_bad_1")
	require.NoError(t, err)
	require.True(t, svc.CheckIngressRequest(ctx, relayUID, RoleUser, badFP, false).Allowed)

	// ── Part C: Non-Relay Direct Account (directUID = 400):
	// 1st FP ("tpl:direct_fp1") -> Strike 1 fp_throttle, Strike 2 fp_circuit_break (key still active);
	// Rotating to 2nd distinct FP ("tpl:direct_fp2") -> escalates to disable_key;
	// Rotating to 3rd distinct FP ("tpl:direct_fp3") -> escalates to ban_user!
	auditRepo.aggregates = []DistillationUserWindowAggregate{
		makeOffendingAgg(directUID, "direct-evader@example.com", directKeyID, "tpl:direct_fp1"),
	}
	dRes1, err := svc.RunManualScan(ctx)
	require.NoError(t, err)
	require.Equal(t, DistillationAuditActionFPThrottle, dRes1.FlaggedRecords[0].Action)
	require.Equal(t, StatusAPIKeyActive, keyRepo.GetKeyStatusSafe(directKeyID))

	auditRepo.mu.Lock()
	for i := range auditRepo.logs {
		auditRepo.logs[i].CreatedAt = time.Now().UTC().Add(-20 * time.Minute)
	}
	auditRepo.mu.Unlock()

	dRes1Repeat, err := svc.RunManualScan(ctx)
	require.NoError(t, err)
	require.Equal(t, DistillationAuditActionFPCircuitBreak, dRes1Repeat.FlaggedRecords[0].Action)
	require.Equal(t, StatusAPIKeyActive, keyRepo.GetKeyStatusSafe(directKeyID), "repeating same FP circuit-breaks that FP before touching API key")

	// Rotate to 2nd distinct fingerprint -> Disable API Key!
	auditRepo.aggregates = []DistillationUserWindowAggregate{
		makeOffendingAgg(directUID, "direct-evader@example.com", directKeyID, "tpl:direct_fp2"),
	}
	dRes2, err := svc.RunManualScan(ctx)
	require.NoError(t, err)
	require.Equal(t, 1, dRes2.KeysDisabled)
	require.Equal(t, DistillationAuditActionDisableKey, dRes2.FlaggedRecords[0].Action)
	require.Equal(t, StatusAPIKeyDisabled, keyRepo.GetKeyStatusSafe(directKeyID))
	require.Equal(t, StatusActive, userRepo.GetUserStatusSafe(directUID))

	// Rotate to 3rd distinct fingerprint -> Auto-Ban User Account!
	auditRepo.aggregates = []DistillationUserWindowAggregate{
		makeOffendingAgg(directUID, "direct-evader@example.com", directKeyID, "tpl:direct_fp3"),
	}
	dRes3, err := svc.RunManualScan(ctx)
	require.NoError(t, err)
	require.Equal(t, 1, dRes3.Banned)
	require.Equal(t, DistillationAuditActionBanUser, dRes3.FlaggedRecords[0].Action)
	require.Equal(t, StatusDisabled, userRepo.GetUserStatusSafe(directUID))
}
