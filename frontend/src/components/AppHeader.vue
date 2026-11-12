<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { ArrowDown, ArrowRight, Menu, SwitchButton, User } from '@element-plus/icons-vue'
import { roleNames } from '../constants/labels'
import { useTheme } from '../composables/useTheme'
import WorkspaceNavigation from './WorkspaceNavigation.vue'

import type { NavigationGroup } from '../types/navigation'
const props = defineProps<{
  line: 'submit' | 'quark'
  groups: NavigationGroup[]
  activeLabel: string
  activeTab: string
  me: { nickname?: string; username?: string; role?: string }
}>()
const emit = defineEmits<{
  'switch-line': [line: 'submit' | 'quark']
  go: [page: string]
  'sign-out': []
}>()
const { themeMode, cycleTheme } = useTheme()
const themeLabel = computed(() =>
  themeMode.value === 'dark' ? '暗黑' : themeMode.value === 'eye' ? '护眼' : '正常'
)
const mobileOpen = ref(false)
const header = ref<HTMLElement>()
const primaryIds = computed(() =>
  props.line === 'quark'
    ? ['quark', 'quark-single', 'quark-batch', 'quark-customer']
    : ['accounts', 'reviews', 'single-submit', 'supplier']
)
const primary = computed(() =>
  primaryIds.value.flatMap((id) =>
    props.groups.flatMap((group) => group.items.filter((item) => item.id === id))
  )
)
const menuTrigger = ref<HTMLButtonElement>()
const displayName = computed(() => props.me.nickname || props.me.username || '')
const roleLabel = computed(() => roleNames[props.me.role || ''] || '')
const lineLabel = computed(() => (props.line === 'quark' ? '夸克授权' : '账号提报'))
function focusContent() {
  document.getElementById('workspace-content')?.focus({ preventScroll: true })
}
function closeMenu() {
  header.value?.querySelectorAll<HTMLDetailsElement>('details[open]').forEach((menu) => {
    menu.open = false
  })
}
function go(page: string) {
  const fromDrawer = mobileOpen.value
  mobileOpen.value = false
  closeMenu()
  emit('go', page)
  if (!fromDrawer) focusContent()
}
function switchLine(line: 'submit' | 'quark') {
  const fromDrawer = mobileOpen.value
  mobileOpen.value = false
  closeMenu()
  emit('switch-line', line)
  if (!fromDrawer) focusContent()
}
function signOut() {
  closeMenu()
  emit('sign-out')
}
function dismissMenu(event: Event) {
  header.value?.querySelectorAll<HTMLDetailsElement>('details[open]').forEach((menu) => {
    if (!menu.contains(event.target as Node)) menu.open = false
  })
}
function onKey(event: KeyboardEvent) {
  const menu = header.value?.querySelector<HTMLDetailsElement>('details[open]')
  if (event.key === 'Escape' && menu) {
    closeMenu()
    menu.querySelector('summary')?.focus()
  }
}
onMounted(() => {
  document.addEventListener('pointerdown', dismissMenu)
  document.addEventListener('focusin', dismissMenu)
  document.addEventListener('keydown', onKey)
})
onUnmounted(() => {
  document.removeEventListener('pointerdown', dismissMenu)
  document.removeEventListener('focusin', dismissMenu)
  document.removeEventListener('keydown', onKey)
})
watch(
  () => props.activeTab,
  () => {
    mobileOpen.value = false
    closeMenu()
  }
)
</script>

