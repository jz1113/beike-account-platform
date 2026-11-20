<script setup lang="ts">
import { computed, defineAsyncComponent, onMounted, onUnmounted, ref, watch } from 'vue'
import { ElMessage, ElMessageBox } from './plugins/element'
import { api, download, setCSRF } from './api'
import LoginView from './views/LoginView.vue'
import FrontstageWorkspaceContainer from './components/containers/FrontstageWorkspaceContainer.vue'
import {
  adminManagePages,
  homePageOf,
  selfLoadedPages,
  useWorkspaceRoutes
} from './composables/useWorkspaceRoutes'
import { aliasOrgName } from './utils/orgAlias'
import { exportBatchFilename } from './utils/format'
import { uploadFileIssue } from './utils/submission'

// 非首屏阶段组件与强制改密弹窗按需异步加载，首屏仅保留登录与前台账号列表主路径。
const PasswordDialog = defineAsyncComponent(() => import('./components/PasswordDialog.vue'))
const ReviewPanel = defineAsyncComponent(() => import('./views/ReviewPanel.vue'))
const PersonalCenterContainer = defineAsyncComponent(
  () => import('./components/containers/PersonalCenterContainer.vue')
)

const me = ref<any>(null),
  mustChange = ref(false),
  passwordOpen = ref(false),
  booting = ref(true),
  busy = ref(false),
  error = ref('')

const login = ref({ username: '', password: '' }),
  orgs = ref<any[]>([]),
  groupList = ref<any[]>([]),
  imports = ref<any[]>([]),
  distributionBatches = ref<any[]>([]),
  exportBatches = ref<any[]>([]),
  downloadingExportId = ref(0),
  file = ref<File>(),
  sourceOrg = ref<number>()

const loading = ref(false),
  workspaceImport = ref(false),
  singleSubmit = ref(false),
  dragging = ref(false),
  pickerVersion = ref(0),
  currentImport = ref<any>(null),
  importProgressError = ref('')
let checkingImport = false

// 前端角色判断只用于控制界面，真实权限由后端校验。
const global = computed(() => me.value?.role === 'SUPER_ADMIN'),
  manage = computed(() => ['SUPER_ADMIN', 'ORG_ADMIN'].includes(me.value?.role))
const canRegister = computed(
  () => global.value || (me.value?.can_import && me.value?.org_kind === 'SUPPLIER')
)
const supplierOrgs = computed(() => orgs.value.filter((o) => o.kind === 'SUPPLIER' && o.active))
const userInitial = computed(() => {
  const name = String(me.value?.nickname || me.value?.username || '贝').trim()
  return [...name][0] || '贝'
})

const pendingReviewCount = ref<number | null>(null)
const quarkConfirmCount = ref<number | null>(null)
async function refreshShellCounts() {
  if (!me.value || !global.value) {
    pendingReviewCount.value = null
    quarkConfirmCount.value = null
    return
  }
  try {
    const [rev, conf] = await Promise.allSettled([
      api('/reviews/filters'),
      api('/quark/confirmations')
    ])
    if (rev.status === 'fulfilled' && typeof rev.value?.total === 'number') {
      pendingReviewCount.value = rev.value.total
    }
    if (conf.status === 'fulfilled' && Array.isArray(conf.value?.items)) {
      quarkConfirmCount.value =
        typeof conf.value?.total === 'number' ? conf.value.total : conf.value.items.length
    }
  } catch {
    // 忽略计数刷新失败，避免影响主流程
  }
}

let requestNumber = 0,
  directoryLoaded = false
const activeView = ref<{ refresh?: (silent?: boolean) => Promise<void> } | null>(null)

const {
  page,
  line,
  compact,
  lastUpdated,
  accountViewFilter,
  dashboardPreset,
  dashboardKey,
  historyTab,
  historyStatus,
  quarkReceipt,
  quarkDashboardOrg,
  quarkConfirmationId,
  quarkPreset,
  title,
  quarkForm,
  isQuarkPage,
  isFrontstage,
  isPersonalCenter,
  isReviewWorkbench,
  centerNavGroups,
  markUpdated,
  initialPage,
  hashChanged,
  go,
  switchLine,
  openHistory,
  navigateFromView,
  onDistributionSynced,
  onQuarkReceipt,
  resumeQuarkReceipt,
  refreshPage
} = useWorkspaceRoutes({
  me,
  global,
  manage,
  canRegister,
  orgs,
  supplierOrgs,
  sourceOrg,
  activeView,
  load,
  refreshShellCounts,
  onBeforeNavigate() {
    workspaceImport.value = false
    error.value = ''
    file.value = undefined
  }
})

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
    if (['COMPLETED', 'FAILED'].includes(batch.state)) {
      await refreshPage()
      void refreshShellCounts()
    }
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

