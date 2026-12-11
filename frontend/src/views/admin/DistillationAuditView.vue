<template>
  <AppLayout>
    <div class="space-y-6">
      <div v-if="loading" class="flex items-center justify-center py-16">
        <div class="h-8 w-8 animate-spin rounded-full border-b-2 border-primary-600"></div>
      </div>

      <template v-else>
        <div class="flex flex-col gap-4 lg:flex-row lg:items-center lg:justify-between">
          <div>
            <h1 class="text-2xl font-semibold text-gray-900 dark:text-white">{{ t('admin.distillationAudit.title') }}</h1>
            <p class="mt-1 text-sm text-gray-500 dark:text-gray-400">{{ t('admin.distillationAudit.description') }}</p>
          </div>
          <div class="flex flex-wrap items-center gap-2">
            <button
              type="button"
              class="btn btn-secondary inline-flex items-center gap-2"
              :disabled="statusLoading"
              @click="loadStatus(false)"
            >
              <Icon name="refresh" size="sm" :class="statusLoading ? 'animate-spin' : ''" />
              {{ t('admin.distillationAudit.refreshStatus') }}
            </button>
            <button
              type="button"
              data-test="run-manual-scan-btn"
              class="btn btn-secondary inline-flex items-center gap-2"
              :disabled="manualScanning || Boolean(status?.scanning)"
              @click="triggerManualScan"
            >
              <Icon name="play" size="sm" :class="manualScanning || status?.scanning ? 'animate-pulse' : ''" />
              {{ manualScanning || status?.scanning ? t('admin.distillationAudit.scanning') : t('admin.distillationAudit.runScan') }}
            </button>
            <button
              type="button"
              data-test="open-distillation-settings-btn"
              class="btn btn-primary inline-flex items-center gap-2"
              @click="openSettings"
            >
              <Icon name="cog" size="sm" />
              {{ t('admin.distillationAudit.openSettings') }}
            </button>
          </div>
        </div>

        <div
          v-if="status && !status.risk_control_enabled"
          data-test="risk-control-disabled-banner"
          class="rounded-lg border border-amber-200 bg-amber-50 px-4 py-3 text-sm text-amber-800 dark:border-amber-900/60 dark:bg-amber-900/20 dark:text-amber-200"
          role="status"
        >
          {{ t('admin.distillationAudit.riskControlDisabledBanner') }}
        </div>

        <div class="grid grid-cols-1 gap-3 md:grid-cols-2 xl:grid-cols-4">
          <div
            v-for="item in overviewItems"
            :key="item.key"
            class="rounded-lg border border-gray-100 bg-white px-4 py-3 shadow-sm dark:border-dark-700 dark:bg-dark-800"
          >
            <div class="flex min-w-0 items-center gap-3">
              <div class="flex h-9 w-9 flex-shrink-0 items-center justify-center rounded-lg" :class="item.iconClass">
                <Icon :name="item.icon" size="sm" />
              </div>
              <div class="min-w-0 flex-1">
                <div class="flex min-w-0 items-center justify-between gap-2">
                  <p class="truncate text-xs font-medium text-gray-500 dark:text-gray-400">{{ item.label }}</p>
                  <span
                    v-if="item.badge"
                    class="inline-flex flex-shrink-0 items-center rounded-full px-2 py-0.5 text-xs font-medium"
                    :class="item.badgeClass"
                  >
                    {{ item.badge }}
                  </span>
                </div>
                <div class="mt-1 flex min-w-0 items-baseline gap-2">
                  <p class="truncate text-xl font-semibold leading-7 text-gray-900 dark:text-white">{{ item.value }}</p>
                  <p v-if="item.meta" class="truncate text-xs text-gray-500 dark:text-gray-400">{{ item.meta }}</p>
                </div>
              </div>
            </div>
          </div>
        </div>

        <div class="grid grid-cols-1 gap-6 xl:grid-cols-[minmax(0,460px)_minmax(0,1fr)]">
          <div class="card">
            <div class="flex flex-col gap-3 border-b border-gray-100 px-6 py-4 dark:border-dark-700 sm:flex-row sm:items-center sm:justify-between">
              <div>
                <h2 class="text-lg font-semibold text-gray-900 dark:text-white">{{ t('admin.distillationAudit.runtime.evaluatorTitle') }}</h2>
                <p class="mt-1 text-sm text-gray-500 dark:text-gray-400">{{ t('admin.distillationAudit.runtime.evaluatorHint') }}</p>
              </div>
              <span class="inline-flex w-fit items-center rounded-full px-2.5 py-1 text-xs font-medium" :class="modeBadgeClass(status?.mode ?? savedConfig.mode)">
                {{ modeLabel(status?.mode ?? savedConfig.mode) }}
              </span>
            </div>

            <div class="space-y-4 p-6">
              <div class="grid grid-cols-2 gap-3">
                <div class="rounded-lg bg-gray-50 p-3.5 dark:bg-dark-700/50">
                  <p class="text-xs text-gray-500 dark:text-gray-400">{{ t('admin.distillationAudit.runtime.lastScanAt') }}</p>
                  <p class="mt-1.5 truncate text-sm font-semibold text-gray-900 dark:text-white">
                    {{ status?.last_scan_at ? formatDateTime(status.last_scan_at) : t('admin.distillationAudit.runtime.neverScanned') }}
                  </p>
                </div>
                <div class="rounded-lg bg-gray-50 p-3.5 dark:bg-dark-700/50">
                  <p class="text-xs text-gray-500 dark:text-gray-400">{{ t('admin.distillationAudit.runtime.lastScanDuration') }}</p>
                  <p class="mt-1.5 text-sm font-semibold text-gray-900 dark:text-white">
                    {{ status?.last_scan_at ? `${status.last_scan_duration_ms} ms` : '-' }}
                  </p>
                </div>
                <div class="rounded-lg bg-gray-50 p-3.5 dark:bg-dark-700/50">
                  <p class="text-xs text-gray-500 dark:text-gray-400">{{ t('admin.distillationAudit.runtime.lastScanCandidates') }}</p>
                  <p class="mt-1.5 text-xl font-semibold text-gray-900 dark:text-white">{{ formatNumber(status?.last_scan_candidates ?? 0) }}</p>
                </div>
                <div class="rounded-lg bg-amber-50 p-3.5 dark:bg-amber-900/15">
                  <p class="text-xs text-gray-500 dark:text-gray-400">{{ t('admin.distillationAudit.runtime.lastScanHits') }}</p>
                  <p class="mt-1.5 text-xl font-semibold text-amber-700 dark:text-amber-300">{{ formatNumber(status?.last_scan_hits ?? 0) }}</p>
                </div>
              </div>

              <div class="grid grid-cols-2 gap-3 sm:grid-cols-4">
                <div class="rounded-lg border border-gray-100 p-3 dark:border-dark-700">
                  <p class="text-xs text-gray-500 dark:text-gray-400">{{ t('admin.distillationAudit.runtime.totalThrottled') }}</p>
                  <p class="mt-1 text-lg font-semibold text-amber-600 dark:text-amber-300">{{ formatNumber(status?.total_throttled ?? 0) }}</p>
                </div>
                <div class="rounded-lg border border-gray-100 p-3 dark:border-dark-700">
                  <p class="text-xs text-gray-500 dark:text-gray-400">{{ t('admin.distillationAudit.runtime.totalKeysDisabled') }}</p>
                  <p class="mt-1 text-lg font-semibold text-orange-600 dark:text-orange-300">{{ formatNumber(status?.total_keys_disabled ?? 0) }}</p>
                </div>
                <div class="rounded-lg border border-gray-100 p-3 dark:border-dark-700">
                  <p class="text-xs text-gray-500 dark:text-gray-400">{{ t('admin.distillationAudit.runtime.totalBanned') }}</p>
                  <p class="mt-1 text-lg font-semibold text-red-600 dark:text-red-300">{{ formatNumber(status?.total_banned ?? 0) }}</p>
                </div>
                <div class="rounded-lg border border-gray-100 p-3 dark:border-dark-700">
                  <p class="text-xs text-gray-500 dark:text-gray-400">{{ t('admin.distillationAudit.runtime.totalRestored') }}</p>
                  <p class="mt-1 text-lg font-semibold text-emerald-600 dark:text-emerald-300">{{ formatNumber(status?.total_restored ?? 0) }}</p>
                </div>
              </div>

              <p v-if="status?.last_scan_error" class="rounded-lg bg-red-50 px-3 py-2 text-xs text-red-700 dark:bg-red-900/20 dark:text-red-300">
                {{ status.last_scan_error }}
              </p>
            </div>
          </div>

          <div class="card" data-test="active-penalties-card">
            <div class="flex flex-col gap-2 border-b border-gray-100 px-6 py-4 dark:border-dark-700">
              <h2 class="text-lg font-semibold text-gray-900 dark:text-white">{{ t('admin.distillationAudit.runtime.penaltiesTitle') }}</h2>
              <p class="text-sm text-gray-500 dark:text-gray-400">{{ t('admin.distillationAudit.runtime.penaltiesHint') }}</p>
            </div>

            <div class="p-6">
              <div
                v-if="!status?.active_penalties || status.active_penalties.length === 0"
                class="rounded-lg border border-dashed border-gray-200 px-4 py-10 text-center text-sm text-gray-500 dark:border-dark-700 dark:text-gray-400"
              >
                {{ t('admin.distillationAudit.runtime.emptyPenalties') }}
              </div>

              <div v-else class="max-h-[280px] space-y-3 overflow-y-auto pr-1">
                <div
                  v-for="penalty in status.active_penalties"
                  :key="penalty.user_id"
                  class="flex flex-col gap-3 rounded-lg border border-gray-100 bg-gray-50/70 p-3.5 dark:border-dark-700 dark:bg-dark-900/40 sm:flex-row sm:items-center sm:justify-between"
                >
                  <div class="min-w-0 space-y-1">
                    <div class="flex flex-wrap items-center gap-2">
                      <span class="truncate text-sm font-semibold text-gray-900 dark:text-white">
                        {{ penalty.user_email || `UID ${penalty.user_id}` }}
                      </span>
                      <span class="text-xs text-gray-400">UID {{ penalty.user_id }}</span>
                      <span class="inline-flex rounded-md px-2 py-0.5 text-xs font-medium" :class="penaltyLevelBadgeClass(penalty.level)">
                        {{ penaltyLevelLabel(penalty.level) }}
                      </span>
                    </div>
                    <div class="flex flex-wrap items-center gap-x-3 gap-y-1 text-xs text-gray-500 dark:text-gray-400">
                      <span>
                        {{
                          t('admin.distillationAudit.runtime.originalLimits', {
                            rpm: penalty.original_rpm_limit > 0 ? penalty.original_rpm_limit : t('admin.distillationAudit.runtime.unlimited'),
                            conc: penalty.original_concurrency,
                          })
                        }}
                      </span>
                      <span v-if="penalty.applied_rpm_limit || penalty.applied_concurrency">
                        {{
                          t('admin.distillationAudit.runtime.appliedLimits', {
                            rpm: penalty.applied_rpm_limit ?? '-',
                            conc: penalty.applied_concurrency ?? '-',
                          })
                        }}
                      </span>
                      <span v-if="penalty.disabled_api_key_ids?.length">
                        {{ t('admin.distillationAudit.runtime.disabledKeysCount', { count: penalty.disabled_api_key_ids.length }) }}
                      </span>
                      <span v-if="penalty.level === 1 && penalty.throttle_expires_at">
                        {{ t('admin.distillationAudit.runtime.expiresAt', { time: formatDateTime(penalty.throttle_expires_at) }) }}
                      </span>
                    </div>
                  </div>
                  <button
                    type="button"
                    :data-test="`restore-penalty-user-${penalty.user_id}`"
                    class="inline-flex flex-shrink-0 items-center gap-1.5 rounded-md border border-emerald-200 bg-emerald-50 px-3 py-1.5 text-xs font-medium text-emerald-700 transition-colors hover:bg-emerald-100 disabled:cursor-not-allowed disabled:opacity-60 dark:border-emerald-900/60 dark:bg-emerald-900/20 dark:text-emerald-300 dark:hover:bg-emerald-900/30"
                    :disabled="restoringUserID === penalty.user_id"
                    @click="handleRestoreUser(penalty.user_id)"
                  >
                    <Icon name="checkCircle" size="xs" :class="restoringUserID === penalty.user_id ? 'animate-spin' : ''" />
                    {{ restoringUserID === penalty.user_id ? t('common.processing') : t('admin.distillationAudit.runtime.restoreUser') }}
                  </button>
                </div>
              </div>
            </div>
          </div>
        </div>

        <div class="card">
          <div class="flex flex-col gap-4 border-b border-gray-100 px-6 py-4 dark:border-dark-700">
            <div class="flex flex-col gap-3 lg:flex-row lg:items-center lg:justify-between">
              <div>
                <h2 class="text-lg font-semibold text-gray-900 dark:text-white">{{ t('admin.distillationAudit.records') }}</h2>
                <p class="mt-1 text-sm text-gray-500 dark:text-gray-400">{{ t('admin.distillationAudit.recordsHint') }}</p>
              </div>
              <button
                type="button"
                class="btn btn-secondary inline-flex items-center gap-2"
                :disabled="logsLoading"
                @click="loadLogs"
              >
                <Icon name="refresh" size="sm" :class="logsLoading ? 'animate-spin' : ''" />
                {{ t('admin.distillationAudit.refresh') }}
              </button>
            </div>

            <div class="flex flex-col gap-2 rounded-lg border border-gray-100 bg-gray-50 px-3 py-2 dark:border-dark-700 dark:bg-dark-900/30 sm:flex-row sm:items-center sm:justify-between">
              <div class="flex min-w-0 items-center gap-2 text-sm text-gray-700 dark:text-gray-200">
                <Icon name="filter" size="sm" class="flex-shrink-0 text-gray-400" />
                <span class="font-medium">{{ t('admin.riskControl.modelFilter') }}</span>
                <span class="truncate text-gray-500 dark:text-gray-400">{{ modelFilterSummary }}</span>
              </div>
              <div v-if="modelFilterPreviewModels.length > 0" class="flex flex-wrap gap-1.5">
                <span
                  v-for="model in modelFilterPreviewModels"
                  :key="model"
                  class="inline-flex max-w-[180px] items-center truncate rounded-md bg-white px-2 py-1 font-mono text-xs text-gray-600 shadow-sm dark:bg-dark-800 dark:text-gray-300"
                >
                  {{ model }}
                </span>
                <span
                  v-if="hiddenModelFilterModelCount > 0"
                  class="inline-flex rounded-md bg-white px-2 py-1 text-xs text-gray-500 shadow-sm dark:bg-dark-800 dark:text-gray-400"
                >
                  +{{ hiddenModelFilterModelCount }}
                </span>
              </div>
            </div>

            <div
              v-if="excludedAccountsCount > 0"
              data-test="excluded-accounts-overview"
              class="flex flex-col gap-2 rounded-lg border border-gray-100 bg-gray-50 px-3 py-2 dark:border-dark-700 dark:bg-dark-900/30 sm:flex-row sm:items-center sm:justify-between"
            >
              <div class="flex min-w-0 items-center gap-2 text-sm text-gray-700 dark:text-gray-200">
                <Icon name="shield" size="sm" class="flex-shrink-0 text-gray-400" />
                <span class="font-medium">{{ t('admin.riskControl.excludedAccounts.title') }}</span>
                <span class="truncate text-gray-500 dark:text-gray-400">{{ excludedAccountsSummary }}</span>
              </div>
              <div class="flex flex-wrap gap-1.5">
                <span
                  v-for="acc in excludedAccountPreviewItems"
                  :key="acc.id"
                  class="inline-flex max-w-[200px] items-center gap-1 truncate rounded-md bg-white px-2 py-1 text-xs text-gray-600 shadow-sm dark:bg-dark-800 dark:text-gray-300"
                >
                  <span class="font-mono text-gray-400">#{{ acc.id }}</span>
                  <span class="truncate">{{ acc.name }}</span>
                </span>
                <span
                  v-if="hiddenExcludedAccountCount > 0"
                  class="inline-flex rounded-md bg-white px-2 py-1 text-xs text-gray-500 shadow-sm dark:bg-dark-800 dark:text-gray-400"
                >
                  +{{ hiddenExcludedAccountCount }}
                </span>
              </div>
            </div>

            <div class="grid grid-cols-1 gap-3 md:grid-cols-2 xl:grid-cols-5">
              <Select v-model="filters.result" :options="resultOptions" @change="reloadLogsFromFirstPage" />
              <Select v-model="filters.group_id" :options="groupFilterOptions" @change="reloadLogsFromFirstPage" />
              <input
                v-model.trim="filters.search"
                type="search"
                class="input"
                :placeholder="t('admin.distillationAudit.filters.search')"
                @keyup.enter="reloadLogsFromFirstPage"
              />
              <input
                v-model="filters.from"
                type="datetime-local"
                class="input"
                :title="t('admin.distillationAudit.filters.from')"
                @change="reloadLogsFromFirstPage"
              />
              <input
                v-model="filters.to"
                type="datetime-local"
                class="input"
                :title="t('admin.distillationAudit.filters.to')"
                @change="reloadLogsFromFirstPage"
              />
            </div>
          </div>

          <div class="overflow-x-auto">
            <table class="min-w-full divide-y divide-gray-200 dark:divide-dark-700">
              <thead class="bg-gray-50 dark:bg-dark-800">
                <tr>
                  <th class="px-5 py-3 text-left text-xs font-medium uppercase tracking-wider text-gray-500 dark:text-gray-400">{{ t('admin.distillationAudit.table.time') }}</th>
                  <th class="px-5 py-3 text-left text-xs font-medium uppercase tracking-wider text-gray-500 dark:text-gray-400">{{ t('admin.distillationAudit.table.group') }}</th>
                  <th class="px-5 py-3 text-left text-xs font-medium uppercase tracking-wider text-gray-500 dark:text-gray-400">{{ t('admin.distillationAudit.table.user') }}</th>
                  <th class="px-5 py-3 text-left text-xs font-medium uppercase tracking-wider text-gray-500 dark:text-gray-400">{{ t('admin.distillationAudit.table.apiKey') }}</th>
                  <th class="px-5 py-3 text-left text-xs font-medium uppercase tracking-wider text-gray-500 dark:text-gray-400">{{ t('admin.distillationAudit.table.result') }}</th>
                  <th class="px-5 py-3 text-left text-xs font-medium uppercase tracking-wider text-gray-500 dark:text-gray-400">{{ t('admin.distillationAudit.table.riskScore') }}</th>
                  <th class="px-5 py-3 text-left text-xs font-medium uppercase tracking-wider text-gray-500 dark:text-gray-400">{{ t('admin.distillationAudit.table.coreMetrics') }}</th>
                  <th class="px-5 py-3 text-left text-xs font-medium uppercase tracking-wider text-gray-500 dark:text-gray-400">{{ t('admin.distillationAudit.table.strikeMeta') }}</th>
                  <th class="px-5 py-3 text-left text-xs font-medium uppercase tracking-wider text-gray-500 dark:text-gray-400">{{ t('admin.distillationAudit.table.detail') }}</th>
                </tr>
              </thead>
              <tbody class="divide-y divide-gray-100 bg-white dark:divide-dark-800 dark:bg-dark-800">
                <tr v-if="logsLoading">
                  <td colspan="9" class="px-5 py-12 text-center text-sm text-gray-500 dark:text-gray-400">{{ t('common.loading') }}</td>
                </tr>
                <tr v-else-if="logs.length === 0">
                  <td colspan="9" class="px-5 py-12 text-center text-sm text-gray-500 dark:text-gray-400">{{ t('admin.distillationAudit.emptyLogs') }}</td>
                </tr>
                <template v-else>
                  <tr v-for="row in logs" :key="row.id" class="hover:bg-gray-50 dark:hover:bg-dark-700/60">
                    <td class="whitespace-nowrap px-5 py-4 text-sm text-gray-700 dark:text-gray-300">
                      <div>{{ formatDateTime(row.created_at) }}</div>
                      <div class="text-xs text-gray-400">{{ row.window_minutes }}m</div>
                    </td>
                    <td class="whitespace-nowrap px-5 py-4 text-sm text-gray-700 dark:text-gray-300">{{ row.group_name || '-' }}</td>
                    <td class="whitespace-nowrap px-5 py-4 text-sm text-gray-700 dark:text-gray-300">
                      <div>{{ row.user_email || '-' }}</div>
                      <div v-if="row.user_id" class="text-xs text-gray-400">UID {{ row.user_id }}</div>
                    </td>
                    <td class="whitespace-nowrap px-5 py-4 text-sm text-gray-700 dark:text-gray-300">
                      <div>{{ row.api_key_name || '-' }}</div>
                      <div class="text-xs text-gray-400">{{ row.provider || '-' }} / {{ row.model || '-' }}</div>
                    </td>
                    <td class="whitespace-nowrap px-5 py-4">
                      <span class="inline-flex rounded-md px-2 py-1 text-xs font-medium" :class="actionBadgeClass(row)">
                        {{ actionLabel(row) }}
                      </span>
                    </td>
                    <td class="whitespace-nowrap px-5 py-4 text-sm text-gray-700 dark:text-gray-300">
                      <div class="font-semibold">{{ row.risk_score.toFixed(1) }} / {{ row.score_threshold.toFixed(0) }}</div>
                      <div class="text-xs text-gray-400">{{ featureLabel(row.highest_feature) }}</div>
                    </td>
                    <td class="whitespace-nowrap px-5 py-4 text-sm text-gray-700 dark:text-gray-300">
                      <div>Cache {{ formatPct(row.metrics_snapshot?.cache_hit_percent) }} · Duty {{ formatPct(row.metrics_snapshot?.duty_cycle_percent) }}</div>
                      <div class="text-xs text-gray-400">
                        {{ row.metrics_snapshot?.request_count ?? 0 }} req ({{ (row.metrics_snapshot?.avg_rpm ?? 0).toFixed(1) }} RPM) · Sync {{ formatPct(row.metrics_snapshot?.sync_ratio_percent) }}
                      </div>
                    </td>
                    <td class="whitespace-nowrap px-5 py-4 text-sm text-gray-700 dark:text-gray-300">
                      <div>{{ t('admin.riskControl.violationCount', { count: row.strike_count }) }}</div>
                      <div class="text-xs text-gray-400">
                        {{ row.email_sent ? t('admin.riskControl.emailSent') : t('admin.riskControl.emailNotSent') }}
                        <span v-if="row.auto_banned"> / {{ t('admin.riskControl.autoBanned') }}</span>
                      </div>
                      <button
                        v-if="canRestoreRow(row)"
                        type="button"
                        class="mt-2 inline-flex items-center gap-1 rounded-md border border-emerald-200 bg-emerald-50 px-2 py-1 text-xs font-medium text-emerald-700 transition-colors hover:bg-emerald-100 disabled:cursor-not-allowed disabled:opacity-60 dark:border-emerald-900/60 dark:bg-emerald-900/20 dark:text-emerald-300 dark:hover:bg-emerald-900/30"
                        :disabled="restoringUserID === row.user_id"
                        @click="row.user_id && handleRestoreUser(row.user_id)"
                      >
                        <Icon name="checkCircle" size="xs" :class="restoringUserID === row.user_id ? 'animate-spin' : ''" />
                        {{ restoringUserID === row.user_id ? t('common.processing') : t('admin.distillationAudit.runtime.restoreUser') }}
                      </button>
                    </td>
                    <td class="max-w-[260px] px-5 py-4 text-sm text-gray-700 dark:text-gray-300">
                      <button
                        type="button"
                        data-test="open-distillation-detail-btn"
                        class="group flex w-full min-w-0 items-center gap-2 rounded-lg px-2 py-1.5 text-left transition-colors hover:bg-gray-100 dark:hover:bg-dark-700"
                        :title="row.action_detail || t('admin.distillationAudit.detail.viewDetail')"
                        @click="openDetail(row)"
                      >
                        <span class="min-w-0 flex-1 truncate">{{ row.action_detail || t('admin.distillationAudit.detail.viewDetail') }}</span>
                        <Icon name="eye" size="xs" class="flex-shrink-0 text-gray-300 transition-colors group-hover:text-primary-500 dark:text-gray-500" />
                      </button>
                    </td>
                  </tr>
                </template>
              </tbody>
            </table>
          </div>

          <Pagination
            v-if="pagination.total > 0"
            :page="pagination.page"
            :total="pagination.total"
            :page-size="pagination.page_size"
            @update:page="onPageChange"
            @update:pageSize="onPageSizeChange"
          />
        </div>
      </template>

      <BaseDialog :show="settingsOpen" :title="t('admin.distillationAudit.settingsTitle')" width="extra-wide" @close="settingsOpen = false">
        <div class="space-y-6">
          <div class="flex gap-2 overflow-x-auto border-b border-gray-100 pb-3 dark:border-dark-700">
            <button
              v-for="tab in settingsTabs"
              :key="tab.id"
              type="button"
              :data-test="`settings-tab-${tab.id}`"
              class="inline-flex whitespace-nowrap rounded-lg px-3 py-2 text-sm font-medium transition-colors"
              :class="
                activeSettingsTab === tab.id
                  ? 'bg-primary-50 text-primary-700 dark:bg-primary-900/30 dark:text-primary-300'
                  : 'text-gray-500 hover:bg-gray-50 hover:text-gray-900 dark:text-gray-400 dark:hover:bg-dark-700 dark:hover:text-white'
              "
              @click="activeSettingsTab = tab.id"
            >
              {{ tab.label }}
            </button>
          </div>

          <!-- Tab 1: Basic & Window -->
          <div v-if="activeSettingsTab === 'basic'" class="space-y-5">
            <div class="grid grid-cols-1 gap-5 lg:grid-cols-2">
              <div class="flex items-center justify-between rounded-lg border border-gray-100 p-4 dark:border-dark-700">
                <div>
                  <p class="text-sm font-medium text-gray-900 dark:text-white">{{ t('admin.distillationAudit.settings.enabled') }}</p>
                  <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">{{ t('admin.distillationAudit.settings.enabledHint') }}</p>
                </div>
                <Toggle v-model="configForm.enabled" />
              </div>
              <div>
                <label class="input-label">{{ t('admin.distillationAudit.settings.mode') }}</label>
                <Select v-model="configForm.mode" :options="modeOptions" />
                <p class="mt-2 text-xs leading-5 text-gray-500 dark:text-gray-400">{{ modeDescription }}</p>
              </div>
            </div>

            <div class="grid grid-cols-1 gap-5 md:grid-cols-3">
              <div>
                <label class="input-label">{{ t('admin.distillationAudit.settings.windowMinutes') }}</label>
                <input v-model.number="configForm.window_minutes" type="number" min="5" max="240" class="input" />
                <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">{{ t('admin.distillationAudit.settings.windowMinutesHint') }}</p>
              </div>
              <div>
                <label class="input-label">{{ t('admin.distillationAudit.settings.scanIntervalMinutes') }}</label>
                <input v-model.number="configForm.scan_interval_minutes" type="number" min="1" max="60" class="input" />
                <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">{{ t('admin.distillationAudit.settings.scanIntervalMinutesHint') }}</p>
              </div>
              <div>
                <label class="input-label">{{ t('admin.distillationAudit.settings.cooldownMinutes') }}</label>
                <input v-model.number="configForm.cooldown_minutes" type="number" min="1" max="240" class="input" />
                <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">{{ t('admin.distillationAudit.settings.cooldownMinutesHint') }}</p>
              </div>
            </div>

            <div class="grid grid-cols-1 gap-5 md:grid-cols-3">
              <div>
                <label class="input-label">{{ t('admin.distillationAudit.settings.minRequests') }}</label>
                <input v-model.number="configForm.min_requests" type="number" min="5" max="100000" class="input" />
                <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">{{ t('admin.distillationAudit.settings.minRequestsHint') }}</p>
              </div>
              <div>
                <label class="input-label">{{ t('admin.distillationAudit.settings.scoreThreshold') }}</label>
                <input v-model.number="configForm.score_threshold" type="number" min="5" max="200" step="1" class="input" />
                <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">{{ t('admin.distillationAudit.settings.scoreThresholdHint') }}</p>
              </div>
              <div>
                <label class="input-label">{{ t('admin.distillationAudit.settings.minMatchedFeatures') }}</label>
                <input v-model.number="configForm.min_matched_features" type="number" min="1" max="5" class="input" />
                <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">{{ t('admin.distillationAudit.settings.minMatchedFeaturesHint') }}</p>
              </div>
            </div>

            <div class="flex items-center justify-between rounded-lg border border-gray-100 p-4 dark:border-dark-700">
              <div>
                <p class="text-sm font-medium text-gray-900 dark:text-white">{{ t('admin.distillationAudit.settings.recordNonHits') }}</p>
                <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">{{ t('admin.distillationAudit.settings.recordNonHitsHint') }}</p>
              </div>
              <Toggle v-model="configForm.record_non_hits" />
            </div>
          </div>

          <!-- Tab 2: Scope -->
          <div v-else-if="activeSettingsTab === 'scope'" class="space-y-5">
            <div class="flex flex-col gap-4 lg:flex-row lg:items-center lg:justify-between">
              <div>
                <h3 class="text-base font-semibold text-gray-900 dark:text-white">{{ t('admin.riskControl.groupScope') }}</h3>
                <p class="mt-1 text-sm text-gray-500 dark:text-gray-400">{{ t('admin.riskControl.groupScopeHint') }}</p>
              </div>
              <div class="inline-flex rounded-lg bg-gray-100 p-1 dark:bg-dark-700">
                <button
                  type="button"
                  class="rounded-md px-3 py-1.5 text-sm font-medium transition-colors"
                  :class="configForm.all_groups ? 'bg-white text-gray-900 shadow-sm dark:bg-dark-800 dark:text-white' : 'text-gray-500 dark:text-gray-400'"
                  @click="configForm.all_groups = true"
                >
                  {{ t('admin.riskControl.allGroups') }}
                </button>
                <button
                  type="button"
                  class="rounded-md px-3 py-1.5 text-sm font-medium transition-colors"
                  :class="!configForm.all_groups ? 'bg-white text-gray-900 shadow-sm dark:bg-dark-800 dark:text-white' : 'text-gray-500 dark:text-gray-400'"
                  @click="configForm.all_groups = false"
                >
                  {{ t('admin.riskControl.selectedGroups') }}
                </button>
              </div>
            </div>

            <div v-if="!configForm.all_groups" class="space-y-4">
              <div class="relative">
                <Icon name="search" size="sm" class="pointer-events-none absolute left-3 top-1/2 -translate-y-1/2 text-gray-400" />
                <input v-model.trim="groupSearch" type="search" class="input pl-9" :placeholder="t('admin.riskControl.searchGroups')" />
              </div>
              <div class="grid max-h-[360px] grid-cols-1 gap-3 overflow-y-auto pr-1 md:grid-cols-2 xl:grid-cols-3">
                <button
                  v-for="group in filteredGroups"
                  :key="group.id"
                  type="button"
                  class="flex min-h-20 items-center justify-between rounded-lg border p-4 text-left transition-colors"
                  :class="
                    isGroupSelected(group.id)
                      ? 'border-primary-300 bg-primary-50 dark:border-primary-700 dark:bg-primary-900/20'
                      : 'border-gray-100 hover:bg-gray-50 dark:border-dark-700 dark:hover:bg-dark-700/60'
                  "
                  @click="toggleGroup(group.id)"
                >
                  <span class="min-w-0">
                    <span class="block truncate text-sm font-semibold text-gray-900 dark:text-white">{{ group.name }}</span>
                    <span class="mt-1 inline-flex rounded-md bg-gray-100 px-2 py-0.5 text-xs text-gray-500 dark:bg-dark-700 dark:text-gray-400">{{ group.platform }}</span>
                  </span>
                  <span
                    class="flex h-5 w-5 flex-shrink-0 items-center justify-center rounded-full border"
                    :class="isGroupSelected(group.id) ? 'border-primary-500 bg-primary-500 text-white' : 'border-gray-300 text-transparent dark:border-dark-500'"
                  >
                    <Icon name="check" size="xs" :stroke-width="2" />
                  </span>
                </button>
                <p v-if="filteredGroups.length === 0" class="text-sm text-gray-500 dark:text-gray-400">{{ t('admin.riskControl.noGroups') }}</p>
              </div>
            </div>

            <div class="space-y-4 rounded-lg border border-gray-100 p-4 dark:border-dark-700">
              <div class="flex flex-col gap-2 lg:flex-row lg:items-center lg:justify-between">
                <div>
                  <h3 class="text-base font-semibold text-gray-900 dark:text-white">{{ t('admin.riskControl.modelFilter') }}</h3>
                  <p class="mt-1 text-sm text-gray-500 dark:text-gray-400">{{ t('admin.riskControl.modelFilterHint') }}</p>
                </div>
                <span class="inline-flex w-fit rounded-md bg-gray-100 px-2.5 py-1 text-xs font-medium text-gray-600 dark:bg-dark-700 dark:text-gray-300">
                  {{ modelFilterSummary }}
                </span>
              </div>

              <div class="grid grid-cols-1 gap-2 md:grid-cols-3">
                <button
                  v-for="option in modelFilterOptions"
                  :key="option.value"
                  type="button"
                  class="rounded-lg border p-3 text-left transition-colors"
                  :class="
                    configForm.model_filter_type === option.value
                      ? 'border-primary-300 bg-primary-50 dark:border-primary-700 dark:bg-primary-900/20'
                      : 'border-gray-100 hover:bg-gray-50 dark:border-dark-700 dark:hover:bg-dark-700/50'
                  "
                  @click="configForm.model_filter_type = option.value"
                >
                  <p class="text-sm font-semibold text-gray-900 dark:text-white">{{ option.label }}</p>
                  <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">{{ option.desc }}</p>
                </button>
              </div>

              <div v-if="configForm.model_filter_type !== 'all'" class="space-y-2">
                <label class="input-label">{{ t('admin.riskControl.modelFilterModels') }}</label>
                <ModelWhitelistSelector v-model="configForm.model_filter_models" />
              </div>
            </div>

            <RiskControlExcludedAccountsSelector
              v-model="configForm.excluded_accounts"
              :all-groups="configForm.all_groups"
              :group-ids="configForm.group_ids"
              :search-fn="searchDistillationAccounts"
            />
          </div>

          <!-- Tab 3: Signals & Weights -->
          <div v-else-if="activeSettingsTab === 'features'" class="space-y-4">
            <p class="rounded-lg bg-sky-50 px-4 py-3 text-xs leading-5 text-sky-800 dark:bg-sky-900/20 dark:text-sky-200">
              {{ t('admin.distillationAudit.settings.featureHint') }}
            </p>

            <!-- Feature A: Low Cache Hit -->
            <div class="space-y-3 rounded-lg border border-gray-100 p-4 dark:border-dark-700">
              <div class="flex items-start justify-between gap-3">
                <div>
                  <h4 class="text-sm font-semibold text-gray-900 dark:text-white">{{ t('admin.distillationAudit.settings.lowCacheTitle') }}</h4>
                  <p class="mt-0.5 text-xs text-gray-500 dark:text-gray-400">{{ t('admin.distillationAudit.settings.lowCacheDesc') }}</p>
                </div>
                <Toggle v-model="configForm.features.low_cache_hit_enabled" />
              </div>
              <div class="grid grid-cols-1 gap-4 md:grid-cols-3">
                <div>
                  <label class="input-label">{{ t('admin.distillationAudit.settings.weight') }}</label>
                  <input v-model.number="configForm.features.low_cache_hit_weight" type="number" min="0" max="100" class="input" />
                </div>
                <div>
                  <label class="input-label">{{ t('admin.distillationAudit.settings.maxCacheHitPercent') }}</label>
                  <input v-model.number="configForm.features.max_cache_hit_percent" type="number" min="0" max="100" step="0.5" class="input" />
                </div>
                <div>
                  <label class="input-label">{{ t('admin.distillationAudit.settings.minTokensForCacheEval') }}</label>
                  <input v-model.number="configForm.features.min_tokens_for_cache_eval" type="number" min="0" class="input" />
                </div>
              </div>
            </div>

            <!-- Feature B: High Duty Cycle -->
            <div class="space-y-3 rounded-lg border border-gray-100 p-4 dark:border-dark-700">
              <div class="flex items-start justify-between gap-3">
                <div>
                  <h4 class="text-sm font-semibold text-gray-900 dark:text-white">{{ t('admin.distillationAudit.settings.highDutyTitle') }}</h4>
                  <p class="mt-0.5 text-xs text-gray-500 dark:text-gray-400">{{ t('admin.distillationAudit.settings.highDutyDesc') }}</p>
                </div>
                <Toggle v-model="configForm.features.high_duty_cycle_enabled" />
              </div>
              <div class="grid grid-cols-1 gap-4 md:grid-cols-2">
                <div>
                  <label class="input-label">{{ t('admin.distillationAudit.settings.weight') }}</label>
                  <input v-model.number="configForm.features.high_duty_cycle_weight" type="number" min="0" max="100" class="input" />
                </div>
                <div>
                  <label class="input-label">{{ t('admin.distillationAudit.settings.minDutyCyclePercent') }}</label>
                  <input v-model.number="configForm.features.min_duty_cycle_percent" type="number" min="1" max="100" class="input" />
                </div>
              </div>
            </div>

            <!-- Feature C: High Sync Ratio -->
            <div class="space-y-3 rounded-lg border border-gray-100 p-4 dark:border-dark-700">
              <div class="flex items-start justify-between gap-3">
                <div>
                  <h4 class="text-sm font-semibold text-gray-900 dark:text-white">{{ t('admin.distillationAudit.settings.highSyncTitle') }}</h4>
                  <p class="mt-0.5 text-xs text-gray-500 dark:text-gray-400">{{ t('admin.distillationAudit.settings.highSyncDesc') }}</p>
                </div>
                <Toggle v-model="configForm.features.high_sync_ratio_enabled" />
              </div>
              <div class="grid grid-cols-1 gap-4 md:grid-cols-2">
                <div>
                  <label class="input-label">{{ t('admin.distillationAudit.settings.weight') }}</label>
                  <input v-model.number="configForm.features.high_sync_ratio_weight" type="number" min="0" max="100" class="input" />
                </div>
                <div>
                  <label class="input-label">{{ t('admin.distillationAudit.settings.minSyncRatioPercent') }}</label>
                  <input v-model.number="configForm.features.min_sync_ratio_percent" type="number" min="1" max="100" class="input" />
                </div>
              </div>
            </div>

            <!-- Feature D: Script UA & No Session -->
            <div class="space-y-3 rounded-lg border border-gray-100 p-4 dark:border-dark-700">
              <div class="flex items-start justify-between gap-3">
                <div>
                  <h4 class="text-sm font-semibold text-gray-900 dark:text-white">{{ t('admin.distillationAudit.settings.scriptUATitle') }}</h4>
                  <p class="mt-0.5 text-xs text-gray-500 dark:text-gray-400">{{ t('admin.distillationAudit.settings.scriptUADesc') }}</p>
                </div>
                <Toggle v-model="configForm.features.script_ua_no_session_enabled" />
              </div>
              <div class="grid grid-cols-1 gap-4 md:grid-cols-3">
                <div>
                  <label class="input-label">{{ t('admin.distillationAudit.settings.weight') }}</label>
                  <input v-model.number="configForm.features.script_ua_no_session_weight" type="number" min="0" max="100" class="input" />
                </div>
                <div>
                  <label class="input-label">{{ t('admin.distillationAudit.settings.minScriptUARatioPercent') }}</label>
                  <input v-model.number="configForm.features.min_script_ua_ratio_percent" type="number" min="1" max="100" class="input" />
                </div>
                <div>
                  <label class="input-label">{{ t('admin.distillationAudit.settings.minNoSessionRatioPercent') }}</label>
                  <input v-model.number="configForm.features.min_no_session_ratio_percent" type="number" min="1" max="100" class="input" />
                </div>
              </div>
              <div>
                <label class="input-label">{{ t('admin.distillationAudit.settings.scriptUAKeywords') }}</label>
                <textarea v-model="configForm.script_ua_keywords_text" rows="2" class="input font-mono text-xs" />
              </div>
            </div>

            <!-- Feature E: Batch Output Profile -->
            <div class="space-y-3 rounded-lg border border-gray-100 p-4 dark:border-dark-700">
              <div class="flex items-start justify-between gap-3">
                <div>
                  <h4 class="text-sm font-semibold text-gray-900 dark:text-white">{{ t('admin.distillationAudit.settings.batchOutputTitle') }}</h4>
                  <p class="mt-0.5 text-xs text-gray-500 dark:text-gray-400">{{ t('admin.distillationAudit.settings.batchOutputDesc') }}</p>
                </div>
                <Toggle v-model="configForm.features.batch_output_enabled" />
              </div>
              <div class="grid grid-cols-1 gap-4 md:grid-cols-3">
                <div>
                  <label class="input-label">{{ t('admin.distillationAudit.settings.weight') }}</label>
                  <input v-model.number="configForm.features.batch_output_weight" type="number" min="0" max="100" class="input" />
                </div>
                <div>
                  <label class="input-label">{{ t('admin.distillationAudit.settings.minAvgOutputTokens') }}</label>
                  <input v-model.number="configForm.features.min_avg_output_tokens" type="number" min="0" class="input" />
                </div>
                <div>
                  <label class="input-label">{{ t('admin.distillationAudit.settings.highRPMThreshold') }}</label>
                  <input v-model.number="configForm.features.high_rpm_threshold" type="number" min="0" step="0.5" class="input" />
                </div>
              </div>
            </div>
          </div>

          <!-- Tab 4: Graduated Enforcement -->
          <div v-else-if="activeSettingsTab === 'enforcement'" class="space-y-4">
            <div class="max-w-sm">
              <label class="input-label">{{ t('admin.distillationAudit.settings.strikeWindowHours') }}</label>
              <input v-model.number="configForm.strike_window_hours" type="number" min="1" max="720" class="input" />
              <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">{{ t('admin.distillationAudit.settings.strikeWindowHoursHint') }}</p>
            </div>

            <!-- Tier 1 -->
            <div class="space-y-3 rounded-lg border border-amber-100 bg-amber-50/40 p-4 dark:border-amber-900/40 dark:bg-amber-900/10">
              <div class="flex items-start justify-between gap-3">
                <div>
                  <h4 class="text-sm font-semibold text-gray-900 dark:text-white">{{ t('admin.distillationAudit.settings.tier1Title') }}</h4>
                  <p class="mt-0.5 text-xs text-gray-500 dark:text-gray-400">{{ t('admin.distillationAudit.settings.tier1Desc') }}</p>
                </div>
                <Toggle v-model="configForm.auto_throttle_enabled" />
              </div>
              <div class="grid grid-cols-1 gap-4 md:grid-cols-3">
                <div>
                  <label class="input-label">{{ t('admin.distillationAudit.settings.throttleRPM') }}</label>
                  <input v-model.number="configForm.throttle_rpm" type="number" min="1" max="5000" class="input" />
                </div>
                <div>
                  <label class="input-label">{{ t('admin.distillationAudit.settings.throttleConcurrency') }}</label>
                  <input v-model.number="configForm.throttle_concurrency" type="number" min="1" max="200" class="input" />
                </div>
                <div>
                  <label class="input-label">{{ t('admin.distillationAudit.settings.throttleDurationMinutes') }}</label>
                  <input v-model.number="configForm.throttle_duration_minutes" type="number" min="5" max="10080" class="input" />
                </div>
              </div>
            </div>

            <!-- Tier 2 -->
            <div class="space-y-3 rounded-lg border border-orange-100 bg-orange-50/40 p-4 dark:border-orange-900/40 dark:bg-orange-900/10">
              <div class="flex items-start justify-between gap-3">
                <div>
                  <h4 class="text-sm font-semibold text-gray-900 dark:text-white">{{ t('admin.distillationAudit.settings.tier2Title') }}</h4>
                  <p class="mt-0.5 text-xs text-gray-500 dark:text-gray-400">{{ t('admin.distillationAudit.settings.tier2Desc') }}</p>
                </div>
                <Toggle v-model="configForm.disable_key_enabled" />
              </div>
              <div class="max-w-xs">
                <label class="input-label">{{ t('admin.distillationAudit.settings.disableKeyStrikeThreshold') }}</label>
                <input v-model.number="configForm.disable_key_strike_threshold" type="number" min="1" max="100" class="input" />
              </div>
            </div>

            <!-- Tier 3 -->
            <div class="space-y-3 rounded-lg border border-red-100 bg-red-50/40 p-4 dark:border-red-900/40 dark:bg-red-900/10">
              <div class="flex items-start justify-between gap-3">
                <div>
                  <h4 class="text-sm font-semibold text-gray-900 dark:text-white">{{ t('admin.distillationAudit.settings.tier3Title') }}</h4>
                  <p class="mt-0.5 text-xs text-gray-500 dark:text-gray-400">{{ t('admin.distillationAudit.settings.tier3Desc') }}</p>
                </div>
                <Toggle v-model="configForm.auto_ban_enabled" />
              </div>
              <div class="max-w-xs">
                <label class="input-label">{{ t('admin.distillationAudit.settings.banStrikeThreshold') }}</label>
                <input v-model.number="configForm.ban_strike_threshold" type="number" min="1" max="100" class="input" />
              </div>
            </div>

            <div class="flex items-center justify-between rounded-lg border border-gray-100 p-4 dark:border-dark-700">
              <div>
                <p class="text-sm font-medium text-gray-900 dark:text-white">{{ t('admin.distillationAudit.settings.emailOnHit') }}</p>
                <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">{{ t('admin.distillationAudit.settings.emailOnHitHint') }}</p>
              </div>
              <Toggle v-model="configForm.email_on_hit" />
            </div>
          </div>

          <!-- Tab 5: Retention -->
          <div v-else-if="activeSettingsTab === 'retention'" class="grid grid-cols-1 gap-5 md:grid-cols-2">
            <div>
              <label class="input-label">{{ t('admin.distillationAudit.settings.hitRetentionDays') }}</label>
              <input v-model.number="configForm.hit_retention_days" type="number" min="1" max="3650" class="input" />
            </div>
            <div>
              <label class="input-label">{{ t('admin.distillationAudit.settings.nonHitRetentionDays') }}</label>
              <input v-model.number="configForm.non_hit_retention_days" type="number" min="1" max="30" class="input" />
            </div>
          </div>
        </div>

        <template #footer>
          <div class="flex justify-end gap-2">
            <button type="button" class="btn btn-secondary" @click="settingsOpen = false">{{ t('common.cancel') }}</button>
            <button
              type="button"
              data-test="save-distillation-config-btn"
              class="btn btn-primary"
              :disabled="saving"
              @click="saveConfig"
            >
              {{ saving ? t('common.saving') : t('admin.distillationAudit.saveConfig') }}
            </button>
          </div>
        </template>
      </BaseDialog>

      <!-- Detail Snapshot Dialog -->
      <BaseDialog
        :show="Boolean(detailRow)"
        :title="t('admin.distillationAudit.detail.title')"
        width="wide"
        @close="detailRow = null"
      >
        <div v-if="detailRow" class="space-y-5">
          <div class="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-4">
            <div class="rounded-lg border border-gray-100 bg-gray-50 p-3.5 dark:border-dark-700 dark:bg-dark-800/70">
              <p class="text-xs font-medium text-gray-500 dark:text-gray-400">{{ t('admin.distillationAudit.detail.windowRange') }}</p>
              <p class="mt-1 truncate text-sm font-semibold text-gray-900 dark:text-white">
                {{ formatDateTime(detailRow.window_end) }} ({{ detailRow.window_minutes }}m)
              </p>
            </div>
            <div class="rounded-lg border border-gray-100 bg-gray-50 p-3.5 dark:border-dark-700 dark:bg-dark-800/70">
              <p class="text-xs font-medium text-gray-500 dark:text-gray-400">{{ t('admin.distillationAudit.table.user') }}</p>
              <p class="mt-1 truncate text-sm font-semibold text-gray-900 dark:text-white">{{ detailRow.user_email || '-' }}</p>
            </div>
            <div class="rounded-lg border border-gray-100 bg-gray-50 p-3.5 dark:border-dark-700 dark:bg-dark-800/70">
              <p class="text-xs font-medium text-gray-500 dark:text-gray-400">{{ t('admin.distillationAudit.table.result') }}</p>
              <span class="mt-1 inline-flex rounded-md px-2 py-0.5 text-xs font-medium" :class="actionBadgeClass(detailRow)">
                {{ actionLabel(detailRow) }}
              </span>
            </div>
            <div class="rounded-lg border border-gray-100 bg-gray-50 p-3.5 dark:border-dark-700 dark:bg-dark-800/70">
              <p class="text-xs font-medium text-gray-500 dark:text-gray-400">{{ t('admin.distillationAudit.table.riskScore') }}</p>
              <p class="mt-1 text-sm font-semibold text-gray-900 dark:text-white">
                {{
                  t('admin.distillationAudit.detail.scoreSummary', {
                    score: detailRow.risk_score.toFixed(1),
                    threshold: detailRow.score_threshold.toFixed(0),
                  })
                }}
              </p>
            </div>
          </div>

          <div v-if="detailRow.action_detail" class="rounded-lg border border-gray-100 bg-gray-50 px-4 py-3 text-sm text-gray-700 dark:border-dark-700 dark:bg-dark-900/40 dark:text-gray-200">
            <span class="font-medium">{{ t('admin.distillationAudit.detail.actionDetail') }}：</span>{{ detailRow.action_detail }}
          </div>

          <div class="space-y-3">
            <h3 class="text-sm font-semibold text-gray-900 dark:text-white">{{ t('admin.distillationAudit.detail.metricsTitle') }}</h3>
            <div class="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-4">
              <div class="rounded-lg border border-gray-100 p-3 dark:border-dark-700">
                <p class="text-xs text-gray-500 dark:text-gray-400">{{ t('admin.distillationAudit.detail.requestCount') }}</p>
                <p class="mt-1 text-sm font-semibold text-gray-900 dark:text-white">
                  {{ detailRow.metrics_snapshot.request_count }} / {{ detailRow.metrics_snapshot.avg_rpm.toFixed(2) }} RPM
                </p>
              </div>
              <div class="rounded-lg border border-gray-100 p-3 dark:border-dark-700">
                <p class="text-xs text-gray-500 dark:text-gray-400">{{ t('admin.distillationAudit.detail.dutyCycle') }}</p>
                <p class="mt-1 text-sm font-semibold text-gray-900 dark:text-white">
                  {{ detailRow.metrics_snapshot.active_minutes }}m / {{ formatPct(detailRow.metrics_snapshot.duty_cycle_percent) }}
                </p>
              </div>
              <div class="rounded-lg border border-gray-100 p-3 dark:border-dark-700">
                <p class="text-xs text-gray-500 dark:text-gray-400">{{ t('admin.distillationAudit.detail.cacheHit') }}</p>
                <p class="mt-1 text-sm font-semibold text-gray-900 dark:text-white">
                  {{ formatPct(detailRow.metrics_snapshot.cache_hit_percent) }}
                </p>
              </div>
              <div class="rounded-lg border border-gray-100 p-3 dark:border-dark-700">
                <p class="text-xs text-gray-500 dark:text-gray-400">{{ t('admin.distillationAudit.detail.tokenBreakdown') }}</p>
                <p class="mt-1 truncate text-xs font-semibold text-gray-900 dark:text-white">
                  {{ formatNumber(detailRow.metrics_snapshot.input_tokens) }} / {{ formatNumber(detailRow.metrics_snapshot.cache_read_tokens) }} / {{ formatNumber(detailRow.metrics_snapshot.output_tokens) }}
                </p>
              </div>
              <div class="rounded-lg border border-gray-100 p-3 dark:border-dark-700">
                <p class="text-xs text-gray-500 dark:text-gray-400">{{ t('admin.distillationAudit.detail.syncRatio') }}</p>
                <p class="mt-1 text-sm font-semibold text-gray-900 dark:text-white">
                  {{ formatPct(detailRow.metrics_snapshot.sync_ratio_percent) }} ({{ detailRow.metrics_snapshot.sync_requests }})
                </p>
              </div>
              <div class="rounded-lg border border-gray-100 p-3 dark:border-dark-700">
                <p class="text-xs text-gray-500 dark:text-gray-400">{{ t('admin.distillationAudit.detail.scriptAndSession') }}</p>
                <p class="mt-1 text-sm font-semibold text-gray-900 dark:text-white">
                  {{ formatPct(detailRow.metrics_snapshot.script_ua_percent) }} / {{ formatPct(detailRow.metrics_snapshot.no_session_percent) }}
                </p>
              </div>
              <div class="rounded-lg border border-gray-100 p-3 dark:border-dark-700">
                <p class="text-xs text-gray-500 dark:text-gray-400">{{ t('admin.distillationAudit.detail.avgOutputAndDuration') }}</p>
                <p class="mt-1 text-sm font-semibold text-gray-900 dark:text-white">
                  {{ Math.round(detailRow.metrics_snapshot.avg_output_tokens) }} tok / {{ Math.round(detailRow.metrics_snapshot.avg_duration_ms) }} ms
                </p>
              </div>
              <div class="rounded-lg border border-gray-100 p-3 dark:border-dark-700">
                <p class="text-xs text-gray-500 dark:text-gray-400">{{ t('admin.distillationAudit.detail.distinctEntities') }}</p>
                <p class="mt-1 text-sm font-semibold text-gray-900 dark:text-white">
                  {{ detailRow.metrics_snapshot.distinct_api_keys }} / {{ detailRow.metrics_snapshot.distinct_models }} / ${{ detailRow.metrics_snapshot.total_cost.toFixed(4) }}
                </p>
              </div>
            </div>
            <div v-if="detailRow.user_agent" class="rounded-lg bg-gray-50 px-3 py-2 font-mono text-xs text-gray-600 dark:bg-dark-900/40 dark:text-gray-300">
              {{ t('admin.distillationAudit.detail.userAgent') }}: {{ detailRow.user_agent }}
            </div>
          </div>

          <div class="space-y-2">
            <h3 class="text-sm font-semibold text-gray-900 dark:text-white">{{ t('admin.distillationAudit.detail.featuresTitle') }}</h3>
            <div class="grid grid-cols-1 gap-2 sm:grid-cols-2">
              <div
                v-for="feat in allFeatureKeys"
                :key="feat"
                class="flex items-center justify-between rounded-lg border px-3 py-2 text-sm"
                :class="
                  detailMatchedSet.has(feat)
                    ? 'border-red-200 bg-red-50/70 text-red-800 dark:border-red-900/60 dark:bg-red-900/20 dark:text-red-200'
                    : 'border-gray-100 bg-white text-gray-600 dark:border-dark-700 dark:bg-dark-800 dark:text-gray-400'
                "
              >
                <span class="font-medium">{{ featureLabel(feat) }}</span>
                <span class="text-xs font-semibold">
                  {{
                    detailMatchedSet.has(feat)
                      ? t('admin.distillationAudit.detail.hitTag', { score: detailRow.feature_scores?.[feat] ?? 0 })
                      : t('admin.distillationAudit.detail.missTag')
                  }}
                </span>
              </div>
            </div>
          </div>
        </div>

        <template #footer>
          <div class="flex justify-end">
            <button type="button" class="btn btn-secondary" @click="detailRow = null">{{ t('common.close') }}</button>
          </div>
        </template>
      </BaseDialog>
    </div>
  </AppLayout>
