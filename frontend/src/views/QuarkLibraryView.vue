<script setup lang="ts">
import { computed, ref } from 'vue'
import { ElDatePicker } from 'element-plus/es/components/date-picker/index'
import { ElDialog } from 'element-plus/es/components/dialog/index'
import { ElSelect, ElOption } from 'element-plus/es/components/select/index'
import { ElTable, ElTableColumn } from 'element-plus/es/components/table/index'
import 'element-plus/es/components/date-picker/style/css'
import 'element-plus/es/components/dialog/style/css'
import 'element-plus/es/components/select/style/css'
import 'element-plus/es/components/table/style/css'
import 'element-plus/es/components/table-column/style/css'
import { api, download } from '../api'
import { ElMessage } from '../plugins/element'
import { useLoader } from '../composables/useLoader'
import { beijingToday, count } from '../utils/format'
import { validHomepage } from '../utils/account'
import { uploadFileIssue } from '../utils/submission'
import QuarkUploadForms from '../components/QuarkUploadForms.vue'
import QuarkUploadReceipt from '../components/QuarkUploadReceipt.vue'
import type { QuarkUploadReceipt as QuarkReceiptModel } from '../types/quark'

const emit = defineEmits<{ loaded: [] }>()

const data = ref<any>({
  items: [],
  total: 0,
  next: 0,
  summary: { total: 0, success: 0, authorizing: 0, failed: 0, revoked: 0 }
})
const platform = ref('')
const linked = ref('')
const channelResult = ref('')
const query = ref('')
const submitStart = ref('')
const submitEnd = ref('')
const linkedStart = ref('')
const linkedEnd = ref('')
const after = ref(0)
const trail = ref<number[]>([])
const appliedQuery = ref('')

const exportBusy = ref(false)
const uploadOpen = ref(false)
const uploadBusy = ref(false)
const templateBusy = ref(false)
const uploadError = ref('')
const customerFile = ref<File>()
const receipt = ref<QuarkReceiptModel | null>(null)

const submitRange = computed({
  get(): [string, string] | undefined {
    if (!submitStart.value && !submitEnd.value) return undefined
    return [submitStart.value, submitEnd.value]
  },
  set(value: [string, string] | null | undefined) {
    submitStart.value = value?.[0] || ''
    submitEnd.value = value?.[1] || ''
  }
})

const linkedRange = computed({
  get(): [string, string] | undefined {
    if (!linkedStart.value && !linkedEnd.value) return undefined
    return [linkedStart.value, linkedEnd.value]
  },
  set(value: [string, string] | null | undefined) {
    linkedStart.value = value?.[0] || ''
    linkedEnd.value = value?.[1] || ''
  }
})

function filterParams() {
  const params = new URLSearchParams()
  if (platform.value) params.set('platform', platform.value)
  if (linked.value) params.set('linked', linked.value)
  if (channelResult.value) params.set('channel_result', channelResult.value)
  if (submitStart.value) params.set('submit_auth_start', submitStart.value)
  if (submitEnd.value) params.set('submit_auth_end', submitEnd.value)
  if (linkedStart.value) params.set('linked_start', linkedStart.value)
  if (linkedEnd.value) params.set('linked_end', linkedEnd.value)
  if (query.value.trim()) params.set('q', query.value.trim())
  return params
}

const { loading, refresh: load } = useLoader(
  () => {
    const params = filterParams()
    appliedQuery.value = params.toString()
    if (after.value) params.set('after', String(after.value))
    return api('/quark/library?' + params)
  },
  (result) => {
    data.value = result
    emit('loaded')
  }
)

function search() {
  after.value = 0
  trail.value = []
  void load()
}

function resetFilters() {
  platform.value = ''
  linked.value = ''
  channelResult.value = ''
  query.value = ''
  submitStart.value = ''
  submitEnd.value = ''
  linkedStart.value = ''
  linkedEnd.value = ''
  search()
}

function nextPage() {
  if (loading.value || !data.value.next) return
  trail.value.push(after.value)
  after.value = data.value.next
  void load()
}

function previousPage() {
  if (loading.value || !trail.value.length) return
  after.value = trail.value.pop() || 0
  void load()
}

async function exportLibrary() {
  if (loading.value || exportBusy.value) return
  exportBusy.value = true
  try {
    const suffix = appliedQuery.value ? '?' + appliedQuery.value : ''
    await download('/quark/library.xlsx' + suffix, '夸克授权库-' + beijingToday() + '.xlsx')
  } catch (e) {
    ElMessage.error('导出失败：' + (e as Error).message)
  } finally {
    exportBusy.value = false
  }
}

function openUploadDialog() {
  uploadError.value = ''
  customerFile.value = undefined
  uploadOpen.value = true
}

