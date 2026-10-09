import { ref } from 'vue'
import { ElMessage } from '../plugins/element'

/** 包装一次写操作：防重复点击，失败时统一提示。 */
export function useAction() {
  const busy = ref(false)
  async function run(fn: () => Promise<void>) {
    if (busy.value) return
    busy.value = true
    try {
      await fn()
    } catch (e) {
      ElMessage.error((e as Error).message)
    } finally {
      busy.value = false
    }
  }
  return { busy, run }
}
