<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { Bell, User as UserIcon } from '@element-plus/icons-vue'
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
const wecomEnabled = ref(false)
const wecomURL = ref('')
const wecomHour = ref('18')
const wecomMinute = ref('00')
const wecomSaving = ref(false)
const hours = Array.from({ length: 24 }, (_, index) => String(index).padStart(2, '0'))
const minutes = Array.from({ length: 60 }, (_, index) => String(index).padStart(2, '0'))
const superAdmin = computed(() => props.me.role === 'SUPER_ADMIN')
const applyDeadline = (raw: string) => {
  const match = /^(\d{2}):(\d{2})$/.exec(raw || '')
  wecomHour.value = match ? match[1] : '18'
  wecomMinute.value = match ? match[2] : '00'
}
watch(
  () => props.me.nickname,
  (value) => (nickname.value = value || '')
)
const featureTitle = computed(() =>
  ['SUPER_ADMIN', 'ORG_ADMIN'].includes(props.me.role) ? '管理员功能' : '功能入口'
)
const initial = computed(() => {
  const name = String(props.me.nickname || props.me.username || '贝').trim()
  return [...name][0] || '贝'
})
const { busy, run } = useAction()
const byteLength = (v: string) => new TextEncoder().encode(v).length

const loadWecom = async () => {
  if (!superAdmin.value) return
  try {
    const data = await api('/wecom/digest')
    wecomEnabled.value = !!data.enabled
    wecomURL.value = data.webhook_url || ''
    applyDeadline(data.deadline || '18:00')
  } catch (error) {
    ElMessage.error(error instanceof Error ? error.message : '日报配置读取失败')
  }
}
const saveWecom = async () => {
  wecomSaving.value = true
  try {
    const data = await api('/wecom/digest', 'PUT', {
      enabled: wecomEnabled.value,
      webhook_url: wecomURL.value.trim(),
      deadline: `${wecomHour.value}:${wecomMinute.value}`
    })
    wecomEnabled.value = !!data.enabled
    wecomURL.value = data.webhook_url || ''
    applyDeadline(data.deadline || `${wecomHour.value}:${wecomMinute.value}`)
    ElMessage.success('日报配置已保存')
  } catch (error) {
    ElMessage.error(error instanceof Error ? error.message : '日报配置保存失败')
  } finally {
    wecomSaving.value = false
  }
}
onMounted(loadWecom)

const save = () =>
  run(async () => {
    const nick = nickname.value.trim()
    const name = (props.me.real_name || '').trim()
    const pay = (props.me.alipay || '').trim()
    const current = currentPassword.value
    const next = password.value
    if (!nick || [...nick].length > 50) throw new Error('昵称需为 1–50 个字符')
    const changing = !!(current || next)
    if (changing) {
      if (!current) throw new Error('请输入原密码')
      if (byteLength(next) < 6) throw new Error('新密码至少需要 6 字节')
      if (byteLength(next) > 72) throw new Error('新密码不能超过 72 字节')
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
    <section class="profile-hero-card">
      <div class="profile-hero-identity">
        <span class="profile-avatar-badge" aria-hidden="true">{{ initial }}</span>
        <div>
          <h2>{{ me.nickname || me.username }}</h2>
          <p>@{{ me.username }}</p>
        </div>
      </div>
      <div class="profile-hero-meta">
        <span>所属机构：{{ me.org_name }}</span>
        <span>当前角色：{{ roleNames[me.role] }}</span>
        <span class="is-ok">账号状态：正常启用</span>
      </div>
    </section>

    <section v-if="features.length" class="profile-functions">
      <div class="profile-section-heading">
        <h2>{{ featureTitle }}</h2>
        <span>按权限进入对应功能</span>
      </div>
      <div class="profile-feature-grid">
        <button v-for="n in features" :key="n.id" type="button" @click="emit('navigate', n.id)">
          <span class="feature-top">
            <span class="feature-icon-box" :class="'tone-' + n.id">
              <el-icon><component :is="n.icon" /></el-icon>
            </span>
            <em class="feature-arrow" aria-hidden="true">↗</em>
          </span>
          <span class="feature-copy">
            <b>{{ n.label }}</b>
            <small>{{ n.hint }}</small>
          </span>
        </button>
      </div>
    </section>

    <div class="profile-split" :class="{ 'is-single': !superAdmin }">
      <section class="profile-main-card profile-edit-card profile-setting-card">
        <header class="profile-card-header">
          <span class="profile-card-icon tone-account">
            <el-icon><UserIcon /></el-icon>
          </span>
          <div>
            <h3>账号与安全设置</h3>
            <p>修改显示昵称，或在需要时更换登录密码。</p>
          </div>
        </header>
        <el-form class="profile-card-body" label-position="top" @submit.prevent="save">
          <div class="profile-field-grid">
            <el-form-item label="登录账号">
              <el-input class="profile-readonly" :model-value="me.username" readonly />
            </el-form-item>
            <el-form-item label="用户昵称">
              <el-input v-model="nickname" maxlength="50" placeholder="请输入用户昵称" />
            </el-form-item>
          </div>
          <div class="profile-password-panel">
            <h4>修改登录密码（不修改请留空）</h4>
            <div class="profile-field-grid">
              <el-form-item label="原密码">
                <el-input
                  v-model="currentPassword"
                  type="password"
                  show-password
                  autocomplete="current-password"
                  placeholder="不修改密码请留空"
                />
              </el-form-item>
              <el-form-item label="新密码">
                <el-input
                  v-model="password"
                  type="password"
                  show-password
                  autocomplete="new-password"
                  placeholder="不修改请留空"
                />
              </el-form-item>
            </div>
          </div>
          <div class="profile-card-footer">
            <el-button
              class="profile-save-action"
              type="primary"
              native-type="submit"
              :loading="busy"
              >保存资料</el-button
            >
          </div>
        </el-form>
      </section>
      <section v-if="superAdmin" class="profile-main-card profile-setting-card">
        <header class="profile-card-header">
          <span class="profile-card-icon tone-wecom">
            <el-icon><Bell /></el-icon>
          </span>
          <div>
            <h3>企业微信日报</h3>
            <p>按截止时间汇总当天审核结果，推送到群机器人。</p>
          </div>
        </header>
        <el-form class="profile-card-body" label-position="top" @submit.prevent="saveWecom">
          <div class="profile-wecom-row">
            <el-form-item label="每日发送">
              <el-switch v-model="wecomEnabled" active-text="启用" inactive-text="停用" />
            </el-form-item>
            <el-form-item label="每日截止时间">
              <div class="wecom-deadline">
                <el-select v-model="wecomHour" aria-label="小时">
                  <el-option v-for="hour in hours" :key="hour" :label="hour" :value="hour" />
                </el-select>
                <span class="wecom-deadline-colon" aria-hidden="true">:</span>
                <el-select v-model="wecomMinute" aria-label="分钟">
                  <el-option
                    v-for="minute in minutes"
                    :key="minute"
                    :label="minute"
                    :value="minute"
                  />
                </el-select>
              </div>
            </el-form-item>
          </div>
          <el-form-item label="群机器人 Webhook">
            <el-input
              v-model="wecomURL"
              placeholder="https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key="
            />
          </el-form-item>
          <p class="profile-wecom-note">到达截止时间后，系统会把当天审核摘要发到这个群。</p>
          <div class="profile-card-footer">
            <el-button type="primary" plain native-type="submit" :loading="wecomSaving"
              >保存日报配置</el-button
            >
          </div>
        </el-form>
      </section>
    </div>
  </section>
</template>
