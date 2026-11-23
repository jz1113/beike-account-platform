<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { ElDialog } from 'element-plus/es/components/dialog/index'
import { ElDrawer } from 'element-plus/es/components/drawer/index'
import { ElSelect, ElOption } from 'element-plus/es/components/select/index'
import { ElTimeline, ElTimelineItem } from 'element-plus/es/components/timeline/index'
import 'element-plus/es/components/dialog/style/css'
import 'element-plus/es/components/drawer/style/css'
import 'element-plus/es/components/select/style/css'
import 'element-plus/es/components/timeline/style/css'
import 'element-plus/es/components/timeline-item/style/css'
import { Document, Download, Search, Upload } from '@element-plus/icons-vue'
import { ElMessage, ElMessageBox } from '../plugins/element'
import { api, download } from '../api'
import { count } from '../utils/format'
import { copyText } from '../utils/clipboard'
import { aliasOrgName, allOrgsLabel } from '../utils/orgAlias'
import WorkspaceLoading from '../components/WorkspaceLoading.vue'
import WorkspaceEmptyState from '../components/WorkspaceEmptyState.vue'

interface HighValueAccount {
  id: number
  platform: string
  nickname: string
  homepage: string
  url_key: string
  external_id: string
  assigned_org_id: number
  assigned_org_name: string
  assigned_at: string
  created_at: string
  updated_at: string
  note: string
}

interface HighValueImportReceipt {
  batch_id: number
  total: number
  created: number
  updated: number
  rejected: number
  exceptions: Array<{
    row_no: number
    nickname: string
    homepage: string
    reason: string
  }>
}

const props = defineProps<{
  global: boolean
  organizations: any[]
}>()

const emit = defineEmits<{
  loaded: []
}>()

const items = ref<HighValueAccount[]>([])
const total = ref(0)
const summary = ref<{ total: number; unassigned?: number; assigned?: number }>({ total: 0 })
const loading = ref(false)
const loadFailed = ref(false)
const pageSize = ref(24)
const after = ref(0)
const trail = ref<number[]>([])

const statusFilter = ref<'' | 'unassigned' | 'assigned'>('')
const orgFilter = ref(0)
const platformFilter = ref('')
const q = ref('')

const selectedIds = ref<number[]>([])
const bulkTargetOrgId = ref<number | undefined>()
const batchActionBusy = ref(false)

// 导入弹窗
const importOpen = ref(false)
const importMode = ref<'text' | 'file'>('text')
const importText = ref('')
const importNote = ref('')
const importFile = ref<File>()
const importDragging = ref(false)
const importing = ref(false)
const templateBusy = ref(false)
const importError = ref('')
const importReceipt = ref<HighValueImportReceipt | null>(null)
const fileInputRef = ref<HTMLInputElement>()

// 单条 / 批量下发改派弹窗
const assignOpen = ref(false)
const assignTargetIds = ref<number[]>([])
const assignOrgId = ref<number | undefined>()
const assignNote = ref('')
const assignSaving = ref(false)
const assignSourceLabel = ref('')

// 流转记录抽屉
const detailOpen = ref(false)
const detailItem = ref<HighValueAccount | null>(null)
const detailEvents = ref<any[]>([])
const detailLoading = ref(false)

// 历史导入批次弹窗
const batchesOpen = ref(false)
const batchesLoading = ref(false)
const batches = ref<any[]>([])

const suppliers = computed(() =>
  props.organizations.filter((org) => org.kind === 'SUPPLIER' && org.active)
)

const filtered = computed(
  () =>
    !!(
      q.value.trim() ||
      platformFilter.value ||
      (props.global && (statusFilter.value || orgFilter.value))
    )
)

const hasNext = computed(() => items.value.length === pageSize.value)
const showPager = computed(() => trail.value.length > 0 || hasNext.value)

const currentPageAllSelected = computed(
  () => items.value.length > 0 && items.value.every((row) => selectedIds.value.includes(row.id))
)

const selectedRowsSummary = computed(() => {
  const chosen = items.value.filter((row) => selectedIds.value.includes(row.id))
  return {
    total: selectedIds.value.length,
    assignedCount: chosen.filter((row) => row.assigned_org_id > 0).length
  }
})

function accountInitial(name?: string) {
  return (String(name || '').trim() || '高').slice(0, 1)
}

function queryParams(cursor: number) {
  const params = new URLSearchParams({ limit: String(pageSize.value) })
  if (platformFilter.value) params.set('platform', platformFilter.value)
  if (props.global && statusFilter.value) params.set('status', statusFilter.value)
  if (props.global && orgFilter.value) params.set('org_id', String(orgFilter.value))
  if (q.value.trim()) params.set('q', q.value.trim())
  if (cursor > 0) params.set('after', String(cursor))
  return params
}

