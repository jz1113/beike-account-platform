<script setup lang="ts">
import { ref } from 'vue'
import { ElDialog } from 'element-plus/es/components/dialog/index'
import 'element-plus/es/components/dialog/style/css'
import { api } from '../api'
import { useAction } from '../composables/useAction'
import { byteLength } from '../utils/format'

const visible = defineModel<boolean>({ required: true })
const props = defineProps<{ force?: boolean }>()
// 修改成功后旧会话已失效，由壳层负责回到登录页。
const emit = defineEmits<{ changed: [] }>()

const form = ref({ current: '', password: '' })
const errors = ref<Record<string, string>>({})
const error = ref('')
const { busy, run } = useAction()

function reset() {
  form.value = { current: '', password: '' }
  errors.value = {}
  error.value = ''
}

async function save() {
  errors.value = {}
  if (!form.value.current) errors.value.current = '请输入原密码'
  const length = byteLength(form.value.password)
  if (length < 6) errors.value.password = '新密码至少需要 6 字节'
  if (length > 72) errors.value.password = '新密码不能超过 72 字节'
  if (Object.keys(errors.value).length) return
  await run(async () => {
    try {
      await api('/password', 'PUT', form.value)
    } catch (e) {
      error.value = (e as Error).message
      return
    }
    visible.value = false
    emit('changed')
  })
}
</script>

<template>
  <el-dialog
    class="ui-dialog"
    v-model="visible"
    title="修改密码"
    width="min(520px,94vw)"
    :close-on-click-modal="false"
    :close-on-press-escape="!busy && !props.force"
    :show-close="!busy && !props.force"
    destroy-on-close
    @open="reset"
  >
    <el-alert
      v-if="error"
      :title="error"
      type="error"
      :closable="false"
      show-icon
      class="error-alert"
    />
    <el-form label-position="top" @submit.prevent="save">
      <el-form-item label="原密码" required :error="errors.current">
        <el-input v-model="form.current" type="password" autocomplete="current-password" />
      </el-form-item>
      <el-form-item label="新密码（至少 6 位）" required :error="errors.password">
        <el-input
          v-model="form.password"
          type="password"
          autocomplete="new-password"
          show-password
        />
      </el-form-item>
    </el-form>
    <template #footer>
      <el-button v-if="!props.force" :disabled="busy" @click="visible = false">关闭</el-button>
      <el-button type="primary" :loading="busy" @click="save">保存</el-button>
    </template>
  </el-dialog>
</template>
