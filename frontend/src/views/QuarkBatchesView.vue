<script setup lang="ts">
import { onMounted, onUnmounted, ref } from 'vue'
import { ElDialog } from 'element-plus/es/components/dialog/index'
import { ElSelect, ElOption } from 'element-plus/es/components/select/index'
import { ElTable, ElTableColumn } from 'element-plus/es/components/table/index'
import 'element-plus/es/components/dialog/style/css'
import 'element-plus/es/components/select/style/css'
import 'element-plus/es/components/table/style/css'
import 'element-plus/es/components/table-column/style/css'
import { api, download } from '../api'
import { ElMessage } from '../plugins/element'
import { useLoader } from '../composables/useLoader'
import { count, date } from '../utils/format'
import type { NavPreset } from '../types/navigation'

const emit = defineEmits<{
  loaded: []
  retried: [jobId: number]
  navigate: [page: string, preset: NavPreset]
}>()
const items = ref<any[]>([])
const props = defineProps<{ global: boolean; confirmationId?: number }>()
const before = ref(0)
const next = ref(0)
const trail = ref<number[]>([])
const queue = ref<any[]>([])
const contextOpened = ref(false)
const selection = ref<any>(null)
const open = ref(false)
const target = ref<number>()
const reason = ref('')
const saving = ref(false)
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
      props.global ? api('/quark/confirmations') : Promise.resolve({ items: [] }),
      props.global ? api('/quark/customer/jobs') : Promise.resolve({ items: [] })
    ])
    return { batches, confirmations, tasks }
  },
  ({ batches, confirmations, tasks }) => {
    items.value = batches.items
    next.value = batches.next
    queue.value = confirmations.items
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
function review(row: any) {
  confirmationError.value = ''
  selection.value = row
  target.value = undefined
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
    <header class="glass-panel lg-center-topbar">
      <div style="display: inline-flex; align-items: center; gap: 12px">
        <button type="button" class="btn-back-accent" @click="emit('navigate', 'quark', {})">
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
        <div>
          <h2 class="lg-center-topbar-title">登记记录与客户表任务</h2>
          <p style="margin: 2px 0 0; font-size: 12.5px; color: #64748b">
            查看供应商登记和客户授权表校准任务状态及人工确认队列
          </p>
        </div>
      </div>
      <div class="lg-center-topbar-right">
        <button type="button" class="btn-glass" :disabled="loading" @click="load()">
          刷新状态
        </button>
      </div>
    </header>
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
              <el-button link :disabled="!!retrying" @click="retryJob(row as Job)"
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
        当前队列前 100 行未找到记录 #{{
          confirmationId
        }}，可能已被处理。请刷新后核对，不会自动选择其他记录。
      </p>
    </section>
    <section v-if="global && queue.length && !failed" class="panel">
      <h3>待人工确认</h3>
      <p>按提交顺序展示前 100 行。选择归属前不会写入目标档案。</p>
      <el-table :data="queue">
        <el-table-column prop="batch_id" label="批次" width="88" />
        <el-table-column prop="row_no" label="原表行号" width="95" />
        <el-table-column prop="org_name" label="来源机构" min-width="150" />
        <el-table-column prop="homepage" label="主页" min-width="260" />
        <el-table-column label="操作" width="110"
          ><template #default="{ row }"
            ><el-button link @click="review(row)">核对归属</el-button></template
          ></el-table-column
        >
      </el-table>
    </section>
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
            :value="item.id"
            :label="item.org_name + ' · ' + (item.nature || '未定性质') + ' · 档案 ' + item.id"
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
        ><el-button :disabled="saving || !reason.trim()" @click="resolve(true)"
          >放弃本行写入</el-button
        ><el-button
          type="primary"
          :loading="saving"
          :disabled="saving || !target || !reason.trim()"
          @click="resolve(false)"
          >确认目标并写入</el-button
        ></template
      >
    </el-dialog>
    <section v-if="!failed" v-loading="loading" class="panel">
      <div class="panel-heading">
        <h3>登记批次</h3>
        <span>本页 {{ items.length }} 个批次</span>
      </div>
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
              type="primary"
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
    </section>
  </div>
</template>
