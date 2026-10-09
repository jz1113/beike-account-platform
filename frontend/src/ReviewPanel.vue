<script setup lang="ts">
import { computed, ref, onMounted, watch } from 'vue'
import { ElMessage } from 'element-plus'
import { Filter, Document, HomeFilled, Download, Check, Close } from '@element-plus/icons-vue'
import { api, download } from './api'

const props = defineProps<{ mode: string; user: any; organizations: any[]; groups?: any[] }>()
const emit = defineEmits<{ navigate: [page: string] }>()

const decision = ref(''),
  downloading = ref(false)
async function downloadLogs() {
  if (downloading.value) return
  downloading.value = true
  try {
    await download(
      '/review-logs.xlsx?decision=' + decision.value,
      '审核日志-' +
        (decision.value === 'APPROVED' ? '通过' : decision.value === 'REJECTED' ? '驳回' : '全部') +
        '.xlsx'
    )
  } catch (e) {
    ElMessage.error((e as Error).message)
  } finally {
    downloading.value = false
  }
}

const lastResult = ref('')
const rejectOpen = ref(false),
  rejectReasons = ref<string[]>([]),
  rejectCustom = ref('')
const rejectionOptions = [
  '粉丝数不符合要求',
  '作品数不符合要求',
  '主页链接无法访问',
  '主页信息与提报不符',
  '账号内容不符合要求',
  '账号已注销或异常',
  '账号内容重复',
  '账号资料不完整'
]
const rejectionNote = computed(() =>
  [...rejectReasons.value, rejectCustom.value.trim()].filter(Boolean).join('；')
)

function openReject() {
  if (saving.value || loading.value || !selected.value) return
  rejectReasons.value = []
  rejectCustom.value = ''
  rejectOpen.value = true
}
function toggleReason(reason: string) {
  if (saving.value) return
  rejectReasons.value = rejectReasons.value.includes(reason)
    ? rejectReasons.value.filter((r) => r !== reason)
    : [...rejectReasons.value, reason]
}
async function submitReject() {
  if (!rejectionNote.value) {
    ElMessage.warning('请选择驳回原因或填写说明')
    return
  }
  if (rejectionNote.value.length > 1000) {
    ElMessage.warning('驳回原因合计不能超过1000字')
    return
  }
  await decide('REJECTED', rejectionNote.value)
}

// 筛选弹窗与抽查模式状态
const filtersModalOpen = ref(false)
const filterForm = ref({
  org: 0,
  group: 0,
  dates: [] as string[],
  actorIds: [] as number[],
  samplingEnabled: false
})

const filterOptions = ref<{
  total: number
  users: { id: number; name: string; count: number }[]
  dates: { date: string; count: number }[]
}>({ total: 0, users: [], dates: [] })
const filterLoading = ref(false)

const applied = ref({
  org: 0,
  group: 0,
  dates: [] as string[],
  actorIds: [] as number[],
  start: '',
  end: ''
})

// 抽查模式专属运行状态
const sampling = ref({
  active: false,
  batchNo: '',
  reviewed: 0,
  approved: 0,
  rejected: 0,
  total: 0
})

const passRate = computed(() => {
  const done = sampling.value.approved + sampling.value.rejected
  return done > 0 ? Math.round((sampling.value.approved / done) * 100) : 0
})

const progressPct = computed(() => {
  const t = sampling.value.total
  if (!t) return 0
  return Math.min(100, Math.round((sampling.value.reviewed / t) * 100))
})

const batchApproveOpen = ref(false)
const batchApproveRemaining = computed(() =>
  Math.max(0, sampling.value.total - sampling.value.reviewed)
)

// 批量驳回弹窗状态
const batchRejectOpen = ref(false)
const batchRejectReasons = ref<string[]>([])
const batchRejectCustom = ref('')
const batchRejectSubmitting = ref(false)
const batchRejectNote = computed(() =>
  [...batchRejectReasons.value, batchRejectCustom.value.trim()].filter(Boolean).join('；')
)

function toggleBatchReason(reason: string) {
  if (batchRejectSubmitting.value) return
  batchRejectReasons.value = batchRejectReasons.value.includes(reason)
    ? batchRejectReasons.value.filter((r) => r !== reason)
    : [...batchRejectReasons.value, reason]
}

const reviewLoadTimeout = 30_000

// 机构与二级机构计算
const availableGroups = computed(() => {
  const list = props.groups || []
  const orgId = filterForm.value.org
  return orgId ? list.filter((g) => g.org_id === orgId) : list
})

const orgName = computed(
  () => props.organizations.find((o) => o.id === applied.value.org)?.name || '全部机构'
)
const groupName = computed(() => {
  if (!applied.value.group) return ''
  const g = (props.groups || []).find((x) => x.id === applied.value.group)
  return g ? g.name : ''
})

const hasFilters = computed(
  () =>
    !!(
      applied.value.org ||
      applied.value.group ||
      applied.value.dates.length ||
      applied.value.actorIds.length ||
      applied.value.start ||
      applied.value.end ||
      sampling.value.active
    )
)

// 获取筛选弹窗选项与统计
async function fetchFilterOptions(orgId: number, groupId: number) {
  filterLoading.value = true
  try {
    const res = await api(
      `/reviews/filters?org_id=${orgId}&group_id=${groupId}`,
      'GET',
      undefined,
      undefined,
      10000
    )
    filterOptions.value = res || { total: 0, users: [], dates: [] }
    if (filterForm.value.actorIds.length === 0 && filterOptions.value.users.length > 0) {
      filterForm.value.actorIds = filterOptions.value.users.map((u) => u.id)
    }
  } catch (e) {
    ElMessage.error('获取筛选选项失败：' + (e as Error).message)
  } finally {
    filterLoading.value = false
  }
}

async function openFilterModal() {
  filterForm.value.org = applied.value.org
  filterForm.value.group = applied.value.group
  filterForm.value.dates = [...applied.value.dates]
  filterForm.value.actorIds = [...applied.value.actorIds]
  filterForm.value.samplingEnabled = sampling.value.active
  filtersModalOpen.value = true
  await fetchFilterOptions(filterForm.value.org, filterForm.value.group)
}

async function onOrgChange() {
  filterForm.value.group = 0
  await fetchFilterOptions(filterForm.value.org, 0)
}

async function onGroupChange() {
  await fetchFilterOptions(filterForm.value.org, filterForm.value.group)
}

function selectAllUsers() {
  filterForm.value.actorIds = filterOptions.value.users.map((u) => u.id)
}

function clearAllUsers() {
  filterForm.value.actorIds = []
}

function toggleUser(id: number) {
  const idx = filterForm.value.actorIds.indexOf(id)
  if (idx >= 0) {
    filterForm.value.actorIds.splice(idx, 1)
  } else {
    filterForm.value.actorIds.push(id)
  }
}

function onDateChange(e: Event) {
  const target = e.target as HTMLSelectElement
  const selectedOpts = Array.from(target.selectedOptions).map((o) => o.value)
  filterForm.value.dates = selectedOpts
}

function generateBatchNo() {
  const now = new Date()
  const pad = (n: number) => String(n).padStart(2, '0')
  const timeStr = `${now.getFullYear()}${pad(now.getMonth() + 1)}${pad(now.getDate())}${pad(now.getHours())}${pad(now.getMinutes())}${pad(now.getSeconds())}`
  const rand = Math.random().toString(16).slice(2, 10)
  return `SC-${timeStr}-${rand}`
}

