<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { ElSelect, ElOption } from 'element-plus/es/components/select/index'
import { ElTable, ElTableColumn } from 'element-plus/es/components/table/index'
import { ElTag } from 'element-plus/es/components/tag/index'
import 'element-plus/es/components/select/style/css'
import 'element-plus/es/components/table/style/css'
import 'element-plus/es/components/table-column/style/css'
import 'element-plus/es/components/tag/style/css'
import { ElMessage } from '../plugins/element'
import { Download } from '@element-plus/icons-vue'
import { api, download } from '../api'
import CustomerRatingDialog from './CustomerRatingDialog.vue'
import { CUSTOMER_APPROVED, CUSTOMER_PENDING } from '../constants/rating'
import type { RatingAccount } from '../types/rating'
import { validHomepage } from '../utils/account'
import { aliasOrgName, allOrgsLabel, orgFieldLabel } from '../utils/orgAlias'
import { dateOrDash } from '../utils/format'
const props = defineProps<{
  state: string
  start: string
  end: string
  timeBasis?: string
  organizations: any[]
  snapshot: any
  global: boolean
  levelFilter?: string
  orgId?: number
  groupId?: number
  reporter?: string
  platform?: string
  category?: string
  rejectReason?: string
  rejectBlank?: boolean
  drawer?: boolean
}>()
const emit = defineEmits<{ 'rating-saved': []; 'state-change': [string] }>()
const quickStates = computed(() => [
  { key: 'total', label: '全部' },
  { key: 'pending', label: '待终审' },
  { key: 'ready', label: '待导出' },
  { key: 'exported', label: '已导出' },
  { key: 'rejected', label: '未通过' },
  { key: 'distributed', label: '已分发' },
  { key: 'customer_approved', label: '客户通过' },
  { key: props.global ? 'customer_review_pending' : 'customer_pending', label: '待客户审核' },
  { key: 'customer_rejected', label: '客户不通过' },
  { key: 'pending_distribution', label: '待评级' }
])
const labels: Record<string, string> = {
  pending: '待终审',
  ready: '待导出',
  exported: '已导出',
  rejected: '未通过',
  distributed: '已分发',
  customer_approved: '客户审核通过',
  customer_pending: '待客户审核',
  customer_review_pending: '待客户审核',
  customer_rejected: '客户审核不通过',
  pending_distribution: '待评级'
}
const distributionStates = new Set([
  'distributed',
  'customer_approved',
  'customer_pending',
  'customer_review_pending',
  'customer_rejected',
  'pending_distribution'
])
const isDistributionState = computed(() => distributionStates.has(props.state))
const timeColumns = computed(() => {
  const submitted = { key: 'created_at', label: '提报时间' }
  const distributed = { key: 'distribute_time', label: '分发数据时间' }
  return props.timeBasis === 'distribute' ? [distributed, submitted] : [submitted, distributed]
})
function detailLabel(state: string) {
  if (state === 'total') return props.timeBasis === 'distribute' ? '全部分发账号' : '全部提报账号'
  return labels[state]
}
const rows = ref<any[]>([]),
  total = ref(0),
  next = ref(0),
  after = ref(0),
  trail = ref<number[]>([]),
  query = ref(''),
  org = ref(props.global ? Number(props.orgId || 0) : 0),
  filterAudit = ref('ALL'),
  filterLevel = ref('ALL'),
  filterReporter = ref(''),
  filterPlatform = ref(''),
  filterCategory = ref(''),
  filterReason = ref(''),
  filterReasonBlank = ref(false),
  loading = ref(false),
  downloading = ref(false),
  error = ref('')
