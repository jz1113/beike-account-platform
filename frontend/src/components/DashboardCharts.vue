<script setup lang="ts">
import { computed, ref } from 'vue'
import { ElButtonGroup } from 'element-plus/es/components/button/index'
import { ElEmpty } from 'element-plus/es/components/empty/index'
import 'element-plus/es/components/button-group/style/css'
import 'element-plus/es/components/empty/style/css'
import { use } from 'echarts/core'
import { CanvasRenderer } from 'echarts/renderers'
import { BarChart, FunnelChart, LineChart, PieChart } from 'echarts/charts'
import {
  DataZoomComponent,
  GridComponent,
  LegendComponent,
  TooltipComponent
} from 'echarts/components'
import VChart from 'vue-echarts'
import type { DashboardFunnelStep } from '../composables/useDashboardMetrics'
import { count } from '../utils/format'

use([
  CanvasRenderer,
  BarChart,
  FunnelChart,
  LineChart,
  PieChart,
  DataZoomComponent,
  GridComponent,
  LegendComponent,
  TooltipComponent
])

const props = defineProps<{
  trend: any[]
  trendBucket: string
  trendCaption: string
  totalLabel: string
  reasons: any[]
  rejectBlank: number
  platforms: any[]
  categories: any[]
  funnel: DashboardFunnelStep[]
  bottleneck: string
}>()
const emit = defineEmits<{
  trend: [bucket: string]
  reason: [payload: { reason: string; blank: boolean }]
  platform: [name: string]
  category: [name: string]
}>()

const structureMode = ref<'platform' | 'category'>('platform')
const trendMode = ref<'all' | 'review'>('all')
const axisText = { color: '#7b8ca4', fontSize: 12 }
const splitLine = { lineStyle: { color: '#eef2f7' } }

function amount(value: unknown) {
  return Number(value || 0)
}
function labelOf(value: unknown, empty: string) {
  const text = String(value || '').trim()
  return text || empty
}

const trendOption = computed<any>(() => {
  const rows = props.trend || []
  return {
    color: ['#8fb4f5', '#2f9d71', '#d45b6a', '#3268e8'],
    tooltip: {
      trigger: 'axis',
      formatter: (items: { dataIndex: number }[]) => {
        const row = rows[items[0]?.dataIndex]
        if (!row) return ''
        const title = props.trendBucket === 'week' ? `${row.bucket} 起的一周` : row.bucket
        const distributed = amount(row.distributed)
        const approved = amount(row.customer_approved)
        const pass = distributed ? Math.round((approved / distributed) * 1000) / 10 : null
        return [
          title,
          `${props.totalLabel} ${count(row.total)}`,
          `已分发 ${count(row.distributed)}`,
          `客户通过 ${count(row.customer_approved)}`,
          `客户不通过 ${count(row.customer_rejected)}`,
          `通过率 ${pass == null ? '—' : pass + '%'}`
        ].join('<br/>')
      }
    },
    legend: { top: 0, textStyle: { color: '#63748d' } },
    grid: { left: 52, right: 48, top: 36, bottom: 52 },
    dataZoom: [
      { type: 'inside' },
      {
        type: 'slider',
        height: 12,
        bottom: 6,
        borderColor: 'transparent',
        backgroundColor: '#f3f6fa',
        fillerColor: '#d9e6ff',
        handleSize: 10
      }
    ],
    xAxis: {
      type: 'category',
      data: rows.map((row) => row.bucket),
      axisLabel: {
        ...axisText,
        formatter: (value: string) => value.slice(5)
      }
    },
    yAxis: [
      { type: 'value', axisLabel: axisText, splitLine },
      {
        type: 'value',
        min: 0,
        max: 100,
        axisLabel: { ...axisText, formatter: '{value}%' },
        splitLine: { show: false }
      }
    ],
    series: [
      ...(trendMode.value === 'all'
        ? [
            {
              name: props.totalLabel,
              type: 'bar',
              data: rows.map((row) => amount(row.total)),
              barMaxWidth: 14,
              itemStyle: { borderRadius: [3, 3, 0, 0] }
            }
          ]
        : []),
      {
        name: '客户通过',
        type: 'bar',
        data: rows.map((row) => amount(row.customer_approved)),
        barMaxWidth: 14,
        itemStyle: { borderRadius: [3, 3, 0, 0] }
      },
      {
        name: '客户不通过',
        type: 'bar',
        data: rows.map((row) => amount(row.customer_rejected)),
        barMaxWidth: 14,
        itemStyle: { borderRadius: [3, 3, 0, 0] }
      },
      {
        name: '通过率',
        type: 'line',
        yAxisIndex: 1,
        smooth: true,
        symbolSize: 6,
        data: rows.map((row) => {
          const distributed = amount(row.distributed)
          if (!distributed) return null
          return Math.round((amount(row.customer_approved) / distributed) * 1000) / 10
        })
      }
    ]
  }
})

