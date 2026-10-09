<script setup lang="ts">
import { ref } from 'vue'
import { Download } from '@element-plus/icons-vue'
import { api, download } from '../api'
import { useAction } from '../composables/useAction'
import { useLoader } from '../composables/useLoader'
import { count, date } from '../utils/format'
import { validHomepage } from '../utils/account'

// 看板“有效历史数据”卡片会带着状态筛选跳转进来，用户修改后回写给壳层。
const status = defineModel<string>('status', { default: 'ALL' })
const emit = defineEmits<{ loaded: [] }>()

const data = ref<any>({ items: [], total: 0, next: 0 })
const platform = ref('ALL')
const query = ref('')
const after = ref(0)
const trail = ref<number[]>([])
const { busy, run } = useAction()

const { loading, refresh: load } = useLoader(
  () =>
    api(
      '/history-accounts?platform=' +
        encodeURIComponent(platform.value === 'ALL' ? '' : platform.value) +
        '&status=' +
        (status.value === 'ALL' ? '' : status.value) +
        '&q=' +
        encodeURIComponent(query.value) +
        '&after=' +
        after.value
    ),
  (result) => {
    data.value = result
    emit('loaded')
  }
)

function search() {
  after.value = 0
  trail.value = []
  void load()
}
function filterStatus(value: string) {
  status.value = value
  search()
}
function resetFilters() {
  platform.value = 'ALL'
  status.value = 'ALL'
  query.value = ''
  search()
}
function nextPage() {
  if (loading.value || !data.value.next) return
  trail.value.push(after.value)
  after.value = data.value.next
  void load()
}
function previousPage() {
  if (loading.value || !trail.value.length) return
  after.value = trail.value.pop() || 0
  void load()
}
const downloadFailures = () =>
  run(() => download('/rejections.xlsx?kind=HISTORY', '历史数据失败明细.xlsx'))
const downloadValid = () => run(() => download('/history-valid.xlsx', '全部有效历史数据.xlsx'))
function shortHome(url?: string) {
  if (!url) return '—'
  try {
    const parsed = new URL(url)
    const tail = parsed.pathname.replace(/\/$/, '').slice(-6)
    return parsed.hostname.replace(/^www\./, '') + '/…' + tail
  } catch {
    return url.length > 28 ? url.slice(0, 22) + '…' : url
  }
}

void load()
defineExpose({ refresh: load })
</script>

<template>
  <div class="history-overview" v-loading="loading">
    <button
      v-for="card in [
        { key: 'total', label: '总条数', status: 'ALL' },
        { key: 'accepted', label: '有效数据', status: 'ACCEPTED' },
        { key: 'duplicate', label: '重复数据', status: 'DUPLICATE' },
        { key: 'rejected', label: '异常数据', status: 'REJECTED' }
      ]"
      :key="card.key"
      :class="[card.key, { selected: status === card.status }]"
      :aria-pressed="status === card.status"
      @click="filterStatus(card.status)"
    >
      <span
        >{{ card.label }}<small>{{ status === card.status ? '当前筛选' : '点击筛选' }}</small></span
      ><strong>{{ count(data.summary?.[card.key]) }}</strong>
    </button>
  </div>
  <p class="history-overview-note">概览随平台和关键词更新，点击卡片筛选状态</p>
  <section class="panel">
    <div class="panel-heading">
      <div>
        <h3>历史账号数据</h3>
        <p class="muted">已导入的历史记录，用于后续账号查重</p>
      </div>
      <div>
        <el-button :icon="Download" :disabled="busy" @click="downloadFailures"
          >下载失败明细</el-button
        ><el-button type="primary" :icon="Download" :disabled="busy" @click="downloadValid"
          >下载全部有效数据</el-button
        >
      </div>
    </div>
    <div class="history-filters">
      <div>
        <label>平台</label
        ><el-select v-model="platform" aria-label="平台" @change="search"
          ><el-option label="全部平台" value="ALL" /><el-option
            label="抖音"
            value="抖音" /><el-option label="小红书" value="小红书"
        /></el-select>
      </div>
      <div>
        <label>状态</label
        ><el-select v-model="status" aria-label="状态" @change="search"
          ><el-option label="全部状态" value="ALL" /><el-option
            label="有效"
            value="ACCEPTED" /><el-option label="重复" value="DUPLICATE" /><el-option
            label="异常"
            value="REJECTED"
        /></el-select>
      </div>
      <div class="history-keyword">
        <label>关键词</label
        ><el-input
          v-model="query"
          aria-label="关键词"
          placeholder="搜索昵称 / 账号 ID / 主页"
          clearable
          @clear="search"
          @keyup.enter="search"
        />
      </div>
      <div class="history-filter-actions">
        <el-button type="primary" @click="search">查询</el-button
        ><el-button @click="resetFilters()">重置</el-button>
      </div>
    </div>
    <p class="history-result-count">筛选结果：{{ count(data.total) }} 条</p>
    <el-table :data="data.items" v-loading="loading" stripe empty-text="暂无符合筛选条件的历史数据"
      ><el-table-column prop="platform" label="平台" width="75" /><el-table-column
        prop="nickname"
        label="账号昵称"
        min-width="115"
        show-overflow-tooltip
      /><el-table-column
        prop="account_id"
        label="账号 ID"
        min-width="150"
        show-overflow-tooltip
      /><el-table-column label="主页" min-width="260" class-name="history-homepage-cell"
        ><template #default="{ row }"
          ><a
            v-if="validHomepage(row.homepage)"
            :href="row.homepage"
            target="_blank"
            rel="noopener noreferrer"
            :title="row.homepage"
            >{{ shortHome(row.homepage) }}</a
          ><span v-else>{{ row.homepage || '—' }}</span></template
        ></el-table-column
      ><el-table-column
        prop="filename"
        label="导入批次"
        min-width="140"
        show-overflow-tooltip
      /><el-table-column label="状态" width="80"
        ><template #default="{ row }"
          ><el-tag
            :type="
              row.outcome === 'ACCEPTED'
                ? 'success'
                : row.outcome === 'DUPLICATE'
                  ? 'warning'
                  : 'danger'
            "
            >{{
              row.outcome === 'ACCEPTED' ? '有效' : row.outcome === 'DUPLICATE' ? '重复' : '异常'
            }}</el-tag
          ></template
        ></el-table-column
      ><el-table-column
        v-if="data.items?.some((row: any) => row.reason)"
        prop="reason"
        label="说明"
        min-width="110"
        show-overflow-tooltip
      /><el-table-column label="导入时间" width="175"
        ><template #default="{ row }">{{ date(row.submitted_at) }}</template></el-table-column
      ></el-table
    >
    <div class="pager">
      <span>第 {{ trail.length + 1 }} 页 · 每页 50 条</span
      ><el-button :disabled="!trail.length || loading" @click="previousPage">上一页</el-button
      ><el-button :disabled="!data.next || loading" @click="nextPage">下一页</el-button>
    </div>
  </section>
</template>
