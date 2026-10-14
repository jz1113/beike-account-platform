import { computed, type Ref } from 'vue'
import { RATING_LEVELS } from '../constants/rating'

export type DashboardFunnelStep = {
  key: string
  label: string
  value: number
  base: number
  rate: number
}

const LEVEL_COLORS: Record<string, string> = {
  S: '#d4a017',
  A: '#2f9d71',
  B: '#5b8def',
  C: '#7c3aed',
  D: '#9aa6b8'
}

/** 看板指标：全部由接口返回的 summary 派生，不含任何界面状态。 */
export function useDashboardMetrics(summary: Ref<any>, isGlobal: Ref<boolean>) {
  const num = (key: string) => Number(summary.value[key] || 0)

  const states = computed(() => [
    { key: 'pending', label: '待终审', color: '#d5a345', value: num('pending') },
    { key: 'ready', label: '待导出', color: '#4b83ee', value: num('ready') },
    { key: 'exported', label: '已导出', color: '#43af87', value: num('exported') },
    { key: 'rejected', label: '未通过', color: '#e87186', value: num('rejected') }
  ])
  const rate = (part: number, whole: number) =>
    whole > 0 ? Math.round((part / whole) * 1000) / 10 : 0

  const distributionStates = computed(() =>
    [
      { key: 'pending_distribution', label: '待评级', color: '#8b9cb3' },
      { key: 'distributed', label: '已分发', color: '#5b8def' },
      { key: 'customer_approved', label: '客户审核通过', color: '#2f9d71' },
      { key: 'customer_pending', label: '待客户审核', color: '#d5a345' },
      { key: 'customer_rejected', label: '客户审核不通过', color: '#d45b6a' }
    ]
      .filter((m) => isGlobal.value || m.key !== 'pending_distribution')
      .map((m) => ({ ...m, value: num(m.key) }))
  )

  const approvedLevelStats = computed<Record<string, number>>(
    () => summary.value.approved_level_stats || {}
  )
  const approvedLevelTotal = computed(() =>
    RATING_LEVELS.reduce((n, l) => n + Number(approvedLevelStats.value[l] || 0), 0)
  )
  const approvedLevelPercent = (level: string) =>
    approvedLevelTotal.value
      ? Math.round((Number(approvedLevelStats.value[level] || 0) / approvedLevelTotal.value) * 100)
      : 0

  const premiumCount = computed(
    () => Number(approvedLevelStats.value.S || 0) + Number(approvedLevelStats.value.A || 0)
  )
  const exportRate = computed(() => rate(num('exported'), num('total')))
  const approveRate = computed(() => rate(num('customer_approved'), num('distributed')))
  const rejectRate = computed(() => rate(num('customer_rejected'), num('distributed')))
  const premiumRate = computed(() => rate(premiumCount.value, approvedLevelTotal.value))
  const levelSegments = computed(() =>
    RATING_LEVELS.map((level) => ({
      level,
      value: Number(approvedLevelStats.value[level] || 0),
      color: LEVEL_COLORS[level],
      percent: approvedLevelPercent(level)
    }))
  )

  const orgCalibrationSummary = computed(() => {
    const list = summary.value.organizations || []
    return list.find((o: any) => Number(o.total) > 0) || list[0] || null
  })
  const topOrganizations = computed(() =>
    [...(summary.value.organizations || [])]
      .sort((a, b) => Number(b.total) - Number(a.total))
      .filter((o) => Number(o.total) > 0)
      .slice(0, 10)
  )

  const funnelRates = computed<DashboardFunnelStep[]>(() => {
    const total = num('total')
    const passed = num('ready') + num('exported')
    const exported = num('exported')
    const distributed = num('distributed')
    const approved = num('customer_approved')
    const steps = [
      { key: 'total', label: '提报', value: total, base: total },
      { key: 'passed', label: '终审通过', value: passed, base: total },
      { key: 'export', label: '已导出', value: exported, base: passed },
      { key: 'distribute', label: '已分发', value: distributed, base: exported },
      { key: 'approve', label: '客户通过', value: approved, base: distributed },
      { key: 'premium', label: 'S/A 优质', value: premiumCount.value, base: approved }
    ]
    return steps.map((step) => ({ ...step, rate: rate(step.value, step.base) }))
  })
  const funnelBottleneck = computed(() => {
    const steps = funnelRates.value.slice(1).filter((step) => step.base > 0)
    if (!steps.length) return ''
    const worst = steps.reduce((left, right) => (left.rate <= right.rate ? left : right))
    if (worst.rate >= 80) return '各环节转化都在 80% 以上'
    return `当前卡点：${worst.label} ${worst.rate}%`
  })

  return {
    states,
    distributionStates,
    approvedLevelStats,
    approvedLevelTotal,
    approvedLevelPercent,
    premiumCount,
    premiumRate,
    exportRate,
    approveRate,
    rejectRate,
    levelSegments,
    orgCalibrationSummary,
    topOrganizations,
    funnelRates,
    funnelBottleneck
  }
}
