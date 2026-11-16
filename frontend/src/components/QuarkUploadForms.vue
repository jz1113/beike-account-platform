<script setup lang="ts">
import { ref } from 'vue'
import { ElSelect, ElOption } from 'element-plus/es/components/select/index'
import 'element-plus/es/components/select/style/css'
import { Upload, Document, Picture } from '@element-plus/icons-vue'
import { fileSize } from '../utils/format'

export interface QuarkSingleModel {
  nature: string
  reporter: string
  quark_nickname: string
  quark_id: string
  domain: string
  platform: string
  external_nickname: string
  external_id: string
  homepage: string
  supplier_level: string
  supplier_submit_text: string
}

defineProps<{
  mode: 'batch' | 'single' | 'customer'
  global: boolean
  suppliers: any[]
  busy: boolean
  templateBusy: boolean
  uploadError: string
  workbook?: File
  images?: File
  customerFile?: File
  singleShot?: File
}>()

const importNature = defineModel<string>('importNature', { required: true })
const importOrgId = defineModel<number | undefined>('importOrgId')
const single = defineModel<QuarkSingleModel>('single', { required: true })

const emit = defineEmits<{
  'download-template': []
  'pick-file': [file: File, target: 'book' | 'zip' | 'customer' | 'shot']
  'view-batches': []
}>()

const bookInput = ref<HTMLInputElement>()
const zipInput = ref<HTMLInputElement>()
const customerInput = ref<HTMLInputElement>()
const shotInput = ref<HTMLInputElement>()
const dragTarget = ref<'' | 'book' | 'zip' | 'customer' | 'shot'>('')

function onInputChange(event: Event, target: 'book' | 'zip' | 'customer' | 'shot') {
  const input = event.target as HTMLInputElement
  const chosen = input.files?.[0]
  input.value = ''
  if (chosen) emit('pick-file', chosen, target)
}

