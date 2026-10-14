<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { ElMessage } from '../plugins/element'
import { Filter, HomeFilled, Check, Close } from '@element-plus/icons-vue'
import { api } from '../api'
import { date } from '../utils/format'
import { aliasOrgName, allOrgsLabel, orgFieldLabel } from '../utils/orgAlias'

const props = defineProps<{ user: any; organizations: any[]; groups?: any[] }>()
const emit = defineEmits<{ navigate: [page: string] }>()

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

const orgName = computed(() => {
  const name = props.organizations.find((o) => o.id === applied.value.org)?.name
  return name ? aliasOrgName(name, props.organizations, true) : allOrgsLabel(true)
})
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
  saving = ref(false)

function onReviewKey(event: KeyboardEvent) {
  const target = event.target as HTMLElement | null
  if (target && ['INPUT', 'TEXTAREA', 'SELECT'].includes(target.tagName)) return
  if (rejectOpen.value || filtersModalOpen.value) return
  if (event.key === 'r' || event.key === 'R') {
    event.preventDefault()
    openReject()
  } else if ((event.key === 'Enter' || event.key === ' ') && selected.value) {
    if (saving.value || loading.value) return
    event.preventDefault()
    void decide('APPROVED')
  }
}
onMounted(() => window.addEventListener('keydown', onReviewKey))
onUnmounted(() => window.removeEventListener('keydown', onReviewKey))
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
const hasValidHomepage = computed(() => /^https?:\/\//.test(currentAccount.value.homepage))
const orgDisplay = computed(() => {
  const a = currentAccount.value
  const org = aliasOrgName(a.org_name, props.organizations, true)
  return a.group_name ? org + ' / ' + a.group_name : org || '未提供'
})
let sequence = 0

async function load() {
  const seq = ++sequence
  loading.value = true
  error.value = ''
  selected.value = null
  const params = new URLSearchParams({
    org_id: String(applied.value.org),
    group_id: String(applied.value.group),
    actor_ids: applied.value.actorIds.join(','),
    dates: applied.value.dates.join(','),
    start_date: applied.value.start,
    end_date: applied.value.end
  })
  try {
    const data = await api('/reviews?' + params, 'GET', undefined, undefined, reviewLoadTimeout)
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

onMounted(load)
</script>

<template>
  <section class="review-page review-workspace">
    <el-alert class="review-error" v-if="error" :title="error" type="error" :closable="false" />

    <div class="review-layout" :aria-busy="loading">
      <header class="review-context-header review-top-toolbar">
        <div class="context-in-card-left">
          <div class="context-pill current-user">
            <span class="review-user-avatar" aria-hidden="true">{{
              (user.nickname || user.username).slice(0, 1)
            }}</span>
            <span class="review-user-name">
              <b>{{ user.nickname || user.username }}</b>
              <small
                >{{ aliasOrgName(user.org_name, organizations, true) || '未分配组号' }} ·
                高级管理员</small
              >
            </span>
          </div>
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
          <p v-if="lastResult" class="last-result" role="status" aria-live="polite">
            {{ lastResult }}
          </p>
        </div>
        <nav class="context-navigation" aria-label="审核导航">
          <el-button :icon="Filter" type="primary" :disabled="saving" @click="openFilterModal">
            数据筛选
            <span v-if="sampling.active" class="sampling-badge-dot" title="抽查模式生效中"></span>
          </el-button>
          <el-button :icon="HomeFilled" :disabled="saving" @click="emit('navigate', 'accounts')"
            >返回首页</el-button
          >
        </nav>
      </header>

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

      <section class="panel review-detail" :class="{ 'review-idle': !selected }" aria-live="polite">
        <template v-if="selected">
          <div class="review-detail-heading">
            <div class="account-identity">
              <span
                class="account-platform-icon"
                :class="{ 'is-douyin': currentAccount.platform === '抖音' }"
              >
                <img
                  v-show="
                    currentAccount.platform === '抖音' || currentAccount.platform === '小红书'
                  "
                  :src="
                    currentAccount.platform === '抖音'
                      ? '/platforms/douyin.png'
                      : '/platforms/xiaohongshu.png'
                  "
                  :alt="currentAccount.platform"
                />
                <span
                  v-show="
                    currentAccount.platform !== '抖音' && currentAccount.platform !== '小红书'
                  "
                  >{{ currentAccount.platform || '账号' }}</span
                >
              </span>
              <div>
                <h2>{{ currentAccount.nickname }}</h2>
              </div>
            </div>
            <div class="review-heading-meta">
              <div class="review-meta-item review-meta-creator">
                <span class="review-meta-label">制作者</span>
                <span class="review-meta-value">{{ currentAccount.creator_name || '未提供' }}</span>
                <span class="review-meta-time">{{ date(currentAccount.imported_at) }}</span>
              </div>
              <div class="review-meta-item review-meta-org">
                <span class="review-meta-label">{{ orgFieldLabel(true) }}</span>
                <span class="review-meta-value">{{ orgDisplay }}</span>
              </div>
            </div>
          </div>

          <div class="review-detail-body">
            <dl class="review-facts review-account-facts">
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
            </dl>

            <div class="review-homepage-card">
              <span class="homepage-card-label">账号主页</span>
              <div v-if="hasValidHomepage" class="homepage-row">
                <span class="homepage-url" :title="currentAccount.homepage">{{
                  currentAccount.homepage
                }}</span>
                <a
                  class="homepage-visit-btn"
                  :href="currentAccount.homepage"
                  target="_blank"
                  rel="noopener noreferrer"
                  :aria-label="'访问' + currentAccount.nickname + '的主页（新窗口打开）'"
                  >访问主页 <span aria-hidden="true">↗</span></a
                >
              </div>
              <p v-else class="homepage-empty">未提供有效主页链接</p>
            </div>
          </div>

          <footer class="review-actions">
            <span>提交后切换下一位 · Enter 通过 · R 驳回</span>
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
        </template>

        <template v-else>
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
                    ? '试试调整组号、用户或日期筛选，查看其他待审账号。'
                    : '新账号入库后，即可在这里继续审核。'
              }}
            </p>
            <p v-if="!error && !loading && !hasFilters" class="idle-summary">
              本轮已审 {{ sampling.reviewed }} · 通过 {{ sampling.approved }} · 驳回
              {{ sampling.rejected }}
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
              <el-button v-show="!loading" @click="openFilterModal">调整数据筛选</el-button>
              <el-button v-show="!loading" @click="emit('navigate', 'dashboard')"
                >前往数据看板</el-button
              >
              <el-button v-show="!loading" @click="emit('navigate', 'review-logs')"
                >查看审核日志</el-button
              >
            </div>
          </div>
        </template>
      </section>
    </div>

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
            <dt>{{ orgFieldLabel(true) }}</dt>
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
      title="筛选（组号 / 日期 / 用户）"
      width="min(860px, 96vw)"
      align-center
      append-to-body
      :close-on-click-modal="false"
      custom-class="custom-filter-dialog"
    >
      <div class="filter-modal-content" v-loading="filterLoading">
        <!-- 一级机构 -->
        <div class="filter-row">
          <label class="filter-row-label">组号</label>
          <div class="filter-row-control">
            <el-select v-model="filterForm.org" placeholder="请选择" @change="onOrgChange">
              <el-option :label="allOrgsLabel(true)" :value="0" />
              <el-option
                v-for="o in organizations.filter((o) => o.kind === 'SUPPLIER')"
                :key="o.id"
                :label="aliasOrgName(o.name, organizations, true)"
                :value="o.id"
              />
            </el-select>
          </div>
        </div>

        <!-- 二级机构 -->
        <div class="filter-row">
          <label class="filter-row-label">分组</label>
          <div class="filter-row-control">
            <el-select v-model="filterForm.group" placeholder="全部" @change="onGroupChange">
              <el-option label="全部" :value="0" />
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
            <div v-else class="empty-user-tip">当前筛选组号下暂无待审用户</div>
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
          <span class="footer-tip">可筛选组号、日期与制作用户。</span>
          <div class="footer-buttons">
            <el-button @click="resetFiltersToAll">清空为全部</el-button>
            <el-button type="primary" @click="applyFiltersAndRefresh">保存并刷新</el-button>
          </div>
        </div>
      </template>
    </el-dialog>
  </section>
</template>
