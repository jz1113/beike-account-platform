<script setup lang="ts">
import { ref, watch } from 'vue'
import { ElMessageBox } from '../plugins/element'
import { api } from '../api'

const props = defineProps<{
  modelValue: boolean
  global: boolean
  orgs: { id: number; name: string }[]
  orgId?: number
}>()
const emit = defineEmits<{
  'update:modelValue': [value: boolean]
  submitted: [result: { id: number }]
}>()

const empty = () => ({
  org_id: undefined as number | undefined,
  reported_on: '',
  nickname: '',
  account_id: '',
  homepage: '',
  followers: '',
  works: '',
  category: '',
  reporter: ''
})
const form = ref(empty())
const busy = ref(false)
const error = ref('')

watch(
  () => props.modelValue,
  (open) => {
    if (!open) return
    form.value = empty()
    if (!props.global) form.value.org_id = props.orgId
    error.value = ''
  }
)

function close() {
  if (!busy.value) emit('update:modelValue', false)
}

async function submit() {
  error.value = ''
  const row = form.value
  if (props.global) {
    const org = props.orgs.find((item) => item.id === row.org_id)
    if (!org) {
      error.value = '请选择来源机构'
      return
    }
    try {
      await ElMessageBox.confirm(`本次提报将归入「${org.name}」。`, '确认来源机构', {
        confirmButtonText: '确认并提报',
        cancelButtonText: '取消',
        closeOnClickModal: false
      })
    } catch (reason) {
      if (reason === 'cancel' || reason === 'close') return
      throw reason
    }
  }
  busy.value = true
  try {
    const result = await api('/imports/single', 'POST', {
      org_id: row.org_id || 0,
      reported_on: row.reported_on.trim(),
      nickname: row.nickname.trim(),
      account_id: row.account_id.trim(),
      homepage: row.homepage.trim(),
      followers: row.followers.trim(),
      works: row.works.trim(),
      category: row.category.trim(),
      reporter: row.reporter.trim()
    })
    emit('submitted', result)
    emit('update:modelValue', false)
  } catch (e) {
    error.value = (e as Error).message
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <el-dialog
    :model-value="modelValue"
    title="单条提报"
    width="min(560px,94vw)"
    align-center
    :close-on-click-modal="false"
    :close-on-press-escape="!busy"
    :show-close="!busy"
    destroy-on-close
    @close="close"
  >
    <el-alert v-if="error" :title="error" type="error" :closable="false" show-icon />
    <el-form label-position="top" class="single-submit-form" @submit.prevent="submit">
      <el-form-item v-if="global" label="来源机构" required>
        <el-select
          v-model="form.org_id"
          placeholder="选择供应商机构"
          filterable
          style="width: 100%"
        >
          <el-option v-for="org in orgs" :key="org.id" :label="org.name" :value="org.id" />
        </el-select>
      </el-form-item>
      <el-form-item label="提报日期" required>
        <el-input v-model="form.reported_on" placeholder="如 4.27，按原文保存" maxlength="40" />
      </el-form-item>
      <el-form-item label="账号昵称" required>
        <el-input v-model="form.nickname" maxlength="200" />
      </el-form-item>
      <el-form-item label="账号 ID" required>
        <el-input v-model="form.account_id" maxlength="128" />
      </el-form-item>
      <el-form-item label="主页链接" required>
        <el-input
          v-model="form.homepage"
          placeholder="抖音或小红书的完整 HTTPS 主页"
          maxlength="2048"
        />
      </el-form-item>
      <el-form-item label="粉丝量">
        <el-input v-model="form.followers" placeholder="可留空，如 1.2万" maxlength="32" />
      </el-form-item>
      <el-form-item label="作品数">
        <el-input v-model="form.works" placeholder="可留空" maxlength="16" />
      </el-form-item>
      <el-form-item label="类目" required>
        <el-input v-model="form.category" maxlength="50" />
      </el-form-item>
      <el-form-item label="提报人" required>
        <el-input v-model="form.reporter" maxlength="50" />
      </el-form-item>
    </el-form>
    <p class="single-submit-note">重复账号以首次有效提报为准，提交后进入现有查重。</p>
    <template #footer>
      <el-button :disabled="busy" @click="close">取消</el-button>
      <el-button type="primary" :loading="busy" @click="submit">提交提报</el-button>
    </template>
  </el-dialog>
</template>

<style scoped>
.single-submit-form {
  margin-top: 12px;
}
.single-submit-note {
  margin: 0;
  font-size: 12px;
  line-height: 1.5;
  color: #8b5e5e;
}
</style>
