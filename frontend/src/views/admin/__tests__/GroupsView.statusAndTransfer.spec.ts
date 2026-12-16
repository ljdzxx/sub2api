import { defineComponent } from 'vue'
import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'

import type { AdminGroup } from '@/types'
import GroupsView from '@/views/admin/GroupsView.vue'

const {
  listGroups,
  toggleGroupStatus,
  getAllGroups,
  getGroupApiKeys,
  transferApiKeys,
  getModelAllowlistCandidates,
  getUsageSummary,
  getCapacitySummary,
  getLiveCapability,
  showSuccess,
  showError,
  showInfo
} = vi.hoisted(() => ({
  listGroups: vi.fn(),
  toggleGroupStatus: vi.fn(),
  getAllGroups: vi.fn(),
  getGroupApiKeys: vi.fn(),
  transferApiKeys: vi.fn(),
  getModelAllowlistCandidates: vi.fn(),
  getUsageSummary: vi.fn(),
  getCapacitySummary: vi.fn(),
  getLiveCapability: vi.fn(),
  showSuccess: vi.fn(),
  showError: vi.fn(),
  showInfo: vi.fn()
}))

const authState = vi.hoisted(() => ({ isSimpleMode: false }))

vi.mock('@/api/admin', () => ({
  adminAPI: {
    groups: {
      list: listGroups,
      toggleStatus: toggleGroupStatus,
      getAll: getAllGroups,
      getGroupApiKeys,
      transferApiKeys,
      duplicate: vi.fn(),
      getModelAllowlistCandidates,
      getUsageSummary,
      getCapacitySummary,
      getLiveCapability,
      create: vi.fn(),
      update: vi.fn(),
      delete: vi.fn(),
      updateSortOrder: vi.fn()
    },
    accounts: {
      list: vi.fn(),
      getById: vi.fn()
    }
  }
}))

vi.mock('@/stores/app', () => ({
  useAppStore: () => ({ showSuccess, showError, showInfo })
}))

vi.mock('@/stores/auth', () => ({
  useAuthStore: () => authState
}))

vi.mock('@/stores/onboarding', () => ({
  useOnboardingStore: () => ({
    isCurrentStep: vi.fn(() => false),
    nextStep: vi.fn()
  })
}))

vi.mock('vue-i18n', async () => {
  const actual = await vi.importActual<typeof import('vue-i18n')>('vue-i18n')
  return {
    ...actual,
    useI18n: () => ({ t: (key: string) => key })
  }
})

function makeGroup(overrides: Partial<AdminGroup> = {}): AdminGroup {
  return {
    id: 1,
    name: 'Source Group',
    description: null,
    platform: 'openai',
    rate_multiplier: 1,
    rpm_limit: 0,
    is_exclusive: false,
    status: 'active',
    subscription_type: 'standard',
    daily_limit_usd: null,
    weekly_limit_usd: null,
    monthly_limit_usd: null,
    allow_image_generation: false,
    allow_batch_image_generation: false,
    image_rate_independent: false,
    image_rate_multiplier: 1,
    batch_image_discount_multiplier: 0.5,
    batch_image_hold_multiplier: 0.6,
    image_price_1k: null,
    image_price_2k: null,
    image_price_4k: null,
    video_rate_independent: false,
    video_rate_multiplier: 1,
    video_price_480p: null,
    video_price_720p: null,
    video_price_1080p: null,
    web_search_price_per_call: null,
    peak_rate_enabled: false,
    peak_start: '',
    peak_end: '',
    peak_rate_multiplier: 1,
    claude_code_only: false,
    fallback_group_id: null,
    fallback_group_id_on_invalid_request: null,
    allow_messages_dispatch: false,
    default_mapped_model: '',
    messages_dispatch_model_config: undefined,
    require_oauth_only: false,
    require_privacy_set: false,
    created_at: '2026-07-16T00:00:00Z',
    updated_at: '2026-07-16T00:00:00Z',
    model_routing: null,
    model_routing_enabled: false,
    mcp_xml_inject: true,
    supported_model_scopes: [],
    account_count: 2,
    active_account_count: 2,
    rate_limited_account_count: 0,
    model_allowlist: undefined,
    sort_order: 10,
    ...overrides
  }
}

const AppLayoutStub = defineComponent({
  template: '<main><slot /></main>'
})

const TablePageLayoutStub = defineComponent({
  template: '<section><slot name="filters" /><slot name="table" /><slot name="pagination" /></section>'
})

const DataTableStub = defineComponent({
  props: {
    data: { type: Array, default: () => [] },
    columns: { type: Array, default: () => [] },
    loading: { type: Boolean, default: false }
  },
  template: `
    <div>
      <div v-for="row in data" :key="row.id" :data-testid="'group-row-' + row.id">
        <slot name="cell-status" :row="row" :value="row.status" />
        <slot name="cell-actions" :row="row" />
      </div>
    </div>
  `
})

