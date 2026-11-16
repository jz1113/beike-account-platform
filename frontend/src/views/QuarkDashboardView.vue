<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { ElSelect, ElOption } from 'element-plus/es/components/select/index'
import 'element-plus/es/components/select/style/css'
import { api } from '../api'
import WorkspaceLoading from '../components/WorkspaceLoading.vue'
import { ElMessage } from '../plugins/element'
import type { NavPreset } from '../types/navigation'
import type { QuarkFilters } from '../types/quark'
import { count } from '../utils/format'
import { aliasOrgName, allOrgsLabel, orgFieldLabel } from '../utils/orgAlias'

const props = defineProps<{
  global: boolean
  organizations: any[]
}>()
const emit = defineEmits<{
  navigate: [page: string, preset: NavPreset]
  loaded: []
}>()

const summary = ref<any>(null)
const loading = ref(false)
const failed = ref(false)
const orgId = defineModel<number>('orgId', { default: 0 })
let sequence = 0

async function load() {
  const request = ++sequence
  loading.value = true
  failed.value = false
  try {
    const query = new URLSearchParams()
    if (props.global && orgId.value) query.set('org_id', String(orgId.value))
    const text = query.toString()
    const result = await api('/quark/summary' + (text ? '?' + text : ''))
    if (request !== sequence) return
    summary.value = result
    emit('loaded')
  } catch (error) {
    if (request !== sequence) return
    summary.value = null
    failed.value = true
    ElMessage.error(error instanceof Error ? error.message : '授权统计加载失败')
  } finally {
    if (request === sequence) loading.value = false
  }
}

function openStatus(filters: QuarkFilters) {
  emit('navigate', 'quark', { quarkFilters: filters, quarkOrgId: orgId.value })
}

onMounted(load)
defineExpose({ refresh: load })
</script>

<template>
  <div
    class="operations-data operations-quark-dashboard"
    style="display: flex; flex-direction: column; gap: 16px"
  >
    <section
      class="glass-panel"
      style="
        padding: 14px 18px;
        display: flex;
        align-items: center;
        justify-content: space-between;
        flex-wrap: wrap;
        gap: 12px;
      "
    >
      <div>
        <h3 style="margin: 0; font-size: 16px; color: #0f172a">授权全链路统计</h3>
        <p style="margin: 2px 0 0; font-size: 12.5px; color: #64748b">
          按档案计数。待关联、渠道结果和账号标签可重叠，点击数字卡片下钻查看明细。
        </p>
      </div>
      <div style="display: inline-flex; align-items: center; gap: 10px; flex-wrap: wrap">
        <label
          v-if="global"
          class="quark-org-filter"
          style="
            display: inline-flex;
            align-items: center;
            gap: 8px;
            font-size: 13px;
            color: #475569;
          "
        >
          <span>{{ orgFieldLabel(true) }}</span>
          <el-select
            v-model="orgId"
            style="width: 150px"
            :aria-label="orgFieldLabel(true) + '筛选'"
            @change="load"
          >
            <el-option :label="allOrgsLabel(true)" :value="0" />
            <el-option
              v-for="org in organizations.filter((item) => item.kind === 'SUPPLIER')"
              :key="org.id"
              :label="aliasOrgName(org.name, organizations, true)"
              :value="org.id"
            />
          </el-select>
        </label>
        <button type="button" class="btn-glass" :disabled="loading" @click="load">刷新统计</button>
      </div>
    </section>
    <WorkspaceLoading v-if="loading" label="正在加载授权统计，各状态可独立计数…" />
    <section
      v-else
      class="glass-panel quark-summary-card"
      style="padding: 20px"
      :aria-busy="loading"
    >
      <div v-if="summary && !loading" class="quark-summary-grid">
        <section class="quark-stat-group">
          <h2>档案关联</h2>
          <div class="quark-stat-row">
            <button type="button" class="quark-stat sub-tile" @click="openStatus({})">
              <span>档案总数</span><strong class="num-tab">{{ count(summary.total) }}</strong>
            </button>
            <button
              type="button"
              class="quark-stat sub-tile"
              @click="openStatus({ linked: 'pending' })"
            >
              <span>待关联</span><strong class="num-tab">{{ count(summary.authorizing) }}</strong>
            </button>
          </div>
        </section>
        <section class="quark-stat-group">
          <h2>渠道授权结果</h2>
          <div class="quark-stat-row">
            <button
              type="button"
              class="quark-stat sub-tile"
              @click="openStatus({ channelResult: '授权成功' })"
            >
              <span>渠道授权成功</span
              ><strong class="num-tab" style="color: #059669">{{ count(summary.success) }}</strong>
            </button>
            <button
              type="button"
              class="quark-stat sub-tile"
              @click="openStatus({ channelResult: '授权失败' })"
            >
              <span>渠道授权失败</span
              ><strong class="num-tab" style="color: #dc2626">{{ count(summary.failed) }}</strong>
            </button>
            <button
              type="button"
              class="quark-stat sub-tile"
              @click="openStatus({ channelResult: '解除授权' })"
            >
              <span>渠道解除授权</span
              ><strong class="num-tab" style="color: #d97706">{{ count(summary.revoked) }}</strong>
            </button>
          </div>
        </section>
        <section class="quark-stat-group">
          <h2>账号标签</h2>
          <div class="quark-stat-row">
            <button
              type="button"
              class="quark-stat sub-tile"
              @click="openStatus({ tag: 'year_2025' })"
            >
              <span>25年账号</span
              ><strong class="num-tab" style="color: #0284c7">{{
                count(summary.year_2025)
              }}</strong>
            </button>
          </div>
        </section>
      </div>
      <p v-else-if="failed" class="quark-platform-line">授权统计暂时无法加载</p>
      <p
        v-if="summary && !loading"
        class="quark-platform-line sub-tile"
        style="padding: 12px 16px; margin-top: 18px"
      >
        抖音成功 <b class="num-tab">{{ count(summary.platforms?.抖音?.success) }}</b> · 失败
        <b class="num-tab">{{ count(summary.platforms?.抖音?.failed) }}</b> &nbsp;|&nbsp; 小红书成功
        <b class="num-tab">{{ count(summary.platforms?.小红书?.success) }}</b> · 失败
        <b class="num-tab">{{ count(summary.platforms?.小红书?.failed) }}</b>
      </p>
    </section>
  </div>
</template>
