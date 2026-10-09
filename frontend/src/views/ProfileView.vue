<script setup lang="ts">
import { ref, watch } from 'vue'
import { Lock, User as UserIcon } from '@element-plus/icons-vue'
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
  password: []
  nicknameChanged: [nickname: string]
}>()

const nickname = ref(props.me.nickname || '')
watch(
  () => props.me.nickname,
  (value) => (nickname.value = value || '')
)
const { busy, run } = useAction()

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
  <section class="profile-split">
    <aside class="profile-side">
      <div class="profile-avatar">{{ (me.nickname || me.username).slice(0, 1) }}</div>
      <h2>{{ me.nickname || me.username }}</h2>
      <p class="profile-username">{{ me.username }}</p>
      <dl>
        <dt>所属机构</dt>
        <dd>{{ me.org_name }}</dd>
        <dt>当前角色</dt>
        <dd>{{ roleNames[me.role] }}</dd>
      </dl>
      <el-button :icon="Lock" @click="emit('password')">修改密码</el-button>
    </aside>
    <div class="profile-main">
      <section v-if="features.length" class="profile-main-card">
        <h3>功能入口</h3>
        <div class="profile-feature-cards">
          <button v-for="n in features" :key="n.id" @click="emit('navigate', n.id)">
            <el-icon><component :is="n.icon" /></el-icon>
            <strong>{{ n.label }}</strong>
            <small v-if="n.hint">{{ n.hint }}</small>
          </button>
        </div>
      </section>
      <section class="profile-main-card">
        <h3>
          <el-icon><UserIcon /></el-icon>
          用户资料
        </h3>
        <el-form label-position="top" @submit.prevent="save">
          <el-form-item label="用户名">
            <el-input :model-value="me.username" readonly />
          </el-form-item>
          <el-form-item label="用户昵称">
            <el-input v-model="nickname" maxlength="50" placeholder="请输入用户昵称" />
          </el-form-item>
          <el-button type="primary" native-type="submit" :loading="busy">更新资料</el-button>
        </el-form>
      </section>
    </div>
  </section>
</template>
