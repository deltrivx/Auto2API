<script setup lang="ts">
/**
 * Admin group-level channel monitor.
 *
 * Monitoring unit is a routing *group*, not a single account: every row is one
 * (platform, group) pair straight from the passive V2 rollups. Nothing here
 * carries a hard-coded platform or model inventory - platform labels come from
 * the backend platform catalog and rows come from real traffic.
 */
import { computed, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import {
  getDimensions,
  getMatrix,
  type MonitorDimensions,
  type MonitorMatrixRow,
  type MonitorRange
} from '@/api/channelMonitorV2'
import { listPlatforms } from '@/constants/platformCatalog'
import {
  formatMonitorMs,
  formatMonitorNumber,
  formatMonitorPercent,
  formatMonitorSuccessRate
} from './monitorFormat'

const { t } = useI18n()

const rangeOptions: MonitorRange[] = ['90m', '24h', '7d', '30d']
const range = ref<MonitorRange>('24h')
const loading = ref(false)
const error = ref('')
const items = ref<MonitorMatrixRow[]>([])
const dimensions = ref<MonitorDimensions | null>(null)

const platformLabels = computed<Record<string, string>>(() => {
  const map: Record<string, string> = {}
  for (const spec of listPlatforms()) map[spec.id] = spec.display_name
  for (const item of dimensions.value?.platforms ?? []) {
    if (item.label) map[item.value] = item.label
  }
  return map
})

const rows = computed(() => {
  const list = items.value.map((item) => ({
    key: `${item.platform}:${item.group_id ?? 0}`,
    platform: item.platform,
    groupId: item.group_id ?? 0,
    name: item.group_name || `#${item.group_id ?? 0}`,
    metrics: item.metrics,
    health: item.health
  }))
  list.sort((a, b) => (b.metrics?.request_count ?? 0) - (a.metrics?.request_count ?? 0))
  return list
})

function rangeLabel(option: MonitorRange): string {
  return t(`channelMonitorV2.ranges.${option}`)
}

function platformLabel(value: string): string {
  return platformLabels.value[value] ?? value
}

function healthLabel(state: string | undefined): string {
  switch (state) {
    case 'healthy':
      return t('channelMonitorV2.groupMonitor.healthy')
    case 'warning':
      return t('channelMonitorV2.groupMonitor.warning')
    case 'critical':
      return t('channelMonitorV2.groupMonitor.critical')
    default:
      return t('channelMonitorV2.groupMonitor.unknown')
  }
}

function healthClass(state: string | undefined): string {
  switch (state) {
    case 'healthy':
      return 'badge badge-success'
    case 'warning':
      return 'badge badge-warning'
    case 'critical':
      return 'badge badge-danger'
    default:
      return 'badge badge-gray'
  }
}

async function load() {
  loading.value = true
  error.value = ''
  const filter = { range: range.value, platforms: [], groupIds: [], models: [] }
  try {
    const [dims, matrix] = await Promise.all([
      getDimensions(filter, true),
      getMatrix(filter, 'platform_group', true)
    ])
    dimensions.value = dims
    items.value = matrix.items ?? []
  } catch (err) {
    error.value = err instanceof Error ? err.message : String(err)
    items.value = []
  } finally {
    loading.value = false
  }
}

watch(range, () => {
  void load()
})

onMounted(() => {
  void load()
})

</script>

<template>
  <div class="card overflow-hidden !rounded-3xl !border-0 shadow-sm ring-1 ring-gray-900/5 dark:!bg-dark-800 dark:ring-dark-700">
    <div class="card-header flex flex-wrap items-center justify-between gap-2 !py-3">
      <div>
        <h3 class="text-sm font-semibold text-gray-900 dark:text-white">
          {{ t('channelMonitorV2.groupMonitor.title') }}
        </h3>
        <p class="mt-0.5 text-xs text-gray-500 dark:text-dark-400">
          {{ t('channelMonitorV2.groupMonitor.description') }}
        </p>
      </div>
      <div class="flex flex-wrap items-center gap-2">
        <div class="tabs inline-flex">
          <button
            v-for="option in rangeOptions"
            :key="option"
            type="button"
            class="tab"
            :class="range === option ? 'tab-active' : ''"
            @click="range = option"
          >
            {{ rangeLabel(option) }}
          </button>
        </div>
        <button type="button" class="btn btn-secondary btn-sm" :disabled="loading" @click="load">
          {{ t('channelMonitorV2.groupMonitor.refresh') }}
        </button>
      </div>
    </div>

    <div v-if="error" class="px-5 py-6 text-sm text-red-500">{{ error }}</div>
    <div v-else-if="loading && !rows.length" class="px-5 py-8 text-center text-sm text-gray-400">
      {{ t('channelMonitorV2.groupMonitor.loading') }}
    </div>
    <div v-else-if="!rows.length" class="px-5 py-8 text-center text-sm text-gray-400">
      {{ t('channelMonitorV2.groupMonitor.empty') }}
    </div>
    <div v-else class="overflow-x-auto">
      <table class="min-w-full text-sm">
        <thead>
          <tr class="text-left text-xs text-gray-500 dark:text-dark-400">
            <th class="whitespace-nowrap px-5 py-2 font-medium">{{ t('channelMonitorV2.groupMonitor.group') }}</th>
            <th class="whitespace-nowrap px-3 py-2 font-medium">{{ t('channelMonitorV2.groupMonitor.platform') }}</th>
            <th class="whitespace-nowrap px-3 py-2 text-right font-medium">{{ t('channelMonitorV2.groupMonitor.requests') }}</th>
            <th class="whitespace-nowrap px-3 py-2 text-right font-medium">{{ t('channelMonitorV2.groupMonitor.successRate') }}</th>
            <th class="whitespace-nowrap px-3 py-2 text-right font-medium">{{ t('channelMonitorV2.groupMonitor.ttft') }}</th>
            <th class="whitespace-nowrap px-3 py-2 text-right font-medium">{{ t('channelMonitorV2.groupMonitor.duration') }}</th>
            <th class="whitespace-nowrap px-3 py-2 text-right font-medium">{{ t('channelMonitorV2.groupMonitor.errorRate') }}</th>
            <th class="whitespace-nowrap px-5 py-2 font-medium">{{ t('channelMonitorV2.groupMonitor.health') }}</th>
          </tr>
        </thead>
        <tbody class="divide-y divide-gray-100 dark:divide-dark-700">
          <tr v-for="row in rows" :key="row.key">
            <td class="whitespace-nowrap px-5 py-2.5">
              <span class="font-medium text-gray-900 dark:text-white">{{ row.name }}</span>
              <small class="ml-2 text-xs text-gray-400">#{{ row.groupId }}</small>
            </td>
            <td class="whitespace-nowrap px-3 py-2.5 text-gray-600 dark:text-gray-300">
              {{ platformLabel(row.platform) }}
            </td>
            <td class="whitespace-nowrap px-3 py-2.5 text-right text-gray-900 dark:text-gray-100">
              {{ formatMonitorNumber(row.metrics.request_count) }}
            </td>
            <td class="whitespace-nowrap px-3 py-2.5 text-right text-gray-900 dark:text-gray-100">
              {{ formatMonitorSuccessRate(row.metrics.success_requests, row.metrics.request_count) }}
            </td>
            <td class="whitespace-nowrap px-3 py-2.5 text-right text-gray-900 dark:text-gray-100">
              {{ formatMonitorMs(row.metrics.ttft.p50_ms) }}
            </td>
            <td class="whitespace-nowrap px-3 py-2.5 text-right text-gray-900 dark:text-gray-100">
              {{ formatMonitorMs(row.metrics.duration.p95_ms) }}
            </td>
            <td class="whitespace-nowrap px-3 py-2.5 text-right text-gray-900 dark:text-gray-100">
              {{ formatMonitorPercent(row.metrics.error_rate) }}
            </td>
            <td class="whitespace-nowrap px-5 py-2.5">
              <span :class="healthClass(row.health.overall)">{{ healthLabel(row.health.overall) }}</span>
            </td>
          </tr>
        </tbody>
      </table>
    </div>
  </div>
</template>
