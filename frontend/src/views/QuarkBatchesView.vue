<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, ref } from 'vue'
import { ElDialog } from 'element-plus/es/components/dialog/index'
import { ElSelect, ElOption } from 'element-plus/es/components/select/index'
import { ElTable, ElTableColumn } from 'element-plus/es/components/table/index'
import 'element-plus/es/components/dialog/style/css'
import 'element-plus/es/components/select/style/css'
import 'element-plus/es/components/table/style/css'
import 'element-plus/es/components/table-column/style/css'
import { api, download } from '../api'
import { ElMessage } from '../plugins/element'
import WorkspaceLoading from '../components/WorkspaceLoading.vue'
import { useLoader } from '../composables/useLoader'
import { count, date } from '../utils/format'
import type { NavPreset } from '../types/navigation'

const emit = defineEmits<{
  loaded: []
  retried: [jobId: number]
  resolved: []
  navigate: [page: string, preset: NavPreset]
}>()
const items = ref<any[]>([])
const props = defineProps<{ global: boolean; confirmationId?: number }>()
const before = ref(0)
const next = ref(0)
const trail = ref<number[]>([])
const queue = ref<any[]>([])
const queueTotal = ref(0)
const queueTableRef = ref<{
  clearSelection: () => void
  toggleRowSelection: (row: any, selected?: boolean) => void
} | null>(null)
const selectedRows = ref<any[]>([])
const targetById = ref<Record<number, number | undefined>>({})
const contextOpened = ref(false)
const selection = ref<any>(null)
const open = ref(false)
const target = ref<number>()
const reason = ref('')
const saving = ref(false)

// 批量人工确认弹窗状态
const batchItems = ref<{ id: number; target_id: number; orgName: string }[]>([])
const batchOpen = ref(false)
const batchDismiss = ref(false)
const batchReason = ref('')
const batchSaving = ref(false)
const batchError = ref('')
const batchFailures = ref<{ id: number; reason: string }[]>([])

const readyQueueRows = computed(() => queue.value.filter((row) => !!targetById.value[row.id]))
const batchOrgSummary = computed(() => {
  const counts: Record<string, number> = {}
  for (const { orgName } of batchItems.value) {
    counts[orgName] = (counts[orgName] || 0) + 1
  }
  return Object.entries(counts)
    .map(([name, num]) => `${name}（${num} 条）`)
    .join('、')
})

type Job = {
  id: number
  filename: string
  state: string
  replay_of: number | null
  batch_id: number | null
  processed: number
  total: number
  error: string
}
const jobs = ref<Job[]>([])
const retrying = ref(0)
const jobState: Record<string, string> = {
  QUEUED: '排队或解析中',
  RUNNING: '处理中',
  FAILED: '失败',
  COMPLETED: '已完成'
}
let poll: ReturnType<typeof setTimeout> | undefined
let disposed = false
function schedulePoll() {
  clearTimeout(poll)
  if (disposed || !jobs.value.some((j) => j.state === 'QUEUED' || j.state === 'RUNNING')) return
  poll = setTimeout(async () => {
    await load(true)
    schedulePoll()
  }, 2000)
}
onUnmounted(() => {
  disposed = true
  clearTimeout(poll)
})
async function retryJob(job: Job) {
  if (retrying.value) return
  retrying.value = job.id
  try {
    await api('/quark/customer/jobs/' + job.id + '/retry', 'POST', {})
    emit('retried', job.id)
    await load()
  } catch (e) {
    ElMessage.error((e as Error).message)
  } finally {
    retrying.value = 0
  }
}
const kindName: Record<string, string> = {
  SUPPLIER: '供应商登记',
  CUSTOMER: '客户授权表'
}

