<script setup lang="ts">
import { computed, ref } from 'vue'
import { use } from 'echarts/core'
import { CanvasRenderer } from 'echarts/renderers'
import { BarChart, FunnelChart, LineChart, PieChart } from 'echarts/charts'
import { GridComponent, LegendComponent, TooltipComponent } from 'echarts/components'
import VChart from 'vue-echarts'
import type { DashboardFunnelStep } from '../composables/useDashboardMetrics'
import { count } from '../utils/format'

use([
  CanvasRenderer,
  BarChart,
  FunnelChart,
  LineChart,
  PieChart,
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
    grid: { left: 52, right: 48, top: 40, bottom: 28 },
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
      {
        name: props.totalLabel,
        type: 'bar',
        data: rows.map((row) => amount(row.total)),
        barMaxWidth: 14,
        itemStyle: { borderRadius: [3, 3, 0, 0] }
      },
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
const reasonOption = computed<any>(() => {
  const rows = [...reasonRows.value].reverse()
  return {
    tooltip: { trigger: 'axis', axisPointer: { type: 'shadow' } },
    grid: { left: 12, right: 24, top: 8, bottom: 8, containLabel: true },
    xAxis: { type: 'value', axisLabel: axisText, splitLine },
    yAxis: {
      type: 'category',
      data: rows.map((row) => labelOf(row.reason, '未填写原因')),
      axisLabel: { ...axisText, width: 128, overflow: 'truncate' }
    },
    series: [
      {
        type: 'bar',
        data: rows.map((row) => amount(row.total)),
        barMaxWidth: 16,
        itemStyle: { color: '#d45b6a', borderRadius: [0, 4, 4, 0] },
        cursor: 'pointer'
      }
    ]
  }
})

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
      left: '6%',
      width: '52%',
      top: 8,
      bottom: 8,
      minSize: '16%',
      sort: 'none',
      gap: 4,
      label: { position: 'right', color: '#4a5d78', fontSize: 12, formatter: '{b}  {c}' },
      itemStyle: { borderWidth: 0 },
      data: props.funnel.map((step) => ({ name: step.label, value: step.value }))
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
function onReasonClick(event: { dataIndex?: number }) {
  const rows = [...reasonRows.value].reverse()
  const row = rows[event.dataIndex ?? -1]
  if (!row) return
  const reason = String(row.reason || '').trim()
  emit('reason', { reason, blank: !reason })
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
        <span>{{ trendCaption }} · 点击某一天查看明细</span>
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
        <span>Top 8 · 点击查看对应账号</span>
      </div>
      <v-chart
        v-if="reasonRows.length"
        class="chart-canvas"
        :option="reasonOption"
        autoresize
        @click="onReasonClick"
      />
      <el-empty v-else description="当前筛选下没有客户不通过记录" :image-size="70" />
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
      <v-chart
        v-if="structureRows.length"
        class="chart-canvas"
        :option="structureOption"
        autoresize
        @click="onStructureClick"
      />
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
.chart-canvas {
  height: 300px;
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
