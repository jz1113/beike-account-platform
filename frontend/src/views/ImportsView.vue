<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { ElCheckbox } from 'element-plus/es/components/checkbox/index'
import { ElSelect, ElOption } from 'element-plus/es/components/select/index'
import { ElTable, ElTableColumn } from 'element-plus/es/components/table/index'
import { ElTag } from 'element-plus/es/components/tag/index'
import 'element-plus/es/components/checkbox/style/css'
import 'element-plus/es/components/select/style/css'
import 'element-plus/es/components/table/style/css'
import 'element-plus/es/components/table-column/style/css'
import 'element-plus/es/components/tag/style/css'
import { Search } from '@element-plus/icons-vue'
import { statusLabels as labels } from '../constants/labels'
import { count, date, exportBatchLabel } from '../utils/format'
import { aliasOrgName, orgFieldLabel } from '../utils/orgAlias'

type HubTab = 'SUPPLIER' | 'SYSTEM' | 'HISTORY' | 'RATING' | 'EXPORT'

const props = defineProps<{
  imports: any[]
  loading: boolean
  busy: boolean
  canImport: boolean
  global: boolean
  distributionBatches: any[]
  exportBatches: any[]
  downloadingExportId: number
  organizations: any[]
}>()
const emit = defineEmits<{
  retry: [row: any]
  rows: [row: any]
  failures: [id: number]
  downloadExport: [row: any]
}>()
const compact = defineModel<boolean>('compact', { default: false })

const search = ref('')
const stateFilter = ref('')
const activeTab = ref<HubTab>('SUPPLIER')
const tabReady = ref(false)

function batchLabel(row: { org_name?: string }) {
  return exportBatchLabel({
    ...row,
    org_name: aliasOrgName(row.org_name, props.organizations, props.global)
  } as any)
}
function matches(text: string) {
  const query = search.value.trim().toLowerCase()
  return !query || text.toLowerCase().includes(query)
}

function byDay(rows: any[]) {
  const order: string[] = []
  const map = new Map<string, any[]>()
  for (const row of rows) {
    const day = row.batch_day || '未知日期'
    if (!map.has(day)) {
      order.push(day)
      map.set(day, [])
    }
    map.get(day)!.push(row)
  }
  return order.map((day) => ({ day, items: map.get(day)! }))
}

const filteredImports = computed(() =>
  props.imports.filter(
    (row) =>
      (!stateFilter.value || row.state === stateFilter.value) &&
      matches(
        `${row.filename} ${aliasOrgName(row.org_name, props.organizations, props.global)} ${row.id} ${row.batch_label || ''}`
      )
  )
)

function groupsFor(block: string) {
  return byDay(filteredImports.value.filter((row) => row.block === block))
}

function countFor(block: string) {
  return filteredImports.value.filter((row) => row.block === block).length
}

const ratingRows = computed(() =>
  props.distributionBatches.filter((row) =>
    matches(`${row.filename} ${row.batch_label || ''} ${row.actor_name || ''} ${row.id}`)
  )
)
const ratingGroups = computed(() => byDay(ratingRows.value))

const exportRows = computed(() =>
  props.exportBatches.filter((row) => matches(`${batchLabel(row)} ${row.note || ''} ${row.id}`))
)

const tabs = computed(() => {
  const items: { id: HubTab; title: string; count: number }[] = [
    { id: 'SUPPLIER', title: '供应商导入', count: countFor('SUPPLIER') },
    { id: 'SYSTEM', title: '系统导入', count: countFor('SYSTEM') }
  ]
  if (props.global) {
    items.push(
      { id: 'HISTORY', title: '历史数据导入', count: countFor('HISTORY') },
      { id: 'RATING', title: '账号评级数据校准导入', count: ratingRows.value.length },
      { id: 'EXPORT', title: '导出批次', count: exportRows.value.length }
    )
  }
  return items
})

const activeTitle = computed(
  () => tabs.value.find((tab) => tab.id === activeTab.value)?.title ?? ''
)
const showingImports = computed(
  () =>
    activeTab.value === 'SUPPLIER' || activeTab.value === 'SYSTEM' || activeTab.value === 'HISTORY'
)
const activeGroups = computed(() => (showingImports.value ? groupsFor(activeTab.value) : []))

function selectTab(id: HubTab) {
  activeTab.value = id
  tabReady.value = true
  if (id === 'RATING' || id === 'EXPORT') stateFilter.value = ''
}

