<script setup lang="ts">
import { defineAsyncComponent, ref, watch } from 'vue'
import {
  Clock,
  Connection,
  DataAnalysis,
  Files,
  OfficeBuilding,
  Refresh,
  User as UserIcon
} from '@element-plus/icons-vue'
import InlineImportBanner from '../InlineImportBanner.vue'
import {
  adminManagePages,
  homePageOf,
  type BusinessLine,
  type CenterNavGroup,
  type CenterNavIconKey
} from '../../composables/useWorkspaceRoutes'
import { roleNames } from '../../constants/labels'
import type { NavPreset } from '../../types/navigation'

// 个人中心子视图与明细弹窗全部采用异步按需加载，让 ElTable / ElDialog / ECharts 等彻底脱离首屏包。
const DashboardView = defineAsyncComponent(() => import('../../views/DashboardView.vue'))
const QuarkDashboardView = defineAsyncComponent(() => import('../../views/QuarkDashboardView.vue'))
const DistributionPanel = defineAsyncComponent(() => import('../DistributionPanel.vue'))
const HistoryRecordsView = defineAsyncComponent(() => import('../../views/HistoryRecordsView.vue'))
const DedupCheckView = defineAsyncComponent(() => import('../../views/DedupCheckView.vue'))
const ImportUploadView = defineAsyncComponent(() => import('../../views/ImportUploadView.vue'))
const ImportTemplatesView = defineAsyncComponent(
  () => import('../../views/ImportTemplatesView.vue')
)
const ImportsView = defineAsyncComponent(() => import('../../views/ImportsView.vue'))
const ReviewLogsView = defineAsyncComponent(() => import('../../views/ReviewLogsView.vue'))
const ExportsView = defineAsyncComponent(() => import('../../views/ExportsView.vue'))
const AdminView = defineAsyncComponent(() => import('../../views/AdminView.vue'))
const SettingsView = defineAsyncComponent(() => import('../../views/SettingsView.vue'))
const QuarkLibraryView = defineAsyncComponent(() => import('../../views/QuarkLibraryView.vue'))
const LogsView = defineAsyncComponent(() => import('../../views/LogsView.vue'))
const QuarkBatchesView = defineAsyncComponent(() => import('../../views/QuarkBatchesView.vue'))
const ProfileView = defineAsyncComponent(() => import('../../views/ProfileView.vue'))
const ImportRowsDialog = defineAsyncComponent(() => import('../ImportRowsDialog.vue'))

const navIcons: Record<CenterNavIconKey, any> = {
  dashboard: DataAnalysis,
  database: Connection,
  organizations: OfficeBuilding,
  imports: Files,
  logs: Clock,
  profile: UserIcon
}

defineProps<{
  page: string
  line: BusinessLine
  title: string
  me: any
  userInitial: string
  global: boolean
  manage: boolean
  orgs: any[]
  groupList: any[]
  imports: any[]
  distributionBatches: any[]
  exportBatches: any[]
  downloadingExportId: number
  file?: File
  pickerVersion: number
  loading: boolean
  busy: boolean
  error: string
  lastUpdated: string
  currentImport: any
  importProgressError: string
  historyTab: string
  dashboardPreset?: { day?: string; detail?: string }
  dashboardKey: number
  quarkConfirmationId: number
  quarkConfirmCount: number | null
  centerNavGroups: CenterNavGroup[]
}>()

const compact = defineModel<boolean>('compact', { default: false })
const historyStatus = defineModel<string>('historyStatus', { default: 'ACCEPTED' })
const quarkDashboardOrg = defineModel<number>('quarkDashboardOrg', { default: 0 })
const sourceOrg = defineModel<number | undefined>('sourceOrg')

const emit = defineEmits<{
  go: [page: string]
  openHistory: [tab: string]
  navigatePreset: [page: string, preset: NavPreset]
  distributionSynced: [payload?: { distributeDate?: string }]
  refreshPage: []
  signOut: []
  loaded: []
  profileUpdated: [profile: { nickname: string; real_name: string; alipay: string }]
  relogin: []
  reloadDirectory: []
  retryImport: [row: any]
  retried: [jobId: number]
  refreshCounts: []
  failures: [batchId?: number]
  closeImport: []
  downloadExport: [row: any]
  pick: [event: Event]
  drop: [event: DragEvent]
  clear: []
  upload: []
}>()

