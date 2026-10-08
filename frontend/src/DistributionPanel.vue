<script setup lang="ts">
import { ref, computed, onMounted } from 'vue'
import { ElMessage } from 'element-plus'
import { 
  Upload, Download, Search, Star, CopyDocument
} from '@element-plus/icons-vue'
import { api, downloadPost } from './api'

const props = defineProps<{
  user: any
  organizations: any[]
}>()

const emit = defineEmits<{
  navigate: [page: string]
}>()

const loading = ref(false)
const exporting = ref(false)
const selectedFile = ref<File | null>(null)
const dragging = ref(false)

// 对准结果数据
const matchData = ref<any>(null)
const rows = ref<any[]>([])
const summary = ref<any>({
  total_rows: 0,
  matched_rows: 0,
  unmatched_rows: 0,
  approved_rows: 0,
  rejected_rows: 0,
  level_stats: {},
  org_stats: [],
  highlight_columns: [],
  current_beijing_day: ''
})

// 筛选控制
const filterOrg = ref('ALL')
const filterStatus = ref('ALL')
const filterLevel = ref('ALL')
const searchKeyword = ref('')
const includeOrgCol = ref(true)

// 分页
const currentPage = ref(1)
const pageSize = ref(20)

// 过滤后的数据列表
const filteredRows = computed(() => {
  return rows.value.filter(r => {
    // 机构筛选
    if (filterOrg.value !== 'ALL') {
      if (filterOrg.value === 'UNMATCHED') {
        if (r.matched) return false
      } else if (r.matched_org_name !== filterOrg.value) {
        return false
      }
    }
    // 状态筛选
    if (filterStatus.value !== 'ALL' && r.audit_status !== filterStatus.value) {
      return false
    }
    // 等级筛选
    if (filterLevel.value !== 'ALL' && r.level !== filterLevel.value) {
      return false
    }
    // 关键词
    if (searchKeyword.value.trim()) {
      const q = searchKeyword.value.trim().toLowerCase()
      const matchText = `${r.nickname} ${r.account_id} ${r.homepage} ${r.matched_org_name} ${r.matched_reporter} ${r.note} ${r.reject_reason}`.toLowerCase()
      if (!matchText.includes(q)) return false
    }
    return true
  })
})

const pagedRows = computed(() => {
  const start = (currentPage.value - 1) * pageSize.value
  return filteredRows.value.slice(start, start + pageSize.value)
})

// 可选机构列表（基于当前解析匹配结果和系统机构列表）
const matchedOrgOptions = computed(() => {
  const set = new Set<string>()
  rows.value.forEach(r => {
    if (r.matched && r.matched_org_name) {
      set.add(r.matched_org_name)
    }
  })
  return Array.from(set)
})

// 上传文件处理
function onFileChange(e: Event) {
  const target = e.target as HTMLInputElement
  if (target.files && target.files[0]) {
    handleFile(target.files[0])
  }
}

function onDrop(e: DragEvent) {
  dragging.value = false
  if (e.dataTransfer?.files && e.dataTransfer.files[0]) {
    handleFile(e.dataTransfer.files[0])
  }
}

function handleFile(file: File) {
  if (!/\.xlsx$/i.test(file.name)) {
    ElMessage.error('请上传 .xlsx 格式的客户评级 Excel 工作簿')
    return
  }
  selectedFile.value = file
  uploadAndMatch()
}

// 执行解析与对准
async function uploadAndMatch() {
  if (!selectedFile.value) return
  loading.value = true
  try {
    const formData = new FormData()
    formData.append('file', selectedFile.value)
    const res = await api('/distribution/match', 'POST', formData)
    matchData.value = res
    summary.value = res.summary
    rows.value = res.rows || []
    currentPage.value = 1
    ElMessage.success(`成功导入并对准 ${summary.value.total_rows} 条账号数据！`)
  } catch (e) {
    ElMessage.error((e as Error).message || '数据对准失败，请检查文件格式')
  } finally {
    loading.value = false
  }
}

// 快捷载入桌面样本数据（方便一键测试桌面“副本审核通过.xlsx”与“副本审核不通过.xlsx”）
async function loadSample(sample: 'pass' | 'fail') {
  loading.value = true
  try {
    const res = await api(`/distribution/match?sample=${sample}`, 'POST')
    matchData.value = res
    summary.value = res.summary
    rows.value = res.rows || []
    currentPage.value = 1
    const name = sample === 'pass' ? '副本审核通过.xlsx' : '副本审核不通过.xlsx'
    ElMessage.success(`成功载入桌面【${name}】并完成库内数据对准！共 ${summary.value.total_rows} 行`)
  } catch (e) {
    ElMessage.error((e as Error).message || '载入桌面样本失败')
  } finally {
    loading.value = false
  }
}

