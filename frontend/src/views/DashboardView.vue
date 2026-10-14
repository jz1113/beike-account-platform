<script setup lang="ts">
import { computed, defineAsyncComponent, ref } from 'vue'
import { ElMessage } from '../plugins/element'
import { Download, Filter, InfoFilled, Refresh } from '@element-plus/icons-vue'
import { api, createIdempotencyKey, download, EXPORT_TIMEOUT_MS } from '../api'
import { useDashboardMetrics } from '../composables/useDashboardMetrics'
import { RATING_LEVELS } from '../constants/rating'
import { beijingToday, count, exportBatchFilename, exportBatchLabel } from '../utils/format'
import { aliasOrgName, allOrgsLabel, orgFieldLabel } from '../utils/orgAlias'
import type { NavPreset } from '../types/navigation'

const DashboardDetails = defineAsyncComponent(() => import('../components/DashboardDetails.vue'))
const DashboardCharts = defineAsyncComponent(() => import('../components/DashboardCharts.vue'))
const LEVEL_ORDER = RATING_LEVELS

const props = defineProps<{
  global: boolean
  organizations: any[]
  /** 从其他页面跳转进来时预置的筛选（如分发完成后定位到当天已分发）。 */
  preset?: { day?: string; detail?: string }
}>()
const emit = defineEmits<{
  navigate: [page: string, preset: NavPreset]
  loaded: []
}>()

const summary = ref<any>({ organizations: [] })
const loading = ref(false)
const busy = ref(false)
const dashboardDetail = ref('')
const dashboardLevelFilter = ref('ALL')
const dashboardStart = ref('')
const dashboardEnd = ref('')
const dashboardAppliedStart = ref('')
const dashboardAppliedEnd = ref('')
const dashboardTimeBasis = ref<'storage' | 'distribute'>('storage')
const dashboardOrg = ref(0)
const dashboardAppliedOrg = ref(0)
const dashboardReporter = ref('')
const dashboardDetailOrgId = ref(0)
const includeOrgReporter = ref(false)
const peopleOrgFilter = ref(0)
const makerLimit = ref<'10' | '50' | 'all'>('10')
const exportBatchesOpen = ref(false)
const exportBatchesLoading = ref(false)
const exportBatches = ref<any[]>([])
const downloadingId = ref<number | null>(null)
const chartTab = ref<'overview' | 'orgs' | 'people'>('overview')
const appliedBasis = ref<'storage' | 'distribute'>('storage')
const detailStart = ref('')
const detailEnd = ref('')
const detailPlatform = ref('')
const detailCategory = ref('')
const detailReason = ref('')
const detailReasonBlank = ref(false)
const orgKeyword = ref('')
const orgSortProp = ref('total')
const orgSortOrder = ref<'ascending' | 'descending'>('descending')
const peopleKeyword = ref('')
const peopleSortProp = ref('total')
const peopleSortOrder = ref<'ascending' | 'descending'>('descending')
type RangeKey = 'today' | 'yesterday' | '7' | '30' | 'month' | 'all'
const dashboardRange = computed({
  get(): [string, string] | undefined {
    if (!dashboardStart.value && !dashboardEnd.value) return undefined
    return [dashboardStart.value, dashboardEnd.value]
  },
  set(value: [string, string] | null | undefined) {
    dashboardStart.value = value?.[0] || ''
    dashboardEnd.value = value?.[1] || ''
  }
})
let exportKey = ''
let requestNumber = 0

const {
  states: dashboardStates,
  approvedLevelStats: dashboardApprovedLevelStats,
  approvedLevelTotal: dashboardApprovedLevelTotal,
  approvedLevelPercent,
  premiumCount,
  premiumRate,
  exportRate,
  approveRate,
  rejectRate,
  levelSegments,
  orgCalibrationSummary,
  funnelRates: dashboardFunnelRates,
  funnelBottleneck
} = useDashboardMetrics(
  summary,
  computed(() => props.global)
)

