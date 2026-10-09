<script setup lang="ts">
import { defineAsyncComponent, computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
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
  Search,
  Refresh,
  Lock,
  Plus,
  Close,
  Check,
  Files
} from '@element-plus/icons-vue'
import { api, createIdempotencyKey, download, setCSRF } from './api'
const DashboardDetails = defineAsyncComponent(() => import('./DashboardDetails.vue'))
const dashboardDetail = ref('')
const reviewLogsOpen = ref(false)
const ReviewPanel = defineAsyncComponent(() => import('./ReviewPanel.vue'))
const DistributionPanel = defineAsyncComponent(() => import('./DistributionPanel.vue'))
const CustomerRatingDialog = defineAsyncComponent(
  () => import('./components/CustomerRatingDialog.vue')
)
const ratingOpen = ref(false)
const ratingAccount = ref<any>(null)
function openRating(account: any) {
  ratingAccount.value = account
  ratingOpen.value = true
}
const me = ref<any>(null),
  booting = ref(true),
  busy = ref(false),
  error = ref(''),
  page = ref('dashboard'),
  search = ref(''),
  dialog = ref(''),
  form = ref<any>({})
const userOrgFilter = ref(0),
  userGroupFilter = ref(0),
  expandedOrganizations = ref<number[]>([])
function toggleOrganization(id: number) {
  expandedOrganizations.value = expandedOrganizations.value.includes(id)
    ? expandedOrganizations.value.filter((x) => x !== id)
    : [...expandedOrganizations.value, id]
}
function newChildOrganization(id: number) {
  edit('group')
  form.value.org_id = id
  expandedOrganizations.value = [...new Set([...expandedOrganizations.value, id])]
}
const historyTab = ref('records')
const historyData = ref<any>({ items: [], total: 0, next: 0 }),
  historyPlatform = ref('ALL'),
  historyStatus = ref('ALL'),
  historyQuery = ref(''),
  historyAfter = ref(0),
  historyTrail = ref<number[]>([])
function historySearch() {
  historyAfter.value = 0
  historyTrail.value = []
  void loadHistory()
}
function historyNext() {
  if (loading.value || !historyData.value.next) return
  historyTrail.value.push(historyAfter.value)
  historyAfter.value = historyData.value.next
  void loadHistory()
}
function historyPrevious() {
  if (loading.value || !historyTrail.value.length) return
  historyAfter.value = historyTrail.value.pop() || 0
  void loadHistory()
}
const dashboardStart = ref(''),
  dashboardEnd = ref(''),
  dashboardAppliedStart = ref(''),
  dashboardAppliedEnd = ref(''),
  dashboardTimeBasis = ref<'storage' | 'distribute'>('distribute')
function applyDashboard() {
  if (dashboardStart.value && dashboardEnd.value && dashboardStart.value > dashboardEnd.value) {
    ElMessage.error('结束日期不能早于开始日期')
    return
  }
  dashboardAppliedStart.value = dashboardStart.value
  dashboardAppliedEnd.value = dashboardEnd.value
  void load()
}
function dashboardQuick(days: number) {
  const today = new Date(Date.now() + 8 * 3600000)
  dashboardEnd.value = today.toISOString().slice(0, 10)
  today.setUTCDate(today.getUTCDate() - days + 1)
  dashboardStart.value = today.toISOString().slice(0, 10)
  applyDashboard()
}
const dashboardStates = computed(() => [
  { key: 'pending', label: '待终审', color: '#d5a345', value: Number(summary.value.pending || 0) },
  { key: 'ready', label: '待导出', color: '#4b83ee', value: Number(summary.value.ready || 0) },
  {
    key: 'exported',
    label: '已导出',
    color: '#43af87',
    value: Number(summary.value.exported || 0)
  },
  { key: 'rejected', label: '未通过', color: '#e87186', value: Number(summary.value.rejected || 0) }
])
const dashboardDistributionStates = computed(() => [
  {
    key: 'pending_distribution',
    label: '待分发',
    color: '#8b9cb3',
    value: Number(summary.value.pending_distribution || 0)
  },
  {
    key: 'distributed',
    label: '已分发',
    color: '#5b8def',
    value: Number(summary.value.distributed || 0)
  },
  {
    key: 'customer_approved',
    label: '客户审核通过',
    color: '#2f9d71',
    value: Number(summary.value.customer_approved || 0)
  },
  {
    key: 'customer_rejected',
    label: '客户审核不通过',
    color: '#d45b6a',
    value: Number(summary.value.customer_rejected || 0)
  }
])
const visibleDistributionStates = computed(() =>
  dashboardDistributionStates.value.filter((m) => global.value || m.key !== 'pending_distribution')
)
const LEVEL_ORDER = ['S', 'A', 'B', 'C', 'D'] as const
const dashboardApprovedLevelStats = computed(() => summary.value.approved_level_stats || {})
const dashboardApprovedLevelTotal = computed(() =>
  LEVEL_ORDER.reduce((n, l) => n + Number(dashboardApprovedLevelStats.value[l] || 0), 0)
)
const dashboardLevelFilter = ref('ALL')
const dashboardCalibrationLegend = computed(() =>
  global.value
    ? [
        {
          key: 'customer_approved',
          label: '客户通过',
          color: '#2f9d71',
          value: Number(summary.value.customer_approved || 0)
        },
        {
          key: 'customer_rejected',
          label: '客户不通过',
          color: '#d45b6a',
          value: Number(summary.value.customer_rejected || 0)
        },
        {
          key: 'pending_distribution',
          label: '待分发',
          color: '#8b9cb3',
          value: Number(summary.value.pending_distribution || 0)
        }
      ]
    : [
        {
          key: 'customer_approved',
          label: '客户通过',
          color: '#2f9d71',
          value: Number(summary.value.customer_approved || 0)
        },
        {
          key: 'customer_rejected',
          label: '客户不通过',
          color: '#d45b6a',
          value: Number(summary.value.customer_rejected || 0)
        }
      ]
)
const dashboardCalibrationRing = computed(() => {
  const states = dashboardCalibrationLegend.value
  const total = states.reduce((n, s) => n + s.value, 0)
  if (!total) return '#edf1f6'
  let at = 0
  return (
    'conic-gradient(' +
    states
      .map((s) => {
        const start = at
        at += (s.value / total) * 100
        return `${s.color} ${start}% ${at}%`
      })
      .join(',') +
    ')'
  )
})
const dashboardCalibrationTotal = computed(() => Number(summary.value.distributed || 0))
function approvedLevelPercent(lvl: string) {
  const total = dashboardApprovedLevelTotal.value
  if (!total) return 0
  return Math.round((Number(dashboardApprovedLevelStats.value[lvl] || 0) / total) * 100)
}
function selectApprovedLevel(level: string) {
  dashboardLevelFilter.value = level
  if (dashboardDetail.value !== 'customer_approved') dashboardDetail.value = 'customer_approved'
}
const orgCalibrationSummary = computed(() => {
  const list = summary.value.organizations || []
  return list.find((o: any) => Number(o.total) > 0) || list[0] || null
})
const distributionStateKeys = new Set([
  'pending_distribution',
  'distributed',
  'customer_approved',
  'customer_rejected'
])
function openDashboardDetail(key: string) {
  dashboardLevelFilter.value = 'ALL'
  dashboardDetail.value = key
  if (distributionStateKeys.has(key) && dashboardTimeBasis.value !== 'distribute') {
    dashboardTimeBasis.value = 'distribute'
    applyDashboard()
  }
}
function onDistributionSynced(payload?: {
  distributeDate?: string
  synced?: number
  batchId?: number
}) {
  const day =
    payload?.distributeDate || new Date(Date.now() + 8 * 3600000).toISOString().slice(0, 10)
  dashboardTimeBasis.value = 'distribute'
  dashboardStart.value = day
  dashboardEnd.value = day
  dashboardAppliedStart.value = day
  dashboardAppliedEnd.value = day
  dashboardDetail.value = 'distributed'
  go('dashboard')
}
function openApprovedAccounts() {
  accountViewFilter.value = 'customer_approved'
  go('accounts')
}
const dashboardRing = computed(() => {
  const total = dashboardStates.value.reduce((n, s) => n + s.value, 0)
  if (!total) return '#edf1f6'
  let at = 0
  return (
    'conic-gradient(' +
    dashboardStates.value
      .map((s) => {
        const start = at
        at += (s.value / total) * 100
        return `${s.color} ${start}% ${at}%`
      })
      .join(',') +
    ')'
  )
})
const dashboardOrganizations = computed(() =>
  [...(summary.value.organizations || [])]
    .sort((a, b) => Number(b.total) - Number(a.total))
    .filter((o) => Number(o.total) > 0)
    .slice(0, 10)
)
async function removeOrganization(row: any, child = false) {
  try {
    await ElMessageBox.confirm(
      '确认删除“' + row.name + '”？删除后无法恢复；存在关联成员或业务记录时不会删除。',
      '删除' + (child ? '二级机构' : '机构'),
      { type: 'warning', confirmButtonText: '确认删除', cancelButtonText: '取消' }
    )
  } catch {
    return
  }
  await action(async () => {
    await api('/' + (child ? 'groups' : 'organizations') + '/' + row.id, 'DELETE')
    await loadBase()
    await load()
    ElMessage.success('已删除')
  })
}
const profileNickname = ref('')
watch(
  () => me.value?.nickname,
  (value) => {
    profileNickname.value = value || ''
  }
)
async function savePersonalProfile() {
  await action(async () => {
    const nickname = profileNickname.value.trim()
    if (!nickname || nickname.length > 50) throw new Error('昵称需为 1–50 个字符')
    await api('/profile', 'PUT', { nickname })
    me.value.nickname = nickname
    ElMessage.success('资料已更新')
  })
}
const login = ref({ username: '', password: '' }),
  orgs = ref<any[]>([]),
  groupList = ref<any[]>([]),
  users = ref<any[]>([]),
  imports = ref<any[]>([]),
  accounts = ref<any[]>([]),
  exports = ref<any[]>([]),
  logs = ref<any[]>([]),
  summary = ref<any>({ organizations: [] }),
  settings = ref({ min_followers_douyin: 0, min_followers_xiaohongshu: 0, min_works: 50 }),
  total = ref(0),
  after = ref(0),
  next = ref(0),
  status = ref(''),
  file = ref<File>(),
  sourceOrg = ref<number>(),
  selectedBatch = ref<any>(null),
  rows = ref<any[]>([]),
  rowAfter = ref(0),
  autoConfirm = ref(true),
  exportKey = ref('')
// 前端角色判断只用于控制界面，真实权限由后端校验。
const global = computed(() => me.value?.role === 'SUPER_ADMIN'),
  manage = computed(() => ['SUPER_ADMIN', 'ORG_ADMIN'].includes(me.value?.role))
const roleNames: Record<string, string> = {
  SUPER_ADMIN: '高级管理员',
  ORG_ADMIN: '机构管理员',
  OPERATOR: '普通用户'
}
const labels: Record<string, string> = {
  QUEUED: '排队中',
  RUNNING: '处理中',
  COMPLETED: '已完成',
  FAILED: '处理失败',
  READY: '待导出',
  REJECTED: '未通过',
  EXPORTED: '已导出',
  ACCEPTED: '已接收',
  DUPLICATE: '重复'
}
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
    { id: 'imports', label: '导入任务', icon: Clock, show: true },
    { id: 'exports', label: '导出中心', icon: Download, show: global.value },
    {
      id: 'organizations',
      label: '机构管理',
      icon: OfficeBuilding,
      show: manage.value
    },
    { id: 'groups', label: '群组管理', icon: Connection, show: manage.value },
    { id: 'users', label: '用户管理', icon: UserIcon, show: manage.value },
    { id: 'settings', label: '准入设置', icon: Setting, show: global.value },
    { id: 'logs', label: '操作日志', icon: Clock, show: manage.value }
  ].filter((n) => n.show)
)
const workspaceImport = ref(false)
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
  if (busy.value) return
  go('accounts')
  if (me.value?.can_import) {
    sourceOrg.value = global.value ? undefined : me.value.org_id
    clearFile()
    workspaceImport.value = true
  }
}
const importStart = ref(''),
  importEnd = ref('')
