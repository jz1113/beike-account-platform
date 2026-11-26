<script setup lang="ts">
import { defineAsyncComponent, ref, watch } from 'vue'
import AccountsView from '../../views/AccountsView.vue'
import InlineImportBanner from '../InlineImportBanner.vue'
import { homePageOf, type BusinessLine } from '../../composables/useWorkspaceRoutes'
import { roleNames } from '../../constants/labels'
import type { AccountViewFilter, NavPreset } from '../../types/navigation'
import type { QuarkFilters, QuarkUploadReceipt as QuarkReceiptModel } from '../../types/quark'

// 非首屏业务线与提报弹窗采用异步按需加载，避免 ElDialog / ElProgress 等组件进入首屏 chunk。
const QuarkWorkspaceContainer = defineAsyncComponent(() => import('./QuarkWorkspaceContainer.vue'))
const HighValueView = defineAsyncComponent(() => import('../../views/HighValueView.vue'))
const BatchUploadDialog = defineAsyncComponent(() => import('../BatchUploadDialog.vue'))
const SingleSubmitDialog = defineAsyncComponent(() => import('../SingleSubmitDialog.vue'))

defineProps<{
  page: string
  line: BusinessLine
  isQuarkPage: boolean
  quarkForm?: 'batch' | 'customer'
  me: any
  userInitial: string
  global: boolean
  canRegister: boolean
  orgs: any[]
  supplierOrgs: any[]
  loading: boolean
  busy: boolean
  error: string
  file?: File
  pickerVersion: number
  currentImport: any
  importProgressError: string
  pendingReviewCount: number | null
  quarkPreset: { orgId: number; filters: QuarkFilters; token: number } | null
}>()

const accountViewFilter = defineModel<AccountViewFilter>('accountViewFilter', { default: 'all' })
const quarkReceipt = defineModel<QuarkReceiptModel | null>('quarkReceipt', { default: null })
const workspaceImport = defineModel<boolean>('workspaceImport', { default: false })
const singleSubmit = defineModel<boolean>('singleSubmit', { default: false })
const sourceOrg = defineModel<number | undefined>('sourceOrg')
const dragging = defineModel<boolean>('dragging', { default: false })

const emit = defineEmits<{
  go: [page: string]
  switchLine: [next: BusinessLine]
  navigatePreset: [page: string, preset: NavPreset]
  loaded: []
  openBatch: []
  refreshCounts: []
  refreshPage: []
  receipt: [result: QuarkReceiptModel]
  failures: [batchId?: number]
  closeImport: []
  pick: [event: Event]
  drop: [event: DragEvent]
  clear: []
  upload: []
  singleSubmitted: [result: { id: number }]
}>()

// 仅在首次触发打开弹窗时挂载异步组件，关闭动画结束后保留实例避免重复拉取 chunk。
const batchDialogMounted = ref(false)
const singleDialogMounted = ref(false)
watch(
  workspaceImport,
  (open) => {
    if (open) batchDialogMounted.value = true
  },
  { immediate: true }
)
watch(
  singleSubmit,
  (open) => {
    if (open) singleDialogMounted.value = true
  },
  { immediate: true }
)

const childView = ref<{ refresh?: (silent?: boolean) => Promise<void> } | null>(null)
defineExpose({ refresh: (silent?: boolean) => childView.value?.refresh?.(silent) })
</script>

<template>
  <div class="lg-front-wrap">
    <header class="lg-front-header">
      <button type="button" class="lg-brand-btn" @click="emit('go', homePageOf(line))">
        <img src="/app_logo.png?v=20261007" alt="贝壳新媒体平台" />
        <span>贝壳新媒体平台</span>
      </button>

      <div class="mode-switch-track" role="tablist" aria-label="业务模式切换">
        <button
          type="button"
          role="tab"
          class="mode-switch-btn"
          :class="{ active: line === 'submit' }"
          :aria-selected="line === 'submit'"
          @click="emit('switchLine', 'submit')"
        >
          账号提报
        </button>
        <button
          type="button"
          role="tab"
          class="mode-switch-btn"
          :class="{ active: line === 'quark' }"
          :aria-selected="line === 'quark'"
          @click="emit('switchLine', 'quark')"
        >
          夸克授权
        </button>
        <button
          type="button"
          role="tab"
          class="mode-switch-btn"
          :class="{ active: line === 'highvalue' }"
          :aria-selected="line === 'highvalue'"
          @click="emit('switchLine', 'highvalue')"
        >
          高价值账号管理
        </button>
      </div>

      <button
        type="button"
        class="lg-user-capsule"
        title="进入个人中心（数据看板）"
        @click="emit('go', 'dashboard')"
      >
        <span class="lg-user-avatar" aria-hidden="true">{{ userInitial }}</span>
        <span class="lg-user-meta">
          <strong>{{ me.nickname || me.username }}</strong>
          <span class="lg-user-role-tag">{{ roleNames[me.role] }}</span>
        </span>
      </button>
    </header>

    <main class="main" :aria-busy="loading">
      <InlineImportBanner
        v-if="currentImport && page === 'accounts'"
        :item="currentImport"
        :progress-error="importProgressError"
        :busy="busy"
        :supplier-hint="currentImport.kind === 'SUPPLIER'"
        @failures="emit('failures', $event)"
        @close="emit('closeImport')"
      />

      <el-alert
        v-if="error && !workspaceImport"
        :title="error"
        type="error"
        :closable="false"
        class="error-alert"
      />

      <AccountsView
        v-if="page === 'accounts'"
        :key="me.id"
        ref="childView"
        v-model:filter="accountViewFilter"
        :global="global"
        :orgs="orgs"
        :can-import="!!me.can_import"
        :can-review="global"
        :pending-review-count="pendingReviewCount"
        @loaded="emit('loaded')"
        @open-single="singleSubmit = true"
        @open-batch="emit('openBatch')"
        @open-review="emit('go', 'reviews')"
        @refresh-counts="emit('refreshCounts')"
      />

      <QuarkWorkspaceContainer
        v-if="isQuarkPage"
        ref="childView"
        v-model:receipt="quarkReceipt"
        :page="page"
        :quark-form="quarkForm"
        :me="me"
        :orgs="orgs"
        :global="global"
        :can-register="canRegister"
        :quark-preset="quarkPreset"
        @navigate="emit('go', $event)"
        @navigate-preset="(target, preset) => emit('navigatePreset', target, preset)"
        @completed="
          () => {
            emit('refreshPage')
            emit('refreshCounts')
          }
        "
        @receipt="emit('receipt', $event)"
        @loaded="emit('loaded')"
      />

      <HighValueView
        v-if="page === 'high-value'"
        :key="me.id"
        ref="childView"
        :global="global"
        :organizations="orgs"
        @loaded="emit('loaded')"
      />
    </main>

    <BatchUploadDialog
      v-if="batchDialogMounted"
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
      @pick="emit('pick', $event)"
      @drop="emit('drop', $event)"
      @clear="emit('clear')"
      @upload="emit('upload')"
    />

    <SingleSubmitDialog
      v-if="singleDialogMounted"
      v-model="singleSubmit"
      :global="global"
      :orgs="supplierOrgs"
      :org-id="me.org_id"
      @submitted="emit('singleSubmitted', $event)"
    />
  </div>
</template>
