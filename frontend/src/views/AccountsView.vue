<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { api } from '../api'
import AccountCard from '../components/AccountCard.vue'
import { useLoader } from '../composables/useLoader'
import type { AccountViewFilter } from '../types/navigation'
import { orgToneClass } from '../utils/account'
import { aliasOrgName, allOrgsLabel, orgFieldLabel } from '../utils/orgAlias'
import { count } from '../utils/format'

type AuditStage = 'all' | 'beike' | 'customer'
type AuditResult =
  | 'all'
  | 'pending'
  | 'beike_approved'
  | 'rejected'
  | 'customer_approved'
  | 'customer_rejected'
  | 'customer_pending'

defineProps<{ global: boolean; me: any; orgs: any[] }>()
const emit = defineEmits<{ loaded: [] }>()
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
const stage = ref<AuditStage>('all')
const result = ref<AuditResult>('all')
// 下拉 change 时父组件的 filter 还没回写，请求必须用事件里的新值。
const appliedFilter = ref<AccountViewFilter>(viewFilter.value)

const beikeResults: AuditResult[] = ['all', 'pending', 'beike_approved', 'rejected']
const customerResults: AuditResult[] = [
  'all',
  'customer_approved',
  'customer_pending',
  'customer_rejected'
]
const resultOptions = computed(() => {
  if (stage.value === 'beike') {
    return [
      { label: '全部结果', value: 'all' as const },
      { label: '待终审', value: 'pending' as const },
      { label: '通过', value: 'beike_approved' as const },
      { label: '不通过', value: 'rejected' as const }
    ]
  }
  if (stage.value === 'customer') {
    return [
      { label: '全部结果', value: 'all' as const },
      { label: '通过', value: 'customer_approved' as const },
      { label: '待审核', value: 'customer_pending' as const },
      { label: '驳回', value: 'customer_rejected' as const }
    ]
  }
  return [{ label: '全部结果', value: 'all' as const }]
})

