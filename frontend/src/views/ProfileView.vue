<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { House, Lock, User as UserIcon } from '@element-plus/icons-vue'
import { api } from '../api'
import { useAction } from '../composables/useAction'
import { roleNames } from '../constants/labels'
import { ElMessage } from '../plugins/element'

const props = defineProps<{
  me: any
  /** 当前角色可进入的功能入口（由壳层按权限算好）。 */
  features: { id: string; label: string; icon: any; hint?: string }[]
}>()
const emit = defineEmits<{
  navigate: [page: string]
  updated: [profile: { nickname: string; real_name: string; alipay: string }]
  relogin: []
}>()

const nickname = ref(props.me.nickname || '')
const currentPassword = ref('')
const password = ref('')
const confirmPassword = ref('')
watch(
  () => props.me.nickname,
  (value) => (nickname.value = value || '')
)
const featureTitle = computed(() =>
  ['SUPER_ADMIN', 'ORG_ADMIN'].includes(props.me.role) ? '管理员功能' : '功能入口'
)
const { busy, run } = useAction()
const byteLength = (v: string) => new TextEncoder().encode(v).length

const save = () =>
  run(async () => {
    const nick = nickname.value.trim()
    const name = (props.me.real_name || '').trim()
    const pay = (props.me.alipay || '').trim()
    const current = currentPassword.value
    const next = password.value
    const confirm = confirmPassword.value
    if (!nick || [...nick].length > 50) throw new Error('昵称需为 1–50 个字符')
    const changing = !!(current || next || confirm)
    if (changing) {
      if (!current) throw new Error('请输入原密码')
      if (byteLength(next) < 6) throw new Error('新密码至少需要 6 字节')
      if (byteLength(next) > 72) throw new Error('新密码不能超过 72 字节')
      if (next !== confirm) throw new Error('两次输入的新密码不一致')
    }
    await api('/profile', 'PUT', { nickname: nick, real_name: name, alipay: pay })
    emit('updated', { nickname: nick, real_name: name, alipay: pay })
    if (!changing) {
      ElMessage.success('资料已更新')
      return
    }
    await api('/password', 'PUT', { current, password: next })
    emit('relogin')
  })
</script>

<template>
  <section class="profile-page">
    <section v-if="features.length" class="profile-function-band">
      <h3>
        <el-icon><UserIcon /></el-icon>
        {{ featureTitle }}
      </h3>
      <div class="profile-function-row">
        <button v-for="n in features" :key="n.id" type="button" @click="emit('navigate', n.id)">
          <el-icon><component :is="n.icon" /></el-icon>
          {{ n.label }}
        </button>
      </div>
    </section>
    <section class="profile-main-card profile-edit-card">
      <h3>
        <el-icon><UserIcon /></el-icon>
        用户资料管理
      </h3>
      <p class="profile-account-context">
        <span>所属机构 {{ me.org_name }}</span>
        <span>当前角色 {{ roleNames[me.role] }}</span>
      </p>
      <el-form label-position="top" @submit.prevent="save">
        <el-form-item>
          <template #label>
            <span class="profile-field-label"
              ><el-icon><UserIcon /></el-icon>用户名</span
            >
          </template>
          <el-input class="profile-readonly" :model-value="me.username" readonly />
        </el-form-item>
        <el-form-item>
          <template #label>
            <span class="profile-field-label"
              ><el-icon><Lock /></el-icon>原密码（修改密码时必填）</span
            >
          </template>
          <el-input
            v-model="currentPassword"
            type="password"
            show-password
            autocomplete="current-password"
            placeholder="不修改密码请留空"
          />
        </el-form-item>
        <el-form-item>
          <template #label>
            <span class="profile-field-label"
              ><el-icon><Lock /></el-icon>密码（如果不修改密码，请保持为空）</span
            >
          </template>
          <el-input
            v-model="password"
            type="password"
            show-password
            autocomplete="new-password"
            placeholder="如果不修改密码，请保持为空"
          />
        </el-form-item>
        <el-form-item>
          <template #label>
            <span class="profile-field-label"
              ><el-icon><Lock /></el-icon>确认密码</span
            >
          </template>
          <el-input
            v-model="confirmPassword"
            type="password"
            show-password
            autocomplete="new-password"
            placeholder="再次输入新密码"
          />
        </el-form-item>
        <el-form-item>
          <template #label>
            <span class="profile-field-label"
              ><el-icon><UserIcon /></el-icon>用户昵称</span
            >
          </template>
          <el-input v-model="nickname" maxlength="50" placeholder="请输入用户昵称" />
        </el-form-item>
        <el-button class="profile-save-action" type="primary" native-type="submit" :loading="busy"
          >更新资料</el-button
        >
      </el-form>
    </section>
    <button type="button" class="profile-home-action" @click="emit('navigate', 'accounts')">
      <el-icon><House /></el-icon>
      返回首页
    </button>
  </section>
</template>