function handlePickedFile(file: File, target: 'book' | 'zip' | 'customer') {
  if (target !== 'customer' || uploadBusy.value) return
  uploadError.value = uploadFileIssue(file, 'customer')
  if (uploadError.value) {
    customerFile.value = undefined
    return
  }
  customerFile.value = file
}

async function downloadTemplate() {
  if (templateBusy.value) return
  templateBusy.value = true
  uploadError.value = ''
  try {
    await download('/quark/customer-template.xlsx', '客户授权信息导入模板.xlsx')
  } catch (e) {
    uploadError.value = '模板下载失败：' + (e as Error).message
  } finally {
    templateBusy.value = false
  }
}

async function uploadCustomer() {
  if (uploadBusy.value) return
  uploadError.value = ''
  if (!customerFile.value) {
    uploadError.value = '请选择客户授权信息表（.xlsx 或 .csv，最大 50MB）'
    return
  }
  uploadBusy.value = true
  try {
    const body = new FormData()
    body.append('file', customerFile.value)
    const res = await api('/quark/customer?async=1', 'POST', body, undefined, 300_000)
    receipt.value = {
      filename: customerFile.value.name,
      kind: 'CUSTOMER',
      state: 'QUEUED',
      job_id: res.job_id
    }
    customerFile.value = undefined
    uploadOpen.value = false
  } catch (e) {
    uploadError.value = (e as Error).message
  } finally {
    uploadBusy.value = false
  }
}

function shortHome(url?: string) {
  if (!url) return '—'
  try {
    const parsed = new URL(url)
    const tail = parsed.pathname.replace(/\/$/, '').slice(-8)
    return parsed.hostname.replace(/^www\./, '') + '/…' + tail
  } catch {
    return url.length > 32 ? url.slice(0, 26) + '…' : url
  }
}

function authTagClass(val?: string) {
  if (val === '授权成功') return 'ok'
  if (val === '授权失败' || val === '解除授权') return 'no'
  return 'wait'
}

void load()
defineExpose({ refresh: load })
</script>

