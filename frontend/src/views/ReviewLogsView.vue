<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { ElDatePicker } from 'element-plus/es/components/date-picker/index'
import { ElSelect, ElOption } from 'element-plus/es/components/select/index'
import { ElTable, ElTableColumn } from 'element-plus/es/components/table/index'
import 'element-plus/es/components/date-picker/style/css'
import 'element-plus/es/components/select/style/css'
import 'element-plus/es/components/table/style/css'
import 'element-plus/es/components/table-column/style/css'
import { Download } from '@element-plus/icons-vue'
import { ElMessage } from '../plugins/element'
import { api, download } from '../api'
import { validHomepage } from '../utils/account'
import { date, dateKey } from '../utils/format'
import { aliasOrgName, allOrgsLabel, orgFieldLabel } from '../utils/orgAlias'

const props = defineProps<{ user: any; organizations: any[] }>()

const pageSizes = [20, 50, 100]
const items = ref<any[]>([])
const decision = ref('ALL')
const orgFilter = ref(0)
const startDate = ref('')
const endDate = ref('')
const pageSize = ref(50)
const loading = ref(false)
const downloading = ref(false)
const error = ref('')
const before = ref(0)
const trail = ref<number[]>([])
let sequence = 0

const supplierOrgs = computed(() => props.organizations.filter((o) => o.kind === 'SUPPLIER'))
const filtered = computed(
  () => decision.value !== 'ALL' || orgFilter.value > 0 || !!startDate.value || !!endDate.value
)
const disableStart = (value: Date) => !!endDate.value && dateKey(value) > endDate.value
const disableEnd = (value: Date) => !!startDate.value && dateKey(value) < startDate.value

