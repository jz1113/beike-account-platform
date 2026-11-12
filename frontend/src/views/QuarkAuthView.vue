<script setup lang="ts">
import WorkspacePanelHeading from '../components/WorkspacePanelHeading.vue'
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { ElMessage } from '../plugins/element'
import { api, download } from '../api'
import { validHomepage } from '../utils/account'
import { homepageIssue, uploadFileIssue } from '../utils/submission'
import { quarkNextStep } from '../utils/quark'
import type { NavPreset } from '../types/navigation'
import ListTaskViews from '../components/ListTaskViews.vue'
import WorkspaceLoading from '../components/WorkspaceLoading.vue'
import { useTaskCounts } from '../composables/useTaskCounts'
import { aliasOrgName, allOrgsLabel, orgFieldLabel } from '../utils/orgAlias'
import { Search, Filter, ArrowDown, Upload } from '@element-plus/icons-vue'
import { count, date } from '../utils/format'
import PageBar from '../components/PageBar.vue'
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
const bookInput = ref<HTMLInputElement>()
const zipInput = ref<HTMLInputElement>()
const customerInput = ref<HTMLInputElement>()
const shotInput = ref<HTMLInputElement>()

const suppliers = computed(() => props.organizations.filter((item) => item.kind === 'SUPPLIER'))
const canImport = computed(
  () => props.global || (props.user?.can_import && props.user?.org_kind === 'SUPPLIER')
)
function openBatch() {
  emit('navigate', 'quark-batch', {})
}
function openSingle() {
  emit('navigate', 'quark-single', {})
}
function openCustomer() {
  emit('navigate', 'quark-customer', {})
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

async function copyId(id: string) {
  if (!id) return
  try {
    await navigator.clipboard.writeText(id)
    ElMessage.success('已复制外站 ID')
  } catch {
    ElMessage.error('复制失败，请手动选择')
  }
}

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
    if (bookInput.value) bookInput.value.value = ''
    if (zipInput.value) zipInput.value.value = ''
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
    if (shotInput.value) shotInput.value.value = ''
    single.value = emptySingle()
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
    if (customerInput.value) customerInput.value.value = ''
  } catch (e) {
    uploadError.value = (e as Error).message
  } finally {
    busy.value = false
  }
}