// 导出分发 Excel
async function exportDistribution() {
  if (!rows.value.length) {
    ElMessage.warning('暂无对准数据可供导出')
    return
  }
  exporting.value = true
  try {
    const fileName = `账号数据分发表-${filterOrg.value !== 'ALL' ? filterOrg.value + '-' : ''}${summary.value.current_beijing_day || 'today'}.xlsx`
    await downloadPost('/distribution/export', fileName, {
      rows: rows.value,
      filter_org: filterOrg.value,
      filter_status: filterStatus.value,
      filter_level: filterLevel.value,
      include_org_col: includeOrgCol.value
    })
    ElMessage.success('分发 Excel 导出成功，已完整保留黄色重点标记！')
  } catch (e) {
    ElMessage.error((e as Error).message || '导出失败')
  } finally {
    exporting.value = false
  }
}

function copyText(text: string) {
  if (!text) return
  navigator.clipboard.writeText(text).then(() => {
    ElMessage.success(`已复制: ${text}`)
  }).catch(() => {
    ElMessage.error('复制失败')
  })
}

// 初始化时自动尝试载入通过样本，让用户点进 Tab 即可见直观效果
onMounted(() => {
  if (!rows.value.length) {
    loadSample('pass').catch(() => {})
  }
})
</script>

<template>
  <div class="distribution-hub">
    <!-- 顶部说明与上传卡片 -->
    <section class="panel dist-header-panel">
      <div class="dist-header-title">
        <div>
          <h2>账号数据分发工作台</h2>
          <p class="muted">
            将客户提供的评级表格与系统库内账号精准对齐。系统自动对准所属机构与提报人，<b class="text-gold">黄色高亮列为客户重点所需数据</b>。
          </p>
        </div>
        <div class="header-badge-list">
          <span class="highlight-legend-tag">
            <el-icon><Star /></el-icon> 标黄为核心对准字段（账号、主页、ID、等级、状态、时间）
          </span>
        </div>
      </div>

      <!-- 上传与快捷操作区 -->
      <div class="dist-upload-container">
        <label 
          :class="['dist-dropzone', { dragging }]"
          @dragover.prevent="dragging = true"
          @dragleave.prevent="dragging = false"
          @drop.prevent="onDrop"
        >
          <input type="file" accept=".xlsx" class="dist-file-input" @change="onFileChange" />
          <el-icon :size="28" class="upload-icon"><Upload /></el-icon>
          <div class="dropzone-text">
            <b>拖拽客户评级 Excel 到这里，或点击选择文件</b>
            <small>支持 .xlsx 格式，自动识别表头并匹配系统库内入库账号</small>
          </div>
        </label>

        <div class="quick-samples">
          <span class="sample-label">桌面样例快速载入：</span>
          <el-button 
            type="primary" 
            plain 
            size="small" 
            :loading="loading" 
            @click="loadSample('pass')"
          >
            ⚡ 载入桌面【副本审核通过.xlsx】(306行)
          </el-button>
          <el-button 
            type="danger" 
            plain 
            size="small" 
            :loading="loading" 
            @click="loadSample('fail')"
          >
            ⚡ 载入桌面【副本审核不通过.xlsx】(127行)
          </el-button>
        </div>
      </div>
    </section>

    <!-- 概览数据统计卡片 -->
    <div class="dist-kpi-grid" v-if="rows.length">
      <article class="kpi-card total-card">
        <span class="kpi-title">总对准条数</span>
        <strong class="kpi-value">{{ summary.total_rows }}</strong>
        <small class="kpi-desc">评级表总记录</small>
      </article>

      <article class="kpi-card match-card">
        <span class="kpi-title">库内已对准机构</span>
        <strong class="kpi-value text-blue">{{ summary.matched_rows }}</strong>
        <small class="kpi-desc">
          命中率 {{ summary.total_rows ? Math.round((summary.matched_rows / summary.total_rows) * 100) : 0 }}% · {{ summary.org_stats?.length || 0 }} 个机构
        </small>
      </article>

      <article class="kpi-card approved-card">
        <span class="kpi-title">审核通过</span>
        <strong class="kpi-value text-green">{{ summary.approved_rows }}</strong>
        <small class="kpi-desc">准入通过账号</small>
      </article>

      <article class="kpi-card rejected-card">
        <span class="kpi-title">审核不通过</span>
        <strong class="kpi-value text-red">{{ summary.rejected_rows }}</strong>
        <small class="kpi-desc">未通过或异常</small>
      </article>

      <article class="kpi-card level-card">
        <span class="kpi-title">评级分布</span>
        <div class="level-badges">
          <span v-for="(cnt, lvl) in summary.level_stats" :key="lvl" :class="['lvl-pill', 'lvl-' + lvl]">
            <b>{{ lvl }}级</b>: {{ cnt }}
          </span>
        </div>
        <small class="kpi-desc">分发时间：{{ summary.current_beijing_day }}</small>
      </article>
    </div>

    <!-- 筛选控制与导出操作 -->
    <section class="panel dist-filter-panel" v-if="rows.length">
      <div class="filter-row">
        <div class="filter-group">
          <label>所属机构：</label>
          <el-select v-model="filterOrg" placeholder="全部机构" style="width: 170px;">
            <el-option label="全部机构" value="ALL" />
            <el-option 
              v-for="org in matchedOrgOptions" 
              :key="org" 
              :label="org" 
              :value="org" 
            />
            <el-option label="仅看库外未匹配" value="UNMATCHED" />
          </el-select>
        </div>

        <div class="filter-group">
          <label>审核状态：</label>
          <el-select v-model="filterStatus" placeholder="全部状态" style="width: 140px;">
            <el-option label="全部状态" value="ALL" />
            <el-option label="审核通过" value="审核通过" />
            <el-option label="审核不通过" value="审核不通过" />
          </el-select>
        </div>

        <div class="filter-group">
          <label>账号等级：</label>
          <el-select v-model="filterLevel" placeholder="全部等级" style="width: 120px;">
            <el-option label="全部等级" value="ALL" />
            <el-option v-for="lvl in ['S','A','B','C','D']" :key="lvl" :label="lvl + ' 级'" :value="lvl" />
          </el-select>
        </div>

        <div class="filter-group search-group">
          <label>关键词：</label>
          <el-input 
            v-model="searchKeyword" 
            placeholder="搜索昵称 / 账号 ID / 主页 / 提报人" 
            clearable 
            :prefix-icon="Search"
            style="width: 250px;"
          />
        </div>

        <div class="filter-actions">
          <el-checkbox v-model="includeOrgCol" class="org-col-checkbox">导出包含【匹配机构】列</el-checkbox>
          <el-button 
            type="success" 
            :icon="Download" 
            :loading="exporting" 
            @click="exportDistribution"
          >
            导出分发 Excel (含标黄重点列)
          </el-button>
        </div>
      </div>
    </section>

    <!-- 数据对准明细列表（标黄字段重点高亮） -->
    <section class="panel dist-table-panel" v-if="rows.length" v-loading="loading">
      <div class="panel-heading">
        <div class="table-title">
          <h3>数据对准明细 <em>（已筛选 {{ filteredRows.length }} 条）</em></h3>
          <span class="yellow-col-hint">⭐ 标黄表头为客户评级核心关键数据</span>
        </div>
        <div class="table-tools-right">
          <span class="date-badge">北京时间：{{ summary.current_beijing_day }}</span>
        </div>
      </div>

      <el-table 
        :data="pagedRows" 
        stripe 
        border 
        style="width: 100%"
        class="distribution-table"
        header-cell-class-name="dist-table-header"
      >
        <el-table-column prop="row_no" label="序号" width="65" align="center" />
        
        <el-table-column label="匹配机构" width="130">
          <template #default="{ row }">
            <el-tag v-if="row.matched" type="primary" effect="light" size="small">
              {{ row.matched_org_name }}
            </el-tag>
            <el-tag v-else type="info" effect="plain" size="small">
              库外未匹配
            </el-tag>
          </template>
        </el-table-column>

        <el-table-column prop="platform" label="平台" width="85" align="center">
          <template #default="{ row }">
            <span :class="['platform-badge', row.platform === '抖音' ? 'douyin' : 'xiaohongshu']">
              {{ row.platform || '未知' }}
            </span>
          </template>
        </el-table-column>

        <!-- 标黄重点列：账号昵称 -->
        <el-table-column label="⭐ 账号昵称" min-width="140" class-name="highlight-yellow-col">
          <template #default="{ row }">
            <div class="highlight-cell-value">
              <span class="strong-text" :title="row.nickname">{{ row.nickname }}</span>
              <button 
                class="copy-mini-btn" 
                title="复制昵称" 
                @click="copyText(row.nickname)"
              >
                <el-icon><CopyDocument /></el-icon>
              </button>
            </div>
          </template>
        </el-table-column>

        <!-- 标黄重点列：小红书号/抖音号 -->
        <el-table-column label="⭐ 小红书号/抖音号" min-width="150" class-name="highlight-yellow-col">
          <template #default="{ row }">
            <div class="highlight-cell-value">
              <code>{{ row.account_id || '—' }}</code>
              <button 
                v-if="row.account_id" 
                class="copy-mini-btn" 
                title="复制账号ID" 
                @click="copyText(row.account_id)"
              >
                <el-icon><CopyDocument /></el-icon>
              </button>
            </div>
          </template>
        </el-table-column>

        <!-- 标黄重点列：主页链接 -->
        <el-table-column label="⭐ 主页链接" min-width="200" class-name="highlight-yellow-col">
          <template #default="{ row }">
            <a 
              v-if="/^https?:\/\//.test(row.homepage)" 
              :href="row.homepage" 
              target="_blank" 
              rel="noopener noreferrer"
              class="homepage-link"
              :title="row.homepage"
            >
              {{ row.homepage }}
            </a>
            <span v-else class="muted">{{ row.homepage || '—' }}</span>
          </template>
        </el-table-column>

        <!-- 标黄重点列：账号等级 -->
        <el-table-column label="⭐ 账号等级" width="105" align="center" class-name="highlight-yellow-col">
          <template #default="{ row }">
            <span v-if="row.level" :class="['level-tag', 'lvl-' + row.level]">
              {{ row.level }} 级
            </span>
            <span v-else class="muted">—</span>
          </template>
        </el-table-column>

        <!-- 标黄重点列：审核状态 -->
        <el-table-column label="⭐ 审核状态" width="115" align="center" class-name="highlight-yellow-col">
          <template #default="{ row }">
            <el-tag 
              :type="row.audit_status === '审核通过' ? 'success' : 'danger'" 
              effect="dark"
              size="small"
            >
              {{ row.audit_status }}
            </el-tag>
          </template>
        </el-table-column>

        <!-- 标黄重点列：重复状态 -->
        <el-table-column label="⭐ 重复状态" width="100" align="center" class-name="highlight-yellow-col">
          <template #default="{ row }">
            <el-tag 
              :type="row.dup_status === '正常' ? 'info' : 'warning'" 
              effect="plain"
              size="small"
            >
              {{ row.dup_status }}
            </el-tag>
          </template>
        </el-table-column>

        <!-- 标黄重点列：分发时间 -->
        <el-table-column label="⭐ 分发时间" width="125" align="center" class-name="highlight-yellow-col">
          <template #default="{ row }">
            <span class="dist-time-badge">{{ row.distribute_time || summary.current_beijing_day }}</span>
          </template>
        </el-table-column>

        <!-- 标黄重点列：机审不通过原因 -->
        <el-table-column label="⭐ 机审不通过原因" min-width="160" show-overflow-tooltip class-name="highlight-yellow-col">
          <template #default="{ row }">
            <span :class="{'text-danger': row.reject_reason !== '-'}">
              {{ row.reject_reason || '-' }}
            </span>
          </template>
        </el-table-column>

        <!-- 标黄重点列：备注 -->
        <el-table-column label="⭐ 备注" min-width="140" show-overflow-tooltip class-name="highlight-yellow-col">
          <template #default="{ row }">
            <span>{{ row.note || '—' }}</span>
          </template>
        </el-table-column>

        <el-table-column prop="followers" label="粉丝总数" width="95" align="right" />
        <el-table-column prop="works" label="作品总数" width="90" align="right" />
        <el-table-column prop="submit_time" label="提交时间" width="150" show-overflow-tooltip />
        <el-table-column prop="upload_status" label="上传状态" width="90" align="center" />
        
        <el-table-column label="提报人(库内)" width="110">
          <template #default="{ row }">
            <span>{{ row.matched_reporter || '—' }}</span>
          </template>
        </el-table-column>
      </el-table>

      <!-- 分页控制 -->
      <div class="dist-pagination">
        <span class="pagination-info">
          共 {{ filteredRows.length }} 条记录 · 当前第 {{ currentPage }} 页 / 共 {{ Math.ceil(filteredRows.length / pageSize) || 1 }} 页
        </span>
        <el-pagination
          v-model:current-page="currentPage"
          v-model:page-size="pageSize"
          :page-sizes="[20, 50, 100]"
          layout="sizes, prev, pager, next, jumper"
          :total="filteredRows.length"
        />
      </div>
    </section>

    <!-- 空白状态 -->
    <div v-else-if="!loading" class="panel empty-dist-panel">
      <el-empty description="请上传客户给定的评级 Excel 文件，或点击上方快速载入桌面样例开始数据对准">
        <div class="empty-btn-group">
          <el-button type="primary" @click="loadSample('pass')">载入【副本审核通过.xlsx】</el-button>
          <el-button type="default" @click="loadSample('fail')">载入【副本审核不通过.xlsx】</el-button>
        </div>
      </el-empty>
    </div>
  </div>
