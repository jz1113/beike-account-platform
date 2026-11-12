<script setup lang="ts">
import { count } from '../utils/format'

defineProps<{
  scope: { org: string; group: string; users: string; dates: string }
  preview: { total: number; count: number; limit: number } | null
  loading: boolean
  error: string
}>()
defineEmits<{ refresh: [] }>()
</script>

<template>
  <div class="review-scope-summary" aria-live="polite" :aria-busy="loading">
    <p>处理范围为全部筛选结果中的待审账号，包含当前页之外的数据。</p>
    <dl>
      <div>
        <dt>所属机构 / 组号</dt>
        <dd>{{ scope.org }}</dd>
      </div>
      <div>
        <dt>群组</dt>
        <dd>{{ scope.group }}</dd>
      </div>
      <div>
        <dt>提报用户</dt>
        <dd>{{ scope.users }}</dd>
      </div>
      <div>
        <dt>入库日期（北京时间）</dt>
        <dd>{{ scope.dates }}</dd>
      </div>
      <div v-if="preview">
        <dt>范围内待审</dt>
        <dd>{{ count(preview.total) }} 条</dd>
      </div>
      <div v-if="preview">
        <dt>本次处理</dt>
        <dd>
          <strong>{{ count(preview.count) }} 条</strong>
        </dd>
      </div>
    </dl>
    <p v-if="loading">正在核对待审数量与账号范围…</p>
    <p v-else-if="error" class="upload-receipt-error" role="alert">{{ error }}</p>
    <template v-else-if="preview">
      <p v-if="preview.total > preview.count">
        每次最多 {{ count(preview.limit) }} 条，本次按账号入库顺序处理前
        {{ count(preview.count) }} 条，剩余
        {{ count(preview.total - preview.count) }} 条需再次预览处理。
      </p>
      <p v-else-if="!preview.count">当前范围没有待审账号，无需提交。</p>
      <p v-if="preview.count">
        本次只处理预览时确定的账号；若其中账号已被处理，将停止提交并要求重新预览。
      </p>
    </template>
    <button type="button" class="line-action" :disabled="loading" @click="$emit('refresh')">
      重新预览范围
    </button>
  </div>
</template>