const BaseDialogStub = defineComponent({
  props: {
    show: { type: Boolean, default: false }
  },
  template: '<div v-if="show"><slot /><slot name="footer" /></div>'
})

function mountView() {
  return mount(GroupsView, {
    global: {
      stubs: {
        AppLayout: AppLayoutStub,
        TablePageLayout: TablePageLayoutStub,
        DataTable: DataTableStub,
        Pagination: true,
        BaseDialog: BaseDialogStub,
        ConfirmDialog: true,
        EmptyState: true,
        Select: true,
        PlatformIcon: true,
        Icon: true,
        GroupCapacityBadge: true,
        GroupRateMultipliersModal: true,
        GroupRPMOverridesModal: true,
        VueDraggable: true
      }
    }
  })
}

describe('GroupsView status toggle and transfer keys', () => {
  beforeEach(() => {
    authState.isSimpleMode = false
    localStorage.clear()
    vi.spyOn(console, 'error').mockImplementation(() => {})
    for (const fn of [
      listGroups,
      toggleGroupStatus,
      getAllGroups,
      getGroupApiKeys,
      transferApiKeys,
      getModelAllowlistCandidates,
      getUsageSummary,
      getCapacitySummary,
      getLiveCapability,
      showSuccess,
      showError,
      showInfo
    ]) {
      fn.mockReset()
    }

    getModelAllowlistCandidates.mockResolvedValue([])
    getUsageSummary.mockResolvedValue([])
    getCapacitySummary.mockResolvedValue([])
    getLiveCapability.mockResolvedValue({ supported: false })
  })

  it('toggles group status via inline switch button', async () => {
    const src = makeGroup({ id: 11, status: 'active' })
    listGroups.mockResolvedValue({
      items: [src],
      total: 1,
      page: 1,
      page_size: 20,
      pages: 1
    })
    toggleGroupStatus.mockResolvedValue({ ...src, status: 'inactive' })

    const wrapper = mountView()
    await flushPromises()

    const toggleBtn = wrapper.find('[data-testid="group-status-toggle"]')
    expect(toggleBtn.exists()).toBe(true)
    expect(toggleBtn.classes()).toContain('bg-primary-500')

    await toggleBtn.trigger('click')
    await flushPromises()

    expect(toggleGroupStatus).toHaveBeenCalledWith(11, 'inactive')
    expect(wrapper.find('[data-testid="group-status-toggle"]').classes()).toContain('bg-gray-200')
  })

  it('opens transfer modal, filters eligible same-platform standard groups, and transfers keys', async () => {
    const src = makeGroup({ id: 10, name: 'OpenAI Old', platform: 'openai' })
    const dstSamePlatform = makeGroup({ id: 20, name: 'OpenAI Target', platform: 'openai', is_exclusive: true })
    const dstSubscription = makeGroup({ id: 21, name: 'OpenAI Sub', platform: 'openai', subscription_type: 'subscription' })
    const dstOtherPlatform = makeGroup({ id: 22, name: 'Claude Target', platform: 'anthropic' })
    const dstInactive = makeGroup({ id: 23, name: 'OpenAI Disabled', platform: 'openai', status: 'inactive' })

    listGroups.mockResolvedValue({
      items: [src],
      total: 1,
      page: 1,
      page_size: 20,
      pages: 1
    })
    getAllGroups.mockResolvedValue([
      src,
      dstSamePlatform,
      dstSubscription,
      dstOtherPlatform,
      dstInactive
    ])
    getGroupApiKeys.mockResolvedValue({
      items: [],
      total: 4,
      page: 1,
      page_size: 1,
      pages: 4
    })
    transferApiKeys.mockResolvedValue({
      migrated_keys: 4,
      affected_users: 2
    })

    const wrapper = mountView()
    await flushPromises()

    const transferBtn = wrapper.find('[data-testid="group-transfer-keys"]')
    expect(transferBtn.exists()).toBe(true)
    await transferBtn.trigger('click')
    await flushPromises()

    expect(getAllGroups).toHaveBeenCalledWith('openai')
    expect(getGroupApiKeys).toHaveBeenCalledWith(10, 1, 1)

    // Only dstSamePlatform (id=20) should be listed
    expect(wrapper.find('[data-testid="transfer-target-option-20"]').exists()).toBe(true)
    expect(wrapper.find('[data-testid="transfer-target-option-10"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="transfer-target-option-21"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="transfer-target-option-22"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="transfer-target-option-23"]').exists()).toBe(false)

    await wrapper.find('[data-testid="transfer-target-option-20"] input[type="radio"]').setValue()
    await wrapper.find('[data-testid="confirm-transfer-keys"]').trigger('click')
    await flushPromises()

    expect(transferApiKeys).toHaveBeenCalledWith(10, 20)
    expect(showSuccess).toHaveBeenCalledWith('admin.groups.transferModal.success')
  })
})
