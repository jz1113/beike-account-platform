<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { ElDatePicker } from 'element-plus/es/components/date-picker/index'
import { ElSelect, ElOption } from 'element-plus/es/components/select/index'
import 'element-plus/es/components/date-picker/style/css'
import 'element-plus/es/components/select/style/css'
import { api } from '../api'
import AccountCard from '../components/AccountCard.vue'
import WorkspaceLoading from '../components/WorkspaceLoading.vue'
import { useLoader } from '../composables/useLoader'
import type { AccountViewFilter } from '../types/navigation'
import { orgToneClass } from '../utils/account'
import { aliasOrgName, allOrgsLabel, orgFieldLabel } from '../utils/orgAlias'
import { count } from '../utils/format'

const props = defineProps<{
  global: boolean
  orgs: any[]
  canImport?: boolean
  canReview?: boolean
  pendingReviewCount?: number | null
}>()

const emit = defineEmits<{
  loaded: []
  'open-single': []
  'open-batch': []
  'open-review': []
  'refresh-counts': []
}>()

// 看板卡片跳转进来时会预置审核状态筛选，并在用户修改后回写给壳层。
const viewFilter = defineModel<AccountViewFilter>('filter', { default: 'all' })

const accounts = ref<any[]>([])
const total = ref(0)
const next = ref(0)
const after = ref(0)
const trail = ref<number[]>([])
const pageSize = ref(24)
const importStart = ref('')
const importEnd = ref('')
const keyword = ref('')
const platformFilter = ref('')
const orgFilter = ref(0)

const importRange = computed({
  get(): [string, string] | undefined {
    if (!importStart.value && !importEnd.value) return undefined
    return [importStart.value, importEnd.value]
  },
  set(value: [string, string] | null | undefined) {
    importStart.value = value?.[0] || ''
    importEnd.value = value?.[1] || ''
  }
})

const appliedFilter = ref<AccountViewFilter>(viewFilter.value)

const trackItems: { key: AccountViewFilter; label: string; countKey: string }[] = [
  { key: 'all', label: '全部账号', countKey: 'total' },
  { key: 'pending', label: '待终审', countKey: 'pending' },
  { key: 'rejected', label: '内审驳回', countKey: 'rejected' },
  { key: 'ready', label: '待交付', countKey: 'ready' },
  { key: 'customer_rejected', label: '客户驳回', countKey: 'customer_rejected' },
  { key: 'customer_approved', label: '客户通过', countKey: 'customer_approved' }
]

const trackCounts = ref<Record<string, number>>({})
const showTrackCounts = computed(
  () => !keyword.value.trim() && !platformFilter.value && !importStart.value && !importEnd.value
)

let countSeq = 0
async function refreshTrackCounts() {
  const seq = ++countSeq
  try {
    const params = new URLSearchParams({
      time_basis: 'storage',
      org_id: String(props.global ? orgFilter.value : 0)
    })
    const summary = await api('/dashboard?' + params)
    if (seq !== countSeq || !summary) return
    trackCounts.value = {
      total: Number(summary.total ?? 0),
      pending: Number(summary.pending ?? 0),
      rejected: Number(summary.rejected ?? 0),
      ready: Number(summary.ready ?? 0),
      customer_rejected: Number(summary.customer_rejected ?? 0),
      customer_approved: Number(summary.customer_approved ?? 0)
    }
  } catch {
    // 忽略统计加载失败，保证列表正常查询
  }
}

const pendingBadge = computed(() => {
  if (typeof props.pendingReviewCount === 'number') return props.pendingReviewCount
  if (typeof trackCounts.value.pending === 'number') return trackCounts.value.pending
  return null
})

function selectTrack(nextFilter: AccountViewFilter) {
  appliedFilter.value = nextFilter
  viewFilter.value = nextFilter
  search()
}

