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
import { api, download, setCSRF } from './api'
import AccountCard from './components/AccountCard.vue'
import DashboardView from './views/DashboardView.vue'
import ExportsView from './views/ExportsView.vue'
import LoginView from './views/LoginView.vue'
import LogsView from './views/LogsView.vue'
import SettingsView from './views/SettingsView.vue'
import { roleNames, statusLabels as labels } from './constants/labels'
import type { AccountViewFilter, NavPreset } from './types/navigation'
import { count, date, fileSize } from './utils/format'
import { validHomepage } from './utils/account'
const dashboardPreset = ref<{ day?: string; detail?: string }>()
const dashboardKey = ref(0)
const activeView = ref<{ refresh?: (silent?: boolean) => Promise<void> } | null>(null)
// 这些页面自己负责取数，壳层只需转发“刷新”。
const selfLoadedPages = ['dashboard', 'exports', 'settings', 'logs']
const reviewLogsOpen = ref(false)
const ReviewPanel = defineAsyncComponent(() => import('./views/ReviewPanel.vue'))
const DistributionPanel = defineAsyncComponent(() => import('./components/DistributionPanel.vue'))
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
  go(target)
}
function markUpdated() {
  lastUpdated.value = new Date().toLocaleTimeString('zh-CN', {
    hour12: false,
    timeZone: 'Asia/Shanghai'
  })
}
function refreshPage() {
  if (selfLoadedPages.includes(page.value)) void activeView.value?.refresh?.()
  else void load()
}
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
  total = ref(0),
  after = ref(0),
  next = ref(0),
  status = ref(''),
  file = ref<File>(),
  sourceOrg = ref<number>(),
  selectedBatch = ref<any>(null),
  rows = ref<any[]>([]),
  rowAfter = ref(0)
// 前端角色判断只用于控制界面，真实权限由后端校验。
const global = computed(() => me.value?.role === 'SUPER_ADMIN'),
  manage = computed(() => ['SUPER_ADMIN', 'ORG_ADMIN'].includes(me.value?.role))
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
  accountViewFilter = ref<AccountViewFilter>('all'),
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
    if (request !== requestNumber || target !== page.value || owner !== me.value?.id) return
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
          group_id: null,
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
        can_import: f.can_import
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
watch(
  () => me.value?.id,
  () => {
    directoryLoaded = false
    reviewLogsOpen.value = false
    accounts.value = []
    total.value = 0
    next.value = 0
    accountOrg.value = 0
    importStart.value = ''
    importEnd.value = ''
  }
)
function orgTone(name: string) {
  const id = Number(orgs.value.find((o) => o.name === name)?.id)
  const n =
    Number.isFinite(id) && id > 0
      ? id
      : Array.from(name || '').reduce((sum, ch) => sum + ch.charCodeAt(0), 0)
  return 'tone-' + (Math.abs(n) % 6)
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
  <LoginView v-else-if="!me" v-model="login" :busy="busy" :error="error" @submit="signIn" />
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
              <AccountCard
                v-for="account in accounts"
                :key="account.id"
                :account="account"
                :org-tone="orgTone(account.org_name)"
                :global="global"
                @rate="openRating"
              />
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
        <ExportsView v-if="page === 'exports'" :key="me.id" ref="activeView" @loaded="markUpdated" />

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
        <SettingsView v-if="page === 'settings'" :key="me.id" ref="activeView" @loaded="markUpdated" />
        <LogsView v-if="page === 'logs'" :key="me.id" ref="activeView" @loaded="markUpdated" />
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
          <el-switch v-model="form.can_import" /></div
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
