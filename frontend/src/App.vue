<script setup lang="ts">
import { defineAsyncComponent, computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { ElMessage, ElMessageBox } from './plugins/element'
import {
  DataAnalysis,
  OfficeBuilding,
  User as UserIcon,
  Connection,
  Upload,
  Document,
  Download,
  Clock,
  Setting,
  Refresh,
  Check,
  Files
} from '@element-plus/icons-vue'
import { api, download, setCSRF } from './api'
import AccountsView from './views/AccountsView.vue'
import DashboardView from './views/DashboardView.vue'
import ExportsView from './views/ExportsView.vue'
import LoginView from './views/LoginView.vue'
import PasswordDialog from './components/PasswordDialog.vue'
import SingleSubmitDialog from './components/SingleSubmitDialog.vue'
import BatchUploadDialog from './components/BatchUploadDialog.vue'
import LogsView from './views/LogsView.vue'
import SettingsView from './views/SettingsView.vue'
import AdminView from './views/AdminView.vue'
import ProfileView from './views/ProfileView.vue'
import HistoryRecordsView from './views/HistoryRecordsView.vue'
import ImportsView from './views/ImportsView.vue'
import ImportUploadView from './views/ImportUploadView.vue'
import QuarkUploadReceipt from './components/QuarkUploadReceipt.vue'
import { roleNames, statusLabels as labels } from './constants/labels'
import type { AccountViewFilter, NavPreset } from './types/navigation'
import type { QuarkFilters, QuarkUploadReceipt as QuarkReceiptModel } from './types/quark'
import { count, date, exportBatchFilename } from './utils/format'
import { aliasOrgName } from './utils/orgAlias'

const dashboardPreset = ref<{ day?: string; detail?: string }>()
const dashboardKey = ref(0)
const accountViewFilter = ref<AccountViewFilter>('all')
const activeView = ref<{ refresh?: (silent?: boolean) => Promise<void> } | null>(null)

// 这些页面自己负责取数，壳层只需转发“刷新”。
const selfLoadedPages = [
  'dashboard',
  'accounts',
  'exports',
  'settings',
  'logs',
  'review-logs',
  'quark',
  'quark-batch',
  'quark-single',
  'quark-customer',
  'quark-dashboard',
  'quark-batches'
]
const ReviewPanel = defineAsyncComponent(() => import('./views/ReviewPanel.vue'))
const ReviewLogsView = defineAsyncComponent(() => import('./views/ReviewLogsView.vue'))
const DistributionPanel = defineAsyncComponent(() => import('./components/DistributionPanel.vue'))
const QuarkAuthView = defineAsyncComponent(() => import('./views/QuarkAuthView.vue'))
const QuarkDashboardView = defineAsyncComponent(() => import('./views/QuarkDashboardView.vue'))
const QuarkBatchesView = defineAsyncComponent(() => import('./views/QuarkBatchesView.vue'))

const me = ref<any>(null),
  mustChange = ref(false),
  passwordOpen = ref(false),
  booting = ref(true),
  busy = ref(false),
  error = ref(''),
  page = ref('accounts'),
  dialog = ref('')

// 业务线状态（账号提报 / 夸克授权）
type BusinessLine = 'submit' | 'quark'
const line = ref<BusinessLine>(localStorage.getItem('beike-line') === 'quark' ? 'quark' : 'submit')
const lineMenuOpen = ref(false)
watch(line, (val) => localStorage.setItem('beike-line', val))

const quarkReceipt = ref<QuarkReceiptModel | null>(null)
const quarkDashboardOrg = ref(0)
const quarkConfirmationId = ref(0)
const quarkPreset = ref<{
  orgId: number
  filters: QuarkFilters
  token: number
} | null>(null)
let quarkPresetSeq = 0

function onQuarkReceipt(result: QuarkReceiptModel) {
  quarkReceipt.value = result
  void activeView.value?.refresh?.(true)
}
function resumeQuarkReceipt(jobId: number) {
  quarkReceipt.value = {
    filename: '客户授权表重放任务 #' + jobId,
    kind: 'CUSTOMER',
    state: 'QUEUED',
    job_id: jobId
  }
}

const adminManagePages = ['organizations', 'groups', 'users']
const historyTab = ref('records')
const historyStatus = ref('ACCEPTED')
function onDistributionSynced(payload?: { distributeDate?: string }) {
  dashboardPreset.value = {
    day: payload?.distributeDate || new Date(Date.now() + 8 * 3600000).toISOString().slice(0, 10),
    detail: 'distributed'
  }
  dashboardKey.value++
  go('dashboard')
}
// 看板里的卡片点击后要带筛选跳到别的页面。
function navigateFromView(target: string, preset: NavPreset) {
  if (preset.historyStatus) historyStatus.value = preset.historyStatus
  if (preset.historyTab) historyTab.value = preset.historyTab
  if (preset.accountViewFilter) accountViewFilter.value = preset.accountViewFilter
  if (preset.quarkConfirmationId !== undefined)
    quarkConfirmationId.value = preset.quarkConfirmationId
  if (preset.quarkFilters !== undefined || preset.quarkOrgId !== undefined) {
    quarkPreset.value = {
      orgId: preset.quarkOrgId ?? 0,
      filters: preset.quarkFilters || {},
      token: ++quarkPresetSeq
    }
  }
  go(target)
}
function markUpdated() {
  lastUpdated.value = new Date().toLocaleTimeString('zh-CN', {
    hour12: false,
    timeZone: 'Asia/Shanghai'
  })
}
function refreshPage() {
  if (!selfLoadedPages.includes(page.value)) void load()
  void activeView.value?.refresh?.()
}
const login = ref({ username: '', password: '' }),
  orgs = ref<any[]>([]),
  groupList = ref<any[]>([]),
  imports = ref<any[]>([]),
  distributionBatches = ref<any[]>([]),
  exportBatches = ref<any[]>([]),
  downloadingExportId = ref(0),
  file = ref<File>(),
  sourceOrg = ref<number>(),
  selectedBatch = ref<any>(null),
  rows = ref<any[]>([]),
  rowAfter = ref(0)

// 前端角色判断只用于控制界面，真实权限由后端校验。
const global = computed(() => me.value?.role === 'SUPER_ADMIN'),
  manage = computed(() => ['SUPER_ADMIN', 'ORG_ADMIN'].includes(me.value?.role))
const canRegister = computed(
  () => global.value || (me.value?.can_import && me.value?.org_kind === 'SUPPLIER')
)

const navigation = computed(() =>
  [
    { id: 'reviews', label: '审核', icon: Check, show: global.value },
    { id: 'review-logs', label: '审核日志', icon: Document, show: true },
    { id: 'profile', label: '我的资料', icon: UserIcon, show: true },
    { id: 'dashboard', label: '数据看板', icon: DataAnalysis, show: true },
    { id: 'accounts', label: '导入账号', icon: Document, show: true },
    { id: 'supplier', label: '供应商提报', icon: Upload, show: me.value?.can_import },
    {
      id: 'history',
      label: '历史查重库',
      icon: Connection,
      show: global.value && me.value?.can_import
    },
    { id: 'imports', label: '导入/导出', icon: Files, show: true },
    { id: 'exports', label: '导出中心', icon: Download, show: global.value },
    {
      id: 'organizations',
      label: global.value ? '组号管理' : '机构管理',
      icon: OfficeBuilding,
      show: manage.value
    },
    { id: 'groups', label: '群组管理', icon: Connection, show: manage.value },
    { id: 'users', label: '用户管理', icon: UserIcon, show: manage.value },
    { id: 'settings', label: '准入设置', icon: Setting, show: global.value },
    { id: 'logs', label: '操作日志', icon: Clock, show: manage.value },
    // 夸克授权业务线页面
    { id: 'quark', label: '授权列表', icon: Document, show: true },
    { id: 'quark-single', label: '单条登记', icon: Upload, show: canRegister.value },
    { id: 'quark-batch', label: '批量登记', icon: Upload, show: canRegister.value },
    { id: 'quark-customer', label: '上传客户授权表', icon: Upload, show: global.value },
    { id: 'quark-dashboard', label: '授权看板', icon: DataAnalysis, show: true },
    { id: 'quark-batches', label: '登记记录', icon: Files, show: true }
  ].filter((n) => n.show)
)

const quarkFormPages = {
  'quark-batch': 'batch',
  'quark-single': 'single',
  'quark-customer': 'customer'
} as const
const quarkForm = computed(() => quarkFormPages[page.value as keyof typeof quarkFormPages])
const isQuarkPage = computed(() => page.value.startsWith('quark'))

const workspaceImport = ref(false)
const singleSubmit = ref(false)
const currentImport = ref<any>(null),
  importProgressError = ref('')
let checkingImport = false
async function checkCurrentImport(force = false) {
  if (
    checkingImport ||
    !me.value ||
    !currentImport.value ||
    (!force && !['QUEUED', 'RUNNING'].includes(currentImport.value.state))
  )
    return
  checkingImport = true
  const id = currentImport.value.id,
    owner = me.value.id
  try {
    const batch = await api('/imports/' + id)
    if (me.value?.id !== owner || currentImport.value?.id !== id) return
    if (!batch) throw new Error('暂未找到本次导入记录，请重试')
    currentImport.value = batch
    importProgressError.value = ''
    if (['COMPLETED', 'FAILED'].includes(batch.state)) await load()
  } catch (e) {
    if (me.value?.id === owner) importProgressError.value = (e as Error).message
  } finally {
    checkingImport = false
  }
}

function openWorkspace() {
  if (busy.value || !me.value?.can_import) return
  if (!global.value) sourceOrg.value = me.value.org_id
  else if (!supplierOrgs.value.some((item) => item.id === sourceOrg.value)) {
    sourceOrg.value = supplierOrgs.value[0]?.id
  }
  clearFile()
  workspaceImport.value = true
}
const loading = ref(false),
  lastUpdated = ref(''),
  compact = ref(localStorage.getItem('beike-density') === 'compact')
const rowTrail = ref<number[]>([]),
  rowCursor = ref(0),
  dragging = ref(false),
  pickerVersion = ref(0)
const dataPages = ['supplier', 'history', 'imports', 'exports']
const adminPages = ['organizations', 'groups', 'users', 'settings', 'logs']

// 顶栏主导航：按当前业务线切换（单条在前、批量在后）
const primaryNav = computed(() => {
  if (line.value === 'quark') {
    return [
      { id: 'quark', label: '授权列表', kind: 'page' as const },
      ...(canRegister.value
        ? [
            { id: 'quark-single', label: '单条登记', kind: 'page' as const },
            { id: 'quark-batch', label: '批量登记', kind: 'batch-page' as const }
          ]
        : []),
      ...(global.value
        ? [{ id: 'quark-customer', label: '上传客户授权表', kind: 'page' as const }]
        : []),
      { id: 'quark-dashboard', label: '授权看板', kind: 'page' as const },
      { id: 'quark-batches', label: '登记记录', kind: 'page' as const },
      { id: 'profile', label: '我的资料', kind: 'page' as const }
    ]
  }
  return [
    ...(me.value?.can_import
      ? [
          { id: 'single', label: '单条提报', kind: 'single' as const },
          { id: 'batch', label: '批量提报', kind: 'batch' as const }
        ]
      : []),
    ...(global.value ? [{ id: 'reviews', label: '审核', kind: 'page' as const }] : []),
    { id: 'dashboard', label: '数据看板', kind: 'page' as const },
    { id: 'profile', label: '我的资料', kind: 'page' as const }
  ]
})

function switchLine(next: BusinessLine) {
  lineMenuOpen.value = false
  line.value = next
  const target = next === 'quark' ? 'quark' : 'accounts'
  if (page.value !== target) go(target)
}

function closeLineMenu() {
  lineMenuOpen.value = false
}

const activeSection = computed(() =>
  dataPages.includes(page.value)
    ? 'accounts'
    : adminPages.includes(page.value)
      ? 'profile'
      : page.value
)
const profileFeatures = computed(() => {
  const ids =
    me.value?.role === 'SUPER_ADMIN'
      ? ['organizations', 'history', 'review-logs', 'imports', 'logs']
      : me.value?.role === 'ORG_ADMIN'
        ? ['users', 'review-logs', 'imports', 'logs']
        : global.value
          ? ['history', 'review-logs', 'imports']
          : ['review-logs', 'imports']
  const names: Record<string, string> = {
    organizations: '管理系统',
    users: '管理系统',
    history: '数据导入',
    'review-logs': '审核日志',
    imports: '导入/导出',
    logs: '操作日志',
    settings: '准入设置'
  }
  const hints: Record<string, string> = {
    organizations: '管理机构与成员账号',
    users: '管理成员账号与使用权限',
    history: '导入历史账号，建立查重基线',
    'review-logs': '查看已审核账号的结果记录',
    imports: '查看各来源导入记录与导出批次',
    logs: '查看近期操作与权限变更',
    settings: '设置后续提报的准入条件'
  }
  return ids
    .map((id) => navigation.value.find((n) => n.id === id))
    .filter((n): n is NonNullable<typeof n> => !!n)
    .map((n) => ({ ...n, label: names[n.id], hint: hints[n.id] }))
})
const descriptions: Record<string, string> = {
  profile: '查看个人资料，进入你有权限使用的管理功能。',
  dashboard: '掌握账号流转进度，快速进入今天的协作任务。',
  accounts: '以卡片浏览已入库账号；机构仅查看自身数据，贝壳统一查看全部机构。',
  supplier: '选择来源机构，上传提报工作簿，后台自动校验并入库。',
  history: '导入历史 ID 与主页链接，维护统一的查重基线。',
  imports: '按来源查看供应商、系统、历史和评级导入，并核对导出批次。',
  exports: '统一查重并生成客户文件，追踪每一次交付。',
  organizations: '管理供应商机构，明确各机构的数据边界。',
  groups: '按团队建立群组，在用户管理中分配成员与管理员。',
  users: '管理登录账号、所属机构与角色，按需开放导入权限。',
  settings: '调整后续提报的准入条件，已入库记录不受影响。',
  logs: '按时间查看数据处理与权限变更记录。'
}
const runningImports = computed(
  () => imports.value.filter((i) => ['QUEUED', 'RUNNING'].includes(i.state)).length
)
let requestNumber = 0,
  directoryLoaded = false
function initialPage() {
  const target = location.hash.slice(1) === 'data' ? 'accounts' : location.hash.slice(1)
  if (location.hash === '#data') history.replaceState(null, '', '#accounts')
  const fallback = line.value === 'quark' ? 'quark' : 'accounts'
  page.value = navigation.value.some((n) => n.id === target) ? target : fallback
  if (page.value.startsWith('quark')) line.value = 'quark'
  prepareSource()
  document.title = `${title.value} · 贝壳新媒体平台`
}
function prepareSource() {
  if (page.value === 'supplier')
    sourceOrg.value = global.value ? supplierOrgs.value[0]?.id : me.value?.org_id
  else if (page.value === 'history')
    sourceOrg.value = orgs.value.find((o) => o.kind === 'BEIKE')?.id
}
function hashChanged() {
  if (location.hash === '#data') {
    history.replaceState(null, '', '#accounts')
    go('accounts', false)
    return
  }
  const target = location.hash.slice(1)
  if (target !== page.value && navigation.value.some((n) => n.id === target)) go(target, false)
}
function validateFile(chosen?: File) {
  error.value = ''
  if (!chosen) return
  file.value = undefined
  if (!/\.xlsx$/i.test(chosen.name)) {
    error.value = '请选择 .xlsx 格式的 Excel 工作簿'
    return
  }
  if (chosen.size > 50 * 1024 * 1024) {
    error.value = '文件超过 50MB，请拆分后上传'
    return
  }
  if (chosen.size === 0) {
    error.value = '文件为空，请重新选择'
    return
  }
  file.value = chosen
}
function dropFile(event: DragEvent) {
  dragging.value = false
  if (busy.value) return
  const files = event.dataTransfer?.files
  if (files && files.length > 1) {
    error.value = '每次只能导入一个工作簿'
    return
  }
  validateFile(files?.[0])
}
function clearFile() {
  file.value = undefined
  pickerVersion.value++
  error.value = ''
}
const title = computed(() => navigation.value.find((n) => n.id === page.value)?.label || '导入账号')
async function action(fn: () => Promise<void>) {
  if (busy.value) return
  busy.value = true
  error.value = ''
  try {
    await fn()
  } catch (e) {
    error.value = (e as Error).message
  } finally {
    busy.value = false
  }
}
function requirePasswordChange() {
  mustChange.value = true
  passwordOpen.value = true
}
async function onPasswordChanged() {
  mustChange.value = false
  passwordOpen.value = false
  me.value = null
  setCSRF('')
  login.value = { username: '', password: '' }
  error.value = '密码已修改，请使用新密码登录'
}
async function restore() {
  try {
    me.value = await api('/me')
    setCSRF(me.value.csrf)
    if (me.value.must_change_password) {
      requirePasswordChange()
      return
    }
    await loadBase()
    initialPage()
    await load()
  } catch {
    me.value = null
  } finally {
    booting.value = false
  }
}
async function signIn() {
  if (busy.value) return
  busy.value = true
  error.value = ''
  const username = login.value.username
  try {
    await api('/login', 'POST', login.value, undefined, 20_000)
    me.value = await api('/me')
    setCSRF(me.value.csrf)
    login.value = { username: '', password: '' }
    if (me.value.must_change_password) {
      requirePasswordChange()
      return
    }
    const target = line.value === 'quark' ? 'quark' : 'accounts'
    page.value = target
    location.hash = target
    await loadBase()
    await load()
  } catch (e) {
    login.value = { username, password: '' }
    error.value = (e as Error).message
  } finally {
    busy.value = false
  }
}
async function signOut() {
  await action(async () => {
    await api('/logout', 'POST')
    currentImport.value = null
    me.value = null
    login.value = { username: '', password: '' }
    setCSRF('')
  })
}
async function loadBase() {
  const [organizations, groups] = await Promise.all([api('/organizations'), api('/groups')])
  orgs.value = organizations
  groupList.value = groups
  directoryLoaded = true
  sourceOrg.value = me.value.org_id
}
async function loadDirectory() {
  if (directoryLoaded) return { organizations: orgs.value, groups: groupList.value }
  const [organizations, groups] = await Promise.all([api('/organizations'), api('/groups')])
  orgs.value = organizations
  groupList.value = groups
  directoryLoaded = true
  return { organizations, groups }
}
async function load(silent = false) {
  if (selfLoadedPages.includes(page.value)) return
  const request = ++requestNumber,
    target = page.value,
    owner = me.value?.id
  if (!silent) {
    loading.value = true
    error.value = ''
  }
  try {
    let result: any
    // 机构/群组/用户页：目录由壳层维护，用户列表由 AdminView 自己加载。
    if (adminManagePages.includes(target)) result = await loadDirectory()
    if (['imports', 'supplier', 'history'].includes(target)) {
      const withHub = target === 'imports' && global.value
      const parts = await Promise.all([
        api('/imports'),
        ...(withHub ? [api('/distribution/batches'), api('/exports')] : [])
      ])
      result = parts[0]
      if (withHub) {
        distributionBatches.value = parts[1]
        exportBatches.value = parts[2]
      }
    }
    if (request !== requestNumber || target !== page.value || owner !== me.value?.id) return
    if (adminManagePages.includes(target)) {
      orgs.value = result.organizations
      groupList.value = result.groups
    }
    if (['imports', 'supplier', 'history'].includes(target)) imports.value = result
    lastUpdated.value = new Date().toLocaleTimeString('zh-CN', {
      hour12: false,
      timeZone: 'Asia/Shanghai'
    })
  } catch (e) {
    if (request === requestNumber && !silent) error.value = (e as Error).message
  } finally {
    if (request === requestNumber) loading.value = false
  }
}
function go(p: string, updateHash = true) {
  workspaceImport.value = false
  lineMenuOpen.value = false
  if (!navigation.value.some((n) => n.id === p)) return
  if (page.value === 'quark-batches' && p !== 'quark-batches') quarkConfirmationId.value = 0
  page.value = p
  if (p.startsWith('quark')) line.value = 'quark'
  else if (['accounts', 'reviews', 'dashboard', 'supplier', 'history', 'imports'].includes(p))
    line.value = 'submit'
  selectedBatch.value = null
  error.value = ''
  file.value = undefined
  prepareSource()
  document.title = `${title.value} · 贝壳新媒体平台`
  if (updateHash && location.hash.slice(1) !== p) location.hash = p
  window.scrollTo({ top: 0, behavior: 'instant' })
  void load()
}
async function reloadDirectory() {
  await loadBase()
  void load(true)
}
async function retryImport(row: any) {
  await action(async () => {
    await api(`/imports/${row.id}/retry`, 'POST')
    await load()
  })
}
function pick(event: Event) {
  validateFile((event.target as HTMLInputElement).files?.[0])
}
async function upload() {
  await action(async () => {
    if (!file.value) throw new Error('请选择工作簿')
    const uploadFile = file.value,
      uploadKind = page.value === 'history' ? 'HISTORY' : 'SUPPLIER',
      uploadOwner = me.value.id
    if (uploadKind !== 'HISTORY') {
      if (global.value) {
        const org = supplierOrgs.value.find((item) => item.id === sourceOrg.value)
        if (!org) throw new Error('请选择来源机构')
        try {
          await ElMessageBox.confirm(`本次提报将归入「${org.name}」。`, '确认来源机构', {
            confirmButtonText: '确认并导入',
            cancelButtonText: '取消',
            closeOnClickModal: false
          })
        } catch (reason) {
          if (reason === 'cancel' || reason === 'close') return
          throw reason
        }
      } else {
        sourceOrg.value = me.value.org_id
      }
    }
    if (!sourceOrg.value) throw new Error('请选择来源机构')
    const f = new FormData()
    f.append('file', uploadFile)
    f.append('kind', uploadKind)
    f.append('org_id', String(sourceOrg.value))
    const result = await api('/imports', 'POST', f, undefined, 600_000)
    if (me.value?.id !== uploadOwner) return
    currentImport.value = { ...result, filename: uploadFile.name, state: result.state || 'QUEUED' }
    importProgressError.value = ''
    clearFile()
    workspaceImport.value = false
    ElMessage.success('文件已接收，正在后台处理')
    await checkCurrentImport(true)
    await load()
  })
}
function onSingleSubmitted(result: { id: number }) {
  currentImport.value = { id: result.id, filename: '单条提报.xlsx', state: 'QUEUED' }
  importProgressError.value = ''
  ElMessage.success('文件已接收，正在后台处理')
  void checkCurrentImport(true)
  void load()
}
async function showRows(batch: any, direction: 'first' | 'next' | 'previous' = 'first') {
  const targetCursor =
    direction === 'first'
      ? 0
      : direction === 'next'
        ? rowAfter.value
        : (rowTrail.value[rowTrail.value.length - 1] ?? 0)
  await action(async () => {
    const data = await api(`/imports/${batch.id}/rows?after=${targetCursor}`)
    if (direction === 'first') rowTrail.value = []
    if (direction === 'next') rowTrail.value.push(rowCursor.value)
    if (direction === 'previous') rowTrail.value.pop()
    selectedBatch.value = batch
    rowCursor.value = targetCursor
    rows.value = data
    rowAfter.value = data.length ? data[data.length - 1].id : targetCursor
    dialog.value = 'rows'
  })
}
async function downloadExportBatch(row: {
  id: number
  created_at: string
  batch_no?: number
  org_name?: string
}) {
  if (downloadingExportId.value) return
  downloadingExportId.value = row.id
  try {
    await download(
      `/exports/${row.id}/file`,
      exportBatchFilename({
        ...row,
        org_name: aliasOrgName(row.org_name, orgs.value, global.value)
      })
    )
  } catch (e) {
    ElMessage.error((e as Error).message)
  } finally {
    downloadingExportId.value = 0
  }
}
async function failures(batch?: number) {
  await action(async () => {
    await download(
      '/rejections.xlsx' + (batch ? '?batch_id=' + batch : ''),
      '导入及交付失败明细.xlsx'
    )
  })
}
watch(
  () => me.value?.id,
  () => {
    directoryLoaded = false
    accountViewFilter.value = 'all'
  }
)
// 模板里的多语句点击处理统一收敛为函数，避免内联多语句（Prettier 会破坏其语法）。
function openHistory(tab: string) {
  historyTab.value = tab
  go('history')
}
const supplierOrgs = computed(() => orgs.value.filter((o) => o.kind === 'SUPPLIER' && o.active))
// 只有存在排队/处理中的导入任务时才轮询，空闲时不留定时器。
let timer: ReturnType<typeof setInterval> | undefined
let lastImportListRefresh = 0
const importRunning = (state?: string) => ['QUEUED', 'RUNNING'].includes(state || '')
const needsPolling = computed(
  () =>
    !!me.value &&
    (importRunning(currentImport.value?.state) ||
      (['imports', 'supplier', 'history'].includes(page.value) && runningImports.value > 0))
)
watch(
  needsPolling,
  (on) => {
    clearInterval(timer)
    timer = on ? setInterval(pollImports, 5000) : undefined
  },
  { immediate: true }
)
function pollImports() {
  if (document.hidden || !me.value || busy.value || loading.value) return
  void checkCurrentImport()
  if (
    ['imports', 'supplier', 'history'].includes(page.value) &&
    runningImports.value &&
    Date.now() - lastImportListRefresh >= 10000
  ) {
    lastImportListRefresh = Date.now()
    void refreshImportList()
  }
}
let syncingSession = false
async function syncSession() {
  if (document.hidden || !me.value || syncingSession || busy.value) return
  syncingSession = true
  try {
    const profile = await api('/me')
    if (!me.value) return
    me.value = profile
    setCSRF(profile.csrf)
    if (profile.must_change_password) requirePasswordChange()
  } catch {
    // 401 已由请求层派发 unauthorized，这里保留当前页面直到会话确实失效。
  } finally {
    syncingSession = false
  }
}
function resumePolling() {
  if (document.hidden) return
  void syncSession()
  pollImports()
}
async function refreshImportList() {
  const target = page.value
  const wasRunning = imports.value.some((i) => ['QUEUED', 'RUNNING'].includes(i.state))
  if (!wasRunning) return
  try {
    const updated = await api('/imports')
    if (target !== page.value || !me.value) return
    const stillRunning = updated.some((i: any) => ['QUEUED', 'RUNNING'].includes(i.state))
    imports.value = updated
    if (wasRunning && !stillRunning && target === 'history') await load()
  } catch {}
}
function applyProfile(profile: { nickname: string; real_name: string; alipay: string }) {
  if (!me.value) return
  me.value.nickname = profile.nickname
  me.value.real_name = profile.real_name
  me.value.alipay = profile.alipay
}
function expired() {
  requestNumber++
  loading.value = false
  currentImport.value = null
  dialog.value = ''
  workspaceImport.value = false
  me.value = null
  login.value = { username: '', password: '' }
  setCSRF('')
}
onMounted(() => {
  void restore()
  window.addEventListener('unauthorized', expired)
  window.addEventListener('hashchange', hashChanged)
  window.addEventListener('click', closeLineMenu)
  document.addEventListener('visibilitychange', resumePolling)
})
onUnmounted(() => {
  clearInterval(timer)
  window.removeEventListener('unauthorized', expired)
  window.removeEventListener('hashchange', hashChanged)
  window.removeEventListener('click', closeLineMenu)
  document.removeEventListener('visibilitychange', resumePolling)
})
watch(compact, (v) => localStorage.setItem('beike-density', v ? 'compact' : 'comfortable'))
</script>
<template>
  <div v-if="booting" class="boot">正在连接协作平台…</div>
  <LoginView v-else-if="!me" v-model="login" :busy="busy" :error="error" @submit="signIn" />
  <div v-else-if="mustChange" class="boot">
    请先修改初始密码
    <PasswordDialog v-model="passwordOpen" force @changed="onPasswordChanged" />
  </div>
  <div
    v-else
    :class="['workspace', { 'density-compact': compact, 'quark-line-scope': isQuarkPage }]"
  >
    <header v-if="page === 'profile'" class="profile-welcome-header">
      <button
        type="button"
        class="profile-brand"
        @click="go(line === 'quark' ? 'quark' : 'accounts')"
      >
        <img class="header-logo" src="/app_logo.png?v=20261007" alt="贝壳 Logo" />贝壳新媒体平台
      </button>
      <nav aria-label="资料页导航">
        <div class="line-switcher-dropdown" @click.stop>
          <button type="button" class="line-switcher-btn" @click="lineMenuOpen = !lineMenuOpen">
            <span class="switcher-label">切换业务：</span>
            <strong>{{ line === 'quark' ? '夸克授权' : '账号提报' }}</strong>
            <span class="switcher-caret">▾</span>
          </button>
          <div v-if="lineMenuOpen" class="line-switcher-menu">
            <button
              type="button"
              :class="{ active: line === 'submit' }"
              @click="switchLine('submit')"
            >
              <span>账号提报</span>
              <small v-if="line === 'submit'">当前</small>
            </button>
            <button
              type="button"
              :class="{ active: line === 'quark' }"
              @click="switchLine('quark')"
            >
              <span>夸克授权</span>
              <small v-if="line === 'quark'">当前</small>
            </button>
          </div>
        </div>
        <button type="button" @click="go(line === 'quark' ? 'quark' : 'accounts')">返回首页</button>
        <button type="button" class="profile-logout" @click="signOut">退出登录</button>
      </nav>
    </header>
    <header
      v-else-if="
        ![
          'reviews',
          'review-logs',
          'imports',
          'users',
          'organizations',
          'history',
          'settings',
          'dashboard'
        ].includes(page)
      "
      class="simple-header"
      :class="{ 'section-header': page !== 'accounts' && page !== 'quark' }"
    >
      <button class="simple-brand" @click="go(line === 'quark' ? 'quark' : 'accounts')">
        <img class="header-logo" src="/app_logo.png?v=20261007" alt="贝壳 Logo" />贝壳新媒体平台
      </button>
      <p class="login-summary">
        <span class="login-summary-label">已登录：</span>
        <span class="login-summary-name">{{ me.nickname || me.username }}</span>
        <span
          v-if="me.nickname && me.username && me.nickname !== me.username"
          class="login-summary-account"
          >（{{ me.username }}）</span
        >
        <span class="user-role">{{ roleNames[me.role] }}</span>
      </p>
      <nav aria-label="主导航">
        <div class="line-switcher-dropdown" @click.stop>
          <button
            type="button"
            class="nav-text line-switcher-btn"
            @click="lineMenuOpen = !lineMenuOpen"
          >
            <span class="switcher-label">切换业务：</span>
            <strong>{{ line === 'quark' ? '夸克授权' : '账号提报' }}</strong>
            <span class="switcher-caret">▾</span>
          </button>
          <div v-if="lineMenuOpen" class="line-switcher-menu">
            <button
              type="button"
              :class="{ active: line === 'submit' }"
              @click="switchLine('submit')"
            >
              <span>账号提报</span>
              <small v-if="line === 'submit'">当前</small>
            </button>
            <button
              type="button"
              :class="{ active: line === 'quark' }"
              @click="switchLine('quark')"
            >
              <span>夸克授权</span>
              <small v-if="line === 'quark'">当前</small>
            </button>
          </div>
        </div>
        <button
          v-for="n in primaryNav"
          :key="n.id"
          :data-section="n.id"
          :class="{
            active: (n.kind === 'page' || n.kind === 'batch-page') && page === n.id,
            'nav-solid': n.kind === 'batch' || n.kind === 'batch-page',
            'nav-text': n.kind !== 'batch' && n.kind !== 'batch-page'
          }"
          :aria-current="
            (n.kind === 'page' || n.kind === 'batch-page') && page === n.id ? 'page' : undefined
          "
          @click="
            n.kind === 'batch'
              ? openWorkspace()
              : n.kind === 'single'
                ? (singleSubmit = true)
                : go(n.id)
          "
        >
          {{ n.label }}
        </button>
        <button
          v-if="page !== 'accounts' && page !== 'quark'"
          type="button"
          class="simple-logout"
          @click="signOut"
        >
          退出登录
        </button>
      </nav>
    </header>
    <nav
      v-if="
        ![
          'reviews',
          'review-logs',
          'imports',
          'accounts',
          'profile',
          'organizations',
          'users',
          'dashboard',
          'quark',
          'quark-single',
          'quark-batch',
          'quark-customer',
          'quark-dashboard',
          'quark-batches'
        ].includes(page)
      "
      class="feature-topbar"
      aria-label="功能导航"
    >
      <strong v-if="!['history', 'settings', 'dashboard'].includes(page)">{{ title }}</strong
      ><el-button @click="go('profile')">返回我的资料</el-button>
    </nav>
    <nav
      v-if="['organizations', 'users'].includes(page)"
      class="management-switcher management-topbar"
      aria-label="管理系统"
    >
      <strong>管理系统</strong>
      <div>
        <button
          v-if="me.role === 'SUPER_ADMIN'"
          :class="{ active: page === 'organizations' }"
          :aria-current="page === 'organizations' ? 'page' : undefined"
          @click="go('organizations')"
        >
          <el-icon><OfficeBuilding /></el-icon>机构管理</button
        ><button
          v-if="manage"
          :class="{ active: page === 'users' }"
          :aria-current="page === 'users' ? 'page' : undefined"
          @click="go('users')"
        >
          <el-icon><UserIcon /></el-icon>用户管理
        </button>
      </div>
      <el-button @click="go('profile')">返回我的资料</el-button>
    </nav>
    <nav
      v-if="page === 'review-logs' || page === 'imports'"
      class="management-switcher management-topbar"
      :aria-label="page === 'imports' ? '导入/导出' : '审核日志'"
    >
      <strong>{{ page === 'imports' ? '导入/导出' : '审核日志' }}</strong>
      <el-button @click="go('profile')">返回我的资料</el-button>
    </nav>
    <div class="main">
      <main
        class="content"
        :class="{
          'dashboard-content': page === 'dashboard',
          'management-content': ['organizations', 'users'].includes(page),
          'settings-content': page === 'settings',
          'history-hub-content': ['history', 'settings'].includes(page),
          'review-content': page === 'reviews'
        }"
        :aria-busy="loading"
      >
        <div
          v-if="
            ![
              'reviews',
              'review-logs',
              'profile',
              'accounts',
              'history',
              'settings',
              'organizations',
              'imports',
              'quark',
              'quark-dashboard',
              'quark-batches'
            ].includes(page)
          "
          class="page-heading"
          :class="{ 'dashboard-page-heading': page === 'dashboard' }"
        >
          <div>
            <div class="eyebrow">{{ global ? 'BEIKE OPERATIONS' : 'SUPPLIER WORKSPACE' }}</div>
            <div v-if="page === 'dashboard'" class="dashboard-title-row">
              <h1>{{ title }}</h1>
              <span class="dashboard-user-meta"
                >当前用户：{{ me.username }} | 角色：{{ roleNames[me.role] }}</span
              >
            </div>
            <h1 v-else>{{ title }}</h1>
            <p v-if="page !== 'dashboard' && descriptions[page]">{{ descriptions[page] }}</p>
          </div>
          <div class="heading-actions">
            <el-button
              v-if="page === 'dashboard'"
              class="dashboard-profile-back"
              @click="go('accounts')"
              >返回首页</el-button
            ><el-button
              v-if="dataPages.includes(page) || adminPages.includes(page)"
              @click="go(activeSection)"
              >返回{{ activeSection === 'accounts' ? '工作台' : '我的资料' }}</el-button
            ><small v-if="lastUpdated">更新于 {{ lastUpdated }}</small
            ><el-button
              v-if="page !== 'dashboard' && !quarkForm"
              :icon="Refresh"
              :loading="loading"
              @click="refreshPage"
              >刷新</el-button
            >
          </div>
        </div>

        <section
          v-if="currentImport && ['accounts', 'supplier', 'history'].includes(page)"
          :class="[
            'inline-import-result',
            {
              'has-failures':
                Number(currentImport.duplicates) > 0 || Number(currentImport.rejected) > 0,
              'is-failed': currentImport.state === 'FAILED'
            }
          ]"
          role="status"
          aria-live="polite"
        >
          <div>
            <strong>{{
              currentImport.state === 'COMPLETED'
                ? '导入完成'
                : currentImport.state === 'FAILED'
                  ? '导入失败'
                  : '正在处理导入'
            }}</strong
            ><span>{{ currentImport.filename }}</span>
            <p v-if="currentImport.state === 'COMPLETED'">
              共 {{ count(currentImport.total) }} 条 · 有效 {{ count(currentImport.accepted) }} 条 ·
              <b :class="{ 'import-failure-count': Number(currentImport.duplicates) > 0 }"
                >重复 {{ count(currentImport.duplicates) }} 条</b
              >
              ·
              <b :class="{ 'import-failure-count': Number(currentImport.rejected) > 0 }"
                >异常 {{ count(currentImport.rejected) }} 条</b
              >
            </p>
            <p
              v-if="
                currentImport.state === 'COMPLETED' &&
                (currentImport.kind === 'SUPPLIER' || page === 'supplier') &&
                Number(currentImport.keys_added) > 0
              "
              class="import-dedup-hint muted"
            >
              已通过账号已登记查重键，待审核期间占用；终审驳回将自动释放。
            </p>
            <p v-else>
              {{ currentImport.error || '后台正在校验数据，完成后自动更新结果，你可以继续操作。' }}
            </p>
            <p v-if="importProgressError" class="import-progress-error">
              {{ importProgressError }}，正在尝试重新获取进度。
            </p>
          </div>
          <el-button
            v-if="
              currentImport.state === 'FAILED' ||
              (currentImport.state === 'COMPLETED' &&
                (currentImport.duplicates || currentImport.rejected))
            "
            type="warning"
            :icon="Download"
            :disabled="busy"
            @click="failures(currentImport.id)"
            >下载失败明细</el-button
          >
          <el-button
            v-if="['COMPLETED', 'FAILED'].includes(currentImport.state)"
            text
            @click="currentImport = null"
            >收起</el-button
          >
        </section>
        <QuarkUploadReceipt
          v-if="isQuarkPage"
          v-model="quarkReceipt"
          :global="global"
          @navigate="go"
          @completed="refreshPage"
        />
        <el-alert
          v-if="error && !dialog && !workspaceImport"
          :title="error"
          type="error"
          :closable="false"
          class="error-alert"
        />
        <ProfileView
          v-if="page === 'profile'"
          :me="me"
          :features="profileFeatures"
          @navigate="go"
          @updated="applyProfile"
          @relogin="expired"
        />
        <DashboardView
          v-if="page === 'dashboard'"
          :key="`${me.id}-${dashboardKey}`"
          ref="activeView"
          :global="global"
          :organizations="orgs"
          :preset="dashboardPreset"
          @navigate="navigateFromView"
          @loaded="markUpdated"
        />
        <section v-if="page === 'history' || page === 'settings'" class="history-hub-heading">
          <h1>历史数据管理</h1>
          <nav aria-label="历史数据管理">
            <button
              :class="{ active: page === 'history' && historyTab === 'records' }"
              @click="openHistory('records')"
            >
              查重库</button
            ><button
              :class="{ active: page === 'history' && historyTab === 'upload' }"
              @click="openHistory('upload')"
            >
              历史导入</button
            ><button
              v-if="global"
              :class="{ active: page === 'history' && historyTab === 'distribution' }"
              @click="openHistory('distribution')"
            >
              账号评级数据校准</button
            ><button
              v-if="me.role === 'SUPER_ADMIN'"
              :class="{ active: page === 'settings' }"
              @click="go('settings')"
            >
              准入设置
            </button>
          </nav>
        </section>
        <DistributionPanel
          v-if="page === 'history' && historyTab === 'distribution'"
          :user="me"
          :organizations="orgs"
          @navigate="go"
          @synced="onDistributionSynced"
        />
        <HistoryRecordsView
          v-if="page === 'history' && historyTab === 'records'"
          :key="me.id"
          ref="activeView"
          v-model:status="historyStatus"
          @loaded="markUpdated"
        />
        <ImportUploadView
          v-if="page === 'supplier' || (page === 'history' && historyTab === 'upload')"
          v-model:source-org="sourceOrg"
          :kind="page === 'history' ? 'HISTORY' : 'SUPPLIER'"
          :global="global"
          :orgs="orgs"
          :imports="imports"
          :file="file"
          :picker-version="pickerVersion"
          :busy="busy"
          @pick="pick"
          @drop="dropFile"
          @clear="clearFile"
          @upload="upload"
          @navigate="go"
        />
        <ImportsView
          v-if="page === 'imports'"
          v-model:compact="compact"
          :imports="imports"
          :loading="loading"
          :busy="busy"
          :can-import="!!me.can_import"
          :global="global"
          :distribution-batches="distributionBatches"
          :export-batches="exportBatches"
          :downloading-export-id="downloadingExportId"
          :organizations="orgs"
          @retry="retryImport"
          @rows="showRows"
          @failures="failures"
          @download-export="downloadExportBatch"
        />
        <ReviewPanel
          v-if="page === 'reviews'"
          :user="me"
          :organizations="orgs"
          :groups="groupList"
          @navigate="go"
        />
        <ReviewLogsView v-if="page === 'review-logs'" :user="me" :organizations="orgs" />
        <AccountsView
          v-if="page === 'accounts'"
          :key="me.id"
          ref="activeView"
          v-model:filter="accountViewFilter"
          :global="global"
          :me="me"
          :orgs="orgs"
          @loaded="markUpdated"
        />
        <ExportsView
          v-if="page === 'exports'"
          :key="me.id"
          ref="activeView"
          :organizations="orgs"
          @loaded="markUpdated"
        />

        <AdminView
          v-if="adminManagePages.includes(page)"
          :key="me.id"
          ref="activeView"
          :page="page as any"
          :me="me"
          :orgs="orgs"
          :group-list="groupList"
          @changed="reloadDirectory"
          @navigate="go"
          @relogin="expired"
          @loaded="markUpdated"
        />
        <SettingsView
          v-if="page === 'settings'"
          :key="me.id"
          ref="activeView"
          @loaded="markUpdated"
        />
        <LogsView v-if="page === 'logs'" :key="me.id" ref="activeView" @loaded="markUpdated" />
        <QuarkAuthView
          v-if="page === 'quark' || quarkForm"
          :key="page + me.id"
          :form="quarkForm"
          ref="activeView"
          :user="me"
          :organizations="orgs"
          :global="global"
          @receipt="onQuarkReceipt"
          @navigate="navigateFromView"
          :preset-org-id="quarkPreset?.orgId"
          :preset-filters="quarkPreset?.filters"
          :preset-token="quarkPreset?.token || 0"
          @loaded="markUpdated"
        />
        <QuarkDashboardView
          v-model:org-id="quarkDashboardOrg"
          v-if="page === 'quark-dashboard'"
          :key="me.id"
          ref="activeView"
          :global="global"
          :organizations="orgs"
          @navigate="navigateFromView"
          @loaded="markUpdated"
        />
        <QuarkBatchesView
          :global="global"
          :confirmation-id="quarkConfirmationId"
          v-if="page === 'quark-batches'"
          :key="me.id"
          ref="activeView"
          @retried="resumeQuarkReceipt"
          @loaded="markUpdated"
        />
      </main>
    </div>
  </div>

  <BatchUploadDialog
    v-if="me"
    v-model="workspaceImport"
    v-model:source-org="sourceOrg"
    v-model:dragging="dragging"
    :error="error"
    :busy="busy"
    :file="file"
    :picker-version="pickerVersion"
    :global="global"
    :orgs="orgs"
    :supplier-orgs="supplierOrgs"
    :can-import="!!me.can_import"
    @pick="pick"
    @drop="dropFile"
    @clear="clearFile"
    @upload="upload"
  />
  <SingleSubmitDialog
    v-if="me"
    v-model="singleSubmit"
    :global="global"
    :orgs="supplierOrgs"
    :org-id="me.org_id"
    @submitted="onSingleSubmitted"
  />
  <el-dialog
    :model-value="dialog === 'rows'"
    title="导入原始行明细"
    width="min(1150px,94vw)"
    :close-on-click-modal="false"
    :close-on-press-escape="!busy"
    :show-close="!busy"
    destroy-on-close
    @close="dialog = ''"
  >
    <el-alert
      v-if="error"
      :title="error"
      type="error"
      :closable="false"
      show-icon
      class="error-alert"
    />
    <template v-if="dialog === 'rows'"
      ><div class="batch-detail-header">
        <b>{{ selectedBatch?.filename }}</b
        ><span
          >{{ aliasOrgName(selectedBatch?.org_name, orgs, global) }} · 共
          {{ count(selectedBatch?.total) }} 行</span
        >
      </div>
      <el-table :data="rows" max-height="500"
        ><el-table-column prop="row_no" label="原始行" width="80" /><el-table-column
          label="系统提报时间"
          min-width="180"
          ><template #default="{ row }">{{ date(row.submitted_at) }}</template></el-table-column
        ><el-table-column prop="nickname" label="账号昵称" min-width="140" /><el-table-column
          prop="account_id"
          label="账号 ID"
          min-width="140" /><el-table-column label="导入结果" width="100"
          ><template #default="{ row }">{{ labels[row.outcome] }}</template></el-table-column
        ><el-table-column prop="reason" label="原因" min-width="300"
      /></el-table>
      <div class="pager">
        <el-button @click="failures(selectedBatch.id)">下载异常明细</el-button
        ><span class="page-position">第 {{ rowTrail.length + 1 }} 页</span
        ><el-button
          :disabled="!rowTrail.length || busy"
          @click="showRows(selectedBatch, 'previous')"
          >上一页</el-button
        ><el-button
          :disabled="
            rows.length < 100 || busy || (rowTrail.length + 1) * 100 >= selectedBatch.total
          "
          @click="showRows(selectedBatch, 'next')"
          >下一页</el-button
        >
      </div></template
    >
    <template #footer><el-button :disabled="busy" @click="dialog = ''">关闭</el-button></template>
  </el-dialog>
</template>