const {
  loading,
  failed: loadFailed,
  refresh: load
} = useLoader(
  () => {
    const params = new URLSearchParams({
      after: String(after.value),
      org_id: String(orgFilter.value),
      limit: String(pageSize.value),
      start_date: importStart.value || '',
      end_date: importEnd.value || '',
      q: keyword.value.trim()
    })
    if (platformFilter.value) params.set('platform', platformFilter.value)
    const status = appliedFilter.value
    if (status !== 'all') params.set('review_filter', status)
    return api('/accounts?' + params)
  },
  (data) => {
    accounts.value = data.items
    total.value = data.total
    next.value = data.next
    emit('loaded')
  }
)

function search() {
  after.value = 0
  trail.value = []
  void load()
  if (showTrackCounts.value) void refreshTrackCounts()
  emit('refresh-counts')
}

watch(viewFilter, (value) => {
  if (value === appliedFilter.value) return
  appliedFilter.value = value
  search()
})

function nextPage() {
  if (!next.value || loading.value) return
  trail.value.push(after.value)
  after.value = next.value
  void load()
}

function previousPage() {
  if (loading.value || !trail.value.length) return
  after.value = trail.value.pop()!
  void load()
}

function resetFilters() {
  importStart.value = ''
  importEnd.value = ''
  keyword.value = ''
  platformFilter.value = ''
  orgFilter.value = 0
  appliedFilter.value = 'all'
  viewFilter.value = 'all'
  search()
}

const hasActiveFilter = computed(
  () =>
    !!(
      importStart.value ||
      importEnd.value ||
      orgFilter.value ||
      platformFilter.value ||
      appliedFilter.value !== 'all' ||
      keyword.value.trim()
    )
)

const emptyNote = computed(() => {
  const status = appliedFilter.value
  const byFilter = !!(
    orgFilter.value ||
    platformFilter.value ||
    importStart.value ||
    importEnd.value ||
    keyword.value.trim()
  )
  const scoped: Record<string, string> = {
    pending: '当前没有符合条件的待终审账号',
    rejected: '当前没有符合条件的内审驳回账号',
    ready: '当前没有符合条件的待交付账号',
    beike_approved: '当前没有符合条件的内审通过账号',
    customer_approved: '当前没有符合条件的客户通过账号',
    customer_pending: '当前没有符合条件的待客户审核账号',
    customer_rejected: '当前没有符合条件的客户驳回账号',
    customer_any: '当前没有符合条件的已进入客户审核账号'
  }
  if (status === 'pending' && !byFilter) return '暂无待终审账号，已审核结果可在审核日志中查看'
  if (status !== 'all') return scoped[status] || '当前筛选条件下没有账号'
  if (byFilter) return '当前筛选条件下没有账号'
  return '暂无已入库账号，可点击右上角进行提报'
})

void load()
void refreshTrackCounts()
defineExpose({
  refresh: async () => {
    await load()
    void refreshTrackCounts()
  }
})
</script>

