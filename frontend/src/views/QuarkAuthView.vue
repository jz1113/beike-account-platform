<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { ElDialog } from 'element-plus/es/components/dialog/index'
import { ElDrawer } from 'element-plus/es/components/drawer/index'
import { ElSelect, ElOption } from 'element-plus/es/components/select/index'
import { ElTimeline, ElTimelineItem } from 'element-plus/es/components/timeline/index'
import 'element-plus/es/components/dialog/style/css'
import 'element-plus/es/components/drawer/style/css'
import 'element-plus/es/components/select/style/css'
import 'element-plus/es/components/timeline/style/css'
import 'element-plus/es/components/timeline-item/style/css'
import { ElMessage } from '../plugins/element'
import { api, download } from '../api'
import { validHomepage } from '../utils/account'
import { homepageIssue, uploadFileIssue } from '../utils/submission'
import { quarkNextStep } from '../utils/quark'
import type { NavPreset } from '../types/navigation'
import WorkspaceLoading from '../components/WorkspaceLoading.vue'
import QuarkUploadForms from '../components/QuarkUploadForms.vue'
import { useTaskCounts } from '../composables/useTaskCounts'
import { aliasOrgName, allOrgsLabel, orgFieldLabel } from '../utils/orgAlias'
import { Search, Filter, ArrowDown } from '@element-plus/icons-vue'
import { count, date } from '../utils/format'
import { copyText } from '../utils/clipboard'
import WorkspaceEmptyState from '../components/WorkspaceEmptyState.vue'
import type { QuarkFilters, QuarkUploadReceipt } from '../types/quark'

const emit = defineEmits<{
  loaded: []
  receipt: [result: QuarkUploadReceipt]
  navigate: [page: string, preset: NavPreset]
}>()
const props = defineProps<{
  user: any
  organizations: any[]
  global: boolean
  form?: 'batch' | 'single' | 'customer'
  canRegister?: boolean
  confirmCount?: number | null
  presetOrgId?: number
  presetFilters?: QuarkFilters
  presetToken?: number
}>()

const items = ref<any[]>([])
function accountInitial(name?: string) {
  return (name?.replace(/^[【\[].*?[】\]]\s*/, '') || '账').slice(0, 1)
}
const total = ref(0)
const loading = ref(false)
const loadFailed = ref(false)
const busy = ref(false)
const templateBusy = ref(false)
const uploadError = ref('')
const pageSize = ref(24)
const after = ref(0)
const trail = ref<number[]>([])
const moreFilters = ref(false)
const advancedCount = computed(
  () =>
    Number(!!filterNature.value) +
    Number(!!platform.value) +
    Number(!!linked.value) +
    Number(!!channelResult.value) +
    Number(!!tag.value)
)
const q = ref('')
const filterNature = ref('')
const platform = ref('')
const linked = ref('')
const channelResult = ref('')
const tag = ref('')
const orgFilter = ref(0)
const importNature = ref('普通账号')
const importOrgId = ref<number | undefined>()
const workbook = ref<File>()
const images = ref<File>()
const customerFile = ref<File>()
const detailOpen = ref(false)
const current = ref<any>(null)
const events = ref<any[]>([])
const shotUrl = ref('')
const shotDownloading = ref(false)
async function downloadScreenshot() {
  if (!current.value?.has_screenshot || shotDownloading.value) return
  const id = current.value.id
  shotDownloading.value = true
  try {
    await download('/quark/authorizations/' + id + '/screenshot', '私信截图-' + id)
  } catch (e) {
    ElMessage.error('截图下载失败：' + (e as Error).message)
  } finally {
    shotDownloading.value = false
  }
}
const confirmationId = ref(0)
const confirmationLoading = ref(false)
const confirmationFailed = ref(false)
const detailLoading = ref(false)
const detailFailed = ref(false)
const nextStep = computed(() =>
  current.value ? quarkNextStep(current.value, props.global, confirmationId.value) : null
)
const nextActionLabel = computed(
  () =>
    ({ confirm: '核对这条归属记录', sync: '上传客户授权表', records: '查看登记记录' })[
      nextStep.value?.action as 'confirm' | 'sync' | 'records'
    ] || ''
)
function followNextStep() {
  if (!props.global || !nextStep.value?.action) return
  const action = nextStep.value.action
  detailOpen.value = false
  if (action === 'sync') openCustomer()
  else
    emit('navigate', 'quark-batches', {
      quarkConfirmationId: action === 'confirm' ? confirmationId.value : undefined
    })
}
const taskViews = [
  { key: 'all', label: '全部' },
  { key: 'pending', label: '待关联' },
  { key: 'uncalibrated', label: '待结果同步' },
  { key: 'failed', label: '授权失败' },
  { key: 'revoked', label: '解除授权' }
] as const
const selectedTaskView = computed(() => {
  if (!linked.value && !channelResult.value) return 'all'
  if (linked.value === 'pending' && !channelResult.value) return 'pending'
  if (!linked.value)
    return (
      { uncalibrated: 'uncalibrated', 授权失败: 'failed', 解除授权: 'revoked' }[
        channelResult.value as 'uncalibrated' | '授权失败' | '解除授权'
      ] || ''
    )
  return ''
})
function applyTaskParams(params: URLSearchParams, key: string) {
  params.delete('linked')
  params.delete('channel_result')
  if (key === 'pending') params.set('linked', 'pending')
  if (key === 'uncalibrated') params.set('channel_result', 'uncalibrated')
  if (key === 'failed') params.set('channel_result', '授权失败')
  if (key === 'revoked') params.set('channel_result', '解除授权')
}
const taskCounts = useTaskCounts(
  taskViews.map((view) => view.key),
  async (key, scope) => {
    const params = new URLSearchParams(scope)
    params.set('limit', '1')
    applyTaskParams(params, key)
    const data = await api('/quark/authorizations?' + params)
    return typeof data.total === 'number' ? data.total : null
  }
)
function refreshCounts() {
  void taskCounts.refresh(query(0))
}
async function refreshPage() {
  if (props.form) return
  refreshCounts()
  await load()
}
function selectTaskView(key: string) {
  linked.value = key === 'pending' ? 'pending' : ''
  channelResult.value =
    { uncalibrated: 'uncalibrated', failed: '授权失败', revoked: '解除授权' }[
      key as 'uncalibrated' | 'failed' | 'revoked'
    ] || ''
  search()
}

