import { computed, ref, watch, type ComputedRef, type Ref } from 'vue'
import type { AccountViewFilter, NavPreset } from '../types/navigation'
import type { QuarkFilters, QuarkUploadReceipt as QuarkReceiptModel } from '../types/quark'
import { beijingToday } from '../utils/format'

export type BusinessLine = 'submit' | 'quark' | 'highvalue'

export function homePageOf(line: BusinessLine) {
  if (line === 'quark') return 'quark'
  if (line === 'highvalue') return 'high-value'
  return 'accounts'
}

export type CenterNavIconKey =
  'dashboard' | 'database' | 'organizations' | 'imports' | 'logs' | 'profile'

export interface CenterNavItem {
  id: string
  label: string
  iconKey: CenterNavIconKey
  active: boolean
  show: boolean
  onClick: () => void
}

export interface CenterNavGroup {
  title: string
  items: CenterNavItem[]
}

export interface WorkspaceRoutesOptions {
  me: Ref<any>
  global: ComputedRef<boolean>
  manage: ComputedRef<boolean>
  canRegister: ComputedRef<boolean>
  orgs: Ref<any[]>
  supplierOrgs: ComputedRef<any[]>
  sourceOrg: Ref<number | undefined>
  activeView: Ref<{ refresh?: (silent?: boolean) => Promise<void> } | null>
  load: (silent?: boolean) => Promise<void>
  refreshShellCounts: () => Promise<void>
  onBeforeNavigate: () => void
}

// 这些页面自己负责取数，壳层只需转发「刷新」。
export const selfLoadedPages = [
  'dashboard',
  'accounts',
  'exports',
  'settings',
  'logs',
  'review-logs',
  'quark',
  'quark-batch',
  'quark-customer',
  'quark-dashboard',
  'quark-batches',
  'high-value',
  'import-templates'
]

export const adminManagePages = ['organizations', 'users']

const quarkFormPages = {
  'quark-batch': 'batch',
  'quark-customer': 'customer'
} as const

const frontstagePages = new Set([
  'accounts',
  'quark',
  'quark-batch',
  'quark-customer',
  'high-value'
])

const personalCenterPages = new Set([
  'dashboard',
  'quark-dashboard',
  'history',
  'exports',
  'settings',
  'organizations',
  'users',
  'imports',
  'review-logs',
  'import-templates',
  'logs',
  'quark-batches',
  'profile',
  'supplier'
])