function validateFile(chosen?: File) {
  error.value = ''
  if (!chosen) return
  file.value = undefined
  const issue = uploadFileIssue(chosen, 'book')
  if (issue) {
    error.value = issue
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

function pick(event: Event) {
  validateFile((event.target as HTMLInputElement).files?.[0])
}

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
    void refreshShellCounts()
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
    const target = homePageOf(line.value)
    page.value = target
    location.hash = target
    await loadBase()
    await load()
    void refreshShellCounts()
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
    pendingReviewCount.value = null
    quarkConfirmCount.value = null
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
    markUpdated()
  } catch (e) {
    if (request === requestNumber && !silent) error.value = (e as Error).message
  } finally {
    if (request === requestNumber) loading.value = false
  }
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
  void refreshShellCounts()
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

const runningImports = computed(
  () => imports.value.filter((i) => ['QUEUED', 'RUNNING'].includes(i.state)).length
)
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
})

onUnmounted(() => {
  clearInterval(timer)
  window.removeEventListener('unauthorized', expired)
  window.removeEventListener('hashchange', hashChanged)
  document.removeEventListener('visibilitychange', resumePolling)
})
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
    :class="[
      'workspace',
      line === 'quark' ? 'line-quark' : line === 'highvalue' ? 'line-highvalue' : 'line-submit',
      { 'density-compact': compact, 'quark-line-scope': isQuarkPage || page === 'high-value' }
    ]"
  >
    <!-- 1. 前台工作区容器（保留首屏账号列表，其余按需异步加载） -->
    <FrontstageWorkspaceContainer
      v-if="isFrontstage"
      ref="activeView"
      v-model:account-view-filter="accountViewFilter"
      v-model:quark-receipt="quarkReceipt"
      v-model:workspace-import="workspaceImport"
      v-model:single-submit="singleSubmit"
      v-model:source-org="sourceOrg"
      v-model:dragging="dragging"
      :page="page"
      :line="line"
      :is-quark-page="isQuarkPage"
      :quark-form="quarkForm"
      :me="me"
      :user-initial="userInitial"
      :global="global"
      :can-register="canRegister"
      :orgs="orgs"
      :supplier-orgs="supplierOrgs"
      :loading="loading"
      :busy="busy"
      :error="error"
      :file="file"
      :picker-version="pickerVersion"
      :current-import="currentImport"
      :import-progress-error="importProgressError"
      :pending-review-count="pendingReviewCount"
      :quark-preset="quarkPreset"
      @go="go"
      @switch-line="switchLine"
      @navigate-preset="navigateFromView"
      @loaded="markUpdated"
      @open-batch="openWorkspace"
      @refresh-counts="refreshShellCounts"
      @refresh-page="refreshPage"
      @receipt="onQuarkReceipt"
      @failures="failures"
      @close-import="currentImport = null"
      @pick="pick"
      @drop="dropFile"
      @clear="clearFile"
      @upload="upload"
      @single-submitted="onSingleSubmitted"
    />

    <!-- 2. 沉浸式终审工作台（异步加载） -->
    <main v-else-if="isReviewWorkbench" class="lg-review-stage">
      <ReviewPanel
        :user="me"
        :organizations="orgs"
        :groups="groupList"
        @navigate="go"
        @reviewed="refreshShellCounts"
      />
    </main>

    <!-- 3. 个人中心容器（异步加载） -->
    <PersonalCenterContainer
      v-else-if="isPersonalCenter"
      ref="activeView"
      v-model:compact="compact"
      v-model:history-status="historyStatus"
      v-model:quark-dashboard-org="quarkDashboardOrg"
      v-model:source-org="sourceOrg"
      :page="page"
      :line="line"
      :title="title"
      :me="me"
      :user-initial="userInitial"
      :global="global"
      :manage="manage"
      :orgs="orgs"
      :group-list="groupList"
      :imports="imports"
      :distribution-batches="distributionBatches"
      :export-batches="exportBatches"
      :downloading-export-id="downloadingExportId"
      :file="file"
      :picker-version="pickerVersion"
      :loading="loading"
      :busy="busy"
      :error="error"
      :last-updated="lastUpdated"
      :current-import="currentImport"
      :import-progress-error="importProgressError"
      :history-tab="historyTab"
      :dashboard-preset="dashboardPreset"
      :dashboard-key="dashboardKey"
      :quark-confirmation-id="quarkConfirmationId"
      :quark-confirm-count="quarkConfirmCount"
      :center-nav-groups="centerNavGroups"
      @go="go"
      @open-history="openHistory"
      @navigate-preset="navigateFromView"
      @distribution-synced="onDistributionSynced"
      @refresh-page="refreshPage"
      @sign-out="signOut"
      @loaded="markUpdated"
      @profile-updated="applyProfile"
      @relogin="expired"
      @reload-directory="reloadDirectory"
      @retry-import="retryImport"
      @retried="resumeQuarkReceipt"
      @refresh-counts="refreshShellCounts"
      @failures="failures"
      @close-import="currentImport = null"
      @download-export="downloadExportBatch"
      @pick="pick"
      @drop="dropFile"
      @clear="clearFile"
      @upload="upload"
    />
  </div>
</template>
