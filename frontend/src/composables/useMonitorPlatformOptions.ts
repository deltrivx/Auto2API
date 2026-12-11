import { ref } from 'vue'
import { adminAPI } from '@/api/admin'

/**
 * 渠道监控（v1）平台选项的唯一数据源。
 *
 * 这里刻意不维护任何写死的平台清单：平台集合完全由「当前账号库里真实存在的平台」派生，
 * 账号体系新增或下线平台时，监控表单 / 筛选栏 / 模板弹窗会自动跟随，不会出现一堆
 * 本实例根本没有账号的预置平台。模块级共享缓存，避免每个弹窗各拉一次账号列表。
 */
const ACCOUNT_PAGE_SIZE = 200

const platforms = ref<string[]>([])
const loading = ref(false)
let loaded = false
let inflight: Promise<void> | null = null

async function fetchPlatforms(): Promise<void> {
  loading.value = true
  try {
    const res = await adminAPI.accounts.list(1, ACCOUNT_PAGE_SIZE)
    const counts = new Map<string, number>()
    for (const item of res.items ?? []) {
      const platform = (item as { platform?: string }).platform?.trim()
      if (!platform) continue
      counts.set(platform, (counts.get(platform) ?? 0) + 1)
    }
    platforms.value = [...counts.entries()]
      .sort((a, b) => b[1] - a[1] || a[0].localeCompare(b[0]))
      .map(([platform]) => platform)
    loaded = true
  } catch {
    platforms.value = []
  } finally {
    loading.value = false
    inflight = null
  }
}

export function useMonitorPlatformOptions() {
  async function load(force = false): Promise<void> {
    if (inflight) return inflight
    if (loaded && !force) return
    inflight = fetchPlatforms()
    return inflight
  }

  return { platforms, loading, load }
}