let seq = 0
async function load(silent = false) {
  const request = ++seq
  if (!silent) loading.value = true
  loadFailed.value = false
  try {
    const res = await api('/high-value/accounts?' + queryParams(after.value).toString())
    if (request !== seq) return
    items.value = res.items || []
    total.value = Number(res.total || 0)
    summary.value = res.summary || { total: 0 }
    selectedIds.value = []
    emit('loaded')
  } catch (e) {
    if (request !== seq) return
    loadFailed.value = true
    ElMessage.error((e as Error).message)
  } finally {
    if (request === seq) loading.value = false
  }
}

function search() {
  trail.value = []
  after.value = 0
  void load()
}

function resetFilters() {
  statusFilter.value = ''
  orgFilter.value = 0
  platformFilter.value = ''
  q.value = ''
  search()
}

function selectStatus(status: '' | 'unassigned' | 'assigned') {
  statusFilter.value = status
  search()
}

function nextPage() {
  const last = items.value[items.value.length - 1]
  if (!last) return
  trail.value.push(after.value)
  after.value = last.id
  void load()
}

function prevPage() {
  after.value = trail.value.pop() || 0
  void load()
}

function toggleSelectAll(event: Event) {
  const checked = (event.target as HTMLInputElement).checked
  if (checked) {
    selectedIds.value = items.value.map((row) => row.id)
  } else {
    selectedIds.value = []
  }
}

function toggleRow(id: number) {
  if (selectedIds.value.includes(id)) {
    selectedIds.value = selectedIds.value.filter((item) => item !== id)
  } else {
    selectedIds.value = [...selectedIds.value, id]
  }
}

function openImportModal() {
  importError.value = ''
  importReceipt.value = null
  importOpen.value = true
}

function pickImportFile(file?: File) {
  importError.value = ''
  if (!file) return
  const lower = file.name.toLowerCase()
  if (!lower.endsWith('.xlsx') && !lower.endsWith('.csv')) {
    importError.value = '请上传 .xlsx 或 .csv 文件'
    return
  }
  if (file.size > 50 * 1024 * 1024) {
    importError.value = '文件不能超过 50MB'
    return
  }
  importFile.value = file
}

function onFileChange(event: Event) {
  const input = event.target as HTMLInputElement
  const chosen = input.files?.[0]
  input.value = ''
  pickImportFile(chosen)
}

function onFileDrop(event: DragEvent) {
  importDragging.value = false
  pickImportFile(event.dataTransfer?.files?.[0])
}

async function downloadTemplate() {
  if (templateBusy.value) return
  templateBusy.value = true
  try {
    await download('/high-value/template.xlsx', '高价值账号导入模板.xlsx')
  } catch (e) {
    ElMessage.error((e as Error).message)
  } finally {
    templateBusy.value = false
  }
}

async function submitImport() {
  if (importing.value) return
  importError.value = ''
  importReceipt.value = null
  if (importMode.value === 'text' && !importText.value.trim()) {
    importError.value = '请按“昵称,链接”格式粘贴至少一行数据'
    return
  }
  if (importMode.value === 'file' && !importFile.value) {
    importError.value = '请选择 .xlsx 或 .csv 文件'
    return
  }
  importing.value = true
  try {
    let res: HighValueImportReceipt
    if (importMode.value === 'text') {
      res = await api(
        '/high-value/import',
        'POST',
        {
          text: importText.value,
          note: importNote.value.trim()
        },
        undefined,
        180_000
      )
    } else {
      const form = new FormData()
      form.append('file', importFile.value as File)
      if (importNote.value.trim()) form.append('note', importNote.value.trim())
      res = await api('/high-value/import', 'POST', form, undefined, 180_000)
    }
    importReceipt.value = res
    if (res.created > 0 || res.updated > 0) {
      if (importMode.value === 'text') importText.value = ''
      else importFile.value = undefined
      void load(true)
    }
    ElMessage.success(
      `导入完成：新增 ${res.created} 条，更新 ${res.updated} 条，跳过异常 ${res.rejected} 条`
    )
  } catch (e) {
    importError.value = (e as Error).message
  } finally {
    importing.value = false
  }
}

async function downloadBatchExceptions(batchId: number) {
  try {
    await download(
      `/high-value/batches/${batchId}/exceptions.xlsx`,
      `高价值导入异常-${batchId}.xlsx`
    )
  } catch (e) {
    ElMessage.error((e as Error).message)
  }
}

async function exportExcel() {
  const params = queryParams(0)
  params.delete('limit')
  params.delete('after')
  const suffix = params.toString() ? '?' + params.toString() : ''
  try {
    await download('/high-value/accounts.xlsx' + suffix, '高价值账号清单.xlsx')
  } catch (e) {
    ElMessage.error((e as Error).message)
  }
}

