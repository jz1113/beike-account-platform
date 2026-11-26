<script setup lang="ts">
import { computed, ref } from 'vue'
import { api, download } from '../api'
import { date } from '../utils/format'

interface Column {
  _id?: number
  field: string
  header: string
}

interface ImportTemplate {
  kind: string
  title: string
  fields: string[]
  required_fields?: string[]
  columns: Column[]
  version: number
  uploaded: boolean
  updated_at: string | null
}

const emit = defineEmits<{ loaded: [] }>()
const templates = ref<ImportTemplate[]>([])
const active = ref<ImportTemplate>()
const mode = ref<'online' | 'upload'>('online')
const columns = ref<Column[]>([])
const workbook = ref<File>()
const busy = ref(false)
const loading = ref(false)
const error = ref('')
const notice = ref('')
let rowSeq = 0

function withRowId(column: { field: string; header: string }): Column {
  return { _id: ++rowSeq, field: column.field, header: column.header }
}

const missingRequired = computed(() => {
  const required = active.value?.required_fields || []
  const mapped = new Set(columns.value.map((c) => c.field).filter(Boolean))
  return required.filter((field) => !mapped.has(field))
})

const headerIssue = computed(() => {
  if (!columns.value.length) return '请至少保留一列'
  if (columns.value.length > 100) return '模板最多支持 100 列'
  const seen = new Set<string>()
  for (const col of columns.value) {
    const h = col.header.trim()
    if (!h) return '存在未填写的列名'
    const low = h.toLowerCase()
    if (seen.has(low)) return `存在重复列名「${h}」`
    seen.add(low)
  }
  return ''
})

const canPublish = computed(() => {
  if (!active.value || columns.value.length === 0 || columns.value.length > 100) return false
  const mappedFields = columns.value.map((c) => c.field).filter(Boolean)
  return (
    (mode.value === 'online' || !!workbook.value) &&
    missingRequired.value.length === 0 &&
    !headerIssue.value &&
    new Set(mappedFields).size === mappedFields.length
  )
})

function endpoint(template: ImportTemplate) {
  return '/import-templates/' + template.kind
}

function select(template: ImportTemplate, nextMode: typeof mode.value = 'online') {
  active.value = template
  mode.value = nextMode
  workbook.value = undefined
  columns.value = nextMode === 'online' ? template.columns.map(withRowId) : []
  error.value = ''
  notice.value = ''
}

async function refresh() {
  if (busy.value || loading.value) return
  loading.value = true
  error.value = ''
  try {
    templates.value = await api('/import-templates')
    const next = templates.value.find((template) => template.kind === active.value?.kind)
    if (next) select(next, mode.value)
    else if (templates.value[0]) select(templates.value[0])
    emit('loaded')
  } catch (e) {
    error.value = (e as Error).message
  } finally {
    loading.value = false
  }
}

function move(index: number, delta: number) {
  const next = index + delta
  const column = columns.value[index]
  const neighbor = columns.value[next]
  if (!column || !neighbor) return
  columns.value[index] = neighbor
  columns.value[next] = column
}

function addColumn() {
  if (!active.value || busy.value || loading.value || columns.value.length >= 100) return
  columns.value.push(withRowId({ header: '', field: '' }))
}

function removeColumn(index: number) {
  if (busy.value || loading.value || columns.value.length <= 1) return
  columns.value.splice(index, 1)
}

async function pick(event: Event) {
  const input = event.target as HTMLInputElement
  const file = input.files?.[0]
  input.value = ''
  const template = active.value
  if (!file || !template || busy.value) return
  workbook.value = undefined
  columns.value = []
  notice.value = ''
  error.value = ''
  busy.value = true
  try {
    const form = new FormData()
    form.append('file', file)
    const headers: string[] = await api(endpoint(template) + '/inspect', 'POST', form)
    const used = new Set<string>()
    columns.value = headers.map((header) => {
      const matched =
        template.columns.find((column) => column.header === header)?.field ||
        template.fields.find((field) => field === header) ||
        ''
      const field = matched && !used.has(matched) ? matched : ''
      if (field) used.add(field)
      return withRowId({ header, field })
    })
    workbook.value = file
  } catch (e) {
    error.value = (e as Error).message
  } finally {
    busy.value = false
  }
}

async function publish(restore = false) {
  const template = active.value
  if (!template || busy.value || (!restore && !canPublish.value)) return
  if (restore && !window.confirm('恢复系统默认模板后，业务入口将提供默认版下载。确认恢复？')) return
  error.value = ''
  notice.value = ''
  busy.value = true
  try {
    const mapping = {
      expected_version: template.version,
      columns: columns.value.map((c) => ({
        field: c.field,
        header: mode.value === 'online' ? c.header.trim() : c.header
      })),
      restore
    }
    let body: typeof mapping | FormData = mapping
    if (!restore && mode.value === 'upload' && workbook.value) {
      body = new FormData()
      body.append('file', workbook.value)
      body.append('mapping', JSON.stringify(mapping))
    }
    const saved: ImportTemplate = await api(endpoint(template), 'PUT', body)
    templates.value = templates.value.map((t) => (t.kind === saved.kind ? saved : t))
    select(saved, restore ? 'online' : mode.value)
    notice.value = restore ? '已恢复系统默认模板' : '已发布，业务入口现可下载此版本'
  } catch (e) {
    error.value = (e as Error).message
  } finally {
    busy.value = false
  }
}

