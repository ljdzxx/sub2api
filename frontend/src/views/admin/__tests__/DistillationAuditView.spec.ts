import { readFileSync } from 'node:fs'
import { dirname, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { defineComponent, h } from 'vue'
import { flushPromises, mount } from '@vue/test-utils'

import DistillationAuditView from '../DistillationAuditView.vue'
import type {
  DistillationAuditConfig,
  DistillationAuditLog,
  DistillationAuditRuntimeStatus,
} from '@/api/admin/distillationAudit'
import en from '@/i18n/locales/en'
import zh from '@/i18n/locales/zh'

const here = dirname(fileURLToPath(import.meta.url))
const read = (path: string) => readFileSync(resolve(here, path), 'utf8')

const {
  getConfig,
  updateConfig,
  searchAccounts,
  searchUsers,
  getStatus,
  listLogs,
  runScan,
  restoreUser,
  getGroups,
  showError,
  showSuccess,
} = vi.hoisted(() => ({
  getConfig: vi.fn(),
  updateConfig: vi.fn(),
  searchAccounts: vi.fn(),
  searchUsers: vi.fn(),
  getStatus: vi.fn(),
  listLogs: vi.fn(),
  runScan: vi.fn(),
  restoreUser: vi.fn(),
  getGroups: vi.fn(),
  showError: vi.fn(),
  showSuccess: vi.fn(),
}))

vi.mock('@/api/admin', () => ({
  adminAPI: {
    distillationAudit: {
      getConfig,
      updateConfig,
      searchAccounts,
      searchUsers,
      getStatus,
      listLogs,
      runScan,
      restoreUser,
    },
    groups: {
      getAll: getGroups,
    },
  },
}))

vi.mock('@/stores/app', () => ({
  useAppStore: () => ({
    showError,
    showSuccess,
  }),
}))

vi.mock('@/utils/apiError', () => ({
  extractApiErrorMessage: (_err: unknown, fallback: string) => fallback,
}))

vi.mock('vue-i18n', async () => {
  const actual = await vi.importActual<typeof import('vue-i18n')>('vue-i18n')
  return {
    ...actual,
    useI18n: () => ({
      t: (key: string, params?: Record<string, string | number>) =>
        key.replace(/\{(\w+)\}/g, (_, token) => String(params?.[token] ?? `{${token}}`)),
    }),
  }
})

const AppLayoutStub = defineComponent({
  setup(_, { slots }) {
    return () => h('div', slots.default?.())
  },
})

const BaseDialogStub = defineComponent({
  props: {
    show: { type: Boolean, default: false },
    title: { type: String, default: '' },
  },
  setup(props, { slots }) {
    return () => (props.show ? h('div', { 'data-dialog': props.title }, [slots.default?.(), slots.footer?.()]) : null)
  },
})

const sampleConfig = (): DistillationAuditConfig => ({
  enabled: true,
  mode: 'enforce',
  window_minutes: 30,
  scan_interval_minutes: 5,
  cooldown_minutes: 15,
  min_requests: 60,
  score_threshold: 60,
  min_matched_features: 2,
  record_non_hits: false,
  all_groups: true,
  group_ids: [],
  excluded_account_ids: [19],
  excluded_accounts: [{ id: 19, name: 'OpenAI OAuth #19', platform: 'openai', type: 'oauth' }],
  allowlist_user_ids: [501],
  allowlist_users: [{ id: 501, email: 'vip-exempt@example.com', status: 'active' }],
  relay_user_ids: [88],
  relay_users: [{ id: 88, email: 'relay-hub@example.com', status: 'active' }],
  model_filter: { type: 'all', models: [] },
  features: {
    low_cache_hit_enabled: true,
    low_cache_hit_weight: 35,
    max_cache_hit_percent: 8,
    min_tokens_for_cache_eval: 10000,
    high_duty_cycle_enabled: true,
    high_duty_cycle_weight: 25,
    min_duty_cycle_percent: 80,
    high_sync_ratio_enabled: true,
    high_sync_ratio_weight: 15,
    min_sync_ratio_percent: 70,
    script_ua_no_session_enabled: true,
    script_ua_no_session_weight: 15,
    min_script_ua_ratio_percent: 70,
    min_no_session_ratio_percent: 80,
    script_ua_keywords: ['python-httpx', 'openai-python'],
    batch_output_enabled: true,
    batch_output_weight: 10,
    min_avg_output_tokens: 800,
    high_rpm_threshold: 15,
  },
  strike_window_hours: 24,
  auto_throttle_enabled: true,
  throttle_rpm: 10,
  throttle_concurrency: 1,
  throttle_duration_minutes: 60,
  disable_key_enabled: true,
  disable_key_strike_threshold: 2,
  auto_ban_enabled: true,
  ban_strike_threshold: 3,
  email_on_hit: true,
  hit_retention_days: 90,
  non_hit_retention_days: 3,
})

const sampleStatus = (): DistillationAuditRuntimeStatus => ({
  enabled: true,
  risk_control_enabled: true,
  scheduler_active: true,
  mode: 'enforce',
  window_minutes: 30,
  scan_interval_minutes: 5,
  scanning: false,
  next_scan_at: '2026-12-11T07:05:00Z',
  total_scans: 18,
  auto_scans: 17,
  manual_scans: 1,
  total_evaluated_users: 42,
  total_hits: 3,
  total_throttled: 2,
  total_keys_disabled: 1,
  total_banned: 0,
  total_restored: 1,
  scan_errors: 0,
  last_scan_at: '2026-12-11T07:00:00Z',
  last_scan_source: 'auto',
  last_scan_duration_ms: 34,
  last_scan_candidates: 4,
  last_scan_hits: 1,
  active_penalties: [
    {
      user_id: 77,
      user_email: 'distiller@example.com',
      user_status: 'active',
      level: 1,
      original_rpm_limit: 0,
      original_concurrency: 5,
      applied_rpm_limit: 10,
      applied_concurrency: 1,
      disabled_api_key_ids: [],
      throttled_at: '2026-12-11T07:00:00Z',
      throttle_expires_at: '2026-12-11T08:00:00Z',
      created_at: '2026-12-11T07:00:00Z',
      updated_at: '2026-12-11T07:00:00Z',
    },
  ],
  active_fingerprint_penalties: [
    {
      user_id: 88,
      user_email: 'relay-hub@example.com',
      user_status: 'active',
      client_fingerprint: 'tpl:abcd1234ef567890',
      fingerprint_source: 'template',
      is_relay_user: true,
      level: 1,
      applied_rpm_limit: 10,
      applied_concurrency: 1,
      strike_count: 1,
      throttled_at: '2026-12-11T07:00:00Z',
      expires_at: '2026-12-11T08:00:00Z',
      created_at: '2026-12-11T07:00:00Z',
      updated_at: '2026-12-11T07:00:00Z',
    },
  ],
  active_fp_throttled_count: 1,
  active_fp_circuit_broken_count: 0,
  active_throttled_count: 1,
  active_key_disabled_count: 0,
  active_banned_count: 0,
  last_cleanup_deleted_hit: 0,
  last_cleanup_deleted_non_hit: 0,
})

const sampleLog = (): DistillationAuditLog => ({
  id: 10,
  window_start: '2026-12-11T06:30:00Z',
  window_end: '2026-12-11T07:00:00Z',
  window_minutes: 30,
  user_id: 77,
  user_email: 'distiller@example.com',
  user_status: 'active',
  penalty_level: 1,
  api_key_id: 501,
  api_key_name: 'batch-runner',
  group_id: 2,
  group_name: 'Claude Max Pool',
  provider: 'anthropic',
  model: 'claude-sonnet-4-6',
  endpoint: '/v1/messages',
  user_agent: 'python-httpx/0.27.0',
  mode: 'enforce',
  action: 'throttle',
  action_detail: '一级处置：动态限速 RPM≤10、并发≤1',
  flagged: true,
  risk_level: 'critical',
  highest_feature: 'low_cache_hit',
  risk_score: 90,
  score_threshold: 60,
  matched_features: ['low_cache_hit', 'high_duty_cycle', 'high_sync_ratio', 'script_ua_no_session'],
  feature_scores: {
    low_cache_hit: 35,
    high_duty_cycle: 25,
    high_sync_ratio: 15,
    script_ua_no_session: 15,
    batch_output_profile: 0,
  },
  metrics_snapshot: {
    request_count: 120,
    window_minutes: 30,
    avg_rpm: 4,
    active_minutes: 28,
    duty_cycle_percent: 93.3,
    input_tokens: 450000,
    output_tokens: 130000,
    cache_creation_tokens: 0,
    cache_read_tokens: 2000,
    total_input_side: 452000,
    cache_hit_percent: 0.4,
    sync_requests: 118,
    sync_ratio_percent: 98.3,
    no_session_requests: 120,
    no_session_percent: 100,
    script_ua_requests: 120,
    script_ua_percent: 100,
    avg_output_tokens: 1083,
    avg_duration_ms: 19200,
    stddev_duration_ms: 1200,
    distinct_api_keys: 1,
    distinct_models: 1,
    total_cost: 4.52,
  },
  threshold_snapshot: {
    min_requests: 60,
    score_threshold: 60,
    min_matched_features: 2,
    features: sampleConfig().features,
  },
  strike_count: 1,
  auto_throttled: true,
  key_disabled: false,
  auto_banned: false,
  email_sent: true,
  eval_duration_ms: 34,
  created_at: '2026-12-11T07:00:00Z',
})

describe('DistillationAuditView & integration surface', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    getConfig.mockResolvedValue(sampleConfig())
    getStatus.mockResolvedValue(sampleStatus())
    getGroups.mockResolvedValue([{ id: 2, name: 'Claude Max Pool', platform: 'anthropic' }])
    listLogs.mockResolvedValue({ items: [sampleLog()], total: 1, page: 1, page_size: 20, pages: 1 })
    runScan.mockResolvedValue({
      window_start: '2026-12-11T06:30:00Z',
      window_end: '2026-12-11T07:00:00Z',
      candidates: 4,
      hits: 1,
      throttled: 1,
      keys_disabled: 0,
      banned: 0,
      duration_ms: 28,
      flagged_records: [sampleLog()],
    })
    restoreUser.mockResolvedValue({
      user_id: 77,
      status: 'active',
      restored_limits: true,
      restored_api_key_ids: [],
    })
    updateConfig.mockImplementation(async (payload) => ({
      ...sampleConfig(),
      ...payload,
    }))
  })

  it('registers /admin/distillation-audit under Security Audit menu and keeps zh/en locales symmetric', () => {
    expect(zh.nav.distillationAudit).toBe('蒸馏审计')
    expect(en.nav.distillationAudit).toBe('Distillation Audit')
    expect(Object.keys(zh.admin.distillationAudit)).toEqual(Object.keys(en.admin.distillationAudit))

    const sidebar = read('../../../components/layout/AppSidebar.vue')
    const group = sidebar.slice(sidebar.indexOf("path: '/admin/security-audit'"), sidebar.indexOf("path: '/admin/redeem'"))
    expect(group).toContain("path: '/admin/distillation-audit'")
    expect(group).toContain("t('nav.distillationAudit')")

    const router = read('../../../router/index.ts')
    const route = router.slice(router.indexOf("path: '/admin/distillation-audit'"), router.indexOf("path: '/admin/prompt-audit'"))
    expect(route).toContain('requiresAuth: true')
    expect(route).toContain('requiresAdmin: true')
    expect(route).toContain('requiresRiskControl: true')
  })

  it('renders active penalties, triggers manual scan, restores user, opens detail snapshot, and saves config', async () => {
    const wrapper = mount(DistillationAuditView, {
      global: {
        stubs: {
          AppLayout: AppLayoutStub,
          BaseDialog: BaseDialogStub,
          Icon: true,
          Select: true,
          Toggle: true,
          Pagination: true,
          ModelWhitelistSelector: true,
          RiskControlExcludedAccountsSelector: true,
        },
      },
    })
    await flushPromises()

    expect(wrapper.text()).toContain('distiller@example.com')
    expect(wrapper.text()).toContain('relay-hub@example.com')
    expect(wrapper.text()).toContain('vip-exempt@example.com')
    expect(wrapper.text()).toContain('OpenAI OAuth #19')
    expect(wrapper.get('[data-test="auto-scheduler-status"]').text()).toContain('schedulerActiveEnforce')
    expect(wrapper.get('[data-test="auto-scheduler-status"]').text()).toContain('nextScanAt')

    // Trigger manual scan
    await wrapper.get('[data-test="run-manual-scan-btn"]').trigger('click')
    await flushPromises()
    expect(runScan).toHaveBeenCalledTimes(1)

    // Unblock single sub-terminal fingerprint under relay account
    await wrapper.get('[data-test="restore-fp-penalty-88-tpl:abcd1234ef567890"]').trigger('click')
    await flushPromises()
    expect(restoreUser).toHaveBeenCalledWith(88, 'tpl:abcd1234ef567890')

    // Restore restricted user
    await wrapper.get('[data-test="restore-penalty-user-77"]').trigger('click')
    await flushPromises()
    expect(restoreUser).toHaveBeenCalledWith(77)

    // Open feature snapshot detail dialog
    await wrapper.get('[data-test="open-distillation-detail-btn"]').trigger('click')
    await flushPromises()
    expect(wrapper.text()).toContain('python-httpx/0.27.0')

    // Open settings and save configuration
    await wrapper.get('[data-test="open-distillation-settings-btn"]').trigger('click')
    await flushPromises()
    await wrapper.get('[data-test="save-distillation-config-btn"]').trigger('click')
    await flushPromises()
    expect(updateConfig).toHaveBeenCalledTimes(1)
    expect(updateConfig).toHaveBeenCalledWith(
      expect.objectContaining({
        allowlist_user_ids: [501],
        relay_user_ids: [88],
        circuit_break_enabled: true,
      })
    )
    wrapper.unmount()
  })
})