const supplierOrgs = computed(() => props.organizations.filter((o) => o.kind === 'SUPPLIER'))
const makers = computed(() => summary.value.makers || [])
const orgMakers = computed(() => summary.value.org_makers || [])
const makersFiltered = computed(() => {
  let list = makers.value as any[]
  if (!includeOrgReporter.value) list = list.filter((m) => !m.is_org_reporter)
  if (peopleOrgFilter.value) list = list.filter((m) => Number(m.org_id) === peopleOrgFilter.value)
  return list
})
const visibleMakers = computed(() => {
  const keyword = peopleKeyword.value.trim()
  const scored = makersFiltered.value
    .filter((row) => {
      if (!keyword) return true
      return [row.reporter, row.group_names, row.org_name].some((value) =>
        String(value || '').includes(keyword)
      )
    })
    .map((row) => {
      const distributed = Number(row.distributed || 0)
      const approved = Number(row.customer_approved || 0)
      return {
        ...row,
        approve_rate: distributed ? Math.round((approved / distributed) * 1000) / 10 : -1
      }
    })
  const direction = peopleSortOrder.value === 'ascending' ? 1 : -1
  scored.sort((a, b) => {
    const delta = Number(a[peopleSortProp.value] || 0) - Number(b[peopleSortProp.value] || 0)
    if (delta) return delta * direction
    return String(a.reporter || '').localeCompare(String(b.reporter || ''), 'zh')
  })
  if (makerLimit.value === '10') return scored.slice(0, 10)
  if (makerLimit.value === '50') return scored.slice(0, 50)
  return scored
})
const makerBarMax = computed(() => {
  const list = visibleMakers.value
  if (!list.length) return 1
  return Math.max(...list.map((m) => Number(m.total || 0)), 1)
})
const peopleStats = computed(() => {
  const list = includeOrgReporter.value
    ? (makers.value as any[])
    : (makers.value as any[]).filter((m) => !m.is_org_reporter)
  const people = list.length
  const output = list.reduce((sum, m) => sum + Number(m.total || 0), 0)
  const max = list.reduce((peak, m) => Math.max(peak, Number(m.total || 0)), 0)
  const avg = people ? Math.round((output / people) * 10) / 10 : 0
  return {
    people,
    avg,
    max,
    orgNamed: Number(summary.value.org_named_total || 0)
  }
})
function orgIdByName(name: string) {
  return supplierOrgs.value.find((o) => o.name === name)?.id || 0
}
const trendCaption = computed(() => {
  const from = summary.value.trend_from
  const to = summary.value.trend_to
  const unit = summary.value.trend_bucket === 'week' ? '按周' : '按日'
  if (!dashboardAppliedStart.value && !dashboardAppliedEnd.value) {
    return from && to ? `近30天（${from} 至 ${to}）· ${unit}` : `近30天 · ${unit}`
  }
  return from && to ? `${from} 至 ${to} · ${unit}` : unit
})
const detailRangeStart = computed(() => detailStart.value || dashboardAppliedStart.value)
const detailRangeEnd = computed(() => detailEnd.value || dashboardAppliedEnd.value)
const orgQualityNames = computed(() =>
  (summary.value.organizations || [])
    .map((row: any) => {
      const distributed = Number(row.distributed || 0)
      const approved = Number(row.customer_approved || 0)
      return {
        name: row.name,
        distributed,
        rate: distributed ? approved / distributed : -1
      }
    })
    .filter((row: { distributed: number; rate: number }) => row.distributed >= 10 && row.rate >= 0)
    .sort((a: { rate: number }, b: { rate: number }) => b.rate - a.rate)
    .slice(0, 3)
    .map((row: { name: string }) => row.name)
)
const orgTableRows = computed(() => {
  const keyword = orgKeyword.value.trim()
  const list = (summary.value.organizations || [])
    .map((row: any) => {
      const distributed = Number(row.distributed || 0)
      const approved = Number(row.customer_approved || 0)
      const rejected = Number(row.customer_rejected || 0)
      const premium = Number(row.customer_sa || 0)
      return {
        ...row,
        approve_rate: distributed ? Math.round((approved / distributed) * 1000) / 10 : -1,
        reject_rate: distributed ? Math.round((rejected / distributed) * 1000) / 10 : -1,
        sa_rate: approved ? Math.round((premium / approved) * 1000) / 10 : -1
      }
    })
    .filter((row: any) => {
      if (!keyword) return true
      return aliasOrgName(row.name, props.organizations, props.global).includes(keyword)
    })
  const direction = orgSortOrder.value === 'ascending' ? 1 : -1
  return list.sort((a: any, b: any) => {
    const delta = Number(a[orgSortProp.value] || 0) - Number(b[orgSortProp.value] || 0)
    if (delta) return delta * direction
    return String(a.name || '').localeCompare(String(b.name || ''), 'zh')
  })
})
function onOrgSort(payload: { prop: string; order: 'ascending' | 'descending' | null }) {
  orgSortProp.value = payload.order ? payload.prop : 'total'
  orgSortOrder.value = payload.order || 'descending'
}
function onPeopleSort(payload: { prop: string; order: 'ascending' | 'descending' | null }) {
  peopleSortProp.value = payload.order ? payload.prop : 'total'
  peopleSortOrder.value = payload.order || 'descending'
}
function orgMark(row: { name: string; distributed: number; reject_rate: number }) {
  if (Number(row.distributed) >= 10 && orgQualityNames.value.includes(row.name)) return 'good'
  if (Number(row.distributed) >= 10 && row.reject_rate >= 50) return 'risk'
  return ''
}
function flowWidth(key: string) {
  const total = Number(summary.value.total || 0)
  if (!total) return '0%'
  return `${(Number(summary.value[key] || 0) / total) * 100}%`
}
const peopleRangeLabel = computed(() =>
  dashboardAppliedStart.value || dashboardAppliedEnd.value
    ? (dashboardAppliedStart.value || '不限') + ' 至 ' + (dashboardAppliedEnd.value || '不限')
    : '今日'
)
function makerLabel(row: any) {
  const reporter = String(row.reporter || '').trim()
  const groupName = String(row.group_names || '').trim()
  const group = groupName && groupName !== '未分组' ? `（${groupName}）` : ''
  const orgName = aliasOrgName(row.org_name, props.organizations, props.global)
  const showOrg =
    props.global &&
    !dashboardAppliedOrg.value &&
    orgName &&
    orgName !== reporter &&
    !reporter.includes(orgName)
  const org = showOrg ? ` · ${orgName}` : ''
  return `${reporter}${group}${org}`
}
function maskedBatch<T extends { org_name?: string }>(row: T) {
  return { ...row, org_name: aliasOrgName(row.org_name, props.organizations, props.global) }
}
function formatAvg(value: unknown) {
  if (!Number(value)) return '—'
  return Number(value || 0).toFixed(1)
}
const go = (page: string, preset: NavPreset = {}) => emit('navigate', page, preset)
const openApprovedAccounts = () => go('accounts', { accountViewFilter: 'customer_approved' })
function shareText(part: unknown, whole: unknown) {
  const total = Number(whole || 0)
  if (!total) return '—'
  return `${Math.round((Number(part || 0) / total) * 100)}%`
}

async function load(silent = false) {
  const request = ++requestNumber
  if (!silent) loading.value = true
  try {
    const query = new URLSearchParams({
      start_date: dashboardAppliedStart.value,
      end_date: dashboardAppliedEnd.value,
      time_basis: dashboardTimeBasis.value
    })
    if (props.global && dashboardAppliedOrg.value) {
      query.set('org_id', String(dashboardAppliedOrg.value))
    }
    const result = await api('/dashboard?' + query)
    if (request !== requestNumber) return
    summary.value = result
    emit('loaded')
  } catch (e) {
    if (request === requestNumber && !silent) ElMessage.error((e as Error).message)
  } finally {
    if (request === requestNumber) loading.value = false
  }
}

