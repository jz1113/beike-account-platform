<script setup lang="ts">
import { ref } from 'vue'
import { ElProgress } from 'element-plus/es/components/progress/index'
import 'element-plus/es/components/progress/style/css'
import { ElMessage, ElMessageBox } from '../plugins/element'
import { Upload, Download, Document } from '@element-plus/icons-vue'
import { api, download } from '../api'
import { fileSize } from '../utils/format'
import { uploadFileIssue } from '../utils/submission'

const emit = defineEmits<{
  synced: [payload: { distributeDate?: string; synced?: number; batchId?: number }]
}>()

const loading = ref(false)
const templateLoading = ref(false)
const selectedFile = ref<File | null>(null)
const dragging = ref(false)
const pickerVersion = ref(0)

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
  const issue = uploadFileIssue(chosen, 'book')
  if (issue) {
    ElMessage.error(issue)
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

const SYNC_TIMEOUT_MS = 300_000

type SyncReceipt = {
  total: number
  matched: number
  synced: number
  skipped_manual?: number
  skipped_unexported?: number
  overwritten?: number
  batch_id?: number
}

function emitSynced(synced: number, distributeDate: string, batchId?: number) {
  emit('synced', { distributeDate, synced, batchId })
}

async function finishSync(confirmRes: SyncReceipt, distributeDate: string) {
  const unmatched = confirmRes.total - confirmRes.matched
  const skippedManual = confirmRes.skipped_manual ?? 0
  const skippedUnexported = confirmRes.skipped_unexported ?? 0
  const overwritten = confirmRes.overwritten ?? 0
  const notes: string[] = []
  if (unmatched > 0) notes.push(`${unmatched} 条库外未匹配（未写入看板）`)
  if (skippedManual > 0) notes.push(`${skippedManual} 条与人工评级冲突，已保留人工结果`)
  if (skippedUnexported > 0) notes.push(`${skippedUnexported} 条命中尚未导出的账号，未写入看板`)
  if (overwritten > 0) notes.push(`${overwritten} 条已按新表覆盖原评级`)
  clearFile()
  const wroteAccounts = confirmRes.synced > 0
  if (notes.length || !wroteAccounts) {
    if (wroteAccounts) ElMessage.success(`已同步 ${confirmRes.synced} 条到校准看板`)
    const summary = wroteAccounts
      ? `${confirmRes.synced} 条已同步到校准看板`
      : '本次没有账号写入数据看板'
    try {
      await ElMessageBox.alert(
        [`共 ${confirmRes.total} 条，${summary}`, ...notes].join('。') + '。',
        '同步结果',
        { type: 'warning', confirmButtonText: wroteAccounts ? '前往数据看板' : '知道了' }
      )
    } catch (reason) {
      if (reason === 'cancel' || reason === 'close') return
      throw reason
    }
  } else {
    ElMessage.success(`已同步 ${confirmRes.synced} 条到校准看板，正在跳转…`)
  }
  if (wroteAccounts) emitSynced(confirmRes.synced, distributeDate, confirmRes.batch_id)
}

async function syncMatchResult(matchRes: any, filename: string) {
  const summary = matchRes.summary || emptySummary()
  const confirmRes = await api(
    '/distribution/confirm',
    'POST',
    {
      rows: matchRes.rows || [],
      filter_org: 'ALL',
      filter_status: 'ALL',
      filter_level: 'ALL',
      filename
    },
    undefined,
    SYNC_TIMEOUT_MS
  )
  await finishSync(confirmRes, summary.current_beijing_day)
}

async function uploadAndSync() {
  if (!selectedFile.value) return
  loading.value = true
  try {
    const formData = new FormData()
    formData.append('file', selectedFile.value)
    const confirmRes = await api(
      '/distribution/match?sync=1',
      'POST',
      formData,
      undefined,
      SYNC_TIMEOUT_MS
    )
    await finishSync(confirmRes, confirmRes.current_beijing_day)
  } catch (e) {
    ElMessage.error((e as Error).message || '上传同步失败，请检查文件格式')
  } finally {
    loading.value = false
  }
}

const showSamples = import.meta.env.DEV

async function loadSample(sample: 'pass' | 'fail') {
  clearFile()
  loading.value = true
  try {
    const matchRes = await api(
      `/distribution/match?sample=${sample}`,
      'POST',
      undefined,
      undefined,
      SYNC_TIMEOUT_MS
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
            <li>上传客户评级 Excel，系统严格按截断 ? 后的主页链接对准库内账号并同步到数据看板。</li>
            <li>支持 .xlsx 工作簿，最大 50MB，单批最多 30 万行。表头一致的工作表都会导入。</li>
            <li>
              表头须与 16
              列模板逐列一致；说明页等表头不同的工作表会跳过。审核状态可以是审核通过、审核不通过或待审核。分发时间按上传当天自动匹配，无需填写。本次表格会覆盖已匹配账号的评级，同时更新账号评级校准数据库供夸克授权自动校准使用，校准结果请在<strong>数据看板</strong>查看。
            </li>
            <li>
              与人工评级冲突的行保留人工结果，并在回执中提示。库外未匹配行带有效主页与等级时会记入账号评级校准数据库。
            </li>
          </ul>
        </div>
        <section class="history-template-download">
          <el-button
            class="btn-beike-green-soft"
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
        class="btn-beike-green"
        size="large"
        :loading="loading"
        :disabled="!selectedFile"
        @click="uploadAndSync"
      >
        {{ loading ? '正在同步…' : '上传并同步到校准看板' }}
      </el-button>
    </section>
  </div>
</template>

<style scoped>
.distribution-hub {
  display: flex;
  flex-direction: column;
  gap: 16px;
  width: 100%;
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
</style>