function dateKey(value: Date) {
  return `${value.getFullYear()}-${String(value.getMonth() + 1).padStart(2, '0')}-${String(value.getDate()).padStart(2, '0')}`
}
function disableImportStart(value: Date) {
  return !!importEnd.value && dateKey(value) > importEnd.value
}
function disableImportEnd(value: Date) {
  return !!importStart.value && dateKey(value) < importStart.value
}
const accountOrg = ref(0),
  pageSize = ref(24),
  accountViewFilter = ref<'all' | 'pending' | 'customer_approved' | 'customer_rejected'>('all'),
  accountCustomerStatus = ref('')
const loading = ref(false),
  lastUpdated = ref(''),
  compact = ref(localStorage.getItem('beike-density') === 'compact')
const accountTrail = ref<number[]>([]),
  rowTrail = ref<number[]>([]),
  rowCursor = ref(0),
  importFilter = ref(''),
  importSearch = ref(''),
  dragging = ref(false),
  pickerVersion = ref(0),
  formErrors = ref<Record<string, string>>({})
const dataPages = ['supplier', 'history', 'imports', 'exports']
const adminPages = ['organizations', 'groups', 'users', 'settings', 'logs']
const primaryNav = computed(() => [
  { id: 'accounts', label: page.value === 'profile' ? '返回首页' : '导入账号' },
  ...(page.value === 'profile'
    ? []
    : [
        ...(global.value ? [{ id: 'reviews', label: '审核' }] : []),
        { id: 'review-logs', label: '审核日志' }
      ]),
  { id: 'profile', label: '我的资料' }
])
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
      ? ['organizations', 'users', 'history', 'dashboard']
      : me.value?.role === 'ORG_ADMIN'
        ? ['users', 'dashboard']
        : global.value
          ? ['history', 'dashboard']
          : ['dashboard']
  const names: Record<string, string> = {
    organizations: '机构管理',
    users: '用户管理',
    history: '数据导入',
    dashboard: '数据看板',
    settings: '准入设置'
  }
  const hints: Record<string, string> = {
    organizations: '维护机构信息与启用状态',
    users: '管理成员账号与使用权限',
    history: '导入历史账号，建立查重基线',
    dashboard: global.value ? '查看全部机构的数据概况' : '查看本机构的数据概况',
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
  imports: '跟踪后台处理进度，查看每个批次的结果与异常明细。',
  exports: '统一查重并生成客户文件，追踪每一次交付。',
  organizations: '管理供应商机构，明确各机构的数据边界。',
  groups: '按团队建立群组，在用户管理中分配成员与管理员。',
  users: '管理登录账号、所属机构与角色，按需开放导入权限。',
  settings: '调整后续提报的准入条件，已入库记录不受影响。',
  logs: '按时间查看数据处理与权限变更记录。'
}
const filteredImports = computed(() =>
  imports.value.filter(
    (i) =>
      (!importFilter.value || i.state === importFilter.value) &&
      (!importSearch.value ||
        `${i.filename} ${i.org_name} ${i.id}`
          .toLowerCase()
          .includes(importSearch.value.toLowerCase()))
  )
)
const runningImports = computed(
  () => imports.value.filter((i) => ['QUEUED', 'RUNNING'].includes(i.state)).length
)
const recentSourceImports = computed(() =>
  imports.value
    .filter(
      (i) =>
        i.kind === (page.value === 'history' ? 'HISTORY' : 'SUPPLIER') &&
        i.org_id === sourceOrg.value
    )
    .slice(0, 3)
)
const selectedOrg = computed(() => orgs.value.find((o) => o.id === sourceOrg.value))
const formGroups = computed(() => groupList.value.filter((g) => g.org_id === form.value.org_id))
const formOrgKind = computed(() => orgs.value.find((o) => o.id === form.value.org_id)?.kind)
let requestNumber = 0,
  directoryLoaded = false