let sequence = 0
function buildParams() {
  const params = new URLSearchParams({
    review_filter: props.state,
    time_basis: props.timeBasis === 'distribute' ? 'distribute' : 'storage',
    start_date: props.start,
    end_date: props.end,
    q: query.value,
    org_id: String(props.global ? org.value : 0)
  })
  if (filterAudit.value !== 'ALL') params.set('customer_audit_status', filterAudit.value)
  if (filterLevel.value !== 'ALL') params.set('customer_level', filterLevel.value)
  if (props.groupId) params.set('group_id', String(props.groupId))
  const reporter = filterReporter.value.trim()
  if (reporter) params.set('reporter', reporter)
  if (filterPlatform.value) params.set('platform', filterPlatform.value)
  if (filterCategory.value) params.set('category', filterCategory.value)
  if (filterReasonBlank.value) params.set('customer_reject_blank', 'true')
  else if (filterReason.value.trim())
    params.set('customer_reject_reason', filterReason.value.trim())
  return params
}
function downloadFilename() {
  const reporter = filterReporter.value.trim()
  const base = detailLabel(props.state) + '-数据明细'
  return reporter ? `${base}-${reporter}.xlsx` : `${base}.xlsx`
}
async function downloadTable() {
  if (downloading.value) return
  downloading.value = true
  try {
    await download('/accounts.xlsx?' + buildParams(), downloadFilename())
  } catch (e) {
    ElMessage.error((e as Error).message)
  } finally {
    downloading.value = false
  }
}
async function load() {
  const seq = ++sequence
  loading.value = true
  error.value = ''
  try {
    const params = buildParams()
    params.set('after', String(after.value))
    params.set('limit', '24')
    const data = await api('/accounts?' + params)
    if (seq !== sequence) return
    rows.value = data.items || []
    total.value = data.total
    next.value = data.next
  } catch (e) {
    if (seq === sequence) {
      rows.value = []
      total.value = 0
      next.value = 0
      error.value = (e as Error).message
    }
  } finally {
    if (seq === sequence) loading.value = false
  }
}
function search() {
  after.value = 0
  trail.value = []
  void load()
}
function forward() {
  if (loading.value || !next.value) return
  trail.value.push(after.value)
  after.value = next.value
  void load()
}
function back() {
  if (loading.value || !trail.value.length) return
  after.value = trail.value.pop() || 0
  void load()
}
const stateLabel = (r: any) =>
  r.status === 'EXPORTED'
    ? '已导出'
    : r.status === 'REJECTED'
      ? '未通过'
      : r.review_state === 'APPROVED'
        ? '待导出'
        : '待终审'