const {
  loading,
  failed,
  refresh: load
} = useLoader(
  async () => {
    const [batches, confirmations, tasks] = await Promise.all([
      api('/quark/batches?before=' + before.value),
      props.global ? api('/quark/confirmations') : Promise.resolve({ items: [], total: 0 }),
      props.global ? api('/quark/customer/jobs') : Promise.resolve({ items: [] })
    ])
    return { batches, confirmations, tasks }
  },
  ({ batches, confirmations, tasks }) => {
    items.value = batches.items
    next.value = batches.next
    const prevSelectedIds = new Set(selectedRows.value.map((r) => Number(r.id)))
    queue.value = confirmations.items || []
    queueTotal.value =
      typeof confirmations.total === 'number' ? confirmations.total : queue.value.length

    const nextTargets: Record<number, number | undefined> = {}
    for (const row of queue.value) {
      const choices = Array.isArray(row.choices) ? row.choices : []
      if (choices.length === 1) {
        nextTargets[row.id] = Number(choices[0].id)
      } else if (
        targetById.value[row.id] &&
        choices.some((c: any) => Number(c.id) === targetById.value[row.id])
      ) {
        nextTargets[row.id] = targetById.value[row.id]
      }
    }
    targetById.value = nextTargets
    const keptRows = queue.value.filter((row) => prevSelectedIds.has(Number(row.id)))
    selectedRows.value = keptRows
    void nextTick(() => {
      if (!queueTableRef.value) return
      queueTableRef.value.clearSelection()
      for (const row of keptRows) {
        queueTableRef.value.toggleRowSelection(row, true)
      }
    })

    if (props.global && props.confirmationId && !contextOpened.value) {
      contextOpened.value = true
      const row = queue.value.find((item) => Number(item.id) === props.confirmationId)
      if (row) review(row)
    }
    jobs.value = tasks.items
    schedulePoll()
    emit('loaded')
  }
)
function move(forward: boolean) {
  if (forward) {
    trail.value.push(before.value)
    before.value = next.value
  } else before.value = trail.value.pop() || 0
  void load()
}
function choiceLabel(item: any) {
  return `${item.org_name} · ${item.nature || '待认领'} · 档案 ${item.id}`
}
function onQueueSelectionChange(rows: any[]) {
  selectedRows.value = rows
}
function selectAllReadyRows() {
  if (!queueTableRef.value) return
  queueTableRef.value.clearSelection()
  for (const row of readyQueueRows.value) {
    queueTableRef.value.toggleRowSelection(row, true)
  }
}
function clearQueueSelection() {
  queueTableRef.value?.clearSelection()
}
function openBatchDialog(dismiss: boolean) {
  if (!selectedRows.value.length) return
  if (!dismiss) {
    const missing = selectedRows.value.filter((row) => !targetById.value[row.id])
    if (missing.length > 0) {
      ElMessage.warning(
        `已选中有 ${missing.length} 条记录存在多个候选档案且尚未选择目标（如批次 #${missing[0].batch_id} 第 ${missing[0].row_no} 行），请先在表格「目标档案」列选好归属，或点击「全选唯一匹配 / 已定目标」。`
      )
      return
    }
  }
  batchItems.value = selectedRows.value.map((row) => ({
    id: Number(row.id),
    target_id: dismiss ? 0 : Number(targetById.value[row.id]),
    orgName: String(row.org_name || '未知机构')
  }))
  batchDismiss.value = dismiss
  batchError.value = ''
  batchFailures.value = []
  batchReason.value = dismiss ? '' : '批量核验通过，批准认领归属'
  batchOpen.value = true
}
async function submitBatchResolve() {
  if (!batchItems.value.length || batchSaving.value || !batchReason.value.trim()) return
  batchSaving.value = true
  batchError.value = ''
  batchFailures.value = []
  try {
    const payload = {
      items: batchItems.value.map(({ id, target_id }) => ({ id, target_id })),
      dismiss: batchDismiss.value,
      reason: batchReason.value.trim()
    }
    const res = await api('/quark/confirmations/batch', 'POST', payload)
    const succeeded = Number(res?.succeeded || 0)
    const failedCount = Number(res?.failed || 0)
    const failures = Array.isArray(res?.failures) ? res.failures : []
    if (failedCount === 0) {
      batchItems.value = []
      batchOpen.value = false
      ElMessage.success(
        batchDismiss.value
          ? `已批量放弃 ${succeeded} 条待确认记录`
          : `已成功批量批准 ${succeeded} 条认领归属`
      )
      emit('resolved')
      await load()
    } else {
      batchFailures.value = failures
      batchError.value = `本次共提交 ${payload.items.length} 条：成功 ${succeeded} 条，未通过 ${failedCount} 条（详情见下方列表）。`
      const failedIds = new Set(failures.map((item: { id: number }) => Number(item.id)))
      batchItems.value = batchItems.value.filter((item) => failedIds.has(item.id))
      if (succeeded > 0) emit('resolved')
      await load()
    }
  } catch (e) {
    batchError.value = (e as Error).message
  } finally {
    batchSaving.value = false
  }
}
function review(row: any) {
  confirmationError.value = ''
  selection.value = row
  const choices = Array.isArray(row.choices) ? row.choices : []
  target.value =
    targetById.value[row.id] ?? (choices.length === 1 ? Number(choices[0].id) : undefined)
  reason.value = ''
  open.value = true
}
const confirmationError = ref('')
const downloadingException = ref(0)
async function resolve(dismiss: boolean) {
  if (!selection.value || saving.value || !reason.value.trim() || (!dismiss && !target.value))
    return
  saving.value = true
  confirmationError.value = ''
  try {
    await api('/quark/confirmations/' + selection.value.id, 'POST', {
      target_id: dismiss ? 0 : target.value,
      dismiss,
      reason: reason.value
    })
    open.value = false
    ElMessage.success(dismiss ? '已记录放弃写入的原因' : '已确认并更新档案')
    emit('resolved')
    await load()
  } catch (e) {
    confirmationError.value = (e as Error).message
  } finally {
    saving.value = false
  }
}

