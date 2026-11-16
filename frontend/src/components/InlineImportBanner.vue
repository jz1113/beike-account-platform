<script setup lang="ts">
import { Download } from '@element-plus/icons-vue'
import { count } from '../utils/format'

defineProps<{
  item: any
  progressError?: string
  busy: boolean
  supplierHint?: boolean
}>()

const emit = defineEmits<{
  failures: [batchId: number]
  close: []
}>()
</script>

<template>
  <section
    :class="[
      'inline-import-result',
      {
        'has-failures': Number(item.duplicates) > 0 || Number(item.rejected) > 0,
        'is-failed': item.state === 'FAILED'
      }
    ]"
    role="status"
    aria-live="polite"
  >
    <div>
      <strong>{{
        item.state === 'COMPLETED'
          ? '导入完成'
          : item.state === 'FAILED'
            ? '导入失败'
            : '正在处理导入'
      }}</strong>
      <span>{{ item.filename }}</span>
      <p v-if="item.state === 'COMPLETED'">
        共 {{ count(item.total) }} 条 · 有效 {{ count(item.accepted) }} 条 ·
        <b :class="{ 'import-failure-count': Number(item.duplicates) > 0 }"
          >重复 {{ count(item.duplicates) }} 条</b
        >
        ·
        <b :class="{ 'import-failure-count': Number(item.rejected) > 0 }"
          >异常 {{ count(item.rejected) }} 条</b
        >
      </p>
      <p
        v-if="item.state === 'COMPLETED' && supplierHint && Number(item.keys_added) > 0"
        class="import-dedup-hint muted"
      >
        已通过账号已登记查重键，待审核期间占用；终审驳回将自动释放。
      </p>
      <p v-else>
        {{ item.error || '后台正在校验数据，完成后自动更新结果，你可以继续操作。' }}
      </p>
      <p v-if="progressError" class="import-progress-error">
        {{ progressError }}，正在尝试重新获取进度。
      </p>
    </div>
    <el-button
      v-if="
        item.state === 'FAILED' ||
        (item.state === 'COMPLETED' && (item.duplicates || item.rejected))
      "
      type="warning"
      :icon="Download"
      :disabled="busy"
      @click="emit('failures', item.id)"
      >下载失败明细</el-button
    >
    <el-button v-if="['COMPLETED', 'FAILED'].includes(item.state)" text @click="emit('close')"
      >收起</el-button
    >
  </section>
</template>
