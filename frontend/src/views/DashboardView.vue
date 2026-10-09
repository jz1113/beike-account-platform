<script setup lang="ts">
import { computed, defineAsyncComponent, ref } from 'vue'
import { ElMessage } from 'element-plus'
import { Download } from '@element-plus/icons-vue'
import { api, createIdempotencyKey, download } from '../api'
import { useDashboardMetrics } from '../composables/useDashboardMetrics'
import { RATING_LEVELS } from '../constants/rating'
import { count } from '../utils/format'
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
const dashboardTimeBasis = ref<'storage' | 'distribute'>('distribute')
const dashboardExportId = ref<number | null>(null)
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
  topOrganizations: dashboardOrganizations
} = useDashboardMetrics(
  summary,
  computed(() => props.global)
)

const go = (page: string, preset: NavPreset = {}) => emit('navigate', page, preset)
const openApprovedAccounts = () => go('accounts', { accountViewFilter: 'customer_approved' })

async function load(silent = false) {
  const request = ++requestNumber
  if (!silent) loading.value = true
  try {
    const query = new URLSearchParams({
      start_date: dashboardAppliedStart.value,
      end_date: dashboardAppliedEnd.value,
      time_basis: dashboardTimeBasis.value
    })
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
  if (dashboardDetail.value !== 'customer_approved') dashboardDetail.value = 'customer_approved'
}
const distributionStateKeys = new Set([
  'pending_distribution',
  'distributed',
  'customer_approved',
  'customer_rejected'
])
function openDashboardDetail(key: string) {
  dashboardLevelFilter.value = 'ALL'
  dashboardDetail.value = key
  if (distributionStateKeys.has(key) && dashboardTimeBasis.value !== 'distribute') {
    dashboardTimeBasis.value = 'distribute'
    applyDashboard()
  }
}

async function dashboardExport() {
  if (busy.value) return
  busy.value = true
  try {
    if (dashboardExportId.value) {
      await download(`/exports/${dashboardExportId.value}/file`, '终审通过账号.xlsx')
      return
    }
    if (!exportKey) exportKey = createIdempotencyKey()
    const result = await api('/exports', 'POST', { auto_confirm: true }, exportKey)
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
    dashboardExportId.value = result.id
    ElMessage.success(`已生成 ${result.accepted} 条终审通过账号，可重复下载本次文件`)
    await download(`/exports/${result.id}/file`, '终审通过账号.xlsx')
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
              <h3>全局筛选</h3>
              <span class="filter-tip">每日 00:00 至 23:59（当前状态：可查询）</span>
            </div>
            <div class="dashboard-filter-bar">
              <label class="dashboard-date"
                >开始时间<el-date-picker
                  v-model="dashboardStart"
                  type="date"
                  value-format="YYYY-MM-DD"
                  placeholder="年 / 月 / 日 --:--" /></label
              ><label class="dashboard-date"
                >结束时间<el-date-picker
                  v-model="dashboardEnd"
                  type="date"
                  value-format="YYYY-MM-DD"
                  placeholder="年 / 月 / 日 --:--" /></label
              ><label class="dashboard-time-basis"
                >时间维度<el-select v-model="dashboardTimeBasis" @change="applyDashboard"
                  ><el-option label="制作时间" value="distribute" /><el-option
                    label="入库时间"
                    value="storage" /></el-select
              ></label>
              <div class="dashboard-shortcuts">
                <el-button @click="dashboardQuick(1)">当日</el-button
                ><el-button @click="dashboardQuick(7)">近7天</el-button
                ><el-button @click="dashboardQuick(30)">近30天</el-button>
              </div>
            </div>
            <div class="dashboard-filter-footer">
              <el-button type="primary" :loading="loading" @click="applyDashboard"
                >应用筛选</el-button
              ><el-button
                v-if="global"
                type="success"
                :icon="Download"
                :loading="busy"
                @click="dashboardExport"
                >{{ dashboardExportId ? '重新下载' : '导出结果' }}</el-button
              ><el-button
                @click="
                  dashboardStart = '';
                  dashboardEnd = '';
                  applyDashboard()
                "
                >清空</el-button
              >
              <div class="filter-pills">
                <span
                  >时间：{{
                    dashboardAppliedStart || dashboardAppliedEnd
                      ? (dashboardAppliedStart || '不限') + ' 至 ' + (dashboardAppliedEnd || '不限')
                      : '不限'
                  }}</span
                ><span>维度：{{ dashboardTimeBasis === 'distribute' ? '制作' : '入库' }}</span>
              </div>
            </div>
          </section>
          <p v-if="global" class="dashboard-export-note">
            导出范围：全部终审通过且尚未导出的账号，不受上方日期筛选影响；每批最多 5,000
            条，包含机构信息。
          </p>
          <div class="dashboard-kpis dashboard-core-kpis" :class="{ 'with-history': global }">
            <article
              v-for="m in [
                { key: 'total', label: '供应商入库总数', color: '#31435f' },
                ...dashboardStates
              ]"
              :key="m.key"
              :class="['kpi-metric', 'kpi-metric-' + m.key]"
              role="button"
              tabindex="0"
              :aria-pressed="dashboardDetail === m.key"
              @click="dashboardDetail = m.key"
              @keydown.enter="dashboardDetail = m.key"
              @keydown.space.prevent="dashboardDetail = m.key"
            >
              <span>{{ m.label }}</span
              ><strong :style="{ color: m.color }">{{ count(summary[m.key]) }}</strong>
            </article>
            <article
              class="dashboard-import-failed kpi-metric kpi-metric-import_failed"
              title="重复和异常的导入行没有入库，可在导入任务中下载明细"
              role="button"
              tabindex="0"
              @click="go('imports')"
              @keydown.enter="go('imports')"
            >
              <span>导入失败</span><strong>{{ count(summary.import_failed) }}</strong
              ><small
                >重复 {{ count(summary.import_duplicate) }} · 异常
                {{ count(summary.import_rejected) }}</small
              >
            </article>
            <article
              v-if="global"
              class="dashboard-history-kpi kpi-metric kpi-metric-history"
              title="查看全部有效历史记录，可在查重库继续筛选"
              role="button"
              tabindex="0"
              @click="
                go('history', { historyStatus: 'ACCEPTED', historyTab: 'records' })
              "
              @keydown.enter="
                go('history', { historyStatus: 'ACCEPTED', historyTab: 'records' })
              "
            >
              <span>有效历史数据</span
              ><strong style="color: #278459">{{
                summary.history ? count(summary.history.accepted) : '—'
              }}</strong>
            </article>
          </div>
          <div class="dashboard-distribution-section">
            <div class="dashboard-distribution-heading">
              <div>
                <h3>{{ global ? '客户分发校准 · 全局' : '客户审核结果 · 本机构' }}</h3>
                <span>{{
                  global
                    ? '贝壳上传评级表后在此查看全局校准结果'
                    : '查看本机构账号的客户审核与评级结果'
                }}</span>
              </div>
              <div class="dashboard-distribution-actions">
                <el-button
                  v-if="!global"
                  type="primary"
                  plain
                  size="small"
                  @click="openApprovedAccounts"
                  >前往工作台查看评级账号</el-button
                ><el-button
                  v-if="global"
                  type="primary"
                  plain
                  size="small"
                  @click="
                    go('history', { historyTab: 'distribution' })
                  "
                  >上传评级表</el-button
                >
              </div>
            </div>
            <div class="dashboard-kpis dashboard-distribution-kpis">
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
              </article>
            </div>
            <p v-if="!dashboardCalibrationTotal && global" class="dashboard-calibration-hint">
              暂无校准数据。请前往「历史数据管理 → 账号评级数据校准」上传客户评级表。
            </p>
            <div v-if="dashboardDetail === 'customer_approved'" class="dashboard-level-board">
              <div class="dashboard-level-board-head">
                <h4>账号评级分布</h4>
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
                    { active: dashboardLevelFilter === lvl }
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
          </div>
          <div class="dashboard-scope">
            <span>账号状态与机构分布</span
            ><span>{{
              global ? '以下图表统计供应商账号，历史有效数据单独展示' : '以下图表仅统计本机构账号'
            }}</span>
          </div>
          <div class="dashboard-charts">
            <section class="panel">
              <h3>账号状态分布</h3>
              <div class="dashboard-ring-layout">
                <div
                  class="dashboard-ring"
                  :style="{ background: dashboardRing }"
                  role="img"
                  :aria-label="
                    dashboardStates.map((s) => s.label + ' ' + s.value + ' 条').join('，')
                  "
                >
                  <div>
                    <strong>{{ count(summary.total) }}</strong
                    ><span>{{ summary.total ? '入库账号' : '暂无入库数据' }}</span>
                  </div>
                </div>
                <ul class="dashboard-legend">
                  <li v-for="s in dashboardStates" :key="s.key">
                    <i :style="{ background: s.color }"></i><span>{{ s.label }}</span
                    ><b>{{ count(s.value) }}</b>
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
                    dashboardCalibrationLegend
                      .map((s) => s.label + ' ' + s.value + ' 条')
                      .join('，')
                  "
                >
                  <div>
                    <strong>{{ count(dashboardCalibrationTotal) }}</strong
                    ><span>{{ dashboardCalibrationTotal ? '已分发账号' : '暂无校准' }}</span>
                  </div>
                </div>
                <ul class="dashboard-legend">
                  <li v-for="s in dashboardCalibrationLegend" :key="s.key">
                    <i :style="{ background: s.color }"></i><span>{{ s.label }}</span
                    ><b>{{ count(s.value) }}</b>
                  </li>
                </ul>
              </div>
            </section>
            <section class="panel">
              <h3>{{ global ? '机构入库排行 · Top 10' : '本机构入库概况' }}</h3>
              <div v-if="dashboardOrganizations.length" class="dashboard-bars">
                <div v-for="o in dashboardOrganizations" :key="o.name">
                  <div>
                    <span>{{ o.name }}</span
                    ><b>{{ count(o.total) }}</b>
                  </div>
                  <el-progress
                    :percentage="(Number(o.total) / Number(dashboardOrganizations[0].total)) * 100"
                    :show-text="false"
                    :stroke-width="8"
                    color="#78a2ed"
                  />
                </div>
              </div>
              <el-empty v-else description="供应商提报后将在此展示排行" :image-size="70" />
            </section>
          </div>
          <section v-if="global" class="panel">
            <div class="panel-heading">
              <h3>机构数据明细</h3>
              <span>全部供应商机构</span>
            </div>
            <el-table :data="summary.organizations" stripe empty-text="暂无机构数据"
              ><el-table-column prop="name" label="机构名称" min-width="180" /><el-table-column
                prop="total"
                label="入库总数"
                align="right"
              /><el-table-column prop="pending" label="待终审" align="right" /><el-table-column
                prop="ready"
                label="待导出"
                align="right"
              /><el-table-column prop="exported" label="已导出" align="right" /><el-table-column
                prop="rejected"
                label="未通过"
                align="right"
              /><el-table-column prop="distributed" label="已分发" align="right" /><el-table-column
                prop="customer_approved"
                label="客户通过"
                align="right"
              /><el-table-column
                prop="customer_rejected"
                label="客户不通过"
                align="right"
              /><el-table-column
                prop="pending_distribution"
                label="待分发"
                align="right"
              /><el-table-column label="导入失败" min-width="100" align="right"
                ><template #default="{ row }"
                  ><b :class="{ 'import-failure-count': Number(row.import_failed) > 0 }">{{
                    count(row.import_failed)
                  }}</b></template
                ></el-table-column
              ></el-table
            >
          </section>
          <section v-else-if="orgCalibrationSummary" class="panel org-calibration-summary">
            <div class="panel-heading">
              <h3>{{ orgCalibrationSummary.name }} · 本机构概况</h3>
              <span>客户审核与入库汇总</span>
            </div>
            <div class="org-summary-grid">
              <article>
                <span>入库总数</span><strong>{{ count(orgCalibrationSummary.total) }}</strong>
              </article>
              <article>
                <span>已分发</span><strong>{{ count(orgCalibrationSummary.distributed) }}</strong>
              </article>
              <article>
                <span>客户通过</span
                ><strong class="text-green">{{
                  count(orgCalibrationSummary.customer_approved)
                }}</strong>
              </article>
              <article>
                <span>客户不通过</span
                ><strong class="text-red">{{
                  count(orgCalibrationSummary.customer_rejected)
                }}</strong>
              </article>
              <article>
                <span>待终审</span><strong>{{ count(orgCalibrationSummary.pending) }}</strong>
              </article>
              <article>
                <span>已导出</span><strong>{{ count(orgCalibrationSummary.exported) }}</strong>
              </article>
            </div>
          </section>
          <DashboardDetails
            :global="global"
            v-if="dashboardDetail"
            :snapshot="summary"
            :state="dashboardDetail"
            :start="dashboardAppliedStart"
            :end="dashboardAppliedEnd"
            :time-basis="dashboardTimeBasis"
            :organizations="organizations"
            :level-filter="dashboardDetail === 'customer_approved' ? dashboardLevelFilter : 'ALL'"
            @rating-saved="load(true)"
            @close="
              dashboardDetail = '';
              dashboardLevelFilter = 'ALL'
            "
        />
</template>