</template>

<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import AppLayout from '@/components/layout/AppLayout.vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Icon from '@/components/icons/Icon.vue'
import Select from '@/components/common/Select.vue'
import Toggle from '@/components/common/Toggle.vue'
import Pagination from '@/components/common/Pagination.vue'
import ModelWhitelistSelector from '@/components/account/ModelWhitelistSelector.vue'
import RiskControlExcludedAccountsSelector from '@/components/admin/RiskControlExcludedAccountsSelector.vue'
import { adminAPI } from '@/api/admin'
import type {
  DistillationAuditConfig,
  DistillationAuditLog,
  DistillationAuditMode,
  DistillationAuditRuntimeStatus,
  DistillationFeatureThresholds,
} from '@/api/admin/distillationAudit'
import type {
  ContentModerationExcludedAccount,
  ContentModerationModelFilterType,
  SearchContentModerationAccountsParams,
} from '@/api/admin/riskControl'
import type { AdminGroup, SelectOption } from '@/types'
import { useAppStore } from '@/stores/app'
import { extractApiErrorMessage } from '@/utils/apiError'
import { formatDateTime as formatDateTimeValue } from '@/utils/format'

type SettingsTab = 'basic' | 'scope' | 'features' | 'enforcement' | 'retention'
type OverviewIcon = 'shield' | 'chart' | 'bolt' | 'users'
type OverviewItem = {
  key: string
  label: string
  value: string
  meta: string
  icon: OverviewIcon
  iconClass: string
  badge?: string
  badgeClass?: string
}