const customerLabel = (r: any) => r.customer_audit_status || '—'
function customerTagType(status?: string) {
  if (status === CUSTOMER_APPROVED) return 'success'
  if (status === CUSTOMER_PENDING) return 'warning'
  return 'danger'
}
const ratingOpen = ref(false)
const ratingAccount = ref<RatingAccount | null>(null)
function openRating(row: RatingAccount) {
  ratingAccount.value = row
  ratingOpen.value = true
}
function onRatingSaved() {
  emit('rating-saved')
  void load()
}
function syncLevelFilter() {
  filterLevel.value = props.levelFilter && props.levelFilter !== 'ALL' ? props.levelFilter : 'ALL'
}
function syncReporterFilter() {
  filterReporter.value = (props.reporter || '').trim()
}
function syncDrillFilters() {
  filterPlatform.value = (props.platform || '').trim()
  filterCategory.value = (props.category || '').trim()
  filterReason.value = (props.rejectReason || '').trim()
  filterReasonBlank.value = !!props.rejectBlank
}
const activeFilterTags = computed(() => {
  const tags: { key: string; label: string }[] = []
  if (props.global && org.value) {
    const name = props.organizations.find((o) => o.id === org.value)?.name
    if (name)
      tags.push({
        key: 'org',
        label: orgFieldLabel(true) + '：' + aliasOrgName(name, props.organizations, true)
      })
  }
  if (filterReporter.value.trim())
    tags.push({ key: 'reporter', label: '提报人：' + filterReporter.value.trim() })
  if (filterPlatform.value) tags.push({ key: 'platform', label: '平台：' + filterPlatform.value })
  if (filterCategory.value) tags.push({ key: 'category', label: '类目：' + filterCategory.value })
  if (filterReasonBlank.value) tags.push({ key: 'reason', label: '原因：未填写' })
  else if (filterReason.value.trim())
    tags.push({ key: 'reason', label: '原因：' + filterReason.value.trim() })
  if (filterLevel.value !== 'ALL') tags.push({ key: 'level', label: '等级 ' + filterLevel.value })
  if (filterAudit.value !== 'ALL') tags.push({ key: 'audit', label: filterAudit.value })
  if (query.value.trim()) tags.push({ key: 'q', label: '搜索：' + query.value.trim() })
  return tags
})
function clearDetailFilters() {
  if (props.global) org.value = Number(props.orgId || 0)
  filterReporter.value = ''
  filterPlatform.value = ''
  filterCategory.value = ''
  filterReason.value = ''
  filterReasonBlank.value = false
  filterLevel.value = 'ALL'
  filterAudit.value = 'ALL'
  query.value = ''
  search()
}
function pickQuickState(key: string) {
  if (key !== props.state) emit('state-change', key)
}
// 任何外部筛选条件变化都只触发一次重新查询（等级筛选随看板卡片联动）。
watch(
  () => props.orgId,
  (id) => {
    if (!props.global) return
    const next = Number(id || 0)
    if (org.value === next) return
    org.value = next
    search()
  }
)
watch(
  () => [
    props.state,
    props.start,
    props.end,
    props.timeBasis,
    props.snapshot,
    props.levelFilter,
    props.groupId,
    props.reporter,
    props.platform,
    props.category,
    props.rejectReason,
    props.rejectBlank
  ],
  (now, old) => {
    if (!old || now.slice(0, 5).some((v, i) => v !== old[i])) filterAudit.value = 'ALL'
    syncLevelFilter()
    if (!old || now[7] !== old[7]) syncReporterFilter()
    if (!old || now.slice(8).some((value, index) => value !== old[index + 8])) syncDrillFilters()
    search()
  },
  { immediate: true }
)
</script>
<template>
  <section class="panel dashboard-details" :class="{ 'is-drawer': drawer }">
    <div class="panel-heading">
      <h3>
        {{ detailLabel(state) }} · 数据明细 <small>共 {{ total.toLocaleString() }} 条</small>
      </h3>
      <div class="panel-heading-actions">
        <el-button
          :class="global ? 'btn-beike-green' : 'btn-supplier-white'"
          :icon="Download"
          :loading="downloading"
          @click="downloadTable"
          >下载表格</el-button
        >
      </div>
    </div>
    <div class="detail-state-pills" role="tablist" aria-label="明细状态切换">
      <button
        v-for="s in quickStates"
        :key="s.key"
        type="button"
        role="tab"
        :class="{ active: state === s.key }"
        :aria-selected="state === s.key"
        @click="pickQuickState(s.key)"
      >
        {{ s.label }}
      </button>
    </div>
    <div v-if="activeFilterTags.length" class="detail-active-filters">
      <span class="detail-active-label">当前筛选</span>
      <el-tag v-for="t in activeFilterTags" :key="t.key" size="small" type="info">{{
        t.label
      }}</el-tag>
      <el-button link type="primary" @click="clearDetailFilters">清空筛选</el-button>
    </div>
    <div class="detail-filters">
      <el-select
        v-if="global"
        v-model="org"
        :aria-label="orgFieldLabel(true) + '筛选'"
        @change="search"
        ><el-option :label="allOrgsLabel(true)" :value="0" /><el-option
          v-for="o in organizations.filter((o) => o.kind === 'SUPPLIER')"
          :key="o.id"
          :label="aliasOrgName(o.name, organizations, true)"
          :value="o.id" /></el-select
      ><el-select
        v-if="isDistributionState"
        v-model="filterAudit"
        aria-label="审核状态"
        style="width: 140px"
        @change="search"
        ><el-option label="全部审核状态" value="ALL" /><el-option
          label="审核通过"
          value="审核通过" /><el-option label="待审核" value="待审核" /><el-option
          label="审核不通过"
          value="审核不通过" /></el-select
      ><el-select v-model="filterLevel" aria-label="账号等级" style="width: 120px" @change="search"
        ><el-option label="全部等级" value="ALL" /><el-option
          v-for="lvl in ['S', 'A', 'B', 'C', 'D']"
          :key="lvl"
          :label="lvl + ' 级'"
          :value="lvl" /></el-select
      ><el-input
        v-model="filterReporter"
        placeholder="按提报人筛选"
        clearable
        class="detail-reporter-input"
        @clear="search"
        @keyup.enter="search"
      /><el-input
        v-model="query"
        placeholder="搜索账号昵称 / 账号 ID / 主页链接"
        clearable
        @clear="search"
        @keyup.enter="search"
      /><el-button :loading="loading" @click="search">查询</el-button
      ><span
        >{{ timeBasis === 'distribute' ? '分发数据时间' : '提报时间' }}：{{ start || '不限' }} 至
        {{ end || '不限' }}</span
      >
    </div>
    <el-alert v-if="error" :title="error" type="error" :closable="false" /><el-alert
      v-if="isDistributionState && !loading && !rows.length && !error"
      type="info"
      :closable="false"
      show-icon
      title="暂无校准账号"
      description="贝壳上传评级表并同步后，本机构账号的客户审核结果会显示在这里。可切换时间维度为「分发数据时间」或清空日期筛选。"
    /><el-table
      :data="rows"
      v-loading="loading && !rows.length"
      stripe
      :empty-text="isDistributionState ? '当前筛选下暂无校准账号' : '当前条件下暂无账号'"
      header-cell-class-name="detail-table-header"
      ><el-table-column
        v-for="col in timeColumns"
        :key="col.key"
        :label="col.label"
        width="180"
        fixed="left"
        ><template #default="{ row }">{{ dateOrDash(row[col.key]) }}</template></el-table-column
      ><el-table-column :label="orgFieldLabel(global)" min-width="110"
        ><template #default="{ row }">{{
          aliasOrgName(row.org_name, organizations, global)
        }}</template></el-table-column
      ><el-table-column prop="platform" label="平台" width="90" /><el-table-column
        prop="category"
        label="类目"
        min-width="90"
        show-overflow-tooltip
      /><el-table-column
        prop="nickname"
        label="账号昵称"
        min-width="130"
        show-overflow-tooltip
      /><el-table-column
        prop="account_id"
        label="账号 ID"
        min-width="140"
        show-overflow-tooltip
      /><el-table-column label="主页链接" min-width="180"
        ><template #default="{ row }"
          ><a
            v-if="validHomepage(row.homepage)"
            class="detail-homepage"
            :href="row.homepage"
            target="_blank"
            rel="noopener noreferrer"
            :title="row.homepage"
            >{{ row.homepage }}</a
          ><span v-else class="detail-no-link">—</span></template
        ></el-table-column
      ><el-table-column
        prop="reporter"
        label="提报人"
        min-width="90"
        show-overflow-tooltip
      /><el-table-column
        prop="group_name"
        label="分组"
        min-width="100"
        show-overflow-tooltip
      /><el-table-column label="内审状态" width="96"
        ><template #default="{ row }"
          ><el-tag
            :type="
              row.status === 'REJECTED'
                ? 'danger'
                : row.review_state === 'APPROVED'
                  ? 'success'
                  : 'warning'
            "
            >{{ stateLabel(row) }}</el-tag
          ></template
        ></el-table-column
      ><el-table-column
        prop="reason"
        label="内审意见"
        min-width="140"
        show-overflow-tooltip
      /><el-table-column label="客户审核" width="160"
        ><template #default="{ row }"
          ><el-tag
            v-if="row.customer_audit_status"
            :type="customerTagType(row.customer_audit_status)"
            >{{ customerLabel(row) }}</el-tag
          ><span v-else class="detail-no-link">—</span
          ><el-tag
            v-if="row.customer_manual"
            type="warning"
            effect="plain"
            size="small"
            class="detail-manual-tag"
            title="已被高级管理员人工修正"
            >人工修正</el-tag
          ></template
        ></el-table-column
      ><el-table-column label="账号等级" width="88"
        ><template #default="{ row }"
          ><span v-if="row.customer_level">{{ row.customer_level }} 级</span
          ><span v-else class="detail-no-link">—</span></template
        ></el-table-column
      ><el-table-column
        prop="customer_reject_reason"
        label="客户原因"
        min-width="130"
        show-overflow-tooltip
      /><el-table-column
        prop="customer_note"
        label="备注"
        min-width="110"
        show-overflow-tooltip
      /><el-table-column v-if="global" label="操作" width="88" fixed="right"
        ><template #default="{ row }"
          ><el-button
            v-if="row.distribute_time"
            link
            class="beike-green"
            @click="openRating(row as RatingAccount)"
            >修正</el-button
          ></template
        ></el-table-column
      ></el-table
    >
    <div class="pager">
      <el-button :disabled="loading || !trail.length" @click="back">上一页</el-button
      ><span>第 {{ trail.length + 1 }} 页</span
      ><el-button :disabled="loading || !next" @click="forward">下一页</el-button>
    </div>
    <CustomerRatingDialog
      v-model="ratingOpen"
      :account="ratingAccount"
      :org-label="aliasOrgName(ratingAccount?.org_name, organizations, global)"
      @saved="onRatingSaved"
    />
  </section>
