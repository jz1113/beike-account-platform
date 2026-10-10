<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { ElMessage, ElMessageBox } from '../plugins/element'
import { Upload, Download, Document } from '@element-plus/icons-vue'
import { api, download, downloadPost } from '../api'
import RatingConflictDialog from './RatingConflictDialog.vue'
import type { ConflictRow } from '../types/rating'
import { count, fileSize } from '../utils/format'

defineProps<{
  user: any
  organizations: any[]
}>()

const emit = defineEmits<{
  navigate: [page: string]
  synced: [payload: { distributeDate?: string; synced?: number; batchId?: number }]
}>()

const loading = ref(false)
const exportOnUpload = ref(false)
const includeOrgCol = ref(true)
const templateLoading = ref(false)
const selectedFile = ref<File | null>(null)
const dragging = ref(false)
const pickerVersion = ref(0)
const batches = ref<any[]>([])
const batchGroups = computed(() => {
  const order: string[] = []
  const map = new Map<string, any[]>()
  for (const row of batches.value) {
    const day = row.batch_day || '未知日期'
    if (!map.has(day)) {
      order.push(day)
      map.set(day, [])
    }
    map.get(day)!.push(row)
  }
  return order.map((day) => ({ day, items: map.get(day)! }))
})

async function loadBatches() {
  try {
    batches.value = await api('/distribution/batches')
  } catch {
    batches.value = []
  }
}

const emptySummary = () => ({
  total_rows: 0,
  matched_rows: 0,
  unmatched_rows: 0,
  approved_rows: 0,
  rejected_rows: 0,
  conflict_rows: 0,
  level_stats: {},
  org_stats: [],
  highlight_columns: [],
  current_beijing_day: ''
})

function validateFile(chosen?: File) {
  if (!chosen) return false
  if (!/\.xlsx$/i.test(chosen.name)) {
    ElMessage.error('请选择 .xlsx 格式的 Excel 工作簿')
    return false
  }
  if (chosen.size > 50 * 1024 * 1024) {
    ElMessage.error('文件超过 50MB，请拆分后上传')
    return false
  }
  if (chosen.size === 0) {
    ElMessage.error('文件为空，请重新选择')
    return false
  }
  selectedFile.value = chosen
  return true
}

function clearFile() {
  selectedFile.value = null
  pickerVersion.value++
}

function onFileChange(e: Event) {
  validateFile((e.target as HTMLInputElement).files?.[0])
}

function onDrop(e: DragEvent) {
  dragging.value = false
  validateFile(e.dataTransfer?.files?.[0])
}

async function downloadTemplate() {
  templateLoading.value = true
  try {
    await download('/distribution-template.xlsx', '客户评级导入模板.xlsx')
  } catch (e) {
    ElMessage.error((e as Error).message || '模板下载失败')
  } finally {
    templateLoading.value = false
  }
}

function emitSynced(synced: number, distributeDate: string, batchId?: number) {
  emit('synced', { distributeDate, synced, batchId })
}

const conflictVisible = ref(false)
const conflictRows = ref<ConflictRow[]>([])
let resolveConflict: ((ids: number[] | null) => void) | null = null

// 弹窗让管理员逐条确认：返回要覆盖的账号 ID；null 表示取消本次同步。
function askConflicts(rows: ConflictRow[]) {
  conflictRows.value = rows
  conflictVisible.value = true
  return new Promise<number[] | null>((resolve) => {
    resolveConflict = resolve
  })
}
function settleConflict(ids: number[] | null) {
  resolveConflict?.(ids)
  resolveConflict = null
}

