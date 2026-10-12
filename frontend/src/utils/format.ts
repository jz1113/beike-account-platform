/** 北京时间的完整日期时间，如 2026/10/09 18:30:00。 */
export const date = (v: string) =>
  new Date(v).toLocaleString('zh-CN', { hour12: false, timeZone: 'Asia/Shanghai' })

/** 短日期，如 26/10/09，固定为北京时间。 */
export const shortDate = (v: string) => {
  const [year, month, day] = new Intl.DateTimeFormat('en-CA', {
    timeZone: 'Asia/Shanghai',
    year: 'numeric',
    month: '2-digit',
    day: '2-digit'
  })
    .format(new Date(v))
    .split('-')
  return `${year.slice(-2)}/${month}/${day}`
}

/** 千分位数字。 */
export const count = (v: number) => Number(v || 0).toLocaleString()

/** 北京时间日期，如 2026-10-11。 */
export function beijingDay(v: string) {
  const [year, month, day] = new Intl.DateTimeFormat('en-CA', {
    timeZone: 'Asia/Shanghai',
    year: 'numeric',
    month: '2-digit',
    day: '2-digit'
  })
    .format(new Date(v))
    .split('-')
  return `${year}-${month}-${day}`
}

/** 导出批次的分辨名：机构-日期-第N批。 */
export function exportBatchLabel(row: {
  id: number
  created_at: string
  batch_day?: string
  batch_no?: number
  org_name?: string
}) {
  const day = row.batch_day || beijingDay(row.created_at)
  const org = String(row.org_name || '').trim()
  const parts = [org, day].filter(Boolean)
  if (row.batch_no) parts.push(`第${row.batch_no}批`)
  return parts.join('-')
}

/** 与列表同一套名称，去掉文件名不能使用的字符。 */
export function exportBatchFilename(row: {
  id: number
  created_at: string
  batch_day?: string
  batch_no?: number
  org_name?: string
}) {
  const safe = exportBatchLabel(row).replace(/[\\/:*?"<>|\s]/g, '')
  return `终审通过账号-${safe}.xlsx`
}

/** 文件大小。 */
export const fileSize = (size: number) =>
  size < 1048576 ? `${(size / 1024).toFixed(1)} KB` : `${(size / 1048576).toFixed(1)} MB`

/** Date 转本地 YYYY-MM-DD。 */
export function dateKey(value: Date) {
  return `${value.getFullYear()}-${String(value.getMonth() + 1).padStart(2, '0')}-${String(value.getDate()).padStart(2, '0')}`
}

/** 北京时间今天的 YYYY-MM-DD。 */
export const beijingToday = () => new Date(Date.now() + 8 * 3600000).toISOString().slice(0, 10)

/** 把状态分布生成 conic-gradient 圆环背景。 */
export function conicRing(states: { value: number; color: string }[]) {
  const total = states.reduce((n, s) => n + s.value, 0)
  if (!total) return '#edf1f6'
  let at = 0
  return (
    'conic-gradient(' +
    states
      .map((s) => {
        const start = at
        at += (s.value / total) * 100
        return `${s.color} ${start}% ${at}%`
      })
      .join(',') +
    ')'
  )
}