const reasonRows = computed(() => (props.reasons || []).slice(0, 8))
const reasonMax = computed(() =>
  reasonRows.value.reduce((max, row) => Math.max(max, amount(row.total)), 0)
)
const reasonBase = computed(
  () =>
    reasonRows.value.reduce((sum, row) => sum + amount(row.total), 0) + amount(props.rejectBlank)
)
function reasonShare(value: number) {
  if (!reasonBase.value) return '—'
  const rounded = Math.round((value / reasonBase.value) * 1000) / 10
  return Number.isInteger(rounded) ? `${rounded}%` : `${rounded.toFixed(1)}%`
}

const funnelOption = computed<any>(() => ({
  tooltip: {
    trigger: 'item',
    formatter: (item: { dataIndex: number; name: string; value: number }) => {
      const step = props.funnel[item.dataIndex]
      if (!step) return ''
      const ratio = step.key === 'total' ? '起点' : `转化 ${step.rate}%`
      return `${item.name}<br/>${count(item.value)} · ${ratio}`
    }
  },
  series: [
    {
      type: 'funnel',
      left: '8%',
      width: '36%',
      top: 8,
      bottom: 8,
      minSize: '16%',
      sort: 'none',
      gap: 4,
      label: {
        position: 'right',
        color: '#4a5d78',
        fontSize: 12,
        formatter: (item: { dataIndex: number }) => {
          const step = props.funnel[item.dataIndex]
          if (!step) return ''
          const rate = step.key === 'total' ? '' : ` (${step.rate}%)`
          return `${step.label}  ${count(step.value)}${rate}`
        }
      },
      itemStyle: { borderWidth: 0 },
      data: props.funnel.map((step, index) => ({
        name: step.label,
        value: step.value,
        itemStyle: {
          color: ['#8fb4f5', '#5b8def', '#43af87', '#2f9d71', '#1f8a62', '#d4a017'][index]
        }
      }))
    }
  ]
}))

const structureRows = computed(() =>
  structureMode.value === 'platform' ? props.platforms || [] : props.categories || []
)
const structureOption = computed<any>(() => {
  const platformMode = structureMode.value === 'platform'
  const rows = structureRows.value
  if (platformMode) {
    return {
      tooltip: {
        trigger: 'item',
        formatter: (item: { dataIndex: number; name: string; percent: number }) => {
          const row = rows[item.dataIndex]
          if (!row) return item.name
          const distributed = amount(row.distributed)
          const pass = distributed
            ? Math.round((amount(row.customer_approved) / distributed) * 1000) / 10
            : null
          return `${item.name}<br/>提报 ${count(row.total)} · 占比 ${item.percent}%<br/>客户通过 ${count(row.customer_approved)} · 通过率 ${pass == null ? '—' : pass + '%'}`
        }
      },
      legend: { bottom: 0, textStyle: { color: '#63748d' } },
      series: [
        {
          type: 'pie',
          radius: ['46%', '68%'],
          center: ['50%', '44%'],
          data: rows.map((row) => ({
            name: labelOf(row.platform, '未填写'),
            value: amount(row.total),
            raw: String(row.platform || '').trim()
          })),
          label: { color: '#4a5d78', formatter: '{b}\n{d}%' }
        }
      ]
    }
  }
  const ordered = [...rows].reverse()
  return {
    tooltip: {
      trigger: 'axis',
      axisPointer: { type: 'shadow' },
      formatter: (items: { dataIndex: number }[]) => {
        const row = ordered[items[0]?.dataIndex]
        if (!row) return ''
        const total = amount(row.total)
        const pass = total ? Math.round((amount(row.customer_approved) / total) * 1000) / 10 : 0
        return `${labelOf(row.category, '未分类')}<br/>提报 ${count(total)}<br/>客户通过 ${count(row.customer_approved)} · ${pass}%`
      }
    },
    grid: { left: 12, right: 24, top: 8, bottom: 8, containLabel: true },
    xAxis: { type: 'value', axisLabel: axisText, splitLine },
    yAxis: {
      type: 'category',
      data: ordered.map((row) => labelOf(row.category, '未分类')),
      axisLabel: { ...axisText, width: 108, overflow: 'truncate' }
    },
    series: [
      {
        type: 'bar',
        data: ordered.map((row) => amount(row.total)),
        barMaxWidth: 16,
        itemStyle: { color: '#5b8def', borderRadius: [0, 4, 4, 0] }
      }
    ]
  }
})

