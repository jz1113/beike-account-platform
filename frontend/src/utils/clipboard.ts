import { ElMessage } from '../plugins/element'

/** 复制文本到剪贴板并弹出统一成功/失败提示。 */
export async function copyText(value: unknown, label = '内容') {
  const text = String(value ?? '')
  if (!text) return
  try {
    await navigator.clipboard.writeText(text)
    ElMessage.success(`已复制${label}`)
  } catch {
    ElMessage.error('复制失败，请手动选择')
  }
}