async function exceptions(row: { id: number }) {
  if (downloadingException.value) return
  downloadingException.value = row.id
  try {
    await download('/quark/batches/' + row.id + '/exceptions.xlsx', '授权异常-' + row.id + '.xlsx')
  } catch (e) {
    ElMessage.error('异常明细下载失败：' + (e as Error).message)
  } finally {
    downloadingException.value = 0
  }
}

onMounted(load)
defineExpose({ refresh: load })
</script>

<template>
  <div
    class="operations-data operations-quark-batches"
    style="display: flex; flex-direction: column; gap: 16px"
  >
    <section v-if="failed" class="panel">
      登记记录读取失败。<el-button @click="load()">重新加载</el-button>
    </section>
    <section v-if="global && jobs.length && !failed" class="panel">
      <h3>客户表后台任务</h3>
      <p>关闭页面不影响后台处理。</p>
      <el-table :data="jobs">
        <el-table-column prop="id" label="任务号" width="85" />
        <el-table-column prop="filename" label="工作簿" min-width="130" />
        <el-table-column label="状态" width="130"
          ><template #default="{ row }">{{
            jobState[row.state] || row.state
          }}</template></el-table-column
        >
        <el-table-column label="已处理 / 输入行" width="155"
          ><template #default="{ row }">{{
            row.batch_id ? count(row.processed) + ' / ' + count(row.total) : '等待解析'
          }}</template></el-table-column
        >
        <el-table-column prop="batch_id" label="批次号" width="90" />
        <el-table-column label="任务信息" min-width="150">
          <template #default="{ row }">
            <span v-if="row.replay_of">复用任务 #{{ row.replay_of }}。</span>
            <template v-if="row.state === 'FAILED'"
              >{{ row.error }}
              <el-button
                link
                class="beike-green"
                :disabled="!!retrying"
                @click="retryJob(row as Job)"
                >从已保存进度重试</el-button
              >
            </template>
          </template>
        </el-table-column>
      </el-table>
    </section>
    <section v-if="confirmationId && !loading" class="detail-next-step">
      <h3>从授权详情进入的归属记录</h3>
      <p v-if="queue.some((row) => Number(row.id) === confirmationId)">
        已定位待确认记录 #{{ confirmationId }}，请核对来源行与候选档案。
      </p>
      <p v-else>
        当前队列前 200 行未找到记录 #{{
          confirmationId
        }}，可能已被处理。请刷新后核对，不会自动选择其他记录。
      </p>
    </section>
    <section v-if="global && queue.length && !failed" class="panel">
      <div class="panel-heading confirm-panel-head">
        <div>
          <h3>待人工确认（共 {{ count(queueTotal) }} 条）</h3>
          <p style="margin: 4px 0 0; font-size: 13px; color: #64748b">
            按提交顺序展示{{
              queueTotal > queue.length
                ? `前 ${queue.length} 条（处理完本批后自动加载后续记录）`
                : '全部记录'
            }}。唯一匹配（如认领「贝壳 / 待认领」）已自动匹配目标档案，支持直接勾选批量批准。
          </p>
        </div>
        <div class="confirm-bulk-actions">
          <button
            type="button"
            class="btn-beike-green-soft confirm-action-btn"
            :disabled="!readyQueueRows.length || batchSaving"
            @click="selectAllReadyRows"
          >
            全选可批量批准项（{{ readyQueueRows.length }}）
          </button>
          <button
            v-if="selectedRows.length > 0"
            type="button"
            class="btn-glass confirm-action-btn"
            :disabled="batchSaving"
            @click="clearQueueSelection"
          >
            取消选择
          </button>
          <button
            type="button"
            class="btn-beike-green-soft confirm-action-btn"
            :disabled="!selectedRows.length || batchSaving"
            @click="openBatchDialog(true)"
          >
            批量放弃写入（{{ selectedRows.length }}）
          </button>
          <button
            type="button"
            class="btn-beike-green confirm-action-btn"
            :disabled="!selectedRows.length || batchSaving"
            @click="openBatchDialog(false)"
          >
            批量批准认领（{{ selectedRows.length }}）
          </button>
        </div>
      </div>

      <el-table
        ref="queueTableRef"
        :data="queue"
        row-key="id"
        @selection-change="onQueueSelectionChange"
      >
        <el-table-column type="selection" width="46" />
        <el-table-column label="批次 / 行号" width="118">
          <template #default="{ row }">
            <strong>#{{ row.batch_id }}</strong>
            <span class="confirm-sub-meta">第 {{ row.row_no }} 行</span>
          </template>
        </el-table-column>
        <el-table-column label="来源机构 / 登记信息" min-width="200">
          <template #default="{ row }">
            <div>
              <strong>{{ row.org_name }}</strong>
              <span class="confirm-kind-tag">
                {{ row.kind === 'SUPPLIER' ? '供应商认领' : '客户表多档' }}
              </span>
            </div>
            <div class="confirm-sub-meta">
              {{
                [
                  row.platform,
                  row.external_nickname || row.quark_nickname,
                  row.requested_nature || row.operation_time
                ]
                  .filter(Boolean)
                  .join(' · ') || '—'
              }}
            </div>
          </template>
        </el-table-column>
        <el-table-column prop="homepage" label="主页" min-width="210" show-overflow-tooltip />
        <el-table-column label="目标档案（归属）" min-width="250">
          <template #default="{ row }">
            <template v-if="row.choices?.length === 1">
              <span class="confirm-match-pill">唯一匹配</span>
              <span class="confirm-choice-text">{{ choiceLabel(row.choices[0]) }}</span>
            </template>
            <el-select
              v-else-if="row.choices?.length > 1"
              v-model="targetById[row.id]"
              size="small"
              clearable
              style="width: 100%"
              :placeholder="'请选择目标（' + row.choices.length + ' 个候选）'"
            >
              <el-option
                v-for="item in row.choices"
                :key="item.id"
                :value="Number(item.id)"
                :label="choiceLabel(item)"
              />
            </el-select>
            <span v-else class="confirm-sub-meta">无可选档案</span>
          </template>
        </el-table-column>
        <el-table-column label="操作" width="100" fixed="right"
          ><template #default="{ row }"
            ><button type="button" class="table-text-action beike-green" @click="review(row)">
              核对归属
            </button></template
          ></el-table-column
        >
      </el-table>
    </section>

    <!-- 单条人工确认弹窗 -->
    <el-dialog
      class="ui-dialog"
      v-model="open"
      title="人工确认授权归属"
      width="min(520px,94vw)"
      :close-on-click-modal="false"
      :close-on-press-escape="!saving"
      :show-close="!saving"
    >
      <template v-if="selection">
        <el-alert
          v-if="confirmationError"
          :title="confirmationError"
          type="error"
          :closable="false"
          show-icon
        />
        <p>
          {{ selection.org_name }} · 批次 {{ selection.batch_id }} · 第 {{ selection.row_no }} 行
        </p>
        <p>
          {{ selection.homepage }} · {{ selection.requested_nature || selection.operation_time }}
        </p>
        <label class="ui-field-label" for="confirm-auth-target">目标档案</label>
        <el-select
          id="confirm-auth-target"
          v-model="target"
          :disabled="saving"
          aria-label="目标档案"
          placeholder="请选择目标档案"
        >
          <el-option
            v-for="item in selection.choices"
            :key="item.id"
            :value="Number(item.id)"
            :label="choiceLabel(item)"
          />
        </el-select>
        <label class="ui-field-label" for="confirm-auth-reason">处理原因 <span>必填</span></label>
        <el-input
          id="confirm-auth-reason"
          :disabled="saving"
          v-model="reason"
          type="textarea"
          placeholder="填写确认或放弃写入的原因"
          maxlength="500"
          show-word-limit
        />
      </template>
      <template #footer
        ><el-button
          class="btn-beike-green-soft"
          :disabled="saving || !reason.trim()"
          @click="resolve(true)"
          >放弃本行写入</el-button
        ><el-button
          class="btn-beike-green"
          :loading="saving"
          :disabled="saving || !target || !reason.trim()"
          @click="resolve(false)"
          >确认目标并写入</el-button
        ></template
      >
    </el-dialog>

    <!-- 批量人工确认 / 放弃弹窗 -->
    <el-dialog
      class="ui-dialog"
      v-model="batchOpen"
      :title="batchDismiss ? '批量放弃待确认记录' : '批量批准认领归属'"
      width="min(560px,94vw)"
      :close-on-click-modal="false"
      :close-on-press-escape="!batchSaving"
      :show-close="!batchSaving"
    >
      <el-alert
        v-if="batchError"
        :title="batchError"
        type="error"
        :closable="false"
        show-icon
        style="margin-bottom: 12px"
      />
      <p style="margin: 0 0 8px; font-size: 13.5px; color: #334155; line-height: 1.65">
        <template v-if="batchDismiss">
          将批量放弃选中的
          <strong>{{ batchItems.length }}</strong>
          条待确认记录（不会修改任何原档案，对应批次计入未入库异常）。
        </template>
        <template v-else>
          将把选中的
          <strong>{{ batchItems.length }}</strong> 条记录批量批准并写入对应目标档案（如将「贝壳 /
          待认领」正式认领给申报机构）。
        </template>
      </p>
      <p v-if="batchOrgSummary" style="margin: 0 0 12px; font-size: 12.5px; color: #64748b">
        涉及机构：{{ batchOrgSummary }}
      </p>
      <label class="ui-field-label" for="batch-confirm-reason">处理原因 <span>必填</span></label>
      <el-input
        id="batch-confirm-reason"
        v-model="batchReason"
        :disabled="batchSaving"
        type="textarea"
        :rows="3"
        placeholder="填写批量批准或批量放弃的原因"
        maxlength="500"
        show-word-limit
      />
      <ul v-if="batchFailures.length" class="confirm-fail-list">
        <li v-for="f in batchFailures" :key="f.id">记录 #{{ f.id }}：{{ f.reason }}</li>
      </ul>
      <template #footer>
        <button type="button" class="btn-glass" :disabled="batchSaving" @click="batchOpen = false">
          取消
        </button>
        <button
          type="button"
          class="btn-beike-green"
          :disabled="batchSaving || !batchReason.trim() || !batchItems.length"
          @click="submitBatchResolve"
        >
          {{
            batchSaving
              ? '正在提交…'
              : batchDismiss
                ? `确认批量放弃（${batchItems.length} 条）`
                : `确认批量批准（${batchItems.length} 条）`
          }}
        </button>
      </template>
    </el-dialog>

    <section v-if="!failed" class="panel" :aria-busy="loading">
      <div class="panel-heading">
        <h3>登记批次</h3>
        <span>{{ loading ? '正在加载…' : `本页 ${items.length} 个批次` }}</span>
      </div>
      <WorkspaceLoading v-if="loading && !items.length" label="正在加载登记批次…" />
      <template v-else>
        <p class="operations-scroll-hint">左右滑动表格，查看完整字段与操作。</p>
        <el-table :data="items" empty-text="还没有登记记录">
          <el-table-column label="时间" min-width="170">
            <template #default="{ row }">{{ date(row.created_at) }}</template>
          </el-table-column>
          <el-table-column label="类型" min-width="120">
            <template #default="{ row }">{{ kindName[row.kind] || row.kind }}</template>
          </el-table-column>
          <el-table-column prop="filename" label="文件名" min-width="180" />
          <el-table-column label="输入行" width="90">
            <template #default="{ row }">{{ count(row.total) }}</template>
          </el-table-column>
          <el-table-column label="匹配档案" width="90">
            <template #default="{ row }">{{ count(row.matched) }}</template>
          </el-table-column>
          <el-table-column label="新建" width="90">
            <template #default="{ row }">{{ count(row.created_count) }}</template>
          </el-table-column>
          <el-table-column prop="pending" label="待确认" width="85" />
          <el-table-column label="未入库" width="90">
            <template #default="{ row }">{{ count(row.rejected) }}</template>
          </el-table-column>
          <el-table-column label="表格问题" width="95"
            ><template #default="{ row }">{{
              row.sheet_issues == null ? '历史未分列' : count(row.sheet_issues)
            }}</template></el-table-column
          >
          <el-table-column label="操作" width="120">
            <template #default="{ row }">
              <el-button
                v-if="Number(row.rejected) > 0 || Number(row.sheet_issues) > 0"
                link
                :class="global ? 'beike-green' : 'btn-supplier-white-link'"
                :loading="downloadingException === row.id"
                :disabled="!!downloadingException && downloadingException !== row.id"
                @click="exceptions(row as { id: number })"
              >
                {{ row.truncated ? '下载前 2000 项' : '下载异常' }}
              </el-button>
            </template>
          </el-table-column>
        </el-table>
        <div class="pager">
          <el-button :disabled="loading || !trail.length" @click="move(false)">上一页</el-button
          ><el-button :disabled="loading || !next" @click="move(true)">下一页</el-button>
        </div>
      </template>
    </section>
  </div>