const allFeatureKeys = [
  'low_cache_hit',
  'high_duty_cycle',
  'high_sync_ratio',
  'script_ua_no_session',
  'batch_output_profile',
] as const

const defaultScriptUAKeywords = [
  'python-httpx',
  'python-requests',
  'openai-python',
  'anthropic-python',
  'go-http-client',
  'axios',
  'node-fetch',
  'undici',
  'curl/',
  'okhttp',
  'aiohttp',
]

function createDefaultFeatures(): DistillationFeatureThresholds {
  return {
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
    script_ua_keywords: [...defaultScriptUAKeywords],
    batch_output_enabled: true,
    batch_output_weight: 10,
    min_avg_output_tokens: 800,
    high_rpm_threshold: 15,
  }
}

function createDefaultConfig(): DistillationAuditConfig {
  return {
    enabled: false,
    mode: 'observe',
    window_minutes: 30,
    scan_interval_minutes: 5,
    cooldown_minutes: 15,
    min_requests: 60,
    score_threshold: 60,
    min_matched_features: 2,
    record_non_hits: false,
    all_groups: true,
    group_ids: [],
    excluded_account_ids: [],
    excluded_accounts: [],
    model_filter: { type: 'all', models: [] },
    features: createDefaultFeatures(),
    strike_window_hours: 24,
    auto_throttle_enabled: true,
    throttle_rpm: 10,
    throttle_concurrency: 1,
    throttle_duration_minutes: 60,
    disable_key_enabled: true,
    disable_key_strike_threshold: 2,
    auto_ban_enabled: true,
    ban_strike_threshold: 3,
    email_on_hit: false,
    hit_retention_days: 90,
    non_hit_retention_days: 3,
  }
}

