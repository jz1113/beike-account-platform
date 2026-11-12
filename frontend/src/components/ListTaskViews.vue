<script setup lang="ts">
defineProps<{
  label: string
  heading: string
  selected: string
  options: readonly { key: string; label: string }[]
  counts: Record<string, number | null>
  loading: boolean
  failed: boolean
  description: string
}>()
defineEmits<{ select: [key: string]; retry: [] }>()
</script>

<template>
  <section class="list-task-views" :aria-label="label">
    <div class="workspace-filter-label">{{ heading }}</div>
    <div class="list-task-options" role="group" :aria-label="label">
      <button
        v-for="option in options"
        :key="option.key"
        type="button"
        class="list-task-option"
        :aria-pressed="selected === option.key"
        @click="$emit('select', option.key)"
      >
        {{ option.label }}
        <span
          :aria-label="
            loading
              ? '统计中'
              : counts[option.key] == null
                ? '数量暂不可用'
                : '共' + counts[option.key] + '条'
          "
          >{{
            loading
              ? '…'
              : counts[option.key] == null
                ? '—'
                : counts[option.key]?.toLocaleString('zh-CN')
          }}</span
        >
      </button>
    </div>
    <p v-if="!failed" class="sr-only">{{ description }}</p>
    <p v-if="failed" class="list-task-caption" role="status">
      {{ description }}
      <template>
        部分数量暂不可用，不影响查看列表。<button
          type="button"
          class="table-text-action"
          @click="$emit('retry')"
        >
          重试统计
        </button></template
      >
    </p>
  </section>
</template>
