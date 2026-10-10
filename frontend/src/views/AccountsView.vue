<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { api } from '../api'
import AccountCard from '../components/AccountCard.vue'
import { useLoader } from '../composables/useLoader'
import type { AccountViewFilter } from '../types/navigation'
import { orgToneClass } from '../utils/account'
import { count, dateKey } from '../utils/format'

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
const orgFilter = ref(0)
// 下拉 change 时父组件的 filter 还没回写，请求必须用事件里的新值。
const appliedFilter = ref<AccountViewFilter>(viewFilter.value)

const { loading, refresh: load } = useLoader(
  () => {
    const params = new URLSearchParams({
      after: String(after.value),
      org_id: String(orgFilter.value),
      limit: String(pageSize.value),
      start_date: importStart.value || '',
      end_date: importEnd.value || ''
    })
    const status = appliedFilter.value
    if (status === 'pending') params.set('pending_only', 'true')
    else if (status !== 'all') params.set('review_filter', status)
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
function onStatusChange(value: AccountViewFilter) {
  appliedFilter.value = value
  search()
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
  orgFilter.value = 0
  appliedFilter.value = 'all'
  viewFilter.value = 'all'
  search()
}
const emptyNote = computed(() => {
  const status = appliedFilter.value
  const byDateOrOrg = !!(orgFilter.value || importStart.value || importEnd.value)
  const label =
    status === 'pending'
      ? '待审账号'
      : status === 'customer_approved'
        ? '客户通过的账号'
        : status === 'customer_rejected'
          ? '客户不通过的账号'
          : '账号'
  if (status === 'pending' && !byDateOrOrg) return '暂无待审账号，已审核结果可在审核日志中查看'
  if (byDateOrOrg || status !== 'all') return `当前筛选条件下暂无${label}`
  return '暂无账号'
})
const disableStart = (value: Date) => !!importEnd.value && dateKey(value) > importEnd.value
const disableEnd = (value: Date) => !!importStart.value && dateKey(value) < importStart.value

void load()
defineExpose({ refresh: load })
</script>

<template>
  <section class="panel gallery-filters gallery-toolbar">
    <div class="gallery-toolbar-main">
      <div class="gallery-filter-row">
        <span class="gallery-filter-label">日期</span>
        <div class="import-date-range">
          <el-date-picker
            v-model="importStart"
            type="date"
            value-format="YYYY-MM-DD"
            placeholder="开始日期"
            aria-label="导入开始日期"
            :disabled-date="disableStart"
            @change="search"
          />
          <span>至</span>
          <el-date-picker
            v-model="importEnd"
            type="date"
            value-format="YYYY-MM-DD"
            placeholder="结束日期"
            aria-label="导入结束日期"
            :disabled-date="disableEnd"
            @change="search"
          />
        </div>
      </div>
      <div v-if="global" class="gallery-filter-row">
        <span class="gallery-filter-label">机构</span>
        <el-select
          v-model="orgFilter"
          class="gallery-filter-select"
          aria-label="机构筛选"
          @change="search"
        >
          <el-option label="全部机构" :value="0" />
          <el-option
            v-for="o in orgs.filter((o) => o.kind === 'SUPPLIER')"
            :key="o.id"
            :label="o.name"
            :value="o.id"
          />
        </el-select>
      </div>
      <div class="gallery-filter-row">
        <span class="gallery-filter-label">状态</span>
        <el-select
          v-model="viewFilter"
          class="gallery-filter-select"
          aria-label="审核状态筛选"
          @change="onStatusChange"
        >
          <el-option label="全部状态" value="all" />
          <el-option label="待审" value="pending" />
          <el-option label="客户通过" value="customer_approved" />
          <el-option label="客户不通过" value="customer_rejected" />
        </el-select>
        <el-button
          v-if="importStart || importEnd || orgFilter || appliedFilter !== 'all'"
          class="gallery-filter-reset"
          @click="resetFilters"
        >
          重置
        </el-button>
      </div>
    </div>
    <div class="gallery-search">
      <span class="gallery-count">
        <span v-if="!global" class="gallery-scope-hint">{{ me.org_name }} · </span>
        共 <b>{{ count(total) }}</b> 个 · 本页 {{ accounts?.length || 0 }}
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
      />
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
