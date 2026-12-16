<template>
  <BaseDialog
    :show="show"
    :title="t('admin.groups.transferModal.title')"
    width="narrow"
    @close="$emit('close')"
  >
    <div v-if="sourceGroup" class="space-y-4">
      <!-- 提示说明 -->
      <p class="text-sm text-gray-600 dark:text-gray-400">
        {{
          t('admin.groups.transferModal.hint', {
            source: sourceGroup.name,
            count: loadingCount ? '...' : keyCount,
          })
        }}
      </p>

      <!-- 专属源分组权限移除提醒 -->
      <div
        v-if="sourceGroup.is_exclusive && sourceGroup.subscription_type !== 'subscription'"
        class="rounded-lg border border-amber-200 bg-amber-50 px-3 py-2 text-xs text-amber-800 dark:border-amber-800/50 dark:bg-amber-900/20 dark:text-amber-300"
      >
        {{ t('admin.groups.transferModal.exclusiveSourceNotice') }}
      </div>

      <!-- 源分组 -> 目标分组预览 -->
      <div class="rounded-lg border border-gray-200 bg-gray-50 p-3 dark:border-dark-600 dark:bg-dark-800">
        <div class="flex items-center gap-2">
          <PlatformIcon :platform="sourceGroup.platform" size="xs" />
          <span class="truncate font-medium text-gray-900 dark:text-white">{{ sourceGroup.name }}</span>
          <span
            v-if="!loadingCount"
            class="rounded bg-gray-200/80 px-1.5 py-0.5 text-xs text-gray-600 dark:bg-dark-600 dark:text-gray-300"
          >
            {{ t('admin.groups.transferModal.keyCount', { count: keyCount }) }}
          </span>
          <Icon name="arrowRight" size="sm" class="ml-auto shrink-0 text-gray-400" />
          <span
            v-if="selectedTargetGroup"
            class="truncate font-medium text-primary-600 dark:text-primary-400"
          >
            {{ selectedTargetGroup.name }}
          </span>
          <span v-else class="text-sm text-gray-400">?</span>
        </div>
      </div>

      <!-- 候选目标分组列表 -->
      <div v-if="loadingGroups" class="flex justify-center py-6">
        <Icon name="refresh" size="md" class="animate-spin text-primary-500" />
      </div>
      <div
        v-else-if="availableGroups.length > 0"
        class="max-h-64 space-y-2 overflow-y-auto"
        data-testid="transfer-target-group-list"
      >
        <label
          v-for="group in availableGroups"
          :key="group.id"
          :data-testid="`transfer-target-option-${group.id}`"
          class="flex cursor-pointer items-center gap-3 rounded-lg border-2 p-3 transition-all"
          :class="
            selectedGroupId === group.id
              ? 'border-primary-400 bg-primary-50/50 dark:border-primary-500 dark:bg-primary-900/20'
              : 'border-gray-200 hover:border-gray-300 dark:border-dark-600 dark:hover:border-dark-500'
          "
        >
          <input
            v-model="selectedGroupId"
            type="radio"
            :value="group.id"
            class="sr-only"
          />
          <div
            class="flex h-5 w-5 shrink-0 items-center justify-center rounded-full border-2 transition-all"
            :class="
              selectedGroupId === group.id
                ? 'border-primary-500 bg-primary-500'
                : 'border-gray-300 dark:border-dark-500'
            "
          >
            <div v-if="selectedGroupId === group.id" class="h-2 w-2 rounded-full bg-white"></div>
          </div>
          <div class="min-w-0 flex-1">
            <div class="flex items-center gap-2">
              <span class="truncate font-medium text-gray-900 dark:text-white">{{ group.name }}</span>
              <span :class="['badge text-xs', group.is_exclusive ? 'badge-primary' : 'badge-gray']">
                {{ group.is_exclusive ? t('admin.groups.exclusive') : t('admin.groups.public') }}
              </span>
            </div>
            <div class="mt-0.5 text-xs text-gray-500 dark:text-gray-400">
              {{ group.rate_multiplier }}x ·
              {{ t('admin.groups.accountsCount', { count: group.account_count || 0 }) }}
            </div>
          </div>
        </label>
      </div>
      <div v-else class="py-6 text-center text-sm text-gray-400">
        {{ t('admin.groups.transferModal.noTargetGroups') }}
      </div>
    </div>

    <template #footer>
      <div class="flex justify-end gap-3">
        <button type="button" class="btn btn-secondary px-5" @click="$emit('close')">
          {{ t('common.cancel') }}
        </button>
        <button
          type="button"
          data-testid="confirm-transfer-keys"
          :disabled="!selectedGroupId || submitting || loadingGroups"
          class="btn btn-primary px-6"
          @click="handleTransfer"
        >
          <svg
            v-if="submitting"
            class="-ml-1 mr-2 h-4 w-4 animate-spin"
            fill="none"
            viewBox="0 0 24 24"
          >
            <circle
              class="opacity-25"
              cx="12"
              cy="12"
              r="10"
              stroke="currentColor"
              stroke-width="4"
            ></circle>
            <path
              class="opacity-75"
              fill="currentColor"
              d="M4 12a8 8 0 018-8V0C5.373 0 0 5.373 0 12h4zm2 5.291A7.962 7.962 0 014 12H0c0 3.042 1.135 5.824 3 7.938l3-2.647z"
            ></path>
          </svg>
          {{
            submitting
              ? t('admin.groups.transferModal.transferring')
              : t('admin.groups.transferModal.confirm')
          }}
        </button>
      </div>
    </template>
  </BaseDialog>
