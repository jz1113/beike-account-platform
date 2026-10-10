<script setup lang="ts">
import { computed, ref } from 'vue'
import { Search } from '@element-plus/icons-vue'
import { statusLabels as labels } from '../constants/labels'
import { count, date, exportBatchLabel } from '../utils/format'

const props = defineProps<{
  imports: any[]
  loading: boolean
  busy: boolean
  canImport: boolean
  global: boolean
  distributionBatches: any[]
  exportBatches: any[]
  downloadingExportId: number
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

const importBlocks = computed(() => {
  const blocks = [
    { id: 'SUPPLIER', title: '供应商导入' },
    { id: 'SYSTEM', title: '系统导入' },
    { id: 'HISTORY', title: '历史数据导入' }
  ]
  return props.global ? blocks : blocks.filter((block) => block.id !== 'HISTORY')
})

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
      matches(`${row.filename} ${row.org_name} ${row.id} ${row.batch_label || ''}`)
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
  props.exportBatches.filter((row) =>
    matches(`${exportBatchLabel(row)} ${row.note || ''} ${row.id}`)
  )
)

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
  <section v-loading="loading" class="panel import-hub">
    <div class="panel-heading">
      <h3>
        导入/导出 <em>{{ imports.length }}</em>
      </h3>
      <span v-if="running" class="processing-indicator">{{ running }} 个任务处理中 · 自动刷新</span>
      <span v-else>每块最近 100 批</span>
    </div>
    <div class="table-tools">
      <el-input
        v-model="search"
        placeholder="搜索文件名 / 机构 / 批次"
        :prefix-icon="Search"
        clearable
      />
      <el-select v-model="stateFilter" placeholder="全部状态" clearable>
        <el-option label="处理中" value="RUNNING" />
        <el-option label="排队中" value="QUEUED" />
        <el-option label="已完成" value="COMPLETED" />
        <el-option label="失败" value="FAILED" />
      </el-select>
      <el-button @click="resetFilters">重置</el-button>
      <el-checkbox v-model="compact" class="density-control">紧凑行距</el-checkbox>
    </div>

    <section v-for="block in importBlocks" :key="block.id" class="source-block">
      <h3>
        {{ block.title }} <em>{{ countFor(block.id) }}</em>
      </h3>
      <p v-if="!groupsFor(block.id).length" class="batch-empty">暂无{{ block.title }}</p>
      <section
        v-for="group in groupsFor(block.id)"
        :key="block.id + group.day"
        class="batch-day-group"
      >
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
          <el-table-column prop="org_name" label="机构" width="110" />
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
    </section>

    <section v-if="global" class="source-block">
      <h3>
        账号评级数据校准导入 <em>{{ ratingRows.length }}</em>
      </h3>
      <p v-if="!ratingGroups.length" class="batch-empty">暂无账号评级数据校准导入</p>
      <section v-for="group in ratingGroups" :key="'rating-' + group.day" class="batch-day-group">
        <h4>{{ group.day }}</h4>
        <el-table :data="group.items" empty-text="暂无记录">
          <el-table-column prop="batch_label" label="批次" min-width="160" />
          <el-table-column prop="filename" label="文件" min-width="220" />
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
    </section>

    <section v-if="global" class="source-block">
      <h3>
        导出批次 <em>{{ exportRows.length }}</em>
      </h3>
      <p v-if="!exportRows.length" class="batch-empty">暂无导出批次</p>
      <el-table v-else :data="exportRows" empty-text="暂无导出批次">
        <el-table-column label="导出时间-批次描述" min-width="280">
          <template #default="{ row }">{{ exportBatchLabel(row) }}</template>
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
    </section>
  </section>
</template>

<style scoped>
.source-block {
  margin-top: 22px;
  padding-top: 8px;
  border-top: 1px solid #e6edf5;
}
.source-block > h3 {
  margin: 12px 0 4px;
  font-size: 16px;
  font-weight: 650;
  color: #1d3354;
}
.source-block > h3 em {
  margin-left: 6px;
  font-style: normal;
  color: #5d7494;
}
.batch-day-group {
  margin-top: 8px;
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
