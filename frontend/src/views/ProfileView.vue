<script setup lang="ts">
import { ref, watch } from 'vue'
import { Lock, Setting, User as UserIcon } from '@element-plus/icons-vue'
import { api } from '../api'
import { useAction } from '../composables/useAction'
import { roleNames } from '../constants/labels'
import { ElMessage } from '../plugins/element'

const props = defineProps<{
  me: any
  /** 当前角色可进入的功能入口（由壳层按权限算好）。 */
  features: { id: string; label: string; icon: any }[]
}>()
const emit = defineEmits<{
  navigate: [page: string]
  password: []
  nicknameChanged: [nickname: string]
}>()

const nickname = ref(props.me.nickname || '')
watch(
  () => props.me.nickname,
  (value) => (nickname.value = value || '')
)
const { busy, run } = useAction()
const roleTitle = () =>
  props.me.role === 'SUPER_ADMIN'
    ? '高级管理员功能'
    : props.me.role === 'ORG_ADMIN'
      ? '机构管理员功能'
      : '常用功能'

const save = () =>
  run(async () => {
    const value = nickname.value.trim()
    if (!value || value.length > 50) throw new Error('昵称需为 1–50 个字符')
    await api('/profile', 'PUT', { nickname: value })
    emit('nicknameChanged', value)
    ElMessage.success('资料已更新')
  })
</script>

<template>
  <section class="profile-center profile-reference">
    <section class="profile-functions">
      <div class="profile-section-heading">
        <h2>
          <el-icon><Setting /></el-icon>
          {{ roleTitle() }}
        </h2>
      </div>
      <div class="profile-feature-grid">
        <button v-for="n in features" :key="n.id" @click="emit('navigate', n.id)">
          <el-icon><component :is="n.icon" /></el-icon>
          <span>{{ n.label }}</span>
        </button>
      </div>
    </section>
    <section class="profile-details-panel profile-edit-panel">
      <div class="profile-section-heading">
        <h2>
          <el-icon><UserIcon /></el-icon>
          用户资料管理
        </h2>
      </div>
      <el-form label-position="top" @submit.prevent="save">
        <el-form-item label="用户名">
          <el-input :model-value="me.username" readonly />
        </el-form-item>
        <el-form-item label="用户昵称">
          <el-input v-model="nickname" maxlength="50" placeholder="请输入用户昵称" />
        </el-form-item>
        <div class="profile-account-context">
          <span>所属机构：{{ me.org_name }}</span>
          <span>当前角色：{{ roleNames[me.role] }}</span>
        </div>
        <div class="profile-security-row">
          <div>
            <strong>登录密码</strong>
            <p>需要修改时，验证原密码后设置新密码</p>
          </div>
          <el-button :icon="Lock" @click="emit('password')">修改密码</el-button>
        </div>
        <el-button class="profile-save-action" type="primary" native-type="submit" :loading="busy">
          更新资料
        </el-button>
      </el-form>
    </section>
    <el-button class="profile-return-action" @click="emit('navigate', 'accounts')">
      返回首页
    </el-button>
  </section>
</template>
