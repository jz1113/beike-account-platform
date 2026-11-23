<script setup lang="ts">
import { ElDialog } from 'element-plus/es/components/dialog/index'
import { ElProgress } from 'element-plus/es/components/progress/index'
import { ElSelect, ElOption } from 'element-plus/es/components/select/index'
import 'element-plus/es/components/dialog/style/css'
import 'element-plus/es/components/progress/style/css'
import 'element-plus/es/components/select/style/css'
import { Close, Document, Upload } from '@element-plus/icons-vue'
import { fileSize } from '../utils/format'
import { aliasOrgName, type AliasOrg } from '../utils/orgAlias'

defineProps<{
  error: string
  busy: boolean
  file?: File
  pickerVersion: number
  global: boolean
  orgs: AliasOrg[]
  supplierOrgs: AliasOrg[]
  canImport: boolean
}>()

const open = defineModel<boolean>({ required: true })
const sourceOrg = defineModel<number | undefined>('sourceOrg')
const dragging = defineModel<boolean>('dragging', { required: true })

const emit = defineEmits<{
  pick: [event: Event]
  drop: [event: DragEvent]
  clear: []
  upload: []
}>()
</script>

<template>
  <el-dialog
    v-model="open"
    title="批量提报"
    width="min(1000px,94vw)"
    align-center
    class="account-import-modal"
    :show-close="false"
    :close-on-click-modal="false"
    :close-on-press-escape="!busy"
    destroy-on-close
    @closed="emit('clear')"
  >
    <template #header>
      <button
        class="import-art-close"
        :disabled="busy"
        aria-label="关闭导入弹窗"
        @click="open = false"
      >
        <el-icon><Close /></el-icon>
      </button>
      <div class="import-art-heading"><h2>批量提报</h2></div>
    </template>
    <el-alert v-if="error" :title="error" type="error" :closable="false" />
    <el-form v-if="global" label-position="top" class="batch-source-org">
      <el-form-item label="来源机构">
        <el-select
          v-model="sourceOrg"
          :disabled="busy"
          filterable
          placeholder="请选择来源机构"
          style="width: min(100%, 360px)"
        >
          <el-option
            v-for="o in supplierOrgs"
            :key="o.id"
            :label="aliasOrgName(o.name, orgs, true)"
            :value="o.id"
          />
        </el-select>
      </el-form-item>
    </el-form>
    <label
      :class="['dropzone', 'workspace-upload', { dragging, 'file-ready': !!file }]"
      @dragover.prevent="dragging = true"
      @dragleave.prevent="dragging = false"
      @drop.prevent="emit('drop', $event)"
    >
      <input
        :key="pickerVersion"
        type="file"
        accept=".xlsx"
        :disabled="busy"
        aria-label="选择机构账号表格"
        @change="emit('pick', $event)"
      />
      <template v-if="file">
        <div class="selected-import-file" role="status">
          <span class="selected-file-icon">
            <el-icon :size="36"><Document /></el-icon><small>XLSX</small>
          </span>
          <div class="selected-file-details">
            <h3>{{ file.name }}</h3>
            <p class="selected-file-meta">
              {{ fileSize(file.size) }}<span class="selected-file-status">待导入</span>
            </p>
            <span class="selected-file-replace">重新选择文件</span>
          </div>
        </div>
      </template>
      <template v-else>
        <span class="upload-symbol">
          <el-icon :size="30"><Upload /></el-icon>
        </span>
        <h3>点击或拖拽上传账号表格</h3>
        <p>支持 .xlsx · 最大 50MB · 每批最多 30 万行</p>
      </template>
    </label>
    <div v-if="busy" role="status">
      <el-progress :percentage="100" :indeterminate="true" :show-text="false" />
      <p>正在上传，请稍候…</p>
    </div>
    <template #footer>
      <div class="import-bottom-info">
        <div class="workspace-template">
          <a href="/api/supplier-template.xlsx" download="机构账号导入模板.xlsx">下载导入模板</a>
        </div>
        <p class="workspace-import-fields">
          请按模板导入；错误行不入库，可下载失败明细。<span class="import-rule-important"
            >提报时间自动记录为北京时间（精确到秒），重复账号以首次有效提报为准。</span
          >
        </p>
      </div>
      <div class="import-bottom-actions">
        <el-button
          v-if="file"
          class="remove-import-file"
          type="danger"
          plain
          :disabled="busy"
          @click="emit('clear')"
          >移除文件</el-button
        >
        <el-button
          class="btn-supplier-white"
          :disabled="!file || !canImport || (global && !sourceOrg)"
          :loading="busy"
          @click="emit('upload')"
          >{{ busy ? '正在上传…' : '开始导入' }}</el-button
        >
      </div>
    </template>
  </el-dialog>
</template>
