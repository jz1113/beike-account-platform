<script setup lang="ts">
import { Refresh } from '@element-plus/icons-vue'
defineProps<{
  title: string
  description?: string
  updated?: string
  loading?: boolean
  refreshable?: boolean
}>()
defineEmits<{ refresh: [] }>()
</script>

<template>
  <div class="page-bar">
    <div class="page-bar-copy">
      <h1>{{ title }}</h1>
      <p v-if="description">{{ description }}</p>
    </div>
    <div v-if="refreshable !== false || $slots.actions" class="page-bar-actions">
      <slot name="actions" />
      <span
        v-if="$slots.actions && refreshable !== false"
        class="page-bar-divider"
        aria-hidden="true"
      ></span>
      <button
        v-if="refreshable !== false"
        type="button"
        class="line-action page-refresh"
        :disabled="loading"
        aria-label="刷新"
        :title="updated ? '上次更新 ' + updated : '刷新数据'"
        @click="$emit('refresh')"
      >
        <Refresh aria-hidden="true" />
      </button>
      <small v-if="updated" class="page-updated">更新于 {{ updated }}</small>
    </div>
  </div>
</template>
