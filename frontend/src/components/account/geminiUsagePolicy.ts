export const geminiPolicyKey = 'gemini_experimental_usage_policy'

export function geminiUsagePolicy(extra?: Record<string, unknown>) {
  const defaults = {
    enabled: false,
    force_response_model_match: false,
    deduction_percent: 0,
    deduction_below_percent: 100,
    amplification_percent: 0,
    amplification_probability_percent: 0,
    amplification_min_input_tokens: 0
  }
  const stored = extra?.[geminiPolicyKey] as Partial<typeof defaults> | undefined
  return { ...defaults, ...stored }
}

export type GeminiUsagePolicy = ReturnType<typeof geminiUsagePolicy>

export function validGeminiUsagePolicy(policy: GeminiUsagePolicy) {
  const percentages = [policy.deduction_percent, policy.deduction_below_percent, policy.amplification_percent, policy.amplification_probability_percent]
  return percentages.every(n => Number.isFinite(n) && n >= 0 && n <= 100 && Math.abs(n * 100 - Math.round(n * 100)) <= 1e-8)
    && Number.isSafeInteger(policy.amplification_min_input_tokens) && policy.amplification_min_input_tokens >= 0
}
