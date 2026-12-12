<template>
  <div
    ref="containerRef"
    :data-test="`${testPrefix}-section`"
    class="space-y-4 rounded-lg border border-gray-100 p-4 dark:border-dark-700"
  >
    <div class="flex flex-col gap-2 lg:flex-row lg:items-center lg:justify-between">
      <div>
        <div class="flex flex-wrap items-center gap-2">
          <h3 class="text-base font-semibold text-gray-900 dark:text-white">
            {{ title }}
          </h3>
          <span
            v-if="badgeText"
            class="inline-flex rounded-full px-2 py-0.5 text-xs font-medium"
            :class="badgeClass"
          >
            {{ badgeText }}
          </span>
        </div>
        <p class="mt-1 text-sm text-gray-500 dark:text-gray-400">
          {{ hint }}
        </p>
      </div>
      <span
        class="inline-flex w-fit shrink-0 rounded-md bg-gray-100 px-2.5 py-1 text-xs font-medium text-gray-600 dark:bg-dark-700 dark:text-gray-300"
      >
        {{ summaryLabel }}
      </span>
    </div>

    <div class="relative">
      <Icon
        name="search"
        size="sm"
        class="pointer-events-none absolute left-3 top-1/2 -translate-y-1/2 text-gray-400"
      />
      <input
        v-model="searchQuery"
        :data-test="`${testPrefix}-search`"
        type="search"
        autocomplete="off"
        class="input w-full pl-9"
        :placeholder="searchPlaceholder"
        @input="scheduleSearch"
        @focus="handleFocus"
      />

      <div
        v-if="showDropdown"
        :data-test="`${testPrefix}-dropdown`"
        class="absolute left-0 right-0 top-full z-20 mt-1 max-h-60 overflow-y-auto rounded-lg border border-gray-200 bg-white shadow-lg dark:border-dark-500 dark:bg-dark-700"
      >
        <div v-if="searching" class="px-3 py-3 text-sm text-gray-500 dark:text-gray-400">
          {{ t('common.loading') }}
        </div>
        <template v-else-if="searchResults.length > 0">
          <button
            v-for="item in searchResults"
            :key="item.id"
            type="button"
            :data-test="`${testPrefix}-option-${item.id}`"
            :disabled="selectedIdSet.has(item.id)"
            class="flex w-full min-w-0 items-center justify-between gap-3 px-3 py-2 text-left text-sm transition-colors hover:bg-gray-50 disabled:cursor-not-allowed disabled:opacity-60 dark:hover:bg-dark-600"
            @click="addUser(item)"
          >
            <div class="flex min-w-0 items-center gap-2">
              <span class="shrink-0 font-mono text-xs text-gray-400">UID {{ item.id }}</span>
              <span class="min-w-0 truncate font-medium text-gray-900 dark:text-white">
                {{ item.email || item.username || `UID ${item.id}` }}
              </span>
              <span
                v-if="item.username && item.email"
                class="shrink-0 truncate rounded bg-gray-100 px-1.5 py-0.5 text-xs text-gray-600 dark:bg-dark-800 dark:text-gray-300"
              >
                {{ item.username }}
              </span>
            </div>
            <span
              class="shrink-0 text-xs font-medium"
              :class="
                selectedIdSet.has(item.id)
                  ? 'text-gray-400 dark:text-gray-500'
                  : otherIdSet.has(item.id)
                    ? 'text-amber-600 dark:text-amber-300'
                    : 'text-primary-600 dark:text-primary-300'
              "
            >
              {{
                selectedIdSet.has(item.id)
                  ? t('admin.distillationAudit.userLists.alreadyAdded')
                  : otherIdSet.has(item.id)
                    ? t('admin.distillationAudit.userLists.inOtherList')
                    : t('common.add')
              }}
            </span>
          </button>
        </template>
        <div v-else class="px-3 py-3 text-sm text-gray-500 dark:text-gray-400">
          {{ t('admin.distillationAudit.userLists.noSearchResults') }}
        </div>
      </div>
    </div>

    <div v-if="modelValue.length > 0" class="space-y-2">
      <div class="flex items-center justify-between gap-2">
        <span class="text-xs font-medium text-gray-600 dark:text-gray-300">
          {{ t('admin.distillationAudit.userLists.selectedCount', { count: modelValue.length }) }}
        </span>
        <button
          type="button"
          :data-test="`${testPrefix}-clear`"
          class="text-xs font-medium text-red-600 hover:text-red-700 dark:text-red-400 dark:hover:text-red-300"
          @click="clearAll"
        >
          {{ t('admin.distillationAudit.userLists.clearAll') }}
        </button>
      </div>

      <div class="flex flex-wrap gap-2">
        <span
          v-for="user in modelValue"
          :key="user.id"
          :data-test="`${testPrefix}-chip-${user.id}`"
          class="inline-flex max-w-full items-center gap-1.5 rounded-lg border border-gray-200 bg-gray-50 px-2.5 py-1.5 text-xs text-gray-800 dark:border-dark-600 dark:bg-dark-800 dark:text-gray-200"
        >
          <span class="shrink-0 font-mono text-gray-400">UID {{ user.id }}</span>
          <span class="max-w-[220px] truncate font-medium">{{ user.email || user.username || `UID ${user.id}` }}</span>
          <button
            type="button"
            :data-test="`${testPrefix}-remove-${user.id}`"
            class="ml-0.5 inline-flex h-4 w-4 shrink-0 items-center justify-center rounded text-gray-400 hover:bg-gray-200 hover:text-gray-700 dark:hover:bg-dark-600 dark:hover:text-white"
            :title="t('common.delete')"
            @click="removeUser(user.id)"
          >
            <Icon name="x" size="xs" />
          </button>
        </span>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { adminAPI } from '@/api/admin'