function applyFiltersAndRefresh() {
  applied.value.org = filterForm.value.org
  applied.value.group = filterForm.value.group
  applied.value.dates = [...filterForm.value.dates]
  applied.value.actorIds = [...filterForm.value.actorIds]

  if (filterForm.value.samplingEnabled) {
    sampling.value.active = true
    sampling.value.batchNo = generateBatchNo()
    sampling.value.reviewed = 0
    sampling.value.approved = 0
    sampling.value.rejected = 0
    sampling.value.total = filterOptions.value.total || 0
  } else {
    sampling.value.active = false
  }

  filtersModalOpen.value = false
  search()
}

function resetFiltersToAll() {
  filterForm.value.org = 0
  filterForm.value.group = 0
  filterForm.value.dates = []
  filterForm.value.actorIds = []
  filterForm.value.samplingEnabled = false

  applied.value.org = 0
  applied.value.group = 0
  applied.value.dates = []
  applied.value.actorIds = []
  applied.value.start = ''
  applied.value.end = ''

  sampling.value.active = false
  filtersModalOpen.value = false
  search()
}

function exitSampling() {
  sampling.value.active = false
  ElMessage.info('已退出抽查模式')
}

// 批量通过（全通过）
function openBatchApprove() {
  if (saving.value || loading.value || !items.value.length) return
  batchApproveOpen.value = true
}

async function submitBatchApprove() {
  if (saving.value) return
  saving.value = true
  error.value = ''
  try {
    const res = await api('/reviews/batch', 'POST', {
      decision: 'APPROVED',
      note: '抽查批量通过',
      org_id: applied.value.org,
      group_id: applied.value.group,
      actor_ids: applied.value.actorIds,
      dates: applied.value.dates,
      start_date: applied.value.start,
      end_date: applied.value.end
    })
    const count = res?.count || 0
    if (sampling.value.active) {
      sampling.value.approved += count
      sampling.value.reviewed += count
    }
    batchApproveOpen.value = false
    ElMessage.success(`批量通过成功，已通过 ${count} 条账号`)
    lastResult.value = `批量通过 ${count} 条账号`
    await load()
  } catch (e) {
    ElMessage.error('批量通过失败：' + (e as Error).message)
    error.value = (e as Error).message
  } finally {
    saving.value = false
  }
}

// 批量驳回（全驳回）
function openBatchReject() {
  if (saving.value || loading.value) return
  batchRejectReasons.value = []
  batchRejectCustom.value = ''
  batchRejectOpen.value = true
}

async function submitBatchReject() {
  if (!batchRejectNote.value) {
    ElMessage.warning('请选择驳回原因或填写说明')
    return
  }
  if (batchRejectNote.value.length > 1000) {
    ElMessage.warning('驳回原因合计不能超过1000字')
    return
  }

  batchRejectSubmitting.value = true
  saving.value = true
  error.value = ''
  try {
    const res = await api('/reviews/batch', 'POST', {
      decision: 'REJECTED',
      note: batchRejectNote.value,
      org_id: applied.value.org,
      group_id: applied.value.group,
      actor_ids: applied.value.actorIds,
      dates: applied.value.dates,
      start_date: applied.value.start,
      end_date: applied.value.end
    })
    const count = res?.count || 0
    if (sampling.value.active) {
      sampling.value.rejected += count
      sampling.value.reviewed += count
    }
    batchRejectOpen.value = false
    ElMessage.success(`批量驳回成功，已驳回 ${count} 条账号`)
    lastResult.value = `批量驳回 ${count} 条账号`
    await load()
  } catch (e) {
    ElMessage.error('批量驳回失败：' + (e as Error).message)
    error.value = (e as Error).message
  } finally {
    batchRejectSubmitting.value = false
    saving.value = false
  }
}

const items = ref<any[]>([]),
  selected = ref<any>(null),
  error = ref(''),
  loading = ref(false),
  saving = ref(false),
  before = ref(0),
  trail = ref<number[]>([])
const currentAccount = computed(
  () =>
    selected.value || {
      id: 0,
      platform: '',
      nickname: '',
      account_id: '',
      followers: null,
      works: '',
      imported_at: '',
      homepage: '',
      group_name: '',
      creator_name: '',
      org_name: ''
    }
)
let sequence = 0

async function load() {
  const seq = ++sequence
  loading.value = true
  error.value = ''
  if (props.mode === 'reviews') selected.value = null
  const params = new URLSearchParams(
    props.mode === 'reviews'
      ? {
          org_id: String(applied.value.org),
          group_id: String(applied.value.group),
          actor_ids: applied.value.actorIds.join(','),
          dates: applied.value.dates.join(','),
          start_date: applied.value.start,
          end_date: applied.value.end
        }
      : { decision: decision.value, before: String(before.value) }
  )
  try {
    const data = await api(
      (props.mode === 'reviews' ? '/reviews?' : '/review-logs?') + params,
      'GET',
      undefined,
      undefined,
      reviewLoadTimeout
    )
    if (seq !== sequence) return
    items.value = data || []
    selected.value = items.value[0] || null
    if (sampling.value.active && sampling.value.total === 0 && items.value.length > 0) {
      sampling.value.total = items.value.length
    }
  } catch (e) {
    if (seq === sequence) {
      items.value = []
      selected.value = null
      error.value = (e as Error).message
    }
  } finally {
    if (seq === sequence) loading.value = false
  }
}

function search() {
  if (saving.value) return
  before.value = 0
  trail.value = []
  void load()
}

async function decide(decision: string, reviewNote = '') {
  if (saving.value || loading.value || !selected.value) return
  if (decision === 'REJECTED' && !reviewNote.trim()) {
    ElMessage.warning('请填写驳回原因')
    return
  }
  saving.value = true
  error.value = ''
  try {
    await api('/accounts/' + selected.value.id + '/review', 'POST', { decision, note: reviewNote })
    rejectOpen.value = false
    lastResult.value =
      selected.value.nickname + (decision === 'APPROVED' ? ' · 已通过' : ' · 已驳回')
    if (sampling.value.active) {
      if (decision === 'APPROVED') sampling.value.approved++
      else sampling.value.rejected++
      sampling.value.reviewed++
    }
    await load()
  } catch (e) {
    error.value = (e as Error).message
  } finally {
    saving.value = false
  }
}

function next() {
  if (loading.value || !items.value.length) return
  trail.value.push(before.value)
  before.value = items.value[items.value.length - 1].id
  void load()
}
function previous() {
  if (loading.value || !trail.value.length) return
  before.value = trail.value.pop() || 0
  void load()
}
const date = (value: string) =>
  new Date(value).toLocaleString('zh-CN', { timeZone: 'Asia/Shanghai', hour12: false })

watch(() => props.mode, search)
onMounted(load)
</script>

