<script setup lang="ts">
import { ref } from 'vue'
import { ElTable, ElTableColumn } from 'element-plus/es/components/table/index'
import 'element-plus/es/components/table/style/css'
import 'element-plus/es/components/table-column/style/css'
import { api } from '../api'
import WorkspaceLoading from '../components/WorkspaceLoading.vue'
import { useLoader } from '../composables/useLoader'
import { auditDetail } from '../utils/audit'
import { date } from '../utils/format'

const emit = defineEmits<{ loaded: [] }>()
const logs = ref<any[]>([])
const { loading, refresh } = useLoader(
  () => api('/audit'),
  (data) => {
    logs.value = data
    emit('loaded')
  }
)
void refresh()
defineExpose({ refresh })
</script>

<template>
  <section class="panel">
    <div class="panel-heading">
      <h3>操作记录</h3>
      <span>{{ loading ? '正在加载…' : '最近 100 条' }}</span>
    </div>
    <WorkspaceLoading v-if="loading && !logs.length" label="正在加载操作记录…" />
    <el-table v-else :data="logs">
      <el-table-column label="时间" width="200">
        <template #default="{ row }">{{ date(row.created_at) }}</template>
      </el-table-column>
      <el-table-column prop="nickname" label="操作人" width="150" />
      <el-table-column label="操作" width="160">
        <template #default="{ row }">
          {{ row.action === 'PUBLISH_IMPORT_TEMPLATE' ? '发布导入模板' : row.action }}
        </template>
      </el-table-column>
      <el-table-column label="详情">
        <template #default="{ row }">
          <span class="audit-detail">{{ auditDetail(row.detail) }}</span>
        </template>
      </el-table-column>
    </el-table>
  </section>
</template>
