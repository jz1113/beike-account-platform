<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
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
  updated: [profile: { nickname: string; real_name: string; alipay: string }]
  relogin: []
}>()

const nickname = ref(props.me.nickname || '')
const currentPassword = ref('')
const password = ref('')
const wecomEnabled = ref(false)
const wecomURL = ref('')
const wecomDeadline = ref('18:00')
const wecomSaving = ref(false)
const wecomSending = ref(false)
const superAdmin = computed(() => props.me.role === 'SUPER_ADMIN')
watch(
  () => props.me.nickname,
  (value) => (nickname.value = value || '')
)
const featureTitle = computed(() =>
  ['SUPER_ADMIN', 'ORG_ADMIN'].includes(props.me.role) ? '管理员功能' : '功能入口'
)
const { busy, run } = useAction()
const byteLength = (v: string) => new TextEncoder().encode(v).length

const loadWecom = async () => {
  if (!superAdmin.value) return
  try {
    const data = await api('/wecom/digest')
    wecomEnabled.value = !!data.enabled
    wecomURL.value = data.webhook_url || ''
    wecomDeadline.value = data.deadline || '18:00'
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
      deadline: wecomDeadline.value
    })
    wecomEnabled.value = !!data.enabled
    wecomURL.value = data.webhook_url || ''
    wecomDeadline.value = data.deadline || wecomDeadline.value
    ElMessage.success('日报配置已保存')
  } catch (error) {
    ElMessage.error(error instanceof Error ? error.message : '日报配置保存失败')
  } finally {
    wecomSaving.value = false
  }
}
const sendWecom = async () => {
  wecomSending.value = true
  try {
    const data = await api('/wecom/digest/send', 'POST', {})
    ElMessage.success(`已推送 ${data.day} 截至 ${data.deadline} 的日报`)
  } catch (error) {
    ElMessage.error(error instanceof Error ? error.message : '日报发送失败')
  } finally {
    wecomSending.value = false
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
              ><el-icon><Lock /></el-icon>新密码（不修改请留空）</span
            >
          </template>
          <el-input
            v-model="password"
            type="password"
            show-password
            autocomplete="new-password"
            placeholder="不修改请留空"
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
        <div v-if="superAdmin" class="wecom-digest">
          <h4>企业微信日报</h4>
          <p class="wecom-digest-note">
            每天到达截止时间后，自动推送当天 0:00
            至该时间的总计和各机构数据。新提报是该时段入库的账号，终审通过是该时段最后一次审核为通过的账号，最终提报是该时段导出交付的账号。
          </p>
          <el-form-item>
            <template #label>
              <span class="profile-field-label">每日发送</span>
            </template>
            <el-switch v-model="wecomEnabled" active-text="启用" inactive-text="停用" />
          </el-form-item>
          <el-form-item>
            <template #label>
              <span class="profile-field-label">每日截止时间</span>
            </template>
            <el-time-picker
              v-model="wecomDeadline"
              format="HH:mm"
              value-format="HH:mm"
              placeholder="选择截止时间"
              :clearable="false"
            />
          </el-form-item>
          <el-form-item>
            <template #label>
              <span class="profile-field-label">群机器人 Webhook</span>
            </template>
            <el-input
              v-model="wecomURL"
              placeholder="https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key="
            />
          </el-form-item>
          <div class="wecom-digest-actions">
            <el-button native-type="button" :loading="wecomSaving" @click="saveWecom"
              >保存配置</el-button
            >
            <el-button native-type="button" :loading="wecomSending" @click="sendWecom"
              >立即推送</el-button
            >
          </div>
        </div>
        <el-button class="profile-save-action" type="primary" native-type="submit" :loading="busy"
          >更新资料</el-button
        >
      </el-form>
    </section>
  </section>
</template>