<template>
  <section class="review-page" :class="{ 'review-workspace': mode === 'reviews' }">
    <section v-if="mode === 'reviews'" class="review-context">
      <div class="context-pill current-user">
        <span class="review-user-avatar" aria-hidden="true">{{
          (user.nickname || user.username).slice(0, 1)
        }}</span>
        <span class="review-user-name">
          <b>{{ user.nickname || user.username }}</b>
          <small>{{ user.org_name || '未分配机构' }} · 高级管理员</small>
        </span>
      </div>
      <nav class="context-navigation" aria-label="审核导航">
        <el-button :icon="Filter" type="primary" :disabled="saving" @click="openFilterModal">
          数据筛选
          <span v-if="sampling.active" class="sampling-badge-dot" title="抽查模式生效中"></span>
        </el-button>
        <el-button :icon="Document" :disabled="saving" @click="emit('navigate', 'review-logs')"
          >审核日志</el-button
        >
        <el-button :icon="HomeFilled" :disabled="saving" @click="emit('navigate', 'accounts')"
          >返回首页</el-button
        >
      </nav>

      <div class="context-pill filter-summary">
        <span>筛选</span>
        <b>{{ orgName }}</b>
        <span v-if="groupName" class="sub-org-badge">{{ groupName }}</span>
        <span class="pill-divider">|</span>
        <span>
          {{
            applied.dates.length
              ? `已选 ${applied.dates.length} 个日期`
              : applied.start || applied.end
                ? (applied.start || '不限') + ' 至 ' + (applied.end || '不限')
                : '全部日期'
          }}
        </span>
        <span v-if="applied.actorIds.length" class="user-filter-tag">
          已选 {{ applied.actorIds.length }} 位用户
        </span>
        <span v-if="sampling.active" class="sampling-active-pill">抽查模式进行中</span>
      </div>
      <p v-if="lastResult" class="last-result" role="status" aria-live="polite">{{ lastResult }}</p>
    </section>

    <div v-else class="review-heading">
      <div>
        <p>
          {{ user.role === 'SUPER_ADMIN' ? '全部机构审核记录' : '本机构审核记录' }} · 按审核时间倒序
        </p>
      </div>
      <div class="log-result-tools">
        <el-select
          v-model="decision"
          aria-label="审核结果"
          :disabled="downloading"
          @change="search"
        >
          <el-option label="全部结果" value="" />
          <el-option label="通过" value="APPROVED" />
          <el-option label="驳回" value="REJECTED" />
        </el-select>
        <el-button :icon="Download" type="primary" :loading="downloading" @click="downloadLogs"
          >下载数据</el-button
        >
      </div>
    </div>

    <el-alert class="review-error" v-if="error" :title="error" type="error" :closable="false" />

    <div v-if="mode === 'reviews'" class="review-layout" :aria-busy="loading">
      <!-- 抽查模式右上角控制台卡片 (参考截图 3) -->
      <aside v-if="sampling.active" class="sampling-console-card">
        <div class="sampling-console-top">
          <span class="sampling-console-title">抽查模式</span>
          <span class="sampling-console-batch">批次: {{ sampling.batchNo }}</span>
        </div>
        <div class="sampling-console-metric">
          <span
            >抽查已审核: <b>{{ sampling.reviewed }}</b> 条</span
          >
          <span v-if="sampling.total" class="sampling-total-tag"
            >（总计 {{ sampling.total }}）</span
          >
        </div>
        <div class="sampling-console-progress">
          <div class="progress-track">
            <div class="progress-bar" :style="{ width: progressPct + '%' }"></div>
          </div>
        </div>
        <div class="sampling-console-stats">
          <span class="stat-approved"
            >合格 <b>{{ sampling.approved }}</b></span
          >
          <span class="stat-rejected"
            >驳回 <b>{{ sampling.rejected }}</b></span
          >
          <span class="stat-rate"
            >通过率 <b>{{ passRate }}%</b></span
          >
        </div>
        <div class="sampling-console-actions">
          <button type="button" class="s-btn s-btn-exit" @click="exitSampling">退出</button>
          <button
            type="button"
            class="s-btn s-btn-reject"
            :disabled="saving || loading || !items.length"
            @click="openBatchReject"
          >
            全驳回
          </button>
          <button
            type="button"
            class="s-btn s-btn-approve"
            :disabled="saving || loading || !items.length"
            @click="openBatchApprove"
          >
            全通过
          </button>
        </div>
      </aside>

      <section v-show="selected" class="panel review-detail">
        <div class="review-detail-heading">
          <div class="account-identity">
            <span
              class="account-platform-icon"
              :class="{ 'is-douyin': currentAccount.platform === '抖音' }"
            >
              <img
                v-show="currentAccount.platform === '抖音' || currentAccount.platform === '小红书'"
                :src="
                  currentAccount.platform === '抖音'
                    ? '/platforms/douyin.png'
                    : '/platforms/xiaohongshu.png'
                "
                :alt="currentAccount.platform"
              />
              <span
                v-show="currentAccount.platform !== '抖音' && currentAccount.platform !== '小红书'"
                >{{ currentAccount.platform || '账号' }}</span
              >
            </span>
            <div>
              <h2>{{ currentAccount.nickname }}</h2>
            </div>
          </div>
        </div>

        <dl class="review-facts">
          <div>
            <dt>账号 ID</dt>
            <dd>{{ currentAccount.account_id }}</dd>
          </div>
          <div>
            <dt>粉丝数</dt>
            <dd>
              {{
                currentAccount.followers == null
                  ? '未提供'
                  : Number(currentAccount.followers).toLocaleString()
              }}
            </dd>
          </div>
          <div>
            <dt>作品数</dt>
            <dd>{{ currentAccount.works?.trim() || '未提供' }}</dd>
          </div>
          <div>
            <dt>导入时间</dt>
            <dd>{{ date(currentAccount.imported_at) }}</dd>
          </div>
        </dl>

        <div class="review-homepage">
          <div class="homepage-caption">
            <span class="homepage-link-icon" aria-hidden="true">
              <svg
                viewBox="0 0 24 24"
                fill="none"
                stroke="currentColor"
                stroke-width="1.7"
                stroke-linecap="round"
              >
                <path
                  d="m10 13 4-4m-6 6-1 1a4 4 0 0 1-6-6l4-4a4 4 0 0 1 6 0m2 2 1-1a4 4 0 0 1 6 6l-4 4a4 4 0 0 1-6 0"
                  transform="translate(1 1)"
                />
              </svg>
            </span>
            <div>
              <h3>账号主页</h3>
              <a
                v-show="/^https?:\/\//.test(currentAccount.homepage)"
                class="homepage-url"
                :href="currentAccount.homepage"
                target="_blank"
                rel="noopener noreferrer"
                >{{ currentAccount.homepage }}</a
              >
              <p v-show="!/^https?:\/\//.test(currentAccount.homepage)">未提供有效主页链接</p>
            </div>
          </div>
          <a
            v-show="/^https?:\/\//.test(currentAccount.homepage)"
            :href="currentAccount.homepage"
            target="_blank"
            rel="noopener noreferrer"
            :aria-label="'访问' + currentAccount.nickname + '的主页（新窗口打开）'"
            >访问主页 <span aria-hidden="true">↗</span></a
          >
          <span v-show="!/^https?:\/\//.test(currentAccount.homepage)" class="homepage-unavailable"
            >暂无有效链接</span
          >
        </div>

        <!-- 制作者信息板块 (参考截图 3) -->
        <div class="review-maker-box">
          <div class="maker-field">
            <span class="maker-label">制作者:</span>
            <strong class="maker-val">{{ currentAccount.creator_name || '未提供' }}</strong>
          </div>
          <div class="maker-field">
            <span class="maker-label">机构:</span>
            <strong class="maker-val">{{
              currentAccount.group_name
                ? currentAccount.org_name + ' / ' + currentAccount.group_name
                : currentAccount.org_name || '未提供'
            }}</strong>
          </div>
          <div class="maker-field">
            <span class="maker-label">制作时间:</span>
            <span class="maker-val-time">{{ date(currentAccount.imported_at) }}</span>
          </div>
        </div>

        <footer class="review-actions">
          <span>提交后将自动切换至下一位待审账号</span>
          <el-button :icon="Close" type="danger" :disabled="saving || loading" @click="openReject"
            >审核驳回</el-button
          >
          <el-button
            :icon="Check"
            type="success"
            :loading="saving"
            :disabled="loading"
            @click="decide('APPROVED')"
            >审核通过</el-button
          >
        </footer>
      </section>

      <section v-show="!selected" class="panel review-detail review-idle" aria-live="polite">
        <div class="idle-topline">
          <span>审核任务</span
          ><span class="sync-label">{{
            error ? '加载异常' : loading ? '正在同步' : '已同步'
          }}</span>
        </div>
        <div class="idle-content">
          <div class="idle-symbol" :class="{ warning: error, loading }" aria-hidden="true">
            <span v-show="loading" class="review-spinner"></span>
            <span v-show="!loading">{{ error ? '!' : hasFilters ? '⌕' : '✓' }}</span>
          </div>
          <h2>
            {{
              error
                ? '暂时无法加载账号'
                : loading
                  ? '正在获取待审账号'
                  : hasFilters
                    ? '没有匹配的待审账号'
                    : '待审任务已清空'
            }}
          </h2>
          <p>
            {{
              error
                ? '请重试加载，已保存的审核结果不受影响。'
                : hasFilters
                  ? '试试调整机构、用户或日期筛选，查看其他待审账号。'
                  : '新账号入库后，即可在这里继续审核。'
            }}
          </p>
          <div class="idle-buttons">
            <el-button
              v-show="hasFilters && !error"
              type="primary"
              :disabled="loading"
              @click="resetFiltersToAll"
              >清空筛选</el-button
            >
            <el-button v-show="error" type="primary" :loading="loading" @click="search"
              >重新加载</el-button
            >
            <el-button
              v-show="!hasFilters && !error && !loading"
              type="primary"
              @click="emit('navigate', 'review-logs')"
              >查看审核日志</el-button
            >
            <el-button v-show="!loading" @click="emit('navigate', 'dashboard')"
              >数据看板 ↗</el-button
            >
          </div>
        </div>
      </section>
    </div>

    <section v-else class="panel review-log-results" :aria-busy="loading">
      <div v-if="loading" class="review-log-loading" role="status">
        <span class="review-spinner" aria-hidden="true"></span>正在加载审核记录
      </div>
      <el-table :data="items" max-height="58vh" empty-text="暂无审核记录">
        <el-table-column prop="nickname" label="账号昵称" min-width="150" />
        <el-table-column prop="account_id" label="账号 ID" min-width="150" />
        <el-table-column prop="org_name" label="机构" min-width="110" />
        <el-table-column prop="reviewer" label="审核人" min-width="100" />
        <el-table-column label="结果" width="90">
          <template #default="{ row }"
            ><el-tag :type="row.decision === 'APPROVED' ? 'success' : 'danger'">{{
              row.decision === 'APPROVED' ? '通过' : '驳回'
            }}</el-tag></template
          >
        </el-table-column>
        <el-table-column prop="note" label="审核意见" min-width="240" />
        <el-table-column label="审核时间" width="175">
          <template #default="{ row }">{{ date(row.created_at) }}</template>
        </el-table-column>
      </el-table>
      <div class="pager">
        <el-button :disabled="!trail.length || loading" @click="previous">上一页</el-button>
        <span>第 {{ trail.length + 1 }} 页</span>
        <el-button :disabled="items.length < 50 || loading" @click="next">下一页</el-button>
      </div>
    </section>

    <!-- 单条审核驳回弹窗 -->
    <el-dialog
      v-model="rejectOpen"
      title="请选择驳回理由（或填写自定义）"
      width="min(760px, 94vw)"
      align-center
      append-to-body
      :close-on-click-modal="false"
      :close-on-press-escape="!saving"
      :show-close="!saving"
      :before-close="
        (done: any) => {
          if (!saving) done()
        }
      "
    >
      <p class="reject-account">
        正在驳回：<strong>{{ selected?.nickname }}</strong
        ><span>可选择多个原因</span>
      </p>
      <div class="reject-options">
        <button
          v-for="reason in rejectionOptions"
          :key="reason"
          :class="{ selected: rejectReasons.includes(reason) }"
          :aria-pressed="rejectReasons.includes(reason)"
          :disabled="saving"
          @click="toggleReason(reason)"
        >
          {{ reason }}
        </button>
      </div>
      <label class="reject-label" for="reject-custom">自定义驳回理由（可选）</label>
      <el-input
        id="reject-custom"
        v-model="rejectCustom"
        :disabled="saving"
        type="textarea"
        :rows="3"
        maxlength="1000"
        show-word-limit
        placeholder="填写更具体的说明，可与上方原因组合使用"
      />
      <p class="reject-hint">
        {{ rejectionNote.length }} / 1000 字 · 提交后记录原因并切换至下一位待审账号
      </p>
      <template #footer>
        <el-button :disabled="saving" @click="rejectOpen = false">取消</el-button>
        <el-button
          type="danger"
          :loading="saving"
          :disabled="loading || !rejectionNote || rejectionNote.length > 1000"
          @click="submitReject"
          >提交驳回</el-button
        >
      </template>
    </el-dialog>

    <el-dialog
      v-model="batchApproveOpen"
      title="确认全部通过"
      width="min(520px, 94vw)"
      align-center
      append-to-body
      :close-on-click-modal="false"
      :close-on-press-escape="!saving"
      :show-close="!saving"
      class="batch-approve-dialog"
      :before-close="
        (done: any) => {
          if (!saving) done()
        }
      "
    >
      <div class="batch-approve-body">
        <p>将把当前抽查范围内尚未审核的账号全部标记为通过。</p>
        <dl>
          <div>
            <dt>机构</dt>
            <dd>{{ groupName ? orgName + ' / ' + groupName : orgName }}</dd>
          </div>
          <div>
            <dt>日期</dt>
            <dd>{{ applied.dates.length ? applied.dates.join('、') : '全部日期' }}</dd>
          </div>
          <div>
            <dt>待通过</dt>
            <dd>
              {{
                batchApproveRemaining ? batchApproveRemaining + ' 条' : '当前筛选下的全部待审账号'
              }}
            </dd>
          </div>
        </dl>
      </div>
      <template #footer>
        <div class="batch-approve-footer">
          <el-button :disabled="saving" @click="batchApproveOpen = false">取消</el-button>
          <el-button type="success" :loading="saving" @click="submitBatchApprove"
            >确定全部通过</el-button
          >
        </div>
      </template>
    </el-dialog>

    <!-- 批量驳回弹窗 (全驳回) -->
    <el-dialog
      v-model="batchRejectOpen"
      title="抽查批量驳回确认"
      width="min(760px, 94vw)"
      align-center
      append-to-body
      :close-on-click-modal="false"
      :close-on-press-escape="!batchRejectSubmitting"
      :show-close="!batchRejectSubmitting"
      :before-close="
        (done: any) => {
          if (!batchRejectSubmitting) done()
        }
      "
    >
      <p class="reject-account">
        正在批量驳回当前抽查范围下的全部待审账号
        <span>共计待处理</span>
      </p>
      <div class="reject-options">
        <button
          v-for="reason in rejectionOptions"
          :key="reason"
          :class="{ selected: batchRejectReasons.includes(reason) }"
          :aria-pressed="batchRejectReasons.includes(reason)"
          :disabled="batchRejectSubmitting"
          @click="toggleBatchReason(reason)"
        >
          {{ reason }}
        </button>
      </div>
      <label class="reject-label" for="batch-reject-custom">自定义驳回理由（可选）</label>
      <el-input
        id="batch-reject-custom"
        v-model="batchRejectCustom"
        :disabled="batchRejectSubmitting"
        type="textarea"
        :rows="3"
        maxlength="1000"
        show-word-limit
        placeholder="填写更具体的说明，可与上方原因组合使用"
      />
      <p class="reject-hint">
        {{ batchRejectNote.length }} / 1000 字 · 提交后将当前筛选范围账号全部置为驳回并释放查重键
      </p>
      <template #footer>
        <el-button :disabled="batchRejectSubmitting" @click="batchRejectOpen = false"
          >取消</el-button
        >
        <el-button
          type="danger"
          :loading="batchRejectSubmitting"
          :disabled="!batchRejectNote || batchRejectNote.length > 1000"
          @click="submitBatchReject"
          >确认全部驳回</el-button
        >
      </template>
    </el-dialog>

    <!-- 筛选 (机构 / 日期 / 用户) 弹窗 (严格参考截图 2) -->
    <el-dialog
      v-model="filtersModalOpen"
      title="筛选（机构 / 日期 / 用户）"
      width="min(860px, 96vw)"
      top="5vh"
      append-to-body
      :close-on-click-modal="false"
      custom-class="custom-filter-dialog"
    >
      <div class="filter-modal-content" v-loading="filterLoading">
        <!-- 一级机构 -->
        <div class="filter-row">
          <label class="filter-row-label">一级机构</label>
          <div class="filter-row-control">
            <el-select v-model="filterForm.org" placeholder="请选择" @change="onOrgChange">
              <el-option label="全部机构" :value="0" />
              <el-option
                v-for="o in organizations.filter((o) => o.kind === 'SUPPLIER')"
                :key="o.id"
                :label="o.name"
                :value="o.id"
              />
            </el-select>
          </div>
        </div>

        <!-- 二级机构 -->
        <div class="filter-row">
          <label class="filter-row-label">二级机构</label>
          <div class="filter-row-control">
            <el-select v-model="filterForm.group" placeholder="全部机构" @change="onGroupChange">
              <el-option label="全部机构" :value="0" />
              <el-option v-for="g in availableGroups" :key="g.id" :label="g.name" :value="g.id" />
            </el-select>
          </div>
        </div>

        <!-- 制作日期 -->
        <div class="filter-row">
          <label class="filter-row-label">制作日期</label>
          <div class="filter-row-control">
            <select multiple class="date-multi-select" @change="onDateChange">
              <option
                v-for="d in filterOptions.dates"
                :key="d.date"
                :value="d.date"
                :selected="filterForm.dates.includes(d.date)"
              >
                {{ d.date }} ({{ d.count }}条)
              </option>
            </select>
            <div class="field-hint">按住 Ctrl/Command 可多选；未选择则默认全部日期。</div>
          </div>
        </div>

        <!-- 指定用户 -->
        <div class="filter-row user-filter-row">
          <label class="filter-row-label">指定用户</label>
          <div class="filter-row-control">
            <div class="user-filter-header">
              <span>仅复审所选用户的待审数据（默认全选=全部用户）</span>
              <div class="user-action-buttons">
                <button type="button" class="user-btn-text" @click="selectAllUsers">全选</button>
                <button type="button" class="user-btn-text" @click="clearAllUsers">全不选</button>
              </div>
            </div>
            <div v-if="filterOptions.users.length" class="user-checkbox-grid">
              <label
                v-for="u in filterOptions.users"
                :key="u.id"
                class="user-card-checkbox"
                :class="{ checked: filterForm.actorIds.includes(u.id) }"
              >
                <input
                  type="checkbox"
                  :checked="filterForm.actorIds.includes(u.id)"
                  @change="toggleUser(u.id)"
                />
                <span class="user-name">{{ u.name }}</span>
                <span class="user-count">({{ u.count }})</span>
              </label>
            </div>
            <div v-else class="empty-user-tip">当前筛选机构下暂无待审用户</div>
          </div>
        </div>

        <!-- 抽查模式 (核心红框功能) -->
        <div class="filter-row sampling-mode-row">
          <label class="filter-row-label">抽查模式</label>
          <div class="filter-row-control">
            <label class="sampling-checkbox-label">
              <input type="checkbox" v-model="filterForm.samplingEnabled" />
              <strong>开启抽查模式（保存并刷新后生效）</strong>
            </label>
            <p class="sampling-explain">
              开启后将保存本次筛选作为抽查快照，并在右上角显示抽查进度；可一键“全通过/全驳回”或随时退出。
            </p>
          </div>
        </div>
      </div>

      <template #footer>
        <div class="filter-dialog-footer">
          <span class="footer-tip">可筛选旗下机构、日期与制作用户。</span>
          <div class="footer-buttons">
            <el-button @click="resetFiltersToAll">清空为全部</el-button>
            <el-button type="primary" @click="applyFiltersAndRefresh">保存并刷新</el-button>
          </div>
        </div>
      </template>
    </el-dialog>
  </section>
