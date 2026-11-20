<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { ElDialog } from 'element-plus/es/components/dialog/index'
import { ElSelect, ElOption } from 'element-plus/es/components/select/index'
import 'element-plus/es/components/dialog/style/css'
import 'element-plus/es/components/select/style/css'
import { ElMessageBox } from '../plugins/element'
import { api } from '../api'
import { homepageIssue } from '../utils/submission'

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

const platformHint = computed(() => {
  const raw = form.value.homepage.trim()
  if (!raw) return ''
  const issue = homepageIssue(raw)
  if (issue) return issue
  const url = raw.toLowerCase()
  if (url.includes('douyin.com')) return '已识别：抖音'
  if (url.includes('xiaohongshu.com')) return '已识别：小红书'
  if (url.includes('space.bilibili.com')) return '已识别：B站'
  return ''
})

watch(
  () => props.modelValue,
  (open) => {
    if (!open) return
    form.value = empty()
    if (!props.global) form.value.org_id = props.orgId
    error.value = ''
  },
  { immediate: true }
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
      org_id: props.global ? row.org_id || 0 : 0,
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
    width="min(720px, 94vw)"
    align-center
    :close-on-click-modal="false"
    :close-on-press-escape="!busy"
    :show-close="!busy"
    destroy-on-close
    @close="close"
  >
    <el-alert v-if="error" :title="error" type="error" :closable="false" show-icon />
    <el-form label-position="top" class="single-submit-form" @submit.prevent="submit">
      <div class="single-grid">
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
        <el-form-item label="提报人">
          <el-input v-model="form.reporter" placeholder="不填则使用机构名称" maxlength="50" />
        </el-form-item>
        <el-form-item class="span-all" label="主页链接" required>
          <el-input
            v-model="form.homepage"
            placeholder="抖音、小红书或B站的完整 HTTPS 主页"
            maxlength="2048"
          />
          <small v-if="platformHint" class="platform-hint">{{ platformHint }}</small>
        </el-form-item>
        <el-form-item label="账号昵称" required>
          <el-input v-model="form.nickname" maxlength="200" />
        </el-form-item>
        <el-form-item label="账号 ID" required>
          <el-input v-model="form.account_id" maxlength="128" />
        </el-form-item>
        <el-form-item label="粉丝量" required>
          <el-input v-model="form.followers" placeholder="如 1.2万" maxlength="32" />
        </el-form-item>
        <el-form-item label="作品数" required>
          <el-input v-model="form.works" placeholder="非负整数" maxlength="16" />
        </el-form-item>
        <el-form-item label="类目">
          <el-input v-model="form.category" placeholder="不填则记为无" maxlength="50" />
        </el-form-item>
      </div>
    </el-form>
    <p class="single-submit-note">重复账号以首次有效提报为准，提交后进入现有查重。</p>
    <template #footer>
      <el-button :disabled="busy" @click="close">取消</el-button>
      <el-button class="btn-supplier-white" :loading="busy" @click="submit">提交提报</el-button>
    </template>
  </el-dialog>
</template>

<style scoped>
.single-submit-form {
  margin-top: 12px;
}
.single-grid {
  display: grid;
  grid-template-columns: repeat(6, minmax(0, 1fr));
  gap: 0 12px;
}
.single-grid > :deep(.el-form-item) {
  grid-column: span 3;
}
.single-grid > :deep(.el-form-item.span-all) {
  grid-column: span 6;
}
.single-grid > :deep(.el-form-item:nth-last-child(-n + 3)) {
  grid-column: span 2;
}
.platform-hint {
  display: block;
  margin-top: 4px;
  color: #5b6b82;
  font-size: 12px;
}
.single-submit-note {
  margin: 0;
  padding: 8px 10px;
  border-radius: 8px;
  background: #f4f7fb;
  font-size: 12px;
  line-height: 1.5;
  color: #5b6b82;
}
@media (max-width: 700px) {
  .single-grid {
    grid-template-columns: 1fr;
  }
}
</style>