const { t } = useI18n()
const appStore = useAppStore()

const loading = ref(true)
const saving = ref(false)
const statusLoading = ref(false)
const manualScanning = ref(false)
const logsLoading = ref(false)
const restoringUserID = ref<number | null>(null)
const settingsOpen = ref(false)
const activeSettingsTab = ref<SettingsTab>('basic')
const groupSearch = ref('')

const status = ref<DistillationAuditRuntimeStatus | null>(null)
const savedConfig = ref<DistillationAuditConfig>(createDefaultConfig())
const groups = ref<AdminGroup[]>([])
const logs = ref<DistillationAuditLog[]>([])
const detailRow = ref<DistillationAuditLog | null>(null)

const pagination = reactive({
  page: 1,
  page_size: 20,
  total: 0,
})

const filters = reactive({
  result: '',
  group_id: '',
  search: '',
  from: '',
  to: '',
})

const configForm = reactive({
  enabled: false,
  mode: 'observe' as DistillationAuditMode,
  window_minutes: 30,
  scan_interval_minutes: 5,
  cooldown_minutes: 15,
  min_requests: 60,
  score_threshold: 60,
  min_matched_features: 2,
  record_non_hits: false,
  all_groups: true,
  group_ids: [] as number[],
  excluded_accounts: [] as ContentModerationExcludedAccount[],
  model_filter_type: 'all' as ContentModerationModelFilterType,
  model_filter_models: [] as string[],
  features: createDefaultFeatures(),
  script_ua_keywords_text: defaultScriptUAKeywords.join(', '),
  strike_window_hours: 24,
  auto_throttle_enabled: true,
  throttle_rpm: 10,
  throttle_concurrency: 1,
  throttle_duration_minutes: 60,
  disable_key_enabled: true,
  disable_key_strike_threshold: 2,
  auto_ban_enabled: true,
  ban_strike_threshold: 3,
  email_on_hit: false,
  hit_retention_days: 90,
  non_hit_retention_days: 3,
})