const emptySingle = () => ({
  nature: '普通账号',
  reporter: '',
  quark_nickname: '',
  quark_id: '',
  domain: '',
  platform: '抖音',
  external_nickname: '',
  external_id: '',
  homepage: '',
  supplier_level: '',
  supplier_submit_text: ''
})
const single = ref(emptySingle())
const singleShot = ref<File>()

const suppliers = computed(() => props.organizations.filter((item) => item.kind === 'SUPPLIER'))
const canImport = computed(
  () =>
    props.canRegister ??
    (props.global || (props.user?.can_import && props.user?.org_kind === 'SUPPLIER'))
)
const uploadModal = ref<'' | 'batch' | 'single' | 'customer'>('')
const activeUploadTitle = computed(() => {
  const mode = props.form || uploadModal.value
  if (mode === 'batch') return '批量登记授权档案'
  if (mode === 'single') return '单条授权登记'
  if (mode === 'customer') return '上传客户授权信息表'
  return ''
})
function openBatch() {
  uploadError.value = ''
  if (!props.form) uploadModal.value = 'batch'
  else emit('navigate', 'quark-batch', {})
}
function openSingle() {
  uploadError.value = ''
  if (!props.form) uploadModal.value = 'single'
  else emit('navigate', 'quark-single', {})
}
function openCustomer() {
  uploadError.value = ''
  if (!props.form) uploadModal.value = 'customer'
  else emit('navigate', 'quark-customer', {})
}
const hasNext = computed(() => items.value.length === pageSize.value)
const showPager = computed(() => trail.value.length > 0 || hasNext.value)
const filtered = computed(
  () =>
    !!(
      q.value.trim() ||
      filterNature.value ||
      platform.value ||
      linked.value ||
      channelResult.value ||
      tag.value ||
      orgFilter.value
    )
)

function levelText(value: string) {
  if (value === '2') return '25年账号'
  return value || '—'
}

function authClass(value: string) {
  if (value === '授权成功') return 'ok'
  if (value === '授权失败' || value === '解除授权') return 'no'
  return 'wait'
}

function authText(value: string) {
  return value || '—'
}

function query(cursor: number) {
  const params = new URLSearchParams({ limit: String(pageSize.value) })
  if (filterNature.value) params.set('nature', filterNature.value)
  if (platform.value) params.set('platform', platform.value)
  if (linked.value) params.set('linked', linked.value)
  if (channelResult.value) params.set('channel_result', channelResult.value)
  if (tag.value) params.set('tag', tag.value)
  if (props.global && orgFilter.value) params.set('org_id', String(orgFilter.value))
  if (q.value.trim()) params.set('q', q.value.trim())
  if (cursor) params.set('after', String(cursor))
  return params.toString()
}

let sequence = 0
async function load() {
  const request = ++sequence
  loading.value = true
  loadFailed.value = false
  try {
    const list = await api('/quark/authorizations?' + query(after.value))
    if (request !== sequence) return
    items.value = list.items || []
    total.value = Number(list.total || 0)
    emit('loaded')
  } catch (e) {
    if (request !== sequence) return
    loadFailed.value = true
    items.value = []
    ElMessage.error((e as Error).message)
  } finally {
    if (request === sequence) loading.value = false
  }
}

function search() {
  trail.value = []
  after.value = 0
  void load()
  refreshCounts()
}

