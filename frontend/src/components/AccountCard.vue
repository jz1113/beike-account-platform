<script setup lang="ts">
import {
  customerNote,
  customerReason,
  customerTone,
  beikeFail,
  hasCustomer,
  showBeike
} from '../utils/account'
import { CUSTOMER_APPROVED, CUSTOMER_REJECTED } from '../constants/rating'
import { count, date, shortDate } from '../utils/format'

defineProps<{
  account: any
  /** 机构名对应的配色 class，如 tone-3。 */
  orgTone: string
  /** 是否为高级管理员（可修正评级）。 */
  global: boolean
}>()
defineEmits<{ rate: [account: any] }>()

const platformIcons: Record<string, string> = {
  抖音: '/platforms/douyin.png',
  小红书: '/platforms/xiaohongshu.png'
}
</script>

<template>
  <article class="account-card">
    <div class="account-card-top">
      <span class="account-avatar" :class="{ 'is-douyin': account.platform === '抖音' }">
        <img
          v-if="platformIcons[account.platform]"
          :src="platformIcons[account.platform]"
          :alt="account.platform"
        />
        <template v-else>账号</template>
      </span>
      <div class="account-card-title">
        <h3 :title="account.nickname">{{ account.nickname }}</h3>
        <small class="account-id-inline" :title="account.account_id">
          ID {{ account.account_id }}
        </small>
        <small v-if="account.reporter" class="account-reporter">
          提报人 {{ account.reporter }}
        </small>
      </div>
      <div class="account-meta-stack">
        <div class="account-meta-row">
          <span class="account-org-badge" :class="orgTone">{{ account.org_name }}</span>
          <span class="account-meta-status">
            <el-tooltip
              v-if="showBeike(account) && beikeFail(account) && account.reason"
              :content="account.reason"
              placement="top"
              :show-after="200"
            >
              <span class="beike-badge beike-badge-fail">不通过</span>
            </el-tooltip>
            <span
              v-else-if="showBeike(account) && beikeFail(account)"
              class="beike-badge beike-badge-fail"
            >
              不通过
            </span>
            <span v-else-if="showBeike(account)" class="beike-badge beike-badge-pass">通过</span>
            <span v-else class="beike-badge beike-badge-pending">待终审</span>
          </span>
        </div>
        <div class="account-meta-row">
          <span v-if="account.category" class="account-category">{{ account.category }}</span>
          <span v-else class="account-meta-empty">—</span>
          <span class="account-meta-date" :title="'提报 ' + date(account.imported_at)">
            提报 {{ shortDate(account.imported_at) }}
          </span>
        </div>
      </div>
    </div>
    <div class="account-scroll">
      <div class="account-numbers">
        <div>
          <span>粉丝</span>
          <strong>{{ account.followers == null ? '—' : count(account.followers) }}</strong>
        </div>
        <div class="account-works">
          <span>作品</span>
          <strong>{{ account.works?.trim() || '—' }}</strong>
        </div>
      </div>
      <div
        v-if="hasCustomer(account)"
        class="account-distribution"
        :class="{
          'is-approved': account.customer_audit_status === CUSTOMER_APPROVED,
          'is-rejected': account.customer_audit_status === CUSTOMER_REJECTED
        }"
      >
        <div class="dist-grid">
          <span class="dist-label">客户审核</span>
          <span class="dist-status" :class="customerTone(account.customer_audit_status)">
            <span class="audit-dot" :class="customerTone(account.customer_audit_status)"></span>
            {{ account.customer_audit_status || '已分发' }}
          </span>
          <template v-if="account.customer_level">
            <span class="dist-label">评级</span>
            <span class="dist-value">{{ account.customer_level }} 级</span>
          </template>
          <template v-if="customerReason(account)">
            <span class="dist-label">原因</span>
            <span class="dist-value" :title="customerReason(account)">
              {{ customerReason(account) }}
            </span>
          </template>
          <template v-if="customerNote(account)">
            <span class="dist-label">备注</span>
            <span class="dist-value dist-value-note" :title="customerNote(account)">
              {{ customerNote(account) }}
            </span>
          </template>
        </div>
        <div v-if="global || account.customer_manual" class="dist-actions">
          <span v-if="account.customer_manual" class="dist-manual-tag">人工修正</span>
          <el-button v-if="global" link type="primary" size="small" @click="$emit('rate', account)">
            修正评级
          </el-button>
        </div>
      </div>
    </div>
    <footer v-if="account.distribute_time">
      <span class="account-imported">
        <span class="date-line" :title="'分发 ' + date(account.distribute_time)">
          分发 {{ shortDate(account.distribute_time) }}
        </span>
      </span>
    </footer>
  </article>
</template>
