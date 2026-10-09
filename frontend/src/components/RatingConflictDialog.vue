<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { CUSTOMER_APPROVED, isBlankNote } from '../constants/rating'
import type { ConflictRow } from '../types/rating'

const props = defineProps<{ modelValue: boolean; rows: ConflictRow[] }>()
const emit = defineEmits<{
  'update:modelValue': [value: boolean]
  // ids 为勾选「用评级表覆盖」的账号；cancel 表示放弃本次同步。
  confirm: [ids: number[]]
  cancel: []
}>()

const selected = ref<ConflictRow[]>([])
watch(
  () => props.modelValue,
  (open) => {
    if (open) selected.value = []
  }
)

const selectedCount = computed(() => selected.value.length)
const levelText = (v?: string) => (v ? `${v} 级` : '未评级')
const describe = (status?: string, level?: string, reason?: string, note?: string) =>
  [
    status || '—',
    levelText(level),
    status !== CUSTOMER_APPROVED && !isBlankNote(reason) ? `原因：${reason}` : '',
    note ? `备注：${note}` : ''
  ]
    .filter(Boolean)
    .join(' · ')

function submit() {
  emit(
    'confirm',
    selected.value.map((r) => r.matched_internal_id)
  )
  emit('update:modelValue', false)
}
function cancel() {
  emit('cancel')
  emit('update:modelValue', false)
}
</script>

<template>
  <el-dialog
    :model-value="modelValue"
    title="发现人工修正冲突"
    width="900px"
    :close-on-click-modal="false"
    :show-close="false"
    :close-on-press-escape="false"
    @update:model-value="emit('update:modelValue', $event)"
  >
    <el-alert
      type="warning"
      :closable="false"
      show-icon
      :title="`共 ${rows.length} 个账号曾被高级管理员人工修正，且与本次评级表不一致`"
      description="默认保留人工修正结果；仅勾选的账号会被评级表数值覆盖，并写入修改历史。"
    />
    <el-table
      :data="rows"
      max-height="420"
      class="conflict-table"
      row-key="matched_internal_id"
      @selection-change="selected = $event"
    >
      <el-table-column type="selection" width="48" />
      <el-table-column label="账号" min-width="150" show-overflow-tooltip>
        <template #default="{ row }">
          <b>{{ row.nickname }}</b>
          <div class="conflict-sub">{{ row.account_id }} · {{ row.matched_org_name }}</div>
        </template>
      </el-table-column>
      <el-table-column label="人工修正后（库内当前）" min-width="220">
        <template #default="{ row }">
          {{
            describe(
              row.current_rating?.audit_status,
              row.current_rating?.level,
              row.current_rating?.reject_reason,
              row.current_rating?.note
            )
          }}
        </template>
      </el-table-column>
      <el-table-column label="本次评级表" min-width="220">
        <template #default="{ row }">
          {{ describe(row.audit_status, row.level, row.reject_reason, row.note) }}
        </template>
      </el-table-column>
    </el-table>
    <template #footer>
      <el-button @click="cancel">取消本次同步</el-button>
      <el-button type="primary" @click="submit">
        {{
          selectedCount ? `覆盖 ${selectedCount} 个，其余保留人工修正` : '全部保留人工修正并继续'
        }}
      </el-button>
    </template>
  </el-dialog>
</template>

<style scoped>
.conflict-table {
  margin-top: 16px;
}
.conflict-sub {
  color: #7b8ca4;
  font-size: 12px;
}
</style>
