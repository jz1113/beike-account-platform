<script setup lang="ts">
import { FolderOpened, Search } from '@element-plus/icons-vue'
defineProps<{ title: string; description: string; filtered?: boolean }>()
</script>

<template>
  <div class="workspace-empty-state">
    <span class="empty-state-icon" aria-hidden="true"
      ><component :is="filtered ? Search : FolderOpened"
    /></span>
    <h2>{{ title }}</h2>
    <p>{{ description }}</p>
    <div v-if="$slots.default" class="empty-state-actions"><slot /></div>
  </div>
</template>
