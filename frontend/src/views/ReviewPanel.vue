<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { ElDialog } from 'element-plus/es/components/dialog/index'
import { ElSelect, ElOption } from 'element-plus/es/components/select/index'
import 'element-plus/es/components/dialog/style/css'
import 'element-plus/es/components/select/style/css'
import { ElMessage } from '../plugins/element'
import { Filter } from '@element-plus/icons-vue'
import { api } from '../api'
import { date } from '../utils/format'
import { copyText } from '../utils/clipboard'
import { aliasOrgName, allOrgsLabel, orgFieldLabel } from '../utils/orgAlias'

const props = defineProps<{ user: any; organizations: any[]; groups?: any[] }>()
const emit = defineEmits<{ navigate: [page: string]; reviewed: [] }>()

const settingsRules = ref({
  min_followers_douyin: 0,
  min_followers_xiaohongshu: 0,
  min_followers_bilibili: 0,
  min_works: 50
})
async function loadSettingsRules() {
  try {
    const res = await api('/settings')
    if (res) {
      settingsRules.value = {
        min_followers_douyin: Number(res.min_followers_douyin || 0),
        min_followers_xiaohongshu: Number(res.min_followers_xiaohongshu || 0),
        min_followers_bilibili: Number(res.min_followers_bilibili || 0),
        min_works: Number(res.min_works ?? 50)
      }
    }
  } catch {
    // 忽略设置拉取失败，不影响审核提交
  }
}

const lastResult = ref('')
const rejectReasons = ref<string[]>([])
const rejectCustom = ref('')
const inlineRejectHint = ref(false)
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

async function submitInlineReject() {
  if (!selected.value || saving.value || loading.value) return
  if (!rejectionNote.value) {
    inlineRejectHint.value = true
    ElMessage.warning('请先选择至少一项快捷驳回原因，或填写补充驳回说明')
    return
  }
  if (rejectionNote.value.length > 1000) {
    ElMessage.warning('驳回原因合计不能超过 1000 字')
    return
  }
  inlineRejectHint.value = false
  await decide('REJECTED', rejectionNote.value)
}

const followerThreshold = computed(() => {
  const plat = currentAccount.value.platform
  if (plat === '抖音') return settingsRules.value.min_followers_douyin
  if (plat === '小红书') return settingsRules.value.min_followers_xiaohongshu
  if (plat === 'B站' || plat === '哔哩哔哩') return settingsRules.value.min_followers_bilibili
  return 0
})

const meetsFollowersRule = computed(() => {
  const threshold = followerThreshold.value
  if (!threshold) return true
  return Number(currentAccount.value.followers || 0) >= threshold
})

const meetsWorksRule = computed(() => {
  const threshold = settingsRules.value.min_works
  if (!threshold) return true
  const raw = currentAccount.value.works
  if (raw == null || raw === '') return false
  return Number(raw) >= threshold
})

const meetsAdmissionRules = computed(() => meetsFollowersRule.value && meetsWorksRule.value)

const copyCurrentId = () => copyText(currentAccount.value.account_id, '账号 ID')

const copyHomepageUrl = () => copyText(currentAccount.value.homepage, '主页链接')

const currentIndex = computed(() =>
  selected.value ? items.value.findIndex((item) => item.id === selected.value.id) : -1
)

function goPrevAccount() {
  if (saving.value || currentIndex.value <= 0) return
  selected.value = items.value[currentIndex.value - 1]
  rejectReasons.value = []
  rejectCustom.value = ''
  inlineRejectHint.value = false
}

function goNextAccount() {
  if (saving.value || currentIndex.value < 0 || currentIndex.value >= items.value.length - 1) return
  selected.value = items.value[currentIndex.value + 1]
  rejectReasons.value = []
  rejectCustom.value = ''
  inlineRejectHint.value = false
}