</template>

<style scoped>
.distribution-hub {
  display: flex;
  flex-direction: column;
  gap: 16px;
  width: 100%;
}

.dist-header-panel {
  padding: 20px 24px;
  background: linear-gradient(135deg, #ffffff 0%, #f9fafb 100%);
  border: 1px solid #e5e7eb;
  border-radius: 12px;
}

.dist-header-title {
  display: flex;
  justify-content: space-between;
  align-items: flex-start;
  margin-bottom: 16px;
}

.dist-header-title h2 {
  font-size: 1.25rem;
  font-weight: 700;
  color: #111827;
  margin: 0 0 6px 0;
}

.dist-header-title p {
  margin: 0;
  font-size: 0.9rem;
  color: #6b7280;
}

.text-gold {
  color: #b45309;
  background-color: #fef3c7;
  padding: 2px 6px;
  border-radius: 4px;
}

.highlight-legend-tag {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  background: #fef08a;
  color: #854d0e;
  font-weight: 600;
  font-size: 0.85rem;
  padding: 6px 12px;
  border-radius: 8px;
  border: 1px solid #fde047;
}

.dist-upload-container {
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.dist-dropzone {
  position: relative;
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 16px;
  padding: 20px;
  background: #ffffff;
  border: 2px dashed #cbd5e1;
  border-radius: 10px;
  cursor: pointer;
  transition: all 0.2s ease;
}

.dist-dropzone:hover, .dist-dropzone.dragging {
  border-color: #3b82f6;
  background: #eff6ff;
}

.dist-file-input {
  position: absolute;
  top: 0;
  left: 0;
  width: 100%;
  height: 100%;
  opacity: 0;
  cursor: pointer;
}

.upload-icon {
  color: #3b82f6;
}

.dropzone-text {
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.dropzone-text b {
  font-size: 0.95rem;
  color: #1f2937;
}

.dropzone-text small {
  color: #64748b;
  font-size: 0.8rem;
}

.quick-samples {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 8px 12px;
  background: #f8fafc;
  border-radius: 8px;
  border: 1px solid #e2e8f0;
}

.sample-label {
  font-size: 0.85rem;
  color: #475569;
  font-weight: 600;
}

/* KPI 卡片 */
.dist-kpi-grid {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(180px, 1fr));
  gap: 14px;
}

.kpi-card {
  display: flex;
  flex-direction: column;
  gap: 4px;
  padding: 16px 20px;
  background: #ffffff;
  border: 1px solid #e5e7eb;
  border-radius: 12px;
  box-shadow: 0 1px 3px rgba(0,0,0,0.03);
}

.kpi-title {
  font-size: 0.85rem;
  color: #6b7280;
  font-weight: 500;
}

.kpi-value {
  font-size: 1.6rem;
  font-weight: 700;
  color: #111827;
  line-height: 1.2;
}

.kpi-desc {
  font-size: 0.75rem;
  color: #9ca3af;
}

.text-blue { color: #2563eb; }
.text-green { color: #16a34a; }
.text-red { color: #dc2626; }

.level-badges {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
  margin: 4px 0;
}

.lvl-pill {
  font-size: 0.75rem;
  padding: 2px 6px;
  border-radius: 4px;
  background: #f1f5f9;
  font-weight: 600;
}

.lvl-pill.lvl-S { background: #fef3c7; color: #b45309; }
.lvl-pill.lvl-A { background: #fae8ff; color: #86198f; }
.lvl-pill.lvl-B { background: #e0e7ff; color: #3730a3; }
.lvl-pill.lvl-C { background: #ccfbf1; color: #115e59; }
.lvl-pill.lvl-D { background: #fee2e2; color: #991b1b; }

/* 筛选工具栏 */
.dist-filter-panel {
  padding: 16px 20px;
  background: #ffffff;
  border: 1px solid #e5e7eb;
  border-radius: 12px;
}

.filter-row {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 16px;
}

.filter-group {
  display: flex;
  align-items: center;
  gap: 6px;
  font-size: 0.85rem;
  color: #374151;
}

.filter-actions {
  display: flex;
  align-items: center;
  gap: 16px;
  margin-left: auto;
}

.org-col-checkbox {
  margin-right: 4px;
}

/* 明细表格样式 */
.dist-table-panel {
  background: #ffffff;
  border: 1px solid #e5e7eb;
  border-radius: 12px;
  padding: 16px 20px;
}

.table-title {
  display: flex;
  align-items: baseline;
  gap: 12px;
}

.table-title h3 {
  margin: 0;
  font-size: 1.1rem;
  font-weight: 700;
  color: #111827;
}

.table-title em {
  font-style: normal;
  font-size: 0.9rem;
  color: #6b7280;
  font-weight: normal;
}

.yellow-col-hint {
  font-size: 0.8rem;
  color: #854d0e;
  background: #fef9c3;
  padding: 2px 8px;
  border-radius: 4px;
  border: 1px solid #fef08a;
  font-weight: 500;
}

.date-badge {
  font-size: 0.8rem;
  color: #4b5563;
  background: #f3f4f6;
  padding: 4px 10px;
  border-radius: 6px;
}

/* 表格黄色重点列高亮呈现 */
:deep(.highlight-yellow-col) {
  background-color: #fffef2 !important;
}

:deep(.dist-table-header.highlight-yellow-col) {
  background-color: #fef08a !important;
  color: #854d0e !important;
  font-weight: 700 !important;
}

.highlight-cell-value {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 6px;
}

.strong-text {
  font-weight: 600;
  color: #1f2937;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.copy-mini-btn {
  background: transparent;
  border: none;
  cursor: pointer;
  color: #94a3b8;
  padding: 2px;
  border-radius: 4px;
  display: inline-flex;
  align-items: center;
  transition: all 0.15s;
}

.copy-mini-btn:hover {
  color: #2563eb;
  background: #eff6ff;
}

.homepage-link {
  color: #2563eb;
  text-decoration: none;
  font-size: 0.82rem;
  word-break: break-all;
  display: -webkit-box;
  -webkit-line-clamp: 2;
  -webkit-box-orient: vertical;
  overflow: hidden;
}

.homepage-link:hover {
  text-decoration: underline;
}

.level-tag {
  display: inline-block;
  padding: 2px 8px;
  border-radius: 6px;
  font-weight: 700;
  font-size: 0.82rem;
}

.level-tag.lvl-S { background: #fef3c7; color: #b45309; border: 1px solid #fde68a; }
.level-tag.lvl-A { background: #fae8ff; color: #86198f; border: 1px solid #f5d0fe; }
.level-tag.lvl-B { background: #e0e7ff; color: #3730a3; border: 1px solid #c7d2fe; }
.level-tag.lvl-C { background: #ccfbf1; color: #115e59; border: 1px solid #99f6e4; }
.level-tag.lvl-D { background: #fee2e2; color: #991b1b; border: 1px solid #fecaca; }

.platform-badge {
  display: inline-block;
  font-size: 0.75rem;
  padding: 2px 6px;
  border-radius: 4px;
  font-weight: 500;
}

.platform-badge.douyin {
  background: #111827;
  color: #ffffff;
}

.platform-badge.xiaohongshu {
  background: #ef4444;
  color: #ffffff;
}

.dist-time-badge {
  font-family: monospace;
  font-weight: 600;
  color: #0f766e;
  background: #f0fdfa;
  padding: 2px 6px;
  border-radius: 4px;
}

.dist-pagination {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-top: 16px;
  padding-top: 12px;
  border-top: 1px solid #f1f5f9;
}

.pagination-info {
  font-size: 0.85rem;
  color: #64748b;
}

.empty-dist-panel {
  padding: 40px;
  text-align: center;
  background: #ffffff;
  border-radius: 12px;
  border: 1px solid #e5e7eb;
}

.empty-btn-group {
  display: flex;
  gap: 12px;
  justify-content: center;
  margin-top: 16px;
}
</style>
