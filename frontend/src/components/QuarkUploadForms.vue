<script setup lang="ts">
import { ref } from 'vue'
import { ElSelect, ElOption } from 'element-plus/es/components/select/index'
import 'element-plus/es/components/select/style/css'
import { Upload, Document } from '@element-plus/icons-vue'
import { fileSize } from '../utils/format'

defineProps<{
  mode: 'batch' | 'customer'
  global: boolean
  suppliers: any[]
  busy: boolean
  templateBusy: boolean
  uploadError: string
  workbook?: File
  images?: File
  customerFile?: File
}>()

const importOrgId = defineModel<number | undefined>('importOrgId')

const emit = defineEmits<{
  'download-template': [type: 'batch' | 'customer']
  'pick-file': [file: File, target: 'book' | 'zip' | 'customer']
  'view-batches': []
}>()

const bookInput = ref<HTMLInputElement>()
const zipInput = ref<HTMLInputElement>()
const customerInput = ref<HTMLInputElement>()
const dragTarget = ref<'' | 'book' | 'zip' | 'customer'>('')

function onInputChange(event: Event, target: 'book' | 'zip' | 'customer') {
  const input = event.target as HTMLInputElement
  const chosen = input.files?.[0]
  input.value = ''
  if (chosen) emit('pick-file', chosen, target)
}

function onDropFile(event: DragEvent, target: 'book' | 'zip' | 'customer') {
  dragTarget.value = ''
  if (event.dataTransfer?.files?.[0]) {
    emit('pick-file', event.dataTransfer.files[0], target)
  }
}
</script>

<template>
  <div class="quark-forms-root">
    <el-alert
      v-if="uploadError"
      :title="uploadError"
      type="error"
      :closable="false"
      show-icon
      style="margin-bottom: 16px"
    />

    <!-- 1. 批量登记上传 -->
    <template v-if="mode === 'batch'">
      <div class="q-form-grid">
        <section class="sub-tile q-side-box">
          <h4 class="q-box-title">{{ global ? '选择供应商与下载模板' : '模板下载与填写说明' }}</h4>
          <el-form v-if="global" label-position="top">
            <el-form-item label="所属供应商" required>
              <el-select
                v-model="importOrgId"
                :disabled="busy"
                filterable
                placeholder="请选择供应商机构"
                style="width: 100%"
              >
                <el-option
                  v-for="org in suppliers"
                  :key="org.id"
                  :label="org.name"
                  :value="org.id"
                />
              </el-select>
            </el-form-item>
          </el-form>
          <p class="q-hint">
            请下载最新 11
            列标准模板填写（无需再选账号性质，高价值账号由系统自动校准识别）；提交后系统自动按主页链接匹配「夸克授权库」同步授权状态与时间，无需人工审批认领。主页链接将自动截断
            ? 后参数，昵称请勿包含表情符号。
          </p>
          <el-button
            class="btn-supplier-white"
            style="width: 100%; margin-top: 8px"
            :disabled="busy"
            :loading="templateBusy"
            @click="$emit('download-template', 'batch')"
          >
            下载批量登记模板
          </el-button>
        </section>

        <section class="q-main-box">
          <div
            class="q-dropzone"
            :class="{ dragging: dragTarget === 'book', ready: !!workbook }"
            @click="bookInput?.click()"
            @dragover.prevent="dragTarget = 'book'"
            @dragleave.prevent="dragTarget = ''"
            @drop.prevent="onDropFile($event, 'book')"
          >
            <input
              ref="bookInput"
              hidden
              type="file"
              accept=".xlsx"
              :disabled="busy"
              @change="onInputChange($event, 'book')"
            />
            <el-icon :size="26" style="color: #2563eb"><Document /></el-icon>
            <div class="q-drop-copy">
              <strong>{{
                workbook ? workbook.name : '点击或拖拽上传授权登记工作簿 (.xlsx)'
              }}</strong>
              <span>{{ workbook ? fileSize(workbook.size) : '必填 · 最大 50MB' }}</span>
            </div>
          </div>

          <div
            class="q-dropzone"
            :class="{ dragging: dragTarget === 'zip', ready: !!images }"
            @click="zipInput?.click()"
            @dragover.prevent="dragTarget = 'zip'"
            @dragleave.prevent="dragTarget = ''"
            @drop.prevent="onDropFile($event, 'zip')"
          >
            <input
              ref="zipInput"
              hidden
              type="file"
              accept=".zip"
              :disabled="busy"
              @change="onInputChange($event, 'zip')"
            />
            <el-icon :size="26" style="color: #0284c7"><Upload /></el-icon>
            <div class="q-drop-copy">
              <strong>{{
                images ? images.name : '点击或拖拽上传私信截图压缩包 (.zip 选填)'
              }}</strong>
              <span>
                {{
                  images
                    ? fileSize(images.size)
                    : '截图列可填写 HTTPS 链接，或填 ZIP 内同名图片文件名'
                }}
              </span>
            </div>
          </div>
        </section>
      </div>
    </template>

    <!-- 2. 客户授权表上传 -->
    <template v-else-if="mode === 'customer'">
      <div class="q-form-grid">
        <section class="sub-tile q-side-box">
          <h4 class="q-box-title">后台校准处理规则</h4>
          <button
            type="button"
            class="btn-glass"
            :disabled="busy || templateBusy"
            @click="$emit('download-template', 'customer')"
          >
            <el-icon><Document /></el-icon>
            {{ templateBusy ? '正在下载…' : '下载客户授权模板' }}
          </button>
          <p class="q-hint">
            上传后系统自动进入异步任务对账并同步至「夸克授权库」与授权列表，关闭弹窗不影响执行进度。同平台同主页支持新数据自动覆盖旧数据，无需人工确认。
          </p>
          <button
            type="button"
            class="btn-beike-green-soft"
            style="
              width: 100%;
              margin-top: 8px;
              height: auto;
              min-height: 38px;
              padding: 8px 12px;
              white-space: normal;
              line-height: 1.4;
            "
            :disabled="busy"
            @click="$emit('view-batches')"
          >
            前往「操作日志 → 夸克登记记录」查看进度
          </button>
        </section>

        <section class="q-main-box">
          <div
            class="q-dropzone"
            style="min-height: 156px"
            :class="{ dragging: dragTarget === 'customer', ready: !!customerFile }"
            @click="customerInput?.click()"
            @dragover.prevent="dragTarget = 'customer'"
            @dragleave.prevent="dragTarget = ''"
            @drop.prevent="onDropFile($event, 'customer')"
          >
            <input
              ref="customerInput"
              hidden
              type="file"
              accept=".xlsx,.csv"
              :disabled="busy"
              @change="onInputChange($event, 'customer')"
            />
            <el-icon :size="30" style="color: #2563eb"><Upload /></el-icon>
            <div class="q-drop-copy" style="text-align: center">
              <strong>{{
                customerFile ? customerFile.name : '将客户授权信息表拖到此处，或点击选择'
              }}</strong>
              <span>{{
                customerFile ? fileSize(customerFile.size) : '支持 .xlsx、.csv，最大 50MB'
              }}</span>
            </div>
          </div>
        </section>
      </div>
    </template>
  </div>
