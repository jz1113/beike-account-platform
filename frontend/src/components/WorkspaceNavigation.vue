<script setup lang="ts">
import {
  User,
  CircleCheck,
  DataAnalysis,
  Clock,
  FolderOpened,
  Document,
  Setting,
  Upload,
  Download,
  Plus,
  Link,
  Close
} from '@element-plus/icons-vue'

import type { NavigationGroup } from '../types/navigation'

defineProps<{
  line: 'submit' | 'quark'
  groups: NavigationGroup[]
  activeTab: string
  mobile?: boolean
}>()
const emit = defineEmits<{
  'switch-line': [line: 'submit' | 'quark']
  go: [page: string]
  close: []
}>()
const icons: Record<string, typeof User> = {
  accounts: User,
  reviews: CircleCheck,
  'review-logs': Document,
  dashboard: DataAnalysis,
  history: FolderOpened,
  imports: Clock,
  quark: Link,
  'quark-dashboard': DataAnalysis,
  'quark-batches': Clock,
  supplier: Upload,
  'single-submit': Plus,
  'history-upload': Upload,
  'rating-sync': DataAnalysis,
  exports: Download,
  settings: Setting,
  users: User,
  logs: Clock,
  'quark-batch': Upload,
  'quark-single': Plus,
  'quark-customer': Upload
}
</script>

<template>
  <div class="workspace-navigation">
    <div class="sidebar-brand-row">
      <button
        class="sidebar-brand"
        type="button"
        @click="emit('go', line === 'quark' ? 'quark' : 'accounts')"
      >
        <img src="/app_logo.png?v=20261007" alt="贝壳 Logo" />
        <span><strong>贝壳新媒体平台</strong></span>
      </button>
      <button
        v-if="mobile"
        type="button"
        class="shell-icon-button"
        aria-label="关闭导航"
        @click="emit('close')"
      >
        <Close aria-hidden="true" />
      </button>
    </div>
    <div class="sidebar-workspaces" role="group" aria-label="业务工作台切换">
      <button
        type="button"
        :class="{ active: line === 'submit' }"
        :aria-pressed="line === 'submit'"
        @click="emit('switch-line', 'submit')"
      >
        账号提报
      </button>
      <button
        type="button"
        :class="{ active: line === 'quark' }"
        :aria-pressed="line === 'quark'"
        @click="emit('switch-line', 'quark')"
      >
        夸克授权
      </button>
    </div>
    <nav v-for="group in groups" :key="group.label" class="sidebar-group" :aria-label="group.label">
      <div class="sidebar-section-label">{{ group.label }}</div>
      <div class="sidebar-links">
        <a
          v-for="item in group.items"
          :key="item.id"
          :href="'#' + item.id"
          :class="{ active: activeTab === item.id }"
          :aria-current="activeTab === item.id ? 'page' : undefined"
          @click.left.exact.prevent="emit('go', item.id)"
        >
          <component :is="icons[item.id] || Document" aria-hidden="true" />
          <span>{{ item.label }}</span>
          <span v-if="activeTab === item.id" class="sidebar-active-mark" aria-hidden="true"></span>
        </a>
      </div>
    </nav>
  </div>
</template>