<template>
  <a class="workspace-skip-link" href="#workspace-content" @click.prevent="focusContent"
    >跳到主要内容</a
  >
  <header ref="header" class="shell-topbar">
    <div class="workspace-brand-group">
      <a
        class="workspace-header-brand"
        :href="line === 'quark' ? '#quark' : '#accounts'"
        @click.left.exact.prevent="go(line === 'quark' ? 'quark' : 'accounts')"
        >贝壳新媒体平台</a
      >
      <button
        type="button"
        class="workspace-theme-toggle"
        :aria-label="'切换显示模式，当前为' + themeLabel"
        :title="'切换显示模式（正常 / 暗黑 / 护眼），当前：' + themeLabel"
        @click="cycleTheme"
      >
        <span aria-hidden="true">🌗</span>
        <span>{{ themeLabel }}</span>
      </button>
      <div class="workspace-desktop-user">
        <span class="workspace-user-pill">
          <span>已登录：</span><strong>{{ displayName }}</strong>
          <span v-if="me.username && me.username !== displayName" class="workspace-user-account"
            >（{{ me.username }}）</span
          >
          <small v-if="roleLabel">[{{ roleLabel }}]</small>
        </span>
      </div>
    </div>
    <nav class="workspace-top-nav" aria-label="工作台主导航">
      <details class="workspace-top-menu workspace-switcher">
        <summary :aria-label="'切换业务，当前为' + lineLabel">
          <span class="switcher-prefix">切换业务：</span>
          <strong class="switcher-current">{{ lineLabel }}</strong>
          <ArrowDown aria-hidden="true" />
        </summary>
        <div class="workspace-top-menu-panel">
          <button type="button" :aria-pressed="line === 'submit'" @click="switchLine('submit')">
            <span>账号提报</span>
            <span v-if="line === 'submit'" class="switcher-check" aria-hidden="true">当前</span>
          </button>
          <button type="button" :aria-pressed="line === 'quark'" @click="switchLine('quark')">
            <span>夸克授权</span>
            <span v-if="line === 'quark'" class="switcher-check" aria-hidden="true">当前</span>
          </button>
        </div>
      </details>
      <a
        v-for="item in primary"
        :key="item.id"
        :href="'#' + item.id"
        :aria-current="activeTab === item.id ? 'page' : undefined"
        @click.left.exact.prevent="go(item.id)"
        >{{ item.label }}</a
      >
      <a
        class="workspace-profile-link"
        href="#profile"
        :aria-current="activeTab === 'profile' ? 'page' : undefined"
        @click.left.exact.prevent="go('profile')"
        >我的资料</a
      >
      <button class="workspace-signout" type="button" @click="signOut">退出登录</button>
    </nav>
    <div class="shell-location">
      <button
        ref="menuTrigger"
        type="button"
        class="shell-icon-button mobile-navigation-trigger"
        aria-label="打开工作台导航"
        :aria-expanded="mobileOpen"
        @click="mobileOpen = true"
      >
        <Menu aria-hidden="true" />
      </button>
      <span class="shell-workspace-name">{{ lineLabel }}</span
      ><ArrowRight class="shell-breadcrumb-separator" aria-hidden="true" /><span
        class="shell-current-page"
        >{{ activeLabel }}</span
      >
    </div>
    <details class="shell-user-menu">
      <summary aria-label="用户菜单">
        <span class="shell-user-avatar" aria-hidden="true">{{ displayName.slice(0, 1) }}</span>
        <span class="shell-user-info"
          ><strong>{{ displayName }}</strong
          ><small>{{ roleLabel }}</small></span
        >
        <ArrowDown aria-hidden="true" />
      </summary>
      <div class="shell-user-popover">
        <p>
          {{ displayName }}<small>{{ roleLabel }}</small>
        </p>
        <button
          type="button"
          :aria-current="activeTab === 'profile' ? 'page' : undefined"
          @click="go('profile')"
        >
          <User aria-hidden="true" />我的资料
        </button>
        <button type="button" class="shell-signout" @click="signOut">
          <SwitchButton aria-hidden="true" />退出登录
        </button>
      </div>
    </details>
  </header>
  <el-drawer
    v-model="mobileOpen"
    direction="ltr"
    size="264px"
    title="工作台导航"
    :with-header="false"
    class="mobile-navigation-drawer"
    @closed="menuTrigger?.focus()"
  >
    <WorkspaceNavigation
      :line="line"
      :groups="groups"
      :active-tab="activeTab"
      mobile
      @close="mobileOpen = false"
      @switch-line="switchLine"
      @go="go"
    />
  </el-drawer>
</template>
