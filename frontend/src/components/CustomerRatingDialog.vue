<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { ElDialog } from 'element-plus/es/components/dialog/index'
import { ElEmpty } from 'element-plus/es/components/empty/index'
import { ElRadioGroup, ElRadioButton } from 'element-plus/es/components/radio/index'
import { ElSelect, ElOption } from 'element-plus/es/components/select/index'
import { ElTimeline, ElTimelineItem } from 'element-plus/es/components/timeline/index'
import 'element-plus/es/components/dialog/style/css'
import 'element-plus/es/components/empty/style/css'
import 'element-plus/es/components/radio-group/style/css'
import 'element-plus/es/components/radio-button/style/css'
import 'element-plus/es/components/select/style/css'
import 'element-plus/es/components/timeline/style/css'
import 'element-plus/es/components/timeline-item/style/css'
import { ElMessage } from '../plugins/element'
import { api } from '../api'
import { date } from '../utils/format'
import {
  CUSTOMER_APPROVED,
  CUSTOMER_PENDING,
  CUSTOMER_REJECTED,
  RATING_LEVELS,
  RATING_SOURCE_LABELS,
  isBlankNote
} from '../constants/rating'
import type { RatingAccount, RatingForm, RatingHistoryItem, RatingState } from '../types/rating'

const props = defineProps<{
  modelValue: boolean
  account: RatingAccount | null
  orgLabel?: string
}>()
const emit = defineEmits<{ 'update:modelValue': [value: boolean]; saved: [] }>()

const emptyForm = (): RatingForm => ({
  audit_status: CUSTOMER_APPROVED,
  level: '',
  reject_reason: '',
  note: '',
  reason: ''
})
const form = ref<RatingForm>(emptyForm())
const history = ref<RatingHistoryItem[]>([])
const saving = ref(false)
const loadingHistory = ref(false)
const error = ref('')
let expectedRating:
  (RatingState & { manual_at: string | null; distributed_at: string | null }) | null = null

const rejected = computed(() => form.value.audit_status === CUSTOMER_REJECTED)

function resetForm(account: RatingAccount) {
  expectedRating = {
    level: account.customer_level || '',
    audit_status: account.customer_audit_status || '',
    reject_reason: account.customer_reject_reason || '',
    note: account.customer_note || '',
    manual_at: account.customer_manual_at ?? null,
    distributed_at: account.distributed_at ?? null
  }
  form.value = {
    audit_status:
      account.customer_audit_status === CUSTOMER_REJECTED ||
      account.customer_audit_status === CUSTOMER_PENDING
        ? account.customer_audit_status
        : CUSTOMER_APPROVED,
    level: account.customer_level || '',
    reject_reason: isBlankNote(account.customer_reject_reason)
      ? ''
      : (account.customer_reject_reason as string).trim(),
    note: account.customer_note || '',
    reason: ''
  }
  error.value = ''
}

let historySeq = 0
async function loadHistory(id: number) {
  const seq = ++historySeq
  loadingHistory.value = true
  try {
    const res = (await api(`/accounts/${id}/customer-rating/history`)) || []
    if (seq !== historySeq) return
    history.value = res
    error.value = ''
  } catch (e) {
    if (seq !== historySeq) return
    history.value = []
    error.value = (e as Error).message
  } finally {
    if (seq === historySeq) loadingHistory.value = false
  }
}

watch(
  () => [props.modelValue, props.account?.id] as const,
  ([open]) => {
    if (!open || !props.account) {
      historySeq++
      return
    }
    resetForm(props.account)
    history.value = []
    void loadHistory(props.account.id)
  },
  { immediate: true }
)

function validate(): string {
  if (rejected.value && !form.value.reject_reason.trim()) return '审核不通过时必须填写原因'
  if (!form.value.reason.trim()) return '请填写修改原因，便于日后追溯'
  return ''
}

async function save() {
  if (!props.account || saving.value) return
  error.value = validate()
  if (error.value) return
  saving.value = true
  try {
    await api(`/accounts/${props.account.id}/customer-rating`, 'PUT', {
      audit_status: form.value.audit_status,
      level: form.value.level,
      reject_reason: rejected.value ? form.value.reject_reason.trim() : '',
      note: form.value.note.trim(),
      reason: form.value.reason.trim(),
      expected: expectedRating
    })
    ElMessage.success('客户评级已修正')
    emit('saved')
    emit('update:modelValue', false)
  } catch (e) {
    error.value = (e as Error).message
  } finally {
    saving.value = false
  }
}

