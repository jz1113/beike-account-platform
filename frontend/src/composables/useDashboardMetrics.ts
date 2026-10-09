import { computed, type Ref } from 'vue'
import { RATING_LEVELS } from '../constants/rating'
import { conicRing } from '../utils/format'

/** 看板指标：全部由接口返回的 summary 派生，不含任何界面状态。 */
export function useDashboardMetrics(summary: Ref<any>, isGlobal: Ref<boolean>) {
  const num = (key: string) => Number(summary.value[key] || 0)

  const states = computed(() => [
    { key: 'pending', label: '待终审', color: '#d5a345', value: num('pending') },
    { key: 'ready', label: '待导出', color: '#4b83ee', value: num('ready') },
    { key: 'exported', label: '已导出', color: '#43af87', value: num('exported') },
    { key: 'rejected', label: '未通过', color: '#e87186', value: num('rejected') }
  ])
  const ring = computed(() => conicRing(states.value))

  const distributionStates = computed(() =>
    [
      { key: 'pending_distribution', label: '待分发', color: '#8b9cb3' },
      { key: 'distributed', label: '已分发', color: '#5b8def' },
      { key: 'customer_approved', label: '客户审核通过', color: '#2f9d71' },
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

  const calibrationLegend = computed(() =>
    [
      { key: 'customer_approved', label: '客户通过', color: '#2f9d71' },
      { key: 'customer_rejected', label: '客户不通过', color: '#d45b6a' },
      { key: 'pending_distribution', label: '待分发', color: '#8b9cb3' }
    ]
      .filter((m) => isGlobal.value || m.key !== 'pending_distribution')
      .map((m) => ({ ...m, value: num(m.key) }))
  )
  const calibrationRing = computed(() => conicRing(calibrationLegend.value))
  const calibrationTotal = computed(() => num('distributed'))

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

  return {
    states,
    ring,
    distributionStates,
    approvedLevelStats,
    approvedLevelTotal,
    approvedLevelPercent,
    calibrationLegend,
    calibrationRing,
    calibrationTotal,
    orgCalibrationSummary,
    topOrganizations
  }
}
