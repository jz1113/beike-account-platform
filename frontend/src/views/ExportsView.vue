<script setup lang="ts">
import { ref } from 'vue'
import { ElCheckbox } from 'element-plus/es/components/checkbox/index'
import { ElTable, ElTableColumn } from 'element-plus/es/components/table/index'
import { ElTag } from 'element-plus/es/components/tag/index'
import 'element-plus/es/components/checkbox/style/css'
import 'element-plus/es/components/table/style/css'
import 'element-plus/es/components/table-column/style/css'
import 'element-plus/es/components/tag/style/css'
import { ElMessage } from '../plugins/element'
import WorkspaceLoading from '../components/WorkspaceLoading.vue'
import { api, createIdempotencyKey, download, EXPORT_TIMEOUT_MS } from '../api'
import { useAction } from '../composables/useAction'
import { useLoader } from '../composables/useLoader'
import { exportBatchFilename, exportBatchLabel } from '../utils/format'
import { aliasOrgName } from '../utils/orgAlias'

type ExportBatch = {
  id: number
  created_at: string
  batch_day?: string
  batch_no?: number
  org_name?: string
  accepted?: number
  rejected?: number
  auto_confirm?: boolean
}

const props = defineProps<{ organizations: any[] }>()
const emit = defineEmits<{ loaded: [] }>()
const exports = ref<ExportBatch[]>([])
const autoConfirm = ref(true)
// 同一次点击重试时复用幂等键，避免网络重发造成重复导出。
const exportKey = ref('')
const { busy, run } = useAction()
const { loading, refresh } = useLoader(
  () => api('/exports'),
  (data) => {
    exports.value = data
    emit('loaded')
  }
)

const createExport = () =>
  run(async () => {
    if (!exportKey.value) exportKey.value = createIdempotencyKey()
    const d = await api(
      '/exports',
      'POST',
      { auto_confirm: autoConfirm.value, note: '' },
      exportKey.value,
      EXPORT_TIMEOUT_MS
    )
    exportKey.value = ''
    if (!d.accepted) {
      ElMessage.info(
        d.rejected
          ? `本次 ${d.rejected} 条账号查重未通过，无可导出数据`
          : '暂无终审通过且未导出的账号'
      )
      return
    }
    ElMessage.success(`已导出 ${d.accepted} 条，重复打回 ${d.rejected} 条`)
    await refresh(true)
  })
const confirmExport = (id: number) =>
  run(async () => {
    await api(`/exports/${id}/confirm`, 'POST')
    ElMessage.success('已确认登记')
    await refresh(true)
  })
function maskedBatch<T extends { org_name?: string }>(row: T) {
  return { ...row, org_name: aliasOrgName(row.org_name, props.organizations, true) }
}
const downloadFile = (row: {
  id: number
  created_at: string
  batch_no?: number
  org_name?: string
}) => run(() => download(`/exports/${row.id}/file`, exportBatchFilename(maskedBatch(row))))
const downloadFailures = () => run(() => download('/rejections.xlsx', '导入及交付失败明细.xlsx'))

void refresh()
defineExpose({ refresh })
</script>

<template>
  <section class="panel export-action">
    <div>
      <h3>生成客户交付文件</h3>
      <p>按客户四列表头输出，一次导出全部待导出账号。</p>
      <el-checkbox v-model="autoConfirm" :disabled="!!exportKey">
        导出后自动确认加入查重表
      </el-checkbox>
      <small>手动确认模式也会预留查重键，防止重复交付。重复账号自动打回来源组号。</small>
    </div>
    <el-button class="btn-beike-green" size="large" :loading="busy" @click="createExport">
      查重并生成 Excel
    </el-button>
  </section>
  <section class="panel">
    <div class="panel-heading">
      <h3>导出记录</h3>
      <div style="display: inline-flex; align-items: center; gap: 12px">
        <span v-if="loading" style="font-size: 12.5px; color: #64748b">正在更新…</span>
        <el-button link class="beike-green" @click="downloadFailures">下载无法导出明细</el-button>
      </div>
    </div>
    <WorkspaceLoading v-if="loading && !exports.length" label="正在加载导出记录…" />
    <el-table v-else :data="exports" empty-text="暂无导出批次">
      <el-table-column label="组号-日期-批次" min-width="360">
        <template #default="{ row }">
          {{ exportBatchLabel(maskedBatch(row as ExportBatch)) }}
        </template>
      </el-table-column>
      <el-table-column prop="accepted" label="导出条数" />
      <el-table-column prop="rejected" label="重复打回" />
      <el-table-column label="查重登记">
        <template #default="{ row }">
          <el-tag :type="row.auto_confirm ? 'success' : 'warning'">
            {{ row.auto_confirm ? '已确认' : '预留待确认' }}
          </el-tag>
        </template>
      </el-table-column>
      <el-table-column fixed="right" label="操作" width="220">
        <template #default="{ row }">
          <el-button
            link
            class="beike-green"
            :disabled="!row.accepted"
            @click="downloadFile(row as ExportBatch)"
          >
            下载文件
          </el-button>
          <el-button
            v-if="!row.auto_confirm"
            link
            class="beike-green"
            @click="confirmExport(row.id)"
          >
            确认登记
          </el-button>
        </template>
      </el-table-column>
    </el-table>
  </section>
</template>
