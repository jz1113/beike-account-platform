<script setup lang="ts">
import { computed, onUnmounted, ref, watch } from 'vue'
import { api, download } from '../api'
import { count } from '../utils/format'
import type { QuarkUploadReceipt } from '../types/quark'

const receipt = defineModel<QuarkUploadReceipt | null>({ required: true })
defineProps<{ global: boolean }>()
const emit = defineEmits<{ navigate: [page: string]; completed: [] }>()
const progressError = ref('')
const downloading = ref(false)
const downloadError = ref('')
const running = computed(() => ['QUEUED', 'RUNNING'].includes(receipt.value?.state || ''))
const hasExceptions = computed(() => !!(receipt.value?.rejected || receipt.value?.sheet_issues))
const title = computed(() => {
  if (receipt.value?.state === 'FAILED') return '授权表处理失败'
  if (running.value)
    return receipt.value?.state === 'QUEUED' ? '文件已接收，等待处理' : '正在校准授权信息'
  return hasExceptions.value || receipt.value?.pending ? '处理完成，有待处理事项' : '处理完成'
})
let timer: ReturnType<typeof setTimeout> | undefined
let disposed = false
let request = 0
async function refreshProgress() {
  clearTimeout(timer)
  const current = receipt.value
  if (!current?.job_id || !running.value) return
  const seq = ++request
  try {
    const job = await api('/quark/customer/jobs/' + current.job_id)
    if (disposed || seq !== request || receipt.value !== current) return
    receipt.value = { ...current, ...job, job_id: current.job_id }
    progressError.value = ''
    if (['COMPLETED', 'FAILED'].includes(job.state)) emit('completed')
  } catch (error) {
    if (!disposed && seq === request && receipt.value === current) {
      progressError.value = (error as Error).message
      timer = setTimeout(refreshProgress, 5000)
    }
  }
}
watch(
  () => receipt.value,
  (next, prev) => {
    ++request
    clearTimeout(timer)
    progressError.value = ''
    downloadError.value = ''
    if (running.value && next?.job_id) {
      const delay = next.job_id !== prev?.job_id ? 400 : 1000
      timer = setTimeout(refreshProgress, delay)
    }
  },
  { immediate: true }
)
onUnmounted(() => {
  disposed = true
  ++request
  clearTimeout(timer)
})
async function exceptions() {
  if (!receipt.value?.batch_id || downloading.value) return
  downloading.value = true
  downloadError.value = ''
  try {
    await download(
      '/quark/batches/' + receipt.value.batch_id + '/exceptions.xlsx',
      '授权异常-' + receipt.value.batch_id + '.xlsx'
    )
  } catch (error) {
    downloadError.value = (error as Error).message
  } finally {
    downloading.value = false
  }
}
</script>

<template>
  <section
    v-if="receipt"
    id="quark-submit-receipt"
    tabindex="-1"
    class="upload-receipt panel"
    aria-label="授权上传结果回执"
  >
    <div class="upload-receipt-summary" role="status" aria-live="polite" aria-atomic="true">
      <h2>{{ title }}</h2>
      <p class="upload-receipt-file">
        {{ receipt.filename }}<span v-if="receipt.job_id"> · 任务 #{{ receipt.job_id }}</span
        ><span v-if="receipt.batch_id"> · 批次 #{{ receipt.batch_id }}</span>
      </p>
      <p v-if="running">
        {{
          receipt.state === 'RUNNING'
            ? `已处理 ${count(receipt.processed ?? 0)} / ${count(receipt.total ?? 0)} 行。`
            : ''
        }}关闭页面不影响后台处理，结果会自动更新。
      </p>
      <p v-else-if="receipt.state === 'FAILED'">
        {{
          receipt.error || '处理未完成，请到「操作日志 → 夸克登记记录」查看原因并重试。'
        }}已提交的进度会保留。
      </p>
      <template v-else>
        <dl class="upload-receipt-metrics">
          <div>
            <dt>输入行</dt>
            <dd>{{ count(receipt.total ?? 0) }}</dd>
          </div>
          <div>
            <dt>新建</dt>
            <dd>{{ count(receipt.created ?? 0) }}</dd>
          </div>
          <div>
            <dt>匹配/覆盖</dt>
            <dd>{{ count(receipt.matched ?? 0) }}</dd>
          </div>
          <div>
            <dt>待人工确认</dt>
            <dd>{{ count(receipt.pending ?? 0) }}</dd>
          </div>
          <div>
            <dt>未入库</dt>
            <dd>{{ count(receipt.rejected ?? 0) }}</dd>
          </div>
          <div>
            <dt>表格问题</dt>
            <dd>{{ count(receipt.sheet_issues ?? 0) }}</dd>
          </div>
        </dl>
        <p v-if="receipt.pending">
          待确认行尚未写入目标档案。{{ global ? '请核对归属后处理。' : '请联系管理员核对归属。' }}
        </p>
        <p v-if="receipt.sheet_issues">表格问题单独计数，不计入输入行；请下载异常查看具体原因。</p>
      </template>
      <p v-if="progressError" class="upload-receipt-error">
        进度暂未更新：{{ progressError }}。正在重试，也可到「操作日志 → 夸克登记记录」查看。
      </p>
    </div>
    <div class="upload-receipt-actions">
      <button
        v-if="receipt.pending && global"
        type="button"
        class="btn-beike-green"
        style="height: 34px; padding: 0 14px; font-size: 13px"
        @click="emit('navigate', 'quark-batches')"
      >
        处理待确认
      </button>
      <button
        v-if="hasExceptions && receipt.batch_id"
        type="button"
        class="line-action"
        :disabled="downloading"
        @click="exceptions"
      >
        {{ downloading ? '正在下载…' : '下载异常' }}
      </button>
      <button type="button" class="line-action" @click="emit('navigate', 'quark-batches')">
        {{ running ? '查看后台任务' : '查看登记记录' }}
      </button>
      <button v-if="!running" type="button" class="line-action" @click="receipt = null">
        收起回执
      </button>
    </div>
    <p v-if="downloadError" class="upload-receipt-error" role="alert">
      {{ downloadError }}，请重试下载。
    </p>
  </section>
</template>