async function syncMatchResult(matchRes: any, filename: string) {
  const summary = matchRes.summary || emptySummary()
  const rows = matchRes.rows || []
  let overwriteIds: number[] = []
  const conflicts = rows.filter((r: any) => r.conflict) as ConflictRow[]
  if (conflicts.length) {
    const picked = await askConflicts(conflicts)
    if (picked === null) {
      ElMessage.info('已取消本次同步，库内数据未改动')
      return
    }
    overwriteIds = picked
  }
  const confirmRes = await api('/distribution/confirm', 'POST', {
    rows,
    overwrite_account_ids: overwriteIds,
    filter_org: 'ALL',
    filter_status: 'ALL',
    filter_level: 'ALL',
    filename
  })
  await loadBatches()
  const unmatched = Number(confirmRes.total || 0) - Number(confirmRes.matched || 0)
  const notes: string[] = []
  if (unmatched > 0) notes.push(`${unmatched} 条库外未匹配（未写入看板）`)
  if (confirmRes.skipped_manual > 0) notes.push(`${confirmRes.skipped_manual} 条保留了人工修正`)
  if (confirmRes.overwritten > 0) notes.push(`${confirmRes.overwritten} 条已用评级表覆盖人工修正`)
  if (notes.length) {
    await ElMessageBox.alert(
      `共 ${confirmRes.total} 条，${confirmRes.synced} 条已同步到校准看板；${notes.join('，')}。`,
      '同步完成',
      { type: 'warning', confirmButtonText: '前往数据看板' }
    )
  }
  if (exportOnUpload.value) {
    const fileName = `账号数据分发表-${summary.current_beijing_day || 'today'}.xlsx`
    await downloadPost('/distribution/export', fileName, {
      rows,
      overwrite_account_ids: overwriteIds,
      filter_org: 'ALL',
      filter_status: 'ALL',
      filter_level: 'ALL',
      include_org_col: includeOrgCol.value,
      sync_on_export: false,
      filename
    })
  }
  clearFile()
  ElMessage.success(`已同步 ${confirmRes.synced} 条到校准看板，正在跳转…`)
  emitSynced(confirmRes.synced, summary.current_beijing_day, confirmRes.batch_id)
}

async function uploadAndSync() {
  if (!selectedFile.value) return
  loading.value = true
  const filename = selectedFile.value.name
  try {
    const formData = new FormData()
    formData.append('file', selectedFile.value)
    const matchRes = await api('/distribution/match', 'POST', formData, undefined, 120_000)
    await syncMatchResult(matchRes, filename)
  } catch (e) {
    ElMessage.error((e as Error).message || '上传同步失败，请检查文件格式')
  } finally {
    loading.value = false
  }
}

const showSamples = import.meta.env.DEV
onMounted(() => {
  void loadBatches()
})

async function loadSample(sample: 'pass' | 'fail') {
  clearFile()
  loading.value = true
  try {
    const matchRes = await api(
      `/distribution/match?sample=${sample}`,
      'POST',
      undefined,
      undefined,
      120_000
    )
    await syncMatchResult(matchRes, sample === 'pass' ? '审核通过样例.xlsx' : '审核不通过样例.xlsx')
  } catch (e) {
    ElMessage.error((e as Error).message || '载入样本失败')
  } finally {
    loading.value = false
  }
}
</script>

