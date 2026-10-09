<script setup lang="ts">
import { defineAsyncComponent, ref } from 'vue'
import { api } from '../api'
import AccountCard from '../components/AccountCard.vue'
import { useLoader } from '../composables/useLoader'
import type { AccountViewFilter } from '../types/navigation'
import { orgToneClass } from '../utils/account'
import { count, dateKey } from '../utils/format'

const CustomerRatingDialog = defineAsyncComponent(
  () => import('../components/CustomerRatingDialog.vue')
)

const props = defineProps<{ global: boolean; me: any; orgs: any[] }>()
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

const { loading, refresh: load } = useLoader(
  () => {
    const params = new URLSearchParams({
      after: String(after.value),
      org_id: String(orgFilter.value),
      limit: String(pageSize.value),
      start_date: importStart.value || '',
      end_date: importEnd.value || ''
    })
    if (viewFilter.value === 'pending') params.set('pending_only', 'true')
    else if (viewFilter.value !== 'all') params.set('review_filter', viewFilter.value)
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
function clearDates() {
  importStart.value = ''
  importEnd.value = ''
  search()
}
const disableStart = (value: Date) => !!importEnd.value && dateKey(value) > importEnd.value
const disableEnd = (value: Date) => !!importStart.value && dateKey(value) < importStart.value

const ratingOpen = ref(false)
const ratingAccount = ref<any>(null)
function openRating(account: any) {
  ratingAccount.value = account
  ratingOpen.value = true
}

void load()
defineExpose({ refresh: load })
</script>

<template>
  <section class="panel gallery-filters">
    <div class="filter-line">
      <div class="import-date-filter">
        <div class="filter-chips">
          <button :class="{ selected: !importStart && !importEnd }" @click="clearDates">
            全部日期
          </button>
        </div>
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
    </div>
    <div v-if="global" class="filter-line gallery-select-row">
      <div class="import-date-filter">
        <div class="filter-chips">
          <button type="button" class="selected filter-chip-label" tabindex="-1">机构</button>
        </div>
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
    </div>
    <div class="filter-line gallery-select-row">
      <div class="import-date-filter">
        <div class="filter-chips">
          <button type="button" class="selected filter-chip-label" tabindex="-1">审核状态</button>
        </div>
        <el-select
          v-model="viewFilter"
          class="gallery-filter-select"
          aria-label="审核状态筛选"
          @change="search"
        >
          <el-option label="全部" value="all" />
          <el-option label="待审" value="pending" />
          <el-option label="客户通过" value="customer_approved" />
          <el-option label="客户不通过" value="customer_rejected" />
        </el-select>
      </div>
    </div>
    <div class="gallery-search">
      <span class="gallery-count">
        <span v-if="!global" class="gallery-scope-hint">{{ me.org_name }} · 本机构账号 · </span>
        共 <b>{{ count(total) }}</b> 个账号 · 本页 {{ accounts?.length || 0 }} 个
      </span>
      <div class="gallery-page-size">
        <span>每页显示</span>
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
        :global="props.global"
        @rate="openRating"
      />
    </div>
    <div v-else-if="!loading" class="account-empty-note">
      {{
        orgFilter || importStart || importEnd
          ? '当前筛选条件下暂无待审账号'
          : '暂无待审账号，已审核结果可在审核日志中查看'
      }}
    </div>
    <div v-if="next || trail.length" class="pager">
      <span>第 {{ trail.length + 1 }} 页 · 每页 {{ pageSize }} 个</span>
      <el-button :disabled="!trail.length || loading" @click="search">首页</el-button>
      <el-button :disabled="!trail.length || loading" @click="previousPage">上一页</el-button>
      <el-button :disabled="!next || loading" @click="nextPage">下一页</el-button>
    </div>
  </section>
  <CustomerRatingDialog
    v-if="ratingOpen"
    v-model="ratingOpen"
    :account="ratingAccount"
    @saved="load(true)"
  />
</template>