function toggleReason(reason: string) {
  if (saving.value) return
  inlineRejectHint.value = false
  rejectReasons.value = rejectReasons.value.includes(reason)
    ? rejectReasons.value.filter((r) => r !== reason)
    : [...rejectReasons.value, reason]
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
const filterError = ref('')

const applied = ref({
  org: 0,
  group: 0,
  dates: [] as string[],
  actorIds: [] as number[],
  start: '',
  end: ''
})

// 本轮审核会话计数（与抽查模式隔离，避免普通审核污染抽查进度）
const sessionStats = ref({
  approved: 0,
  rejected: 0
})
const sessionReviewed = computed(() => sessionStats.value.approved + sessionStats.value.rejected)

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

let filterSeq = 0
// 获取筛选弹窗选项与统计
async function fetchFilterOptions(orgId: number, groupId: number) {
  const seq = ++filterSeq
  filterLoading.value = true
  filterError.value = ''
  try {
    const res = await api(
      `/reviews/filters?org_id=${orgId}&group_id=${groupId}`,
      'GET',
      undefined,
      undefined,
      10000
    )
    if (seq !== filterSeq) return
    filterOptions.value = res || { total: 0, users: [], dates: [] }
    if (filterForm.value.actorIds.length === 0 && filterOptions.value.users.length > 0) {
      filterForm.value.actorIds = filterOptions.value.users.map((u) => u.id)
    }
  } catch (e) {
    if (seq !== filterSeq) return
    const msg = (e as Error).message || '请求失败'
    filterOptions.value = { total: 0, users: [], dates: [] }
    filterForm.value.actorIds = []
    filterError.value = msg
    ElMessage.error('获取筛选选项失败：' + msg)
  } finally {
    if (seq === filterSeq) filterLoading.value = false
  }
}

async function openFilterModal() {
  filterForm.value.org = applied.value.org
  filterForm.value.group = applied.value.group
  filterForm.value.dates = [...applied.value.dates]
  filterForm.value.actorIds = [...applied.value.actorIds]
  filterForm.value.samplingEnabled = sampling.value.active
  filterError.value = ''
  filtersModalOpen.value = true
  await fetchFilterOptions(filterForm.value.org, filterForm.value.group)
}

async function onOrgChange() {
  filterForm.value.group = 0
  filterForm.value.dates = []
  filterForm.value.actorIds = []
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
  if (filterLoading.value || filterError.value) return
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
  filterError.value = ''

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
    emit('reviewed')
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
    emit('reviewed')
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
  if (event.repeat || event.ctrlKey || event.metaKey || event.altKey) return
  if (filtersModalOpen.value || batchApproveOpen.value || batchRejectOpen.value) return
  if (event.key === 'r' || event.key === 'R') {
    event.preventDefault()
    void submitInlineReject()
  } else if (event.key === 'Enter' && selected.value) {
    if (saving.value || loading.value) return
    event.preventDefault()
    void decide('APPROVED')
  }
}
onMounted(() => {
  window.addEventListener('keydown', onReviewKey)
  void loadSettingsRules()
})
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
    inlineRejectHint.value = true
    ElMessage.warning('请先选择或填写驳回原因')
    return
  }
  saving.value = true
  error.value = ''
  const targetName = selected.value.nickname
  try {
    await api('/accounts/' + selected.value.id + '/review', 'POST', { decision, note: reviewNote })
    rejectReasons.value = []
    rejectCustom.value = ''
    inlineRejectHint.value = false
    lastResult.value =
      '刚处理：' + targetName + (decision === 'APPROVED' ? '（已通过）' : '（已驳回）')
    if (decision === 'APPROVED') sessionStats.value.approved++
    else sessionStats.value.rejected++
    if (sampling.value.active) {
      if (decision === 'APPROVED') sampling.value.approved++
      else sampling.value.rejected++
      sampling.value.reviewed++
    }
    emit('reviewed')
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
  <section class="review-page" :aria-busy="loading">
    <el-alert
      v-if="error"
      :title="error"
      type="error"
      :closable="false"
      style="margin-bottom: 14px"
    />

    <!-- 沉浸式顶部工具条（无 Logo、无侧栏；较大字号 + 柔和靛紫返回胶囊） -->
    <header class="glass-panel lg-review-topbar">
      <div class="lg-review-topbar-left">
        <button
          type="button"
          class="btn-back-accent"
          :disabled="saving"
          @click="emit('navigate', 'accounts')"
        >
          <svg
            width="16"
            height="16"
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
          返回账号列表
        </button>

        <div class="lg-review-pill">
          <span>范围：{{ orgName }}</span>
          <template v-if="groupName"> · {{ groupName }}</template>
          <span>·</span>
          <span>
            {{
              applied.dates.length
                ? `已选 ${applied.dates.length} 天`
                : applied.start || applied.end
                  ? `${applied.start || '不限'} 至 ${applied.end || '不限'}`
                  : '全部日期'
            }}
          </span>
          <span style="color: #2563eb; font-weight: 700">（{{ items.length }} 条待审）</span>
        </div>

        <div
          v-if="sampling.active"
          class="lg-review-pill"
          style="background: #eff6ff; border-color: #bfdbfe; color: #1d4ed8"
        >
          <span>
            抽查 · 已审 {{ sampling.reviewed
            }}<template v-if="sampling.total">
              / {{ sampling.total }}（{{ progressPct }}%）</template
            >
            · 通过 {{ sampling.approved }} · 驳回 {{ sampling.rejected }}（通过率 {{ passRate }}%）
          </span>
          <button
            type="button"
            style="
              border: 0;
              background: #dbeafe;
              color: #1e40af;
              border-radius: 999px;
              padding: 2px 9px;
              font-size: 12px;
              font-weight: 600;
              cursor: pointer;
              margin-left: 4px;
            "
            @click="exitSampling"
          >
            退出抽查
          </button>
        </div>
      </div>

      <div class="lg-review-topbar-right">
        <button type="button" class="btn-glass" :disabled="saving" @click="openFilterModal">
          <el-icon><Filter /></el-icon>
          数据筛选 · 抽查设置
        </button>
        <button
          type="button"
          class="btn-beike-green-soft"
          :disabled="saving || loading || !items.length"
          @click="openBatchReject"
        >
          剩余全驳回
        </button>
        <button
          type="button"
          class="btn-beike-green"
          :disabled="saving || loading || !items.length"
          @click="openBatchApprove"
        >
          剩余全通过
        </button>
      </div>
    </header>

    <!-- 居中主审大卡片 -->
    <section class="glass-panel lg-review-card" v-loading="loading" aria-live="polite">
      <template v-if="selected">
        <div
          style="
            display: flex;
            align-items: flex-start;
            justify-content: space-between;
            gap: 16px;
            flex-wrap: wrap;
            margin-bottom: 18px;
          "
        >
          <div style="display: flex; align-items: center; gap: 14px; min-width: 0">
            <span
              class="account-platform-icon"
              :class="{ 'is-douyin': currentAccount.platform === '抖音' }"
              style="width: 48px; height: 48px; border-radius: 14px; flex-shrink: 0"
            >
              <img
                v-if="currentAccount.platform === '抖音' || currentAccount.platform === '小红书'"
                :src="
                  currentAccount.platform === '抖音'
                    ? '/platforms/douyin.png'
                    : '/platforms/xiaohongshu.png'
                "
                :alt="currentAccount.platform"
              />
              <span v-else>{{ currentAccount.platform || '账号' }}</span>
            </span>

            <div style="min-width: 0">
              <div style="display: flex; align-items: center; gap: 10px; flex-wrap: wrap">
                <h2 style="margin: 0; font-size: 21px; font-weight: 750; color: #0f172a">
                  {{ currentAccount.nickname }}
                </h2>
                <span
                  style="
                    padding: 3px 10px;
                    border-radius: 999px;
                    font-size: 12px;
                    font-weight: 600;
                    background: #f1f5f9;
                    color: #334155;
                    border: 1px solid #e2e8f0;
                  "
                >
                  {{ currentAccount.platform || '未填平台' }}
                  <template v-if="currentAccount.category">
                    · {{ currentAccount.category }}</template
                  >
                </span>
                <span
                  style="padding: 3px 11px; border-radius: 999px; font-size: 12px; font-weight: 700"
                  :style="
                    meetsAdmissionRules
                      ? 'background: #ecfdf5; color: #047857; border: 1px solid #a7f3d0;'
                      : 'background: #fef2f2; color: #b91c1c; border: 1px solid #fecaca;'
                  "
                >
                  {{ meetsAdmissionRules ? '系统准入初检达标' : '低于系统准入阈值' }}
                </span>
              </div>
              <p style="margin: 6px 0 0; font-size: 13px; color: #64748b">
                所属组号：{{ orgDisplay }}
                <template v-if="currentAccount.group_name">
                  / {{ currentAccount.group_name }}</template
                >
                &nbsp;|&nbsp; 提报制作人：{{
                  currentAccount.creator_name || currentAccount.reporter || '未提供'
                }}
                &nbsp;|&nbsp; 提报时间：{{ date(currentAccount.imported_at) }}
              </p>
            </div>
          </div>

          <div
            style="
              display: inline-flex;
              align-items: center;
              gap: 8px;
              padding: 4px 6px;
              border-radius: 999px;
              background: rgba(241, 245, 249, 0.85);
              border: 1px solid #e2e8f0;
            "
          >
            <button
              type="button"
              class="btn-glass"
              style="height: 30px; padding: 0 12px; font-size: 12.5px"
              :disabled="saving || currentIndex <= 0"
              @click="goPrevAccount"
            >
              上一位
            </button>
            <span
              style="font-size: 13px; font-weight: 600; color: #334155; padding: 0 6px"
              class="num-tab"
            >
              待审第 {{ currentIndex + 1 }} / {{ items.length }} 位
            </span>
            <button
              type="button"
              class="btn-glass"
              style="height: 30px; padding: 0 12px; font-size: 12.5px"
              :disabled="saving || currentIndex < 0 || currentIndex >= items.length - 1"
              @click="goNextAccount"
            >
              下一位
            </button>
          </div>
        </div>

        <!-- 主页核验条 -->
        <div
          class="sub-tile"
          style="
            padding: 14px 18px;
            display: flex;
            align-items: center;
            justify-content: space-between;
            gap: 14px;
            flex-wrap: wrap;
          "
        >
          <div style="min-width: 0; flex: 1">
            <div style="font-size: 12px; color: #64748b; margin-bottom: 4px">账号主页核验地址</div>
            <div
              style="
                font-size: 14px;
                font-weight: 600;
                color: #0f172a;
                overflow: hidden;
                text-overflow: ellipsis;
                white-space: nowrap;
              "
              :title="currentAccount.homepage"
            >
              {{ hasValidHomepage ? currentAccount.homepage : '未提供有效主页链接' }}
            </div>
          </div>
          <div v-if="hasValidHomepage" style="display: inline-flex; align-items: center; gap: 10px">
            <button type="button" class="btn-glass" @click="copyHomepageUrl">复制链接</button>
            <a
              class="btn-primary"
              :href="currentAccount.homepage"
              target="_blank"
              rel="noopener noreferrer"
              >新窗口打开主页核验</a
            >
          </div>
        </div>

        <!-- 3 项核心数据居中冰瓷格 -->
        <div class="lg-review-metrics-grid">
          <div class="sub-tile lg-review-metric-tile">
            <span style="font-size: 12.5px; color: #64748b">平台账号 ID</span>
            <strong
              class="num-tab"
              style="font-size: 20px; font-weight: 750; color: #0f172a; word-break: break-all"
            >
              {{ currentAccount.account_id || '—' }}
            </strong>
            <button
              type="button"
              style="
                border: 0;
                background: #dbeafe;
                color: #1d4ed8;
                border-radius: 999px;
                padding: 3px 12px;
                font-size: 12px;
                font-weight: 600;
                cursor: pointer;
              "
              @click="copyCurrentId"
            >
              一键复制 ID
            </button>
          </div>

          <div class="sub-tile lg-review-metric-tile">
            <span style="font-size: 12.5px; color: #64748b">粉丝总量</span>
            <strong class="num-tab" style="font-size: 26px; font-weight: 750; color: #0f172a">
              {{
                currentAccount.followers == null
                  ? '未提供'
                  : Number(currentAccount.followers).toLocaleString()
              }}
            </strong>
            <span
              style="font-size: 12px; font-weight: 600"
              :style="{ color: meetsFollowersRule ? '#059669' : '#dc2626' }"
            >
              <template v-if="followerThreshold > 0">
                {{
                  meetsFollowersRule
                    ? `高于${currentAccount.platform}门槛 (${followerThreshold.toLocaleString()})`
                    : `低于${currentAccount.platform}门槛 (${followerThreshold.toLocaleString()})`
                }}
              </template>
              <template v-else>当前平台不设粉丝门槛</template>
            </span>
          </div>

          <div class="sub-tile lg-review-metric-tile">
            <span style="font-size: 12.5px; color: #64748b">有效作品数</span>
            <strong class="num-tab" style="font-size: 26px; font-weight: 750; color: #0f172a">
              {{ currentAccount.works?.trim() || '未提供' }}
            </strong>
            <span
              style="font-size: 12px; font-weight: 600"
              :style="{ color: meetsWorksRule ? '#059669' : '#dc2626' }"
            >
              <template v-if="settingsRules.min_works > 0">
                {{
                  meetsWorksRule
                    ? `高于作品下限 (${settingsRules.min_works} 个)`
                    : `低于作品下限 (${settingsRules.min_works} 个)`
                }}
              </template>
              <template v-else>当前不设作品下限</template>
            </span>
          </div>
        </div>

        <!-- 快捷驳回原因内联多选区 -->
        <div
          class="sub-tile lg-review-reject-panel"
          :style="inlineRejectHint ? 'border-color: #f87171; background: #fff5f5;' : ''"
        >
          <div
            style="
              display: flex;
              align-items: center;
              justify-content: space-between;
              gap: 8px;
              margin-bottom: 10px;
            "
          >
            <span style="font-size: 13px; font-weight: 600; color: #334155">
              快捷驳回原因（可多选，选中或填写说明后点击「审核驳回」直接生效）
            </span>
            <span v-if="rejectionNote" style="font-size: 12px; color: #dc2626; font-weight: 600">
              已选 {{ rejectionNote.length }} / 1000 字
            </span>
          </div>

          <div style="display: flex; flex-wrap: wrap; gap: 8px; margin-bottom: 12px">
            <button
              v-for="reason in rejectionOptions"
              :key="reason"
              type="button"
              class="lg-reason-chip"
              :class="{ selected: rejectReasons.includes(reason) }"
              :aria-pressed="rejectReasons.includes(reason)"
              :disabled="saving"
              @click="toggleReason(reason)"
            >
              {{ reason }}
            </button>
          </div>

          <el-input
            v-model="rejectCustom"
            :disabled="saving"
            maxlength="1000"
            clearable
            placeholder="补充自定义驳回说明（选填，例如：近期主页置顶视频含竞品硬广）…"
            @input="inlineRejectHint = false"
          />
        </div>

        <!-- 底部操作栏：绝不显示「跳过看下一位」与快捷键标识 -->
        <footer class="lg-review-footer">
          <div style="display: flex; align-items: center; gap: 10px; min-height: 28px">
            <span
              v-if="lastResult"
              role="status"
              aria-live="polite"
              style="
                padding: 4px 12px;
                border-radius: 999px;
                background: #ecfdf5;
                color: #047857;
                font-size: 12.5px;
                font-weight: 600;
              "
            >
              {{ lastResult }}
            </span>
          </div>

          <div style="display: inline-flex; align-items: center; gap: 12px; margin-left: auto">
            <button
              type="button"
              class="btn-beike-green-soft lg-review-decision-btn"
              :disabled="saving || loading"
              @click="submitInlineReject"
            >
              审核驳回
            </button>
            <button
              type="button"
              class="btn-beike-green lg-review-decision-btn"
              :disabled="saving || loading"
              @click="decide('APPROVED')"
            >
              {{ saving ? '正在提交…' : '审核通过' }}
            </button>
          </div>
        </footer>
      </template>

      <template v-else>
        <div class="idle-content" style="padding: 46px 24px; text-align: center">
          <h2 style="margin: 0 0 8px; font-size: 20px; color: #0f172a">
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
          <p style="margin: 0 0 18px; color: #64748b; font-size: 14px">
            {{
              error
                ? '请重试加载，已保存的审核结果不受影响。'
                : hasFilters
                  ? '试试调整组号、用户或日期筛选，查看其他待审账号。'
                  : '新账号入库后，即可在这里继续审核。'
            }}
          </p>
          <p
            v-if="!error && !loading && !hasFilters"
            style="margin: 0 0 22px; color: #475569; font-size: 13.5px"
          >
            本轮已审 {{ sampling.active ? sampling.reviewed : sessionReviewed }} · 通过
            {{ sampling.active ? sampling.approved : sessionStats.approved }} · 驳回
            {{ sampling.active ? sampling.rejected : sessionStats.rejected }}
          </p>
          <div style="display: inline-flex; gap: 10px; flex-wrap: wrap; justify-content: center">
            <button
              v-if="hasFilters && !error"
              type="button"
              class="btn-beike-green"
              :disabled="loading"
              @click="resetFiltersToAll"
            >
              清空筛选
            </button>
            <button
              v-if="error"
              type="button"
              class="btn-beike-green"
              :disabled="loading"
              @click="search"
            >
              重新加载
            </button>
            <button v-if="!loading" type="button" class="btn-glass" @click="openFilterModal">
              调整数据筛选
            </button>
            <button
              v-if="!loading"
              type="button"
              class="btn-glass"
              @click="emit('navigate', 'dashboard')"
            >
              前往数据看板
            </button>
            <button
              v-if="!loading"
              type="button"
              class="btn-glass"
              @click="emit('navigate', 'review-logs')"
            >
              查看审核日志
            </button>
          </div>
        </div>
      </template>
    </section>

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
          <el-button class="btn-beike-green" :loading="saving" @click="submitBatchApprove"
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
          class="btn-beike-green"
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
        <el-alert
          v-if="filterError"
          :title="'筛选选项加载失败：' + filterError"
          type="error"
          :closable="false"
          style="margin-bottom: 12px"
        />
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
            <el-button
              type="primary"
              :disabled="filterLoading || !!filterError"
              @click="applyFiltersAndRefresh"
              >保存并刷新</el-button
            >
          </div>
        </div>
      </template>
    </el-dialog>
  </section>
</template>