<template>
  <div class="distribution-hub">
    <section class="panel import-panel dist-import-panel">
      <div class="history-import-guide">
        <h3>账号评级数据校准</h3>
        <div>
          <b>操作说明</b>
          <ul>
            <li>上传客户评级 Excel，系统自动对准库内账号并同步到数据看板。</li>
            <li>支持 .xlsx 工作簿，最大 50MB，单批最多 30 万行。</li>
            <li>
              表头必须与 17
              列模板逐列一致，否则整批无法导入；校准结果请在<strong>数据看板</strong>查看。
            </li>
            <li>库外未匹配行不会写入看板，同步后会弹窗提示。</li>
          </ul>
        </div>
        <section class="history-template-download">
          <el-button
            type="success"
            plain
            :icon="Download"
            :loading="templateLoading"
            @click="downloadTemplate"
          >
            下载导入模板
          </el-button>
          <span>空白 Excel 模板 · 请保留原表头填写</span>
        </section>
      </div>

      <label
        :class="['dropzone', { dragging, 'file-ready': !!selectedFile }]"
        @dragover.prevent="dragging = true"
        @dragleave.prevent="dragging = false"
        @drop.prevent="onDrop"
      >
        <input
          :key="pickerVersion"
          type="file"
          accept=".xlsx"
          :disabled="loading"
          aria-label="选择客户评级 Excel 工作簿"
          @change="onFileChange"
        />
        <span class="upload-symbol"
          ><el-icon :size="30"><Upload /></el-icon
        ></span>
        <h3>{{ selectedFile?.name || '将 Excel 拖到这里，或点击选择' }}</h3>
        <p>上传后自动对准并同步到数据看板 · 最大 50MB</p>
      </label>

      <div v-if="selectedFile" class="selected-file">
        <el-icon><Document /></el-icon>
        <span>
          <b>{{ selectedFile.name }}</b>
          <small>{{ fileSize(selectedFile.size) }} · 已准备好上传</small>
        </span>
        <el-button link :disabled="loading" @click="clearFile">移除</el-button>
      </div>

      <div v-if="loading" class="upload-feedback" role="status">
        <el-progress :percentage="100" :indeterminate="true" :show-text="false" />
        <p>正在对准并同步到校准看板，请稍候…</p>
      </div>

      <div class="upload-options">
        <el-checkbox v-model="exportOnUpload">上传后同时导出分发 Excel</el-checkbox>
        <el-checkbox v-if="exportOnUpload" v-model="includeOrgCol"
          >导出包含【匹配机构】列</el-checkbox
        >
      </div>

      <div v-if="showSamples" class="quick-samples">
        <span class="sample-label">开发样例：</span>
        <el-button type="primary" plain size="small" :loading="loading" @click="loadSample('pass')"
          >审核通过样例</el-button
        >
        <el-button type="danger" plain size="small" :loading="loading" @click="loadSample('fail')"
          >审核不通过样例</el-button
        >
      </div>

      <el-button
        type="primary"
        size="large"
        :loading="loading"
        :disabled="!selectedFile"
        @click="uploadAndSync"
      >
        {{ loading ? '正在同步…' : '上传并同步到校准看板' }}
      </el-button>
    </section>
    <section class="panel">
      <div class="panel-heading">
        <h3>
          校准批次 <em>{{ batches.length }}</em>
        </h3>
        <span>按北京日期记录，同一天多次导入各自成批</span>
      </div>
      <p v-if="!batchGroups.length" class="batch-empty">还没有校准批次。</p>
      <section v-for="group in batchGroups" :key="group.day" class="batch-day-group">
        <h4>{{ group.day }}</h4>
        <el-table :data="group.items" empty-text="暂无校准批次">
          <el-table-column prop="batch_label" label="批次" min-width="160" />
          <el-table-column prop="filename" label="来源文件" min-width="180" />
          <el-table-column label="总行数" min-width="90" align="right">
            <template #default="{ row }">{{ count(row.total) }}</template>
          </el-table-column>
          <el-table-column label="已同步" min-width="90" align="right">
            <template #default="{ row }">{{ count(row.synced) }}</template>
          </el-table-column>
          <el-table-column prop="actor_name" label="操作人" width="120" />
        </el-table>
      </section>
    </section>
    <RatingConflictDialog
      v-model="conflictVisible"
      :rows="conflictRows"
      @confirm="settleConflict"
      @cancel="settleConflict(null)"
    />
  </div>
</template>

<style scoped>
.distribution-hub {
  display: flex;
  flex-direction: column;
  gap: 16px;
  width: 100%;
}

.upload-options {
  display: flex;
  flex-wrap: wrap;
  gap: 16px;
  margin: 4px 0;
}

.quick-samples {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 8px 12px;
  background: #f8fafc;
  border-radius: 8px;
  border: 1px solid #e2e8f0;
}

.sample-label {
  font-size: 0.85rem;
  color: #475569;
  font-weight: 600;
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