<template>
  <QuarkUploadReceipt v-model="receipt" :global="true" @completed="search" />

  <div class="history-overview" :aria-busy="loading">
    <div class="history-metric accepted">
      <div class="history-metric-value">
        <span>夸克授权库有效账号</span><strong>{{ count(data.summary?.total) }}</strong>
      </div>
      <p class="history-overview-note">
        授权成功 {{ count(data.summary?.success) }} · 授权中
        {{ count(data.summary?.authorizing) }} · 授权失败 {{ count(data.summary?.failed) }} ·
        解除授权
        {{
          count(data.summary?.revoked)
        }}。客户授权表上传后自动同步并覆盖旧数据，供应商登记时自动匹配本库。
      </p>
    </div>
  </div>

  <section class="panel">
    <div class="panel-heading">
      <div>
        <h3>夸克授权库</h3>
        <p class="muted">
          贝壳管理员上传的客户授权表自动沉淀至本库；同平台同主页支持新数据覆盖旧数据
        </p>
      </div>
      <div class="history-heading-actions">
        <el-button class="btn-beike-green-soft" :disabled="uploadBusy" @click="openUploadDialog">
          上传客户授权表
        </el-button>
        <el-button class="btn-beike-green" :disabled="loading || exportBusy" @click="exportLibrary">
          {{ exportBusy ? '正在导出…' : '导出授权库数据' }}
        </el-button>
      </div>
    </div>

    <div class="library-filters">
      <div>
        <label>平台</label>
        <el-select v-model="platform" aria-label="平台" @change="search">
          <el-option label="全部平台" value="" />
          <el-option label="抖音" value="抖音" />
          <el-option label="小红书" value="小红书" />
        </el-select>
      </div>
      <div>
        <label>关联情况</label>
        <el-select v-model="linked" aria-label="关联情况" @change="search">
          <el-option label="全部" value="" />
          <el-option label="待关联" value="pending" />
          <el-option label="已关联" value="linked" />
        </el-select>
      </div>
      <div>
        <label>渠道结果</label>
        <el-select v-model="channelResult" aria-label="渠道结果" @change="search">
          <el-option label="全部" value="" />
          <el-option label="授权中" value="uncalibrated" />
          <el-option label="授权成功" value="授权成功" />
          <el-option label="授权失败" value="授权失败" />
          <el-option label="解除授权" value="解除授权" />
        </el-select>
      </div>
      <div class="library-date-field">
        <label>提交授权时间</label>
        <el-date-picker
          v-model="submitRange"
          type="daterange"
          value-format="YYYY-MM-DD"
          range-separator="至"
          start-placeholder="开始日期"
          end-placeholder="结束日期"
          unlink-panels
          clearable
          aria-label="提交授权时间"
          :editable="false"
          @change="search"
        />
      </div>
      <div class="library-date-field">
        <label>后台关联时间</label>
        <el-date-picker
          v-model="linkedRange"
          type="daterange"
          value-format="YYYY-MM-DD"
          range-separator="至"
          start-placeholder="开始日期"
          end-placeholder="结束日期"
          unlink-panels
          clearable
          aria-label="后台关联时间"
          :editable="false"
          @change="search"
        />
      </div>
      <div class="history-keyword">
        <label>关键词</label>
        <el-input
          v-model="query"
          aria-label="关键词"
          placeholder="搜索账号名称 / 作者 / 外站 ID / 主页 / 文件"
          clearable
          @clear="search"
          @keyup.enter="search"
        />
      </div>
      <div class="history-filter-actions">
        <el-button type="primary" @click="search">查询</el-button>
        <el-button @click="resetFilters">重置</el-button>
      </div>
    </div>

    <p class="history-result-count">筛选结果：{{ count(data.total) }} 条</p>

    <el-table
      :data="data.items"
      v-loading="loading && !data.items.length"
      stripe
      empty-text="暂无夸克授权库数据，请先上传客户授权表"
    >
      <el-table-column prop="platform" label="平台" width="75" />
      <el-table-column prop="account_name" label="账号名称" min-width="130" show-overflow-tooltip />
      <el-table-column prop="author_name" label="作者名称" min-width="130" show-overflow-tooltip />
      <el-table-column prop="domain" label="领域" width="90" show-overflow-tooltip />
      <el-table-column label="主页链接" min-width="220" class-name="history-homepage-cell">
        <template #default="{ row }">
          <a
            v-if="validHomepage(row.homepage)"
            :href="row.homepage"
            target="_blank"
            rel="noopener noreferrer"
            :title="row.homepage"
          >
            {{ shortHome(row.homepage) }}
          </a>
          <span v-else>{{ row.homepage || '—' }}</span>
        </template>
      </el-table-column>
      <el-table-column label="关联情况" width="90">
        <template #default="{ row }">
          <span class="table-status" :class="row.linked_at ? 'ok' : 'wait'">
            {{ row.linked_at ? '已关联' : '待关联' }}
          </span>
        </template>
      </el-table-column>
      <el-table-column label="渠道结果" width="95">
        <template #default="{ row }">
          <span class="table-status" :class="authTagClass(row.platform_auth)">
            {{ row.platform_auth || '授权中' }}
          </span>
        </template>
      </el-table-column>
      <el-table-column label="提交授权时间" width="165">
        <template #default="{ row }">{{ row.submit_auth_at || '—' }}</template>
      </el-table-column>
      <el-table-column label="后台关联时间" width="165">
        <template #default="{ row }">{{ row.linked_at || '待关联' }}</template>
      </el-table-column>
      <el-table-column prop="filename" label="来源文件" min-width="150" show-overflow-tooltip />
      <el-table-column label="最近同步时间" width="165">
        <template #default="{ row }">{{ row.updated_at || '—' }}</template>
      </el-table-column>
    </el-table>

    <div class="pager">
      <span>第 {{ trail.length + 1 }} 页 · 每页 50 条</span>
      <el-button :disabled="!trail.length || loading" @click="previousPage">上一页</el-button>
      <el-button :disabled="!data.next || loading" @click="nextPage">下一页</el-button>
    </div>
  </section>

  <el-dialog
    v-model="uploadOpen"
    title="上传客户授权信息表"
    width="min(780px, 94vw)"
    align-center
    :close-on-click-modal="false"
    :close-on-press-escape="!uploadBusy"
    :show-close="!uploadBusy"
    destroy-on-close
  >
    <QuarkUploadForms
      mode="customer"
      :global="true"
      :suppliers="[]"
      :busy="uploadBusy"
      :template-busy="templateBusy"
      :upload-error="uploadError"
      :customer-file="customerFile"
      @download-template="downloadTemplate"
      @pick-file="handlePickedFile"
      @view-batches="uploadOpen = false"
    />
    <template #footer>
      <button type="button" class="btn-glass" :disabled="uploadBusy" @click="uploadOpen = false">
        取消
      </button>
      <button type="button" class="btn-beike-green" :disabled="uploadBusy" @click="uploadCustomer">
        {{ uploadBusy ? '正在上传…' : '上传客户授权表' }}
      </button>
    </template>
  </el-dialog>
</template>

<style scoped>
.library-filters {
  display: flex;
  flex-wrap: wrap;
  align-items: flex-end;
  gap: 12px;
  margin-bottom: 12px;
}

.library-filters > div {
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.library-filters label {
  font-size: 12px;
  font-weight: 600;
  color: #475569;
}

.library-filters :deep(.el-select) {
  width: 132px;
}

.library-date-field :deep(.el-date-editor) {
  width: 250px;
}
</style>