function onTrendClick(event: { dataIndex?: number }) {
  const bucket = props.trend[event.dataIndex ?? -1]?.bucket
  if (bucket) emit('trend', String(bucket))
}
function openReason(row: { reason?: string }) {
  const reason = String(row.reason || '').trim()
  emit('reason', { reason, blank: !reason })
}
function structureName(row: any) {
  return structureMode.value === 'platform'
    ? labelOf(row.platform, '未填写')
    : labelOf(row.category, '未分类')
}
function structurePass(row: any) {
  const approved = amount(row.customer_approved)
  const base =
    structureMode.value === 'platform'
      ? amount(row.distributed) || amount(row.total)
      : amount(row.total)
  if (!base) return '—'
  const rounded = Math.round((approved / base) * 1000) / 10
  return Number.isInteger(rounded) ? `${rounded}%` : `${rounded.toFixed(1)}%`
}
function openStructure(row: any) {
  const name = structureName(row)
  if (!name || name === '未填写' || name === '未分类') return
  if (structureMode.value === 'platform') emit('platform', String(row.platform || '').trim())
  else emit('category', String(row.category || '').trim())
}
function onStructureClick(event: { dataIndex?: number; data?: unknown }) {
  const point =
    event.data && typeof event.data === 'object' ? (event.data as { raw?: string }) : undefined
  if (structureMode.value === 'platform') {
    const raw = String(point?.raw || props.platforms[event.dataIndex ?? -1]?.platform || '').trim()
    if (raw) emit('platform', raw)
    return
  }
  const ordered = [...(props.categories || [])].reverse()
  const raw = String(ordered[event.dataIndex ?? -1]?.category || '').trim()
  if (raw) emit('category', raw)
}
</script>

<template>
  <div class="dashboard-insight">
    <section class="panel insight-trend">
      <div class="insight-head">
        <h3>每日趋势</h3>
        <div class="insight-tools">
          <span>{{ trendCaption }} · 可缩放，点击某一天查看明细</span>
          <el-button-group>
            <el-button
              size="small"
              :type="trendMode === 'all' ? 'primary' : 'default'"
              @click="trendMode = 'all'"
              >全部指标</el-button
            >
            <el-button
              size="small"
              :type="trendMode === 'review' ? 'primary' : 'default'"
              @click="trendMode = 'review'"
              >仅看客户审核</el-button
            >
          </el-button-group>
        </div>
      </div>
      <v-chart
        v-if="trend.length"
        class="chart-canvas"
        :option="trendOption"
        autoresize
        @click="onTrendClick"
      />
      <el-empty v-else description="这个时段还没有趋势数据" :image-size="70" />
    </section>
    <section class="panel insight-funnel">
      <div class="insight-head">
        <h3>全链路转化</h3>
        <span v-if="bottleneck">{{ bottleneck }}</span>
      </div>
      <v-chart
        v-if="funnel.some((step) => step.value)"
        class="chart-canvas"
        :option="funnelOption"
        autoresize
      />
      <el-empty v-else description="暂无转化数据" :image-size="70" />
    </section>
    <section class="panel">
      <div class="insight-head">
        <h3>客户不通过原因</h3>
        <button
          v-if="rejectBlank"
          type="button"
          class="blank-reason"
          @click="emit('reason', { reason: '', blank: true })"
        >
          未注明原因 {{ count(rejectBlank) }}
        </button>
        <span v-else>点击原因查看账号</span>
      </div>
      <div v-if="reasonRows.length" class="reason-list">
        <button
          v-for="row in reasonRows"
          :key="row.reason"
          type="button"
          class="reason-row"
          @click="openReason(row)"
        >
          <span class="reason-line">
            <b>{{ row.reason }}</b>
            <em>{{ count(row.total) }} · {{ reasonShare(amount(row.total)) }}</em>
          </span>
          <i
            ><s
              :style="{ width: reasonMax ? (amount(row.total) / reasonMax) * 100 + '%' : '0' }"
            ></s
          ></i>
        </button>
      </div>
      <el-empty v-else description="当前筛选下没有写明的不通过原因" :image-size="70" />
    </section>
    <section class="panel">
      <div class="insight-head">
        <h3>平台与类目</h3>
        <el-button-group>
          <el-button
            size="small"
            :type="structureMode === 'platform' ? 'primary' : 'default'"
            @click="structureMode = 'platform'"
            >平台</el-button
          >
          <el-button
            size="small"
            :type="structureMode === 'category' ? 'primary' : 'default'"
            @click="structureMode = 'category'"
            >类目</el-button
          >
        </el-button-group>
      </div>
      <div v-if="structureRows.length" class="structure-layout">
        <v-chart
          class="chart-canvas structure-chart"
          :option="structureOption"
          autoresize
          @click="onStructureClick"
        />
        <div class="structure-table">
          <div class="structure-head">
            <span>名称</span><span>提报</span><span>客户通过</span><span>通过率</span>
          </div>
          <button
            v-for="row in structureRows"
            :key="structureName(row)"
            type="button"
            @click="openStructure(row)"
          >
            <span>{{ structureName(row) }}</span>
            <span>{{ count(row.total) }}</span>
            <span>{{ count(row.customer_approved) }}</span>
            <span>{{ structurePass(row) }}</span>
          </button>
        </div>
      </div>
      <el-empty v-else description="暂无分布数据" :image-size="70" />
    </section>
  </div>