import type {
  DistillationUserSummary,
  SearchDistillationUsersParams,
} from '@/api/admin/distillationAudit'
import Icon from '@/components/icons/Icon.vue'
import { useAppStore } from '@/stores/app'
import { extractApiErrorMessage } from '@/utils/apiError'

const props = withDefaults(
  defineProps<{
    modelValue: DistillationUserSummary[]
    otherListIds?: number[]
    title: string
    hint: string
    searchPlaceholder: string
    testPrefix: string
    badgeText?: string
    badgeClass?: string
    searchFn?: (params: SearchDistillationUsersParams) => Promise<DistillationUserSummary[]>
  }>(),
  {
    otherListIds: () => [],
    badgeText: '',
    badgeClass: 'bg-primary-50 text-primary-700 dark:bg-primary-900/30 dark:text-primary-300',
    searchFn: undefined,
  }
)

const emit = defineEmits<{
  (event: 'update:modelValue', value: DistillationUserSummary[]): void
  (event: 'added', user: DistillationUserSummary): void
}>()

const { t } = useI18n()
const appStore = useAppStore()
const containerRef = ref<HTMLElement | null>(null)
const searchQuery = ref('')
const searchResults = ref<DistillationUserSummary[]>([])
const searching = ref(false)
const showDropdown = ref(false)
let searchTimer: ReturnType<typeof setTimeout> | null = null
let searchRequestId = 0

const selectedIdSet = computed(() => new Set(props.modelValue.map((item) => item.id)))
const otherIdSet = computed(() => new Set(props.otherListIds))

const summaryLabel = computed(() =>
  props.modelValue.length > 0
    ? t('admin.distillationAudit.userLists.summaryCount', { count: props.modelValue.length })
    : t('admin.distillationAudit.userLists.summaryNone')
)

async function runSearch() {
  const requestId = ++searchRequestId
  searching.value = true
  try {
    const fn = props.searchFn ?? adminAPI.distillationAudit.searchUsers
    const items = await fn({
      search: searchQuery.value.trim() || undefined,
      limit: 20,
    })
    if (requestId !== searchRequestId) return
    searchResults.value = Array.isArray(items) ? items : []
  } catch (error: unknown) {
    if (requestId !== searchRequestId) return
    searchResults.value = []
    appStore.showError(extractApiErrorMessage(error, t('admin.distillationAudit.loadFailed')))
  } finally {
    if (requestId === searchRequestId) {
      searching.value = false
    }
  }
}

function scheduleSearch() {
  showDropdown.value = true
  if (searchTimer) {
    clearTimeout(searchTimer)
  }
  searchTimer = setTimeout(() => {
    void runSearch()
  }, 250)
}

function handleFocus() {
  showDropdown.value = true
  if (searchResults.value.length === 0 && !searching.value) {
    void runSearch()
  }
}

function addUser(user: DistillationUserSummary) {
  if (selectedIdSet.value.has(user.id)) return
  emit('update:modelValue', [...props.modelValue, user])
  emit('added', user)
}

function removeUser(userID: number) {
  emit(
    'update:modelValue',
    props.modelValue.filter((item) => item.id !== userID)
  )
}

function clearAll() {
  emit('update:modelValue', [])
}

function handleDocumentClick(event: MouseEvent) {
  if (!showDropdown.value) return
  const target = event.target as Node | null
  if (containerRef.value && target && !containerRef.value.contains(target)) {
    showDropdown.value = false
  }
}

onMounted(() => {
  document.addEventListener('mousedown', handleDocumentClick)
})

onUnmounted(() => {
  document.removeEventListener('mousedown', handleDocumentClick)
  if (searchTimer) {
    clearTimeout(searchTimer)
  }
})
</script>
