import { getCurrentScope, onScopeDispose, ref } from 'vue'
import { ElMessage } from '../plugins/element'

/**
 * 自带数据加载的页面使用：保证只有最后一次请求的结果会被采用，
 * 并暴露 refresh 供壳层“刷新”按钮调用；作用域销毁后不再回填状态或发起新请求。
 */
export function useLoader<T>(fetcher: () => Promise<T>, apply: (data: T) => void) {
  const loading = ref(false)
  const failed = ref(false)
  let current = 0
  let disposed = false
  if (getCurrentScope()) {
    onScopeDispose(() => {
      disposed = true
      ++current
    })
  }
  async function refresh(silent = false) {
    if (disposed) return
    const request = ++current
    if (!silent) loading.value = true
    try {
      const data = await fetcher()
      if (!disposed && request === current) {
        apply(data)
        failed.value = false
      }
    } catch (e) {
      if (!disposed && request === current && !silent) {
        failed.value = true
        ElMessage.error((e as Error).message)
      }
    } finally {
      if (!disposed && request === current) loading.value = false
    }
  }
  return { loading, failed, refresh }
}
