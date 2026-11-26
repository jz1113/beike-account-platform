<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { ElDialog } from 'element-plus/es/components/dialog/index'
import { ElDrawer } from 'element-plus/es/components/drawer/index'
import { ElDatePicker } from 'element-plus/es/components/date-picker/index'
import { ElSelect, ElOption } from 'element-plus/es/components/select/index'
import { ElTimeline, ElTimelineItem } from 'element-plus/es/components/timeline/index'
import 'element-plus/es/components/dialog/style/css'
import 'element-plus/es/components/drawer/style/css'
import 'element-plus/es/components/date-picker/style/css'
import 'element-plus/es/components/select/style/css'
import 'element-plus/es/components/timeline/style/css'
import 'element-plus/es/components/timeline-item/style/css'
import { ElMessage, ElMessageBox } from '../plugins/element'
import { api, download } from '../api'
import { validHomepage } from '../utils/account'
import { uploadFileIssue } from '../utils/submission'
import { quarkNextStep } from '../utils/quark'
import type { NavPreset } from '../types/navigation'
import WorkspaceLoading from '../components/WorkspaceLoading.vue'
import QuarkUploadForms from '../components/QuarkUploadForms.vue'
import { useTaskCounts } from '../composables/useTaskCounts'
import { aliasOrgName, allOrgsLabel, orgFieldLabel } from '../utils/orgAlias'
import { Search, Filter, ArrowDown } from '@element-plus/icons-vue'
import { beijingToday, count, date } from '../utils/format'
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
  form?: 'batch' | 'customer'
  canRegister?: boolean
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
const exportBusy = ref(false)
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
    Number(!!accountLevel.value) +
    Number(!!(submitAuthStart.value || submitAuthEnd.value)) +
    Number(!!(linkedStart.value || linkedEnd.value)) +
    Number(!!tag.value)
)
const q = ref('')
const filterNature = ref('')
const platform = ref('')
const linked = ref('')
const channelResult = ref('')
const accountLevel = ref('')
const submitAuthStart = ref('')
const submitAuthEnd = ref('')
const linkedStart = ref('')
const linkedEnd = ref('')
const submitAuthRange = computed({
  get(): [string, string] | undefined {
    if (!submitAuthStart.value && !submitAuthEnd.value) return undefined
    return [submitAuthStart.value, submitAuthEnd.value]
  },
  set(value: [string, string] | null | undefined) {
    submitAuthStart.value = value?.[0] || ''
    submitAuthEnd.value = value?.[1] || ''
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
function formatRangeLabel(start: string, end: string) {
  if (start && end) return start === end ? start : `${start} 至 ${end}`
  return start || end
}
const appliedFilters = ref('')
const tag = ref('')
const orgFilter = ref(0)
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
    ({ confirm: '核对这条归属记录', sync: '上传客户授权表', records: '前往操作日志查看记录' })[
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
  { key: 'succeeded', label: '授权成功' },
  { key: 'uncalibrated', label: '授权中' },
  { key: 'failed', label: '授权失败' },
  { key: 'revoked', label: '解除授权' }
] as const
const selectedTaskView = computed(() => {
  if (linked.value) return ''
  if (!channelResult.value) return 'all'
  return (
    {
      授权成功: 'succeeded',
      uncalibrated: 'uncalibrated',
      授权失败: 'failed',
      解除授权: 'revoked'
    }[channelResult.value as '授权成功' | 'uncalibrated' | '授权失败' | '解除授权'] || ''
  )
})
function applyTaskParams(params: URLSearchParams, key: string) {
  params.delete('linked')
  params.delete('channel_result')
  if (key === 'succeeded') params.set('channel_result', '授权成功')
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
  void taskCounts.refresh(filterParams().toString())
}
async function refreshPage() {
  if (props.form) return
  after.value = 0
  trail.value = []
  refreshCounts()
  await load()
}
function selectTaskView(key: string) {
  linked.value = ''
  channelResult.value =
    {
      succeeded: '授权成功',
      uncalibrated: 'uncalibrated',
      failed: '授权失败',
      revoked: '解除授权'
    }[key as 'succeeded' | 'uncalibrated' | 'failed' | 'revoked'] || ''
  search()
}

const suppliers = computed(() => props.organizations.filter((item) => item.kind === 'SUPPLIER'))
const canImport = computed(
  () =>
    props.canRegister ??
    (props.global || (props.user?.can_import && props.user?.org_kind === 'SUPPLIER'))
)
const uploadModal = ref<'' | 'batch' | 'customer'>('')
const activeUploadTitle = computed(() => {
  const mode = props.form || uploadModal.value
  if (mode === 'batch') return '批量登记授权档案'
  if (mode === 'customer') return '上传客户授权信息表'
  return ''
})
function openBatch() {
  uploadError.value = ''
  if (!props.form) uploadModal.value = 'batch'
  else emit('navigate', 'quark-batch', {})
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
      accountLevel.value ||
      submitAuthStart.value ||
      submitAuthEnd.value ||
      linkedStart.value ||
      linkedEnd.value ||
      tag.value ||
      orgFilter.value
    )
)

function formatLevelLabel(value: string) {
  const v = String(value || '').trim()
  if (!v) return ''
  return v.endsWith('级') ? v : v + ' 级'
}

function authClass(value: string) {
  if (value === '授权成功') return 'ok'
  if (value === '授权失败' || value === '解除授权') return 'no'
  return 'wait'
}

function authText(value: string) {
  return value || '—'
}

function filterParams() {
  const params = new URLSearchParams()
  if (filterNature.value) params.set('nature', filterNature.value)
  if (platform.value) params.set('platform', platform.value)
  if (linked.value) params.set('linked', linked.value)
  if (channelResult.value) params.set('channel_result', channelResult.value)
  if (accountLevel.value) params.set('account_level', accountLevel.value)
  if (submitAuthStart.value) params.set('submit_auth_start', submitAuthStart.value)
  if (submitAuthEnd.value) params.set('submit_auth_end', submitAuthEnd.value)
  if (linkedStart.value) params.set('linked_start', linkedStart.value)
  if (linkedEnd.value) params.set('linked_end', linkedEnd.value)
  if (tag.value) params.set('tag', tag.value)
  if (props.global && orgFilter.value) params.set('org_id', String(orgFilter.value))
  if (q.value.trim()) params.set('q', q.value.trim())
  return params
}

let sequence = 0
async function load() {
  const request = ++sequence
  loading.value = true
  loadFailed.value = false
  const params = filterParams()
  appliedFilters.value = params.toString()
  params.set('limit', String(pageSize.value))
  if (after.value) params.set('after', String(after.value))
  try {
    const list = await api('/quark/authorizations?' + params)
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

const advancedFields = {
  filterNature,
  platform,
  linked,
  channelResult,
  accountLevel,
  submitAuthStart,
  submitAuthEnd,
  linkedStart,
  linkedEnd,
  tag
}

function clearAdvanced(key: keyof typeof advancedFields | 'submitAuthRange' | 'linkedRange') {
  if (key === 'submitAuthRange') {
    submitAuthStart.value = ''
    submitAuthEnd.value = ''
  } else if (key === 'linkedRange') {
    linkedStart.value = ''
    linkedEnd.value = ''
  } else {
    advancedFields[key].value = ''
  }
  search()
}

function resetFilters() {
  q.value = ''
  for (const field of Object.values(advancedFields)) field.value = ''
  orgFilter.value = 0
  search()
}

async function exportAuthorizations() {
  if (loading.value || exportBusy.value) return
  exportBusy.value = true
  try {
    const params = appliedFilters.value
    const suffix = params ? '?' + params : ''
    const name = (params ? '夸克授权库-筛选结果-' : '夸克授权库-') + beijingToday() + '.xlsx'
    await download('/quark/authorizations.xlsx' + suffix, name)
  } catch (e) {
    ElMessage.error('导出失败：' + (e as Error).message)
  } finally {
    exportBusy.value = false
  }
}

const copyId = (id: string) => copyText(id, '外站 ID')

let detailRequest = 0
function clearDetail() {
  ++detailRequest
  editingStatus.value = false
  if (shotUrl.value) URL.revokeObjectURL(shotUrl.value)
  shotUrl.value = ''
}

const authChoiceOptions = [
  { value: '', label: '授权中', tone: 'wait' },
  { value: '授权成功', label: '授权成功', tone: 'ok' },
  { value: '授权失败', label: '授权失败', tone: 'no' },
  { value: '解除授权', label: '解除授权', tone: 'no' }
] as const

const editingStatus = ref(false)
const savingStatus = ref(false)
const moreChannelsOpen = ref(false)
const emptyEditForm = () => ({
  linked: false,
  linked_at: '',
  submit_auth_at: '',
  auth_douyin: '',
  auth_xiaohongshu: '',
  auth_dianping: '',
  auth_ctrip: '',
  customer_level: '',
  account_level: '',
  note: ''
})
const editForm = ref(emptyEditForm())
let editUpdatedAt: string | undefined

const primaryAuthKey = computed<'auth_douyin' | 'auth_xiaohongshu'>(() =>
  current.value?.platform === '小红书' ? 'auth_xiaohongshu' : 'auth_douyin'
)

const otherChannels = computed(() => {
  const all = [
    { key: 'auth_douyin', label: '抖音' },
    { key: 'auth_xiaohongshu', label: '小红书' },
    { key: 'auth_dianping', label: '大众点评' },
    { key: 'auth_ctrip', label: '携程' }
  ] as const
  return all.filter((item) => item.key !== primaryAuthKey.value)
})

function nowBeijingDateTime() {
  const parts = new Intl.DateTimeFormat('en-CA', {
    timeZone: 'Asia/Shanghai',
    year: 'numeric',
    month: '2-digit',
    day: '2-digit',
    hour: '2-digit',
    minute: '2-digit',
    second: '2-digit',
    hour12: false
  }).formatToParts(new Date())
  const pick = (type: string) => parts.find((p) => p.type === type)?.value || '00'
  return `${pick('year')}-${pick('month')}-${pick('day')} ${pick('hour')}:${pick('minute')}:${pick('second')}`
}

function initEditForm(row: any) {
  editUpdatedAt = row.updated_at
  editForm.value = {
    linked: !!row.linked_at,
    linked_at: row.linked_at || '',
    submit_auth_at: row.submit_auth_at || '',
    auth_douyin: row.auth_douyin || '',
    auth_xiaohongshu: row.auth_xiaohongshu || '',
    auth_dianping: row.auth_dianping || '',
    auth_ctrip: row.auth_ctrip || '',
    customer_level: row.customer_level || '',
    account_level: row.account_level || '',
    note: ''
  }
  const primary = row.platform === '小红书' ? 'auth_xiaohongshu' : 'auth_douyin'
  const extras = (
    ['auth_douyin', 'auth_xiaohongshu', 'auth_dianping', 'auth_ctrip'] as const
  ).filter((key) => key !== primary)
  moreChannelsOpen.value = extras.some((key) => Boolean(row[key]))
}

function startEditStatus() {
  if (!props.global || !current.value) return
  initEditForm(current.value)
  editingStatus.value = true
}

function cancelEditStatus() {
  if (savingStatus.value) return
  editingStatus.value = false
}

function selectPrimaryAuth(val: string) {
  editForm.value[primaryAuthKey.value] = val
  if (val !== '' && !editForm.value.submit_auth_at) {
    editForm.value.submit_auth_at = nowBeijingDateTime()
  }
}

function selectLinkedState(isLinked: boolean) {
  editForm.value.linked = isLinked
  if (isLinked) {
    if (!editForm.value.linked_at) editForm.value.linked_at = nowBeijingDateTime()
  } else {
    editForm.value.linked_at = ''
  }
}

async function saveStatusEdit() {
  if (!props.global || !current.value || savingStatus.value) return
  const targetId = current.value.id
  savingStatus.value = true
  try {
    const payload = {
      linked: editForm.value.linked,
      linked_at: editForm.value.linked ? editForm.value.linked_at || '' : '',
      submit_auth_at: editForm.value.submit_auth_at || '',
      auth_douyin: editForm.value.auth_douyin || '',
      auth_xiaohongshu: editForm.value.auth_xiaohongshu || '',
      auth_dianping: editForm.value.auth_dianping || '',
      auth_ctrip: editForm.value.auth_ctrip || '',
      customer_level: editForm.value.customer_level || '',
      account_level: editForm.value.account_level || '',
      expected_updated_at: editUpdatedAt,
      note: editForm.value.note || ''
    }
    const res = await api('/quark/authorizations/' + targetId, 'PUT', payload)
    if (res?.item) {
      current.value = res.item
      const idx = items.value.findIndex((item) => Number(item.id) === Number(targetId))
      if (idx >= 0) items.value[idx] = res.item
    }
    editingStatus.value = false
    ElMessage.success('授权状态已更新')
    refreshCounts()
    try {
      const ev = await api('/quark/authorizations/' + targetId + '/events')
      if (current.value && Number(current.value.id) === Number(targetId)) {
        events.value = ev.items || []
      }
    } catch {
      // 忽略历史刷新偶发失败
    }
  } catch (e) {
    ElMessage.error((e as Error).message)
  } finally {
    savingStatus.value = false
  }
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
async function openDetail(row: any, startEdit = false) {
  clearDetail()
  const request = detailRequest
  current.value = row
  if (props.global && startEdit) {
    initEditForm(row)
    editingStatus.value = true
  }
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
      data.nature ? '性质：' + data.nature : '',
      data.submit_auth_at ? '提交授权 ' + data.submit_auth_at : '',
      data.linked_at ? '关联 ' + data.linked_at : '待关联',
      data.account_level ? '账号等级：' + formatLevelLabel(data.account_level) : '',
      data.customer_level === '2' ? '25年账号' : data.customer_level,
      data.auth_douyin ? '抖音' + data.auth_douyin : '',
      data.auth_xiaohongshu ? '小红书' + data.auth_xiaohongshu : '',
      data.auth_dianping ? '点评' + data.auth_dianping : '',
      data.auth_ctrip ? '携程' + data.auth_ctrip : '',
      data.note ? '备注：' + data.note : ''
    ].filter(Boolean)
    return parts.join(' · ') || raw
  } catch {
    return raw
  }
}

async function downloadTemplate(type: 'batch' | 'customer') {
  if (templateBusy.value) return
  templateBusy.value = true
  uploadError.value = ''
  try {
    if (type === 'customer') {
      await download('/quark/customer-template.xlsx', '客户授权信息导入模板.xlsx')
    } else {
      await download('/quark/template.xlsx', '供应商授权账号导入模板.xlsx')
    }
  } catch (e) {
    uploadError.value = '模板下载失败：' + (e as Error).message
  } finally {
    templateBusy.value = false
  }
}

const levelSyncBusy = ref(false)
const levelSyncOpen = ref(false)
const levelSyncResult = ref<{
  rating_total: number
  matched: number
  updated: number
  cleared: number
  already_matched: number
  skipped_manual: number
} | null>(null)

async function runAccountLevelCalibration() {
  if (!props.global || levelSyncBusy.value) return
  try {
    await ElMessageBox.confirm(
      '系统按规范后的主页链接匹配评级校准库。查不到评级的账号会清空原自动等级，人工设置的等级会保留。确定执行校准吗？',
      '账号等级自动校准',
      { confirmButtonText: '开始自动校准', cancelButtonText: '取消', closeOnClickModal: false }
    )
  } catch {
    return
  }
  levelSyncBusy.value = true
  try {
    const res = await api('/quark/calibrate-account-level', 'POST', {}, undefined, 180_000)
    levelSyncResult.value = res
    levelSyncOpen.value = true
    if (res?.updated > 0) {
      void refreshPage()
    }
  } catch (e) {
    ElMessage.error((e as Error).message)
  } finally {
    levelSyncBusy.value = false
  }
}

const hvSyncBusy = ref(false)
const hvSyncOpen = ref(false)
const hvSyncResult = ref<{
  hv_total: number
  matched: number
  updated: number
  already_marked: number
  skipped: number
  conflicts: Array<{
    id: number
    platform: string
    nickname: string
    homepage: string
    reason: string
  }>
} | null>(null)

async function runHighValueCalibration() {
  if (!props.global || hvSyncBusy.value) return
  try {
    await ElMessageBox.confirm(
      '系统将自动读取「高价值账号管理」专用数据库中的账号链接，并在夸克授权列表内按主页链接自动查找匹配记录，将匹配到的账号性质标记为「高价值账号」（原机构归属与渠道授权结果保持不变）。确定执行自动校准吗？',
      '高价值账号自动校准',
      { confirmButtonText: '开始自动校准', cancelButtonText: '取消', closeOnClickModal: false }
    )
  } catch {
    return
  }
  hvSyncBusy.value = true
  try {
    const res = await api('/quark/calibrate-high-value', 'POST', {}, undefined, 180_000)
    hvSyncResult.value = res
    hvSyncOpen.value = true
    if (res?.updated > 0) {
      void refreshPage()
    }
  } catch (e) {
    ElMessage.error((e as Error).message)
  } finally {
    hvSyncBusy.value = false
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

async function uploadCustomer() {
  if (busy.value) return
  uploadError.value = ''
  if (!customerFile.value) {
    uploadError.value = '请选择客户授权信息表（.xlsx 或 .csv，最大 50MB）'
    return
  }
  busy.value = true
  try {
    const body = new FormData()
    body.append('file', customerFile.value)
    const result = await api('/quark/customer?async=1', 'POST', body, undefined, 300_000)
    emit('receipt', {
      filename: customerFile.value.name,
      kind: 'CUSTOMER',
      state: 'QUEUED',
      job_id: result.job_id
    })
    customerFile.value = undefined
    uploadModal.value = ''
    if (props.form === 'customer') emit('navigate', 'quark', {})
  } catch (e) {
    uploadError.value = (e as Error).message
  } finally {
    busy.value = false
  }
}

function handlePickedFile(file: File, target: 'book' | 'zip' | 'customer') {
  if (busy.value) return
  uploadError.value = uploadFileIssue(file, target)
  if (uploadError.value) {
    if (target === 'book') workbook.value = undefined
    if (target === 'zip') images.value = undefined
    if (target === 'customer') customerFile.value = undefined
    return
  }
  if (target === 'book') workbook.value = file
  if (target === 'zip') images.value = file
  if (target === 'customer') customerFile.value = file
}

function applyPreset() {
  if (!props.presetToken) return
  q.value = ''
  filterNature.value = ''
  platform.value = ''
  accountLevel.value = ''
  submitAuthStart.value = ''
  submitAuthEnd.value = ''
  linkedStart.value = ''
  linkedEnd.value = ''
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
    applyPreset()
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
          <button
            v-if="global"
            type="button"
            class="btn-beike-green"
            :disabled="levelSyncBusy"
            @click="runAccountLevelCalibration"
          >
            {{ levelSyncBusy ? '正在校准…' : '账号等级自动校准' }}
          </button>
          <button
            v-if="global"
            type="button"
            class="btn-beike-green"
            :disabled="hvSyncBusy"
            @click="runHighValueCalibration"
          >
            {{ hvSyncBusy ? '正在校准…' : '高价值账号自动校准' }}
          </button>
          <button v-if="global" type="button" class="btn-beike-green" @click="openCustomer">
            上传客户授权表
          </button>
          <button v-if="canImport" type="button" class="btn-supplier-white" @click="openBatch">
            批量登记上传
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

        <button
          type="button"
          class="btn-glass"
          style="height: 34px"
          :disabled="loading || exportBusy"
          @click="exportAuthorizations"
        >
          {{ exportBusy ? '正在导出…' : '一键导出已筛选数据' }}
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
              <el-option label="授权中" value="uncalibrated" />
              <el-option label="授权成功" value="授权成功" />
              <el-option label="授权失败" value="授权失败" />
              <el-option label="解除授权" value="解除授权" />
            </el-select>
          </div>
          <div class="gallery-filter-item">
            <span>账号等级</span>
            <el-select
              v-model="accountLevel"
              class="gallery-filter-select"
              aria-label="账号等级"
              placeholder="全部"
              @change="search"
            >
              <el-option label="全部" value="" />
              <el-option label="S 级" value="S" />
              <el-option label="A 级" value="A" />
              <el-option label="B 级" value="B" />
              <el-option label="C 级" value="C" />
              <el-option label="D 级" value="D" />
            </el-select>
          </div>
        </div>
        <div class="gallery-filter-item">
          <span>提交授权时间</span>
          <el-date-picker
            v-model="submitAuthRange"
            type="daterange"
            value-format="YYYY-MM-DD"
            range-separator="至"
            start-placeholder="开始日期"
            end-placeholder="结束日期"
            unlink-panels
            clearable
            aria-label="提交授权时间"
            class="quark-filter-date-range"
            :editable="false"
            @change="search"
          />
        </div>
        <div class="gallery-filter-item">
          <span>后台关联时间</span>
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
            class="quark-filter-date-range"
            :editable="false"
            @change="search"
          />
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
          {{ channelResult === 'uncalibrated' ? '授权中' : channelResult }} ×
        </button>
        <button v-if="accountLevel" @click="clearAdvanced('accountLevel')">
          等级 {{ accountLevel }} 级 ×
        </button>
        <button v-if="submitAuthStart || submitAuthEnd" @click="clearAdvanced('submitAuthRange')">
          提交授权 {{ formatRangeLabel(submitAuthStart, submitAuthEnd) }} ×
        </button>
        <button v-if="linkedStart || linkedEnd" @click="clearAdvanced('linkedRange')">
          后台关联 {{ formatRangeLabel(linkedStart, linkedEnd) }} ×
        </button>
        <button v-if="tag" @click="clearAdvanced('tag')">25年账号 ×</button>
      </div>
    </section>

    <section class="glass-panel" style="padding: 18px" :aria-busy="loading">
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
              <th scope="col">账号等级</th>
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
                }}</span>
                <small v-if="row.nature === '高价值账号'" class="hv-nature-badge">高价值账号</small>
                <small v-else class="table-secondary">{{ row.nature || '待认领' }}</small>
              </td>
              <td>
                <span class="table-status" :class="row.linked_at ? 'ok' : 'wait'">{{
                  row.linked_at ? '已关联' : '待关联'
                }}</span>
              </td>
              <td>
                <span class="table-status" :class="authClass(row.platform_auth)">{{
                  row.platform_auth || '授权中'
                }}</span>
              </td>
              <td>
                <span v-if="row.account_level" class="account-level-badge">{{
                  formatLevelLabel(row.account_level)
                }}</span>
              </td>
              <td class="table-date">{{ row.submit_auth_at || '—' }}</td>
              <td>
                <div class="row-actions-inline">
                  <button
                    type="button"
                    class="table-text-action"
                    :aria-label="'查看' + row.external_nickname + '详情'"
                    @click="openDetail(row)"
                  >
                    详情
                  </button>
                  <button
                    v-if="global"
                    type="button"
                    class="table-text-action beike-green"
                    :aria-label="'修改' + row.external_nickname + '授权状态'"
                    @click="openDetail(row, true)"
                  >
                    修改
                  </button>
                </div>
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
            ? '可以调整筛选条件后重试。'
            : '登记已提交授权的账号，集中保存截图并跟进客户校准结果。'
        "
      >
        <button v-if="filtered" type="button" class="btn-glass" @click="resetFilters">
          清除筛选条件
        </button>
        <button v-else-if="canImport" type="button" class="btn-supplier-white" @click="openBatch">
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
        v-model:import-org-id="importOrgId"
        :global="global"
        :suppliers="suppliers"
        :busy="busy"
        :template-busy="templateBusy"
        :upload-error="uploadError"
        :workbook="workbook"
        :images="images"
        :customer-file="customerFile"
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
          class="btn-supplier-white"
          :disabled="busy"
          @click="uploadSupplier"
        >
          {{ busy ? '正在提交…' : '提交批量登记' }}
        </button>
        <button
          v-else-if="uploadModal === 'customer'"
          type="button"
          class="btn-beike-green"
          :disabled="busy"
          @click="uploadCustomer"
        >
          {{ busy ? '正在上传…' : '上传客户授权表' }}
        </button>
      </template>
    </el-dialog>
  </template>

  <!-- 兼容直接路由（#quark-batch / #quark-customer）渲染同款表单面板 -->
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
      v-model:import-org-id="importOrgId"
      :global="global"
      :suppliers="suppliers"
      :busy="busy"
      :template-busy="templateBusy"
      :upload-error="uploadError"
      :workbook="workbook"
      :images="images"
      :customer-file="customerFile"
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
        class="btn-supplier-white"
        :disabled="busy"
        @click="uploadSupplier"
      >
        {{ busy ? '正在提交…' : '提交批量登记' }}
      </button>
      <button
        v-else-if="form === 'customer'"
        type="button"
        class="btn-beike-green"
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
        <p v-else-if="confirmationFailed">
          待确认队列暂未加载，请到「操作日志 → 夸克登记记录」核对。
        </p>
        <button
          v-if="nextStep.action && !confirmationLoading"
          type="button"
          class="btn-beike-green"
          style="height: 34px; margin-top: 10px; padding: 0 14px; font-size: 13px"
          @click="followNextStep"
        >
          {{ nextActionLabel }}
        </button>
      </section>
      <section class="detail-section">
        <div class="detail-section-header">
          <h3>授权状态</h3>
          <button
            v-if="global && !editingStatus"
            type="button"
            class="table-text-action beike-green"
            @click="startEditStatus"
          >
            人工修改
          </button>
        </div>
        <dl v-if="!editingStatus || !global" class="detail-fields">
          <dt>关联情况</dt>
          <dd>{{ current.linked_at ? '已关联' : '待关联' }}</dd>
          <dt>所属平台结果</dt>
          <dd>{{ current.platform_auth || '授权中' }}</dd>
          <dt>账号等级</dt>
          <dd>
            <span v-if="current.account_level" class="account-level-badge">{{
              formatLevelLabel(current.account_level)
            }}</span>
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
        <div v-else class="quark-edit-card">
          <div class="quark-edit-field">
            <span class="quark-edit-label">所属平台结果（{{ current.platform }}）</span>
            <div class="quark-pill-group" role="group" aria-label="所属平台结果">
              <button
                v-for="opt in authChoiceOptions"
                :key="opt.value || 'empty'"
                type="button"
                class="quark-pill"
                :class="[opt.tone, { active: editForm[primaryAuthKey] === opt.value }]"
                :disabled="savingStatus"
                @click="selectPrimaryAuth(opt.value)"
              >
                {{ opt.label }}
              </button>
            </div>
          </div>

          <div class="quark-edit-field">
            <span class="quark-edit-label">关联情况</span>
            <div class="quark-pill-group" role="group" aria-label="关联情况">
              <button
                type="button"
                class="quark-pill wait"
                :class="{ active: !editForm.linked }"
                :disabled="savingStatus"
                @click="selectLinkedState(false)"
              >
                待关联
              </button>
              <button
                type="button"
                class="quark-pill ok"
                :class="{ active: editForm.linked }"
                :disabled="savingStatus"
                @click="selectLinkedState(true)"
              >
                已关联
              </button>
            </div>
          </div>

          <div class="quark-edit-field">
            <span class="quark-edit-label">提交授权时间</span>
            <div class="quark-time-row">
              <el-date-picker
                v-model="editForm.submit_auth_at"
                type="datetime"
                value-format="YYYY-MM-DD HH:mm:ss"
                format="YYYY-MM-DD HH:mm:ss"
                placeholder="选择提交授权时间"
                clearable
                style="flex: 1; min-width: 0"
                :disabled="savingStatus"
              />
              <button
                type="button"
                class="btn-glass quark-now-btn"
                :disabled="savingStatus"
                @click="editForm.submit_auth_at = nowBeijingDateTime()"
              >
                此刻
              </button>
            </div>
          </div>

          <div v-if="editForm.linked" class="quark-edit-field">
            <span class="quark-edit-label">后台关联时间</span>
            <div class="quark-time-row">
              <el-date-picker
                v-model="editForm.linked_at"
                type="datetime"
                value-format="YYYY-MM-DD HH:mm:ss"
                format="YYYY-MM-DD HH:mm:ss"
                placeholder="选择后台关联时间"
                clearable
                style="flex: 1; min-width: 0"
                :disabled="savingStatus"
              />
              <button
                type="button"
                class="btn-glass quark-now-btn"
                :disabled="savingStatus"
                @click="editForm.linked_at = nowBeijingDateTime()"
              >
                此刻
              </button>
            </div>
          </div>

          <div class="quark-edit-field">
            <span class="quark-edit-label">账号等级</span>
            <el-select
              v-model="editForm.account_level"
              filterable
              allow-create
              default-first-option
              clearable
              placeholder="选择或输入账号等级（S / A / B / C / D）"
              style="width: 100%"
              :disabled="savingStatus"
            >
              <el-option label="无（清空）" value="" />
              <el-option label="S 级" value="S" />
              <el-option label="A 级" value="A" />
              <el-option label="B 级" value="B" />
              <el-option label="C 级" value="C" />
              <el-option label="D 级" value="D" />
            </el-select>
          </div>

          <div class="quark-edit-field">
            <span class="quark-edit-label">客户标签</span>
            <el-select
              v-model="editForm.customer_level"
              filterable
              allow-create
              default-first-option
              clearable
              placeholder="选择或输入客户标签"
              style="width: 100%"
              :disabled="savingStatus"
            >
              <el-option label="无（清空）" value="" />
              <el-option label="25年账号（2）" value="2" />
              <el-option label="高价值" value="高价值" />
            </el-select>
          </div>

          <div class="quark-edit-extra">
            <button
              type="button"
              class="table-text-action"
              :disabled="savingStatus"
              @click="moreChannelsOpen = !moreChannelsOpen"
            >
              {{ moreChannelsOpen ? '收起其他渠道结果 ▲' : '调整其他渠道结果 ▼' }}
            </button>
            <div v-if="moreChannelsOpen" class="quark-extra-grid">
              <div v-for="ch in otherChannels" :key="ch.key" class="quark-edit-field">
                <span class="quark-edit-label">{{ ch.label }}</span>
                <el-select v-model="editForm[ch.key]" style="width: 100%" :disabled="savingStatus">
                  <el-option
                    v-for="opt in authChoiceOptions"
                    :key="opt.value || 'empty'"
                    :label="opt.label"
                    :value="opt.value"
                  />
                </el-select>
              </div>
            </div>
          </div>

          <div class="quark-edit-field">
            <span class="quark-edit-label">修改备注（选填）</span>
            <el-input
              v-model="editForm.note"
              maxlength="200"
              clearable
              placeholder="如：核对夸克后台截图与关联记录后修正"
              :disabled="savingStatus"
            />
          </div>

          <div class="quark-edit-actions">
            <button
              type="button"
              class="btn-glass"
              :disabled="savingStatus"
              @click="cancelEditStatus"
            >
              取消
            </button>
            <button
              type="button"
              class="btn-beike-green"
              :disabled="savingStatus"
              @click="saveStatusEdit"
            >
              {{ savingStatus ? '正在保存…' : '保存修改' }}
            </button>
          </div>
        </div>
      </section>
      <section class="detail-section">
        <h3>登记资料</h3>
        <dl class="detail-fields">
          <dt>机构 / 性质</dt>
          <dd>
            {{ aliasOrgName(current.org_name, organizations, global) }} /
            <span v-if="current.nature === '高价值账号'" class="hv-nature-badge">高价值账号</span>
            <template v-else>{{ current.nature || '待认领' }}</template>
          </dd>
          <dt>建联人</dt>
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

  <el-dialog
    v-if="!form"
    v-model="hvSyncOpen"
    title="高价值账号自动校准结果"
    width="min(560px, 92vw)"
    align-center
  >
    <div v-if="hvSyncResult" class="hv-sync-summary">
      <div class="hv-sync-metrics">
        <div class="hv-metric-card">
          <span>高价值专用库总数</span>
          <strong>{{ count(hvSyncResult.hv_total) }}</strong>
        </div>
        <div class="hv-metric-card">
          <span>授权列表命中条数</span>
          <strong>{{ count(hvSyncResult.matched) }}</strong>
        </div>
        <div class="hv-metric-card highlight">
          <span>本次新标记高价值</span>
          <strong>{{ count(hvSyncResult.updated) }}</strong>
        </div>
        <div class="hv-metric-card">
          <span>原已为高价值账号</span>
          <strong>{{ count(hvSyncResult.already_marked) }}</strong>
        </div>
      </div>
      <p v-if="hvSyncResult.hv_total === 0" class="quark-hint">
        「高价值账号管理」专用数据库中暂无账号数据，请先前往顶栏「高价值账号管理」导入后再执行自动校准。
      </p>
      <div v-if="hvSyncResult.skipped > 0" class="hv-sync-conflicts">
        <p class="hv-sync-conflict-title">
          以下 {{ hvSyncResult.skipped }} 条记录因同主页已存在高价值账号而跳过：
        </p>
        <ul>
          <li v-for="c in hvSyncResult.conflicts" :key="c.id">
            #{{ c.id }} · {{ c.platform }} · {{ c.nickname || c.homepage }} — {{ c.reason }}
          </li>
        </ul>
      </div>
    </div>
    <template #footer>
      <button type="button" class="btn-beike-green" @click="hvSyncOpen = false">确定</button>
    </template>
  </el-dialog>

  <el-dialog
    v-if="!form"
    v-model="levelSyncOpen"
    title="账号等级自动校准结果"
    width="min(560px, 92vw)"
    align-center
  >
    <div v-if="levelSyncResult" class="hv-sync-summary">
      <div class="hv-sync-metrics">
        <div class="hv-metric-card">
          <span>评级校准库有效等级总数</span>
          <strong>{{ count(levelSyncResult.rating_total) }}</strong>
        </div>
        <div class="hv-metric-card">
          <span>授权列表命中条数</span>
          <strong>{{ count(levelSyncResult.matched) }}</strong>
        </div>
        <div class="hv-metric-card highlight">
          <span>本次更新账号等级</span>
          <strong>{{ count(levelSyncResult.updated) }}</strong>
        </div>
        <div class="hv-metric-card">
          <span>原等级已一致</span>
          <strong>{{ count(levelSyncResult.already_matched) }}</strong>
        </div>
      </div>
      <p v-if="levelSyncResult.cleared > 0" class="quark-hint">
        已清空 {{ count(levelSyncResult.cleared) }} 条账号的旧等级。
      </p>
      <p v-if="levelSyncResult.skipped_manual > 0" class="quark-hint">
        已保留 {{ count(levelSyncResult.skipped_manual) }} 条人工设置的账号等级。
      </p>
      <p
        v-if="levelSyncResult.rating_total === 0 && levelSyncResult.matched === 0"
        class="quark-hint"
      >
        「账号评级校准数据库」中暂无可匹配的评级记录。
      </p>
    </div>
    <template #footer>
      <button type="button" class="btn-beike-green" @click="levelSyncOpen = false">确定</button>
    </template>
  </el-dialog>
</template>

<style scoped>
.account-advanced-filters .quark-filter-date-range {
  width: min(260px, 100%);
}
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
.row-actions-inline {
  display: inline-flex;
  align-items: center;
  gap: 10px;
}
.table-text-action.accent {
  color: #2563eb;
  font-weight: 600;
}
.detail-section-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  margin: 22px 0 12px;
}
.account-sample-drawer .detail-section-header h3 {
  margin: 0;
}
.quark-edit-card {
  display: flex;
  flex-direction: column;
  gap: 14px;
  padding: 16px;
  border-radius: 16px;
  background: linear-gradient(180deg, rgba(248, 251, 255, 0.94), rgba(241, 246, 255, 0.88));
  border: 1px solid rgba(191, 212, 242, 0.85);
}
.quark-edit-field {
  display: flex;
  flex-direction: column;
  gap: 6px;
}
.quark-edit-label {
  font-size: 12px;
  font-weight: 600;
  color: #475569;
}
.quark-pill-group {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
}
.quark-pill {
  padding: 6px 12px;
  border-radius: 999px;
  border: 1px solid #cbd5e1;
  background: rgba(255, 255, 255, 0.9);
  color: #475569;
  font-size: 12.5px;
  font-weight: 500;
  cursor: pointer;
  transition: all 0.16s ease;
}
.quark-pill:hover:not(:disabled) {
  border-color: #94a3b8;
  color: #0f172a;
}
.quark-pill.active.ok {
  background: #ecfdf5;
  border-color: #10b981;
  color: #047857;
  font-weight: 600;
}
.quark-pill.active.wait {
  background: #eff6ff;
  border-color: #3b82f6;
  color: #1d4ed8;
  font-weight: 600;
}
.quark-pill.active.no {
  background: #fef2f2;
  border-color: #ef4444;
  color: #b91c1c;
  font-weight: 600;
}
.quark-time-row {
  display: flex;
  align-items: center;
  gap: 8px;
}
.quark-now-btn {
  height: 32px;
  padding: 0 12px;
  font-size: 12px;
  flex-shrink: 0;
}
.quark-edit-extra {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: 10px;
}
.quark-extra-grid {
  width: 100%;
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 10px;
}
@media (max-width: 560px) {
  .quark-extra-grid {
    grid-template-columns: 1fr;
  }
}
.quark-edit-actions {
  display: flex;
  justify-content: flex-end;
  gap: 10px;
  padding-top: 6px;
  border-top: 1px dashed rgba(203, 218, 240, 0.9);
}
.hv-nature-badge {
  display: inline-flex;
  align-items: center;
  width: fit-content;
  margin-top: 2px;
  padding: 1px 8px;
  border-radius: 999px;
  font-size: 11.5px;
  font-weight: 700;
  color: #b45309;
  background: linear-gradient(155deg, #fffbeb, #fef3c7);
  border: 1px solid rgba(245, 158, 11, 0.45);
}
.account-level-badge {
  display: inline-flex;
  align-items: center;
  padding: 2px 10px;
  border-radius: 999px;
  font-size: 12px;
  font-weight: 700;
  color: #047857;
  background: linear-gradient(155deg, #ecfdf5, #d1fae5);
  border: 1px solid rgba(16, 185, 129, 0.4);
}
.hv-sync-metrics {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 10px;
}
.hv-metric-card {
  padding: 12px 14px;
  border-radius: 12px;
  background: #f8fafc;
  border: 1px solid #e2e8f0;
  display: flex;
  flex-direction: column;
  gap: 4px;
}
.hv-metric-card span {
  font-size: 12px;
  color: #64748b;
}
.hv-metric-card strong {
  font-size: 20px;
  font-weight: 700;
  color: #0f172a;
}
.hv-metric-card.highlight {
  background: linear-gradient(155deg, #ecfdf5, #f0fdf4);
  border-color: rgba(16, 185, 129, 0.45);
}
.hv-metric-card.highlight strong {
  color: #047857;
}
.hv-sync-conflicts {
  margin-top: 12px;
  padding: 10px 12px;
  border-radius: 10px;
  background: #fffbeb;
  border: 1px solid #fde68a;
  font-size: 12.5px;
  color: #92400e;
}
.hv-sync-conflict-title {
  margin: 0 0 6px;
  font-weight: 600;
}
.hv-sync-conflicts ul {
  margin: 0;
  padding-left: 18px;
}
</style>