function nextPage() {
  const last = items.value[items.value.length - 1]
  if (!last) return
  trail.value.push(after.value)
  after.value = last.id
  void load()
}

function previousPage() {
  after.value = trail.value.pop() || 0
  void load()
}

function clearAdvanced(key: 'filterNature' | 'platform' | 'linked' | 'channelResult' | 'tag') {
  const fields = { filterNature, platform, linked, channelResult, tag }
  fields[key].value = ''
  search()
}

function resetFilters() {
  q.value = ''
  filterNature.value = ''
  platform.value = ''
  linked.value = ''
  channelResult.value = ''
  tag.value = ''
  orgFilter.value = 0
  search()
}

const copyId = (id: string) => copyText(id, '外站 ID')

let detailRequest = 0
function clearDetail() {
  ++detailRequest
  if (shotUrl.value) URL.revokeObjectURL(shotUrl.value)
  shotUrl.value = ''
}
watch(
  detailOpen,
  (open) => {
    if (!open) clearDetail()
  },
  { flush: 'sync' }
)
onUnmounted(() => {
  ++sequence
  clearDetail()
})
async function openDetail(row: any) {
  clearDetail()
  const request = detailRequest
  current.value = row
  detailOpen.value = true
  events.value = []
  shotUrl.value = ''
  confirmationId.value = 0
  detailLoading.value = true
  detailFailed.value = false
  confirmationLoading.value = props.global
  confirmationFailed.value = false
  if (props.global)
    void api('/quark/confirmations')
      .then((result) => {
        if (request !== detailRequest) return
        const match = (result.items || []).find((entry: any) =>
          (entry.choices || []).some((choice: any) => Number(choice.id) === Number(row.id))
        )
        confirmationId.value = match ? Number(match.id) : 0
      })
      .catch(() => {
        if (request === detailRequest) confirmationFailed.value = true
      })
      .finally(() => {
        if (request === detailRequest) confirmationLoading.value = false
      })
  try {
    const result = await api('/quark/authorizations/' + row.id + '/events')
    if (request !== detailRequest) return
    events.value = result.items || []
  } catch (e) {
    if (request !== detailRequest) return
    detailFailed.value = true
    ElMessage.error((e as Error).message)
  } finally {
    if (request === detailRequest) detailLoading.value = false
  }
  if (request !== detailRequest || !row.has_screenshot) return
  try {
    const response = await fetch('/api/quark/authorizations/' + row.id + '/screenshot', {
      credentials: 'include'
    })
    if (!response.ok) return
    const kind = response.headers.get('content-type') || ''
    if (!kind.startsWith('image/')) return
    const blob = await response.blob()
    if (request === detailRequest) shotUrl.value = URL.createObjectURL(blob)
  } catch {
    if (request === detailRequest) shotUrl.value = ''
  }
}

function eventText(raw: string) {
  if (!raw) return ''
  try {
    const data = JSON.parse(raw)
    const parts = [
      data.submit_auth_at ? '提交授权 ' + data.submit_auth_at : '',
      data.linked_at ? '关联 ' + data.linked_at : '待关联',
      data.customer_level === '2' ? '25年账号' : data.customer_level,
      data.auth_douyin ? '抖音' + data.auth_douyin : '',
      data.auth_xiaohongshu ? '小红书' + data.auth_xiaohongshu : '',
      data.auth_dianping ? '点评' + data.auth_dianping : '',
      data.auth_ctrip ? '携程' + data.auth_ctrip : ''
    ].filter(Boolean)
    return parts.join(' · ') || raw
  } catch {
    return raw
  }
}

async function downloadTemplate() {
  if (templateBusy.value) return
  templateBusy.value = true
  uploadError.value = ''
  try {
    await download(
      '/quark/template.xlsx?nature=' + encodeURIComponent(importNature.value),
      importNature.value + '导入模板.xlsx'
    )
  } catch (e) {
    uploadError.value = '模板下载失败：' + (e as Error).message
  } finally {
    templateBusy.value = false
  }
}

async function uploadSupplier() {
  if (busy.value) return
  uploadError.value = ''
  if (!workbook.value) {
    uploadError.value = '请选择填写好的 .xlsx 授权登记表'
    return
  }
  if (props.global && !importOrgId.value) {
    uploadError.value = '请选择供应商机构'
    return
  }
  busy.value = true
  try {
    const body = new FormData()
    body.append('nature', importNature.value)
    body.append('file', workbook.value)
    if (images.value) body.append('images', images.value)
    if (props.global && importOrgId.value) body.append('org_id', String(importOrgId.value))
    const result = await api('/quark/supplier', 'POST', body, undefined, 180_000)
    emit('receipt', {
      ...result,
      filename: workbook.value.name,
      kind: 'SUPPLIER',
      state: 'COMPLETED'
    })
    workbook.value = undefined
    images.value = undefined
    uploadModal.value = ''
    void refreshPage()
  } catch (e) {
    uploadError.value = (e as Error).message
  } finally {
    busy.value = false
  }
}