function pickDefaultTab(loading: boolean, wasLoading?: boolean) {
  if (loading || tabReady.value || wasLoading === undefined) return
  activeTab.value = tabs.value.find((tab) => tab.count > 0)?.id ?? 'SUPPLIER'
  tabReady.value = true
}

watch(() => props.loading, pickDefaultTab)
watch(tabs, (list) => {
  if (!list.some((tab) => tab.id === activeTab.value)) {
    activeTab.value = list.find((tab) => tab.count > 0)?.id ?? 'SUPPLIER'
  }
})
watch(activeTab, (tab) => {
  if (tab === 'RATING' || tab === 'EXPORT') stateFilter.value = ''
})

const searchPlaceholder = computed(() => {
  if (activeTab.value === 'RATING') return '搜索文件名 / 批次 / 操作人'
  if (activeTab.value === 'EXPORT') return '搜索机构 / 日期 / 批次'
  return '搜索文件名 / 机构 / 批次'
})

const running = computed(
  () => props.imports.filter((row) => ['QUEUED', 'RUNNING'].includes(row.state)).length
)

const sourceLabel: Record<string, string> = {
  SUPPLIER: '供应商提报',
  SYSTEM: '系统导入',
  HISTORY: '历史查重'
}

function resetFilters() {
  search.value = ''
  stateFilter.value = ''
}
</script>