async function downloadActive() {
  if (!active.value || busy.value) return
  busy.value = true
  error.value = ''
  try {
    await download(endpoint(active.value) + '/download', active.value.title + '导入模板.xlsx')
  } catch (e) {
    error.value = (e as Error).message
  } finally {
    busy.value = false
  }
}

void refresh()
defineExpose({ refresh })
</script>

<template>
  <section class="panel templates-panel" :aria-busy="busy || loading">
    <div class="panel-heading template-heading">
      <div>
        <h3>导入模板</h3>
        <p>发布后，业务入口将提供新版下载。已发布的旧版表头仍可导入。</p>
      </div>
      <button type="button" class="btn-glass" :disabled="busy || loading" @click="refresh">
        刷新
      </button>
    </div>
    <p v-if="error" class="template-error" role="alert">{{ error }}</p>
    <p v-if="notice" class="template-notice" role="status">{{ notice }}</p>
    <p v-if="loading && !active" role="status">正在加载模板…</p>
    <div v-if="active" class="template-workspace">
      <nav class="template-list" aria-label="导入模板列表">
        <button
          v-for="template in templates"
          :key="template.kind"
          type="button"
          class="template-choice"
          :class="{ 'is-active': active.kind === template.kind }"
          :aria-current="active.kind === template.kind ? 'true' : undefined"
          :disabled="busy || loading"
          @click="select(template)"
        >
          {{ template.title }}
        </button>
      </nav>

      <div class="template-editor">
        <div class="template-title">
          <div>
            <h4>{{ active.title }}</h4>
            <p>
              {{ active.version ? '版本 ' + active.version : '系统默认版' }}
              <template v-if="active.uploaded"> · 上传的 Excel</template>
              <template v-if="active.updated_at"> · {{ date(active.updated_at) }}</template>
            </p>
          </div>
          <button
            type="button"
            class="btn-glass"
            :disabled="busy || loading"
            @click="downloadActive"
          >
            下载当前版
          </button>
        </div>

        <div class="template-modes" aria-label="编辑方式">
          <button
            type="button"
            class="btn-glass"
            :class="{ 'is-active': mode === 'online' }"
            :aria-pressed="mode === 'online'"
            :disabled="busy || loading"
            @click="select(active, 'online')"
          >
            在线编辑
          </button>
          <button
            type="button"
            class="btn-glass"
            :class="{ 'is-active': mode === 'upload' }"
            :aria-pressed="mode === 'upload'"
            :disabled="busy || loading"
            @click="select(active, 'upload')"
          >
            上传 Excel
          </button>
        </div>

        <div v-if="mode === 'online'" class="template-online-bar">
          <p class="template-hint">
            可修改列名、添加列名、删除列名、调整顺序。保存后，系统按这里的字段对应关系读取数据。
            <template v-if="active.uploaded"> 在线发布会使用系统样式重新生成 Excel。 </template>
          </p>
          <button
            type="button"
            class="btn-glass"
            :disabled="busy || loading || columns.length >= 100"
            @click="addColumn"
          >
            + 添加列名
          </button>
        </div>
        <div v-else class="template-upload">
          <p class="template-hint">
            上传 2 MB 以内的 .xlsx
            空白模板。保留一个工作表和首行表头，保留所需格式，清除数据和公式。
          </p>
          <input
            type="file"
            accept=".xlsx"
            aria-label="选择 Excel 模板"
            :disabled="busy || loading"
            @change="pick"
          />
          <span v-if="workbook">{{ workbook.name }}</span>
        </div>

        <div v-if="columns.length" class="template-table-scroll">
          <table class="template-table">
            <thead>
              <tr>
                <th scope="col">Excel 列名</th>
                <th scope="col">系统字段</th>
                <th v-if="mode === 'online'" scope="col">操作</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="(column, index) in columns" :key="column._id ?? index">
                <td>
                  <input
                    v-if="mode === 'online'"
                    v-model="column.header"
                    :aria-label="'第 ' + (index + 1) + ' 列的列名'"
                    placeholder="请输入列名"
                    maxlength="80"
                    :disabled="busy || loading"
                  />
                  <span v-else>{{ column.header || '空列' }}</span>
                </td>
                <td>
                  <select
                    v-model="column.field"
                    :aria-label="'第 ' + (index + 1) + ' 列的系统字段'"
                    :disabled="busy || loading"
                  >
                    <option value="">忽略此列（不入库）</option>
                    <option
                      v-for="field in active.fields"
                      :key="field"
                      :value="field"
                      :disabled="columns.some((other) => other !== column && other.field === field)"
                    >
                      {{ field }}{{ active.required_fields?.includes(field) ? '（必填）' : '' }}
                    </option>
                  </select>
                </td>
                <td v-if="mode === 'online'">
                  <div class="template-reorder">
                    <button
                      type="button"
                      class="btn-glass"
                      :aria-label="'上移第 ' + (index + 1) + ' 列'"
                      :disabled="busy || loading || index === 0"
                      @click="move(index, -1)"
                    >
                      ↑
                    </button>
                    <button
                      type="button"
                      class="btn-glass"
                      :aria-label="'下移第 ' + (index + 1) + ' 列'"
                      :disabled="busy || loading || index === columns.length - 1"
                      @click="move(index, 1)"
                    >
                      ↓
                    </button>
                    <button
                      type="button"
                      class="btn-glass template-delete-btn"
                      :aria-label="'删除第 ' + (index + 1) + ' 列'"
                      :disabled="busy || loading || columns.length <= 1"
                      @click="removeColumn(index)"
                    >
                      删除
                    </button>
                  </div>
                </td>
              </tr>
            </tbody>
          </table>
        </div>

        <p
          v-if="columns.length && (missingRequired.length || headerIssue)"
          class="template-error"
          role="status"
        >
          <template v-if="headerIssue">{{ headerIssue }}</template>
          <template v-else>缺少必填系统字段：{{ missingRequired.join('、') }}</template>
        </p>

        <div class="template-actions">
          <button
            v-if="active.version"
            type="button"
            class="btn-glass"
            :disabled="busy || loading"
            @click="publish(true)"
          >
            恢复系统默认模板
          </button>
          <button
            type="button"
            class="btn-beike-green"
            :disabled="busy || loading || !canPublish"
            @click="publish()"
          >
            发布新版
          </button>
        </div>
      </div>
    </div>
  </section>