const searchDistillationAccounts = (params: SearchContentModerationAccountsParams) =>
  adminAPI.distillationAudit.searchAccounts(params)

const settingsTabs = computed(() => [
  { id: 'basic' as const, label: t('admin.distillationAudit.tabs.basic') },
  { id: 'scope' as const, label: t('admin.distillationAudit.tabs.scope') },
  { id: 'features' as const, label: t('admin.distillationAudit.tabs.features') },
  { id: 'enforcement' as const, label: t('admin.distillationAudit.tabs.enforcement') },
  { id: 'retention' as const, label: t('admin.distillationAudit.tabs.retention') },
])

const modeOptions = computed<SelectOption[]>(() => [
  { value: 'observe', label: t('admin.distillationAudit.settings.modeObserve') },
  { value: 'enforce', label: t('admin.distillationAudit.settings.modeEnforce') },
  { value: 'off', label: t('admin.distillationAudit.settings.modeOff') },
])

const modeDescription = computed(() => {
  switch (configForm.mode) {
    case 'enforce':
      return t('admin.distillationAudit.settings.modeEnforceDesc')
    case 'off':
      return t('admin.distillationAudit.settings.modeOffDesc')
    default:
      return t('admin.distillationAudit.settings.modeObserveDesc')
  }
})

const resultOptions = computed<SelectOption[]>(() => [
  { value: '', label: t('admin.distillationAudit.filters.allResults') },
  { value: 'hit', label: t('admin.distillationAudit.filters.hit') },
  { value: 'throttled', label: t('admin.distillationAudit.filters.throttled') },
  { value: 'key_disabled', label: t('admin.distillationAudit.filters.keyDisabled') },
  { value: 'banned', label: t('admin.distillationAudit.filters.banned') },
  { value: 'observe', label: t('admin.distillationAudit.filters.observe') },
  { value: 'pass', label: t('admin.distillationAudit.filters.pass') },
])

