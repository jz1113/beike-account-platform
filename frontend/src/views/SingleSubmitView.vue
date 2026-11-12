<script setup lang="ts">
import { computed, ref } from 'vue'
import { ElMessageBox } from '../plugins/element'
import { api } from '../api'
import { homepageIssue } from '../utils/submission'

const props = defineProps<{
  global: boolean
  orgs: { id: number; name: string }[]
}>()
const emit = defineEmits<{
  navigate: [page: string]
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
  const url = form.value.homepage.trim().toLowerCase()
  if (!url) return ''
  const issue = homepageIssue(url)
  if (issue) return issue
  if (url.includes('douyin.com') || url.includes('iesdouyin.com')) return '已识别：抖音'
  if (url.includes('xiaohongshu.com') || url.includes('xhslink.com')) return '已识别：小红书'
  if (url.includes('space.bilibili.com')) return '已识别：B站'
  return '未识别平台，请确认是抖音、小红书或B站主页'
})

async function submit() {
  if (busy.value) return
  error.value = ''
  const row = form.value
  const missing = [
    ['主页链接', row.homepage],
    ['账号昵称', row.nickname],
    ['账号 ID', row.account_id],
    ['粉丝量', row.followers],
    ['作品数', row.works]
  ].filter(([, value]) => !value.trim())
  if (missing.length) {
    error.value = '请补全：' + missing.map(([label]) => label).join('、')
    return
  }
  const issue = homepageIssue(row.homepage)
  if (issue) {
    error.value = issue
    return
  }
  if (!/^\d+$/.test(row.works.trim())) {
    error.value = '作品数请填写非负整数，如 120'
    return
  }
  if (!/^\d+(?:\.\d+)?[万wW]$|^\d+$/.test(row.followers.trim())) {
    error.value = '粉丝量请填写整数人数或带万/W的数字，如 12000、1.2万'
    return
  }
  busy.value = true
  try {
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
    form.value = { ...empty(), org_id: row.org_id }
  } catch (e) {
    error.value = (e as Error).message
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <section class="panel single-panel" aria-label="账号提报表单">
    <div class="panel-heading"><h3>单条提报</h3></div>
    <el-alert v-if="error" :title="error" type="error" :closable="false" show-icon />
    <el-form
      :disabled="busy"
      label-position="top"
      class="single-submit-form"
      @submit.prevent="submit"
    >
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
    <div class="single-actions">
      <el-button :disabled="busy" @click="emit('navigate', 'accounts')">返回账号列表</el-button>
      <el-button type="primary" :loading="busy" @click="submit">提交提报</el-button>
    </div>
  </section>
</template>

<style scoped>
.single-panel {
  max-width: 720px;
  margin: 0 auto;
}
.single-actions {
  display: flex;
  justify-content: flex-end;
  margin-top: 20px;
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
@media (max-width: 700px) {
  .single-grid {
    grid-template-columns: 1fr;
  }
  .single-grid > :deep(.el-form-item:nth-child(n)) {
    grid-column: 1 / -1;
  }
}
</style>
