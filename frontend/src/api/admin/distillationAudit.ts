import { apiClient } from '../client'
import type {
  ContentModerationExcludedAccount,
  ContentModerationModelFilter,
  SearchContentModerationAccountsParams,
} from './riskControl'

export type DistillationAuditMode = 'off' | 'observe' | 'enforce'
export type DistillationAuditAction =
  | 'none'
  | 'observe'
  | 'allowlist_skip'
  | 'fp_throttle'
  | 'fp_circuit_break'
  | 'throttle'
  | 'disable_key'
  | 'ban_user'
export type DistillationRiskLevel = 'low' | 'medium' | 'high' | 'critical'
export type DistillationFingerprintSource =
  | 'explicit_user'
  | 'template'
  | 'multi_turn'
  | 'stateless_bucket'
  | 'fp_rotation'
  | 'legacy'
  | string

export interface DistillationUserSummary {
  id: number
  email: string
  username?: string
  status: string
  role?: string
}

export interface SearchDistillationUsersParams {
  search?: string
  limit?: number
}

export interface DistillationFeatureThresholds {
  low_cache_hit_enabled: boolean
  low_cache_hit_weight: number
  max_cache_hit_percent: number
  min_tokens_for_cache_eval: number
  high_duty_cycle_enabled: boolean
  high_duty_cycle_weight: number
  min_duty_cycle_percent: number
  high_sync_ratio_enabled: boolean
  high_sync_ratio_weight: number
  min_sync_ratio_percent: number
  script_ua_no_session_enabled: boolean
  script_ua_no_session_weight: number
  min_script_ua_ratio_percent: number
  min_no_session_ratio_percent: number
  script_ua_keywords: string[]
  batch_output_enabled: boolean
  batch_output_weight: number
  min_avg_output_tokens: number
  high_rpm_threshold: number
}

export interface DistillationAuditConfig {
  enabled: boolean
  mode: DistillationAuditMode
  window_minutes: number
  scan_interval_minutes: number
  cooldown_minutes: number
  min_requests: number
  score_threshold: number
  min_matched_features: number
  record_non_hits: boolean
  all_groups: boolean
  group_ids: number[]
  excluded_account_ids: number[]
  excluded_accounts: ContentModerationExcludedAccount[]
  allowlist_user_ids?: number[]
  allowlist_users?: DistillationUserSummary[]
  relay_user_ids?: number[]
  relay_users?: DistillationUserSummary[]
  model_filter: ContentModerationModelFilter
  features: DistillationFeatureThresholds
  strike_window_hours: number
  auto_throttle_enabled: boolean
  throttle_rpm: number
  throttle_concurrency: number
  throttle_duration_minutes: number
  circuit_break_enabled?: boolean
  circuit_break_strike_threshold?: number
  circuit_break_duration_minutes?: number
  disable_key_enabled: boolean
  disable_key_strike_threshold: number
  auto_ban_enabled: boolean
  ban_strike_threshold: number
  email_on_hit: boolean
  hit_retention_days: number
  non_hit_retention_days: number
}

export interface UpdateDistillationAuditConfig {
  enabled?: boolean
  mode?: DistillationAuditMode
  window_minutes?: number
  scan_interval_minutes?: number
  cooldown_minutes?: number
  min_requests?: number
  score_threshold?: number
  min_matched_features?: number
  record_non_hits?: boolean
  all_groups?: boolean
  group_ids?: number[]
  excluded_account_ids?: number[]
  allowlist_user_ids?: number[]
  relay_user_ids?: number[]
  model_filter?: ContentModerationModelFilter
  features?: DistillationFeatureThresholds
  strike_window_hours?: number
  auto_throttle_enabled?: boolean
  throttle_rpm?: number
  throttle_concurrency?: number
  throttle_duration_minutes?: number
  circuit_break_enabled?: boolean
  circuit_break_strike_threshold?: number
  circuit_break_duration_minutes?: number
  disable_key_enabled?: boolean
  disable_key_strike_threshold?: number
  auto_ban_enabled?: boolean
  ban_strike_threshold?: number
  email_on_hit?: boolean
  hit_retention_days?: number
  non_hit_retention_days?: number
}

