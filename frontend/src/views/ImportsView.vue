<script setup lang="ts">
import { computed, ref } from 'vue'
import { Search } from '@element-plus/icons-vue'
import { statusLabels as labels } from '../constants/labels'
import { count, date } from '../utils/format'

const props = defineProps<{
  imports: any[]
  loading: boolean
  busy: boolean
  canImport: boolean
}>()
const emit = defineEmits<{
  retry: [row: any]
  rows: [row: any]
  failures: [id: number]
}>()
const compact = defineModel<boolean>('compact', { default: false })

const search = ref('')
const stateFilter = ref('')
const filtered = computed(() =>
  props.imports.filter(
    (i) =>
      (!stateFilter.value || i.state === stateFilter.value) &&
      (!search.value ||
        `${i.filename} ${i.org_name} ${i.id} ${i.batch_label || ''}`
          .toLowerCase()
          .includes(search.value.toLowerCase()))
  )
)
const groups = computed(() => {
  const order: string[] = []
  const map = new Map<string, any[]>()
  for (const row of filtered.value) {
    const day = row.batch_day || '未知日期'
    if (!map.has(day)) {
      order.push(day)
      map.set(day, [])
    }
    map.get(day)!.push(row)
  }
  return order.map((day) => ({ day, items: map.get(day)! }))
})
const running = computed(
  () => props.imports.filter((i) => ['QUEUED', 'RUNNING'].includes(i.state)).length
)
function resetFilters() {
  search.value = ''
  stateFilter.value = ''
}
</script>

<template>
  <section v-loading="loading" class="panel">
    <div class="panel-heading">
      <h3>
        导入批次 <em>{{ imports.length }}</em>
      </h3>
      <span v-if="running" class="processing-indicator">{{ running }} 个任务处理中 · 自动刷新</span
      ><span v-else>最近 100 批</span>
    </div>
    <div class="table-tools">
      <el-input
        v-model="search"
        placeholder="搜索文件名 / 机构 / 批次"
        :prefix-icon="Search"
        clearable
      /><el-select v-model="stateFilter" placeholder="全部状态" clearable
        ><el-option label="处理中" value="RUNNING" /><el-option
          label="排队中"
          value="QUEUED" /><el-option label="已完成" value="COMPLETED" /><el-option
          label="失败"
          value="FAILED" /></el-select
      ><el-button @click="resetFilters">重置</el-button
      ><el-checkbox v-model="compact" class="density-control">紧凑行距</el-checkbox>
    </div>
    <p v-if="!loading && !groups.length" class="batch-empty">暂无导入任务</p>
    <section v-for="group in groups" :key="group.day" class="batch-day-group">
      <h4>{{ group.day }}</h4>
      <el-table v-loading="loading" :data="group.items" empty-text="暂无导入任务"
        ><el-table-column prop="batch_label" label="批次" min-width="160" /><el-table-column
          label="来源文件"
          min-width="220"
          ><template #default="{ row }"
            ><div class="file-cell">
              <b>{{ row.filename }}</b
              ><small
                >{{ row.kind === 'HISTORY' ? '历史查重' : '供应商提报' }} ·
                {{ date(row.created_at) }}</small
              >
            </div></template
          ></el-table-column
        ><el-table-column prop="org_name" label="机构" width="110" /><el-table-column
          label="状态"
          width="110"
          ><template #default="{ row }"
            ><el-tag
              :type="
                row.state === 'FAILED'
                  ? 'danger'
                  : row.state === 'COMPLETED'
                    ? 'success'
                    : 'warning'
              "
              >{{ labels[row.state] }}</el-tag
            ></template
          ></el-table-column
        ><el-table-column label="总行数" min-width="90" align="right"
          ><template #default="{ row }">{{ count(row.total) }}</template></el-table-column
        ><el-table-column label="有效" min-width="90" align="right"
          ><template #default="{ row }">{{ count(row.accepted) }}</template></el-table-column
        ><el-table-column label="重复" min-width="90" align="right"
          ><template #default="{ row }"
            ><b :class="{ 'import-failure-count': Number(row.duplicates) > 0 }">{{
              count(row.duplicates)
            }}</b></template
          ></el-table-column
        ><el-table-column label="异常" min-width="90" align="right"
          ><template #default="{ row }"
            ><b :class="{ 'import-failure-count': Number(row.rejected) > 0 }">{{
              count(row.rejected)
            }}</b></template
          ></el-table-column
        ><el-table-column
          prop="error"
          label="错误信息"
          min-width="120"
          show-overflow-tooltip
        /><el-table-column fixed="right" label="操作" width="200"
          ><template #default="{ row }"
            ><div class="import-row-actions">
              <el-button
                v-if="row.state === 'FAILED' && canImport"
                link
                type="primary"
                @click="emit('retry', row)"
                >重试</el-button
              ><el-button
                link
                type="primary"
                :disabled="row.state !== 'COMPLETED' || busy"
                @click="emit('rows', row)"
                >明细</el-button
              ><el-button
                link
                type="primary"
                :disabled="
                  busy ||
                  (row.state !== 'FAILED' &&
                    (row.state !== 'COMPLETED' || !(row.rejected + row.duplicates)))
                "
                @click="emit('failures', row.id)"
                >失败明细</el-button
              >
            </div></template
          ></el-table-column
        ></el-table
      >
    </section>
  </section>
</template>

<style scoped>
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
  margin: 12px 0 0;
  color: #7b8ba2;
  font-size: 13px;
}
</style>