function onDropFile(event: DragEvent, target: 'book' | 'zip' | 'customer' | 'shot') {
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
          <h4 class="q-box-title">登记归属与账号性质</h4>
          <el-form label-position="top">
            <el-form-item label="账号性质">
              <el-select v-model="importNature" :disabled="busy" style="width: 100%">
                <el-option label="普通账号" value="普通账号" />
                <el-option label="高价值账号" value="高价值账号" />
              </el-select>
            </el-form-item>
            <el-form-item v-if="global" label="所属供应商" required>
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
          <p class="q-hint">先选性质再下载标准模板；登记后先入档案存证，结果将在客户同步后更新。</p>
          <el-button
            style="width: 100%; margin-top: 8px"
            :disabled="busy"
            :loading="templateBusy"
            @click="$emit('download-template')"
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

    <!-- 2. 单条登记表单 -->
    <template v-else-if="mode === 'single'">
      <el-form label-position="top">
        <div class="q-single-grid">
          <el-form-item v-if="global" label="所属供应商" required>
            <el-select
              v-model="importOrgId"
              :disabled="busy"
              filterable
              placeholder="请选择"
              style="width: 100%"
            >
              <el-option v-for="org in suppliers" :key="org.id" :label="org.name" :value="org.id" />
            </el-select>
          </el-form-item>
          <el-form-item label="账号性质">
            <el-select v-model="single.nature" :disabled="busy" style="width: 100%">
              <el-option label="普通账号" value="普通账号" />
              <el-option label="高价值账号" value="高价值账号" />
            </el-select>
          </el-form-item>
          <el-form-item label="登记人" required>
            <el-input v-model="single.reporter" :disabled="busy" placeholder="填写登记人姓名" />
          </el-form-item>
          <el-form-item label="夸克昵称" required>
            <el-input v-model="single.quark_nickname" :disabled="busy" placeholder="填写夸克昵称" />
          </el-form-item>
          <el-form-item label="夸克 ID" required>
            <el-input v-model="single.quark_id" :disabled="busy" placeholder="填写夸克 ID" />
          </el-form-item>
          <el-form-item label="所属领域">
            <el-input v-model="single.domain" :disabled="busy" placeholder="如：家居家装 / 数码" />
          </el-form-item>
          <el-form-item label="外站平台" required>
            <el-select v-model="single.platform" :disabled="busy" style="width: 100%">
              <el-option label="抖音" value="抖音" />
              <el-option label="小红书" value="小红书" />
            </el-select>
          </el-form-item>
          <el-form-item label="外站昵称" required>
            <el-input
              v-model="single.external_nickname"
              :disabled="busy"
              placeholder="填写外站账号昵称"
            />
          </el-form-item>
          <el-form-item label="外站 ID" required>
            <el-input v-model="single.external_id" :disabled="busy" placeholder="填写外站账号 ID" />
          </el-form-item>
          <el-form-item label="账号等级">
            <el-input v-model="single.supplier_level" :disabled="busy" placeholder="选填" />
          </el-form-item>
          <el-form-item class="q-span-all" label="外站主页链接" required>
            <el-input
              v-model="single.homepage"
              :disabled="busy"
              placeholder="请填写抖音或小红书完整 HTTPS 主页地址"
            />
          </el-form-item>
          <el-form-item class="q-span-all" label="私信授权截图" required>
            <div
              class="q-dropzone q-shot-zone"
              :class="{ dragging: dragTarget === 'shot', ready: !!singleShot }"
              @click="shotInput?.click()"
              @dragover.prevent="dragTarget = 'shot'"
              @dragleave.prevent="dragTarget = ''"
              @drop.prevent="onDropFile($event, 'shot')"
            >
              <input
                ref="shotInput"
                hidden
                type="file"
                accept=".jpg,.jpeg,.png,.gif,.webp"
                :disabled="busy"
                @change="onInputChange($event, 'shot')"
              />
              <el-icon :size="24" style="color: #059669"><Picture /></el-icon>
              <div class="q-drop-copy">
                <strong>{{ singleShot ? singleShot.name : '点击或拖拽上传私信沟通截图' }}</strong>
                <span>
                  {{
                    singleShot
                      ? fileSize(singleShot.size)
                      : '支持 JPG、PNG、GIF、WebP，单张最大 8MB'
                  }}
                </span>
              </div>
            </div>
          </el-form-item>
        </div>
      </el-form>
    </template>

    <!-- 3. 客户授权表上传 -->
    <template v-else-if="mode === 'customer'">
      <div class="q-form-grid">
        <section class="sub-tile q-side-box">
          <h4 class="q-box-title">后台校准处理规则</h4>
          <p class="q-hint">
            上传后系统自动进入异步任务对账，关闭弹窗不影响执行进度。系统仅同步操作时间更晚的渠道授权状态；多档同名冲突将自动转入待人工确认队列。
          </p>
          <button
            type="button"
            class="btn-glass"
            style="width: 100%; margin-top: 8px"
            :disabled="busy"
            @click="$emit('view-batches')"
          >
            查看后台任务与登记记录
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
              accept=".xlsx"
              :disabled="busy"
              @change="onInputChange($event, 'customer')"
            />
            <el-icon :size="30" style="color: #2563eb"><Upload /></el-icon>
            <div class="q-drop-copy" style="text-align: center">
              <strong>{{
                customerFile ? customerFile.name : '将客户授权信息表拖到此处，或点击选择'
              }}</strong>
              <span>{{
                customerFile ? fileSize(customerFile.size) : '支持 .xlsx 工作簿，最大 50MB'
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

.q-shot-zone {
  width: 100%;
  padding: 14px 16px;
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

.q-single-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 0 16px;
}

.q-span-all {
  grid-column: 1 / -1;
}

@media (max-width: 720px) {
  .q-form-grid,
  .q-single-grid {
    grid-template-columns: 1fr;
  }
}
</style>
