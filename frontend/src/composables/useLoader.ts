import { ref } from 'vue'
import { ElMessage } from '../plugins/element'

/**
 * 自带数据加载的页面使用：保证只有最后一次请求的结果会被采用，
 * 并暴露 refresh 供壳层“刷新”按钮调用。
 */
export function useLoader<T>(fetcher: () => Promise<T>, apply: (data: T) => void) {
  const loading = ref(false)
  const failed = ref(false)
  let current = 0
  async function refresh(silent = false) {
    const request = ++current
    if (!silent) loading.value = true
    try {
      const data = await fetcher()
      if (request === current) {
        apply(data)
        failed.value = false
      }
    } catch (e) {
      if (request === current && !silent) {
        failed.value = true
        ElMessage.error((e as Error).message)
      }
    } finally {
      if (request === current) loading.value = false
    }
  }
  return { loading, failed, refresh }
}