function applyDashboard() {
  if (dashboardStart.value && dashboardEnd.value && dashboardStart.value > dashboardEnd.value) {
    ElMessage.error('结束日期不能早于开始日期')
    return
  }
  const org = props.global ? dashboardOrg.value : 0
  const same =
    dashboardAppliedStart.value === dashboardStart.value &&
    dashboardAppliedEnd.value === dashboardEnd.value &&
    dashboardAppliedOrg.value === org &&
    appliedBasis.value === dashboardTimeBasis.value
  if (same) return
  dashboardAppliedStart.value = dashboardStart.value
  dashboardAppliedEnd.value = dashboardEnd.value
  dashboardAppliedOrg.value = org
  appliedBasis.value = dashboardTimeBasis.value
  void load()
}
function shiftDay(day: string, delta: number) {
  const [year, month, date] = day.split('-').map(Number)
  const next = new Date(Date.UTC(year, month - 1, date))
  next.setUTCDate(next.getUTCDate() + delta)
  return next.toISOString().slice(0, 10)
}
function rangeOf(key: RangeKey): [string, string] {
  const today = beijingToday()
  if (key === 'today') return [today, today]
  if (key === 'yesterday') {
    const day = shiftDay(today, -1)
    return [day, day]
  }
  if (key === '7') return [shiftDay(today, -6), today]
  if (key === '30') return [shiftDay(today, -29), today]
  if (key === 'month') return [`${today.slice(0, 8)}01`, today]
  return ['', '']
}
const activeRange = computed<RangeKey | ''>(() => {
  const keys: RangeKey[] = ['today', 'yesterday', '7', '30', 'month', 'all']
  return (
    keys.find((key) => {
      const [start, end] = rangeOf(key)
      return dashboardAppliedStart.value === start && dashboardAppliedEnd.value === end
    }) || ''
  )
})
function applyRange(key: RangeKey) {
  const [start, end] = rangeOf(key)
  dashboardStart.value = start
  dashboardEnd.value = end
  applyDashboard()
}
function rateNumber(value: number) {
  return Number.isInteger(value) ? `${value}%` : `${value.toFixed(1)}%`
}
function showRate(value: number) {
  if (value < 0) return '—'
  return rateNumber(value)
}
const settledRate = computed(() => {
  const distributed = Number(summary.value.distributed || 0)
  if (!distributed) return null
  const settled =
    Number(summary.value.customer_approved || 0) + Number(summary.value.customer_rejected || 0)
  return Math.round((settled / distributed) * 1000) / 10
})
const topRejectReason = computed(() => String(summary.value.reject_reasons?.[0]?.reason || ''))
const ordinaryCount = computed(
  () =>
    Number(dashboardApprovedLevelStats.value.B || 0) +
    Number(dashboardApprovedLevelStats.value.C || 0) +
    Number(dashboardApprovedLevelStats.value.D || 0)
)
const ratingCoverage = computed(() => {
  const approved = Number(summary.value.customer_approved || 0)
  if (!approved) return null
  return Math.round((dashboardApprovedLevelTotal.value / approved) * 1000) / 10
})
const reviewSegments = computed(() => {
  const rows = [
    {
      key: 'customer_approved',
      color: '#2f9d71',
      value: Number(summary.value.customer_approved || 0)
    },
    {
      key: 'customer_pending',
      color: '#d5a345',
      value: Number(summary.value.customer_pending || 0)
    },
    {
      key: 'customer_rejected',
      color: '#d45b6a',
      value: Number(summary.value.customer_rejected || 0)
    }
  ]
  if (props.global) {
    rows.push({
      key: 'pending_distribution',
      color: '#8b9cb3',
      value: Number(summary.value.pending_distribution || 0)
    })
  }
  return rows
})
const reviewSegmentTotal = computed(() =>
  reviewSegments.value.reduce((sum, item) => sum + item.value, 0)
)
function reviewWidth(value: number) {
  if (!reviewSegmentTotal.value) return '0%'
  return `${(value / reviewSegmentTotal.value) * 100}%`
}
function openTopReject() {
  if (!topRejectReason.value) {
    openDashboardDetail('customer_rejected')
    return
  }
  openRejectReason({ reason: topRejectReason.value, blank: false })
}
function selectApprovedLevel(level: string) {
  dashboardLevelFilter.value = level
  openDashboardDetail('customer_approved')
}
const distributeBasis = computed(() => dashboardTimeBasis.value === 'distribute')
const accountTotalLabel = computed(() => (distributeBasis.value ? '分发账号' : '提报账号'))
const accountShareLabel = computed(() => (distributeBasis.value ? '占分发' : '占提报'))
const accountCountLabel = computed(() => (distributeBasis.value ? '分发总数' : '提报总数'))
const orgRankTitle = computed(() => {
  const unit = orgFieldLabel(props.global)
  return distributeBasis.value ? `${unit}分发质量` : `${unit}提报质量`
})
function resetDrill() {
  detailStart.value = ''
  detailEnd.value = ''
  detailPlatform.value = ''
  detailCategory.value = ''
  detailReason.value = ''
  detailReasonBlank.value = false
}
function openDashboardDetail(key: string, reporter = '', orgId = 0) {
  resetDrill()
  if (key !== 'customer_approved') dashboardLevelFilter.value = 'ALL'
  dashboardReporter.value = reporter
  dashboardDetailOrgId.value = orgId
  dashboardDetail.value = key
}
function openTrendBucket(bucket: string) {
  resetDrill()
  dashboardLevelFilter.value = 'ALL'
  dashboardReporter.value = ''
  dashboardDetailOrgId.value = 0
  dashboardDetail.value = 'total'
  detailStart.value = bucket
  detailEnd.value = summary.value.trend_bucket === 'week' ? shiftDay(bucket, 6) : bucket
}
function openRejectReason(payload: { reason: string; blank: boolean }) {
  resetDrill()
  dashboardLevelFilter.value = 'ALL'
  dashboardReporter.value = ''
  dashboardDetailOrgId.value = 0
  dashboardDetail.value = 'customer_rejected'
  detailReason.value = payload.reason
  detailReasonBlank.value = payload.blank
}
function openPlatformDetail(name: string) {
  resetDrill()
  dashboardLevelFilter.value = 'ALL'
  dashboardReporter.value = ''
  dashboardDetailOrgId.value = 0
  dashboardDetail.value = 'total'
  detailPlatform.value = name
}
function openCategoryDetail(name: string) {
  resetDrill()
  dashboardLevelFilter.value = 'ALL'
  dashboardReporter.value = ''
  dashboardDetailOrgId.value = 0
  dashboardDetail.value = 'total'
  detailCategory.value = name
}
function openMakerDetail(row: any) {
  openDashboardDetail('total', String(row.reporter || '').trim(), Number(row.org_id || 0))
}
function openOrgAccounts(row: any) {
  openDashboardDetail('total', '', orgIdByName(row.name) || Number(row.org_id || 0))
}
function filterPeopleByOrg(row: any) {
  peopleOrgFilter.value = Number(row.org_id || orgIdByName(row.org_name || row.name) || 0)
  chartTab.value = 'people'
}
function clearPeopleOrgFilter() {
  peopleOrgFilter.value = 0
}