const rowsOpen = ref(false)
const rowsDialogMounted = ref(false)
const rowsDialog = ref<{ open: (batch: any) => void } | null>(null)
const pendingRowsBatch = ref<any>(null)
function showRows(batch: any) {
  pendingRowsBatch.value = batch
  rowsDialogMounted.value = true
  if (rowsDialog.value) {
    pendingRowsBatch.value = null
    rowsDialog.value.open(batch)
  }
}
watch(rowsDialog, (dlg) => {
  if (dlg && pendingRowsBatch.value) {
    const batch = pendingRowsBatch.value
    pendingRowsBatch.value = null
    dlg.open(batch)
  }
})

const childView = ref<{ refresh?: (silent?: boolean) => Promise<void> } | null>(null)
defineExpose({ refresh: (silent?: boolean) => childView.value?.refresh?.(silent) })
</script>

<template>
  <div class="lg-center-shell">
    <aside class="lg-sidebar glass-panel" aria-label="个人中心导航">
      <div class="lg-sidebar-top">
        <button
          type="button"
          class="btn-back-accent lg-sidebar-back-btn"
          @click="emit('go', homePageOf(line))"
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
          返回工作台
        </button>
      </div>

      <nav class="lg-sidebar-nav">
        <div v-for="group in centerNavGroups" :key="group.title">
          <div class="lg-sidebar-group-title">{{ group.title }}</div>
          <button
            v-for="item in group.items"
            :key="item.id"
            type="button"
            class="lg-side-item"
            :class="{ active: item.active }"
            :aria-current="item.active ? 'page' : undefined"
            @click="item.onClick()"
          >
            <span class="lg-side-item-inner">
              <el-icon :size="16"><component :is="navIcons[item.iconKey]" /></el-icon>
              <span>{{ item.label }}</span>
            </span>
            <span
              v-if="
                item.id === 'logs' && typeof quarkConfirmCount === 'number' && quarkConfirmCount > 0
              "
              class="track-count"
            >
              {{ quarkConfirmCount }}
            </span>
          </button>
        </div>
      </nav>

      <div class="lg-sidebar-footer">
        <div class="lg-sidebar-identity">
          <span class="lg-user-avatar" aria-hidden="true">{{ userInitial }}</span>
          <div class="lg-sidebar-identity-copy">
            <b>{{ me.nickname || me.username }}</b>
            <span>{{ me.org_name }} · {{ roleNames[me.role] }}</span>
          </div>
        </div>
        <button type="button" class="btn-danger-soft" style="width: 100%" @click="emit('signOut')">
          <svg
            width="16"
            height="16"
            viewBox="0 0 24 24"
            fill="none"
            stroke="currentColor"
            stroke-width="2"
            stroke-linecap="round"
            stroke-linejoin="round"
            aria-hidden="true"
          >
            <path d="M9 21H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h4" />
            <polyline points="16 17 21 12 16 7" />
            <line x1="21" y1="12" x2="9" y2="12" />
          </svg>
          退出登录
        </button>
      </div>
    </aside>

    <main
      class="lg-center-main content"
      :class="{
        'dashboard-content': page === 'dashboard',
        'management-content': ['organizations', 'groups', 'users'].includes(page),
        'settings-content': page === 'settings',
        'history-hub-content': ['history', 'settings'].includes(page)
      }"
      :aria-busy="loading"
    >
      <header
        v-if="page === 'dashboard' || page === 'quark-dashboard'"
        class="lg-center-topbar glass-panel"
      >
        <div class="glass-track" role="tablist" aria-label="看板切换">
          <button
            type="button"
            class="track-item"
            :class="{ active: page === 'dashboard' }"
            @click="emit('go', 'dashboard')"
          >
            账号提报看板
          </button>
          <button
            type="button"
            class="track-item"
            :class="{ active: page === 'quark-dashboard' }"
            @click="emit('go', 'quark-dashboard')"
          >
            夸克授权看板
          </button>
        </div>
        <div class="lg-center-topbar-right">
          <small v-if="lastUpdated" style="font-size: 12.5px; color: #64748b"
            >更新于 {{ lastUpdated }}</small
          >
        </div>
      </header>

      <header
        v-else-if="page === 'history' || page === 'settings' || page === 'supplier'"
        class="lg-center-topbar glass-panel"
      >
        <div
          v-if="global && page !== 'supplier'"
          class="glass-track"
          role="tablist"
          aria-label="数据库功能"
        >
          <button
            v-if="me.can_import"
            type="button"
            class="track-item"
            :class="{ active: page === 'history' && historyTab === 'records' }"
            @click="emit('openHistory', 'records')"
          >
            历史查重库
          </button>
          <button
            v-if="me.can_import"
            type="button"
            class="track-item"
            :class="{ active: page === 'history' && historyTab === 'upload' }"
            @click="emit('openHistory', 'upload')"
          >
            历史导入
          </button>
          <button
            v-if="me.can_import"
            type="button"
            class="track-item"
            :class="{ active: page === 'history' && historyTab === 'dedup-check' }"
            @click="emit('openHistory', 'dedup-check')"
          >
            批量查重（不入库）
          </button>
          <button
            type="button"
            class="track-item"
            :class="{ active: page === 'history' && historyTab === 'distribution' }"
            @click="emit('openHistory', 'distribution')"
          >
            账号评级校准
          </button>
          <button
            v-if="me.role === 'SUPER_ADMIN'"
            type="button"
            class="track-item"
            :class="{ active: page === 'settings' }"
            @click="emit('go', 'settings')"
          >
            准入规则设置
          </button>
          <button
            v-if="global"
            type="button"
            class="track-item"
            :class="{ active: page === 'history' && historyTab === 'quark-library' }"
            @click="emit('openHistory', 'quark-library')"
          >
            夸克授权库
          </button>
        </div>
        <h2 v-else class="lg-center-topbar-title">{{ title }}</h2>
        <div class="lg-center-topbar-right">
          <button type="button" class="btn-glass" :disabled="loading" @click="emit('refreshPage')">
            <el-icon><Refresh /></el-icon>
            刷新
          </button>
        </div>
      </header>

      <header v-else-if="adminManagePages.includes(page)" class="lg-center-topbar glass-panel">
        <div class="glass-track" role="tablist" aria-label="组织与成员">
          <button
            v-if="manage"
            type="button"
            class="track-item"
            :class="{ active: page === 'organizations' }"
            @click="emit('go', 'organizations')"
          >
            {{ global ? '组号与机构树' : '本机构详情' }}
          </button>
          <button
            v-if="manage"
            type="button"
            class="track-item"
            :class="{ active: page === 'users' }"
            @click="emit('go', 'users')"
          >
            用户与权限管理
          </button>
        </div>
        <div class="lg-center-topbar-right">
          <button type="button" class="btn-glass" :disabled="loading" @click="emit('refreshPage')">
            <el-icon><Refresh /></el-icon>
            刷新
          </button>
        </div>
      </header>

      <header
        v-else-if="['imports', 'review-logs', 'exports'].includes(page)"
        class="lg-center-topbar glass-panel"
      >
        <div class="glass-track" role="tablist" aria-label="导入导出与审核">
          <button
            type="button"
            class="track-item"
            :class="{ active: page === 'imports' }"
            @click="emit('go', 'imports')"
          >
            导入批次记录
          </button>
          <button
            type="button"
            class="track-item"
            :class="{ active: page === 'review-logs' }"
            @click="emit('go', 'review-logs')"
          >
            终审审核记录
          </button>
          <button
            v-if="global"
            type="button"
            class="track-item"
            :class="{ active: page === 'exports' }"
            @click="emit('go', 'exports')"
          >
            客户交付导出
          </button>
        </div>
        <div class="lg-center-topbar-right">
          <button type="button" class="btn-glass" :disabled="loading" @click="emit('refreshPage')">
            <el-icon><Refresh /></el-icon>
            刷新
          </button>
        </div>
      </header>

      <header
        v-else-if="page === 'logs' || page === 'quark-batches'"
        class="lg-center-topbar glass-panel"
      >
        <div class="glass-track" role="tablist" aria-label="操作日志与夸克登记记录">
          <button
            v-if="manage"
            type="button"
            class="track-item"
            :class="{ active: page === 'logs' }"
            @click="emit('go', 'logs')"
          >
            操作记录
          </button>
          <button
            type="button"
            class="track-item"
            :class="{ active: page === 'quark-batches' }"
            @click="emit('go', 'quark-batches')"
          >
            夸克登记记录
            <span
              v-if="typeof quarkConfirmCount === 'number' && quarkConfirmCount > 0"
              class="track-count"
            >
              {{ quarkConfirmCount }}
            </span>
          </button>
        </div>
        <div class="lg-center-topbar-right">
          <button type="button" class="btn-glass" :disabled="loading" @click="emit('refreshPage')">
            <el-icon><Refresh /></el-icon>
            刷新
          </button>
        </div>
      </header>

      <header v-else class="lg-center-topbar glass-panel">
        <h2 class="lg-center-topbar-title">{{ title }}</h2>
        <div class="lg-center-topbar-right">
          <small v-if="lastUpdated" style="font-size: 12.5px; color: #64748b"
            >更新于 {{ lastUpdated }}</small
          >
          <button
            v-if="page !== 'profile'"
            type="button"
            class="btn-glass"
            :disabled="loading"
            @click="emit('refreshPage')"
          >
            <el-icon><Refresh /></el-icon>
            刷新
          </button>
        </div>
      </header>

      <InlineImportBanner
        v-if="currentImport && ['supplier', 'history'].includes(page)"
        :item="currentImport"
        :progress-error="importProgressError"
        :busy="busy"
        :supplier-hint="currentImport.kind === 'SUPPLIER' || page === 'supplier'"
        @failures="emit('failures', $event)"
        @close="emit('closeImport')"
      />

      <el-alert
        v-if="error && !rowsOpen"
        :title="error"
        type="error"
        :closable="false"
        class="error-alert"
      />

      <ProfileView
        v-if="page === 'profile'"
        :me="me"
        @updated="emit('profileUpdated', $event)"
        @relogin="emit('relogin')"
      />

      <DashboardView
        v-if="page === 'dashboard'"
        :key="`${me.id}-${dashboardKey}`"
        ref="childView"
        :global="global"
        :organizations="orgs"
        :preset="dashboardPreset"
        @navigate="(target, preset) => emit('navigatePreset', target, preset)"
        @loaded="emit('loaded')"
      />

      <QuarkDashboardView
        v-if="page === 'quark-dashboard'"
        :key="me.id"
        ref="childView"
        v-model:org-id="quarkDashboardOrg"
        :global="global"
        :organizations="orgs"
        @navigate="(target, preset) => emit('navigatePreset', target, preset)"
        @loaded="emit('loaded')"
      />

      <DistributionPanel
        v-if="page === 'history' && historyTab === 'distribution'"
        @synced="emit('distributionSynced', $event)"
      />

      <HistoryRecordsView
        v-if="page === 'history' && historyTab === 'records'"
        :key="me.id"
        ref="childView"
        v-model:status="historyStatus"
        @loaded="emit('loaded')"
      />

      <DedupCheckView v-if="global && page === 'history' && historyTab === 'dedup-check'" />

      <QuarkLibraryView
        v-if="global && page === 'history' && historyTab === 'quark-library'"
        :key="me.id"
        ref="childView"
        @loaded="emit('loaded')"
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
        @pick="emit('pick', $event)"
        @drop="emit('drop', $event)"
        @clear="emit('clear')"
        @upload="emit('upload')"
        @navigate="emit('go', $event)"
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
        @retry="emit('retryImport', $event)"
        @rows="showRows"
        @failures="emit('failures', $event)"
        @download-export="emit('downloadExport', $event)"
      />

      <ReviewLogsView v-if="page === 'review-logs'" :user="me" :organizations="orgs" />

      <ExportsView
        v-if="page === 'exports'"
        :key="me.id"
        ref="childView"
        :organizations="orgs"
        @loaded="emit('loaded')"
      />

      <AdminView
        v-if="adminManagePages.includes(page)"
        :key="me.id"
        ref="childView"
        :page="page as any"
        :me="me"
        :orgs="orgs"
        :group-list="groupList"
        @changed="emit('reloadDirectory')"
        @relogin="emit('relogin')"
        @loaded="emit('loaded')"
      />

      <ImportTemplatesView
        v-if="page === 'import-templates' && global && me.org_kind === 'BEIKE'"
        :key="me.id"
        ref="childView"
        @loaded="emit('loaded')"
      />

      <SettingsView
        v-if="page === 'settings'"
        :key="me.id"
        ref="childView"
        @loaded="emit('loaded')"
      />

      <LogsView v-if="page === 'logs'" :key="me.id" ref="childView" @loaded="emit('loaded')" />

      <QuarkBatchesView
        v-if="page === 'quark-batches'"
        :key="me.id"
        ref="childView"
        :global="global"
        :confirmation-id="quarkConfirmationId"
        @retried="emit('retried', $event)"
        @resolved="emit('refreshCounts')"
        @navigate="(target, preset) => emit('navigatePreset', target, preset)"
        @loaded="emit('loaded')"
      />
    </main>

    <ImportRowsDialog
      v-if="rowsDialogMounted"
      ref="rowsDialog"
      v-model="rowsOpen"
      :orgs="orgs"
      :global="global"
      :busy="busy"
      @failures="emit('failures', $event)"
    />
  </div>
</template>
