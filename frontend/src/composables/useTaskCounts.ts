import { onUnmounted, ref } from 'vue'

/** 快捷视图使用服务端完整范围计数，不以当前页条数冒充总数。 */
export function useTaskCounts(
  keys: readonly string[],
  fetchCount: (key: string, scope: string) => Promise<number | null>
) {
  const counts = ref<Record<string, number | null>>({})
  const loading = ref(false)
  const failed = ref(false)
  let sequence = 0
  onUnmounted(() => {
    ++sequence
  })
  async function refresh(scope: string) {
    const request = ++sequence
    counts.value = {}
    loading.value = true
    failed.value = false
    const results = await Promise.allSettled(keys.map((key) => fetchCount(key, scope)))
    if (request !== sequence) return
    results.forEach((result, index) => {
      const value = result.status === 'fulfilled' ? result.value : null
      counts.value[keys[index]!] = value
      if (value == null) failed.value = true
    })
    loading.value = false
  }
  return { counts, loading, failed, refresh }
}
