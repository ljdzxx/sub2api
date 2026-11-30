<template>
  <section data-testid="gemini-usage-policy" class="space-y-3 border-t border-gray-200 pt-4 dark:border-dark-600">
    <div class="flex items-center justify-between gap-4">
      <h4 class="text-sm font-medium">{{ t(prefix + 'title') }}</h4>
      <Toggle v-model="policy.enabled" :aria-label="t(prefix + 'title')" />
    </div>
    <template v-if="policy.enabled">
      <div class="flex items-center justify-between gap-4">
        <label class="input-label">{{ t(group + 'forceResponseModelMatch') }}</label>
        <Toggle v-model="policy.force_response_model_match" :aria-label="t(group + 'forceResponseModelMatch')" />
      </div>
      <p class="input-hint">{{ t(prefix + 'modelHint') }}</p>
      <label v-for="field in fields" :key="field.key" class="block">
        <span class="input-label">{{ t(field.label) }}</span>
        <input v-model.number="policy[field.key]" :name="field.key" class="input" type="number" required min="0"
          :max="field.key === 'amplification_min_input_tokens' ? undefined : 100"
          :step="field.key === 'amplification_min_input_tokens' ? 1 : 0.01" />
        <span class="input-hint">{{ t(field.hint) }}</span>
      </label>
    </template>
  </section>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import Toggle from '@/components/common/Toggle.vue'
import type { GeminiUsagePolicy } from './geminiUsagePolicy'

const { t } = useI18n()
const policy = defineModel<GeminiUsagePolicy>({ required: true })
const group = 'admin.groups.cacheReadDeduction.'
const prefix = 'admin.accounts.gemini.usagePolicy.'
const fields = [
  { key: 'deduction_percent', label: group + 'title', hint: group + 'hint' },
  { key: 'deduction_below_percent', label: prefix + 'below', hint: prefix + 'belowHint' },
  { key: 'amplification_percent', label: group + 'amplificationTitle', hint: prefix + 'amplifyHint' },
  { key: 'amplification_probability_percent', label: prefix + 'probability', hint: prefix + 'probabilityHint' },
  { key: 'amplification_min_input_tokens', label: group + 'amplificationThreshold', hint: group + 'amplificationThresholdHint' }
] as const
</script>
