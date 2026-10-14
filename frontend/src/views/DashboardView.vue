<script setup lang="ts">
import { computed, defineAsyncComponent, nextTick, ref } from 'vue'
import { ElMessage } from '../plugins/element'
import {
  Calendar,
  Clock,
  Download,
  Filter,
  InfoFilled,
  OfficeBuilding,
  Search
} from '@element-plus/icons-vue'
import { api, createIdempotencyKey, download, EXPORT_TIMEOUT_MS } from '../api'
import { useDashboardMetrics } from '../composables/useDashboardMetrics'
import { RATING_LEVELS } from '../constants/rating'
import { count, exportBatchFilename, exportBatchLabel } from '../utils/format'
import { aliasOrgName, allOrgsLabel, orgFieldLabel } from '../utils/orgAlias'
import type { NavPreset } from '../types/navigation'

const DashboardDetails = defineAsyncComponent(() => import('../components/DashboardDetails.vue'))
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
const chartTab = ref<'overview' | 'orgs' | 'people' | 'details'>('overview')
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
  ring: dashboardRing,
  distributionStates: visibleDistributionStates,
  approvedLevelStats: dashboardApprovedLevelStats,
  approvedLevelTotal: dashboardApprovedLevelTotal,
  approvedLevelPercent,
  calibrationLegend: dashboardCalibrationLegend,
  calibrationRing: dashboardCalibrationRing,
  calibrationTotal: dashboardCalibrationTotal,
  orgCalibrationSummary,
  topOrganizations: dashboardOrganizations,
  funnelRates: dashboardFunnelRates
} = useDashboardMetrics(
  summary,
  computed(() => props.global)
)

