<script setup lang="ts">
import { ref } from 'vue'
import { ElInputNumber } from 'element-plus/es/components/input-number/index'
import { ElTag } from 'element-plus/es/components/tag/index'
import 'element-plus/es/components/input-number/style/css'
import 'element-plus/es/components/tag/style/css'
import { ElMessage } from '../plugins/element'
import { Setting } from '@element-plus/icons-vue'
import { api } from '../api'
import { useAction } from '../composables/useAction'
import { useLoader } from '../composables/useLoader'

const emit = defineEmits<{ loaded: [] }>()
const settings = ref({
  min_followers_douyin: 0,
  min_followers_xiaohongshu: 0,
  min_followers_bilibili: 0,
  min_works: 50
})
const { busy, run } = useAction()
const { refresh } = useLoader(
  () => api('/settings'),
  (data) => {
    settings.value = {
      min_followers_douyin: data.min_followers_douyin ?? 0,
      min_followers_xiaohongshu: data.min_followers_xiaohongshu ?? 0,
      min_followers_bilibili: data.min_followers_bilibili ?? 0,
      min_works: data.min_works ?? 50
    }
    emit('loaded')
  }
)
const incomplete = () =>
  settings.value.min_followers_douyin == null ||
  settings.value.min_followers_xiaohongshu == null ||
  settings.value.min_followers_bilibili == null ||
  settings.value.min_works == null
const save = () =>
  run(async () => {
    await api('/settings', 'PUT', settings.value)
    ElMessage.success('规则已保存')
  })
void refresh()
defineExpose({ refresh })
</script>

<template>
  <section class="admission-settings">
    <div class="admission-heading">
      <span class="admission-icon">
        <el-icon><Setting /></el-icon>
      </span>
      <div>
        <h3>账号准入规则</h3>
        <p>设置新提报账号需要满足的条件</p>
      </div>
      <el-tag type="info" effect="plain">仅影响新批次</el-tag>
    </div>
    <div class="admission-threshold">
      <div>
        <h4>最低粉丝量</h4>
        <p>按平台分别设置，设为 0 表示不限制</p>
      </div>
      <div class="admission-platform-grid">
        <label class="admission-input">
          <span>哔哩哔哩</span>
          <el-input-number
            v-model="settings.min_followers_bilibili"
            :min="0"
            :precision="0"
            :max="9007199254740991"
            controls-position="right"
            aria-label="哔哩哔哩最低粉丝量"
          />
        </label>
        <label class="admission-input">
          <span>抖音</span>
          <el-input-number
            v-model="settings.min_followers_douyin"
            :min="0"
            :precision="0"
            :max="9007199254740991"
            controls-position="right"
            aria-label="抖音最低粉丝量"
          />
        </label>
        <label class="admission-input">
          <span>小红书</span>
          <el-input-number
            v-model="settings.min_followers_xiaohongshu"
            :min="0"
            :precision="0"
            :max="9007199254740991"
            controls-position="right"
            aria-label="小红书最低粉丝量"
          />
        </label>
      </div>
    </div>
    <div class="admission-threshold">
      <div>
        <h4>最低作品数</h4>
        <p>提报作品数须达到该值，设为 0 表示不限制</p>
      </div>
      <div class="admission-input">
        <el-input-number
          v-model="settings.min_works"
          :min="0"
          :precision="0"
          :max="9007199254740991"
          controls-position="right"
          aria-label="最低作品数"
        />
        <span>个</span>
      </div>
    </div>
    <footer class="admission-footer">
      <span>已入库记录不受本次修改影响</span>
      <el-button class="btn-beike-green" :loading="busy" :disabled="incomplete()" @click="save">
        保存设置
      </el-button>
    </footer>
  </section>
</template>
