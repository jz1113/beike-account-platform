<script setup lang="ts">
import { computed, ref } from 'vue'
import { Document, Download, Files, Lock, Upload } from '@element-plus/icons-vue'
import { download } from '../api'
import { useAction } from '../composables/useAction'
import { statusLabels as labels } from '../constants/labels'
import { count, fileSize } from '../utils/format'
import { aliasOrgName, orgFieldLabel } from '../utils/orgAlias'

const props = defineProps<{
  /** HISTORY：历史查重库导入；SUPPLIER：供应商提报。 */
  kind: 'HISTORY' | 'SUPPLIER'
  global: boolean
  orgs: any[]
  imports: any[]
  file?: File
  /** 变化时重建 input，以便重复选择同一个文件。 */
  pickerVersion: number
  busy: boolean
}>()
const emit = defineEmits<{
  pick: [event: Event]
  drop: [event: DragEvent]
  clear: []
  upload: []
  navigate: [page: string]
}>()
const sourceOrg = defineModel<number | undefined>('sourceOrg')

const dragging = ref(false)
const { busy: downloading, run } = useAction()
const supplierOrgs = computed(() => props.orgs.filter((o) => o.kind === 'SUPPLIER' && o.active))
const selectedOrg = computed(() => props.orgs.find((o) => o.id === sourceOrg.value))
const recentSourceImports = computed(() =>
  props.imports.filter((i) => i.kind === props.kind && i.org_id === sourceOrg.value).slice(0, 3)
)
function onDrop(event: DragEvent) {
  dragging.value = false
  emit('drop', event)
}
const downloadTemplate = () =>
  run(() => download('/history-template.xlsx', '历史账号导入模板.xlsx'))
</script>

<template>
  <div class="import-layout">
    <section class="panel import-panel">
      <div v-if="kind === 'HISTORY'" class="history-import-guide">
        <h3>历史导入</h3>
        <div>
          <b>导入说明</b>
          <ul>
            <li>支持 .xlsx 工作簿，最大 50MB，单批最多 30 万行。</li>
            <li>表头必须与模板一致：平台、账号昵称、主页链接、id。不一致则整批无法导入。</li>
            <li>历史数据用于账号查重，ID 或主页任一命中即可识别重复。</li>
            <li>原始行保留，异常原因可在导入记录中查看和下载。</li>
          </ul>
        </div>
        <section class="history-template-download">
          <el-button
            type="success"
            plain
            :icon="Download"
            :loading="downloading"
            @click="downloadTemplate"
            >下载导入模板</el-button
          ><span>空白 Excel 模板 · 请保留原表头填写</span>
        </section>
      </div>
      <div class="import-steps">
        <span class="current"><b>1</b>选择{{ orgFieldLabel(global) }}和文件</span
        ><span><b>2</b>上传工作簿</span><span><b>3</b>查看处理结果</span>
      </div>
      <div class="panel-heading">
        <h3>
          {{
            kind === 'HISTORY' ? '导入历史查重数据' : global ? '导入提报数据' : '导入供应商提报数据'
          }}
        </h3>
        <el-tag effect="plain">Excel · .xlsx</el-tag>
      </div>
      <el-form label-position="top"
        ><el-form-item :label="'数据来源' + orgFieldLabel(global)"
          ><el-select
            v-model="sourceOrg"
            :disabled="!global || busy"
            filterable
            :placeholder="'请选择来源' + orgFieldLabel(global)"
            style="width: min(100%, 400px)"
            ><el-option
              v-for="o in kind === 'HISTORY'
                ? orgs.filter((o) => o.kind === 'BEIKE')
                : supplierOrgs"
              :key="o.id"
              :label="o.kind === 'SUPPLIER' ? aliasOrgName(o.name, orgs, global) : o.name"
              :value="o.id" /></el-select></el-form-item></el-form
      ><label
        :class="['dropzone', { dragging, 'file-ready': !!file }]"
        @dragover.prevent="dragging = true"
        @dragleave.prevent="dragging = false"
        @drop.prevent="onDrop"
        ><input
          :key="pickerVersion"
          type="file"
          accept=".xlsx"
          :disabled="busy"
          aria-label="选择 Excel 工作簿"
          @change="emit('pick', $event)"
        /><span class="upload-symbol"
          ><el-icon :size="30"><Upload /></el-icon
        ></span>
        <h3>{{ file?.name || '将 Excel 拖到这里，或点击选择' }}</h3>
        <p>最大 50MB · 单批最多 30 万行 · 后台异步处理</p></label
      >
      <div v-if="file" class="selected-file">
        <el-icon><Document /></el-icon
        ><span
          ><b>{{ file.name }}</b
          ><small>{{ fileSize(file.size) }} · 已准备好上传</small></span
        ><el-button link :disabled="busy" @click="emit('clear')">移除</el-button>
      </div>
      <div v-if="busy" class="upload-feedback" role="status">
        <el-progress :percentage="100" :indeterminate="true" :show-text="false" />
        <p>正在上传工作簿，请稍候；处理结果将直接显示在当前页面。</p>
      </div>
      <div class="import-rules">
        <b>表头要求</b>
        <p>
          {{
            kind === 'HISTORY'
              ? '平台、账号昵称、主页链接、id。必须与模板逐列一致。'
              : '提报日期、账号昵称、账号id、主页链接、粉丝量、作品数、类目、提报人。'
          }}
        </p>
        <p>
          {{
            kind === 'HISTORY'
              ? 'ID 或主页链接命中即重复。保留原始行，异常不静默修补。'
              : '按平台粉丝门槛校验，作品数不低于准入设置；昵称、ID、有效主页必须填写。提报时间自动更新为服务器接收时间（北京时间，精确到秒）；重复账号以首次有效提报为准。'
          }}
        </p>
      </div>
      <el-button
        type="primary"
        size="large"
        :loading="busy"
        :disabled="!file"
        @click="emit('upload')"
        >{{ busy ? '正在上传…' : '上传并开始导入' }}</el-button
      >
    </section>
    <aside class="import-aside">
      <section class="panel">
        <div class="panel-heading">
          <h3>本次导入</h3>
          <el-icon><Files /></el-icon>
        </div>
        <dl>
          <dt>所属机构</dt>
          <dd>{{ selectedOrg?.name || '尚未选择' }}</dd>
          <dt>导入类型</dt>
          <dd>{{ kind === 'HISTORY' ? '历史查重数据' : '供应商账号提报' }}</dd>
          <dt>处理方式</dt>
          <dd>后台校验，自动入库</dd>
        </dl>
        <p>完成后可在导入/导出中查看有效、重复和异常行数，并下载异常明细。</p>
      </section>
      <section class="panel">
        <div class="panel-heading">
          <h3>近期导入</h3>
          <el-button link type="primary" @click="emit('navigate', 'imports')">全部</el-button>
        </div>
        <div v-for="batch in recentSourceImports" :key="batch.id" class="recent-import">
          <b>{{ batch.batch_label || batch.filename }}</b
          ><span
            >{{ batch.filename }} · {{ labels[batch.state] }} · {{ count(batch.total) }} 行</span
          >
        </div>
        <p v-if="!recentSourceImports.length">该机构还没有此类导入记录。</p>
      </section>
    </aside>
  </div>
  <section class="info-note">
    <el-icon><Lock /></el-icon> 系统根据当前账号权限确定来源归属，表格内容不能修改所属机构。
  </section>
</template>