const supplierOrgs = computed(() => props.organizations.filter((o) => o.kind === 'SUPPLIER'))
const appliedOrgName = computed(() => {
  const name = supplierOrgs.value.find((o) => o.id === dashboardAppliedOrg.value)?.name
  return name ? aliasOrgName(name, props.organizations, props.global) : allOrgsLabel(props.global)
})
const makers = computed(() => summary.value.makers || [])
const orgMakers = computed(() => summary.value.org_makers || [])
const makersFiltered = computed(() => {
  let list = makers.value as any[]
  if (!includeOrgReporter.value) list = list.filter((m) => !m.is_org_reporter)
  if (peopleOrgFilter.value) list = list.filter((m) => Number(m.org_id) === peopleOrgFilter.value)
  return list
})
const visibleMakers = computed(() => {
  const list = makersFiltered.value
  if (makerLimit.value === '10') return list.slice(0, 10)
  if (makerLimit.value === '50') return list.slice(0, 50)
  return list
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
function makerApproveRate(row: any) {
  const distributed = Number(row.distributed || 0)
  if (!distributed) return '—'
  return `${Math.round((Number(row.customer_approved || 0) / distributed) * 100)}%`
}
function orgApproveRate(row: any) {
  const distributed = Number(row.distributed || 0)
  if (!distributed) return 0
  return Math.round((Number(row.customer_approved || 0) / distributed) * 100)
}
function orgIdByName(name: string) {
  return supplierOrgs.value.find((o) => o.name === name)?.id || 0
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
  dashboardAppliedStart.value = dashboardStart.value
  dashboardAppliedEnd.value = dashboardEnd.value
  dashboardAppliedOrg.value = props.global ? dashboardOrg.value : 0
  void load()
}
function dashboardQuick(days: number) {
  const today = new Date(Date.now() + 8 * 3600000)
  dashboardEnd.value = today.toISOString().slice(0, 10)
  today.setUTCDate(today.getUTCDate() - days + 1)
  dashboardStart.value = today.toISOString().slice(0, 10)
  applyDashboard()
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
  return props.global
    ? distributeBasis.value
      ? `${unit}分发排行 · Top 10`
      : `${unit}提报排行 · Top 10`
    : distributeBasis.value
      ? '本机构分发概况'
      : '本机构提报概况'
})
function scrollToDashboardDetails() {
  void nextTick(() => {
    document
      .querySelector('.dashboard-details')
      ?.scrollIntoView({ behavior: 'smooth', block: 'start' })
  })
}
function openDashboardDetail(key: string, reporter = '', orgId = 0) {
  if (key !== 'customer_approved') dashboardLevelFilter.value = 'ALL'
  dashboardReporter.value = reporter
  dashboardDetailOrgId.value = orgId
  dashboardDetail.value = key
  scrollToDashboardDetails()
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
}
const detailOrgId = computed(() => dashboardDetailOrgId.value || dashboardAppliedOrg.value || 0)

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
      <div class="filter-pills">
        <span>
          <el-icon><Clock /></el-icon>
          时间：{{
            dashboardAppliedStart || dashboardAppliedEnd
              ? (dashboardAppliedStart || '不限') + ' 至 ' + (dashboardAppliedEnd || '不限')
              : '不限'
          }}
        </span>
        <span>
          <el-icon><Filter /></el-icon>
          维度：{{ distributeBasis ? '分发数据时间' : '提报时间' }}
        </span>
        <span v-if="global">
          <el-icon><OfficeBuilding /></el-icon>
          {{ orgFieldLabel(true) }}：{{ appliedOrgName }}
        </span>
      </div>
    </div>
    <div class="dashboard-filter-bar">
      <label v-if="global" class="dashboard-time-basis dashboard-org">
        <span>{{ orgFieldLabel(true) }}</span>
        <el-select v-model="dashboardOrg" :aria-label="orgFieldLabel(true) + '筛选'">
          <el-option :label="allOrgsLabel(true)" :value="0" />
          <el-option
            v-for="o in supplierOrgs"
            :key="o.id"
            :label="aliasOrgName(o.name, organizations, true)"
            :value="o.id"
          />
        </el-select>
      </label>
      <div class="dashboard-filter-line">
        <label class="dashboard-range">
          <span>时间</span>
          <el-date-picker
            v-model="dashboardRange"
            type="daterange"
            value-format="YYYY-MM-DD"
            range-separator="至"
            start-placeholder="开始日期"
            end-placeholder="结束日期"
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
          <el-button :icon="Calendar" @click="dashboardQuick(1)">当日</el-button>
          <el-button @click="dashboardQuick(2)">近一天</el-button>
          <el-button @click="dashboardQuick(7)">近7天</el-button>
          <el-button @click="dashboardQuick(30)">近30天</el-button>
        </div>
        <div class="dashboard-filter-actions">
          <el-button type="primary" :icon="Search" :loading="loading" @click="applyDashboard"
            >应用筛选</el-button
          >
          <el-button @click="clearDashboard()">清空</el-button>
          <el-button
            v-if="global"
            type="success"
            :icon="Download"
            :loading="busy"
            @click="dashboardExport"
            >导出结果</el-button
          >
          <el-tooltip
            v-if="global"
            content="导出范围：全部终审通过且尚未导出的账号，不受上方日期和机构筛选影响。已生成的文件保留在「导出批次」中，丢失后可重新下载。"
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
  <section class="panel dashboard-metric-panel">
    <div class="dashboard-panel-head">
      <h3>提报流转与数据质量</h3>
      <span v-if="distributeBasis" class="section-note">导入失败按提报时间，不随分发日</span>
    </div>
    <div class="dashboard-kpis dashboard-core-kpis">
      <article
        v-for="m in [
          { key: 'total', label: accountTotalLabel, color: '#31435f' },
          ...dashboardStates
        ]"
        :key="m.key"
        :class="['kpi-metric', 'kpi-metric-' + m.key]"
        role="button"
        tabindex="0"
        :aria-pressed="dashboardDetail === m.key"
        @click="openDashboardDetail(m.key)"
        @keydown.enter="openDashboardDetail(m.key)"
        @keydown.space.prevent="openDashboardDetail(m.key)"
      >
        <span>{{ m.label }}</span
        ><strong :style="{ color: m.color }">{{ count(summary[m.key]) }}</strong>
        <small v-if="m.key !== 'total'"
          >{{ accountShareLabel }} {{ shareText(summary[m.key], summary.total) }}</small
        >
      </article>
    </div>
    <div class="dashboard-quality-strip">
      <button
        v-if="global"
        type="button"
        class="quality-item history"
        title="查看全部有效历史记录，可在查重库继续筛选"
        @click="go('history', { historyStatus: 'ACCEPTED', historyTab: 'records' })"
      >
        <span>有效历史数据</span>
        <strong>{{ summary.history ? count(summary.history.accepted) : '—' }}</strong>
      </button>
      <button
        type="button"
        class="quality-item failed"
        title="重复和异常的导入行没有入库，可在导入/导出中下载明细"
        @click="go('imports')"
      >
        <span>导入失败</span>
        <strong>{{ count(summary.import_failed) }}</strong>
        <small
          >重复 {{ count(summary.import_duplicate) }} · 异常
          {{ count(summary.import_rejected) }}</small
        >
      </button>
    </div>
  </section>
  <section class="panel dashboard-metric-panel dashboard-distribution-section">
    <div class="dashboard-panel-head">
      <h3>{{ global ? '客户审核与评级分布' : '客户审核结果 · 本机构' }}</h3>
      <span v-if="!global" class="section-note">查看本机构账号的客户审核与评级结果</span>
      <div v-if="!global" class="dashboard-distribution-actions">
        <el-button type="primary" plain size="small" @click="openApprovedAccounts"
          >前往工作台查看评级账号</el-button
        >
      </div>
    </div>
    <div class="dashboard-kpis dashboard-distribution-kpis" :class="{ 'is-global': global }">
      <article
        v-for="m in visibleDistributionStates"
        :key="m.key"
        :class="['kpi-metric', 'kpi-metric-' + m.key]"
        role="button"
        tabindex="0"
        :aria-pressed="dashboardDetail === m.key"
        @click="openDashboardDetail(m.key)"
        @keydown.enter="openDashboardDetail(m.key)"
        @keydown.space.prevent="openDashboardDetail(m.key)"
      >
        <span>{{ m.label }}</span
        ><strong :style="{ color: m.color }">{{ count(m.value) }}</strong>
        <small v-if="m.key === 'customer_approved'"
          >通过率 {{ shareText(m.value, summary.distributed) }}</small
        >
        <small v-else-if="m.key === 'customer_pending'"
          >占已分发 {{ shareText(m.value, summary.distributed) }}</small
        >
        <small v-else-if="m.key === 'customer_rejected'"
          >不通过率 {{ shareText(m.value, summary.distributed) }}</small
        >
        <small v-else>占已导出 {{ shareText(m.value, summary.exported) }}</small>
      </article>
    </div>
    <div class="dashboard-level-board dashboard-level-board-always">
      <div class="dashboard-level-board-head">
        <h4>账号评级分布（S–D）</h4>
        <span
          >审核通过 {{ count(summary.customer_approved) }} 个 · 已评级
          {{ count(dashboardApprovedLevelTotal) }} 个</span
        >
      </div>
      <div v-if="dashboardApprovedLevelTotal" class="dashboard-level-board-grid">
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
          <span class="level-letter">{{ lvl }} 级</span
          ><strong>{{ count(dashboardApprovedLevelStats[lvl] || 0) }}</strong
          ><small>{{ approvedLevelPercent(lvl) }}%</small>
        </button>
      </div>
      <p v-else class="dashboard-level-board-empty">
        暂无评级数据，上传评级表并同步后显示各级别账号数量
      </p>
      <button
        v-if="dashboardLevelFilter !== 'ALL'"
        type="button"
        class="level-board-clear"
        @click="dashboardLevelFilter = 'ALL'"
      >
        查看全部等级
      </button>
    </div>
  </section>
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
      机构分布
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
    <button
      type="button"
      role="tab"
      :aria-selected="chartTab === 'details'"
      :class="{ active: chartTab === 'details' }"
      @click="chartTab = 'details'"
    >
      {{ global ? '数据明细' : '本机构概况' }}
    </button>
  </div>
  <div v-if="chartTab === 'overview'" class="dashboard-charts">
    <section class="panel">
      <h3>账号状态分布</h3>
      <div class="dashboard-ring-layout">
        <div
          class="dashboard-ring"
          :style="{ background: dashboardRing }"
          role="img"
          :aria-label="dashboardStates.map((s) => s.label + ' ' + s.value + ' 条').join('，')"
        >
          <div>
            <strong>{{ count(summary.total) }}</strong
            ><span>{{
              summary.total ? accountTotalLabel : distributeBasis ? '暂无分发数据' : '暂无提报数据'
            }}</span>
          </div>
        </div>
        <ul class="dashboard-legend">
          <li v-for="s in dashboardStates" :key="s.key" :class="{ 'is-zero': !Number(s.value) }">
            <i :style="{ background: s.color }"></i><span>{{ s.label }}</span
            ><b>{{ count(s.value) }}</b
            ><em>{{ shareText(s.value, summary.total) }}</em>
          </li>
        </ul>
      </div>
    </section>
    <section class="panel">
      <h3>{{ global ? '校准状态分布' : '本机构校准概况' }}</h3>
      <div class="dashboard-ring-layout">
        <div
          class="dashboard-ring dashboard-calibration-ring"
          :style="{ background: dashboardCalibrationRing }"
          role="img"
          :aria-label="
            dashboardCalibrationLegend.map((s) => s.label + ' ' + s.value + ' 条').join('，')
          "
        >
          <div>
            <strong>{{ count(dashboardCalibrationTotal) }}</strong
            ><span>{{ dashboardCalibrationTotal ? '已分发账号' : '暂无校准' }}</span>
          </div>
        </div>
        <ul class="dashboard-legend">
          <li
            v-for="s in dashboardCalibrationLegend"
            :key="s.key"
            :class="{ 'is-zero': !Number(s.value) }"
          >
            <i :style="{ background: s.color }"></i><span>{{ s.label }}</span
            ><b>{{ count(s.value) }}</b
            ><em>{{ shareText(s.value, dashboardCalibrationTotal) }}</em>
          </li>
        </ul>
      </div>
      <p v-if="!dashboardCalibrationTotal && global" class="dashboard-calibration-hint">
        暂无校准数据。请前往「历史数据管理 → 账号评级数据校准」上传客户评级表。
      </p>
    </section>
    <section class="panel dashboard-funnel-panel">
      <h3>全链路转化</h3>
      <div class="dashboard-funnel-list">
        <div v-for="f in dashboardFunnelRates" :key="f.key" class="dashboard-funnel-item">
          <div class="dashboard-funnel-meta">
            <span>{{ f.label }}</span>
            <b>{{ f.value }}%</b>
            <em>{{ count(f.part) }} / {{ count(f.whole) }}</em>
          </div>
          <el-progress
            :percentage="f.value"
            :show-text="false"
            :stroke-width="10"
            color="#5b8def"
          />
        </div>
      </div>
    </section>
  </div>
  <section v-else-if="chartTab === 'orgs'" class="panel org-compare-panel">
    <h3>{{ orgRankTitle }}</h3>
    <el-table
      v-if="dashboardOrganizations.length"
      :data="dashboardOrganizations"
      stripe
      class="org-compare-table"
      @row-click="openOrgAccounts"
    >
      <el-table-column :label="orgFieldLabel(global)" min-width="140">
        <template #default="{ row }">
          {{ global ? aliasOrgName(row.name, organizations, true) : row.name }}
        </template>
      </el-table-column>
      <el-table-column prop="total" :label="accountCountLabel" align="right" width="110" />
      <el-table-column prop="distributed" label="已分发" align="right" width="100" />
      <el-table-column prop="customer_approved" label="客户通过" align="right" width="100" />
      <el-table-column label="通过率" min-width="180">
        <template #default="{ row }">
          <div class="org-rate-cell">
            <el-progress
              :percentage="orgApproveRate(row)"
              :show-text="false"
              :stroke-width="8"
              color="#2f9d71"
            />
            <span>{{ orgApproveRate(row) }}%</span>
          </div>
        </template>
      </el-table-column>
      <el-table-column label="操作" width="88" fixed="right">
        <template #default="{ row }">
          <el-button link type="primary" @click.stop="openOrgAccounts(row)">明细</el-button>
        </template>
      </el-table-column>
    </el-table>
    <el-empty v-else description="供应商提报后将在此展示排行" :image-size="70" />
  </section>
  <section v-else-if="chartTab === 'people'" class="panel people-board">
    <div class="panel-heading people-board-head">
      <div>
        <h3>机构与个人制作人效</h3>
        <span>{{ peopleRangeLabel }} · 按提报时间统计</span>
      </div>
      <div class="people-board-actions">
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
      <el-table v-if="visibleMakers.length" :data="visibleMakers" stripe class="maker-rank-table">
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
        <el-table-column label="产量" min-width="200">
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
        <el-table-column prop="exported" label="已导出" align="right" width="88" />
        <el-table-column label="客户通过" align="right" width="100">
          <template #default="{ row }"
            >{{ count(row.customer_approved) }} · {{ makerApproveRate(row) }}</template
          >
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
  <section v-else-if="chartTab === 'details' && global" class="panel">
    <div class="panel-heading">
      <h3>机构数据明细</h3>
      <span>全部机构</span>
    </div>
    <el-table :data="summary.organizations" stripe empty-text="暂无机构数据"
      ><el-table-column label="机构" min-width="180"
        ><template #default="{ row }">{{
          aliasOrgName(row.name, organizations, true)
        }}</template></el-table-column
      ><el-table-column prop="total" :label="accountCountLabel" align="right" /><el-table-column
        prop="pending"
        label="待终审"
        align="right"
      /><el-table-column prop="ready" label="待导出" align="right" /><el-table-column
        prop="exported"
        label="已导出"
        align="right"
      /><el-table-column prop="rejected" label="未通过" align="right" /><el-table-column
        prop="distributed"
        label="已分发"
        align="right"
      /><el-table-column prop="customer_approved" label="客户通过" align="right" /><el-table-column
        prop="customer_pending"
        label="待审核"
        align="right"
      /><el-table-column prop="customer_rejected" label="客户不通过" align="right" />
      <el-table-column prop="pending_distribution" label="待评级" align="right" /><el-table-column
        label="导入失败"
        min-width="128"
        align="right"
        ><template #header
          ><span class="failure-col-head"
            >导入失败<em v-if="distributeBasis">按提报时间</em></span
          ></template
        ><template #default="{ row }"
          ><b :class="{ 'import-failure-count': Number(row.import_failed) > 0 }">{{
            count(row.import_failed)
          }}</b></template
        ></el-table-column
      ></el-table
    >
  </section>
  <section
    v-else-if="chartTab === 'details' && orgCalibrationSummary"
    class="panel org-calibration-summary"
  >
    <div class="panel-heading">
      <h3>{{ orgCalibrationSummary.name }} · 本机构概况</h3>
      <span>客户审核与{{ distributeBasis ? '分发' : '提报' }}汇总</span>
    </div>
    <div class="org-summary-grid">
      <article>
        <span>{{ accountCountLabel }}</span
        ><strong>{{ count(orgCalibrationSummary.total) }}</strong>
      </article>
      <article>
        <span>已分发</span><strong>{{ count(orgCalibrationSummary.distributed) }}</strong>
      </article>
      <article>
        <span>客户通过</span>
        ><strong class="text-green">{{ count(orgCalibrationSummary.customer_approved) }}</strong>
      </article>
      <article>
        <span>待客户审核</span><strong>{{ count(orgCalibrationSummary.customer_pending) }}</strong>
      </article>
      <article>
        <span>客户不通过</span
        ><strong class="text-red">{{ count(orgCalibrationSummary.customer_rejected) }}</strong>
      </article>
      <article>
        <span>待终审</span><strong>{{ count(orgCalibrationSummary.pending) }}</strong>
      </article>
      <article>
        <span>已导出</span><strong>{{ count(orgCalibrationSummary.exported) }}</strong>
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
  </section>
  <section v-else-if="chartTab === 'details'" class="panel">
    <el-empty description="暂无本机构数据" :image-size="70" />
  </section>
  <DashboardDetails
    :global="global"
    v-if="dashboardDetail"
    :snapshot="summary"
    :state="dashboardDetail"
    :start="dashboardAppliedStart"
    :end="dashboardAppliedEnd"
    :time-basis="dashboardTimeBasis"
    :org-id="detailOrgId"
    :organizations="organizations"
    :level-filter="dashboardDetail === 'customer_approved' ? dashboardLevelFilter : 'ALL'"
    :reporter="dashboardReporter"
    @state-change="dashboardDetail = $event"
    @rating-saved="load(true)"
    @close="closeDetail()"
  />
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