const levelText = (value?: string) => (value ? `${value} 级` : '未评级')
const describe = (state?: RatingState) =>
  state
    ? [
        state.audit_status || '—',
        levelText(state.level),
        !isBlankNote(state.reject_reason) ? `原因：${state.reject_reason}` : '',
        state.note ? `备注：${state.note}` : ''
      ]
        .filter(Boolean)
        .join(' · ')
    : ''
</script>

<template>
  <el-dialog
    :model-value="modelValue"
    title="修正客户评级"
    width="560px"
    destroy-on-close
    @update:model-value="emit('update:modelValue', $event)"
  >
    <div v-if="account" class="rating-dialog">
      <p class="rating-account">
        <strong>{{ account.nickname }}</strong>
        <span>{{ account.account_id }}</span>
        <span v-if="account.org_name">{{ orgLabel || account.org_name }}</span>
      </p>
      <el-alert
        type="warning"
        :closable="false"
        show-icon
        title="修正后会立即生效。之后再次上传评级表时，系统会保留人工修正结果。"
      />
      <el-form label-width="88px" class="rating-form" @submit.prevent>
        <el-form-item label="审核结果">
          <el-radio-group v-model="form.audit_status">
            <el-radio-button :value="CUSTOMER_APPROVED">{{ CUSTOMER_APPROVED }}</el-radio-button>
            <el-radio-button :value="CUSTOMER_PENDING">{{ CUSTOMER_PENDING }}</el-radio-button>
            <el-radio-button :value="CUSTOMER_REJECTED">{{ CUSTOMER_REJECTED }}</el-radio-button>
          </el-radio-group>
        </el-form-item>
        <el-form-item label="账号等级">
          <el-select v-model="form.level" placeholder="不评级" clearable style="width: 160px">
            <el-option v-for="lvl in RATING_LEVELS" :key="lvl" :label="lvl + ' 级'" :value="lvl" />
          </el-select>
        </el-form-item>
        <el-form-item v-if="rejected" label="不通过原因" required>
          <el-input v-model="form.reject_reason" maxlength="500" show-word-limit />
        </el-form-item>
        <el-form-item label="备注">
          <el-input v-model="form.note" maxlength="500" show-word-limit />
        </el-form-item>
        <el-form-item label="修改原因" required>
          <el-input
            v-model="form.reason"
            type="textarea"
            :rows="2"
            maxlength="500"
            show-word-limit
            placeholder="例如：客户确认评级给错，已电话核实"
          />
        </el-form-item>
      </el-form>
      <el-alert v-if="error" :title="error" type="error" :closable="false" show-icon />

      <div class="rating-history" v-loading="loadingHistory">
        <h4>修改历史</h4>
        <el-empty
          v-if="!history.length && !loadingHistory"
          description="暂无修改记录"
          :image-size="48"
        />
        <el-timeline v-else>
          <el-timeline-item
            v-for="item in history"
            :key="item.id"
            :timestamp="`${date(item.created_at)} · ${item.actor_name}`"
            placement="top"
          >
            <b>{{ RATING_SOURCE_LABELS[item.source] || item.source }}</b>
            <div class="rating-diff">原：{{ describe(item.before) }}</div>
            <div class="rating-diff">新：{{ describe(item.after) }}</div>
            <div v-if="item.reason" class="rating-diff">原因：{{ item.reason }}</div>
          </el-timeline-item>
        </el-timeline>
      </div>
    </div>
    <template #footer>
      <el-button @click="emit('update:modelValue', false)">取消</el-button>
      <el-button class="btn-beike-green" :loading="saving" @click="save">保存修正</el-button>
    </template>
  </el-dialog>
</template>

<style scoped>
.rating-account {
  display: flex;
  flex-wrap: wrap;
  gap: 4px 12px;
  margin: 0 0 12px;
  color: #5b6b82;
  font-size: 13px;
}
.rating-account strong {
  color: #1f2d3d;
  font-size: 15px;
}
.rating-form {
  margin: 16px 0 8px;
}
.rating-history {
  margin-top: 12px;
  min-height: 48px;
}
.rating-history h4 {
  margin: 0 0 8px;
  font-size: 14px;
}
.rating-diff {
  margin-top: 2px;
  color: #5b6b82;
  font-size: 12px;
  line-height: 1.6;
}
</style>