</template>
<style scoped>
.dashboard-details {
  margin-top: 20px;
}
.dashboard-details.is-drawer {
  margin-top: 0;
  border: 0;
  padding: 0;
  background: transparent;
  box-shadow: none;
}
.panel-heading-actions {
  display: flex;
  flex-direction: row;
  gap: 10px;
  align-items: center;
  flex-shrink: 0;
}
.panel-heading small {
  font-size: 12px;
  font-weight: 400;
  margin-left: 10px;
  color: #7b8ca4;
}
.detail-state-pills {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  margin: 12px 0 0;
}
.detail-state-pills button {
  border: 1px solid #dde5ef;
  background: #f8fafc;
  color: #4a5d78;
  border-radius: 999px;
  padding: 4px 12px;
  font-size: 12px;
  cursor: pointer;
  transition:
    border-color 0.15s,
    background 0.15s,
    color 0.15s;
}
.detail-state-pills button:hover {
  border-color: #719cff;
  color: #2f5fd0;
}
.detail-state-pills button.active {
  border-color: #487aff;
  background: #eef4ff;
  color: #2457c2;
  font-weight: 600;
}
.detail-active-filters {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px;
  margin: 10px 0 0;
}
.detail-active-label {
  font-size: 12px;
  color: #7b8ca4;
}
.detail-filters {
  display: flex;
  gap: 12px;
  flex-wrap: wrap;
  margin: 16px 0;
  align-items: center;
}
.detail-filters .el-select {
  width: 160px;
}
.detail-filters .detail-reporter-input {
  width: 140px;
}
.detail-filters .el-input:not(.detail-reporter-input) {
  width: min(320px, 36vw);
}
.detail-filters > span {
  font-size: 12px;
  color: #7b8ca4;
}
.detail-homepage {
  display: inline-block;
  max-width: 240px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  vertical-align: bottom;
  color: #3d6fd4;
}
.detail-homepage:hover {
  color: #2457c2;
  text-decoration: underline;
}
.detail-no-link {
  color: #a0adbd;
}
.detail-manual-tag {
  margin-left: 6px;
}
</style>