</template>

<style scoped>
.dashboard-insight {
  display: grid;
  grid-template-columns: minmax(0, 1.7fr) minmax(280px, 1fr);
  gap: 14px;
}
.dashboard-insight > .panel {
  margin-bottom: 0;
}
.insight-trend {
  grid-column: 1;
}
.insight-funnel {
  grid-column: 2;
}
.insight-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  margin-bottom: 8px;
}
.insight-head h3 {
  margin: 0;
  font-size: 15px;
  color: #31435f;
}
.insight-head span {
  font-size: 12px;
  color: #7b8ca4;
}
.insight-tools {
  display: flex;
  align-items: center;
  justify-content: flex-end;
  gap: 10px;
  flex-wrap: wrap;
}
.insight-head :deep(.el-button-group) {
  padding: 2px;
  border-radius: 999px;
  background: #eef3f8;
}
.insight-head :deep(.el-button-group .el-button) {
  height: 26px;
  margin: 0;
  border: 0;
  border-radius: 999px;
  background: transparent;
}
.insight-head :deep(.el-button-group .el-button--primary) {
  background: #fff;
  color: #2457c2;
  box-shadow: 0 1px 2px #1e3a5f14;
}
.chart-canvas {
  height: 300px;
}
.blank-reason {
  border: 1px solid #f3d0d0;
  background: #fff7f7;
  color: #c4475b;
  border-radius: 999px;
  padding: 4px 10px;
  font-size: 12px;
  cursor: pointer;
}
.reason-list {
  display: flex;
  flex-direction: column;
  gap: 10px;
  max-height: 300px;
  overflow: auto;
}
.reason-row {
  display: flex;
  flex-direction: column;
  gap: 6px;
  width: 100%;
  padding: 0;
  border: 0;
  background: transparent;
  text-align: left;
  cursor: pointer;
}
.reason-line {
  display: flex;
  justify-content: space-between;
  gap: 12px;
  align-items: flex-start;
}
.reason-line b {
  font-weight: 550;
  color: #31435f;
  line-height: 1.45;
}
.reason-line em {
  flex-shrink: 0;
  font-style: normal;
  font-size: 12px;
  color: #7b8ca4;
}
.reason-row i {
  display: block;
  height: 8px;
  border-radius: 999px;
  background: #f6e8ea;
}
.reason-row s {
  display: block;
  height: 100%;
  border-radius: inherit;
  background: #d45b6a;
}
.structure-layout {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  align-items: center;
}
.structure-chart {
  flex: 1 1 160px;
  min-width: 0;
  height: 240px;
}
.structure-table {
  display: flex;
  flex: 1.5 1 190px;
  flex-direction: column;
  gap: 4px;
  min-width: 0;
}
.structure-head,
.structure-table button {
  display: grid;
  grid-template-columns: minmax(0, 1.4fr) repeat(3, minmax(52px, 0.7fr));
  gap: 6px;
  align-items: center;
}
.structure-head {
  font-size: 12px;
  color: #8b98ab;
}
.structure-table button {
  border: 0;
  background: transparent;
  padding: 6px 0;
  text-align: right;
  cursor: pointer;
  color: #31435f;
  border-radius: 8px;
}
.structure-table button span:first-child {
  text-align: left;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.structure-table button:hover {
  background: #f5f8ff;
}
@media (max-width: 1100px) {
  .dashboard-insight {
    grid-template-columns: 1fr;
  }
  .insight-trend,
  .insight-funnel {
    grid-column: auto;
  }
}
</style>