</template>

<style scoped>
.review-page {
  width: 100%;
  min-width: 0;
  margin: 0 auto;
  color: #293b53;
  box-sizing: border-box;
}
.review-workspace {
  max-width: min(1384px, calc(100vw - 56px));
  display: flex;
  flex-direction: column;
  align-items: stretch;
  gap: 24px;
  padding: 0 0 24px;
}
.review-context {
  box-sizing: border-box;
  width: 100%;
  background: #ffffff;
  border: 1px solid #e5eaf1;
  border-radius: 16px;
  padding: 18px 24px;
  display: grid;
  grid-template-columns: minmax(0, 1fr) auto;
  gap: 14px 20px;
  box-shadow: 0 3px 16px #283c5605;
}
.current-user {
  display: flex;
  align-items: center;
  gap: 11px;
  min-width: 0;
}
.review-user-avatar {
  width: 36px;
  height: 36px;
  display: grid;
  place-items: center;
  border-radius: 11px;
  background: #eef3fb;
  color: #6783ae;
  font-size: 16px;
  font-weight: 600;
}
.review-user-name {
  display: flex;
  flex-direction: column;
  gap: 4px;
}
.review-user-name b {
  font-size: 14px;
  font-weight: 600;
}
.review-user-name small {
  font-size: 12px;
  color: #8b98aa;
}
.context-navigation {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}
.context-navigation :deep(.el-button) {
  margin: 0;
  height: 40px;
  border-radius: 10px;
  box-shadow: none;
  padding: 0 16px;
  font-size: 14px;
  position: relative;
}
.context-navigation :deep(.el-button--primary) {
  background: #edf3ff;
  color: #456fb0;
  border-color: #cfddf4;
}
.sampling-badge-dot {
  position: absolute;
  top: 7px;
  right: 7px;
  width: 7px;
  height: 7px;
  border-radius: 50%;
  background: #e05252;
}

