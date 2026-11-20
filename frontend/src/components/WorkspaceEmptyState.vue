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

<style scoped>
.workspace-empty-state {
  padding: 48px 24px;
  text-align: center;
  display: flex;
  flex-direction: column;
  align-items: center;
}
.empty-state-icon {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 52px;
  height: 52px;
  margin-bottom: 14px;
  border-radius: 16px;
  background: linear-gradient(155deg, #eff6ff, #e0e7ff);
  color: #4f46e5;
}
.empty-state-icon svg {
  width: 26px;
  height: 26px;
  display: block;
}
.workspace-empty-state h2 {
  margin: 0 0 8px;
  font-size: 16px;
  font-weight: 700;
  color: #1e293b;
}
.workspace-empty-state p {
  margin: 0 0 18px;
  max-width: 460px;
  font-size: 13px;
  line-height: 1.65;
  color: #64748b;
}
.empty-state-actions {
  display: inline-flex;
  align-items: center;
  gap: 10px;
}
</style>