function pick(event: Event, target: 'book' | 'zip' | 'customer' | 'shot') {
  if (busy.value) return
  const input = event.target as HTMLInputElement
  const file = input.files?.[0]
  if (!file) return
  input.value = ''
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
  <PageBar
    v-if="!form"
    :class="{ 'page-bar-mobile-shortcuts': canImport || global }"
    title="授权列表"
    description="集中管理授权档案与存证，跟进各渠道授权结果。"
    :loading="loading"
    @refresh="refreshPage"
  >
    <template #actions>
      <button
        v-if="canImport"
        type="button"
        class="line-action solid workspace-mobile-shortcut"
        @click="openBatch"
      >
        批量登记
      </button>
      <button
        v-if="canImport"
        type="button"
        class="line-action workspace-mobile-shortcut"
        @click="openSingle"
      >
        单条登记
      </button>
      <button
        v-if="global"
        type="button"
        class="line-action workspace-mobile-shortcut"
        @click="openCustomer"
      >
        上传客户授权表
      </button>
    </template>
  </PageBar>
  <div v-if="!form" class="account-design-sample authorization-workspace">
    <div class="workspace-list-filters">
      <ListTaskViews
        heading="授权进度"
        label="授权待办快捷视图"
        :selected="selectedTaskView"
        :options="taskViews"
        :counts="taskCounts.counts.value"
        :loading="taskCounts.loading.value"
        :failed="taskCounts.failed.value"
        description="数量含全部分页；关联与渠道结果独立，待办可重叠。"
        @select="selectTaskView"
        @retry="refreshCounts"
      />
      <section class="panel account-filter-panel compact-auth-filters" aria-label="授权筛选">
        <div class="account-primary-filters">
          <span class="workspace-filter-label">关键词</span>
          <el-input
            v-model="q"
            class="account-search-input"
            clearable
            :prefix-icon="Search"
            placeholder="搜索昵称、ID、主页或登记人"
            aria-label="搜索授权账号"
            @clear="search"
            @keyup.enter="search"
          />
          <el-select
            v-if="global"
            v-model="orgFilter"
            class="account-org-select"
            :aria-label="orgFieldLabel(global) + '筛选'"
            @change="search"
            ><el-option :label="allOrgsLabel(global)" :value="0" /><el-option
              v-for="org in suppliers"
              :key="org.id"
              :label="aliasOrgName(org.name, organizations, global)"
              :value="org.id"
          /></el-select>
          <button type="button" class="line-action solid" @click="search">查询</button>
          <button type="button" class="line-action workspace-reset" @click="resetFilters">
            重置
          </button>
          <button
            type="button"
            class="line-action more-filters-button"
            :class="{ 'is-expanded': moreFilters }"
            :aria-expanded="moreFilters"
            aria-controls="auth-advanced-filters"
            @click="moreFilters = !moreFilters"
          >
            <Filter aria-hidden="true" />更多筛选<span v-if="advancedCount" class="filter-count">{{
              advancedCount
            }}</span
            ><ArrowDown aria-hidden="true" />
          </button>
          <div class="gallery-page-size">
            <span>每页</span>
            <el-select v-model="pageSize" aria-label="每页显示" @change="search">
              <el-option v-for="n in [12, 24, 48]" :key="n" :label="n + ' 个'" :value="n" />
            </el-select>
          </div>
        </div>
        <div v-show="moreFilters" id="auth-advanced-filters" class="account-advanced-filters">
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
    </div>
    <div class="workspace-list-results">
      <div class="list-results-heading">
        <div class="list-results-copy">
          <h2>{{ filtered ? '筛选结果' : '全部授权档案' }}</h2>
          <span v-if="loading">正在加载授权档案…</span>
          <span v-else-if="loadFailed">加载失败</span>
          <span v-else>共 {{ count(total) }} 个 · 本页 {{ items.length }} 个</span>
        </div>
      </div>

      <section v-loading="loading && !!items.length" :aria-busy="loading" class="gallery-results">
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
        <div v-else-if="!loading && loadFailed" class="account-empty-note">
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
          <button v-if="filtered" type="button" class="line-action" @click="resetFilters">
            清除筛选条件
          </button>
          <button v-else-if="canImport" type="button" class="line-action solid" @click="openBatch">
            批量登记账号
          </button>
        </WorkspaceEmptyState>
        <div v-if="showPager" class="pager">
          <span>第 {{ trail.length + 1 }} 页 · 每页 {{ pageSize }} 个</span>
          <el-button :disabled="!trail.length || loading" @click="search">首页</el-button>
          <el-button :disabled="!trail.length || loading" @click="previousPage">上一页</el-button>
          <el-button :disabled="!hasNext || loading" @click="nextPage">下一页</el-button>
        </div>
      </section>
    </div>
  </div>
  <section v-if="form === 'batch'" class="panel workspace-form-panel" aria-label="批量登记表单">
    <WorkspacePanelHeading
      title="批量登记资料"
      description="先选账号性质，再下载对应模板。登记仅存证，授权结果需后续同步。"
    />
    <div class="workspace-task-grid">
      <section class="workspace-task-side quark-dialog" aria-label="登记来源">
        <h3>登记来源</h3>
        <label>
          性质
          <el-select v-model="importNature" :disabled="busy" aria-label="账号性质">
            <el-option label="普通账号" value="普通账号" />
            <el-option label="高价值账号" value="高价值账号" />
          </el-select>
        </label>
        <label v-if="global">
          供应商
          <el-select
            v-model="importOrgId"
            :disabled="busy"
            aria-label="供应商机构"
            placeholder="请选择"
          >
            <el-option v-for="org in suppliers" :key="org.id" :label="org.name" :value="org.id" />
          </el-select>
        </label>
      </section>
      <section class="workspace-task-main quark-dialog" aria-label="登记文件">
        <div class="workspace-form-group">
          <h3>登记文件</h3>
          <el-button :disabled="busy" :loading="templateBusy" @click="downloadTemplate"
            >下载模板</el-button
          >
        </div>
        <label>
          工作簿
          <el-button
            class="workspace-file-select"
            :icon="Upload"
            :disabled="busy"
            @click="bookInput?.click()"
            >{{ workbook?.name || '选择文件' }}</el-button
          >
          <input ref="bookInput" hidden type="file" accept=".xlsx" @change="pick($event, 'book')" />
        </label>
        <label>
          截图压缩包（选填）
          <el-button
            class="workspace-file-select"
            :icon="Upload"
            :disabled="busy"
            @click="zipInput?.click()"
            >{{ images?.name || '选择文件' }}</el-button
          >
          <input ref="zipInput" hidden type="file" accept=".zip" @change="pick($event, 'zip')" />
        </label>
        <p class="quark-hint">
          工作簿为 .xlsx，最大 50MB。截图列可填 HTTPS 链接，或填写 ZIP 内同名图片文件名。
        </p>
      </section>
    </div>
    <div class="workspace-form-actions">
      <p v-if="uploadError" class="workspace-action-error" role="alert">{{ uploadError }}</p>
      <el-button :disabled="busy" @click="emit('navigate', 'quark', {})">返回授权列表</el-button>
      <el-button type="primary" :loading="busy" @click="uploadSupplier">提交批量登记</el-button>
    </div>
  </section>

  <section v-if="form === 'single'" class="panel workspace-form-panel" aria-label="单条登记表单">
    <WorkspacePanelHeading
      title="单条登记资料"
      description="填写夸克账号、外站账号及私信截图。带星号的字段必填。"
    />
    <div class="workspace-task-grid quark-single-layout">
      <section class="workspace-task-side quark-dialog" aria-label="登记来源和夸克账号">
        <h3 class="workspace-form-group">登记来源</h3>
        <label v-if="global">
          <span class="workspace-required-label">供应商</span>
          <el-select
            v-model="importOrgId"
            :disabled="busy"
            aria-label="供应商机构"
            aria-required="true"
            placeholder="请选择"
          >
            <el-option v-for="org in suppliers" :key="org.id" :label="org.name" :value="org.id" />
          </el-select>
        </label>
        <label>
          性质
          <el-select v-model="single.nature" :disabled="busy" aria-label="账号性质">
            <el-option label="普通账号" value="普通账号" />
            <el-option label="高价值账号" value="高价值账号" />
          </el-select>
        </label>
        <label
          ><span class="workspace-required-label">登记人</span
          ><el-input
            v-model="single.reporter"
            :disabled="busy"
            aria-label="登记人"
            aria-required="true"
        /></label>
        <h3 class="workspace-form-group">夸克账号</h3>
        <label
          ><span class="workspace-required-label">夸克昵称</span
          ><el-input
            v-model="single.quark_nickname"
            :disabled="busy"
            aria-label="夸克昵称"
            aria-required="true"
        /></label>
        <label
          ><span class="workspace-required-label">夸克 ID</span
          ><el-input
            v-model="single.quark_id"
            :disabled="busy"
            aria-label="夸克 ID"
            aria-required="true"
        /></label>
        <label>领域<el-input v-model="single.domain" :disabled="busy" aria-label="领域" /></label>
      </section>
      <section class="workspace-task-main quark-dialog" aria-label="外站账号与存证">
        <h3 class="workspace-form-group">外站账号与存证</h3>
        <label>
          平台
          <el-select v-model="single.platform" :disabled="busy" aria-label="外站平台">
            <el-option label="抖音" value="抖音" />
            <el-option label="小红书" value="小红书" />
          </el-select>
        </label>
        <label
          ><span class="workspace-required-label">外站昵称</span
          ><el-input
            v-model="single.external_nickname"
            :disabled="busy"
            aria-label="外站昵称"
            aria-required="true"
        /></label>
        <label
          ><span class="workspace-required-label">外站 ID</span
          ><el-input
            v-model="single.external_id"
            :disabled="busy"
            aria-label="外站 ID"
            aria-required="true"
        /></label>
        <label
          ><span class="workspace-required-label">主页链接</span
          ><el-input
            v-model="single.homepage"
            :disabled="busy"
            aria-label="主页链接"
            aria-required="true"
        /></label>
        <label
          >账号等级<el-input v-model="single.supplier_level" :disabled="busy" aria-label="账号等级"
        /></label>
        <label>
          <span class="workspace-required-label">私信截图</span>
          <el-button
            class="workspace-file-select"
            :icon="Upload"
            :disabled="busy"
            @click="shotInput?.click()"
            >{{ singleShot?.name || '选择图片' }}</el-button
          >
          <small>JPG、PNG、GIF、WebP，单张最大 8MB</small>
          <input
            ref="shotInput"
            hidden
            type="file"
            accept=".jpg,.jpeg,.png,.gif,.webp"
            @change="pick($event, 'shot')"
          />
        </label>
      </section>
    </div>
    <div class="workspace-form-actions">
      <p v-if="uploadError" class="workspace-action-error" role="alert">{{ uploadError }}</p>
      <el-button :disabled="busy" @click="emit('navigate', 'quark', {})">返回授权列表</el-button>
      <el-button type="primary" :loading="busy" @click="uploadSingle">提交登记</el-button>
    </div>
  </section>

  <section
    v-if="form === 'customer'"
    class="panel workspace-form-panel"
    aria-label="客户授权表上传"
  >
    <WorkspacePanelHeading
      title="客户授权工作簿"
      description="上传后在后台校准，处理进度和人工确认任务可在登记记录中查看。"
    />
    <div class="workspace-task-grid">
      <section class="workspace-task-side" aria-label="处理规则">
        <h3>处理规则</h3>
        <p class="quark-hint">
          关闭页面不影响处理。系统只同步操作时间更新的结果；多档命中需人工确认，缺少关联时间的账号仍显示待关联。
        </p>
      </section>
      <section class="workspace-task-main" aria-label="选择客户授权表">
        <h3>选择客户授权表</h3>
        <p class="quark-hint">支持 .xlsx，最大 50MB。</p>
        <el-button
          class="workspace-file-select"
          :icon="Upload"
          :disabled="busy"
          @click="customerInput?.click()"
          >{{ customerFile?.name || '选择授权信息表' }}</el-button
        >
        <input
          ref="customerInput"
          hidden
          type="file"
          accept=".xlsx"
          @change="pick($event, 'customer')"
        />
      </section>
    </div>
    <div class="workspace-form-actions">
      <p v-if="uploadError" class="workspace-action-error" role="alert">{{ uploadError }}</p>
      <el-button :disabled="busy" @click="emit('navigate', 'quark-batches', {})"
        >查看登记记录</el-button
      >
      <el-button type="primary" :loading="busy" @click="uploadCustomer">上传授权表</el-button>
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
              >{{ current.homepage }} ↗</a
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