function openAssignDialog(rows: HighValueAccount[]) {
  if (!props.global || rows.length === 0) return
  assignTargetIds.value = rows.map((row) => row.id)
  assignNote.value = ''
  if (rows.length === 1) {
    const row = rows[0]
    assignOrgId.value = undefined
    assignSourceLabel.value = row.assigned_org_id
      ? `账号「${row.nickname}」当前已下发给「${row.assigned_org_name}」，重新下发将自动从原供应商收回并改派。`
      : `将账号「${row.nickname}」下发给指定供应商`
  } else {
    assignOrgId.value = bulkTargetOrgId.value
    assignSourceLabel.value = `将批量对选中的 ${rows.length} 个高价值账号执行下发或改派操作`
  }
  assignOpen.value = true
}

async function submitAssign() {
  if (!assignOrgId.value) {
    ElMessage.warning('请选择目标供应商机构')
    return
  }
  if (assignSaving.value) return
  assignSaving.value = true
  try {
    const res = await api('/high-value/assign', 'POST', {
      ids: assignTargetIds.value,
      org_id: assignOrgId.value,
      note: assignNote.value.trim()
    })
    assignOpen.value = false
    ElMessage.success(`已成功下发/改派 ${res.affected} 条高价值账号到「${res.target_org_name}」`)
    await load(true)
  } catch (e) {
    ElMessage.error((e as Error).message)
  } finally {
    assignSaving.value = false
  }
}

async function runBulkAssign() {
  if (!bulkTargetOrgId.value) {
    ElMessage.warning('请先选择目标供应商')
    return
  }
  if (!selectedIds.value.length || batchActionBusy.value) return
  const target = suppliers.value.find((org) => org.id === bulkTargetOrgId.value)
  try {
    const hasAssigned = selectedRowsSummary.value.assignedCount > 0
    await ElMessageBox.confirm(
      hasAssigned
        ? `选中的 ${selectedIds.value.length} 个账号中有 ${selectedRowsSummary.value.assignedCount} 个已下发其他供应商。确定统一下发/改派给「${target?.name || '选中供应商'}」吗？`
        : `确定将选中的 ${selectedIds.value.length} 个高价值账号下发给「${target?.name || '选中供应商'}」吗？`,
      '确认下发高价值账号',
      { confirmButtonText: '确认下发', cancelButtonText: '取消', closeOnClickModal: false }
    )
  } catch {
    return
  }
  batchActionBusy.value = true
  try {
    const res = await api('/high-value/assign', 'POST', {
      ids: selectedIds.value,
      org_id: bulkTargetOrgId.value,
      note: ''
    })
    ElMessage.success(`已处理 ${res.affected} 条高价值账号（未变更 ${res.unchanged} 条）`)
    await load(true)
  } catch (e) {
    ElMessage.error((e as Error).message)
  } finally {
    batchActionBusy.value = false
  }
}

async function reclaimRows(rows: HighValueAccount[]) {
  if (!props.global || rows.length === 0 || batchActionBusy.value) return
  const desc =
    rows.length === 1
      ? `确定从「${rows[0].assigned_org_name}」收回高价值账号「${rows[0].nickname}」吗？收回后该供应商将立即无法看到该账号。`
      : `确定从原供应商收回选中的 ${rows.length} 个高价值账号吗？收回后原供应商将立即无法查看，您可随后重新下发给其他供应商。`
  try {
    await ElMessageBox.confirm(desc, '确认收回高价值账号', {
      confirmButtonText: '确认收回',
      cancelButtonText: '取消',
      type: 'warning',
      closeOnClickModal: false
    })
  } catch {
    return
  }
  batchActionBusy.value = true
  try {
    const res = await api('/high-value/reclaim', 'POST', {
      ids: rows.map((row) => row.id),
      note: ''
    })
    ElMessage.success(`已收回 ${res.affected} 个高价值账号至专用数据库`)
    await load(true)
  } catch (e) {
    ElMessage.error((e as Error).message)
  } finally {
    batchActionBusy.value = false
  }
}

async function deleteAccount(row: HighValueAccount) {
  try {
    await ElMessageBox.confirm(
      `确定从高价值账号专用数据库中移除「${row.nickname}」吗？`,
      '删除高价值账号',
      {
        confirmButtonText: '确定删除',
        cancelButtonText: '取消',
        type: 'warning',
        closeOnClickModal: false
      }
    )
  } catch {
    return
  }
  try {
    await api(`/high-value/accounts/${row.id}`, 'DELETE')
    ElMessage.success('已移除该高价值账号')
    await load(true)
  } catch (e) {
    ElMessage.error((e as Error).message)
  }
}

async function openDetail(row: HighValueAccount) {
  detailItem.value = row
  detailEvents.value = []
  detailOpen.value = true
  if (!props.global) return
  detailLoading.value = true
  try {
    const res = await api(`/high-value/accounts/${row.id}/events`)
    detailEvents.value = res.items || []
  } catch (e) {
    ElMessage.error((e as Error).message)
  } finally {
    detailLoading.value = false
  }
}

