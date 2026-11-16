<script setup lang="ts">
defineProps<{ busy: boolean; error: string }>()
const form = defineModel<{ username: string; password: string }>({ required: true })
const emit = defineEmits<{ submit: [] }>()
</script>

<template>
  <main class="login-scene">
    <section class="login-shell">
      <header class="login-brand-bar">
        <img class="login-logo-img" src="/app_logo.png?v=20261007" alt="贝壳新媒体平台" />
        <div>
          <h1>贝壳新媒体平台</h1>
          <p>数据有来源 · 协作有边界</p>
        </div>
      </header>

      <div class="login-headline">
        <h2>
          让协作，
          <br />
          <span>向更远处生长</span>
        </h2>
      </div>

      <el-alert
        v-if="error"
        :title="error"
        type="error"
        :closable="false"
        show-icon
        class="login-error-alert"
      />

      <el-form class="login-form" label-position="top" @submit.prevent="emit('submit')">
        <el-form-item label="登录账号">
          <el-input
            v-model="form.username"
            size="large"
            placeholder="请输入系统分配的账号"
            autocomplete="username"
            :disabled="busy"
          />
        </el-form-item>
        <el-form-item label="登录密码">
          <el-input
            v-model="form.password"
            size="large"
            type="password"
            placeholder="请输入登录密码"
            autocomplete="current-password"
            show-password
            :disabled="busy"
          />
        </el-form-item>
        <el-button
          type="primary"
          size="large"
          native-type="submit"
          class="login-submit-btn"
          :loading="busy"
        >
          {{ busy ? '正在登录' : '登录工作台' }}
        </el-button>
      </el-form>
    </section>
  </main>
</template>