function stageOf(filter: AccountViewFilter): AuditStage {
  if (filter === 'pending' || filter === 'beike_approved' || filter === 'rejected') return 'beike'
  if (
    filter === 'customer_any' ||
    filter === 'customer_approved' ||
    filter === 'customer_pending' ||
    filter === 'customer_rejected'
  )
    return 'customer'
  return 'all'
}
function resultOf(filter: AccountViewFilter): AuditResult {
  if (filter === 'customer_any' || filter === 'all') return 'all'
  return filter
}
function filterFrom(nextStage: AuditStage, nextResult: AuditResult): AccountViewFilter {
  if (nextStage === 'customer' && nextResult === 'all') return 'customer_any'
  if (nextStage === 'all' || nextResult === 'all') return 'all'
  return nextResult
}
function applySelection(nextStage: AuditStage, nextResult: AuditResult) {
  const allowed =
    nextStage === 'beike' ? beikeResults : nextStage === 'customer' ? customerResults : ['all']
  const kept = allowed.includes(nextResult) ? nextResult : 'all'
  stage.value = nextStage
  result.value = kept
  const next = filterFrom(nextStage, kept)
  appliedFilter.value = next
  viewFilter.value = next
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
}
watch(viewFilter, (value) => {
  if (value === appliedFilter.value) return
  appliedFilter.value = value
  stage.value = stageOf(value)
  result.value = resultOf(value)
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
  orgFilter.value = 0
  stage.value = 'all'
  result.value = 'all'
  appliedFilter.value = 'all'
  viewFilter.value = 'all'
  search()
}
const emptyNote = computed(() => {
  const status = appliedFilter.value
  const byDateOrOrg = !!(
    orgFilter.value ||
    importStart.value ||
    importEnd.value ||
    keyword.value.trim()
  )
  const labels: Partial<Record<AccountViewFilter, string>> = {
    pending: '待终审账号',
    beike_approved: '贝壳审核通过的账号',
    rejected: '贝壳审核不通过的账号',
    customer_any: '已有客户审核结果的账号',
    customer_approved: '客户通过的账号',
    customer_pending: '待客户审核的账号',
    customer_rejected: '客户驳回的账号'
  }
  const label = labels[status] || '账号'
  if (status === 'pending' && !byDateOrOrg) return '暂无待终审账号，已审核结果可在审核日志中查看'
  if (byDateOrOrg || status !== 'all') return `当前筛选条件下暂无${label}`
  return '暂无账号'
})
stage.value = stageOf(appliedFilter.value)
result.value = resultOf(appliedFilter.value)
void load()
defineExpose({ refresh: load })
</script>

<template>
  <section class="panel gallery-filters gallery-toolbar">
    <div class="gallery-toolbar-main gallery-toolbar-line">
      <div class="gallery-filter-item">
        <span>搜索</span>
        <el-input
          v-model="keyword"
          class="gallery-keyword"
          clearable
          placeholder="昵称 / 账号 ID / 提报人"
          aria-label="搜索账号"
          @clear="search"
          @keyup.enter="search"
        />
      </div>
      <div v-if="global" class="gallery-filter-item">
        <span>{{ orgFieldLabel(global) }}</span>
        <el-select
          v-model="orgFilter"
          class="gallery-filter-select"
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
      </div>
      <div class="gallery-filter-item">
        <span>提报日期</span>
        <el-date-picker
          v-model="importRange"
          class="gallery-date-range"
          type="daterange"
          value-format="YYYY-MM-DD"
          range-separator="至"
          start-placeholder="开始日期"
          end-placeholder="结束日期"
          aria-label="提报日期"
          @change="search"
        />
      </div>
      <div class="gallery-filter-item">
        <span>审核阶段</span>
        <el-select
          :model-value="stage"
          class="gallery-filter-select gallery-status-select"
          aria-label="审核阶段"
          @change="applySelection($event, result)"
        >
          <el-option label="全部审核" value="all" />
          <el-option label="贝壳审核" value="beike" />
          <el-option label="客户审核" value="customer" />
        </el-select>
      </div>
      <div class="gallery-filter-item">
        <span>审核结果</span>
        <el-select
          :model-value="result"
          class="gallery-filter-select gallery-status-select"
          aria-label="审核结果"
          :disabled="stage === 'all'"
          @change="applySelection(stage, $event)"
        >
          <el-option
            v-for="option in resultOptions"
            :key="option.value"
            :label="option.label"
            :value="option.value"
          />
        </el-select>
      </div>
      <el-button
        v-if="importStart || importEnd || orgFilter || stage !== 'all' || keyword"
        class="gallery-filter-reset"
        @click="resetFilters"
      >
        重置
      </el-button>
    </div>
    <div class="gallery-search">
      <span class="gallery-count">
        <span v-if="!global" class="gallery-scope-hint">{{ me.org_name }} · </span>
        <template v-if="loadFailed && !accounts?.length">列表加载失败</template>
        <template v-else
          >共 <b>{{ count(total) }}</b> 个 · 本页 {{ accounts?.length || 0 }}</template
        >
      </span>
      <div class="gallery-page-size">
        <span>每页</span>
        <el-select v-model="pageSize" aria-label="每页显示" @change="search">
          <el-option v-for="n in [12, 24, 48]" :key="n" :label="n + ' 个'" :value="n" />
        </el-select>
      </div>
    </div>
  </section>
  <section v-loading="loading" class="gallery-results">
    <div v-if="accounts?.length" class="account-gallery">
      <AccountCard
        v-for="account in accounts"
        :key="account.id"
        :account="account"
        :org-tone="orgToneClass(account.org_name, orgs)"
        :org-label="aliasOrgName(account.org_name, orgs, global)"
      />
    </div>
    <div v-else-if="!loading && loadFailed" class="account-empty-note">
      账号列表加载失败，请稍后重试
      <el-button link type="primary" @click="load()">重新加载</el-button>
    </div>
    <div v-else-if="!loading" class="account-empty-note">{{ emptyNote }}</div>
    <div v-if="next || trail.length" class="pager">
      <span>第 {{ trail.length + 1 }} 页 · 每页 {{ pageSize }} 个</span>
      <el-button :disabled="!trail.length || loading" @click="search">首页</el-button>
      <el-button :disabled="!trail.length || loading" @click="previousPage">上一页</el-button>
      <el-button :disabled="!next || loading" @click="nextPage">下一页</el-button>
    </div>
  </section>
</template>
