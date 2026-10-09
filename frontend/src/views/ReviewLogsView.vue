<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { Download } from '@element-plus/icons-vue'
import { ElMessage } from '../plugins/element'
import { api, download } from '../api'
import { date } from '../utils/format'

defineProps<{ user: any }>()

const PAGE_SIZE = 50
const items = ref<any[]>([])
const decision = ref('ALL')
const loading = ref(false)
const downloading = ref(false)
const error = ref('')
const before = ref(0)
const trail = ref<number[]>([])
let sequence = 0

async function load() {
  const seq = ++sequence
  loading.value = true
  error.value = ''
  try {
    const params = new URLSearchParams({
      decision: decision.value === 'ALL' ? '' : decision.value,
      before: String(before.value)
    })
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
async function downloadLogs() {
  if (downloading.value) return
  downloading.value = true
  try {
    await download(
      '/review-logs.xlsx?decision=' + (decision.value === 'ALL' ? '' : decision.value),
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
onMounted(load)
</script>

<template>
  <section class="review-page">
    <div class="review-heading">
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
          <el-option label="全部结果" value="ALL" />
          <el-option label="通过" value="APPROVED" />
          <el-option label="驳回" value="REJECTED" />
        </el-select>
        <el-button :icon="Download" type="primary" :loading="downloading" @click="downloadLogs"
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
        max-height="58vh"
        empty-text="暂无审核记录"
        :row-class-name="
          ({ row }: { row: any }) => (row.decision === 'REJECTED' ? 'log-row-rejected' : '')
        "
      >
        <el-table-column prop="nickname" label="账号昵称" min-width="150" />
        <el-table-column prop="account_id" label="账号 ID" min-width="150" />
        <el-table-column prop="org_name" label="机构" min-width="110" />
        <el-table-column prop="reviewer" label="审核人" min-width="100" />
        <el-table-column label="结果" width="90">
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
        <span>第 {{ trail.length + 1 }} 页</span>
        <el-button :disabled="items.length < PAGE_SIZE || loading" @click="next">下一页</el-button>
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