function clearDashboard() {
  dashboardStart.value = ''
  dashboardEnd.value = ''
  dashboardOrg.value = 0
  applyDashboard()
}
function closeDetail() {
  dashboardDetail.value = ''
  dashboardLevelFilter.value = 'ALL'
  dashboardReporter.value = ''
  dashboardDetailOrgId.value = 0
  resetDrill()
}
function onDrawerToggle(open: boolean) {
  if (!open) closeDetail()
}
function onDetailState(state: string) {
  detailPlatform.value = ''
  detailCategory.value = ''
  detailReason.value = ''
  detailReasonBlank.value = false
  if (state !== 'customer_approved') dashboardLevelFilter.value = 'ALL'
  dashboardDetail.value = state
}
const detailOrgId = computed(() => dashboardDetailOrgId.value || dashboardAppliedOrg.value || 0)

function openExportBatches() {
  exportBatchesOpen.value = true
  void loadExportBatches()
}
async function loadExportBatches() {
  exportBatchesLoading.value = true
  try {
    exportBatches.value = await api('/exports')
  } catch (e) {
    ElMessage.error((e as Error).message)
  } finally {
    exportBatchesLoading.value = false
  }
}

async function downloadExportBatch(row: {
  id: number
  created_at: string
  batch_no?: number
  org_name?: string
}) {
  if (downloadingId.value) return
  downloadingId.value = row.id
  try {
    await download(`/exports/${row.id}/file`, exportBatchFilename(maskedBatch(row)))
  } catch (e) {
    ElMessage.error((e as Error).message)
  } finally {
    downloadingId.value = null
  }
}

async function dashboardExport() {
  if (busy.value) return
  busy.value = true
  try {
    if (!exportKey) exportKey = createIdempotencyKey()
    const result = await api(
      '/exports',
      'POST',
      { auto_confirm: true, note: '' },
      exportKey,
      EXPORT_TIMEOUT_MS
    )
    exportKey = ''
    await load(true)
    if (!result.accepted) {
      ElMessage.info(
        result.rejected
          ? `本次 ${result.rejected} 条账号查重未通过，无可导出数据`
          : '暂无终审通过且未导出的账号'
      )
      return
    }
    exportBatchesOpen.value = true
    await loadExportBatches()
    const row = exportBatches.value.find((item) => Number(item.id) === Number(result.id)) || {
      id: result.id,
      created_at: new Date().toISOString(),
      note: ''
    }
    ElMessage.success(
      `已生成 ${exportBatchLabel(maskedBatch(row))}，共 ${result.accepted} 条。丢失后可重新下载`
    )
    await download(`/exports/${result.id}/file`, exportBatchFilename(maskedBatch(row)))
  } catch (e) {
    ElMessage.error((e as Error).message)
  } finally {
    busy.value = false
  }
}

// 预置筛选只在首次进入时应用；之后由用户自己控制。
const day = props.preset?.day
if (day) {
  dashboardTimeBasis.value = 'distribute'
  dashboardStart.value = dashboardEnd.value = day
  dashboardAppliedStart.value = dashboardAppliedEnd.value = day
  dashboardDetail.value = props.preset?.detail || ''
}
appliedBasis.value = dashboardTimeBasis.value
void load()
defineExpose({ refresh: load })
</script>