<template>
  <section class="glass-panel lg-toolbar-panel" aria-label="账号工作台筛选与操作">
    <div class="lg-toolbar-row">
      <div class="glass-track" role="tablist" aria-label="账号状态快捷筛选">
        <button
          v-for="item in trackItems"
          :key="item.key"
          type="button"
          role="tab"
          class="track-item"
          :class="{ active: appliedFilter === item.key }"
          :aria-selected="appliedFilter === item.key"
          @click="selectTrack(item.key)"
        >
          <span>{{ item.label }}</span>
          <span
            v-if="showTrackCounts && typeof trackCounts[item.countKey] === 'number'"
            class="track-count"
          >
            {{ count(trackCounts[item.countKey]) }}
          </span>
        </button>
      </div>

      <div class="lg-action-group">
        <button
          v-if="canImport"
          type="button"
          class="btn-supplier-white"
          @click="$emit('open-single')"
        >
          单条提报
        </button>
        <button
          v-if="canImport"
          type="button"
          class="btn-supplier-white"
          @click="$emit('open-batch')"
        >
          批量提报
        </button>
        <button
          v-if="canReview"
          type="button"
          class="btn-beike-green"
          @click="$emit('open-review')"
        >
          <span>审核</span>
          <span v-if="pendingBadge != null" class="green-badge">{{ count(pendingBadge) }}</span>
        </button>
      </div>
    </div>

    <div class="lg-filter-row">
      <el-input
        v-model="keyword"
        style="width: min(260px, 100%)"
        clearable
        placeholder="搜索达人昵称 / 账号 ID / 提报人"
        aria-label="搜索账号"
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
        style="width: 124px"
        placeholder="全部平台"
        aria-label="平台筛选"
        @change="search"
      >
        <el-option label="全部平台" value="" />
        <el-option label="抖音" value="抖音" />
        <el-option label="小红书" value="小红书" />
        <el-option label="哔哩哔哩" value="B站" />
      </el-select>

      <el-select
        v-if="global"
        v-model="orgFilter"
        style="width: 146px"
        :aria-label="orgFieldLabel(global) + '筛选'"
        @change="search"
      >
        <el-option :label="allOrgsLabel(global)" :value="0" />
        <el-option
          v-for="o in orgs.filter((o) => o.kind === 'SUPPLIER')"
          :key="o.id"
          :label="aliasOrgName(o.name, orgs, global)"
          :value="o.id"
        />
      </el-select>

      <el-date-picker
        v-model="importRange"
        class="lg-filter-date-range"
        type="daterange"
        value-format="YYYY-MM-DD"
        range-separator="至"
        start-placeholder="开始日期"
        end-placeholder="结束日期"
        aria-label="提报日期"
        @change="search"
      />

      <button
        v-if="hasActiveFilter"
        type="button"
        class="btn-glass"
        style="height: 34px"
        @click="resetFilters"
      >
        重置
      </button>

      <div class="lg-filter-meta">
        <span>
          <template v-if="loading && !accounts?.length">正在加载…</template>
          <template v-else-if="loadFailed && !accounts?.length">列表加载失败</template>
          <template v-else>
            共 <b class="num-tab">{{ count(total) }}</b> 个账号 · 本页
            {{ accounts?.length || 0 }} 个{{ loading ? ' · 更新中…' : '' }}
          </template>
        </span>
        <el-select v-model="pageSize" style="width: 92px" aria-label="每页显示" @change="search">
          <el-option v-for="n in [12, 24, 48]" :key="n" :label="n + ' 个/页'" :value="n" />
        </el-select>
      </div>
    </div>
  </section>

  <section class="gallery-results" :aria-busy="loading">
    <WorkspaceLoading v-if="loading && !accounts?.length" label="正在加载账号列表…" />
    <div v-else-if="accounts?.length" class="account-gallery">
      <AccountCard
        v-for="account in accounts"
        :key="account.id"
        :account="account"
        :org-tone="orgToneClass(account.org_name, orgs)"
        :org-label="aliasOrgName(account.org_name, orgs, global)"
      />
    </div>
    <div
      v-else-if="!loading && loadFailed"
      class="account-empty-note glass-panel"
      style="padding: 36px; text-align: center"
    >
      账号列表加载失败，请稍后重试
      <el-button link type="primary" @click="load()">重新加载</el-button>
    </div>
    <div
      v-else-if="!loading"
      class="account-empty-note glass-panel"
      style="padding: 42px; text-align: center"
    >
      {{ emptyNote }}
    </div>

    <div
      v-if="next || trail.length"
      class="pager glass-panel"
      style="
        margin-top: 16px;
        padding: 12px 18px;
        display: flex;
        align-items: center;
        justify-content: flex-end;
        gap: 10px;
      "
    >
      <span style="margin-right: auto">第 {{ trail.length + 1 }} 页 · 每页 {{ pageSize }} 个</span>
      <el-button :disabled="!trail.length || loading" @click="search">首页</el-button>
      <el-button :disabled="!trail.length || loading" @click="previousPage">上一页</el-button>
      <el-button :disabled="!next || loading" @click="nextPage">下一页</el-button>
    </div>
  </section>
</template>
