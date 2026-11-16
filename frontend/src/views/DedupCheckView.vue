<script setup lang="ts">
import { ref } from 'vue'
import { ElProgress } from 'element-plus/es/components/progress/index'
import 'element-plus/es/components/progress/style/css'
import { Download, Upload } from '@element-plus/icons-vue'
import { downloadPost } from '../api'
import { useAction } from '../composables/useAction'
import { ElMessage } from '../plugins/element'
import { fileSize } from '../utils/format'
import { uploadFileIssue } from '../utils/submission'

const file = ref<File>()
const dragging = ref(false)
const completed = ref(false)
const { busy, run } = useAction()

function choose(chosen?: File) {
  if (busy.value || !chosen) return
  const issue = uploadFileIssue(chosen, 'book')
  if (issue) {
    ElMessage.error(issue)
    return
  }
  completed.value = false
  file.value = chosen
}

function pick(event: Event) {
  const input = event.target as HTMLInputElement
  choose(input.files?.[0])
  input.value = ''
}

function drop(event: DragEvent) {
  dragging.value = false
  choose(event.dataTransfer?.files[0])
}

function check() {
  const chosen = file.value
  if (!chosen) return
  void run(async () => {
    completed.value = false
    const form = new FormData()
    form.append('file', chosen)
    const name = chosen.name.replace(/\.xlsx$/i, '') + '（查重结果）.xlsx'
    await downloadPost('/dedup-check.xlsx', name, form, 600_000)
    completed.value = true
  })
}
</script>

<template>
  <section class="panel import-panel">
    <div class="history-import-guide">
      <h3>批量查重（不入库）</h3>
      <div>
        <ul>
          <li>比对所有机构已入库的账号（含后来驳回的账号）和历史查重库。</li>
          <li>
            每张待查重表的第一行请填写「主页链接」（也支持「主页url」）或「账号ID」。仅提供 ID
            时还需填写「平台」。
          </li>
          <li>
            支持多张可见工作表。查重结果和命中机构会追加到对应表格右侧，查重过程不写入数据库。
          </li>
        </ul>
      </div>
    </div>
    <label
      :class="['dropzone', { dragging, 'file-ready': !!file }]"
      @dragover.prevent="dragging = !busy"
      @dragleave.prevent="dragging = false"
      @drop.prevent="drop"
    >
      <input
        type="file"
        accept=".xlsx"
        :disabled="busy"
        aria-label="选择用于查重的 Excel 工作簿"
        @change="pick"
      />
      <span class="upload-symbol"
        ><el-icon :size="30"><Upload /></el-icon
      ></span>
      <h3>{{ file?.name || '将 Excel 拖到这里，或点击选择' }}</h3>
      <p>{{ file ? fileSize(file.size) : '最大 50MB · 合计最多 30 万行' }}</p>
    </label>
    <div v-if="busy" class="upload-feedback" role="status">
      <el-progress :percentage="100" :indeterminate="true" :show-text="false" />
      <p>正在查重，完成后将自动下载结果。请保留此页面。</p>
    </div>
    <p v-if="completed" role="status">查重完成，已开始下载标记后的表格。</p>
    <el-button
      class="import-submit"
      type="primary"
      :icon="Download"
      :disabled="!file"
      :loading="busy"
      @click="check"
    >
      查重并下载结果
    </el-button>
  </section>
</template>