<template>
  <section class="panel dashboard-filter">
    <div class="dashboard-filter-head">
      <el-icon><Filter /></el-icon>
      <h3>全局筛选</h3>
      <p class="filter-window">
        <el-icon><InfoFilled /></el-icon>
        每日 00:00 至 23:59（当前状态：<em>可查询</em>）
      </p>
    </div>
    <div class="dashboard-filter-bar">
      <div class="dashboard-filter-line">
        <label v-if="global" class="dashboard-time-basis dashboard-org">
          <span>{{ orgFieldLabel(true) }}</span>
          <el-select
            v-model="dashboardOrg"
            :aria-label="orgFieldLabel(true) + '筛选'"
            @change="applyDashboard"
          >
            <el-option :label="allOrgsLabel(true)" :value="0" />
            <el-option
              v-for="o in supplierOrgs"
              :key="o.id"
              :label="aliasOrgName(o.name, organizations, true)"
              :value="o.id"
            />
          </el-select>
        </label>
        <label class="dashboard-range">
          <span>时间</span>
          <el-date-picker
            v-model="dashboardRange"
            type="daterange"
            value-format="YYYY-MM-DD"
            range-separator="至"
            start-placeholder="开始日期"
            end-placeholder="结束日期"
            @change="applyDashboard"
          />
        </label>
        <label class="dashboard-time-basis">
          <span>维度</span>
          <el-select v-model="dashboardTimeBasis" @change="applyDashboard">
            <el-option label="提报时间" value="storage" />
            <el-option label="分发数据时间" value="distribute" />
          </el-select>
        </label>
        <div class="dashboard-shortcuts">
          <el-button :class="{ 'is-range': activeRange === 'today' }" @click="applyRange('today')"
            >今日</el-button
          >
          <el-button
            :class="{ 'is-range': activeRange === 'yesterday' }"
            @click="applyRange('yesterday')"
            >昨日</el-button
          >
          <el-button :class="{ 'is-range': activeRange === '7' }" @click="applyRange('7')"
            >近7天</el-button
          >
          <el-button :class="{ 'is-range': activeRange === '30' }" @click="applyRange('30')"
            >近30天</el-button
          >
          <el-button :class="{ 'is-range': activeRange === 'month' }" @click="applyRange('month')"
            >本月</el-button
          >
          <el-button :class="{ 'is-range': activeRange === 'all' }" @click="applyRange('all')"
            >全部</el-button
          >
        </div>
        <div class="dashboard-filter-actions">
          <el-button :icon="Refresh" :loading="loading" @click="load()">刷新</el-button>
          <el-button @click="clearDashboard()">重置</el-button>
          <el-button
            v-if="global"
            type="success"
            :icon="Download"
            :loading="busy"
            @click="dashboardExport"
            >导出待交付<span v-if="Number(summary.ready)"
              >（{{ count(summary.ready) }}）</span
            ></el-button
          >
          <el-button v-if="global" @click="openExportBatches">导出批次</el-button>
          <el-tooltip
            v-if="global"
            content="导出范围：全部终审通过且尚未导出的账号，不受上方日期和机构筛选影响。括号里的数字是当前筛选下的待导出。已生成的文件可在「导出批次」中重新下载。"
            placement="top"
          >
            <span class="dashboard-export-tip" tabindex="0" aria-label="导出范围说明">
              <el-icon><InfoFilled /></el-icon>
            </span>
          </el-tooltip>
        </div>
      </div>
    </div>
  </section>

  <div class="dashboard-bento">
    <section class="panel bento-card">
      <div class="bento-head">
        <h3>提报流转与入库质量</h3>
        <span v-if="distributeBasis">导入失败仍按提报时间</span>
      </div>
      <div class="bento-hero">
        <button type="button" @click="openDashboardDetail('total')">
          <span>{{ accountTotalLabel }}</span>
          <strong>{{ count(summary.total) }}</strong>
        </button>
        <div class="bento-rate">
          <span>导出率</span>
          <strong>{{ summary.total ? rateNumber(exportRate) : '—' }}</strong>
          <small>{{ count(summary.exported) }} / {{ count(summary.total) }}</small>
        </div>
      </div>
      <div
        class="split-bar"
        role="img"
        :aria-label="dashboardStates.map((item) => item.label + ' ' + item.value).join('，')"
      >
        <i
          v-for="item in dashboardStates"
          :key="item.key"
          :style="{ width: flowWidth(item.key), background: item.color }"
        ></i>
      </div>
      <div class="bento-metrics">
        <button
          v-for="item in dashboardStates"
          :key="item.key"
          type="button"
          class="bento-metric"
          :class="'tone-' + item.key"
          :aria-pressed="dashboardDetail === item.key"
          @click="openDashboardDetail(item.key)"
        >
          <em
            v-if="(item.key === 'pending' || item.key === 'ready') && Number(summary[item.key]) > 0"
            class="todo-badge"
            >待处理</em
          >
          <span>{{ item.label }}</span>
          <strong :style="{ color: item.color }">{{ count(summary[item.key]) }}</strong>
          <small>{{ accountShareLabel }} {{ shareText(summary[item.key], summary.total) }}</small>
        </button>
      </div>
      <div class="bento-foot">
        <button
          v-if="global"
          type="button"
          class="bento-foot-item"
          @click="go('history', { historyStatus: 'ACCEPTED', historyTab: 'records' })"
        >
          <span>有效历史数据</span>
          <strong>{{ summary.history ? count(summary.history.accepted) : '—' }}</strong>
        </button>
        <button type="button" class="bento-foot-item" @click="go('imports')">
          <span>导入失败</span>
          <strong :class="{ 'is-risk': Number(summary.import_failed) > 0 }">{{
            count(summary.import_failed)
          }}</strong>
          <small
            >重复 {{ count(summary.import_duplicate) }} · 异常
            {{ count(summary.import_rejected) }}</small
          >
        </button>
      </div>
    </section>

    <section class="panel bento-card">
      <div class="bento-head">
        <h3>{{ global ? '客户审核表现' : '客户审核结果 · 本机构' }}</h3>
        <el-button v-if="!global" link type="primary" @click="openApprovedAccounts"
          >查看评级账号</el-button
        >
      </div>
      <div class="bento-hero">
        <button type="button" @click="openDashboardDetail('distributed')">
          <span>已分发</span>
          <strong>{{ count(summary.distributed) }}</strong>
        </button>
        <div class="bento-rate" :class="{ 'is-risk': summary.distributed && rejectRate >= 50 }">
          <span>客户通过率</span>
          <strong>{{ summary.distributed ? rateNumber(approveRate) : '—' }}</strong>
          <small v-if="summary.distributed && rejectRate >= 50"
            >不通过 {{ rateNumber(rejectRate) }}</small
          >
        </div>
      </div>
      <div
        class="split-bar"
        role="img"
        :aria-label="reviewSegments.map((item) => item.key + ' ' + item.value).join('，')"
      >
        <i
          v-for="item in reviewSegments"
          :key="item.key"
          :style="{
            width: reviewWidth(item.value),
            background: item.color,
            minWidth: item.value ? '4px' : '0'
          }"
        ></i>
      </div>
      <div class="bento-metrics">
        <button
          type="button"
          class="bento-metric tone-customer_approved"
          :aria-pressed="dashboardDetail === 'customer_approved'"
          @click="openDashboardDetail('customer_approved')"
        >
          <span>客户审核通过</span>
          <strong>{{ count(summary.customer_approved) }}</strong>
          <small>通过率 {{ shareText(summary.customer_approved, summary.distributed) }}</small>
        </button>
        <button
          type="button"
          class="bento-metric tone-customer_pending"
          :aria-pressed="dashboardDetail === 'customer_pending'"
          @click="openDashboardDetail('customer_pending')"
        >
          <em v-if="Number(summary.customer_pending) > 0" class="todo-badge">待跟进</em>
          <span>待客户审核</span>
          <strong>{{ count(summary.customer_pending) }}</strong>
          <small>占已分发 {{ shareText(summary.customer_pending, summary.distributed) }}</small>
        </button>
        <button
          type="button"
          class="bento-metric tone-customer_rejected"
          :class="{ 'is-risk': summary.distributed && rejectRate >= 50 }"
          :aria-pressed="dashboardDetail === 'customer_rejected'"
          @click="openDashboardDetail('customer_rejected')"
        >
          <em v-if="summary.distributed && rejectRate >= 50" class="todo-badge risk">高驳回</em>
          <span>客户审核不通过</span>
          <strong>{{ count(summary.customer_rejected) }}</strong>
          <small>不通过率 {{ shareText(summary.customer_rejected, summary.distributed) }}</small>
        </button>
        <button
          v-if="global"
          type="button"
          class="bento-metric tone-pending_distribution"
          :aria-pressed="dashboardDetail === 'pending_distribution'"
          @click="openDashboardDetail('pending_distribution')"
        >
          <em v-if="Number(summary.pending_distribution) > 0" class="todo-badge">待同步</em>
          <span>待评级</span>
          <strong>{{ count(summary.pending_distribution) }}</strong>
          <small>占已导出 {{ shareText(summary.pending_distribution, summary.exported) }}</small>
        </button>
      </div>
      <div class="bento-foot">
        <div class="bento-foot-item is-static">
          <span>已审结率</span>
          <strong>{{ settledRate == null ? '—' : rateNumber(settledRate) }}</strong>
          <small>通过与不通过占已分发</small>
        </div>
        <button type="button" class="bento-foot-item" @click="openTopReject">
          <span>高频驳回</span>
          <strong class="foot-ellipsis">{{ topRejectReason || '—' }}</strong>
          <small>点击查看该原因的账号</small>
        </button>
      </div>
    </section>

    <section class="panel bento-card">
      <div class="bento-head">
        <h3>账号评级分布</h3>
        <span>审核通过 {{ count(summary.customer_approved) }}</span>
      </div>
      <div class="bento-hero">
        <div>
          <span>S+A 优质号</span>
          <strong class="premium-count">{{ count(premiumCount) }}</strong>
        </div>
        <div class="bento-rate is-good">
          <span>优质占比</span>
          <strong>{{ dashboardApprovedLevelTotal ? rateNumber(premiumRate) : '—' }}</strong>
          <small>占已评级</small>
        </div>
      </div>
      <div v-if="dashboardApprovedLevelTotal" class="split-bar level-stack">
        <i
          v-for="item in levelSegments"
          :key="item.level"
          :style="{
            width: item.percent + '%',
            background: item.color,
            minWidth: item.value ? '4px' : '0'
          }"
          :title="item.level + ' 级 ' + item.value"
        ></i>
      </div>
      <div v-if="dashboardApprovedLevelTotal" class="bento-levels">
        <button
          v-for="lvl in LEVEL_ORDER"
          :key="lvl"
          type="button"
          :class="[
            'level-board-card',
            'lvl-' + lvl,
            { active: dashboardDetail === 'customer_approved' && dashboardLevelFilter === lvl }
          ]"
          @click="selectApprovedLevel(lvl)"
        >
          <span class="level-letter">{{ lvl }} 级</span>
          <strong>{{ count(dashboardApprovedLevelStats[lvl] || 0) }}</strong>
          <small>评级 {{ approvedLevelPercent(lvl) }}%</small>
          <small>分发 {{ shareText(dashboardApprovedLevelStats[lvl], summary.distributed) }}</small>
        </button>
      </div>
      <p v-else class="dashboard-level-board-empty">暂无评级数据。上传评级表并同步后显示各级数量</p>
      <div class="bento-foot">
        <div class="bento-foot-item is-static">
          <span>评级覆盖率</span>
          <strong>{{ ratingCoverage == null ? '—' : rateNumber(ratingCoverage) }}</strong>
          <small>已评级 {{ count(dashboardApprovedLevelTotal) }}</small>
        </div>
        <button
          type="button"
          class="bento-foot-item"
          @click="openDashboardDetail('customer_approved')"
        >
          <span>B+C+D 普通号</span>
          <strong>{{ count(ordinaryCount) }}</strong>
          <small>点击查看已通过账号</small>
        </button>
      </div>
    </section>
  </div>

  <div class="dashboard-chart-tabs" role="tablist" aria-label="看板图表">
    <button
      type="button"
      role="tab"
      :aria-selected="chartTab === 'overview'"
      :class="{ active: chartTab === 'overview' }"
      @click="chartTab = 'overview'"
    >
      概览
    </button>
    <button
      type="button"
      role="tab"
      :aria-selected="chartTab === 'orgs'"
      :class="{ active: chartTab === 'orgs' }"
      @click="chartTab = 'orgs'"
    >
      机构质量
    </button>
    <button
      type="button"
      role="tab"
      :aria-selected="chartTab === 'people'"
      :class="{ active: chartTab === 'people' }"
      @click="chartTab = 'people'"
    >
      人员人效
    </button>
  </div>

  <DashboardCharts
    v-if="chartTab === 'overview'"
    :trend="summary.daily_trend || []"
    :trend-bucket="summary.trend_bucket || 'day'"
    :trend-caption="trendCaption"
    :total-label="accountTotalLabel"
    :reasons="summary.reject_reasons || []"
    :reject-blank="Number(summary.reject_reason_blank || 0)"
    :platforms="summary.platform_stats || []"
    :categories="summary.category_stats || []"
    :funnel="dashboardFunnelRates"
    :bottleneck="funnelBottleneck"
    @trend="openTrendBucket"
    @reason="openRejectReason"
    @platform="openPlatformDetail"
    @category="openCategoryDetail"
  />

  <section v-else-if="chartTab === 'orgs' && global" class="panel org-compare-panel">
    <div class="panel-heading">
      <div>
        <h3>{{ orgRankTitle }}</h3>
        <span>通过率前三且已分发不少于 10 条标为优质，驳回率达到 50% 标为高驳回</span>
      </div>
      <el-input
        v-model="orgKeyword"
        class="board-search"
        clearable
        placeholder="搜索机构"
        aria-label="搜索机构"
      />
    </div>
    <el-table
      v-if="orgTableRows.length"
      :data="orgTableRows"
      stripe
      class="org-compare-table"
      :default-sort="{ prop: 'total', order: 'descending' }"
      @sort-change="onOrgSort"
      @row-click="openOrgAccounts"
    >
      <el-table-column :label="orgFieldLabel(true)" min-width="140">
        <template #default="{ row }">
          <span>{{ aliasOrgName(row.name, organizations, true) }}</span>
          <el-tag v-if="orgMark(row) === 'good'" size="small" type="success" class="org-mark"
            >优质</el-tag
          >
          <el-tag v-else-if="orgMark(row) === 'risk'" size="small" type="danger" class="org-mark"
            >高驳回</el-tag
          >
        </template>
      </el-table-column>
      <el-table-column
        prop="total"
        :label="accountCountLabel"
        align="right"
        width="110"
        sortable="custom"
      />
      <el-table-column
        prop="distributed"
        label="已分发"
        align="right"
        width="100"
        sortable="custom"
      />
      <el-table-column
        prop="customer_approved"
        label="客户通过"
        align="right"
        width="110"
        sortable="custom"
      />
      <el-table-column
        prop="approve_rate"
        label="通过率"
        align="right"
        width="100"
        sortable="custom"
      >
        <template #default="{ row }">{{ showRate(row.approve_rate) }}</template>
      </el-table-column>
      <el-table-column prop="customer_sa" label="S+A" align="right" width="90" sortable="custom" />
      <el-table-column prop="sa_rate" label="优质率" align="right" width="100" sortable="custom">
        <template #default="{ row }">{{ showRate(row.sa_rate) }}</template>
      </el-table-column>
      <el-table-column
        prop="reject_rate"
        label="驳回率"
        align="right"
        width="100"
        sortable="custom"
      >
        <template #default="{ row }">
          <b :class="{ 'is-risk': row.reject_rate >= 50 }">{{ showRate(row.reject_rate) }}</b>
        </template>
      </el-table-column>
      <el-table-column
        prop="import_failed"
        label="导入失败"
        align="right"
        width="110"
        sortable="custom"
      >
        <template #default="{ row }">
          <b :class="{ 'import-failure-count': Number(row.import_failed) > 0 }">{{
            count(row.import_failed)
          }}</b>
        </template>
      </el-table-column>
      <el-table-column label="操作" width="88" fixed="right">
        <template #default="{ row }">
          <el-button link type="primary" @click.stop="openOrgAccounts(row)">明细</el-button>
        </template>
      </el-table-column>
    </el-table>
    <el-empty v-else description="没有符合条件的机构" :image-size="70" />
  </section>

  <section v-else-if="chartTab === 'orgs'" class="panel org-calibration-summary">
    <div class="panel-heading">
      <h3>{{ orgCalibrationSummary?.name || '本机构' }} · 本机构概况</h3>
      <span>客户审核与{{ distributeBasis ? '分发' : '提报' }}汇总</span>
    </div>
    <div v-if="orgCalibrationSummary" class="org-summary-grid">
      <article>
        <span>{{ accountCountLabel }}</span
        ><strong>{{ count(orgCalibrationSummary.total) }}</strong>
      </article>
      <article>
        <span>已分发</span><strong>{{ count(orgCalibrationSummary.distributed) }}</strong>
      </article>
      <article>
        <span>客户通过</span>
        <strong class="text-green">{{ count(orgCalibrationSummary.customer_approved) }}</strong>
      </article>
      <article>
        <span>待客户审核</span><strong>{{ count(orgCalibrationSummary.customer_pending) }}</strong>
      </article>
      <article>
        <span>客户不通过</span>
        <strong class="text-red">{{ count(orgCalibrationSummary.customer_rejected) }}</strong>
      </article>
      <article>
        <span>S+A 优质</span><strong>{{ count(orgCalibrationSummary.customer_sa) }}</strong>
      </article>
    </div>
    <el-table
      v-if="summary.groups?.length"
      :data="summary.groups"
      stripe
      empty-text="暂无分组数据"
      class="org-group-table"
    >
      <el-table-column prop="name" label="分组" min-width="140" />
      <el-table-column prop="total" :label="accountCountLabel" align="right" />
      <el-table-column prop="distributed" label="已分发" align="right" />
      <el-table-column prop="customer_approved" label="客户通过" align="right" />
      <el-table-column prop="customer_pending" label="待审核" align="right" />
      <el-table-column prop="customer_rejected" label="客户不通过" align="right" />
    </el-table>
    <el-empty v-else-if="!orgCalibrationSummary" description="暂无本机构数据" :image-size="70" />
  </section>

  <section v-else class="panel people-board">
    <div class="panel-heading people-board-head">
      <div>
        <h3>机构与个人制作人效</h3>
        <span>{{ peopleRangeLabel }} · 按提报时间统计</span>
      </div>
      <div class="people-board-actions">
        <el-input
          v-model="peopleKeyword"
          class="board-search"
          clearable
          placeholder="搜索制作者 / 分组"
          aria-label="搜索制作者"
        />
        <el-button-group>
          <el-button
            :type="!includeOrgReporter ? 'primary' : 'default'"
            @click="includeOrgReporter = false"
            >仅个人制作者</el-button
          >
          <el-button
            :type="includeOrgReporter ? 'primary' : 'default'"
            @click="includeOrgReporter = true"
            >含机构统报</el-button
          >
        </el-button-group>
        <el-button-group class="people-limit">
          <el-button :type="makerLimit === '10' ? 'primary' : 'default'" @click="makerLimit = '10'"
            >Top10</el-button
          >
          <el-button :type="makerLimit === '50' ? 'primary' : 'default'" @click="makerLimit = '50'"
            >Top50</el-button
          >
          <el-button
            :type="makerLimit === 'all' ? 'primary' : 'default'"
            @click="makerLimit = 'all'"
            >全部</el-button
          >
        </el-button-group>
      </div>
    </div>
    <div class="people-summary-grid">
      <article>
        <span>实际制作人数</span><strong>{{ count(peopleStats.people) }}</strong>
      </article>
      <article>
        <span>个人平均人效</span><strong>{{ formatAvg(peopleStats.avg) }}</strong>
      </article>
      <article>
        <span>个人最高人效</span><strong>{{ count(peopleStats.max) }}</strong>
      </article>
      <article>
        <span>机构统报未拆分</span><strong>{{ count(peopleStats.orgNamed) }}</strong>
      </article>
    </div>
    <div v-if="global && orgMakers.length" class="people-org-block">
      <div class="people-block-head">
        <h4>机构人效汇总</h4>
        <el-button v-if="peopleOrgFilter" link type="primary" @click="clearPeopleOrgFilter"
          >清除机构筛选</el-button
        >
      </div>
      <el-table
        :data="orgMakers"
        stripe
        size="small"
        class="org-makers-table"
        @row-click="filterPeopleByOrg"
      >
        <el-table-column :label="orgFieldLabel(true)" min-width="120">
          <template #default="{ row }">{{
            aliasOrgName(row.org_name, organizations, true)
          }}</template>
        </el-table-column>
        <el-table-column prop="people" label="制作人数" align="right" width="88" />
        <el-table-column prop="personal_total" label="个人总产量" align="right" width="100" />
        <el-table-column prop="avg_output" label="人均" align="right" width="72" />
        <el-table-column prop="max_output" label="最高人效" align="right" width="88" />
        <el-table-column prop="top_reporter" label="销冠" min-width="88" show-overflow-tooltip />
        <el-table-column prop="org_named_total" label="机构统报" align="right" width="88" />
      </el-table>
    </div>
    <div class="people-rank-block">
      <div class="people-block-head">
        <h4>个人产量排行</h4>
        <span v-if="peopleOrgFilter">已按机构筛选</span>
      </div>
      <el-table
        v-if="visibleMakers.length"
        :data="visibleMakers"
        stripe
        class="maker-rank-table"
        :default-sort="{ prop: 'total', order: 'descending' }"
        @sort-change="onPeopleSort"
      >
        <el-table-column label="排名" width="64" align="center">
          <template #default="{ $index }">
            <span :class="['rank-badge', 'rank-' + ($index + 1)]">{{ $index + 1 }}</span>
          </template>
        </el-table-column>
        <el-table-column label="制作者" min-width="140" show-overflow-tooltip>
          <template #default="{ row }">{{ makerLabel(row) }}</template>
        </el-table-column>
        <el-table-column
          v-if="global"
          :label="orgFieldLabel(true)"
          min-width="100"
          show-overflow-tooltip
        >
          <template #default="{ row }">{{
            aliasOrgName(row.org_name, organizations, true)
          }}</template>
        </el-table-column>
        <el-table-column label="分组" min-width="100" show-overflow-tooltip>
          <template #default="{ row }">{{ row.group_names || '—' }}</template>
        </el-table-column>
        <el-table-column prop="total" label="产量" min-width="200" sortable="custom">
          <template #default="{ row }">
            <div class="maker-output-cell">
              <el-progress
                :percentage="(Number(row.total) / makerBarMax) * 100"
                :show-text="false"
                :stroke-width="8"
                color="#2f9d71"
              />
              <b>{{ count(row.total) }}</b>
            </div>
          </template>
        </el-table-column>
        <el-table-column
          prop="exported"
          label="已导出"
          align="right"
          width="100"
          sortable="custom"
        />
        <el-table-column
          prop="customer_approved"
          label="客户通过"
          align="right"
          width="110"
          sortable="custom"
        />
        <el-table-column
          prop="approve_rate"
          label="通过率"
          align="right"
          width="100"
          sortable="custom"
        >
          <template #default="{ row }">{{ showRate(row.approve_rate) }}</template>
        </el-table-column>
        <el-table-column label="操作" width="88" fixed="right">
          <template #default="{ row }">
            <el-button link type="primary" @click="openMakerDetail(row)">明细</el-button>
          </template>
        </el-table-column>
      </el-table>
      <el-empty v-else description="该时段还没有带提报人的账号" :image-size="70" />
    </div>
  </section>

  <el-drawer
    :model-value="!!dashboardDetail"
    title="数据明细"
    direction="rtl"
    size="min(1280px, 92vw)"
    append-to-body
    class="dashboard-detail-drawer"
    @update:model-value="onDrawerToggle"
  >
    <DashboardDetails
      v-if="dashboardDetail"
      drawer
      :global="global"
      :snapshot="summary"
      :state="dashboardDetail"
      :start="detailRangeStart"
      :end="detailRangeEnd"
      :time-basis="dashboardTimeBasis"
      :org-id="detailOrgId"
      :organizations="organizations"
      :level-filter="dashboardDetail === 'customer_approved' ? dashboardLevelFilter : 'ALL'"
      :reporter="dashboardReporter"
      :platform="detailPlatform"
      :category="detailCategory"
      :reject-reason="detailReason"
      :reject-blank="detailReasonBlank"
      @state-change="onDetailState"
      @rating-saved="load(true)"
      @close="closeDetail()"
    />
  </el-drawer>

  <el-dialog
    v-if="global"
    v-model="exportBatchesOpen"
    title="导出批次"
    width="680px"
    append-to-body
  >
    <p class="dashboard-batch-hint">按「机构-日期-批次」分辨。表格丢失后，点对应行重新下载。</p>
    <el-table
      v-loading="exportBatchesLoading"
      :data="exportBatches"
      empty-text="暂无导出批次"
      max-height="420"
    >
      <el-table-column label="机构-日期-批次" min-width="360">
        <template #default="{ row }">{{ exportBatchLabel(maskedBatch(row)) }}</template>
      </el-table-column>
      <el-table-column prop="accepted" label="导出条数" width="110" />
      <el-table-column label="操作" width="120" fixed="right">
        <template #default="{ row }">
          <el-button
            link
            type="primary"
            :disabled="!row.accepted"
            :loading="downloadingId === row.id"
            @click="downloadExportBatch(row)"
          >
            重新下载
          </el-button>
        </template>
      </el-table-column>
    </el-table>
  </el-dialog>
</template>
