<script setup lang="ts">
withDefaults(defineProps<{ label?: string; rows?: number }>(), {
  label: '正在加载，请稍候…',
  rows: 4
})
</script>

<template>
  <section class="workspace-loading panel" role="status" aria-live="polite" aria-busy="true">
    <p>{{ label }}</p>
    <div class="workspace-skeleton" aria-hidden="true">
      <div v-for="row in rows" :key="row" class="workspace-skeleton-row">
        <span></span><span></span><span></span>
      </div>
    </div>
  </section>
</template>