</template>

<style scoped>
.q-form-grid {
  display: grid;
  grid-template-columns: minmax(220px, 1fr) minmax(0, 1.55fr);
  gap: 16px;
}

.q-side-box {
  padding: 16px;
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.q-box-title {
  margin: 0 0 4px;
  font-size: 14px;
  font-weight: 700;
  color: #0f172a;
}

.q-hint {
  margin: 0;
  font-size: 12.5px;
  line-height: 1.65;
  color: #64748b;
}

.q-main-box {
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.q-dropzone {
  display: flex;
  align-items: center;
  gap: 14px;
  padding: 18px;
  border-radius: 16px;
  border: 1.5px dashed #bfd4f2;
  background: linear-gradient(180deg, rgba(248, 251, 255, 0.96), rgba(239, 245, 252, 0.88));
  cursor: pointer;
  transition: all 0.18s ease;
}

.q-dropzone:hover,
.q-dropzone.dragging {
  border-color: #3b82f6;
  background: #eff6ff;
}

.q-dropzone.ready {
  border-style: solid;
  border-color: #10b981;
  background: linear-gradient(180deg, #ecfdf5, #f0fdf4);
}

.q-drop-copy {
  display: flex;
  flex-direction: column;
  gap: 3px;
  min-width: 0;
}

.q-drop-copy strong {
  font-size: 13.5px;
  color: #0f172a;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.q-drop-copy span {
  font-size: 12px;
  color: #64748b;
}

@media (max-width: 720px) {
  .q-form-grid {
    grid-template-columns: minmax(0, 1fr);
  }
}
</style>