export function useWorkspaceRoutes({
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
  onBeforeNavigate
}: WorkspaceRoutesOptions) {
  const page = ref('accounts')
  const compact = ref(localStorage.getItem('beike-density') === 'compact')
  const savedLine = localStorage.getItem('beike-line')
  const line = ref<BusinessLine>(
    savedLine === 'quark' || savedLine === 'highvalue' ? savedLine : 'submit'
  )
  watch(line, (val) => localStorage.setItem('beike-line', val))
  watch(compact, (v) => localStorage.setItem('beike-density', v ? 'compact' : 'comfortable'))

  const lastUpdated = ref('')
  const accountViewFilter = ref<AccountViewFilter>('all')
  const dashboardPreset = ref<{ day?: string; detail?: string }>()
  const dashboardKey = ref(0)
  const historyTab = ref('records')
  const historyStatus = ref('ACCEPTED')

  const quarkReceipt = ref<QuarkReceiptModel | null>(null)
  const quarkDashboardOrg = ref(0)
  const quarkConfirmationId = ref(0)
  const quarkPreset = ref<{
    orgId: number
    filters: QuarkFilters
    token: number
  } | null>(null)
  let quarkPresetSeq = 0

  const navigation = computed(() =>
    [
      { id: 'reviews', label: '审核', show: global.value },
      { id: 'review-logs', label: '审核日志', show: true },
      { id: 'profile', label: '我的资料', show: true },
      { id: 'dashboard', label: '数据看板', show: true },
      { id: 'accounts', label: '导入账号', show: true },
      { id: 'supplier', label: '供应商提报', show: me.value?.can_import },
      { id: 'history', label: '数据库', show: global.value },
      { id: 'imports', label: '导入/导出', show: true },
      { id: 'exports', label: '导出中心', show: global.value },
      { id: 'organizations', label: global.value ? '组号管理' : '机构管理', show: manage.value },
      { id: 'users', label: '用户管理', show: manage.value },
      { id: 'settings', label: '准入设置', show: global.value },
      { id: 'logs', label: '操作日志', show: manage.value },
      {
        id: 'import-templates',
        label: '导入模板',
        show: global.value && me.value?.org_kind === 'BEIKE'
      },
      // 夸克授权业务线页面
      { id: 'quark', label: '授权列表', show: true },
      { id: 'quark-batch', label: '批量登记', show: canRegister.value },
      { id: 'quark-customer', label: '上传客户授权表', show: global.value },
      { id: 'quark-dashboard', label: '授权看板', show: true },
      { id: 'quark-batches', label: '登记记录', show: true },
      // 高价值账号管理业务线页面
      { id: 'high-value', label: '高价值账号管理', show: true }
    ].filter((n) => n.show)
  )

  const quarkForm = computed(() => quarkFormPages[page.value as keyof typeof quarkFormPages])
  const isQuarkPage = computed(() => page.value.startsWith('quark'))
  const isFrontstage = computed(() => frontstagePages.has(page.value))
  const isPersonalCenter = computed(() => personalCenterPages.has(page.value))
  const isReviewWorkbench = computed(() => page.value === 'reviews')
  const title = computed(
    () => navigation.value.find((n) => n.id === page.value)?.label || '导入账号'
  )

  function markUpdated() {
    lastUpdated.value = new Date().toLocaleTimeString('zh-CN', {
      hour12: false,
      timeZone: 'Asia/Shanghai'
    })
  }

  function prepareSource() {
    if (page.value === 'supplier')
      sourceOrg.value = global.value ? supplierOrgs.value[0]?.id : me.value?.org_id
    else if (page.value === 'history')
      sourceOrg.value = orgs.value.find((o) => o.kind === 'BEIKE')?.id
  }

  function initialPage() {
    const target = location.hash.slice(1) === 'data' ? 'accounts' : location.hash.slice(1)
    if (location.hash === '#data') history.replaceState(null, '', '#accounts')
    const fallback = homePageOf(line.value)
    page.value = navigation.value.some((n) => n.id === target) ? target : fallback
    if (page.value.startsWith('quark')) line.value = 'quark'
    else if (page.value === 'high-value') line.value = 'highvalue'
    prepareSource()
    document.title = `${title.value} · 贝壳新媒体平台`
  }

  function go(p: string, updateHash = true) {
    onBeforeNavigate()
    if (!navigation.value.some((n) => n.id === p)) return
    if (page.value === 'quark-batches' && p !== 'quark-batches') quarkConfirmationId.value = 0
    page.value = p
    if (p.startsWith('quark')) line.value = 'quark'
    else if (p === 'high-value') line.value = 'highvalue'
    else if (['accounts', 'reviews', 'dashboard', 'supplier', 'history', 'imports'].includes(p))
      line.value = 'submit'
    prepareSource()
    document.title = `${title.value} · 贝壳新媒体平台`
    if (updateHash && location.hash.slice(1) !== p) location.hash = p
    window.scrollTo({ top: 0, behavior: 'instant' })
    void load()
    if (['accounts', 'quark', 'reviews'].includes(p)) void refreshShellCounts()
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

  function switchLine(next: BusinessLine) {
    line.value = next
    const target = homePageOf(next)
    if (page.value !== target) go(target)
  }

  function openHistory(tab: string) {
    historyTab.value = tab
    go('history')
  }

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

  function onDistributionSynced(payload?: { distributeDate?: string }) {
    dashboardPreset.value = {
      day: payload?.distributeDate || beijingToday(),
      detail: 'distributed'
    }
    dashboardKey.value++
    go('dashboard')
  }

  function onQuarkReceipt(result: QuarkReceiptModel) {
    quarkReceipt.value = result
    void activeView.value?.refresh?.(true)
    void refreshShellCounts()
  }

  function resumeQuarkReceipt(jobId: number) {
    quarkReceipt.value = {
      filename: '客户授权表重放任务 #' + jobId,
      kind: 'CUSTOMER',
      state: 'QUEUED',
      job_id: jobId
    }
  }

  async function refreshPage() {
    const tasks: Promise<unknown>[] = []
    if (!selfLoadedPages.includes(page.value)) tasks.push(load())
    if (activeView.value?.refresh) tasks.push(Promise.resolve(activeView.value.refresh()))
    await Promise.all(tasks)
  }

  const centerNavGroups = computed<CenterNavGroup[]>(() => {
    const databaseTarget = global.value && me.value?.can_import ? 'history' : 'settings'
    const manageCandidates: CenterNavItem[] = [
      {
        id: 'history',
        label: '数据库',
        iconKey: 'database',
        active: ['history', 'settings', 'supplier'].includes(page.value),
        show: global.value,
        onClick: () =>
          databaseTarget === 'history'
            ? openHistory(me.value?.can_import ? 'records' : 'distribution')
            : go('settings')
      },
      {
        id: 'organizations',
        label: '组织与成员',
        iconKey: 'organizations',
        active: ['organizations', 'users'].includes(page.value),
        show: manage.value,
        onClick: () => go(global.value ? 'organizations' : 'users')
      },
      {
        id: 'imports',
        label: '导入导出与审核',
        iconKey: 'imports',
        active: ['imports', 'review-logs', 'exports'].includes(page.value),
        show: true,
        onClick: () => go('imports')
      },
      {
        id: 'import-templates',
        label: '导入模板',
        iconKey: 'imports',
        active: page.value === 'import-templates',
        show: global.value && me.value?.org_kind === 'BEIKE',
        onClick: () => go('import-templates')
      },
      {
        id: 'logs',
        label: '操作日志',
        iconKey: 'logs',
        active: page.value === 'logs' || page.value === 'quark-batches',
        show: true,
        onClick: () => go(manage.value ? 'logs' : 'quark-batches')
      }
    ]
    const manageItems = manageCandidates.filter((item) => item.show)
    const groups: CenterNavGroup[] = [
      {
        title: '数据洞察',
        items: [
          {
            id: 'dashboard',
            label: '数据看板',
            iconKey: 'dashboard',
            active: page.value === 'dashboard' || page.value === 'quark-dashboard',
            show: true,
            onClick: () => go(page.value === 'quark-dashboard' ? 'quark-dashboard' : 'dashboard')
          }
        ]
      },
      {
        title: '管理与数据',
        items: manageItems
      },
      {
        title: '账号设置',
        items: [
          {
            id: 'profile',
            label: '个人资料与日报',
            iconKey: 'profile',
            active: page.value === 'profile',
            show: true,
            onClick: () => go('profile')
          }
        ]
      }
    ]
    return groups.filter((group) => group.items.length > 0)
  })

  return {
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
    navigation,
    title,
    quarkForm,
    isQuarkPage,
    isFrontstage,
    isPersonalCenter,
    isReviewWorkbench,
    centerNavGroups,
    markUpdated,
    prepareSource,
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
  }
}
