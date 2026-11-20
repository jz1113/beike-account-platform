<script setup lang="ts">
import { ref } from 'vue'
import { ElSelect, ElOption } from 'element-plus/es/components/select/index'
import { ElTable, ElTableColumn } from 'element-plus/es/components/table/index'
import 'element-plus/es/components/select/style/css'
import 'element-plus/es/components/table/style/css'
import 'element-plus/es/components/table-column/style/css'
import { api, download } from '../api'
import { useAction } from '../composables/useAction'
import { useLoader } from '../composables/useLoader'
import { count, date } from '../utils/format'
import { validHomepage } from '../utils/account'

// 页面只展示有效记录。壳层仍会带上状态，这里固定按有效数据查询。
defineModel<string>('status', { default: 'ACCEPTED' })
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
        '&status=ACCEPTED' +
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
function resetFilters() {
  platform.value = 'ALL'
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
  <div class="history-overview" :aria-busy="loading">
    <div class="history-metric accepted">
      <div class="history-metric-value">
        <span>有效数据</span><strong>{{ count(data.summary?.accepted) }}</strong>
      </div>
      <p class="history-overview-note">仅展示有效历史数据，数量随平台和关键词更新</p>
    </div>
  </div>
  <section class="panel">
    <div class="panel-heading">
      <div>
        <h3>历史账号数据</h3>
        <p class="muted">已导入的历史记录，用于后续账号查重</p>
      </div>
      <div class="history-heading-actions">
        <el-button class="btn-beike-green-soft" :disabled="busy" @click="downloadFailures"
          >下载失败明细</el-button
        ><el-button class="btn-beike-green" :disabled="busy" @click="downloadValid"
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
            value="抖音" /><el-option label="小红书" value="小红书" /><el-option
            label="B站"
            value="B站"
        /></el-select>
      </div>
      <div class="history-keyword">
        <label>关键词</label
        ><el-input
          v-model="query"
          aria-label="关键词"
          placeholder="搜索账号昵称 / 账号 ID / 主页链接"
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
    <el-table
      :data="data.items"
      v-loading="loading && !data.items.length"
      stripe
      empty-text="暂无符合筛选条件的历史数据"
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
      /><el-table-column label="主页链接" min-width="260" class-name="history-homepage-cell"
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
      /><el-table-column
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
