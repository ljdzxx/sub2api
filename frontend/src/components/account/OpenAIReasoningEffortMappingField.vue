<template>
  <details class="border-t border-gray-200 pt-4 dark:border-dark-600">
    <summary class="cursor-pointer text-sm font-medium">
      {{ t('admin.accounts.openai.reasoningEffortMapping') }}
      <span v-if="Object.keys(mapping).length">({{ Object.keys(mapping).length }})</span>
    </summary>
    <p class="input-hint mt-2">{{ t('admin.accounts.openai.reasoningEffortMappingHint') }}</p>
    <div class="mt-2 grid gap-2 sm:grid-cols-2">
      <label v-for="source in sources" :key="source" class="flex items-center gap-2">
        <span class="w-16 shrink-0 text-sm">{{ source }} →</span>
        <select :name="`reasoning_effort_mapping[${source}]`" class="input" :value="mapping[source] || ''" @change="setTarget(source, $event)">
          <option value="">{{ t('admin.accounts.openai.keepReasoningEffort') }}</option>
          <option v-for="target in levels" :key="target" :value="target">
            {{ target }}
          </option>
        </select>
      </label>
    </div>
  </details>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { reasoningEffortSourceOptionsForPlatform } from '@/views/admin/groupsReasoningEffort'

const { t } = useI18n()
const mapping = defineModel<Record<string, string>>({ required: true })
const levels = reasoningEffortSourceOptionsForPlatform('openai').map(option => option.value)

const sources = ['-', ...levels]

function setTarget(source: string, event: Event) {
  const target = (event.target as HTMLSelectElement).value
  const next = { ...mapping.value }
  if (target) next[source] = target
  else delete next[source]
  mapping.value = next
}
</script>