async function openBatches() {
  batchesOpen.value = true
  batchesLoading.value = true
  try {
    const res = await api('/high-value/batches')
    batches.value = res.items || []
  } catch (e) {
    ElMessage.error((e as Error).message)
  } finally {
    batchesLoading.value = false
  }
}

function eventDetailText(ev: any) {
  const parts: string[] = []
  if (ev.from_org_name && ev.to_org_name) {
    parts.push(`${ev.from_org_name} → ${ev.to_org_name}`)
  } else if (ev.to_org_name) {
    parts.push(`下发给：${ev.to_org_name}`)
  } else if (ev.from_org_name) {
    parts.push(`从「${ev.from_org_name}」收回`)
  }
  if (ev.note) parts.push(`备注：${ev.note}`)
  if (ev.actor_name) parts.push(`操作人：${ev.actor_name}`)
  return parts.join(' · ')
}

onMounted(() => {
  void load()
})

defineExpose({ refresh: (silent?: boolean) => load(silent) })
</script>

<template>
  <section class="glass-panel lg-toolbar-panel" aria-label="高价值账号管理筛选与操作">
    <div class="lg-toolbar-row">
      <div v-if="global" class="glass-track" role="tablist" aria-label="高价值账号分配状态">
        <button
          type="button"
          role="tab"
          class="track-item"
          :class="{ active: statusFilter === '' }"
          :aria-selected="statusFilter === ''"
          @click="selectStatus('')"
        >
          <span>全部高价值库</span>
          <span class="track-count">{{ count(summary.total || 0) }}</span>
        </button>
        <button
          type="button"
          role="tab"
          class="track-item"
          :class="{ active: statusFilter === 'unassigned' }"
          :aria-selected="statusFilter === 'unassigned'"
          @click="selectStatus('unassigned')"
        >
          <span>待下发池</span>
          <span class="track-count">{{ count(summary.unassigned || 0) }}</span>
        </button>
        <button
          type="button"
          role="tab"
          class="track-item"
          :class="{ active: statusFilter === 'assigned' }"
          :aria-selected="statusFilter === 'assigned'"
          @click="selectStatus('assigned')"
        >
          <span>已下发供应商</span>
          <span class="track-count">{{ count(summary.assigned || 0) }}</span>
        </button>
      </div>
      <div v-else class="hv-supplier-pill">
        <span>已分配给本机构的高价值账号</span>
        <strong>{{ count(summary.total || 0) }}</strong>
      </div>

      <div class="lg-action-group">
        <button
          type="button"
          :class="global ? 'btn-beike-green' : 'btn-supplier-white'"
          @click="exportExcel"
        >
          <el-icon><Download /></el-icon>
          {{ global ? '导出清单' : '导出 Excel' }}
        </button>
        <button v-if="global" type="button" class="btn-beike-green" @click="openBatches">
          导入记录
        </button>
        <button v-if="global" type="button" class="btn-beike-green" @click="openImportModal">
          <el-icon><Upload /></el-icon>
          导入高价值账号
        </button>
      </div>
    </div>

    <div class="lg-filter-row">
      <el-input
        v-model="q"
        style="width: min(260px, 100%)"
        clearable
        :prefix-icon="Search"
        placeholder="搜索达人昵称、主页链接或外站 ID"
        aria-label="搜索高价值账号"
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
        v-model="platformFilter"
        style="width: 130px"
        aria-label="平台筛选"
        @change="search"
      >
        <el-option label="全部平台" value="" />
        <el-option label="抖音" value="抖音" />
        <el-option label="小红书" value="小红书" />
        <el-option label="B站" value="B站" />
      </el-select>

      <el-select
        v-if="global"
        v-model="orgFilter"
        style="width: 160px"
        aria-label="目标供应商筛选"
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
            共 <b class="num-tab">{{ count(total) }}</b> 个高价值账号 · 本页 {{ items.length }} 个
          </template>
        </span>
        <el-select v-model="pageSize" style="width: 96px" aria-label="每页显示" @change="search">
          <el-option v-for="n in [12, 24, 48, 100]" :key="n" :label="n + ' 个/页'" :value="n" />
        </el-select>
      </div>
    </div>

    <div v-if="global && selectedIds.length > 0" class="hv-bulk-bar">
      <span class="hv-bulk-count">
        已选 <strong>{{ selectedIds.length }}</strong> 个账号
      </span>
      <el-select
        v-model="bulkTargetOrgId"
        placeholder="选择要下发到的供应商"
        style="width: 180px"
        size="small"
      >
        <el-option v-for="org in suppliers" :key="org.id" :label="org.name" :value="org.id" />
      </el-select>
      <button
        type="button"
        class="btn-beike-green hv-bulk-btn"
        :disabled="batchActionBusy"
        @click="runBulkAssign"
      >
        下发 / 改派到供应商
      </button>
      <button
        v-if="selectedRowsSummary.assignedCount > 0"
        type="button"
        class="btn-beike-green-soft hv-bulk-btn"
        :disabled="batchActionBusy"
        @click="
          reclaimRows(
            items.filter((item) => selectedIds.includes(item.id) && item.assigned_org_id > 0)
          )
        "
      >
        收回选中已下发账号
      </button>
      <button type="button" class="table-text-action" @click="selectedIds = []">取消选择</button>
    </div>
  </section>

  <section class="glass-panel" style="padding: 18px" :aria-busy="loading">
    <WorkspaceLoading v-if="loading && !items.length" label="正在加载高价值账号专用数据库…" />
    <div
      v-else-if="items.length"
      class="business-table-wrap"
      tabindex="0"
      aria-label="高价值账号表格，可横向滚动"
    >
      <table class="business-table">
        <caption class="sr-only">
          高价值账号专用数据库及供应商下发归属
        </caption>
        <thead>
          <tr>
            <th v-if="global" scope="col" style="width: 42px; text-align: center">
              <input
                type="checkbox"
                :checked="currentPageAllSelected"
                aria-label="全选本页高价值账号"
                @change="toggleSelectAll"
              />
            </th>
            <th scope="col">达人 / 平台</th>
            <th scope="col">主页链接</th>
            <th v-if="global" scope="col">下发归属</th>
            <th scope="col">{{ global ? '下发 / 入库时间' : '下发时间' }}</th>
            <th scope="col">操作</th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="row in items" :key="row.id">
            <td v-if="global" style="text-align: center">
              <input
                type="checkbox"
                :checked="selectedIds.includes(row.id)"
                :aria-label="'选择' + row.nickname"
                @change="toggleRow(row.id)"
              />
            </td>
            <td>
              <div
                class="table-account hv-account-cell"
                @click="global ? openDetail(row) : undefined"
              >
                <span class="account-monogram hv-monogram" aria-hidden="true">{{
                  accountInitial(row.nickname)
                }}</span>
                <span class="account-name-stack">
                  <strong>{{ row.nickname || '未填昵称' }}</strong>
                  <small
                    >{{ row.platform }}{{ row.external_id ? ' · ' + row.external_id : '' }}</small
                  >
                </span>
              </div>
            </td>
            <td>
              <div class="hv-link-cell">
                <a
                  :href="row.homepage"
                  target="_blank"
                  rel="noopener noreferrer"
                  class="hv-link-anchor"
                >
                  {{ row.homepage }}
                </a>
                <button
                  type="button"
                  class="table-text-action"
                  @click="copyText(row.homepage, '主页链接')"
                >
                  复制
                </button>
              </div>
            </td>
            <td v-if="global">
              <span v-if="row.assigned_org_id > 0" class="table-status ok">
                已下发 · {{ row.assigned_org_name }}
              </span>
              <span v-else class="table-status wait">未下发（专用库池）</span>
            </td>
            <td class="table-date">
              <template v-if="global">
                <div>{{ row.assigned_at || row.created_at || '—' }}</div>
                <small v-if="row.assigned_at" class="table-secondary"
                  >入库 {{ row.created_at }}</small
                >
              </template>
              <template v-else>{{ row.assigned_at || '—' }}</template>
            </td>
            <td>
              <div class="row-actions-inline">
                <template v-if="global">
                  <button
                    type="button"
                    class="table-text-action beike-green"
                    @click="openAssignDialog([row])"
                  >
                    {{ row.assigned_org_id > 0 ? '改派' : '下发' }}
                  </button>
                  <button
                    v-if="row.assigned_org_id > 0"
                    type="button"
                    class="table-text-action beike-green"
                    @click="reclaimRows([row])"
                  >
                    收回
                  </button>
                  <button
                    type="button"
                    class="table-text-action beike-green"
                    @click="openDetail(row)"
                  >
                    记录
                  </button>
                  <button
                    v-if="row.assigned_org_id === 0"
                    type="button"
                    class="table-text-action beike-green"
                    @click="deleteAccount(row)"
                  >
                    删除
                  </button>
                </template>
                <template v-else>
                  <button
                    type="button"
                    class="table-text-action supplier-white"
                    @click="copyText(row.homepage, '主页链接')"
                  >
                    复制链接
                  </button>
                  <a
                    :href="row.homepage"
                    target="_blank"
                    rel="noopener noreferrer"
                    class="table-text-action supplier-white"
                  >
                    打开主页
                  </a>
                </template>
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
      高价值账号列表加载失败，请稍后重试
      <el-button link type="primary" @click="load()">重新加载</el-button>
    </div>
    <WorkspaceEmptyState
      v-else-if="!loading"
      :filtered="filtered"
      :title="
        filtered
          ? '没有匹配的高价值账号'
          : global
            ? '高价值账号专用数据库暂无记录'
            : '当前暂未分配高价值账号给您的机构'
      "
      :description="
        filtered
          ? '可以调整平台、供应商或搜索关键词后重试。'
          : global
            ? '支持复制粘贴“昵称,链接”或上传 Excel / CSV 一键入库，随后可自由下发或收回重发给供应商。'
            : '贝壳管理员将高价值账号下发给您的机构后，您将在此处看到完整清单。'
      "
    >
      <button v-if="filtered" type="button" class="btn-glass" @click="resetFilters">
        清除筛选条件
      </button>
      <button v-else-if="global" type="button" class="btn-beike-green" @click="openImportModal">
        立即导入高价值账号
      </button>
    </WorkspaceEmptyState>

    <div v-if="showPager" class="pager" style="margin-top: 14px">
      <span>第 {{ trail.length + 1 }} 页 · 每页 {{ pageSize }} 个</span>
      <el-button :disabled="!trail.length || loading" @click="search">首页</el-button>
      <el-button :disabled="!trail.length || loading" @click="prevPage">上一页</el-button>
      <el-button :disabled="!hasNext || loading" @click="nextPage">下一页</el-button>
    </div>
  </section>

  <!-- 导入高价值账号弹窗 -->
  <el-dialog
    v-model="importOpen"
    title="导入高价值账号到专用数据库"
    width="min(720px, 94vw)"
    align-center
    :close-on-click-modal="false"
    :close-on-press-escape="!importing"
    :show-close="!importing"
  >
    <div class="hv-import-tabs">
      <button
        type="button"
        class="hv-tab-btn"
        :class="{ active: importMode === 'text' }"
        :disabled="importing"
        @click="importMode = 'text'"
      >
        文本粘贴导入（昵称,链接）
      </button>
      <button
        type="button"
        class="hv-tab-btn"
        :class="{ active: importMode === 'file' }"
        :disabled="importing"
        @click="importMode = 'file'"
      >
        上传 Excel / CSV 文件
      </button>
      <button
        type="button"
        class="btn-glass"
        style="margin-left: auto; height: 32px; font-size: 12px"
        :disabled="templateBusy"
        @click="downloadTemplate"
      >
        <el-icon><Document /></el-icon>
        {{ templateBusy ? '下载中…' : '下载标准模板 (.xlsx)' }}
      </button>
    </div>

    <el-alert
      v-if="importError"
      :title="importError"
      type="error"
      :closable="false"
      show-icon
      style="margin-bottom: 14px"
    />

    <div v-if="importMode === 'text'" class="hv-import-panel">
      <p class="hv-import-tip">
        每行一条记录，格式为 <strong>昵称,链接</strong>（支持英文/中文逗号或 Excel
        复制的制表符，系统自动识别抖音/小红书/B站并清洗链接；重复导入仅更新昵称，不会影响已有下发状态）。
      </p>
      <el-input
        v-model="importText"
        type="textarea"
        :rows="8"
        :disabled="importing"
        placeholder="示例：&#10;张三美食记,https://www.douyin.com/user/MS4wLjABAAAA...&#10;小红花穿搭,https://www.xiaohongshu.com/user/profile/6155f93c..."
      />
    </div>

    <div v-else class="hv-import-panel">
      <p class="hv-import-tip">
        支持包含 <strong>昵称</strong> 与 <strong>链接</strong> 两列的 <code>.xlsx</code> 或 UTF-8
        <code>.csv</code> 文件（最大 50MB）。
      </p>
      <div
        class="hv-dropzone"
        :class="{ dragging: importDragging, ready: !!importFile }"
        @click="fileInputRef?.click()"
        @dragover.prevent="importDragging = true"
        @dragleave.prevent="importDragging = false"
        @drop.prevent="onFileDrop"
      >
        <input
          ref="fileInputRef"
          hidden
          type="file"
          accept=".xlsx,.csv"
          :disabled="importing"
          @change="onFileChange"
        />
        <el-icon :size="28" style="color: #4f46e5"><Upload /></el-icon>
        <div>
          <strong>{{ importFile ? importFile.name : '点击或拖拽上传 .xlsx / .csv 文件' }}</strong>
          <span>{{
            importFile ? (importFile.size / 1024).toFixed(1) + ' KB' : '表头：昵称、链接'
          }}</span>
        </div>
      </div>
    </div>

    <div style="margin-top: 12px">
      <el-input
        v-model="importNote"
        maxlength="200"
        clearable
        :disabled="importing"
        placeholder="本次导入备注（选填，如：11月中旬高价值名单）"
      />
    </div>

    <div v-if="importReceipt" class="hv-receipt-box">
      <div class="hv-receipt-stats">
        <span
          >总解析 <b>{{ importReceipt.total }}</b></span
        >
        <span class="ok"
          >新增入库 <b>{{ importReceipt.created }}</b></span
        >
        <span
          >更新已有 <b>{{ importReceipt.updated }}</b></span
        >
        <span :class="{ no: importReceipt.rejected > 0 }">
          跳过异常 <b>{{ importReceipt.rejected }}</b>
        </span>
      </div>
      <div v-if="importReceipt.rejected > 0" class="hv-receipt-errors">
        <div class="hv-receipt-err-head">
          <span>部分行未入库：</span>
          <button
            type="button"
            class="table-text-action beike-green"
            @click="downloadBatchExceptions(importReceipt.batch_id)"
          >
            下载完整异常明细 (.xlsx)
          </button>
        </div>
        <ul>
          <li v-for="ex in importReceipt.exceptions.slice(0, 5)" :key="ex.row_no">
            第 {{ ex.row_no }} 行（{{ ex.nickname || '未填昵称' }}）：{{ ex.reason }}
          </li>
        </ul>
      </div>
    </div>

    <template #footer>
      <button type="button" class="btn-glass" :disabled="importing" @click="importOpen = false">
        关闭
      </button>
      <button type="button" class="btn-beike-green" :disabled="importing" @click="submitImport">
        {{ importing ? '正在入库…' : '导入高价值专用库' }}
      </button>
    </template>
  </el-dialog>

  <!-- 单条/批量下发改派弹窗 -->
  <el-dialog
    v-model="assignOpen"
    title="下发 / 改派高价值账号"
    width="min(480px, 92vw)"
    align-center
    :close-on-click-modal="false"
    :close-on-press-escape="!assignSaving"
    :show-close="!assignSaving"
  >
    <p class="hv-import-tip" style="margin-bottom: 14px">{{ assignSourceLabel }}</p>
    <el-form label-position="top">
      <el-form-item label="目标供应商" required>
        <el-select
          v-model="assignOrgId"
          placeholder="请选择接收该批账号的供应商"
          style="width: 100%"
          :disabled="assignSaving"
        >
          <el-option v-for="org in suppliers" :key="org.id" :label="org.name" :value="org.id" />
        </el-select>
      </el-form-item>
      <el-form-item label="下发说明（选填）">
        <el-input
          v-model="assignNote"
          maxlength="200"
          clearable
          :disabled="assignSaving"
          placeholder="如：优先联系建联，7 日内反馈进展"
        />
      </el-form-item>
    </el-form>
    <template #footer>
      <button type="button" class="btn-glass" :disabled="assignSaving" @click="assignOpen = false">
        取消
      </button>
      <button type="button" class="btn-beike-green" :disabled="assignSaving" @click="submitAssign">
        {{ assignSaving ? '正在下发…' : '确认下发' }}
      </button>
    </template>
  </el-dialog>

  <!-- 历史导入批次弹窗 -->
  <el-dialog v-model="batchesOpen" title="高价值账号导入记录" width="min(780px, 94vw)" align-center>
    <WorkspaceLoading v-if="batchesLoading" label="正在加载导入历史…" />
    <div v-else-if="batches.length" class="business-table-wrap">
      <table class="business-table">
        <thead>
          <tr>
            <th>批次</th>
            <th>来源</th>
            <th>解析 / 新增 / 更新</th>
            <th>异常</th>
            <th>操作人与时间</th>
            <th>操作</th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="b in batches" :key="b.id">
            <td>#{{ b.id }}</td>
            <td>{{ b.filename || (b.source_type === 'TEXT' ? '文本粘贴' : '文件') }}</td>
            <td>{{ b.total }} / {{ b.created_count }} / {{ b.updated_count }}</td>
            <td>{{ b.rejected }}</td>
            <td class="table-date">{{ b.actor_name }} · {{ b.created_at }}</td>
            <td>
              <button
                v-if="b.rejected > 0"
                type="button"
                class="table-text-action beike-green"
                @click="downloadBatchExceptions(b.id)"
              >
                下载异常
              </button>
              <span v-else class="table-secondary">无异常</span>
            </td>
          </tr>
        </tbody>
      </table>
    </div>
    <p v-else class="hv-import-tip" style="text-align: center; padding: 20px 0">暂无导入记录</p>
  </el-dialog>

  <!-- 单条高价值账号流转记录抽屉 -->
  <el-drawer
    v-model="detailOpen"
    title="高价值账号流转轨迹"
    size="min(520px, 100vw)"
    class="ui-drawer business-detail-drawer account-sample-drawer"
  >
    <template v-if="detailItem">
      <div class="detail-identity">
        <div class="detail-monogram" aria-hidden="true">
          {{ accountInitial(detailItem.nickname) }}
        </div>
        <span
          >{{ detailItem.platform
          }}{{ detailItem.external_id ? ' · ' + detailItem.external_id : '' }}</span
        >
        <h2>{{ detailItem.nickname }}</h2>
      </div>
      <section class="detail-section">
        <h3>档案信息</h3>
        <dl class="detail-fields">
          <dt>下发状态</dt>
          <dd>
            {{
              detailItem.assigned_org_id > 0
                ? '已下发 · ' + detailItem.assigned_org_name
                : '未下发（专用库池）'
            }}
          </dd>
          <dt>账号主页</dt>
          <dd>
            <a :href="detailItem.homepage" target="_blank" rel="noopener noreferrer">{{
              detailItem.homepage
            }}</a>
          </dd>
          <dt>入库时间</dt>
          <dd>{{ detailItem.created_at }}</dd>
          <dt>最近下发</dt>
          <dd>{{ detailItem.assigned_at || '—' }}</dd>
        </dl>
      </section>
      <h3 class="detail-section-heading">下发 / 收回与变更记录</h3>
      <p v-if="detailLoading" role="status">正在加载流转记录…</p>
      <el-timeline v-else-if="detailEvents.length">
        <el-timeline-item v-for="ev in detailEvents" :key="ev.id" :timestamp="ev.created_at">
          <strong>{{ ev.action }}</strong>
          <p v-if="eventDetailText(ev)">{{ eventDetailText(ev) }}</p>
        </el-timeline-item>
      </el-timeline>
      <p v-else class="hv-import-tip">暂无流转记录</p>
    </template>
  </el-drawer>