const groupFilterOptions = computed<SelectOption[]>(() => [
  { value: '', label: t('admin.distillationAudit.filters.allGroups') },
  ...groups.value.map((g) => ({ value: String(g.id), label: g.name })),
])

const filteredGroups = computed(() => {
  const q = groupSearch.value.trim().toLowerCase()
  if (!q) return groups.value
  return groups.value.filter(
    (g) => g.name.toLowerCase().includes(q) || g.platform.toLowerCase().includes(q)
  )
})

const modelFilterOptions = computed(() => [
  {
    value: 'all' as const,
    label: t('admin.riskControl.modelFilterAll'),
    desc: t('admin.riskControl.modelFilterAllDesc'),
  },
  {
    value: 'include' as const,
    label: t('admin.riskControl.modelFilterInclude'),
    desc: t('admin.riskControl.modelFilterIncludeDesc'),
  },
  {
    value: 'exclude' as const,
    label: t('admin.riskControl.modelFilterExclude'),
    desc: t('admin.riskControl.modelFilterExcludeDesc'),
  },
])

const activeModelFilter = computed(() => savedConfig.value.model_filter ?? { type: 'all', models: [] })

const modelFilterSummary = computed(() => {
  const f = settingsOpen.value
    ? { type: configForm.model_filter_type, models: configForm.model_filter_models }
    : activeModelFilter.value
  if (f.type === 'include') {
    return `${t('admin.riskControl.modelFilterInclude')} (${f.models.length})`
  }
  if (f.type === 'exclude') {
    return `${t('admin.riskControl.modelFilterExclude')} (${f.models.length})`
  }
  return t('admin.riskControl.modelFilterAll')
})