</template>

<style scoped>
.confirm-panel-head {
  align-items: flex-start;
  gap: 14px;
  flex-wrap: wrap;
}

.confirm-bulk-actions {
  display: inline-flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px;
}

.confirm-action-btn {
  height: 34px;
  padding: 0 14px;
  font-size: 13px;
}

.confirm-sub-meta {
  display: block;
  margin-top: 2px;
  font-size: 12px;
  color: #64748b;
}

.confirm-kind-tag {
  display: inline-flex;
  align-items: center;
  margin-left: 6px;
  padding: 1px 7px;
  border-radius: 999px;
  font-size: 11px;
  font-weight: 600;
  background: #ecfdf5;
  color: #047857;
  border: 1px solid #a7f3d0;
}

.confirm-match-pill {
  display: inline-flex;
  align-items: center;
  margin-right: 6px;
  padding: 1px 7px;
  border-radius: 999px;
  font-size: 11px;
  font-weight: 700;
  background: #ecfdf5;
  color: #047857;
  border: 1px solid #a7f3d0;
}

.confirm-choice-text {
  font-size: 12.5px;
  color: #1e293b;
}

.confirm-fail-list {
  margin: 12px 0 0;
  padding: 10px 12px 10px 26px;
  border-radius: 10px;
  background: #fef2f2;
  border: 1px solid #fecaca;
  color: #b91c1c;
  font-size: 12.5px;
  max-height: 150px;
  overflow-y: auto;
}

.btn-supplier-white-link {
  padding: 4px 10px;
  border-radius: 999px;
  background: #ffffff;
  border: 1px solid #cbd5e1;
  color: #0f172a;
}
</style>