async function uploadSingle() {
  if (busy.value) return
  uploadError.value = ''
  const required = [
    ['登记人', single.value.reporter],
    ['夸克昵称', single.value.quark_nickname],
    ['夸克 ID', single.value.quark_id],
    ['外站昵称', single.value.external_nickname],
    ['外站 ID', single.value.external_id],
    ['主页链接', single.value.homepage]
  ].filter(([, value]) => !value.trim())
  if (required.length) {
    uploadError.value = '请补全：' + required.map(([label]) => label).join('、')
    return
  }
  const issue = homepageIssue(single.value.homepage, single.value.platform)
  if (issue) {
    uploadError.value = issue
    return
  }
  if (!singleShot.value) {
    uploadError.value = '请选择私信截图（JPG、PNG、GIF、WebP，最大 8MB）'
    return
  }
  if (props.global && !importOrgId.value) {
    uploadError.value = '请选择供应商机构'
    return
  }
  busy.value = true
  try {
    const body = new FormData()
    Object.entries(single.value).forEach(([key, value]) => body.append(key, value))
    body.append('screenshot', singleShot.value)
    if (props.global && importOrgId.value) body.append('org_id', String(importOrgId.value))
    const result = await api('/quark/supplier/single', 'POST', body, undefined, 180_000)
    emit('receipt', {
      ...result,
      filename: single.value.external_nickname || '单条授权登记',
      kind: 'SUPPLIER',
      state: 'COMPLETED'
    })
    singleShot.value = undefined
    single.value = emptySingle()
    uploadModal.value = ''
    void refreshPage()
  } catch (e) {
    uploadError.value = (e as Error).message
  } finally {
    busy.value = false
  }
}

async function uploadCustomer() {
  if (busy.value) return
  uploadError.value = ''
  if (!customerFile.value) {
    uploadError.value = '请选择客户授权信息表（.xlsx，最大 50MB）'
    return
  }
  busy.value = true
  try {
    const body = new FormData()
    body.append('file', customerFile.value)
    const result = await api('/quark/customer?async=1', 'POST', body)
    emit('receipt', {
      filename: customerFile.value.name,
      kind: 'CUSTOMER',
      state: 'QUEUED',
      job_id: result.job_id
    })
    customerFile.value = undefined
    uploadModal.value = ''
  } catch (e) {
    uploadError.value = (e as Error).message
  } finally {
    busy.value = false
  }
}

function handlePickedFile(file: File, target: 'book' | 'zip' | 'customer' | 'shot') {
  if (busy.value) return
  uploadError.value = uploadFileIssue(file, target)
  if (uploadError.value) {
    if (target === 'book') workbook.value = undefined
    if (target === 'zip') images.value = undefined
    if (target === 'customer') customerFile.value = undefined
    if (target === 'shot') singleShot.value = undefined
    return
  }
  if (target === 'book') workbook.value = file
  if (target === 'zip') images.value = file
  if (target === 'customer') customerFile.value = file
  if (target === 'shot') singleShot.value = file
}

function applyPreset() {
  if (!props.presetToken) return
  orgFilter.value = props.presetOrgId || 0
  linked.value = props.presetFilters?.linked || ''
  channelResult.value = props.presetFilters?.channelResult || ''
  tag.value = props.presetFilters?.tag || ''
}
onMounted(() => {
  if (props.form) return
  applyPreset()
  void refreshPage()
})
watch(
  () => props.presetToken,
  () => {
    if (props.form || !props.presetToken) return
    orgFilter.value = props.presetOrgId || 0
    linked.value = props.presetFilters?.linked || ''
    channelResult.value = props.presetFilters?.channelResult || ''
    tag.value = props.presetFilters?.tag || ''
    search()
  }
)
defineExpose({ refresh: refreshPage })
</script>