const modelFilterPreviewModels = computed(() =>
  activeModelFilter.value.type === 'all' ? [] : activeModelFilter.value.models.slice(0, 5)
)
const hiddenModelFilterModelCount = computed(() =>
  activeModelFilter.value.type === 'all' ? 0 : Math.max(0, activeModelFilter.value.models.length - 5)
)

const excludedAccountsCount = computed(() => savedConfig.value.excluded_accounts?.length ?? 0)
const excludedAccountsSummary = computed(() =>
  excludedAccountsCount.value > 0
    ? t('admin.riskControl.excludedAccounts.summaryCount', { count: excludedAccountsCount.value })
    : t('admin.riskControl.excludedAccounts.summaryNone')
)
const excludedAccountPreviewItems = computed(() => (savedConfig.value.excluded_accounts ?? []).slice(0, 4))
const hiddenExcludedAccountCount = computed(() => Math.max(0, excludedAccountsCount.value - 4))

const overviewItems = computed<OverviewItem[]>(() => {
  const cfg = savedConfig.value
  const st = status.value
  const isEnabled = Boolean(st?.enabled ?? cfg.enabled)
  const effectiveMode = st?.mode ?? cfg.mode
  const activePenaltyTotal =
    (st?.active_throttled_count ?? 0) + (st?.active_key_disabled_count ?? 0) + (st?.active_banned_count ?? 0)

  return [
    {
      key: 'status',
      label: t('admin.distillationAudit.overview.auditStatus'),
      value: isEnabled
        ? t('admin.distillationAudit.overview.enabled')
        : t('admin.distillationAudit.overview.disabled'),
      meta: t('admin.distillationAudit.overview.windowMeta', {
        window: st?.window_minutes ?? cfg.window_minutes,
        interval: st?.scan_interval_minutes ?? cfg.scan_interval_minutes,
      }),
      icon: 'shield',
      iconClass: isEnabled
        ? 'bg-emerald-50 text-emerald-600 dark:bg-emerald-900/30 dark:text-emerald-300'
        : 'bg-gray-100 text-gray-500 dark:bg-dark-700 dark:text-gray-400',
      badge: modeLabel(effectiveMode),
      badgeClass: modeBadgeClass(effectiveMode),
    },
    {
      key: 'scans',
      label: t('admin.distillationAudit.overview.scanStats'),
      value: `${formatNumber(st?.total_scans ?? 0)} / ${formatNumber(st?.total_hits ?? 0)}`,
      meta: t('admin.distillationAudit.overview.scanStatsMeta', {
        users: formatNumber(st?.total_evaluated_users ?? 0),
        errors: formatNumber(st?.scan_errors ?? 0),
      }),
      icon: 'chart',
      iconClass: 'bg-sky-50 text-sky-600 dark:bg-sky-900/30 dark:text-sky-300',
    },
    {
      key: 'penalties',
      label: t('admin.distillationAudit.overview.activePenalties'),
      value: formatNumber(activePenaltyTotal),
      meta: t('admin.distillationAudit.overview.activePenaltiesMeta', {
        throttled: st?.active_throttled_count ?? 0,
        keys: st?.active_key_disabled_count ?? 0,
        banned: st?.active_banned_count ?? 0,
      }),
      icon: 'bolt',
      iconClass:
        activePenaltyTotal > 0
          ? 'bg-amber-50 text-amber-600 dark:bg-amber-900/30 dark:text-amber-300'
          : 'bg-gray-100 text-gray-500 dark:bg-dark-700 dark:text-gray-400',
    },
    {
      key: 'scope',
      label: t('admin.distillationAudit.overview.groupScope'),
      value: cfg.all_groups
        ? t('admin.distillationAudit.overview.allGroups')
        : t('admin.distillationAudit.overview.selectedGroups', { count: cfg.group_ids.length }),
      meta: t('admin.distillationAudit.overview.thresholdMeta', {
        minReq: cfg.min_requests,
        score: cfg.score_threshold,
      }),
      icon: 'users',
      iconClass: 'bg-primary-50 text-primary-600 dark:bg-primary-900/30 dark:text-primary-300',
    },
  ]
})

const detailMatchedSet = computed(() => new Set(detailRow.value?.matched_features ?? []))

function applyConfigToForm(cfg: DistillationAuditConfig) {
  savedConfig.value = cfg
  configForm.enabled = cfg.enabled
  configForm.mode = cfg.mode
  configForm.window_minutes = cfg.window_minutes
  configForm.scan_interval_minutes = cfg.scan_interval_minutes
  configForm.cooldown_minutes = cfg.cooldown_minutes
  configForm.min_requests = cfg.min_requests
  configForm.score_threshold = cfg.score_threshold
  configForm.min_matched_features = cfg.min_matched_features
  configForm.record_non_hits = cfg.record_non_hits
  configForm.all_groups = cfg.all_groups
  configForm.group_ids = [...(cfg.group_ids ?? [])]
  configForm.excluded_accounts = [...(cfg.excluded_accounts ?? [])]
  configForm.model_filter_type = cfg.model_filter?.type ?? 'all'
  configForm.model_filter_models = [...(cfg.model_filter?.models ?? [])]
  configForm.features = {
    ...createDefaultFeatures(),
    ...(cfg.features ?? {}),
    script_ua_keywords: [...(cfg.features?.script_ua_keywords ?? defaultScriptUAKeywords)],
  }
  configForm.script_ua_keywords_text = configForm.features.script_ua_keywords.join(', ')
  configForm.strike_window_hours = cfg.strike_window_hours
  configForm.auto_throttle_enabled = cfg.auto_throttle_enabled
  configForm.throttle_rpm = cfg.throttle_rpm
  configForm.throttle_concurrency = cfg.throttle_concurrency
  configForm.throttle_duration_minutes = cfg.throttle_duration_minutes
  configForm.disable_key_enabled = cfg.disable_key_enabled
  configForm.disable_key_strike_threshold = cfg.disable_key_strike_threshold
  configForm.auto_ban_enabled = cfg.auto_ban_enabled
  configForm.ban_strike_threshold = cfg.ban_strike_threshold
  configForm.email_on_hit = cfg.email_on_hit
  configForm.hit_retention_days = cfg.hit_retention_days
  configForm.non_hit_retention_days = cfg.non_hit_retention_days
}