function historyQueryPath() {
  return (
    '/history-accounts?platform=' +
    encodeURIComponent(historyPlatform.value === 'ALL' ? '' : historyPlatform.value) +
    '&status=' +
    (historyStatus.value === 'ALL' ? '' : historyStatus.value) +
    '&q=' +
    encodeURIComponent(historyQuery.value) +
    '&after=' +
    historyAfter.value
  )
}
function initialPage() {
  const target = location.hash.slice(1) === 'data' ? 'accounts' : location.hash.slice(1)
  if (location.hash === '#data') history.replaceState(null, '', '#accounts')
  page.value = navigation.value.some((n) => n.id === target) ? target : 'accounts'
  if (page.value === 'review-logs') {
    page.value = 'accounts'
    reviewLogsOpen.value = true
    history.replaceState(null, '', '#accounts')
  }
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
function accountSearch() {
  after.value = 0
  accountTrail.value = []
  void load()
}
function accountNext() {
  if (!next.value || loading.value) return
  accountTrail.value.push(after.value)
  after.value = next.value
  void load()
}
function accountPrevious() {
  if (loading.value || !accountTrail.value.length) return
  after.value = accountTrail.value.pop()!
  void load()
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
const fileSize = (size: number) =>
  size < 1048576 ? `${(size / 1024).toFixed(1)} KB` : `${(size / 1048576).toFixed(1)} MB`
function auditDetail(detail: Record<string, unknown>) {
  const names: Record<string, string> = {
    batch_id: '导入批次',
    export_id: '导出批次',
    source_org: '来源机构',
    kind: '类型',
    total: '总行数',
    accepted: '有效',
    rejected: '异常',
    duplicates: '重复',
    keys_added: '新增查重键',
    id: '编号',
    name: '名称',
    user_id: '用户编号',
    role: '角色',
    can_import: '允许导入',
    active: '启用',
    min_followers_douyin: '抖音最低粉丝量',
    min_followers_xiaohongshu: '小红书最低粉丝量',
    min_works: '最低作品数',
    MinFollowersDouyin: '抖音最低粉丝量',
    MinFollowersXiaohongshu: '小红书最低粉丝量',
    MinWorks: '最低作品数'
  }
  return Object.entries(detail || {})
    .map(
      ([k, v]) =>
        `${names[k] || k}：${typeof v === 'boolean' ? (v ? '是' : '否') : roleNames[String(v)] || ({ HISTORY: '历史查重', SUPPLIER: '供应商提报' } as Record<string, string>)[String(v)] || String(v)}`
    )
    .join(' · ')
}
const title = computed(() => navigation.value.find((n) => n.id === page.value)?.label || '导入账号')
const availableRoles = computed(() =>
  Object.entries(roleNames).filter(
    ([r]) =>
      (me.value?.role === 'SUPER_ADMIN'
        ? ['SUPER_ADMIN', 'ORG_ADMIN', 'OPERATOR']
        : ['OPERATOR']
      ).includes(r) &&
      (r !== 'SUPER_ADMIN' || formOrgKind.value === 'BEIKE')
  )
)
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
async function restore() {
  try {
    me.value = await api('/me')
    setCSRF(me.value.csrf)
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
  await action(async () => {
    await api('/login', 'POST', login.value)
    me.value = await api('/me')
    setCSRF(me.value.csrf)
    login.value = { username: '', password: '' }
    page.value = 'accounts'
    location.hash = 'accounts'
    await loadBase()
    await load()
  })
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
async function loadHistory(silent = false) {
  const request = ++requestNumber,
    owner = me.value?.id
  if (!silent) {
    loading.value = true
    error.value = ''
  }
  try {
    const data = await api(historyQueryPath())
    if (request !== requestNumber || page.value !== 'history' || owner !== me.value?.id) return
    historyData.value = data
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
async function load(silent = false) {
  const request = ++requestNumber,
    target = page.value,
    owner = me.value?.id
  if (!silent) {
    loading.value = true
    error.value = ''
  }
  try {
    let result: any
    if (target === 'dashboard')
      result = await api(
        '/dashboard?start_date=' +
          dashboardAppliedStart.value +
          '&end_date=' +
          dashboardAppliedEnd.value +
          '&time_basis=' +
          dashboardTimeBasis.value
      )
    if (target === 'organizations') result = await loadDirectory()
    if (target === 'groups') result = await api('/groups')
    if (target === 'users') {
      const [members, directory] = await Promise.all([
        api(
          '/users?q=' +
            encodeURIComponent(search.value) +
            '&org_id=' +
            userOrgFilter.value +
            '&group_id=' +
            userGroupFilter.value
        ),
        loadDirectory()
      ])
      result = { members, ...directory }
    }
    if (['imports', 'supplier'].includes(target)) result = await api('/imports')
    if (target === 'history') {
      const [batches, data] = await Promise.all([
        api('/imports'),
        historyTab.value === 'records'
          ? api(historyQueryPath())
          : Promise.resolve(historyData.value)
      ])
      result = { batches, data }
    }
    if (target === 'accounts') {
      const accountParams = new URLSearchParams({
        q: search.value,
        status: status.value,
        after: String(after.value),
        org_id: String(accountOrg.value),
        limit: String(pageSize.value),
        start_date: importStart.value || '',
        end_date: importEnd.value || ''
      })
      if (accountViewFilter.value === 'pending') accountParams.set('pending_only', 'true')
      else if (accountViewFilter.value === 'customer_approved')
        accountParams.set('review_filter', 'customer_approved')
      else if (accountViewFilter.value === 'customer_rejected')
        accountParams.set('review_filter', 'customer_rejected')
      if (accountCustomerStatus.value)
        accountParams.set('customer_audit_status', accountCustomerStatus.value)
      result = await api('/accounts?' + accountParams)
    }
    if (target === 'exports') result = await api('/exports')
    if (target === 'settings') result = await api('/settings')
    if (target === 'logs') result = await api('/audit')
    if (request !== requestNumber || target !== page.value || owner !== me.value?.id) return
    if (target === 'dashboard') summary.value = result
    if (target === 'organizations') {
      orgs.value = result.organizations
      groupList.value = result.groups
    }
    if (target === 'groups') groupList.value = result
    if (target === 'users') {
      users.value = result.members
      orgs.value = result.organizations
      groupList.value = result.groups
    }
    if (['imports', 'supplier'].includes(target)) imports.value = result
    if (target === 'history') {
      imports.value = result.batches
      historyData.value = result.data
    }
    if (target === 'accounts') {
      accounts.value = result.items
      total.value = result.total
      next.value = result.next
    }
    if (target === 'exports') exports.value = result
    if (target === 'settings') {
      settings.value = result
    }
    if (target === 'logs') logs.value = result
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
  if (p === 'review-logs') {
    reviewLogsOpen.value = true
    if (location.hash === '#review-logs') history.replaceState(null, '', '#' + page.value)
    return
  }
  workspaceImport.value = false
  if (!navigation.value.some((n) => n.id === p)) return
  page.value = p
  search.value = ''
  status.value = ''
  after.value = 0
  accountTrail.value = []
  selectedBatch.value = null
  error.value = ''
  file.value = undefined
  prepareSource()
  document.title = `${title.value} · 贝壳新媒体平台`
  if (updateHash && location.hash.slice(1) !== p) location.hash = p
  window.scrollTo({ top: 0, behavior: 'instant' })
  void load()
}
function edit(kind: string, row?: any) {
  error.value = ''
  formErrors.value = {}
  dialog.value = kind
  form.value = row
    ? { ...row, password: '' }
    : kind === 'user'
      ? {
          org_id: global.value ? supplierOrgs.value[0]?.id || me.value.org_id : me.value.org_id,
          group_id: me.value.role === 'GROUP_ADMIN' ? me.value.group_id : null,
          username: '',
          nickname: '',
          role: 'OPERATOR',
          password: '123456',
          can_import: true,
          active: true
        }
      : kind === 'group'
        ? {
            org_id: global.value ? supplierOrgs.value[0]?.id || me.value.org_id : me.value.org_id,
            name: ''
          }
        : kind === 'password'
          ? { current: '', password: '' }
          : { name: '', active: true }
}
async function save() {
  const f = form.value
  formErrors.value = {}
  if (['user', 'group'].includes(dialog.value) && !f.org_id)
    formErrors.value.org_id = '请选择所属机构'
  if (['organization', 'group'].includes(dialog.value) && !f.name?.trim())
    formErrors.value.name = '请输入名称'
  if (dialog.value === 'user') {
    if (!f.username?.trim()) formErrors.value.username = '请输入登录账号'
    if (!f.nickname?.trim()) formErrors.value.nickname = '请输入昵称'
    if ((!f.id || f.password) && new TextEncoder().encode(f.password || '').length < 6)
      formErrors.value.password = '密码至少需要 6 字节'
    if (new TextEncoder().encode(f.password || '').length > 72)
      formErrors.value.password = '密码不能超过 72 字节'
    if (f.role === 'GROUP_ADMIN' && !f.group_id)
      formErrors.value.group_id = '请为群组管理员指定群组'
  }
  if (dialog.value === 'password') {
    if (!f.current) formErrors.value.current = '请输入原密码'
    if (new TextEncoder().encode(f.password || '').length < 6)
      formErrors.value.password = '新密码至少需要 6 字节'
  }
  if (Object.keys(formErrors.value).length) return
  await action(async () => {
    const f = form.value
    if (dialog.value === 'organization')
      await api('/organizations' + (f.id ? '/' + f.id : ''), f.id ? 'PUT' : 'POST', {
        name: f.name,
        active: f.active
      })
    if (dialog.value === 'group')
      await api('/groups' + (f.id ? '/' + f.id : ''), f.id ? 'PUT' : 'POST', {
        org_id: f.org_id,
        name: f.name
      })
    if (dialog.value === 'user')
      await api('/users' + (f.id ? '/' + f.id : ''), f.id ? 'PUT' : 'POST', {
        org_id: f.org_id,
        group_id: f.group_id || null,
        username: f.username,
        nickname: f.nickname,
        password: f.password,
        role: f.role,
        active: f.active,
        can_import: f.role === 'VIEWER' ? false : f.can_import
      })
    if (dialog.value === 'password') {
      await api('/password', 'PUT', f)
      me.value = null
      login.value = { username: '', password: '' }
      setCSRF('')
    }
    const editedSelf = dialog.value === 'user' && f.id === me.value?.id
    dialog.value = ''
    if (editedSelf) {
      me.value = null
      login.value = { username: '', password: '' }
      setCSRF('')
      ElMessage.success('已保存，请重新登录')
      return
    }
    ElMessage.success('已保存')
    if (me.value) {
      await loadBase()
      await load()
    }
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
        const available = await api('/organizations')
        orgs.value = available
        try {
          const result = await ElMessageBox.prompt(
            '请输入本次提报所属的完整机构名称，数据将归入该机构。',
            '确认来源机构',
            {
              confirmButtonText: '确认并导入',
              cancelButtonText: '取消',
              inputPlaceholder: '填写已开通的机构名称',
              closeOnClickModal: false,
              inputValidator: (value: string) => {
                const name = (value || '').trim()
                if (!name) return '请填写机构名称'
                return (
                  supplierOrgs.value.some((o) => o.name === name) ||
                  '未找到已启用的机构，请核对名称或先在机构管理中创建'
                )
              }
            }
          )
          sourceOrg.value = supplierOrgs.value.find((o) => o.name === result.value.trim())?.id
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
async function failures(batch?: number) {
  await action(async () => {
    await download(
      '/rejections.xlsx' + (batch ? '?batch_id=' + batch : ''),
      '导入及交付失败明细.xlsx'
    )
  })
}
async function createExport() {
  await action(async () => {
    if (!exportKey.value) exportKey.value = createIdempotencyKey()
    const d = await api('/exports', 'POST', { auto_confirm: autoConfirm.value }, exportKey.value)
    exportKey.value = ''
    ElMessage.success(`已导出 ${d.accepted} 条，重复打回 ${d.rejected} 条`)
    await load()
  })
}
const dashboardExportId = ref<number | null>(null)
watch(
  () => me.value?.id,
  () => {
    directoryLoaded = false
    reviewLogsOpen.value = false
    dashboardExportId.value = null
    exportKey.value = ''
    dashboardDetail.value = ''
    accounts.value = []
    summary.value = {}
    total.value = 0
    next.value = 0
    accountOrg.value = 0
    importStart.value = ''
    importEnd.value = ''
  }
)
async function dashboardExport() {
  await action(async () => {
    if (dashboardExportId.value) {
      await download(`/exports/${dashboardExportId.value}/file`, '终审通过账号.xlsx')
      return
    }
    if (!exportKey.value) exportKey.value = createIdempotencyKey()
    const result = await api('/exports', 'POST', { auto_confirm: true }, exportKey.value)
    exportKey.value = ''
    await load()
    if (!result.accepted) {
      ElMessage.info(
        result.rejected
          ? `本次 ${result.rejected} 条账号查重未通过，无可导出数据`
          : '暂无终审通过且未导出的账号'
      )
      return
    }
    dashboardExportId.value = result.id
    ElMessage.success(`已生成 ${result.accepted} 条终审通过账号，可重复下载本次文件`)
    await download(`/exports/${result.id}/file`, '终审通过账号.xlsx')
  })
}
async function confirmExport(id: number) {
  await action(async () => {
    await api(`/exports/${id}/confirm`, 'POST')
    ElMessage.success('已确认登记')
    await load()
  })
}
const date = (v: string) =>
  new Date(v).toLocaleString('zh-CN', { hour12: false, timeZone: 'Asia/Shanghai' })
const count = (v: number) => Number(v || 0).toLocaleString()
function orgTone(name: string) {
  const id = Number(orgs.value.find((o) => o.name === name)?.id)
  const n =
    Number.isFinite(id) && id > 0
      ? id
      : Array.from(name || '').reduce((sum, ch) => sum + ch.charCodeAt(0), 0)
  return 'tone-' + (Math.abs(n) % 6)
}
function validHomepage(url?: string) {
  return /^https?:\/\//.test(url || '')
}
function isBeikeFail(reason: string) {
  return /不通过|失败|拒绝|驳回|不符合|不符|无法|异常|注销|重复|不完整|缺失|不足|未提供|无效/.test(
    reason || ''
  )
}
function beikeFail(a: any) {
  if (a?.review_state === 'REJECTED' || a?.status === 'REJECTED') return true
  if (a?.review_state === 'APPROVED') return false
  return isBeikeFail(a?.reason || '')
}
function showBeike(a: any) {
  return (
    a?.review_state === 'APPROVED' ||
    a?.review_state === 'REJECTED' ||
    a?.status === 'REJECTED' ||
    !!(a?.reason || '').trim()
  )
}
const shortDate = (v: string) => {
  const d = new Date(v)
  return `${String(d.getFullYear()).slice(-2)}/${String(d.getMonth() + 1).padStart(2, '0')}/${String(d.getDate()).padStart(2, '0')}`
}
const isBlankNote = (v?: string) => !v || !v.trim() || ['-', '—', '无', '暂无'].includes(v.trim())
function customerReason(a: any) {
  return a.customer_audit_status === '审核不通过' && !isBlankNote(a.customer_reject_reason)
    ? a.customer_reject_reason.trim()
    : ''
}
function customerNote(a: any) {
  return !isBlankNote(a.customer_note) ? a.customer_note.trim() : ''
}
function hasCustomer(a: any) {
  return !!(
    a.distribute_time ||
    a.customer_level ||
    a.customer_audit_status ||
    customerReason(a) ||
    customerNote(a)
  )
}
const supplierOrgs = computed(() => orgs.value.filter((o) => o.kind === 'SUPPLIER' && o.active))
let timer: ReturnType<typeof setInterval>
let lastImportListRefresh = 0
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
function resumePolling() {
  if (!document.hidden) pollImports()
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
  document.addEventListener('visibilitychange', resumePolling)
  timer = setInterval(pollImports, 5000)
})
onUnmounted(() => {
  clearInterval(timer)
  window.removeEventListener('unauthorized', expired)
  window.removeEventListener('hashchange', hashChanged)
  document.removeEventListener('visibilitychange', resumePolling)
})
watch(
  () => form.value.role,
  (r) => {
    if (r === 'VIEWER') form.value.can_import = false
  }
)
watch(compact, (v) => localStorage.setItem('beike-density', v ? 'compact' : 'comfortable'))
watch(
  () => form.value.org_id,
  () => {
    if (form.value.group_id && !formGroups.value.some((g) => g.id === form.value.group_id))
      form.value.group_id = null
    if (dialog.value === 'user' && !availableRoles.value.some(([r]) => r === form.value.role))
      form.value.role = 'OPERATOR'
  }
)
</script>
<template>
  <div v-if="booting" class="boot">正在连接协作平台…</div>
  <div v-else-if="!me" class="login-scene">
    <!-- 顶部通栏沉浸式品牌栏 -->
    <header class="login-header">
      <div class="login-brand">
        <img src="/app_logo.png?v=20261007" alt="贝壳 Logo" class="brand-logo" />
        <div class="brand-text">
          <span class="brand-title">贝壳新媒体平台</span>
        </div>
      </div>
      <div class="header-tag">
        <span>数据有来源 · 协作有边界</span>
      </div>
    </header>

    <div class="login-container">
      <section class="login-card-section">
        <div class="glass-login-card">
          <div class="card-header">
            <h2>账号登录</h2>
            <p>欢迎使用贝壳新媒体平台</p>
          </div>

          <el-alert
            v-if="error"
            :title="error"
            type="error"
            :closable="false"
            show-icon
            class="login-error-alert"
          />

          <form class="new-login-form" @submit.prevent="signIn">
            <div class="form-group">
              <label for="login-account" class="input-label">账号</label>
              <el-input
                id="login-account"
                v-model="login.username"
                :prefix-icon="UserIcon"
                :disabled="busy"
                name="username"
                autocomplete="username"
                placeholder="请输入账号"
                clearable
              />
            </div>

            <div class="form-group">
              <label for="login-password" class="input-label">密码</label>
              <el-input
                id="login-password"
                v-model="login.password"
                :prefix-icon="Lock"
                :disabled="busy"
                name="password"
                autocomplete="current-password"
                type="password"
                show-password
                placeholder="请输入登录密码"
              />
            </div>

            <el-button
              native-type="submit"
              type="primary"
              :loading="busy"
              :disabled="!login.username.trim() || !login.password"
              class="new-login-button"
            >
              <span>{{ busy ? '正在验证登录…' : '登录工作台' }}</span>
            </el-button>
          </form>
        </div>
      </section>
      <section class="login-hero-view">
        <div class="login-hero-panel">
          <div class="hero-badge">BEIKE COLLABORATION</div>
          <h1 class="hero-title">
            让协作，<br />
            <span>向更远处生长。</span>
          </h1>
          <p class="hero-subtitle">连接每一份创作可能 · 驱动高效、安全的数据协同与交付</p>
          <div class="hero-capsules">
            <div class="capsule-item">
              <span class="capsule-dot"></span>
              <span>高效提报入库</span>
            </div>
            <div class="capsule-item">
              <span class="capsule-dot"></span>
              <span>机构数据隔离</span>
            </div>
            <div class="capsule-item">
              <span class="capsule-dot"></span>
              <span>全链路查重交付</span>
            </div>
          </div>

          <div class="hero-status-pill">
            <span class="status-pulse"></span>
            <span>机构独立管理 · 操作记录可追溯</span>
          </div>
        </div>
      </section>
    </div>
  </div>
  <div v-else :class="['workspace', { 'density-compact': compact }]">
    <header
      v-if="['accounts', 'profile', 'review-logs'].includes(page)"
      class="simple-header"
      :class="{ 'section-header': page !== 'accounts' }"
    >
      <button class="simple-brand" @click="go('accounts')">
        <img class="header-logo" src="/app_logo.png?v=20261007" alt="贝壳 Logo" />贝壳新媒体平台
      </button>
      <div class="simple-user login-summary" :class="{ 'section-user': page !== 'accounts' }">
        <span class="login-summary-label">已登录：</span
        ><span class="login-summary-name"
          >{{ me.nickname || me.username
          }}<span v-if="me.nickname && me.nickname !== me.username" class="login-summary-account"
            >（{{ me.username }}）</span
          ></span
        ><span class="user-role">{{ roleNames[me.role] }}</span>
      </div>
      <nav aria-label="主导航">
        <button
          v-for="n in primaryNav"
          :key="n.id"
          :data-section="n.id"
          :class="{ active: (activeSection === 'dashboard' ? 'profile' : activeSection) === n.id }"
          :aria-current="
            (activeSection === 'dashboard' ? 'profile' : activeSection) === n.id
              ? 'page'
              : undefined
          "
          @click="n.id === 'accounts' && page === 'accounts' ? openWorkspace() : go(n.id)"
        >
          {{ n.label }}</button
        ><button class="simple-logout" @click="signOut">退出登录</button>
      </nav>
    </header>
    <nav
      v-if="
        ![
          'reviews',
          'review-logs',
          'accounts',
          'profile',
          'organizations',
          'users',
          'dashboard'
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
    <div class="main">
      <main
        class="content"
        :class="{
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
              'imports'
            ].includes(page)
          "
          class="page-heading"
        >
          <div>
            <div class="eyebrow">{{ global ? 'BEIKE OPERATIONS' : 'SUPPLIER WORKSPACE' }}</div>
            <h1>{{ title }}</h1>
            <p>{{ descriptions[page] }}</p>
          </div>
          <div class="heading-actions">
            <el-button v-if="page === 'dashboard'" @click="go('profile')">返回我的资料</el-button
            ><el-button
              v-if="dataPages.includes(page) || adminPages.includes(page)"
              @click="go(activeSection)"
              >返回{{ activeSection === 'accounts' ? '工作台' : '我的资料' }}</el-button
            ><small v-if="lastUpdated">更新于 {{ lastUpdated }}</small
            ><el-button
              v-if="page !== 'dashboard'"
              :icon="Refresh"
              :loading="loading"
              @click="load()"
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
        <el-alert
          v-if="error && !dialog && !workspaceImport"
          :title="error"
          type="error"
          :closable="false"
          class="error-alert"
        />
        <section v-if="page === 'profile'" class="profile-center profile-reference">
          <section class="profile-functions">
            <div class="profile-section-heading">
              <h2>
                <el-icon><Setting /></el-icon
                >{{
                  me.role === 'SUPER_ADMIN'
                    ? '高级管理员功能'
                    : me.role === 'ORG_ADMIN'
                      ? '机构管理员功能'
                      : me.role === 'GROUP_ADMIN'
                        ? '群组管理员功能'
                        : '常用功能'
                }}
              </h2>
            </div>
            <div class="profile-feature-grid">
              <button v-for="n in profileFeatures" :key="n.id" @click="go(n.id)">
                <el-icon><component :is="n.icon" /></el-icon><span>{{ n.label }}</span>
              </button>
            </div>
          </section>
          <section class="profile-details-panel profile-edit-panel">
            <div class="profile-section-heading">
              <h2>
                <el-icon><UserIcon /></el-icon>用户资料管理
              </h2>
            </div>
            <el-form label-position="top" @submit.prevent="savePersonalProfile"
              ><el-form-item label="用户名"
                ><el-input :model-value="me.username" readonly /></el-form-item
              ><el-form-item label="用户昵称"
                ><el-input v-model="profileNickname" maxlength="50" placeholder="请输入用户昵称"
              /></el-form-item>
              <div class="profile-account-context">
                <span>所属机构：{{ me.org_name }}</span
                ><span>当前角色：{{ roleNames[me.role] }}</span>
              </div>
              <div class="profile-security-row">
                <div>
                  <strong>登录密码</strong>
                  <p>需要修改时，验证原密码后设置新密码</p>
                </div>
                <el-button @click="edit('password')" :icon="Lock">修改密码</el-button>
              </div>
              <el-button
                class="profile-save-action"
                type="primary"
                native-type="submit"
                :loading="busy"
                >更新资料</el-button
              ></el-form
            >
          </section>
          <el-button class="profile-return-action" @click="go('accounts')">返回首页</el-button>
        </section>
        <template v-if="page === 'dashboard'"
          ><section class="panel dashboard-filter">
            <div class="dashboard-filter-head">
              <h3>全局筛选</h3>
              <span class="filter-tip">每日 00:00 至 23:59（当前状态：可查询）</span>
            </div>
            <div class="dashboard-filter-bar">
              <label class="dashboard-date"
                >开始时间<el-date-picker
                  v-model="dashboardStart"
                  type="date"
                  value-format="YYYY-MM-DD"
                  placeholder="年 / 月 / 日 --:--" /></label
              ><label class="dashboard-date"
                >结束时间<el-date-picker
                  v-model="dashboardEnd"
                  type="date"
                  value-format="YYYY-MM-DD"
                  placeholder="年 / 月 / 日 --:--" /></label
              ><label class="dashboard-time-basis"
                >时间维度<el-select v-model="dashboardTimeBasis" @change="applyDashboard"
                  ><el-option label="制作时间" value="distribute" /><el-option
                    label="入库时间"
                    value="storage" /></el-select
              ></label>
              <div class="dashboard-shortcuts">
                <el-button @click="dashboardQuick(1)">当日</el-button
                ><el-button @click="dashboardQuick(7)">近7天</el-button
                ><el-button @click="dashboardQuick(30)">近30天</el-button>
              </div>
            </div>
            <div class="dashboard-filter-footer">
              <el-button type="primary" :loading="loading" @click="applyDashboard"
                >应用筛选</el-button
              ><el-button
                v-if="global"
                type="success"
                :icon="Download"
                :loading="busy"
                @click="dashboardExport"
                >{{ dashboardExportId ? '重新下载' : '导出结果' }}</el-button
              ><el-button
                @click="
                  dashboardStart = '';
                  dashboardEnd = '';
                  applyDashboard()
                "
                >清空</el-button
              >
              <div class="filter-pills">
                <span
                  >时间：{{
                    dashboardAppliedStart || dashboardAppliedEnd
                      ? (dashboardAppliedStart || '不限') + ' 至 ' + (dashboardAppliedEnd || '不限')
                      : '不限'
                  }}</span
                ><span>维度：{{ dashboardTimeBasis === 'distribute' ? '制作' : '入库' }}</span>
              </div>
            </div>
          </section>
          <p v-if="global" class="dashboard-export-note">
            导出范围：全部终审通过且尚未导出的账号，不受上方日期筛选影响；每批最多 5,000
            条，包含机构信息。
          </p>
          <div class="dashboard-kpis dashboard-core-kpis" :class="{ 'with-history': global }">
            <article
              v-for="m in [
                { key: 'total', label: '供应商入库总数', color: '#31435f' },
                ...dashboardStates
              ]"
              :key="m.key"
              :class="['kpi-metric', 'kpi-metric-' + m.key]"
              role="button"
              tabindex="0"
              :aria-pressed="dashboardDetail === m.key"
              @click="dashboardDetail = m.key"
              @keydown.enter="dashboardDetail = m.key"
              @keydown.space.prevent="dashboardDetail = m.key"
            >
              <span>{{ m.label }}</span
              ><strong :style="{ color: m.color }">{{ count(summary[m.key]) }}</strong>
            </article>
            <article
              class="dashboard-import-failed kpi-metric kpi-metric-import_failed"
              title="重复和异常的导入行没有入库，可在导入任务中下载明细"
              role="button"
              tabindex="0"
              @click="go('imports')"
              @keydown.enter="go('imports')"
            >
              <span>导入失败</span><strong>{{ count(summary.import_failed) }}</strong
              ><small
                >重复 {{ count(summary.import_duplicate) }} · 异常
                {{ count(summary.import_rejected) }}</small
              >
            </article>
            <article
              v-if="global"
              class="dashboard-history-kpi kpi-metric kpi-metric-history"
              title="查看全部有效历史记录，可在查重库继续筛选"
              role="button"
              tabindex="0"
              @click="
                historyStatus = 'ACCEPTED';
                historyTab = 'records';
                go('history')
              "
              @keydown.enter="
                historyStatus = 'ACCEPTED';
                historyTab = 'records';
                go('history')
              "
            >
              <span>有效历史数据</span
              ><strong style="color: #278459">{{
                summary.history ? count(summary.history.accepted) : '—'
              }}</strong>
            </article>
          </div>
          <div class="dashboard-distribution-section">
            <div class="dashboard-distribution-heading">
              <div>
                <h3>{{ global ? '客户分发校准 · 全局' : '客户审核结果 · 本机构' }}</h3>
                <span>{{
                  global
                    ? '贝壳上传评级表后在此查看全局校准结果'
                    : '查看本机构账号的客户审核与评级结果'
                }}</span>
              </div>
              <div class="dashboard-distribution-actions">
                <el-button
                  v-if="!global"
                  type="primary"
                  plain
                  size="small"
                  @click="openApprovedAccounts"
                  >前往工作台查看评级账号</el-button
                ><el-button
                  v-if="global"
                  type="primary"
                  plain
                  size="small"
                  @click="
                    historyTab = 'distribution';
                    go('history')
                  "
                  >上传评级表</el-button
                >
              </div>
            </div>
            <div class="dashboard-kpis dashboard-distribution-kpis">
              <article
                v-for="m in visibleDistributionStates"
                :key="m.key"
                :class="['kpi-metric', 'kpi-metric-' + m.key]"
                role="button"
                tabindex="0"
                :aria-pressed="dashboardDetail === m.key"
                @click="openDashboardDetail(m.key)"
                @keydown.enter="openDashboardDetail(m.key)"
                @keydown.space.prevent="openDashboardDetail(m.key)"
              >
                <span>{{ m.label }}</span
                ><strong :style="{ color: m.color }">{{ count(m.value) }}</strong>
              </article>
            </div>
            <p v-if="!dashboardCalibrationTotal && global" class="dashboard-calibration-hint">
              暂无校准数据。请前往「历史数据管理 → 账号评级数据校准」上传客户评级表。
            </p>
            <div v-if="dashboardDetail === 'customer_approved'" class="dashboard-level-board">
              <div class="dashboard-level-board-head">
                <h4>账号评级分布</h4>
                <span
                  >审核通过 {{ count(summary.customer_approved) }} 个 · 已评级
                  {{ count(dashboardApprovedLevelTotal) }} 个</span
                >
              </div>
              <div v-if="dashboardApprovedLevelTotal" class="dashboard-level-board-grid">
                <button
                  v-for="lvl in LEVEL_ORDER"
                  :key="lvl"
                  type="button"
                  :class="[
                    'level-board-card',
                    'lvl-' + lvl,
                    { active: dashboardLevelFilter === lvl }
                  ]"
                  @click="selectApprovedLevel(lvl)"
                >
                  <span class="level-letter">{{ lvl }} 级</span
                  ><strong>{{ count(dashboardApprovedLevelStats[lvl] || 0) }}</strong
                  ><small>{{ approvedLevelPercent(lvl) }}%</small>
                </button>
              </div>
              <p v-else class="dashboard-level-board-empty">
                暂无评级数据，上传评级表并同步后显示各级别账号数量
              </p>
              <button
                v-if="dashboardLevelFilter !== 'ALL'"
                type="button"
                class="level-board-clear"
                @click="dashboardLevelFilter = 'ALL'"
              >
                查看全部等级
              </button>
            </div>
          </div>
          <div class="dashboard-scope">
            <span>账号状态与机构分布</span
            ><span>{{
              global ? '以下图表统计供应商账号，历史有效数据单独展示' : '以下图表仅统计本机构账号'
            }}</span>
          </div>
          <div class="dashboard-charts">
            <section class="panel">
              <h3>账号状态分布</h3>
              <div class="dashboard-ring-layout">
                <div
                  class="dashboard-ring"
                  :style="{ background: dashboardRing }"
                  role="img"
                  :aria-label="
                    dashboardStates.map((s) => s.label + ' ' + s.value + ' 条').join('，')
                  "
                >
                  <div>
                    <strong>{{ count(summary.total) }}</strong
                    ><span>{{ summary.total ? '入库账号' : '暂无入库数据' }}</span>
                  </div>
                </div>
                <ul class="dashboard-legend">
                  <li v-for="s in dashboardStates" :key="s.key">
                    <i :style="{ background: s.color }"></i><span>{{ s.label }}</span
                    ><b>{{ count(s.value) }}</b>
                  </li>
                </ul>
              </div>
            </section>
            <section class="panel">
              <h3>{{ global ? '校准状态分布' : '本机构校准概况' }}</h3>
              <div class="dashboard-ring-layout">
                <div
                  class="dashboard-ring dashboard-calibration-ring"
                  :style="{ background: dashboardCalibrationRing }"
                  role="img"
                  :aria-label="
                    dashboardCalibrationLegend
                      .map((s) => s.label + ' ' + s.value + ' 条')
                      .join('，')
                  "
                >
                  <div>
                    <strong>{{ count(dashboardCalibrationTotal) }}</strong
                    ><span>{{ dashboardCalibrationTotal ? '已分发账号' : '暂无校准' }}</span>
                  </div>
                </div>
                <ul class="dashboard-legend">
                  <li v-for="s in dashboardCalibrationLegend" :key="s.key">
                    <i :style="{ background: s.color }"></i><span>{{ s.label }}</span
                    ><b>{{ count(s.value) }}</b>
                  </li>
                </ul>
              </div>
            </section>
            <section class="panel">
              <h3>{{ global ? '机构入库排行 · Top 10' : '本机构入库概况' }}</h3>
              <div v-if="dashboardOrganizations.length" class="dashboard-bars">
                <div v-for="o in dashboardOrganizations" :key="o.name">
                  <div>
                    <span>{{ o.name }}</span
                    ><b>{{ count(o.total) }}</b>
                  </div>
                  <el-progress
                    :percentage="(Number(o.total) / Number(dashboardOrganizations[0].total)) * 100"
                    :show-text="false"
                    :stroke-width="8"
                    color="#78a2ed"
                  />
                </div>
              </div>
              <el-empty v-else description="供应商提报后将在此展示排行" :image-size="70" />
            </section>
          </div>
          <section v-if="global" class="panel">
            <div class="panel-heading">
              <h3>机构数据明细</h3>
              <span>全部供应商机构</span>
            </div>
            <el-table :data="summary.organizations" stripe empty-text="暂无机构数据"
              ><el-table-column prop="name" label="机构名称" min-width="180" /><el-table-column
                prop="total"
                label="入库总数"
                align="right"
              /><el-table-column prop="pending" label="待终审" align="right" /><el-table-column
                prop="ready"
                label="待导出"
                align="right"
              /><el-table-column prop="exported" label="已导出" align="right" /><el-table-column
                prop="rejected"
                label="未通过"
                align="right"
              /><el-table-column prop="distributed" label="已分发" align="right" /><el-table-column
                prop="customer_approved"
                label="客户通过"
                align="right"
              /><el-table-column
                prop="customer_rejected"
                label="客户不通过"
                align="right"
              /><el-table-column
                prop="pending_distribution"
                label="待分发"
                align="right"
              /><el-table-column label="导入失败" min-width="100" align="right"
                ><template #default="{ row }"
                  ><b :class="{ 'import-failure-count': Number(row.import_failed) > 0 }">{{
                    count(row.import_failed)
                  }}</b></template
                ></el-table-column
              ></el-table
            >
          </section>
          <section v-else-if="orgCalibrationSummary" class="panel org-calibration-summary">
            <div class="panel-heading">
              <h3>{{ orgCalibrationSummary.name }} · 本机构概况</h3>
              <span>客户审核与入库汇总</span>
            </div>
            <div class="org-summary-grid">
              <article>
                <span>入库总数</span><strong>{{ count(orgCalibrationSummary.total) }}</strong>
              </article>
              <article>
                <span>已分发</span><strong>{{ count(orgCalibrationSummary.distributed) }}</strong>
              </article>
              <article>
                <span>客户通过</span
                ><strong class="text-green">{{
                  count(orgCalibrationSummary.customer_approved)
                }}</strong>
              </article>
              <article>
                <span>客户不通过</span
                ><strong class="text-red">{{
                  count(orgCalibrationSummary.customer_rejected)
                }}</strong>
              </article>
              <article>
                <span>待终审</span><strong>{{ count(orgCalibrationSummary.pending) }}</strong>
              </article>
              <article>
                <span>已导出</span><strong>{{ count(orgCalibrationSummary.exported) }}</strong>
              </article>
            </div>
          </section>
          <DashboardDetails
            :global="global"
            v-if="dashboardDetail"
            :snapshot="summary"
            :state="dashboardDetail"
            :start="dashboardAppliedStart"
            :end="dashboardAppliedEnd"
            :time-basis="dashboardTimeBasis"
            :organizations="orgs"
            :level-filter="dashboardDetail === 'customer_approved' ? dashboardLevelFilter : 'ALL'"
            @rating-saved="load(true)"
            @close="
              dashboardDetail = '';
              dashboardLevelFilter = 'ALL'
            "
        /></template>
        <section v-if="page === 'history' || page === 'settings'" class="history-hub-heading">
          <h1>历史数据管理</h1>
          <nav aria-label="历史数据管理">
            <button
              :class="{ active: page === 'history' && historyTab === 'records' }"
              @click="
                historyTab = 'records';
                go('history')
              "
            >
              查重库</button
            ><button
              :class="{ active: page === 'history' && historyTab === 'upload' }"
              @click="
                historyTab = 'upload';
                go('history')
              "
            >
              历史导入</button
            ><button
              v-if="global"
              :class="{ active: page === 'history' && historyTab === 'distribution' }"
              @click="
                historyTab = 'distribution';
                go('history')
              "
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
        /><template v-if="page === 'history' && historyTab === 'records'"
          ><div class="history-overview" v-loading="loading">
            <button
              v-for="card in [
                { key: 'total', label: '总条数', status: 'ALL' },
                { key: 'accepted', label: '有效数据', status: 'ACCEPTED' },
                { key: 'duplicate', label: '重复数据', status: 'DUPLICATE' },
                { key: 'rejected', label: '异常数据', status: 'REJECTED' }
              ]"
              :key="card.key"
              :class="[card.key, { selected: historyStatus === card.status }]"
              :aria-pressed="historyStatus === card.status"
              @click="
                historyStatus = card.status;
                historySearch()
              "
            >
              <span
                >{{ card.label
                }}<small>{{ historyStatus === card.status ? '当前筛选' : '点击筛选' }}</small></span
              ><strong>{{ count(historyData.summary?.[card.key]) }}</strong>
            </button>
          </div>
          <p class="history-overview-note">概览随平台和关键词更新，点击卡片筛选状态</p>
          <section class="panel">
            <div class="panel-heading">
              <div>
                <h3>历史账号数据</h3>
                <p class="muted">已导入的历史记录，用于后续账号查重</p>
              </div>
              <div>
                <el-button
                  type="warning"
                  :icon="Download"
                  :disabled="busy"
                  @click="
                    action(() => download('/rejections.xlsx?kind=HISTORY', '历史数据失败明细.xlsx'))
                  "
                  >下载失败明细</el-button
                ><el-button
                  type="success"
                  :icon="Download"
                  :disabled="busy"
                  @click="action(() => download('/history-valid.xlsx', '全部有效历史数据.xlsx'))"
                  >下载全部有效数据</el-button
                >
              </div>
            </div>
            <div class="history-filters">
              <div>
                <label>平台</label
                ><el-select v-model="historyPlatform" aria-label="平台" @change="historySearch"
                  ><el-option label="全部平台" value="ALL" /><el-option
                    label="抖音"
                    value="抖音" /><el-option label="小红书" value="小红书"
                /></el-select>
              </div>
              <div>
                <label>状态</label
                ><el-select v-model="historyStatus" aria-label="状态" @change="historySearch"
                  ><el-option label="全部状态" value="ALL" /><el-option
                    label="有效"
                    value="ACCEPTED" /><el-option label="重复" value="DUPLICATE" /><el-option
                    label="异常"
                    value="REJECTED"
                /></el-select>
              </div>
              <div class="history-keyword">
                <label>关键词</label
                ><el-input
                  v-model="historyQuery"
                  aria-label="关键词"
                  placeholder="搜索昵称 / 账号 ID / 主页"
                  clearable
                  @clear="historySearch"
                  @keyup.enter="historySearch"
                />
              </div>
              <div class="history-filter-actions">
                <el-button type="primary" @click="historySearch">查询</el-button
                ><el-button
                  @click="
                    historyPlatform = 'ALL';
                    historyStatus = 'ALL';
                    historyQuery = '';
                    historySearch()
                  "
                  >重置</el-button
                >
              </div>
            </div>
            <p class="history-result-count">筛选结果：{{ count(historyData.total) }} 条</p>
            <el-table
              :data="historyData.items"
              v-loading="loading"
              stripe
              empty-text="暂无符合筛选条件的历史数据"
              ><el-table-column prop="platform" label="平台" width="75" /><el-table-column
                prop="nickname"
                label="账号昵称"
                min-width="115"
                show-overflow-tooltip
              /><el-table-column
                prop="account_id"
                label="账号 ID"
                min-width="150"
                show-overflow-tooltip
              /><el-table-column label="主页" min-width="260" class-name="history-homepage-cell"
                ><template #default="{ row }"
                  ><a
                    v-if="validHomepage(row.homepage)"
                    :href="row.homepage"
                    target="_blank"
                    rel="noopener noreferrer"
                    >{{ row.homepage }}</a
                  ><span v-else>{{ row.homepage || '—' }}</span></template
                ></el-table-column
              ><el-table-column
                prop="filename"
                label="导入批次"
                min-width="140"
                show-overflow-tooltip
              /><el-table-column label="状态" width="80"
                ><template #default="{ row }"
                  ><el-tag
                    :type="
                      row.outcome === 'ACCEPTED'
                        ? 'success'
                        : row.outcome === 'DUPLICATE'
                          ? 'warning'
                          : 'danger'
                    "
                    >{{
                      row.outcome === 'ACCEPTED'
                        ? '有效'
                        : row.outcome === 'DUPLICATE'
                          ? '重复'
                          : '异常'
                    }}</el-tag
                  ></template
                ></el-table-column
              ><el-table-column
                prop="reason"
                label="说明"
                min-width="110"
                show-overflow-tooltip
              /><el-table-column label="导入时间" width="175"
                ><template #default="{ row }">{{
                  date(row.submitted_at)
                }}</template></el-table-column
              ></el-table
            >
            <div class="pager">
              <span>第 {{ historyTrail.length + 1 }} 页 · 每页 50 条</span
              ><el-button :disabled="!historyTrail.length || loading" @click="historyPrevious"
                >上一页</el-button
              ><el-button :disabled="!historyData.next || loading" @click="historyNext"
                >下一页</el-button
              >
            </div>
          </section></template
        >
        <template v-if="page === 'supplier' || (page === 'history' && historyTab === 'upload')"
          ><div class="import-layout">
            <section class="panel import-panel">
              <div v-if="page === 'history'" class="history-import-guide">
                <h3>历史导入</h3>
                <div>
                  <b>导入说明</b>
                  <ul>
                    <li>支持 .xlsx 工作簿，最大 50MB，单批最多 30 万行。</li>
                    <li>表头：平台、账号昵称、主页链接、id；可包含上传时间。</li>
                    <li>历史数据用于账号查重，ID 或主页任一命中即可识别重复。</li>
                    <li>原始行保留，异常原因可在导入记录中查看和下载。</li>
                  </ul>
                </div>
                <section class="history-template-download">
                  <el-button
                    type="success"
                    plain
                    :icon="Download"
                    :loading="busy"
                    @click="
                      action(() => download('/history-template.xlsx', '历史账号导入模板.xlsx'))
                    "
                    >下载导入模板</el-button
                  ><span>空白 Excel 模板 · 请保留原表头填写</span>
                </section>
              </div>
              <div class="import-steps">
                <span class="current"><b>1</b>选择机构和文件</span><span><b>2</b>上传工作簿</span
                ><span><b>3</b>查看处理结果</span>
              </div>
              <div class="panel-heading">
                <h3>{{ page === 'history' ? '导入历史查重数据' : '导入供应商提报数据' }}</h3>
                <el-tag effect="plain">Excel · .xlsx</el-tag>
              </div>
              <el-form label-position="top"
                ><el-form-item label="数据来源机构"
                  ><el-select
                    v-model="sourceOrg"
                    :disabled="!global || busy"
                    filterable
                    placeholder="请选择来源机构"
                    style="width: min(100%, 400px)"
                    ><el-option
                      v-for="o in page === 'history'
                        ? orgs.filter((o) => o.kind === 'BEIKE')
                        : supplierOrgs"
                      :key="o.id"
                      :label="o.name"
                      :value="o.id" /></el-select></el-form-item></el-form
              ><label
                :class="['dropzone', { dragging, 'file-ready': !!file }]"
                @dragover.prevent="dragging = true"
                @dragleave.prevent="dragging = false"
                @drop.prevent="dropFile"
                ><input
                  :key="pickerVersion"
                  type="file"
                  accept=".xlsx"
                  :disabled="busy"
                  aria-label="选择 Excel 工作簿"
                  @change="pick"
                /><span class="upload-symbol"
                  ><el-icon :size="30"><Upload /></el-icon
                ></span>
                <h3>{{ file?.name || '将 Excel 拖到这里，或点击选择' }}</h3>
                <p>
                  最大 50MB · {{ page === 'history' ? '单批最多 30 万行' : '单批最多 10,000 行' }} ·
                  后台异步处理
                </p></label
              >
              <div v-if="file" class="selected-file">
                <el-icon><Document /></el-icon
                ><span
                  ><b>{{ file.name }}</b
                  ><small>{{ fileSize(file.size) }} · 已准备好上传</small></span
                ><el-button link :disabled="busy" @click="clearFile">移除</el-button>
              </div>
              <div v-if="busy" class="upload-feedback" role="status">
                <el-progress :percentage="100" :indeterminate="true" :show-text="false" />
                <p>正在上传工作簿，请稍候；处理结果将直接显示在当前页面。</p>
              </div>
              <div class="import-rules">
                <b>表头要求</b>
                <p>
                  {{
                    page === 'history'
                      ? '平台、账号昵称、主页链接、id；可包含上传时间。'
                      : '提报日期、账号昵称、账号id、主页链接、粉丝量、作品数、类目、提报人。'
                  }}
                </p>
                <p>
                  {{
                    page === 'history'
                      ? 'ID 或主页链接命中即重复。保留原始行，异常不静默修补。'
                      : '按平台粉丝门槛校验，作品数不低于准入设置；昵称、ID、有效主页必须填写。提报时间自动更新为服务器接收时间（北京时间，精确到秒）；重复账号以首次有效提报为准。'
                  }}
                </p>
              </div>
              <el-button
                type="primary"
                size="large"
                :loading="busy"
                :disabled="!file"
                @click="upload"
                >{{ busy ? '正在上传…' : '上传并开始导入' }}</el-button
              >
            </section>
            <aside class="import-aside">
              <section class="panel">
                <div class="panel-heading">
                  <h3>本次导入</h3>
                  <el-icon><Files /></el-icon>
                </div>
                <dl>
                  <dt>所属机构</dt>
                  <dd>{{ selectedOrg?.name || '尚未选择' }}</dd>
                  <dt>导入类型</dt>
                  <dd>{{ page === 'history' ? '历史查重数据' : '供应商账号提报' }}</dd>
                  <dt>处理方式</dt>
                  <dd>后台校验，自动入库</dd>
                </dl>
                <p>完成后可在导入任务中查看有效、重复和异常行数，并下载异常明细。</p>
              </section>
              <section class="panel">
                <div class="panel-heading">
                  <h3>近期导入</h3>
                  <el-button link type="primary" @click="go('imports')">全部</el-button>
                </div>
                <div v-for="batch in recentSourceImports" :key="batch.id" class="recent-import">
                  <b>{{ batch.filename }}</b
                  ><span>{{ labels[batch.state] }} · {{ count(batch.total) }} 行</span>
                </div>
                <p v-if="!recentSourceImports.length">该机构还没有此类导入记录。</p>
              </section>
            </aside>
          </div>
          <section class="info-note">
            <el-icon><Lock /></el-icon> 系统根据当前账号权限确定来源归属，表格内容不能修改所属机构。
          </section></template
        >
        <section v-if="page === 'imports'" class="panel">
          <div class="panel-heading">
            <h3>
              导入批次 <em>{{ imports.length }}</em>
            </h3>
            <span v-if="runningImports" class="processing-indicator"
              >{{ runningImports }} 个任务处理中 · 自动刷新</span
            ><span v-else>最近 100 批</span>
          </div>
          <div class="table-tools">
            <el-input
              v-model="importSearch"
              placeholder="搜索文件名 / 机构 / 批次"
              :prefix-icon="Search"
              clearable
            /><el-select v-model="importFilter" placeholder="全部状态" clearable
              ><el-option label="处理中" value="RUNNING" /><el-option
                label="排队中"
                value="QUEUED" /><el-option label="已完成" value="COMPLETED" /><el-option
                label="失败"
                value="FAILED" /></el-select
            ><el-button
              @click="
                importSearch = '';
                importFilter = ''
              "
              >重置</el-button
            ><el-checkbox v-model="compact" class="density-control">紧凑行距</el-checkbox>
          </div>
          <el-table v-loading="loading" :data="filteredImports" empty-text="暂无导入任务"
            ><el-table-column prop="id" label="批次" width="70" /><el-table-column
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
                    v-if="row.state === 'FAILED' && me.can_import"
                    link
                    type="primary"
                    @click="
                      action(async () => {
                      await api(`/imports/${row.id}/retry`, 'POST');
                      await load();
                      })
                    "
                    >重试</el-button
                  ><el-button
                    link
                    type="primary"
                    :disabled="row.state !== 'COMPLETED' || busy"
                    @click="showRows(row)"
                    >明细</el-button
                  ><el-button
                    link
                    type="primary"
                    :disabled="
                      busy ||
                      (row.state !== 'FAILED' &&
                        (row.state !== 'COMPLETED' || !(row.rejected + row.duplicates)))
                    "
                    @click="failures(row.id)"
                    >失败明细</el-button
                  >
                </div></template
              ></el-table-column
            ></el-table
          >
        </section>
        <ReviewPanel
          v-if="['reviews', 'review-logs'].includes(page)"
          :key="page"
          :mode="page"
          :user="me"
          :organizations="orgs"
          :groups="groupList"
          @navigate="go"
        />
        <template v-if="page === 'accounts'"
          ><section class="panel gallery-filters">
            <div class="filter-line">
              <div class="import-date-filter">
                <div class="filter-chips">
                  <button
                    :class="{ selected: !importStart && !importEnd }"
                    @click="
                      importStart = '';
                      importEnd = '';
                      accountSearch()
                    "
                  >
                    全部日期
                  </button>
                </div>
                <div class="import-date-range">
                  <el-date-picker
                    v-model="importStart"
                    type="date"
                    value-format="YYYY-MM-DD"
                    placeholder="开始日期"
                    aria-label="导入开始日期"
                    :disabled-date="disableImportStart"
                    @change="accountSearch"
                  /><span>至</span
                  ><el-date-picker
                    v-model="importEnd"
                    type="date"
                    value-format="YYYY-MM-DD"
                    placeholder="结束日期"
                    aria-label="导入结束日期"
                    :disabled-date="disableImportEnd"
                    @change="accountSearch"
                  />
                </div>
              </div>
            </div>
            <div v-if="global" class="filter-line gallery-select-row">
              <div class="import-date-filter">
                <div class="filter-chips">
                  <button type="button" class="selected filter-chip-label" tabindex="-1">
                    机构
                  </button>
                </div>
                <el-select
                  v-model="accountOrg"
                  class="gallery-filter-select"
                  aria-label="机构筛选"
                  @change="accountSearch"
                  ><el-option label="全部机构" :value="0" /><el-option
                    v-for="o in orgs.filter((o) => o.kind === 'SUPPLIER')"
                    :key="o.id"
                    :label="o.name"
                    :value="o.id"
                /></el-select>
              </div>
            </div>
            <div class="filter-line gallery-select-row">
              <div class="import-date-filter">
                <div class="filter-chips">
                  <button type="button" class="selected filter-chip-label" tabindex="-1">
                    审核状态
                  </button>
                </div>
                <el-select
                  v-model="accountViewFilter"
                  class="gallery-filter-select"
                  aria-label="审核状态筛选"
                  @change="accountSearch"
                  ><el-option label="全部" value="all" /><el-option
                    label="待审"
                    value="pending" /><el-option
                    label="客户通过"
                    value="customer_approved" /><el-option
                    label="客户不通过"
                    value="customer_rejected"
                /></el-select>
              </div>
            </div>
            <div class="gallery-search">
              <span class="gallery-count"
                ><span v-if="!global" class="gallery-scope-hint"
                  >{{ me.org_name }} · 本机构账号 · </span
                >共 <b>{{ count(total) }}</b> 个账号 · 本页 {{ accounts?.length || 0 }} 个</span
              >
              <div class="gallery-page-size">
                <span>每页显示</span
                ><el-select v-model="pageSize" aria-label="每页显示" @change="accountSearch"
                  ><el-option v-for="n in [12, 24, 48]" :key="n" :label="n + ' 个'" :value="n"
                /></el-select>
              </div>
            </div>
          </section>
          <section class="gallery-results" v-loading="loading">
            <div v-if="accounts?.length" class="account-gallery">
              <article v-for="account in accounts" :key="account.id" class="account-card">
                <div class="account-card-top">
                  <span class="account-avatar" :class="{ 'is-douyin': account.platform === '抖音' }"
                    ><img
                      v-if="account.platform === '抖音' || account.platform === '小红书'"
                      :src="
                        account.platform === '抖音'
                          ? '/platforms/douyin.png'
                          : '/platforms/xiaohongshu.png'
                      "
                      :alt="account.platform"
                    /><template v-else>账号</template></span
                  >
                  <div class="account-card-title">
                    <h3 :title="account.nickname">{{ account.nickname }}</h3>
                    <small class="account-id-inline" :title="account.account_id"
                      >ID {{ account.account_id }}</small
                    ><small v-if="account.reporter" class="account-reporter"
                      >提报人 {{ account.reporter }}</small
                    >
                  </div>
                  <div class="account-meta-stack">
                    <div class="account-meta-row">
                      <span class="account-org-badge" :class="orgTone(account.org_name)">{{
                        account.org_name
                      }}</span
                      ><span class="account-meta-status"
                        ><el-tooltip
                          v-if="showBeike(account) && beikeFail(account) && account.reason"
                          :content="account.reason"
                          placement="top"
                          :show-after="200"
                          ><span class="beike-badge beike-badge-fail">不通过</span></el-tooltip
                        ><span
                          v-else-if="showBeike(account) && beikeFail(account)"
                          class="beike-badge beike-badge-fail"
                          >不通过</span
                        ><span v-else-if="showBeike(account)" class="beike-badge beike-badge-pass"
                          >通过</span
                        ><span v-else class="beike-badge beike-badge-pending">待终审</span></span
                      >
                    </div>
                    <div class="account-meta-row">
                      <span v-if="account.category" class="account-category">{{
                        account.category
                      }}</span
                      ><span v-else class="account-meta-empty">—</span
                      ><span class="account-meta-date" :title="'提报 ' + date(account.imported_at)"
                        >提报 {{ shortDate(account.imported_at) }}</span
                      >
                    </div>
                  </div>
                </div>
                <div class="account-scroll">
                  <div class="account-numbers">
                    <div>
                      <span>粉丝</span
                      ><strong>{{
                        account.followers == null ? '—' : count(account.followers)
                      }}</strong>
                    </div>
                    <div class="account-works">
                      <span>作品</span><strong>{{ account.works?.trim() || '—' }}</strong>
                    </div>
                  </div>
                  <div
                    v-if="hasCustomer(account)"
                    class="account-distribution"
                    :class="{
                      'is-approved': account.customer_audit_status === '审核通过',
                      'is-rejected': account.customer_audit_status === '审核不通过'
                    }"
                  >
                    <div class="dist-grid">
                      <span class="dist-label">客户审核</span
                      ><span
                        class="dist-status"
                        :class="
                          account.customer_audit_status === '审核通过'
                            ? 'ok'
                            : account.customer_audit_status === '审核不通过'
                              ? 'no'
                              : 'wait'
                        "
                        ><span
                          class="audit-dot"
                          :class="
                            account.customer_audit_status === '审核通过'
                              ? 'ok'
                              : account.customer_audit_status === '审核不通过'
                                ? 'no'
                                : 'wait'
                          "
                        ></span
                        >{{ account.customer_audit_status || '已分发' }}</span
                      ><template v-if="account.customer_level"
                        ><span class="dist-label">评级</span
                        ><span class="dist-value">{{ account.customer_level }} 级</span></template
                      ><template v-if="customerReason(account)"
                        ><span class="dist-label">原因</span
                        ><span class="dist-value" :title="customerReason(account)">{{
                          customerReason(account)
                        }}</span></template
                      ><template v-if="customerNote(account)"
                        ><span class="dist-label">备注</span
                        ><span class="dist-value dist-value-note" :title="customerNote(account)">{{
                          customerNote(account)
                        }}</span></template
                      >
                    </div>
                    <div v-if="global || account.customer_manual" class="dist-actions">
                      <span v-if="account.customer_manual" class="dist-manual-tag">人工修正</span>
                      <el-button v-if="global" link type="primary" size="small" @click="openRating(account)"
                        >修正评级</el-button
                      >
                    </div>
                  </div>
                </div>
                <footer v-if="account.distribute_time">
                  <span class="account-imported"
                    ><span class="date-line" :title="'分发 ' + date(account.distribute_time)"
                      >分发 {{ shortDate(account.distribute_time) }}</span
                    ></span
                  >
                </footer>
              </article>
            </div>
            <div v-else-if="!loading" class="account-empty-note">
              {{
                search || accountOrg || importStart || importEnd
                  ? '当前筛选条件下暂无待审账号'
                  : '暂无待审账号，已审核结果可在审核日志中查看'
              }}
            </div>
            <div v-if="next || accountTrail.length" class="pager">
              <span>第 {{ accountTrail.length + 1 }} 页 · 每页 {{ pageSize }} 个</span
              ><el-button :disabled="!accountTrail.length || loading" @click="accountSearch"
                >首页</el-button
              ><el-button :disabled="!accountTrail.length || loading" @click="accountPrevious"
                >上一页</el-button
              ><el-button :disabled="!next || loading" @click="accountNext">下一页</el-button>
            </div>
          </section></template
        >
        <template v-if="page === 'exports'"
          ><section class="panel export-action">
            <div>
              <h3>生成客户交付文件</h3>
              <p>按客户四列表头输出，每批最多处理 5,000 条待导出账号。</p>
              <el-checkbox v-model="autoConfirm" :disabled="!!exportKey"
                >导出后自动确认加入查重表</el-checkbox
              ><small>手动确认模式也会预留查重键，防止重复交付。重复账号自动打回来源机构。</small>
            </div>
            <el-button type="primary" size="large" :loading="busy" @click="createExport"
              >查重并生成 Excel</el-button
            >
          </section>
          <section class="panel">
            <div class="panel-heading">
              <h3>导出记录</h3>
              <el-button link type="primary" @click="failures()">下载无法导出明细</el-button>
            </div>
            <el-table v-loading="loading" :data="exports" empty-text="暂无导出批次"
              ><el-table-column prop="id" label="批次" width="85" /><el-table-column
                label="创建时间"
                min-width="190"
                ><template #default="{ row }">{{ date(row.created_at) }}</template></el-table-column
              ><el-table-column prop="accepted" label="导出条数" /><el-table-column
                prop="rejected"
                label="重复打回"
              /><el-table-column label="查重登记"
                ><template #default="{ row }"
                  ><el-tag :type="row.auto_confirm ? 'success' : 'warning'">{{
                    row.auto_confirm ? '已确认' : '预留待确认'
                  }}</el-tag></template
                ></el-table-column
              ><el-table-column fixed="right" label="操作" width="220"
                ><template #default="{ row }"
                  ><el-button
                    link
                    type="primary"
                    :disabled="!row.accepted"
                    @click="
                      action(() => download(`/exports/${row.id}/file`, '提报账号导出上传.xlsx'))
                    "
                    >下载文件</el-button
                  ><el-button
                    v-if="!row.auto_confirm"
                    link
                    type="primary"
                    @click="confirmExport(row.id)"
                    >确认登记</el-button
                  ></template
                ></el-table-column
              ></el-table
            >
          </section></template
        >

        <template v-if="page === 'organizations'"
          ><section class="organization-reference-heading">
            <h1>机构管理</h1>
            <p>
              {{
                me.role === 'SUPER_ADMIN' ? '您是高级管理员，可管理所有机构' : '查看当前机构信息'
              }}
            </p>
            <div>
              <el-button
                v-if="me.role === 'SUPER_ADMIN'"
                type="success"
                @click="edit('organization')"
                >新增一级机构</el-button
              ><el-button @click="expandedOrganizations = orgs.map((o) => o.id)">展开全部</el-button
              ><el-button @click="expandedOrganizations = []">折叠全部</el-button>
            </div>
          </section>
          <section class="organization-reference-list">
            <h3>机构列表</h3>
            <div class="organization-reference-body">
              <article v-for="o in orgs" :key="o.id">
                <div class="org-inline-row">
                  <button
                    class="org-disclosure"
                    :aria-label="(expandedOrganizations.includes(o.id) ? '折叠' : '展开') + o.name"
                    :aria-expanded="expandedOrganizations.includes(o.id)"
                    @click="toggleOrganization(o.id)"
                  >
                    {{ expandedOrganizations.includes(o.id) ? '▾' : '▸' }}</button
                  ><strong>{{ o.name }}</strong
                  ><small>（一级）</small
                  ><span class="org-inline-description"
                    >{{ o.active ? '启用' : '停用' }} ·
                    {{ groupList.filter((g) => g.org_id === o.id).length }} 个二级机构</span
                  ><button
                    class="org-member-link"
                    @click="
                      userOrgFilter = o.id;
                      userGroupFilter = 0;
                      go('users')
                    "
                    v-if="manage"
                  >
                    用户管理</button
                  ><template v-if="me.role === 'SUPER_ADMIN'"
                    ><el-button size="small" type="primary" @click="edit('organization', o)"
                      >编辑</el-button
                    ><el-button
                      size="small"
                      type="danger"
                      v-if="o.kind !== 'BEIKE' && o.id !== me.org_id"
                      :disabled="busy"
                      @click="removeOrganization(o)"
                      >删除</el-button
                    ><el-button size="small" @click="newChildOrganization(o.id)"
                      >新增二级</el-button
                    ></template
                  >
                </div>
                <div v-if="expandedOrganizations.includes(o.id)" class="org-inline-children">
                  <div
                    v-for="g in groupList.filter((g) => g.org_id === o.id)"
                    :key="g.id"
                    class="org-inline-row"
                  >
                    <span class="org-child-line">└</span><strong>{{ g.name }}</strong
                    ><small>（二级）</small
                    ><button
                      class="org-member-link"
                      v-if="manage"
                      @click="
                        userOrgFilter = o.id;
                        userGroupFilter = g.id;
                        go('users')
                      "
                    >
                      用户管理</button
                    ><template v-if="me.role === 'SUPER_ADMIN'"
                      ><el-button size="small" type="primary" @click="edit('group', g)"
                        >编辑</el-button
                      ><el-button
                        size="small"
                        type="danger"
                        :disabled="busy"
                        @click="removeOrganization(g, true)"
                        >删除</el-button
                      ></template
                    >
                  </div>
                  <p v-if="!groupList.some((g) => g.org_id === o.id)" class="org-no-children">
                    暂无二级机构
                  </p>
                </div>
              </article>
              <el-empty v-if="!orgs.length" description="暂无机构" :image-size="60" />
            </div></section
        ></template>
        <section v-if="page === 'groups'" class="panel">
          <div class="panel-heading">
            <h3>机构群组</h3>
            <el-button
              v-if="me.role !== 'GROUP_ADMIN'"
              type="primary"
              :icon="Plus"
              @click="edit('group')"
              >新增群组</el-button
            >
          </div>
          <el-table
            v-loading="loading"
            :data="groupList"
            empty-text="暂无群组，可按机构业务团队创建"
            ><el-table-column prop="name" label="群组名称" /><el-table-column
              prop="org_name"
              label="所属机构"
            /><el-table-column label="管理说明"
              ><template #default>在用户管理中指定群组管理员及所属成员</template></el-table-column
            ></el-table
          >
        </section>
        <section v-if="page === 'users'" class="panel management-users">
          <div class="user-organization-filters user-org-chips">
            <template v-if="me.role === 'SUPER_ADMIN'"
              ><button
                :class="{ selected: !userOrgFilter }"
                @click="
                  userOrgFilter = 0;
                  userGroupFilter = 0;
                  load()
                "
              >
                全部</button
              ><button
                v-for="o in orgs"
                :key="o.id"
                :class="{ selected: userOrgFilter === o.id }"
                @click="
                  userOrgFilter = o.id;
                  userGroupFilter = 0;
                  load()
                "
              >
                {{ o.name }}
              </button></template
            ><el-select v-if="groupList.length" v-model="userGroupFilter" @change="load()"
              ><el-option label="全部二级机构" :value="0" /><el-option
                v-for="g in groupList.filter((g) => !userOrgFilter || g.org_id === userOrgFilter)"
                :key="g.id"
                :label="g.name"
                :value="g.id"
            /></el-select>
          </div>
          <div class="table-tools">
            <el-input
              v-model="search"
              :prefix-icon="Search"
              placeholder="搜索账号 / 昵称"
              @keyup.enter="load()"
            /><el-button @click="load()">查询</el-button
            ><span class="table-count">机构及群组管理员仅管理授权成员</span
            ><el-button type="success" :icon="Plus" @click="edit('user')">新增用户</el-button>
          </div>
          <el-table v-loading="loading" :data="users" border stripe
            ><el-table-column prop="username" label="登录账号" min-width="130" /><el-table-column
              prop="nickname"
              label="昵称"
            /><el-table-column prop="org_name" label="机构" /><el-table-column
              prop="group_name"
              label="二级机构"
            /><el-table-column label="角色" min-width="130"
              ><template #default="{ row }">{{ roleNames[row.role] }}</template></el-table-column
            ><el-table-column label="导入权限"
              ><template #default="{ row }"
                ><el-tag :type="row.can_import ? 'primary' : 'info'">{{
                  row.can_import ? '允许' : '禁止'
                }}</el-tag></template
              ></el-table-column
            ><el-table-column label="状态"
              ><template #default="{ row }">{{
                row.active ? '启用' : '停用'
              }}</template></el-table-column
            ><el-table-column fixed="right" label="操作" width="85"
              ><template #default="{ row }"
                ><el-button
                  v-if="me.role === 'SUPER_ADMIN' || row.role === 'OPERATOR'"
                  link
                  type="primary"
                  @click="edit('user', row)"
                  >编辑</el-button
                ></template
              ></el-table-column
            ></el-table
          >
          <p class="muted">最多显示 200 名匹配成员。停用或权限变更会立即撤销该用户的登录会话。</p>
        </section>
        <section v-if="page === 'settings'" class="admission-settings">
          <div class="admission-heading">
            <span class="admission-icon"
              ><el-icon><Setting /></el-icon
            ></span>
            <div>
              <h3>账号准入规则</h3>
              <p>设置新提报账号需要满足的条件</p>
            </div>
            <el-tag type="info" effect="plain">仅影响新批次</el-tag>
          </div>
          <div class="admission-threshold">
            <div>
              <h4>最低粉丝量</h4>
              <p>按平台分别设置，设为 0 表示不限制</p>
            </div>
            <div class="admission-platform-grid">
              <label class="admission-input"
                ><span>抖音</span
                ><el-input-number
                  v-model="settings.min_followers_douyin"
                  :min="0"
                  :precision="0"
                  :max="9007199254740991"
                  controls-position="right"
                  aria-label="抖音最低粉丝量" /></label
              ><label class="admission-input"
                ><span>小红书</span
                ><el-input-number
                  v-model="settings.min_followers_xiaohongshu"
                  :min="0"
                  :precision="0"
                  :max="9007199254740991"
                  controls-position="right"
                  aria-label="小红书最低粉丝量"
              /></label>
            </div>
          </div>
          <div class="admission-threshold">
            <div>
              <h4>最低作品数</h4>
              <p>提报作品数须达到该值，设为 0 表示不限制</p>
            </div>
            <div class="admission-input">
              <el-input-number
                v-model="settings.min_works"
                :min="0"
                :precision="0"
                :max="9007199254740991"
                controls-position="right"
                aria-label="最低作品数"
              /><span>个</span>
            </div>
          </div>
          <footer class="admission-footer">
            <span>已入库记录不受本次修改影响</span
            ><el-button
              type="primary"
              :loading="busy"
              :disabled="
                settings.min_followers_douyin == null ||
                settings.min_followers_xiaohongshu == null ||
                settings.min_works == null
              "
              @click="
                action(async () => {
                await api('/settings', 'PUT', settings);
                ElMessage.success('规则已保存');
                })
              "
              >保存设置</el-button
            >
          </footer>
        </section>
        <section v-if="page === 'logs'" class="panel">
          <div class="panel-heading">
            <h3>操作记录</h3>
            <span>最近 100 条</span>
          </div>
          <el-table v-loading="loading" :data="logs"
            ><el-table-column label="时间" width="200"
              ><template #default="{ row }">{{ date(row.created_at) }}</template></el-table-column
            ><el-table-column prop="nickname" label="操作人" width="150" /><el-table-column
              prop="action"
              label="操作"
              width="160"
            /><el-table-column label="详情"
              ><template #default="{ row }"
                ><span class="audit-detail">{{ auditDetail(row.detail) }}</span></template
              ></el-table-column
            ></el-table
          >
        </section>
      </main>
    </div>
  </div>

  <el-dialog
    v-model="workspaceImport"
    title="导入机构账号"
    width="min(1000px,94vw)"
    align-center
    class="account-import-modal"
    :show-close="false"
    :close-on-click-modal="false"
    :close-on-press-escape="!busy"
    @closed="clearFile"
    destroy-on-close
  >
    <template #header
      ><button
        class="import-art-close"
        :disabled="busy"
        aria-label="关闭导入弹窗"
        @click="workspaceImport = false"
      >
        <el-icon><Close /></el-icon>
      </button>
      <div class="import-art-heading"><h2>一键导入机构账号</h2></div></template
    >
    <el-alert v-if="error" :title="error" type="error" :closable="false" />
    <label
      :class="['dropzone', 'workspace-upload', { dragging, 'file-ready': !!file }]"
      @dragover.prevent="dragging = true"
      @dragleave.prevent="dragging = false"
      @drop.prevent="dropFile"
      ><input
        :key="pickerVersion"
        type="file"
        accept=".xlsx"
        :disabled="busy"
        aria-label="选择机构账号表格"
        @change="pick"
      /><template v-if="file"
        ><div class="selected-import-file" role="status">
          <span class="selected-file-icon"
            ><el-icon :size="36"><Document /></el-icon><small>XLSX</small></span
          >
          <div class="selected-file-details">
            <h3>{{ file.name }}</h3>
            <p class="selected-file-meta">
              {{ fileSize(file.size) }}<span class="selected-file-status">待导入</span>
            </p>
            <span class="selected-file-replace">重新选择文件 ↗</span>
          </div>
        </div></template
      ><template v-else
        ><span class="upload-symbol"
          ><el-icon :size="30"><Upload /></el-icon
        ></span>
        <h3>点击或拖拽上传账号表格</h3>
        <p>支持 .xlsx · 最大 50MB · 每批最多 10,000 行</p></template
      ></label
    >

    <div v-if="busy" role="status">
      <el-progress :percentage="100" :indeterminate="true" :show-text="false" />
      <p>正在上传，请稍候…</p>
    </div>
    <template #footer
      ><div class="import-bottom-info">
        <div class="workspace-template">
          <a href="/supplier-template.xlsx" download="机构账号导入模板.xlsx">下载导入模板 ↗</a>
        </div>
        <p class="workspace-import-fields">
          请按模板导入；错误行不入库，可下载失败明细。<span class="import-rule-important"
            >提报时间自动记录为北京时间（精确到秒），重复账号以首次有效提报为准。</span
          >
        </p>
      </div>
      <div class="import-bottom-actions">
        <el-button
          v-if="file"
          class="remove-import-file"
          type="danger"
          plain
          :disabled="busy"
          @click="clearFile"
          >移除文件</el-button
        ><el-button
          type="primary"
          :disabled="!file || !me?.can_import"
          :loading="busy"
          @click="upload"
          >{{ busy ? '正在上传…' : '开始导入' }}</el-button
        >
      </div></template
    ></el-dialog
  >
  <el-dialog
    :model-value="!!dialog"
    @close="dialog = ''"
    :title="
      (
        {
          user: form.id ? '编辑用户' : '新增用户',
          organization: form.id ? '编辑机构' : '新增机构',
          group: form.id ? '编辑二级机构' : '新增二级机构',
          password: '修改密码',
          rows: '导入原始行明细'
        } as any
      )[dialog]
    "
    :width="dialog === 'rows' ? 'min(1150px,94vw)' : 'min(520px,94vw)'"
    :close-on-click-modal="false"
    :close-on-press-escape="!busy"
    :show-close="!busy"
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
    <el-form v-if="dialog !== 'rows'" label-position="top" @submit.prevent="save">
      <template v-if="dialog === 'organization'"
        ><el-form-item label="机构名称" required :error="formErrors.name"
          ><el-input v-model="form.name" /></el-form-item
        ><el-form-item label="状态"
          ><el-switch v-model="form.active" active-text="启用" inactive-text="停用" /></el-form-item
      ></template>
      <template v-if="dialog === 'user' || dialog === 'group'"
        ><el-form-item label="所属机构" required :error="formErrors.org_id"
          ><el-select
            v-model="form.org_id"
            :disabled="!global || !!form.id"
            @change="form.group_id = null"
            ><el-option
              v-for="o in orgs.filter((o) => o.active)"
              :key="o.id"
              :label="o.name"
              :value="o.id" /></el-select></el-form-item
      ></template>
      <el-form-item v-if="dialog === 'group'" label="群组名称" required :error="formErrors.name"
        ><el-input v-model="form.name"
      /></el-form-item>
      <template v-if="dialog === 'user'"
        ><div class="user-dialog-fields">
          <el-form-item label="登录账号" required :error="formErrors.username"
            ><el-input v-model="form.username" autocomplete="off" /></el-form-item
          ><el-form-item label="昵称" required :error="formErrors.nickname"
            ><el-input v-model="form.nickname"
          /></el-form-item>
        </div>
        <el-form-item
          :error="formErrors.password"
          :required="!form.id"
          :label="form.id ? '新密码（不修改则留空）' : '初始密码（统一为 123456）'"
          ><el-input
            v-model="form.password"
            :disabled="!form.id"
            type="password"
            show-password
            autocomplete="new-password"
        /></el-form-item>
        <div class="form-grid">
          <el-form-item label="用户等级"
            ><el-select v-model="form.role"
              ><el-option
                v-for="[key, label] in availableRoles"
                :key="key"
                :value="key"
                :label="label" /></el-select></el-form-item
          ><el-form-item
            label="所属二级机构"
            :required="form.role === 'GROUP_ADMIN'"
            :error="formErrors.group_id"
            ><el-select
              v-model="form.group_id"
              clearable
              :placeholder="formGroups.length ? '选择所属二级机构' : '该机构暂无二级机构'"
              ><el-option
                v-for="g in formGroups"
                :key="g.id"
                :label="g.name"
                :value="g.id" /></el-select
          ></el-form-item>
        </div>
        <div class="permission-box">
          <div><b>允许导入数据</b><small>启用后可上传供应商提报，管理员可随时撤销</small></div>
          <el-switch v-model="form.can_import" :disabled="form.role === 'VIEWER'" /></div
      ></template>
      <template v-if="dialog === 'password'"
        ><el-form-item label="原密码" required :error="formErrors.current"
          ><el-input v-model="form.current" type="password" /></el-form-item
        ><el-form-item label="新密码（至少 8 位）" required :error="formErrors.password"
          ><el-input v-model="form.password" type="password" show-password /></el-form-item
      ></template>
    </el-form>
    <template v-else
      ><div class="batch-detail-header">
        <b>{{ selectedBatch?.filename }}</b
        ><span>{{ selectedBatch?.org_name }} · 共 {{ count(selectedBatch?.total) }} 行</span>
      </div>
      <el-table :data="rows" max-height="500"
        ><el-table-column prop="row_no" label="原始行" width="80" /><el-table-column
          label="系统提报时间"
          min-width="180"
          ><template #default="{ row }">{{ date(row.submitted_at) }}</template></el-table-column
        ><el-table-column prop="nickname" label="昵称" min-width="140" /><el-table-column
          prop="account_id"
          label="ID"
          min-width="140" /><el-table-column label="结果" width="100"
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
    <template #footer
      ><el-button :disabled="busy" @click="dialog = ''">关闭</el-button
      ><el-button v-if="dialog !== 'rows'" type="primary" :loading="busy" @click="save"
        >保存</el-button
      ></template
    >
  </el-dialog>
  <el-dialog
    v-if="me"
    v-model="reviewLogsOpen"
    title="审核日志"
    width="min(1120px, 94vw)"
    align-center
    class="review-logs-dialog"
    destroy-on-close
    :close-on-click-modal="false"
    ><ReviewPanel
      v-if="reviewLogsOpen"
      mode="review-logs"
      :user="me"
      :organizations="orgs"
      @navigate="go"
  /></el-dialog>
<CustomerRatingDialog
    v-if="ratingOpen"
    v-model="ratingOpen"
    :account="ratingAccount"
    @saved="load(true)"
  />
</template>