</template>

<style scoped>
.templates-panel {
  padding: 24px;
}

.template-heading,
.template-title,
.template-actions {
  display: flex;
  justify-content: space-between;
  align-items: center;
  flex-wrap: wrap;
  gap: 12px;
}

.template-heading p,
.template-title p,
.template-hint {
  margin: 6px 0 0;
  color: var(--muted, #536781);
  font-size: 13px;
  line-height: 1.6;
}

.template-title h4 {
  margin: 0;
  font-size: 17px;
}

.template-workspace {
  display: grid;
  grid-template-columns: minmax(150px, 24%) minmax(0, 1fr);
  align-items: start;
  gap: 20px;
}

.template-list {
  display: grid;
  gap: 5px;
  padding: 7px;
  border: 1px solid #d4e0ef;
  border-radius: 14px;
  background: #f0f5fb;
}

.template-choice {
  padding: 11px 13px;
  border: 1px solid transparent;
  border-radius: 9px;
  background: transparent;
  color: #334966;
  text-align: left;
  cursor: pointer;
}

.template-choice:hover,
.template-choice.is-active,
.template-modes .is-active {
  border-color: #bed3ff;
  background: #fff;
  color: #174dc6;
}

.template-choice.is-active {
  font-weight: 650;
}

.template-editor {
  min-width: 0;
  display: grid;
  gap: 14px;
}

.template-modes,
.template-reorder,
.template-upload {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px;
}

.template-upload {
  align-items: flex-start;
  flex-direction: column;
}

.template-table-scroll {
  overflow-x: auto;
}

.template-table {
  width: 100%;
  border-collapse: collapse;
  text-align: left;
  font-size: 14px;
}

.template-table th,
.template-table td {
  padding: 7px 9px;
  border-bottom: 1px solid #e0e8f3;
}

.template-table th {
  background: #f1f5fa;
  color: #425875;
  font-size: 13px;
}

.template-table input,
.template-table select {
  width: 100%;
  min-width: 100px;
  min-height: 34px;
  padding: 5px 9px;
  border: 1px solid #cad9ed;
  border-radius: 7px;
  background: #fff;
  color: #243a53;
  font: inherit;
}

.template-online-bar {
  display: flex;
  justify-content: space-between;
  align-items: center;
  flex-wrap: wrap;
  gap: 10px;
}

.template-online-bar .template-hint {
  margin: 0;
}

.template-reorder {
  min-width: 136px;
}

.template-reorder button {
  min-width: 32px;
  min-height: 32px;
  padding: 0 8px;
}

.template-delete-btn {
  color: #b42318;
}

.template-actions {
  justify-content: flex-end;
}

.template-error,
.template-notice {
  padding: 10px 12px;
  border-radius: 8px;
  background: #fff1f1;
  color: #942e2e;
}

.template-notice {
  background: #e9f8ef;
  color: #146249;
}

@media (max-width: 760px) {
  .templates-panel {
    padding: 14px;
  }

  .template-workspace {
    grid-template-columns: minmax(0, 1fr);
    gap: 14px;
  }

  .template-list {
    grid-template-columns: repeat(auto-fit, minmax(124px, 1fr));
  }
}
</style>