function filterParams() {
  return new URLSearchParams({
    decision: decision.value === 'ALL' ? '' : decision.value,
    org_id: orgFilter.value > 0 ? String(orgFilter.value) : '',
    start_date: startDate.value || '',
    end_date: endDate.value || ''
  })
}
async function load() {
  const seq = ++sequence
  loading.value = true
  error.value = ''
  try {
    const params = filterParams()
    params.set('before', String(before.value))
    params.set('limit', String(pageSize.value))
    const data = await api('/review-logs?' + params, 'GET', undefined, undefined, 30_000)
    if (seq === sequence) items.value = data || []
  } catch (e) {
    if (seq === sequence) {
      items.value = []
      error.value = (e as Error).message
    }
  } finally {
    if (seq === sequence) loading.value = false
  }
}
function search() {
  before.value = 0
  trail.value = []
  void load()
}
function resetFilters() {
  decision.value = 'ALL'
  orgFilter.value = 0
  startDate.value = ''
  endDate.value = ''
  search()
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
function downloadName() {
  const result =
    decision.value === 'APPROVED' ? '通过' : decision.value === 'REJECTED' ? '驳回' : '全部'
  const found = supplierOrgs.value.find((o) => o.id === orgFilter.value)?.name
  const orgName = aliasOrgName(found, props.organizations, props.user.role === 'SUPER_ADMIN')
  const range = [orgName, startDate.value, endDate.value].filter(Boolean).join('_')
  return range ? `审核日志-${result}-${range}.xlsx` : `审核日志-${result}.xlsx`
}
async function downloadLogs() {
  if (downloading.value) return
  downloading.value = true
  try {
    await download('/review-logs.xlsx?' + filterParams(), downloadName())
  } catch (e) {
    ElMessage.error((e as Error).message)
  } finally {
    downloading.value = false
  }
}
onMounted(load)
</script>

<template>
  <section class="review-page">
    <div class="review-heading">
      <div>
        <p>
          {{ user.role === 'SUPER_ADMIN' ? '全部组号审核记录' : '本机构审核记录' }} · 按审核时间倒序
        </p>
      </div>
      <div class="log-result-tools">
        <div class="import-date-range">
          <el-date-picker
            v-model="startDate"
            type="date"
            value-format="YYYY-MM-DD"
            placeholder="开始日期"
            aria-label="审核开始日期"
            :disabled="downloading"
            :disabled-date="disableStart"
            @change="search"
          />
          <span>至</span>
          <el-date-picker
            v-model="endDate"
            type="date"
            value-format="YYYY-MM-DD"
            placeholder="结束日期"
            aria-label="审核结束日期"
            :disabled="downloading"
            :disabled-date="disableEnd"
            @change="search"
          />
        </div>
        <el-select
          v-if="user.role === 'SUPER_ADMIN'"
          v-model="orgFilter"
          class="review-org-select"
          :aria-label="orgFieldLabel(user.role === 'SUPER_ADMIN') + '筛选'"
          :disabled="downloading"
          @change="search"
        >
          <el-option :label="allOrgsLabel(user.role === 'SUPER_ADMIN')" :value="0" />
          <el-option
            v-for="o in supplierOrgs"
            :key="o.id"
            :label="aliasOrgName(o.name, organizations, user.role === 'SUPER_ADMIN')"
            :value="o.id"
          />
        </el-select>
        <el-select
          v-model="decision"
          aria-label="审核结果"
          :disabled="downloading"
          @change="search"
        >
          <el-option label="全部结果" value="ALL" />
          <el-option label="通过" value="APPROVED" />
          <el-option label="驳回" value="REJECTED" />
        </el-select>
        <div class="log-page-size">
          <span>每页</span>
          <el-select
            v-model="pageSize"
            aria-label="每页条数"
            :disabled="downloading"
            @change="search"
          >
            <el-option v-for="n in pageSizes" :key="n" :label="String(n)" :value="n" />
          </el-select>
        </div>
        <el-button v-if="filtered" :disabled="downloading" @click="resetFilters">重置</el-button>
        <el-button
          :icon="Download"
          :class="props.user?.role === 'SUPER_ADMIN' ? 'btn-beike-green' : 'btn-supplier-white'"
          :loading="downloading"
          @click="downloadLogs"
          >下载数据</el-button
        >
      </div>
    </div>

    <el-alert v-if="error" class="review-error" :title="error" type="error" :closable="false" />
    <section class="panel review-log-results" :aria-busy="loading">
      <div v-if="loading" class="review-log-loading" role="status">
        <span class="review-spinner" aria-hidden="true"></span>正在加载审核记录
      </div>
      <el-table
        :data="items"
        max-height="calc(100vh - 230px)"
        empty-text="暂无审核记录"
        :row-class-name="
          ({ row }: { row: any }) => (row.decision === 'REJECTED' ? 'log-row-rejected' : '')
        "
      >
        <el-table-column prop="platform" label="平台" width="90" />
        <el-table-column :label="orgFieldLabel(user.role === 'SUPER_ADMIN')" min-width="110">
          <template #default="{ row }">{{
            aliasOrgName(row.org_name, organizations, user.role === 'SUPER_ADMIN')
          }}</template>
        </el-table-column>
        <el-table-column prop="nickname" label="账号昵称" min-width="150" />
        <el-table-column prop="account_id" label="账号 ID" min-width="150" />
        <el-table-column label="主页链接" min-width="180" show-overflow-tooltip>
          <template #default="{ row }">
            <a
              v-if="validHomepage(row.homepage)"
              class="log-homepage"
              :href="row.homepage"
              target="_blank"
              rel="noopener noreferrer"
              :title="row.homepage"
              >{{ row.homepage }}</a
            >
            <span v-else class="log-empty">—</span>
          </template>
        </el-table-column>
        <el-table-column prop="reviewer" label="审核人" min-width="100" />
        <el-table-column label="审核结果" width="100">
          <template #default="{ row }">
            <span class="log-result" :class="row.decision === 'APPROVED' ? 'ok' : 'no'">
              {{ row.decision === 'APPROVED' ? '通过' : '驳回' }}
            </span>
          </template>
        </el-table-column>
        <el-table-column label="审核意见" min-width="240">
          <template #default="{ row }">
            <span v-if="row.note">{{ row.note }}</span>
            <span v-else class="log-empty">—</span>
          </template>
        </el-table-column>
        <el-table-column label="审核时间" width="175">
          <template #default="{ row }">{{ date(row.created_at) }}</template>
        </el-table-column>
      </el-table>
      <div class="pager">
        <el-button :disabled="!trail.length || loading" @click="previous">上一页</el-button>
        <span>第 {{ trail.length + 1 }} 页 · 每页 {{ pageSize }} 条</span>
        <el-button :disabled="items.length < pageSize || loading" @click="next">下一页</el-button>
      </div>
    </section>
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
.review-heading {
  display: flex;
  align-items: center;
  justify-content: flex-start;
  flex-wrap: wrap;
  gap: 12px 16px;
  margin-bottom: 18px;
}
.review-heading p {
  font-size: 12px;
  color: #8999ae;
  margin: 0;
}
.log-result-tools {
  display: flex;
  min-width: 0;
  max-width: 100%;
  flex-wrap: wrap;
  gap: 10px;
  align-items: center;
}
.log-result-tools > .el-select {
  width: 128px;
}
.log-result-tools > .review-org-select {
  width: 148px;
}
.log-page-size {
  display: flex;
  align-items: center;
  gap: 8px;
  color: #78869b;
  font-size: 13px;
}
.log-page-size .el-select {
  width: 88px;
}
.review-log-results {
  position: relative;
}
.log-homepage {
  display: inline-block;
  max-width: 220px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  vertical-align: bottom;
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
.review-spinner {
  display: block;
  width: 16px;
  height: 16px;
  border: 2px solid #dce7fa;
  border-top-color: #4b78d5;
  border-radius: 50%;
  animation: review-spin 0.75s linear infinite;
}
@keyframes review-spin {
  to {
    transform: rotate(360deg);
  }
}
@media (max-width: 760px) {
  .review-heading {
    align-items: flex-start;
    flex-direction: column;
  }
}
</style>