.filter-summary {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px;
  font-size: 13px;
  color: #8391a5;
  grid-column: 1/-1;
}
.filter-summary b {
  font-weight: 500;
  color: #50657f;
}
.sub-org-badge {
  display: inline-block;
  padding: 1px 6px;
  border-radius: 4px;
  background: #edf2fa;
  color: #4f6d97;
  font-size: 12px;
}
.user-filter-tag {
  background: #f3f6fa;
  padding: 1px 8px;
  border-radius: 6px;
  font-size: 12px;
  color: #5c708c;
}
.sampling-active-pill {
  background: #e8f4ec;
  color: #2c7d54;
  border: 1px solid #c2e2cf;
  padding: 2px 8px;
  border-radius: 6px;
  font-size: 12px;
  font-weight: 600;
}
.pill-divider {
  color: #ccd4df;
}
.last-result {
  grid-column: 1/-1;
  margin: 0;
  color: #46876c;
  font-size: 11px;
  padding-top: 10px;
  border-top: 1px solid #edf1f6;
}

/* 抽查模式右上角悬浮控制卡片 (参考截图 3) */
.sampling-console-card {
  box-sizing: border-box;
  width: 100%;
  max-width: 320px;
  margin-left: auto;
  margin-bottom: 16px;
  background: #ffffff;
  border: 1px solid #e1e7ef;
  border-radius: 12px;
  padding: 16px 18px;
  box-shadow: 0 8px 24px rgba(36, 54, 80, 0.08);
  animation: review-enter 0.2s ease-out;
}
.sampling-console-top {
  display: flex;
  justify-content: space-between;
  align-items: center;
  margin-bottom: 10px;
}
.sampling-console-title {
  font-size: 15px;
  font-weight: 700;
  color: #24364c;
}
.sampling-console-batch {
  font-size: 11px;
  font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace;
  color: #7e8e9f;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  max-width: 200px;
}
.sampling-console-metric {
  font-size: 13px;
  color: #4f6278;
  margin-bottom: 8px;
}
.sampling-console-metric b {
  font-size: 16px;
  color: #25374b;
  margin: 0 2px;
}
.sampling-total-tag {
  font-size: 12px;
  color: #8c9cae;
  margin-left: 6px;
}
.sampling-console-progress {
  margin-bottom: 12px;
}
.progress-track {
  width: 100%;
  height: 7px;
  background: #e9edf3;
  border-radius: 4px;
  overflow: hidden;
}
.progress-bar {
  height: 100%;
  background: linear-gradient(90deg, #4d8ee9, #36b37e);
  border-radius: 4px;
  transition: width 0.3s ease;
}
.sampling-console-stats {
  display: flex;
  align-items: center;
  justify-content: space-between;
  font-size: 12px;
  padding-bottom: 12px;
  border-bottom: 1px solid #edf2f7;
  margin-bottom: 12px;
}
.stat-approved {
  color: #288257;
}
.stat-approved b {
  font-weight: 700;
}
.stat-rejected {
  color: #c93b3b;
}
.stat-rejected b {
  font-weight: 700;
}
.stat-rate {
  color: #356ec3;
}
.stat-rate b {
  font-weight: 700;
}
.sampling-console-actions {
  display: flex;
  gap: 8px;
  justify-content: flex-end;
}
.s-btn {
  cursor: pointer;
  border-radius: 6px;
  font-size: 13px;
  font-weight: 500;
  padding: 6px 12px;
  transition: all 0.15s;
}
.s-btn-exit {
  background: #fff;
  border: 1px solid #d4dde8;
  color: #5a6e85;
}
.s-btn-exit:hover {
  background: #f5f8fb;
  border-color: #b8c7db;
}
.s-btn-reject {
  background: #fff3f3;
  border: 1px solid #f0b8b8;
  color: #d13d3d;
}
.s-btn-reject:hover:not(:disabled) {
  background: #ffe7e7;
  border-color: #e49b9b;
}
.s-btn-approve {
  background: #eaf7f0;
  border: 1px solid #b7e3ca;
  color: #248654;
}
.s-btn-approve:hover:not(:disabled) {
  background: #daf0e3;
  border-color: #99d5b2;
}
.s-btn:disabled {
  opacity: 0.5;
  cursor: not-allowed;
}

.review-layout {
  width: 100%;
  min-width: 0;
}
.review-detail {
  box-sizing: border-box;
  width: 100%;
  padding: 0 !important;
  margin: 0 !important;
  border: 1px solid #dfe6f0;
  border-radius: 18px;
  overflow: hidden;
  background: #fff;
  box-shadow: 0 10px 35px #263e5c07;
  animation: review-enter 0.22s ease-out;
}
.review-detail-heading {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 20px;
  padding: 24px 32px;
  background: radial-gradient(ellipse at 10% 0%, #edf3ff 0%, #f9fbff 48%, #fff 85%);
  border-bottom: 1px solid #edf1f6;
}
.account-identity {
  display: flex;
  align-items: center;
  gap: 16px;
  min-width: 0;
}
.account-identity > div {
  min-width: 0;
}
.review-detail-heading h2 {
  font-size: 26px;
  line-height: 1.3;
  margin: 0;
  letter-spacing: -0.5px;
  overflow-wrap: anywhere;
  color: #293d59;
}
.review-facts {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  margin: 0 32px;
  padding: 20px 0;
  border-bottom: 1px solid #edf1f6;
  gap: 16px 24px;
}
.review-facts > div {
  min-width: 0;
  padding: 16px 20px;
  background: #f7f9fc;
  border-radius: 10px;
}
.review-facts dt {
  font-size: 13px;
  color: #8d9bae;
  margin-bottom: 8px;
}
.review-facts dd {
  font-family: var(--font-metric);
  font-size: 20px;
  font-weight: 600;
  line-height: 1.4;
  color: #4c617c;
  margin: 0;
  overflow-wrap: anywhere;
  font-variant-numeric: tabular-nums;
}
.review-facts > div:nth-child(2) dd {
  color: #345580;
  white-space: nowrap;
}

.review-homepage {
  margin: 0 32px;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 20px;
  padding: 18px 0;
  background: transparent;
  border-bottom: 1px solid #edf1f6;
}
.homepage-caption {
  display: flex;
  align-items: center;
  gap: 12px;
}
.homepage-link-icon {
  width: 36px;
  height: 36px;
  display: grid;
  place-items: center;
  border-radius: 10px;
  background: #f0f4fa;
  color: #7086a8;
}
.homepage-link-icon svg {
  width: 19px;
  height: 19px;
}
.review-homepage h3 {
  font-size: 16px;
  margin: 0 0 4px;
  font-weight: 600;
  color: #354a66;
}
.review-homepage p {
  margin: 0;
  font-size: 13px;
  color: #8a99ad;
  line-height: 1.6;
}
.review-homepage a {
  display: inline-flex;
  align-items: center;
  gap: 14px;
  white-space: nowrap;
  color: #3568c5;
  background: #f5f8ff;
  border: 1px solid #dce6f8;
  padding: 13px 20px;
  border-radius: 10px;
  font-size: 14px;
  font-weight: 600;
  text-decoration: none;
  transition:
    background 0.16s,
    border-color 0.16s;
}
.review-homepage a span {
  font-size: 17px;
  line-height: 1;
}
.review-homepage a:hover {
  background: #eaf1ff;
  border-color: #adc6f0;
}
.review-homepage a:focus-visible {
  outline: 2px solid #628cee;
  outline-offset: 3px;
}
.homepage-unavailable {
  font-size: 12px;
  color: #98a3b3;
}

/* 制作者信息展示框 (参考截图 3) */
.review-maker-box {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 12px 24px;
  padding: 16px 32px;
  background: #fdfefe;
  color: #617289;
  border-bottom: 1px solid #edf1f6;
}
.maker-field {
  display: flex;
  align-items: center;
  gap: 8px;
  min-width: 0;
}
.maker-label {
  font-size: 12px;
  color: #8b99ac;
  flex-shrink: 0;
}
.maker-val {
  font-size: 14px;
  line-height: 1.5;
  color: #283c56;
  font-weight: 600;
  overflow-wrap: anywhere;
}
.maker-val-time {
  font-size: 14px;
  line-height: 1.5;
  color: #495e78;
  font-variant-numeric: tabular-nums;
}

.review-actions {
  margin-top: 0;
  display: flex;
  align-items: center;
  justify-content: flex-end;
  gap: 10px;
  padding: 18px 32px;
  background: #fafbfd;
}
.review-actions > span {
  margin-right: auto;
  color: #8a97a9;
  font-size: 12px;
  line-height: 1.6;
  white-space: nowrap;
}
.review-actions :deep(.el-button) {
  height: 46px;
  min-width: 132px;
  font-size: 15px;
  margin: 0;
  border-radius: 8px;
  box-shadow: none;
  font-weight: 500;
}
.review-actions :deep(.el-button--success) {
  background: #3c826c;
  color: #fff;
  border-color: #3c826c;
}
.review-actions :deep(.el-button--success:hover) {
  background: #31715d;
}
.review-actions :deep(.el-button--danger) {
  background: #fff;
  color: #bc7381;
  border-color: #e7d4d9;
}

.idle-topline {
  display: flex;
  justify-content: space-between;
  padding: 18px 26px;
  border-bottom: 1px solid #edf1f6;
  font-size: 12px;
  color: #8494aa;
}
.idle-content {
  text-align: center;
  padding: 55px 25px 60px;
}
.idle-symbol {
  display: grid;
  place-items: center;
  width: 52px;
  height: 52px;
  border-radius: 16px;
  margin: 0 auto 18px;
  background: #edf6f0;
  color: #4d9476;
  font-size: 25px;
}
.idle-symbol.warning {
  background: #fff4e9;
  color: #b68751;
}
.idle-symbol.loading {
  background: #eef4ff;
  color: #4b78d5;
}
.review-spinner {
  display: block;
  width: 22px;
  height: 22px;
  border: 2px solid #dce7fa;
  border-top-color: #4b78d5;
  border-radius: 50%;
  animation: review-spin 0.75s linear infinite;
}
.idle-topline .sync-label {
  display: inline-flex;
  align-items: center;
  gap: 7px;
}
.idle-topline .sync-label::before {
  content: '';
  width: 7px;
  height: 7px;
  border-radius: 50%;
  background: #8fb0ef;
}
@keyframes review-spin {
  to {
    transform: rotate(360deg);
  }
}
.review-log-results {
  position: relative;
}
.review-log-loading {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 10px;
  min-height: 54px;
  color: #7186a5;
  font-size: 13px;
  border-bottom: 1px solid #edf1f6;
}
.review-log-loading .review-spinner {
  width: 16px;
  height: 16px;
  border-width: 2px;
}
.idle-content h2 {
  font-size: 20px;
  margin: 0 0 12px;
}
.idle-content p {
  font-size: 12px;
  line-height: 1.8;
  color: #8c9cb1;
  margin: 0 auto 24px;
  max-width: 450px;
}
.idle-buttons {
  display: flex;
  gap: 10px;
  justify-content: center;
  flex-wrap: wrap;
}
.idle-buttons :deep(.el-button) {
  margin: 0;
  border-radius: 8px;
}
.review-heading {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 20px;
  margin-bottom: 18px;
}
.review-heading p {
  font-size: 12px;
  color: #8999ae;
  margin: 0;
}
.log-result-tools {
  display: flex;
  gap: 12px;
  align-items: center;
}
.log-result-tools .el-select {
  width: 150px;
}

/* 筛选弹窗排版样式 (参考截图 2) */
.filter-modal-content {
  display: flex;
  flex-direction: column;
  gap: 18px;
  padding: 4px 4px 12px;
}
.filter-row {
  display: grid;
  grid-template-columns: 100px 1fr;
  align-items: flex-start;
  gap: 16px;
}
.filter-row-label {
  font-size: 14px;
  color: #50657f;
  font-weight: 500;
  padding-top: 7px;
}
.filter-row-control {
  min-width: 0;
  width: 100%;
}
.filter-row-control :deep(.el-select) {
  width: 100%;
}

.date-multi-select {
  width: 100%;
  height: 130px;
  border: 1px solid #dcdfe6;
  border-radius: 6px;
  padding: 8px 10px;
  font-size: 13px;
  color: #334455;
  font-family: inherit;
  background: #fff;
  box-sizing: border-box;
}
.date-multi-select option {
  padding: 5px 8px;
  border-radius: 4px;
}
.date-multi-select option:checked {
  background-color: #e6f0ff;
  color: #286cd2;
}
.field-hint {
  font-size: 12px;
  color: #8e9dae;
  margin-top: 6px;
}

.user-filter-row {
  align-items: flex-start;
}
.user-filter-header {
  display: flex;
  justify-content: space-between;
  align-items: center;
  margin-bottom: 10px;
  font-size: 12px;
  color: #78889c;
}
.user-action-buttons {
  display: flex;
  gap: 10px;
}
.user-btn-text {
  background: none;
  border: none;
  color: #3370c8;
  cursor: pointer;
  font-size: 12px;
  padding: 0;
  font-weight: 500;
}
.user-btn-text:hover {
  text-decoration: underline;
}

.user-checkbox-grid {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 8px 10px;
  max-height: 160px;
  overflow-y: auto;
  padding-right: 4px;
}
.user-card-checkbox {
  display: flex;
  align-items: center;
  gap: 6px;
  padding: 8px 10px;
  border: 1px solid #e1e7f0;
  border-radius: 6px;
  background: #fcfdff;
  cursor: pointer;
  font-size: 13px;
  color: #3a4e66;
  transition: all 0.15s;
  user-select: none;
}
.user-card-checkbox:hover {
  border-color: #b5cced;
  background: #f5f9ff;
}
.user-card-checkbox.checked {
  background: #f0f6ff;
  border-color: #9dc1f2;
  color: #225cb2;
}
.user-card-checkbox input[type='checkbox'] {
  cursor: pointer;
  accent-color: #3571cd;
}
.user-name {
  font-weight: 500;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.user-count {
  font-size: 11px;
  color: #8596ab;
}
.user-card-checkbox.checked .user-count {
  color: #4372af;
}
.empty-user-tip {
  font-size: 12px;
  color: #a2b1c2;
  padding: 12px 0;
}

.sampling-mode-row {
  border-top: 1px solid #edf1f6;
  padding-top: 16px;
  margin-top: 4px;
}
.sampling-checkbox-label {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  cursor: pointer;
  font-size: 14px;
  color: #2a3e56;
}
.sampling-checkbox-label input[type='checkbox'] {
  cursor: pointer;
  width: 16px;
  height: 16px;
  accent-color: #3571cd;
}
.sampling-explain {
  margin: 8px 0 0 24px;
  font-size: 12px;
  color: #8494a8;
  line-height: 1.6;
}

.batch-approve-body {
  color: #4c6178;
  font-size: 14px;
  line-height: 1.7;
}
.batch-approve-body p {
  margin: 0 0 14px;
}
.batch-approve-body dl {
  display: grid;
  gap: 8px;
  margin: 0;
  padding: 12px 14px;
  background: #f6f8fb;
  border-radius: 10px;
}
.batch-approve-body div {
  display: grid;
  grid-template-columns: 64px minmax(0, 1fr);
  gap: 8px;
}
.batch-approve-body dt {
  color: #8b98aa;
  font-size: 12px;
}
.batch-approve-body dd {
  margin: 0;
  color: #2c4058;
  overflow-wrap: anywhere;
}
.batch-approve-footer {
  display: flex;
  justify-content: flex-end;
  align-items: center;
  gap: 12px;
  width: 100%;
}
.batch-approve-footer :deep(.el-button) {
  margin: 0;
  height: 40px;
  padding: 0 18px;
  white-space: nowrap;
}
.filter-dialog-footer {
  display: flex;
  justify-content: space-between;
  align-items: center;
  width: 100%;
}
.footer-tip {
  font-size: 12px;
  color: #91a0b3;
}
.footer-buttons {
  display: flex;
  gap: 10px;
}

@keyframes review-enter {
  from {
    opacity: 0;
    transform: translateY(5px);
  }
  to {
    opacity: 1;
    transform: translateY(0);
  }
}
@media (prefers-reduced-motion: reduce) {
  .review-detail {
    animation: none;
  }
  .review-homepage a {
    transition: none;
  }
}
@media (max-width: 760px) {
  .review-context {
    grid-template-columns: 1fr;
    padding: 18px;
  }
  .context-navigation {
    grid-column: 1;
  }
  .review-detail-heading {
    padding: 22px 20px;
  }
  .review-detail-heading h2 {
    font-size: 22px;
  }
  .review-facts {
    grid-template-columns: repeat(2, minmax(0, 1fr));
    margin: 0 20px;
    gap: 12px;
  }
  .review-facts > div {
    padding: 14px 16px;
  }
  .review-homepage {
    margin: 0 20px;
    flex-wrap: wrap;
  }
  .review-maker-box {
    grid-template-columns: 1fr;
    padding: 16px 20px;
    gap: 12px;
  }
  .review-actions {
    padding: 16px 20px;
    flex-wrap: wrap;
  }
  .review-actions > span {
    width: 100%;
    white-space: normal;
  }
  .review-heading {
    align-items: flex-start;
    flex-direction: column;
  }
  .user-checkbox-grid {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
  .filter-row {
    grid-template-columns: 1fr;
    gap: 6px;
  }
}
.reject-account {
  display: flex;
  align-items: center;
  gap: 6px;
  color: #71839a;
  font-size: 13px;
  margin: 0 0 18px;
}
.reject-account strong {
  color: #34475f;
}
.reject-account > span {
  margin-left: auto;
  font-size: 11px;
  color: #95a2b3;
}
.reject-options {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 12px;
  margin-bottom: 22px;
}
.reject-options button {
  display: flex;
  align-items: center;
  justify-content: space-between;
  text-align: left;
  font: inherit;
  font-size: 14px;
  line-height: 1.5;
  color: #41536c;
  background: white;
  border: 1px solid #e1e8f2;
  border-radius: 10px;
  padding: 16px;
  cursor: pointer;
  box-shadow: none;
}
.reject-options button:hover {
  border-color: #b7cbe9;
  background: #f8faff;
}
.reject-options button.selected {
  border-color: #da8694;
  background: #fff5f6;
  color: #b95b6e;
}
.reject-options button:focus-visible {
  outline: 2px solid #678fc5;
  outline-offset: 2px;
}
.reject-label {
  display: block;
  font-size: 12px;
  color: #71839a;
  margin-bottom: 9px;
}
.reject-hint {
  font-size: 11px;
  color: #94a1b2;
  line-height: 1.6;
  margin: 12px 0 0;
}
@media (max-width: 540px) {
  .reject-options {
    grid-template-columns: 1fr;
    gap: 8px;
  }
  .reject-options button {
    padding: 12px;
  }
  .reject-account {
    flex-wrap: wrap;
  }
  .user-checkbox-grid {
    grid-template-columns: 1fr;
  }
}
.account-platform-icon {
  width: 52px;
  height: 52px;
  flex: none;
  display: flex;
  align-items: center;
  justify-content: center;
  overflow: hidden;
  border-radius: 13px;
  background: #eef3fb;
  color: #6783ae;
  font-size: 12px;
}
.account-platform-icon img {
  display: block;
  width: 100%;
  height: 100%;
  object-fit: contain;
  flex: none;
}
.account-platform-icon.is-douyin {
  border-radius: 50%;
  background: #000;
}
.account-platform-icon.is-douyin img {
  width: 127%;
  height: 127%;
  max-width: none;
}
@media (max-width: 760px) {
  .account-platform-icon {
    width: 44px;
    height: 44px;
    border-radius: 12px;
  }
}
.homepage-caption {
  min-width: 0;
  flex: 1;
}
.homepage-caption > div {
  min-width: 0;
}
.homepage-link-icon {
  flex-shrink: 0;
}
.review-homepage .homepage-url {
  display: block;
  white-space: normal;
  overflow-wrap: anywhere;
  padding: 0;
  border: 0;
  border-radius: 0;
  background: transparent;
  font-size: 13px;
  line-height: 1.6;
  font-weight: 400;
  color: #6584af;
}
.review-homepage .homepage-url:hover {
  background: transparent;
  text-decoration: underline;
  color: #3268d5;
}
@media (max-width: 760px) {
  .review-detail-heading h2 {
    font-size: 22px;
  }
  .review-facts {
    padding: 16px 0;
  }
  .review-facts dd {
    font-size: 18px;
  }
  .review-homepage {
    padding: 16px 0;
  }
  .review-actions {
    padding: 16px 20px;
  }
  .review-actions :deep(.el-button) {
    min-width: 116px;
    height: 42px;
  }
  .context-navigation :deep(.el-button) {
    height: 36px;
    padding: 0 12px;
    font-size: 13px;
  }
}
</style>