<template>
  <section class="panel import-hub" :aria-busy="loading">
    <div class="import-hub-toolbar">
      <div class="dashboard-chart-tabs" role="tablist" aria-label="导入导出来源">
        <button
          v-for="tab in tabs"
          :key="tab.id"
          type="button"
          role="tab"
          :aria-selected="activeTab === tab.id"
          :class="{ active: activeTab === tab.id }"
          @click="selectTab(tab.id)"
        >
          {{ tab.title }} <em>{{ tab.count }}</em>
        </button>
      </div>
      <p v-if="running" class="import-running-note">有 {{ running }} 个导入任务正在处理</p>
      <div class="table-tools">
        <el-input
          v-model="search"
          :placeholder="searchPlaceholder"
          :prefix-icon="Search"
          clearable
        />
        <el-select v-if="showingImports" v-model="stateFilter" placeholder="全部状态" clearable>
          <el-option label="处理中" value="RUNNING" />
          <el-option label="排队中" value="QUEUED" />
          <el-option label="已完成" value="COMPLETED" />
          <el-option label="失败" value="FAILED" />
        </el-select>
        <el-button @click="resetFilters">重置</el-button>
        <el-checkbox v-model="compact" class="density-control">紧凑行距</el-checkbox>
      </div>
    </div>

    <template v-if="showingImports">
      <p v-if="!activeGroups.length" class="batch-empty">暂无{{ activeTitle }}</p>
      <section v-for="group in activeGroups" :key="activeTab + group.day" class="batch-day-group">
        <h4>{{ group.day }}</h4>
        <el-table :data="group.items" empty-text="暂无记录">
          <el-table-column prop="batch_label" label="批次" min-width="160" />
          <el-table-column label="来源文件" min-width="220">
            <template #default="{ row }">
              <div class="file-cell">
                <b>{{ row.filename }}</b>
                <small>{{ sourceLabel[row.block] || '导入' }} · {{ date(row.created_at) }}</small>
              </div>
            </template>
          </el-table-column>
          <el-table-column :label="orgFieldLabel(global)" width="110">
            <template #default="{ row }">{{
              aliasOrgName(row.org_name, organizations, global)
            }}</template>
          </el-table-column>
          <el-table-column label="状态" width="110">
            <template #default="{ row }">
              <el-tag
                :type="
                  row.state === 'FAILED'
                    ? 'danger'
                    : row.state === 'COMPLETED'
                      ? 'success'
                      : 'warning'
                "
              >
                {{ labels[row.state] }}
              </el-tag>
            </template>
          </el-table-column>
          <el-table-column label="总行数" min-width="90" align="right">
            <template #default="{ row }">{{ count(row.total) }}</template>
          </el-table-column>
          <el-table-column label="有效" min-width="90" align="right">
            <template #default="{ row }">{{ count(row.accepted) }}</template>
          </el-table-column>
          <el-table-column label="重复" min-width="90" align="right">
            <template #default="{ row }">
              <b :class="{ 'import-failure-count': Number(row.duplicates) > 0 }">{{
                count(row.duplicates)
              }}</b>
            </template>
          </el-table-column>
          <el-table-column label="异常" min-width="90" align="right">
            <template #default="{ row }">
              <b :class="{ 'import-failure-count': Number(row.rejected) > 0 }">{{
                count(row.rejected)
              }}</b>
            </template>
          </el-table-column>
          <el-table-column prop="error" label="错误信息" min-width="120" show-overflow-tooltip />
          <el-table-column fixed="right" label="操作" width="200">
            <template #default="{ row }">
              <div class="import-row-actions">
                <el-button
                  v-if="row.state === 'FAILED' && canImport"
                  link
                  type="primary"
                  @click="emit('retry', row)"
                >
                  重试
                </el-button>
                <el-button
                  link
                  type="primary"
                  :disabled="row.state !== 'COMPLETED' || busy"
                  @click="emit('rows', row)"
                >
                  明细
                </el-button>
                <el-button
                  link
                  type="primary"
                  :disabled="
                    busy ||
                    (row.state !== 'FAILED' &&
                      (row.state !== 'COMPLETED' || !(row.rejected + row.duplicates)))
                  "
                  @click="emit('failures', row.id)"
                >
                  失败明细
                </el-button>
              </div>
            </template>
          </el-table-column>
        </el-table>
      </section>
    </template>

    <template v-else-if="activeTab === 'RATING'">
      <p v-if="!ratingGroups.length" class="batch-empty">暂无账号评级数据校准导入</p>
      <section v-for="group in ratingGroups" :key="'rating-' + group.day" class="batch-day-group">
        <h4>{{ group.day }}</h4>
        <el-table :data="group.items" empty-text="暂无记录">
          <el-table-column prop="batch_label" label="批次" min-width="160" />
          <el-table-column label="时间" min-width="170">
            <template #default="{ row }">{{ date(row.created_at) }}</template>
          </el-table-column>
          <el-table-column prop="actor_name" label="操作人" min-width="100" />
          <el-table-column label="总行数" min-width="90" align="right">
            <template #default="{ row }">{{ count(row.total) }}</template>
          </el-table-column>
          <el-table-column label="匹配" min-width="90" align="right">
            <template #default="{ row }">{{ count(row.matched) }}</template>
          </el-table-column>
          <el-table-column label="已同步" min-width="90" align="right">
            <template #default="{ row }">{{ count(row.synced) }}</template>
          </el-table-column>
          <el-table-column label="通过" min-width="90" align="right">
            <template #default="{ row }">{{ count(row.approved) }}</template>
          </el-table-column>
          <el-table-column label="不通过" min-width="90" align="right">
            <template #default="{ row }">{{ count(row.rejected) }}</template>
          </el-table-column>
        </el-table>
      </section>
    </template>

    <template v-else>
      <p v-if="!exportRows.length" class="batch-empty">暂无导出批次</p>
      <el-table v-else :data="exportRows" empty-text="暂无导出批次">
        <el-table-column label="机构-日期-批次" min-width="360">
          <template #default="{ row }">{{ batchLabel(row) }}</template>
        </el-table-column>
        <el-table-column label="导出时间" min-width="170">
          <template #default="{ row }">{{ row.created_at ? date(row.created_at) : '—' }}</template>
        </el-table-column>
        <el-table-column label="导出条数" width="120" align="right">
          <template #default="{ row }">{{ count(row.accepted) }}</template>
        </el-table-column>
        <el-table-column fixed="right" label="操作" width="140">
          <template #default="{ row }">
            <el-button
              link
              type="primary"
              :disabled="!row.accepted"
              :loading="downloadingExportId === row.id"
              @click="emit('downloadExport', row)"
            >
              重新下载
            </el-button>
          </template>
        </el-table-column>
      </el-table>
    </template>
  </section>
</template>

<style scoped>
.import-hub-toolbar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px 16px;
  flex-wrap: wrap;
  margin-bottom: 8px;
}
.import-hub-toolbar .dashboard-chart-tabs {
  flex: 1 1 420px;
  margin: 0;
}
.import-hub-toolbar .table-tools {
  margin: 0;
}
.import-hub :deep(.el-table .el-table__cell) {
  height: 44px;
}
.import-hub :deep(.el-table__empty-block) {
  min-height: 88px;
}
.dashboard-chart-tabs {
  margin-top: 4px;
}
.dashboard-chart-tabs em {
  margin-left: 4px;
  font-style: normal;
  font-variant-numeric: tabular-nums;
}
.batch-day-group h4 {
  margin: 14px 0 8px;
  font-size: 14px;
  font-weight: 600;
  color: #405777;
}
.batch-empty {
  margin: 8px 0 0;
  color: #7b8ba2;
  font-size: 13px;
}
</style>