</template>

<style scoped>
.hv-supplier-pill {
  display: inline-flex;
  align-items: center;
  gap: 10px;
  padding: 6px 14px;
  border-radius: 999px;
  background: rgba(245, 158, 11, 0.12);
  border: 1px solid rgba(217, 119, 6, 0.25);
  color: #92400e;
  font-size: 13px;
  font-weight: 600;
}
.hv-supplier-pill strong {
  padding: 1px 8px;
  border-radius: 999px;
  background: #ffffff;
  color: #b45309;
  font-variant-numeric: tabular-nums;
}
.hv-bulk-bar {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 10px;
  margin-top: 12px;
  padding: 10px 14px;
  border-radius: 14px;
  background: linear-gradient(135deg, rgba(236, 253, 245, 0.96), rgba(209, 250, 229, 0.88));
  border: 1px solid rgba(16, 185, 129, 0.38);
}
.hv-bulk-count {
  font-size: 13px;
  color: #065f46;
}
.hv-bulk-btn {
  height: 30px;
  padding: 0 12px;
  font-size: 12.5px;
}
.hv-account-cell {
  cursor: pointer;
}
.account-monogram.hv-monogram {
  background: linear-gradient(145deg, #fef3c7, #fde68a);
  color: #b45309;
}
.table-text-action {
  text-decoration: none;
  font-size: 12px;
}
.hv-link-cell {
  display: flex;
  align-items: center;
  gap: 8px;
  max-width: 340px;
}
.hv-link-anchor {
  color: #2563eb;
  text-decoration: none;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.hv-link-anchor:hover {
  text-decoration: underline;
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
.table-text-action.warn {
  color: #d97706;
  font-weight: 600;
}
.table-text-action.danger {
  color: #dc2626;
}
.hv-import-tabs {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px;
  margin-bottom: 14px;
}
.hv-tab-btn {
  padding: 7px 14px;
  border-radius: 999px;
  border: 1px solid #cbd5e1;
  background: #ffffff;
  color: #475569;
  font-size: 13px;
  font-weight: 600;
  cursor: pointer;
}
.hv-tab-btn.active {
  background: #059669;
  border-color: #059669;
  color: #ffffff;
}
.hv-import-tip {
  margin: 0 0 10px;
  font-size: 12.5px;
  line-height: 1.65;
  color: #64748b;
}
.hv-dropzone {
  display: flex;
  align-items: center;
  gap: 14px;
  padding: 22px 18px;
  border-radius: 16px;
  border: 1.5px dashed #bfd4f2;
  background: linear-gradient(180deg, rgba(248, 251, 255, 0.96), rgba(239, 245, 252, 0.88));
  cursor: pointer;
}
.hv-dropzone.dragging {
  border-color: #4f46e5;
  background: #eef2ff;
}
.hv-dropzone.ready {
  border-style: solid;
  border-color: #10b981;
  background: linear-gradient(180deg, #ecfdf5, #f0fdf4);
}
.hv-dropzone strong {
  display: block;
  font-size: 13.5px;
  color: #0f172a;
}
.hv-dropzone span {
  font-size: 12px;
  color: #64748b;
}
.hv-receipt-box {
  margin-top: 14px;
  padding: 12px 14px;
  border-radius: 12px;
  background: rgba(248, 250, 252, 0.95);
  border: 1px solid #e2e8f0;
}
.hv-receipt-stats {
  display: flex;
  flex-wrap: wrap;
  gap: 16px;
  font-size: 13px;
  color: #334155;
}
.hv-receipt-stats .ok b {
  color: #059669;
}
.hv-receipt-stats .no b {
  color: #dc2626;
}
.hv-receipt-errors {
  margin-top: 10px;
  padding-top: 10px;
  border-top: 1px dashed #cbd5e1;
  font-size: 12.5px;
  color: #475569;
}
.hv-receipt-err-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-bottom: 6px;
}
.hv-receipt-errors ul {
  margin: 0;
  padding-left: 18px;
}
</style>