export interface DistillationMetricsSnapshot {
  request_count: number
  window_minutes: number
  avg_rpm: number
  active_minutes: number
  duty_cycle_percent: number
  input_tokens: number
  output_tokens: number
  cache_creation_tokens: number
  cache_read_tokens: number
  total_input_side: number
  cache_hit_percent: number
  sync_requests: number
  sync_ratio_percent: number
  no_session_requests: number
  no_session_percent: number
  script_ua_requests: number
  script_ua_percent: number
  avg_output_tokens: number
  avg_duration_ms: number
  stddev_duration_ms: number
  distinct_api_keys: number
  distinct_models: number
  total_cost: number
}

export interface DistillationThresholdSnapshot {
  min_requests: number
  score_threshold: number
  min_matched_features: number
  features: DistillationFeatureThresholds
}

export interface DistillationAuditLog {
  id: number
  window_start: string
  window_end: string
  window_minutes: number
  user_id?: number | null
  user_email: string
  user_status?: string
  client_fingerprint?: string
  fingerprint_source?: DistillationFingerprintSource
  is_relay_user?: boolean
  penalty_level?: number
  api_key_id?: number | null
  api_key_name: string
  group_id?: number | null
  group_name: string
  provider: string
  model: string
  endpoint: string
  user_agent: string
  mode: DistillationAuditMode | string
  action: DistillationAuditAction | string
  action_detail: string
  flagged: boolean
  risk_level: DistillationRiskLevel | string
  highest_feature: string
  risk_score: number
  score_threshold: number
  matched_features: string[]
  feature_scores: Record<string, number>
  metrics_snapshot: DistillationMetricsSnapshot
  threshold_snapshot: DistillationThresholdSnapshot
  strike_count: number
  auto_throttled: boolean
  key_disabled: boolean
  auto_banned: boolean
  email_sent: boolean
  eval_duration_ms?: number | null
  created_at: string
}

export interface DistillationAuditPenalty {
  user_id: number
  user_email: string
  user_status: string
  level: number
  original_rpm_limit: number
  original_concurrency: number
  applied_rpm_limit?: number | null
  applied_concurrency?: number | null
  disabled_api_key_ids: number[]
  throttled_at?: string | null
  throttle_expires_at?: string | null
  last_log_id?: number | null
  created_at: string
  updated_at: string
}

export interface DistillationFingerprintPenalty {
  user_id: number
  user_email: string
  user_status: string
  client_fingerprint: string
  fingerprint_source: DistillationFingerprintSource
  is_relay_user: boolean
  level: number
  applied_rpm_limit?: number | null
  applied_concurrency?: number | null
  strike_count: number
  sample_api_key_id?: number | null
  sample_api_key_name?: string
  sample_model?: string
  sample_user_agent?: string
  throttled_at: string
  expires_at: string
  last_log_id?: number | null
  created_at: string
  updated_at: string
}

export interface DistillationAuditRuntimeStatus {
  enabled: boolean
  risk_control_enabled: boolean
  scheduler_active?: boolean
  mode: DistillationAuditMode
  window_minutes: number
  scan_interval_minutes: number
  scanning: boolean
  next_scan_at?: string
  total_scans: number
  auto_scans?: number
  manual_scans?: number
  total_evaluated_users: number
  total_hits: number
  total_throttled: number
  total_circuit_broken?: number
  total_keys_disabled: number
  total_banned: number
  total_restored: number
  scan_errors: number
  last_scan_at?: string
  last_scan_source?: string
  last_scan_duration_ms: number
  last_scan_candidates: number
  last_scan_hits: number
  last_scan_error?: string
  active_penalties: DistillationAuditPenalty[]
  active_fingerprint_penalties?: DistillationFingerprintPenalty[]
  active_fp_throttled_count?: number
  active_fp_circuit_broken_count?: number
  active_throttled_count: number
  active_key_disabled_count: number
  active_banned_count: number
  last_cleanup_at?: string
  last_cleanup_deleted_hit: number
  last_cleanup_deleted_non_hit: number
}

