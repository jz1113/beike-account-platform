<script setup lang="ts">
import { ref } from 'vue'
import { ElDialog } from 'element-plus/es/components/dialog/index'
import { ElTable, ElTableColumn } from 'element-plus/es/components/table/index'
import 'element-plus/es/components/dialog/style/css'
import 'element-plus/es/components/table/style/css'
import 'element-plus/es/components/table-column/style/css'
import { api } from '../api'
import { statusLabels as labels } from '../constants/labels'
import { count, date } from '../utils/format'
import { aliasOrgName, type AliasOrg } from '../utils/orgAlias'

defineProps<{
  orgs: AliasOrg[]
  global: boolean
  busy: boolean
}>()

const visible = defineModel<boolean>({ required: true })
const emit = defineEmits<{
  failures: [batchId: number]
}>()

const selectedBatch = ref<any>(null)
const rows = ref<any[]>([])
const rowAfter = ref(0)
const rowTrail = ref<number[]>([])
const rowCursor = ref(0)
const loading = ref(false)
const error = ref('')

async function loadPage(batch: any, direction: 'first' | 'next' | 'previous' = 'first') {
  if (loading.value) return
  const targetCursor =
    direction === 'first'
      ? 0
      : direction === 'next'
        ? rowAfter.value
        : (rowTrail.value[rowTrail.value.length - 1] ?? 0)
  loading.value = true
  error.value = ''
  try {
    const data = await api(`/imports/${batch.id}/rows?after=${targetCursor}`)
    if (direction === 'first') rowTrail.value = []
    if (direction === 'next') rowTrail.value.push(rowCursor.value)
    if (direction === 'previous') rowTrail.value.pop()
    selectedBatch.value = batch
    rowCursor.value = targetCursor
    rows.value = data
    rowAfter.value = data.length ? data[data.length - 1].id : targetCursor
    visible.value = true
  } catch (e) {
    error.value = (e as Error).message
    visible.value = true
  } finally {
    loading.value = false
  }
}

function open(batch: any) {
  void loadPage(batch, 'first')
}

defineExpose({ open })
</script>

<template>
  <el-dialog
    v-model="visible"
    title="导入原始行明细"
    width="min(1150px,94vw)"
    :close-on-click-modal="false"
    :close-on-press-escape="!loading && !busy"
    :show-close="!loading && !busy"
    destroy-on-close
  >
    <el-alert
      v-if="error"
      :title="error"
      type="error"
      :closable="false"
      show-icon
      class="error-alert"
    />
    <template v-if="selectedBatch">
      <div class="batch-detail-header">
        <b>{{ selectedBatch.filename }}</b>
        <span
          >{{ aliasOrgName(selectedBatch.org_name, orgs, global) }} · 共
          {{ count(selectedBatch.total) }} 行</span
        >
      </div>
      <el-table v-loading="loading" :data="rows" max-height="500">
        <el-table-column prop="row_no" label="原始行" width="80" />
        <el-table-column label="系统提报时间" min-width="180">
          <template #default="{ row }">{{ date(row.submitted_at) }}</template>
        </el-table-column>
        <el-table-column prop="nickname" label="账号昵称" min-width="140" />
        <el-table-column prop="account_id" label="账号 ID" min-width="140" />
        <el-table-column label="导入结果" width="100">
          <template #default="{ row }">{{ labels[row.outcome] }}</template>
        </el-table-column>
        <el-table-column prop="reason" label="原因" min-width="300" />
      </el-table>
      <div class="pager">
        <el-button :disabled="busy" @click="emit('failures', selectedBatch.id)"
          >下载异常明细</el-button
        >
        <span class="page-position">第 {{ rowTrail.length + 1 }} 页</span>
        <el-button
          :disabled="!rowTrail.length || loading || busy"
          @click="loadPage(selectedBatch, 'previous')"
          >上一页</el-button
        >
        <el-button
          :disabled="
            rows.length < 100 ||
            loading ||
            busy ||
            (rowTrail.length + 1) * 100 >= selectedBatch.total
          "
          @click="loadPage(selectedBatch, 'next')"
          >下一页</el-button
        >
      </div>
    </template>
    <template #footer>
      <el-button :disabled="loading || busy" @click="visible = false">关闭</el-button>
    </template>
  </el-dialog>
</template>
