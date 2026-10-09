<script setup lang="ts">
import { Lock, User } from '@element-plus/icons-vue'

defineProps<{ busy: boolean; error: string }>()
const form = defineModel<{ username: string; password: string }>({ required: true })
const emit = defineEmits<{ submit: [] }>()
</script>

<template>
  <div class="login-scene">
    <!-- 顶部通栏沉浸式品牌栏 -->
    <header class="login-header">
      <div class="login-brand">
        <img src="/app_logo.png?v=20261007" alt="贝壳 Logo" class="brand-logo" />
        <div class="brand-text">
          <span class="brand-title">贝壳新媒体平台</span>
        </div>
      </div>
      <div class="header-tag">
        <span>数据有来源 · 协作有边界</span>
      </div>
    </header>

    <div class="login-container">
      <section class="login-card-section">
        <div class="glass-login-card">
          <div class="card-header">
            <h2>账号登录</h2>
            <p>欢迎使用贝壳新媒体平台</p>
          </div>

          <el-alert
            v-if="error"
            :title="error"
            type="error"
            :closable="false"
            show-icon
            class="login-error-alert"
          />

          <form class="new-login-form" @submit.prevent="emit('submit')">
            <div class="form-group">
              <label for="login-account" class="input-label">账号</label>
              <el-input
                id="login-account"
                v-model="form.username"
                :prefix-icon="User"
                :disabled="busy"
                name="username"
                autocomplete="username"
                placeholder="请输入账号"
                clearable
              />
            </div>

            <div class="form-group">
              <label for="login-password" class="input-label">密码</label>
              <el-input
                id="login-password"
                v-model="form.password"
                :prefix-icon="Lock"
                :disabled="busy"
                name="password"
                autocomplete="current-password"
                type="password"
                show-password
                placeholder="请输入登录密码"
              />
            </div>

            <el-button
              native-type="submit"
              type="primary"
              :loading="busy"
              :disabled="!form.username.trim() || !form.password"
              class="new-login-button"
            >
              <span>{{ busy ? '正在验证登录…' : '登录工作台' }}</span>
            </el-button>
          </form>
        </div>
      </section>
      <section class="login-hero-view">
        <div class="login-hero-panel">
          <div class="hero-badge">BEIKE COLLABORATION</div>
          <h1 class="hero-title">
            让协作，
            <br />
            <span>向更远处生长。</span>
          </h1>
          <p class="hero-subtitle">连接每一份创作可能 · 驱动高效、安全的数据协同与交付</p>
          <div class="hero-capsules">
            <div class="capsule-item">
              <span class="capsule-dot"></span>
              <span>高效提报入库</span>
            </div>
            <div class="capsule-item">
              <span class="capsule-dot"></span>
              <span>机构数据隔离</span>
            </div>
            <div class="capsule-item">
              <span class="capsule-dot"></span>
              <span>全链路查重交付</span>
            </div>
          </div>

          <div class="hero-status-pill">
            <span class="status-pulse"></span>
            <span>机构独立管理 · 操作记录可追溯</span>
          </div>
        </div>
      </section>
    </div>
  </div>
</template>