<template>
  <!-- 列表模式 -->
  <template v-if="!form">
    <section class="glass-panel lg-toolbar-panel" aria-label="夸克授权筛选与操作">
      <div class="lg-toolbar-row">
        <div class="glass-track" role="tablist" aria-label="授权进度筛选">
          <button
            v-for="view in taskViews"
            :key="view.key"
            type="button"
            role="tab"
            class="track-item"
            :class="{ active: selectedTaskView === view.key }"
            :aria-selected="selectedTaskView === view.key"
            @click="selectTaskView(view.key)"
          >
            <span>{{ view.label }}</span>
            <span v-if="taskCounts.counts.value[view.key] != null" class="track-count">
              {{ count(Number(taskCounts.counts.value[view.key])) }}
            </span>
          </button>
        </div>

        <div class="lg-action-group">
          <button v-if="global" type="button" class="btn-glass" @click="openCustomer">
            上传客户授权表
          </button>
          <button v-if="canImport" type="button" class="btn-tone-emerald" @click="openSingle">
            单条登记
          </button>
          <button v-if="canImport" type="button" class="btn-tone-indigo" @click="openBatch">
            批量登记上传
          </button>
          <button
            type="button"
            class="btn-tone-amber"
            @click="emit('navigate', 'quark-batches', {})"
          >
            <span>登记记录</span>
            <span v-if="typeof confirmCount === 'number' && confirmCount > 0" class="amber-badge">
              {{ count(confirmCount) }}
            </span>
          </button>
        </div>
      </div>

      <div class="lg-filter-row">
        <el-input
          v-model="q"
          style="width: min(260px, 100%)"
          clearable
          :prefix-icon="Search"
          placeholder="搜索昵称、ID、主页或登记人"
          aria-label="搜索授权账号"
          @clear="search"
          @keyup.enter="search"
        />
        <button
          type="button"
          class="btn-primary"
          style="height: 34px; padding: 0 18px"
          @click="search"
        >
          查询
        </button>

        <el-select
          v-if="global"
          v-model="orgFilter"
          style="width: 150px"
          :aria-label="orgFieldLabel(global) + '筛选'"
          @change="search"
        >
          <el-option :label="allOrgsLabel(global)" :value="0" />
          <el-option
            v-for="org in suppliers"
            :key="org.id"
            :label="aliasOrgName(org.name, organizations, global)"
            :value="org.id"
          />
        </el-select>

        <button
          type="button"
          class="btn-glass"
          style="height: 34px"
          :aria-expanded="moreFilters"
          aria-controls="auth-advanced-filters"
          @click="moreFilters = !moreFilters"
        >
          <el-icon><Filter /></el-icon>
          更多筛选
          <span v-if="advancedCount" class="track-count" style="margin-left: 2px">
            {{ advancedCount }}
          </span>
          <el-icon><ArrowDown /></el-icon>
        </button>

        <button
          v-if="filtered"
          type="button"
          class="btn-glass"
          style="height: 34px"
          @click="resetFilters"
        >
          重置
        </button>

        <div class="lg-filter-meta">
          <span>
            <template v-if="loading">正在加载…</template>
            <template v-else-if="loadFailed">加载失败</template>
            <template v-else>
              共 <b class="num-tab">{{ count(total) }}</b> 个档案 · 本页 {{ items.length }} 个
            </template>
          </span>
          <el-select v-model="pageSize" style="width: 92px" aria-label="每页显示" @change="search">
            <el-option v-for="n in [12, 24, 48]" :key="n" :label="n + ' 个/页'" :value="n" />
          </el-select>
        </div>
      </div>

      <div
        v-show="moreFilters"
        id="auth-advanced-filters"
        class="account-advanced-filters"
        style="padding-top: 10px; border-top: 1px dashed rgba(203, 218, 240, 0.8)"
      >
        <div class="gallery-filter-item">
          <span>性质</span>
          <el-select
            v-model="filterNature"
            class="gallery-filter-select"
            placeholder="全部"
            aria-label="账号性质"
            @change="search"
          >
            <el-option label="全部" value="" />
            <el-option label="普通账号" value="普通账号" />
            <el-option label="高价值账号" value="高价值账号" />
          </el-select>
        </div>
        <div class="gallery-filter-item">
          <span>平台</span>
          <el-select
            v-model="platform"
            class="gallery-filter-select"
            placeholder="全部"
            aria-label="平台"
            @change="search"
          >
            <el-option label="全部" value="" />
            <el-option label="抖音" value="抖音" />
            <el-option label="小红书" value="小红书" />
          </el-select>
        </div>
        <div class="quark-status-filters" role="group" aria-label="授权状态筛选">
          <div class="gallery-filter-item">
            <span>关联情况</span>
            <el-select
              v-model="linked"
              class="gallery-filter-select"
              aria-label="关联情况"
              placeholder="全部"
              @change="search"
            >
              <el-option label="全部" value="" />
              <el-option label="待关联" value="pending" />
              <el-option label="已关联" value="linked" />
            </el-select>
          </div>
          <div class="gallery-filter-item">
            <span>渠道结果</span>
            <el-select
              v-model="channelResult"
              class="gallery-filter-select"
              aria-label="渠道结果"
              placeholder="全部"
              @change="search"
            >
              <el-option label="全部" value="" />
              <el-option label="待结果同步（尚无渠道结果）" value="uncalibrated" />
              <el-option label="授权成功" value="授权成功" />
              <el-option label="授权失败" value="授权失败" />
              <el-option label="解除授权" value="解除授权" />
            </el-select>
          </div>
          <div class="gallery-filter-item">
            <span>账号标签</span>
            <el-select
              v-model="tag"
              class="gallery-filter-select"
              aria-label="账号标签"
              placeholder="全部"
              @change="search"
            >
              <el-option label="全部" value="" />
              <el-option label="25年账号" value="year_2025" />
            </el-select>
          </div>
        </div>
      </div>

      <div v-if="advancedCount" class="active-filter-summary" aria-label="已选授权条件">
        <span>已选条件</span>
        <button v-if="filterNature" @click="clearAdvanced('filterNature')">
          {{ filterNature }} ×
        </button>
        <button v-if="platform" @click="clearAdvanced('platform')">{{ platform }} ×</button>
        <button v-if="linked" @click="clearAdvanced('linked')">
          {{ linked === 'linked' ? '已关联' : '待关联' }} ×
        </button>
        <button v-if="channelResult" @click="clearAdvanced('channelResult')">
          {{ channelResult === 'uncalibrated' ? '待结果同步' : channelResult }} ×
        </button>
        <button v-if="tag" @click="clearAdvanced('tag')">25年账号 ×</button>
      </div>
    </section>

    <section
      class="glass-panel"
      style="padding: 18px"
      v-loading="loading && !!items.length"
      :aria-busy="loading"
    >
      <WorkspaceLoading v-if="loading && !items.length" label="正在加载授权档案与渠道结果…" />
      <div
        v-else-if="items.length"
        class="business-table-wrap"
        tabindex="0"
        aria-label="授权表格，可横向滚动"
      >
        <table class="business-table">
          <caption class="sr-only">
            授权档案、关联情况和渠道结果
          </caption>
          <thead>
            <tr>
              <th scope="col">授权账号</th>
              <th scope="col">机构 / 性质</th>
              <th scope="col">关联情况</th>
              <th scope="col">渠道结果</th>
              <th scope="col">账号标签 / 等级</th>
              <th scope="col">提交授权时间</th>
              <th scope="col">操作</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="row in items" :key="row.id">
              <td>
                <button type="button" class="table-account" @click="openDetail(row)">
                  <span class="account-monogram" aria-hidden="true">{{
                    accountInitial(row.external_nickname)
                  }}</span>
                  <span class="account-name-stack"
                    ><strong>{{ row.external_nickname || '未填昵称' }}</strong
                    ><small>{{ row.platform }} · {{ row.domain || '未分类' }}</small></span
                  >
                </button>
              </td>
              <td>
                <span class="table-cell-text">{{
                  aliasOrgName(row.org_name, organizations, global)
                }}</span
                ><small class="table-secondary">{{ row.nature || '待认领' }}</small>
              </td>
              <td>
                <span class="table-status" :class="row.linked_at ? 'ok' : 'wait'">{{
                  row.linked_at ? '已关联' : '待关联'
                }}</span>
              </td>
              <td>
                <span class="table-status" :class="authClass(row.platform_auth)">{{
                  row.platform_auth || '待结果同步'
                }}</span>
              </td>
              <td>
                {{
                  row.customer_level === '2'
                    ? '25年账号'
                    : row.customer_level
                      ? row.customer_level + ' 级'
                      : '—'
                }}
              </td>
              <td class="table-date">{{ row.submit_auth_at || '—' }}</td>
              <td>
                <button
                  type="button"
                  class="table-text-action"
                  :aria-label="'查看' + row.external_nickname + '详情'"
                  @click="openDetail(row)"
                >
                  详情
                </button>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
      <div
        v-else-if="!loading && loadFailed"
        class="account-empty-note"
        style="padding: 36px; text-align: center"
      >
        授权列表加载失败，请稍后重试
        <el-button link type="primary" @click="load">重新加载</el-button>
      </div>
      <WorkspaceEmptyState
        v-else-if="!loading"
        :filtered="filtered"
        :title="filtered ? '没有找到匹配的授权档案' : '还没有授权档案'"
        :description="
          filtered
            ? '可以调整关联情况、渠道结果或账号标签后重试。'
            : '登记已提交授权的账号，集中保存截图并跟进客户校准结果。'
        "
      >
        <button v-if="filtered" type="button" class="btn-glass" @click="resetFilters">
          清除筛选条件
        </button>
        <button v-else-if="canImport" type="button" class="btn-tone-indigo" @click="openBatch">
          批量登记账号
        </button>
      </WorkspaceEmptyState>

      <div v-if="showPager" class="pager" style="margin-top: 14px">
        <span>第 {{ trail.length + 1 }} 页 · 每页 {{ pageSize }} 个</span>
        <el-button :disabled="!trail.length || loading" @click="search">首页</el-button>
        <el-button :disabled="!trail.length || loading" @click="previousPage">上一页</el-button>
        <el-button :disabled="!hasNext || loading" @click="nextPage">下一页</el-button>
      </div>
    </section>

    <!-- 列表页内联打开 Crystal Liquid Glass 上传弹窗 -->
    <el-dialog
      :model-value="!!uploadModal"
      :title="activeUploadTitle"
      width="min(780px, 94vw)"
      align-center
      :close-on-click-modal="false"
      :close-on-press-escape="!busy"
      :show-close="!busy"
      destroy-on-close
      @close="uploadModal = ''"
    >
      <QuarkUploadForms
        v-if="uploadModal"
        :mode="uploadModal"
        v-model:import-nature="importNature"
        v-model:import-org-id="importOrgId"
        v-model:single="single"
        :global="global"
        :suppliers="suppliers"
        :busy="busy"
        :template-busy="templateBusy"
        :upload-error="uploadError"
        :workbook="workbook"
        :images="images"
        :customer-file="customerFile"
        :single-shot="singleShot"
        @download-template="downloadTemplate"
        @pick-file="handlePickedFile"
        @view-batches="
          () => {
            uploadModal = ''
            emit('navigate', 'quark-batches', {})
          }
        "
      />
      <template #footer>
        <button type="button" class="btn-glass" :disabled="busy" @click="uploadModal = ''">
          取消
        </button>
        <button
          v-if="uploadModal === 'batch'"
          type="button"
          class="btn-primary"
          :disabled="busy"
          @click="uploadSupplier"
        >
          {{ busy ? '正在提交…' : '提交批量登记' }}
        </button>
        <button
          v-else-if="uploadModal === 'single'"
          type="button"
          class="btn-primary"
          :disabled="busy"
          @click="uploadSingle"
        >
          {{ busy ? '正在提交…' : '提交单条登记' }}
        </button>
        <button
          v-else-if="uploadModal === 'customer'"
          type="button"
          class="btn-primary"
          :disabled="busy"
          @click="uploadCustomer"
        >
          {{ busy ? '正在上传…' : '上传客户授权表' }}
        </button>
      </template>
    </el-dialog>
  </template>

  <!-- 兼容直接路由（#quark-batch / #quark-single / #quark-customer）渲染同款表单面板 -->
  <section v-else class="glass-panel" style="padding: 24px">
    <div
      style="
        display: flex;
        align-items: center;
        justify-content: space-between;
        gap: 12px;
        margin-bottom: 18px;
        flex-wrap: wrap;
      "
    >
      <div style="display: inline-flex; align-items: center; gap: 12px">
        <button
          type="button"
          class="btn-back-accent"
          :disabled="busy"
          @click="emit('navigate', 'quark', {})"
        >
          <svg
            width="15"
            height="15"
            viewBox="0 0 24 24"
            fill="none"
            stroke="currentColor"
            stroke-width="2.2"
            stroke-linecap="round"
            stroke-linejoin="round"
            aria-hidden="true"
          >
            <polyline points="15 18 9 12 15 6" />
          </svg>
          返回授权列表
        </button>
        <h2 style="margin: 0; font-size: 18px; font-weight: 700; color: #0f172a">
          {{ activeUploadTitle }}
        </h2>
      </div>
    </div>

    <QuarkUploadForms
      :mode="form"
      v-model:import-nature="importNature"
      v-model:import-org-id="importOrgId"
      v-model:single="single"
      :global="global"
      :suppliers="suppliers"
      :busy="busy"
      :template-busy="templateBusy"
      :upload-error="uploadError"
      :workbook="workbook"
      :images="images"
      :customer-file="customerFile"
      :single-shot="singleShot"
      @download-template="downloadTemplate"
      @pick-file="handlePickedFile"
      @view-batches="emit('navigate', 'quark-batches', {})"
    />

    <div
      style="
        display: flex;
        justify-content: flex-end;
        gap: 10px;
        margin-top: 20px;
        padding-top: 16px;
        border-top: 1px solid rgba(203, 218, 240, 0.65);
      "
    >
      <button
        type="button"
        class="btn-glass"
        :disabled="busy"
        @click="emit('navigate', 'quark', {})"
      >
        返回授权列表
      </button>
      <button
        v-if="form === 'batch'"
        type="button"
        class="btn-primary"
        :disabled="busy"
        @click="uploadSupplier"
      >
        {{ busy ? '正在提交…' : '提交批量登记' }}
      </button>
      <button
        v-else-if="form === 'single'"
        type="button"
        class="btn-primary"
        :disabled="busy"
        @click="uploadSingle"
      >
        {{ busy ? '正在提交…' : '提交登记' }}
      </button>
      <button
        v-else-if="form === 'customer'"
        type="button"
        class="btn-primary"
        :disabled="busy"
        @click="uploadCustomer"
      >
        {{ busy ? '正在上传…' : '上传授权表' }}
      </button>
    </div>
  </section>

  <el-drawer
    v-if="!form"
    v-model="detailOpen"
    title="授权详情"
    size="min(600px, 100vw)"
    class="ui-drawer business-detail-drawer account-sample-drawer"
  >
    <template v-if="current">
      <div class="detail-identity">
        <div class="detail-monogram" aria-hidden="true">
          {{ accountInitial(current.external_nickname) }}
        </div>
        <span>{{ current.platform }} · {{ current.domain || '未分类' }}</span>
        <h2>{{ current.external_nickname || '未填昵称' }}</h2>
        <p class="detail-id">
          {{ current.external_id || '—' }}
          <button
            v-if="current.external_id"
            class="table-text-action"
            @click="copyId(current.external_id)"
          >
            复制 ID
          </button>
        </p>
      </div>
      <section v-if="nextStep" class="detail-next-step" aria-label="授权下一步引导">
        <span class="detail-next-eyebrow">下一步</span>
        <h3>{{ nextStep.title }}</h3>
        <p>{{ nextStep.description }}</p>
        <p v-if="confirmationLoading" role="status">正在核对当前人工确认队列…</p>
        <p v-else-if="confirmationFailed">待确认队列暂未加载，请到登记记录核对。</p>
        <button
          v-if="nextStep.action && !confirmationLoading"
          type="button"
          class="line-action solid"
          @click="followNextStep"
        >
          {{ nextActionLabel }}
        </button>
      </section>
      <section class="detail-section">
        <h3>授权状态</h3>
        <dl class="detail-fields">
          <dt>关联情况</dt>
          <dd>{{ current.linked_at ? '已关联' : '待关联' }}</dd>
          <dt>所属平台结果</dt>
          <dd>{{ current.platform_auth || '待结果同步' }}</dd>
          <dt>标签 / 客户等级</dt>
          <dd>
            {{ current.customer_level === '2' ? '25年账号' : levelText(current.customer_level) }}
          </dd>
          <dt>提交授权时间</dt>
          <dd>{{ current.submit_auth_at || '—' }}</dd>
          <dt>后台关联时间</dt>
          <dd>{{ current.linked_at || '待关联' }}</dd>
          <dt>各渠道结果</dt>
          <dd>
            抖音 {{ authText(current.auth_douyin) }} · 小红书
            {{ authText(current.auth_xiaohongshu) }} · 点评 {{ authText(current.auth_dianping) }} ·
            携程 {{ authText(current.auth_ctrip) }}
          </dd>
        </dl>
      </section>
      <section class="detail-section">
        <h3>登记资料</h3>
        <dl class="detail-fields">
          <dt>机构 / 性质</dt>
          <dd>
            {{ aliasOrgName(current.org_name, organizations, global) }} /
            {{ current.nature || '待认领' }}
          </dd>
          <dt>登记人</dt>
          <dd>{{ current.reporter || '—' }}</dd>
          <dt>夸克昵称</dt>
          <dd>{{ current.quark_nickname || '—' }}</dd>
          <dt>夸克 ID</dt>
          <dd>{{ current.quark_id || '—' }}</dd>
          <dt>账号主页</dt>
          <dd>
            <a
              v-if="validHomepage(current.homepage)"
              :href="current.homepage"
              target="_blank"
              rel="noopener noreferrer"
              >{{ current.homepage }}</a
            ><span v-else>—</span>
          </dd>
        </dl>
      </section>
      <h3 class="detail-section-heading">授权截图</h3>
      <img v-if="shotUrl" class="shot" :src="shotUrl" alt="私信截图" />
      <p v-else-if="current.has_screenshot">
        <el-button :disabled="shotDownloading" @click="downloadScreenshot"> 下载截图 </el-button>
      </p>
      <p v-else class="quark-hint">这条记录没有截图</p>
      <h3 class="detail-section-heading">校准记录</h3>
      <p v-if="detailLoading" role="status">正在加载校准记录…</p>
      <p v-else-if="detailFailed" role="alert">
        校准记录暂时无法加载。<button
          type="button"
          class="table-text-action"
          @click="openDetail(current)"
        >
          重新加载
        </button>
      </p>
      <el-timeline v-else>
        <el-timeline-item v-for="item in events" :key="item.id" :timestamp="date(item.created_at)">
          <strong>{{ item.action }}</strong>
          <p>之前：{{ eventText(item.before) }}</p>
          <p>之后：{{ eventText(item.after) }}</p>
        </el-timeline-item>
      </el-timeline>
      <p v-if="!detailLoading && !detailFailed && !events.length" class="quark-hint">
        还没有校准记录
      </p>
    </template>
  </el-drawer>
</template>

<style scoped>
.quark-dialog {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 12px 16px;
  margin-top: 12px;
}
.quark-dialog label {
  display: grid;
  gap: 6px;
  color: #5c6b80;
  font-size: 13px;
}
@media (max-width: 600px) {
  .quark-dialog {
    grid-template-columns: minmax(0, 1fr);
  }
}
.quark-hint {
  margin: 12px 0 0;
  color: #5c6b80;
  font-size: 13px;
}
.record-link {
  border: 0;
  background: transparent;
  padding: 0;
  color: #3d6fd4;
  font-size: 12px;
  font-weight: 600;
  cursor: pointer;
}
.shot {
  display: block;
  width: 100%;
  border-radius: 8px;
}
.gallery-search {
  gap: 8px;
}
.account-numbers strong {
  font-size: 13px;
  white-space: normal;
  overflow: visible;
  text-overflow: clip;
}
</style>