</template>

<script setup lang="ts">
import { ref, computed, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useAppStore } from '@/stores/app'
import { adminAPI } from '@/api/admin'
import { extractApiErrorMessage } from '@/utils/apiError'
import type { AdminGroup } from '@/types'
import BaseDialog from '@/components/common/BaseDialog.vue'
import PlatformIcon from '@/components/common/PlatformIcon.vue'
import Icon from '@/components/icons/Icon.vue'

interface Props {
  show: boolean
  sourceGroup: AdminGroup | null
}

const props = defineProps<Props>()
const emit = defineEmits(['close', 'success'])

const { t } = useI18n()
const appStore = useAppStore()

const selectedGroupId = ref<number | null>(null)
const candidateGroups = ref<AdminGroup[]>([])
const loadingGroups = ref(false)
const loadingCount = ref(false)
const keyCount = ref(0)
const submitting = ref(false)
let loadSeq = 0

const availableGroups = computed(() => {
  if (!props.sourceGroup) return []
  return candidateGroups.value.filter(
    (g) =>
      g.status === 'active' &&
      g.platform === props.sourceGroup!.platform &&
      g.subscription_type !== 'subscription' &&
      g.id !== props.sourceGroup!.id
  )
})

const selectedTargetGroup = computed(() =>
  availableGroups.value.find((g) => g.id === selectedGroupId.value) || null
)

const loadModalData = async (group: AdminGroup) => {
  const seq = ++loadSeq
  loadingGroups.value = true
  loadingCount.value = true
  candidateGroups.value = []
  keyCount.value = 0

  const [groupsRes, keysRes] = await Promise.allSettled([
    adminAPI.groups.getAll(group.platform),
    adminAPI.groups.getGroupApiKeys(group.id, 1, 1),
  ])

  if (seq !== loadSeq) return

  if (groupsRes.status === 'fulfilled') {
    candidateGroups.value = groupsRes.value || []
  } else {
    console.error('Failed to load target groups:', groupsRes.reason)
  }
  loadingGroups.value = false

  if (keysRes.status === 'fulfilled') {
    keyCount.value = keysRes.value?.total ?? 0
  } else {
    console.error('Failed to load group API key count:', keysRes.reason)
  }
  loadingCount.value = false
}

watch(
  () => [props.show, props.sourceGroup?.id] as const,
  ([show]) => {
    selectedGroupId.value = null
    if (show && props.sourceGroup) {
      void loadModalData(props.sourceGroup)
    } else {
      loadSeq++
    }
  },
  { immediate: true }
)

const handleTransfer = async () => {
  if (!props.sourceGroup || !selectedGroupId.value) return
  const target = selectedTargetGroup.value
  submitting.value = true
  try {
    const result = await adminAPI.groups.transferApiKeys(
      props.sourceGroup.id,
      selectedGroupId.value
    )
    if (result.migrated_keys > 0) {
      appStore.showSuccess(
        t('admin.groups.transferModal.success', {
          count: result.migrated_keys,
          target: target?.name || `#${selectedGroupId.value}`,
        })
      )
    } else {
      appStore.showInfo(t('admin.groups.transferModal.emptySuccess'))
    }
    emit('success')
    emit('close')
  } catch (error) {
    appStore.showError(
      extractApiErrorMessage(error, t('admin.groups.transferModal.failed'))
    )
    console.error('Failed to transfer group API keys:', error)
  } finally {
    submitting.value = false
  }
}
</script>