export interface DistillationAuditScanResult {
  window_start: string
  window_end: string
  candidates: number
  hits: number
  throttled: number
  circuit_broken?: number
  keys_disabled: number
  banned: number
  duration_ms: number
  flagged_records: DistillationAuditLog[]
}

export interface DistillationAuditRestoreUserResponse {
  user_id: number
  client_fingerprint?: string
  status: string
  restored_limits: boolean
  restored_api_key_ids: number[]
  restored_fingerprints?: number
}

export interface ListDistillationAuditLogsParams {
  page?: number
  page_size?: number
  result?: string
  group_id?: number
  search?: string
  from?: string
  to?: string
}

export interface DistillationAuditLogsResponse {
  items: DistillationAuditLog[]
  total: number
  page: number
  page_size: number
  pages: number
}

export async function getConfig(): Promise<DistillationAuditConfig> {
  const { data } = await apiClient.get<DistillationAuditConfig>('/admin/distillation-audit/config')
  return data
}

export async function updateConfig(
  payload: UpdateDistillationAuditConfig
): Promise<DistillationAuditConfig> {
  const { data } = await apiClient.put<DistillationAuditConfig>('/admin/distillation-audit/config', payload)
  return data
}

export async function searchAccounts(
  params: SearchContentModerationAccountsParams = {}
): Promise<ContentModerationExcludedAccount[]> {
  const query: Record<string, string | number | boolean> = {}
  if (params.search) query.search = params.search
  if (params.all_groups !== undefined) query.all_groups = params.all_groups
  if (params.group_ids && params.group_ids.length > 0) {
    query.group_ids = params.group_ids.join(',')
  }
  if (params.limit !== undefined) query.limit = params.limit
  const { data } = await apiClient.get<ContentModerationExcludedAccount[]>(
    '/admin/distillation-audit/accounts/search',
    { params: query }
  )
  return data
}

export async function getStatus(): Promise<DistillationAuditRuntimeStatus> {
  const { data } = await apiClient.get<DistillationAuditRuntimeStatus>('/admin/distillation-audit/status')
  return data
}

export async function listLogs(
  params: ListDistillationAuditLogsParams = {}
): Promise<DistillationAuditLogsResponse> {
  const { data } = await apiClient.get<DistillationAuditLogsResponse>('/admin/distillation-audit/logs', {
    params,
  })
  return data
}

export async function runScan(): Promise<DistillationAuditScanResult> {
  const { data } = await apiClient.post<DistillationAuditScanResult>('/admin/distillation-audit/scan')
  return data
}

export async function searchUsers(
  params: SearchDistillationUsersParams = {}
): Promise<DistillationUserSummary[]> {
  const query: Record<string, string | number> = {}
  if (params.search) query.search = params.search
  if (params.limit !== undefined) query.limit = params.limit
  const { data } = await apiClient.get<DistillationUserSummary[]>(
    '/admin/distillation-audit/users/search',
    { params: query }
  )
  return data
}

export async function restoreUser(
  userID: number,
  fingerprint?: string
): Promise<DistillationAuditRestoreUserResponse> {
  if (fingerprint) {
    const { data } = await apiClient.post<DistillationAuditRestoreUserResponse>(
      `/admin/distillation-audit/users/${userID}/restore`,
      undefined,
      { params: { fingerprint } }
    )
    return data
  }
  const { data } = await apiClient.post<DistillationAuditRestoreUserResponse>(
    `/admin/distillation-audit/users/${userID}/restore`
  )
  return data
}

export const distillationAuditAPI = {
  getConfig,
  updateConfig,
  searchAccounts,
  searchUsers,
  getStatus,
  listLogs,
  runScan,
  restoreUser,
}

export default distillationAuditAPI