function openSettings() {
  applyConfigToForm(savedConfig.value)
  settingsOpen.value = true
}

function isGroupSelected(id: number): boolean {
  return configForm.group_ids.includes(id)
}

function toggleGroup(id: number) {
  if (isGroupSelected(id)) {
    configForm.group_ids = configForm.group_ids.filter((gid) => gid !== id)
  } else {
    configForm.group_ids = [...configForm.group_ids, id]
  }
}

function parseKeywordsText(raw: string): string[] {
  return raw
    .split(/[\n,]+/)
    .map((item) => item.trim().toLowerCase())
    .filter(Boolean)
}

async function saveConfig() {
  saving.value = true
  try {
    const updated = await adminAPI.distillationAudit.updateConfig({
      enabled: configForm.enabled,
      mode: configForm.mode,
      window_minutes: configForm.window_minutes,
      scan_interval_minutes: configForm.scan_interval_minutes,
      cooldown_minutes: configForm.cooldown_minutes,
      min_requests: configForm.min_requests,
      score_threshold: configForm.score_threshold,
      min_matched_features: configForm.min_matched_features,
      record_non_hits: configForm.record_non_hits,
      all_groups: configForm.all_groups,
      group_ids: configForm.group_ids,
      excluded_account_ids: configForm.excluded_accounts.map((a) => a.id),
      model_filter: {
        type: configForm.model_filter_type,
        models: configForm.model_filter_type === 'all' ? [] : configForm.model_filter_models,
      },
      features: {
        ...configForm.features,
        script_ua_keywords: parseKeywordsText(configForm.script_ua_keywords_text),
      },
      strike_window_hours: configForm.strike_window_hours,
      auto_throttle_enabled: configForm.auto_throttle_enabled,
      throttle_rpm: configForm.throttle_rpm,
      throttle_concurrency: configForm.throttle_concurrency,
      throttle_duration_minutes: configForm.throttle_duration_minutes,
      disable_key_enabled: configForm.disable_key_enabled,
      disable_key_strike_threshold: configForm.disable_key_strike_threshold,
      auto_ban_enabled: configForm.auto_ban_enabled,
      ban_strike_threshold: configForm.ban_strike_threshold,
      email_on_hit: configForm.email_on_hit,
      hit_retention_days: configForm.hit_retention_days,
      non_hit_retention_days: configForm.non_hit_retention_days,
    })
    applyConfigToForm(updated)
    settingsOpen.value = false
    appStore.showSuccess(t('admin.distillationAudit.saved'))
    await loadStatus(true)
  } catch (error: unknown) {
    appStore.showError(extractApiErrorMessage(error, t('admin.distillationAudit.saveFailed')))
  } finally {
    saving.value = false
  }
}

async function loadStatus(silent = false) {
  if (!silent) statusLoading.value = true
  try {
    status.value = await adminAPI.distillationAudit.getStatus()
  } catch (error: unknown) {
    if (!silent) {
      appStore.showError(extractApiErrorMessage(error, t('admin.distillationAudit.statusFailed')))
    }
  } finally {
    if (!silent) statusLoading.value = false
  }
}

async function loadLogs() {
  logsLoading.value = true
  try {
    const res = await adminAPI.distillationAudit.listLogs({
      page: pagination.page,
      page_size: pagination.page_size,
      result: filters.result || undefined,
      group_id: filters.group_id ? Number(filters.group_id) : undefined,
      search: filters.search || undefined,
      from: toRFC3339IfPresent(filters.from),
      to: toRFC3339IfPresent(filters.to),
    })
    logs.value = Array.isArray(res.items) ? res.items : []
    pagination.total = res.total ?? 0
    pagination.page = res.page ?? pagination.page
    pagination.page_size = res.page_size ?? pagination.page_size
  } catch (error: unknown) {
    appStore.showError(extractApiErrorMessage(error, t('admin.distillationAudit.logsFailed')))
  } finally {
    logsLoading.value = false
  }
}

async function triggerManualScan() {
  manualScanning.value = true
  try {
    const result = await adminAPI.distillationAudit.runScan()
    appStore.showSuccess(
      t('admin.distillationAudit.scanDone', {
        candidates: result.candidates,
        hits: result.hits,
      })
    )
    pagination.page = 1
    await Promise.all([loadStatus(true), loadLogs()])
  } catch (error: unknown) {
    appStore.showError(extractApiErrorMessage(error, t('admin.distillationAudit.scanFailed')))
  } finally {
    manualScanning.value = false
  }
}

async function handleRestoreUser(userID: number) {
  restoringUserID.value = userID
  try {
    await adminAPI.distillationAudit.restoreUser(userID)
    appStore.showSuccess(t('admin.distillationAudit.runtime.restoreSuccess'))
    await Promise.all([loadStatus(true), loadLogs()])
  } catch (error: unknown) {
    appStore.showError(extractApiErrorMessage(error, t('admin.distillationAudit.runtime.restoreFailed')))
  } finally {
    restoringUserID.value = null
  }
}

function canRestoreRow(row: DistillationAuditLog): boolean {
  if (!row.user_id) return false
  return row.user_status === 'disabled' || (row.penalty_level ?? 0) > 0
}

function openDetail(row: DistillationAuditLog) {
  detailRow.value = row
}

function reloadLogsFromFirstPage() {
  pagination.page = 1
  void loadLogs()
}

function onPageChange(page: number) {
  pagination.page = page
  void loadLogs()
}

function onPageSizeChange(size: number) {
  pagination.page_size = size
  pagination.page = 1
  void loadLogs()
}

function toRFC3339IfPresent(localValue: string): string | undefined {
  if (!localValue) return undefined
  const parsed = new Date(localValue)
  return Number.isNaN(parsed.getTime()) ? undefined : parsed.toISOString()
}

function modeLabel(mode: string): string {
  switch (mode) {
    case 'enforce':
      return t('admin.distillationAudit.settings.modeEnforce')
    case 'off':
      return t('admin.distillationAudit.settings.modeOff')
    default:
      return t('admin.distillationAudit.settings.modeObserve')
  }
}

function modeBadgeClass(mode: string): string {
  switch (mode) {
    case 'enforce':
      return 'bg-red-50 text-red-700 dark:bg-red-900/30 dark:text-red-300'
    case 'observe':
      return 'bg-amber-50 text-amber-700 dark:bg-amber-900/30 dark:text-amber-300'
    default:
      return 'bg-gray-100 text-gray-600 dark:bg-dark-700 dark:text-gray-300'
  }
}

function penaltyLevelLabel(level: number): string {
  switch (level) {
    case 3:
      return t('admin.distillationAudit.runtime.level3')
    case 2:
      return t('admin.distillationAudit.runtime.level2')
    default:
      return t('admin.distillationAudit.runtime.level1')
  }
}

function penaltyLevelBadgeClass(level: number): string {
  switch (level) {
    case 3:
      return 'bg-red-100 text-red-800 dark:bg-red-900/40 dark:text-red-200'
    case 2:
      return 'bg-orange-100 text-orange-800 dark:bg-orange-900/40 dark:text-orange-200'
    default:
      return 'bg-amber-100 text-amber-800 dark:bg-amber-900/40 dark:text-amber-200'
  }
}

function actionLabel(row: DistillationAuditLog): string {
  const key = `admin.distillationAudit.actions.${row.action || 'none'}`
  return t(key)
}

function actionBadgeClass(row: DistillationAuditLog): string {
  switch (row.action) {
    case 'ban_user':
      return 'bg-red-100 text-red-800 dark:bg-red-900/40 dark:text-red-200'
    case 'disable_key':
      return 'bg-orange-100 text-orange-800 dark:bg-orange-900/40 dark:text-orange-200'
    case 'throttle':
      return 'bg-amber-100 text-amber-800 dark:bg-amber-900/40 dark:text-amber-200'
    case 'observe':
      return 'bg-sky-100 text-sky-800 dark:bg-sky-900/40 dark:text-sky-200'
    case 'allowlist_skip':
      return 'bg-purple-100 text-purple-800 dark:bg-purple-900/40 dark:text-purple-200'
    default:
      return 'bg-emerald-100 text-emerald-800 dark:bg-emerald-900/40 dark:text-emerald-200'
  }
}

function featureLabel(feature: string): string {
  if (!feature) return '-'
  const key = `admin.distillationAudit.features.${feature}`
  return t(key)
}

function formatPct(val?: number): string {
  if (val === undefined || val === null || Number.isNaN(val)) return '0%'
  return `${val.toFixed(1)}%`
}

function formatNumber(val: number): string {
  return Number(val || 0).toLocaleString()
}

function formatDateTime(val?: string | null): string {
  if (!val) return '-'
  return formatDateTimeValue(val)
}

async function initPage() {
  loading.value = true
  try {
    const [cfg, st, groupList] = await Promise.all([
      adminAPI.distillationAudit.getConfig(),
      adminAPI.distillationAudit.getStatus(),
      adminAPI.groups.getAll().catch(() => [] as AdminGroup[]),
    ])
    applyConfigToForm(cfg)
    status.value = st
    groups.value = Array.isArray(groupList) ? groupList : []
    await loadLogs()
  } catch (error: unknown) {
    appStore.showError(extractApiErrorMessage(error, t('admin.distillationAudit.loadFailed')))
  } finally {
    loading.value = false
  }
}

onMounted(() => {
  void initPage()
})
</script>
