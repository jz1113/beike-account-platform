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

const props = defineProps<{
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

const beikeTone = () => {
  if (showBeike(props.account) && beikeFail(props.account)) return 'no'
  if (showBeike(props.account)) return 'ok'
  return 'wait'
}
const beikeLabel = () =>
  beikeTone() === 'no' ? '不通过' : beikeTone() === 'ok' ? '通过' : '待终审'

const levelClass = (level?: string) => {
  const letter = (level || '').trim().slice(0, 1).toUpperCase()
  return letter === 'A' || letter === 'B' || letter === 'C' ? 'lvl-' + letter.toLowerCase() : ''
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
        <span class="account-org-badge" :class="orgTone">{{ account.org_name }}</span>
        <span v-if="account.category" class="account-category">{{ account.category }}</span>
        <span class="account-meta-date" :title="'提报 ' + date(account.imported_at)">
          提报 {{ shortDate(account.imported_at) }}
        </span>
      </div>
    </div>

    <div class="account-flow" aria-label="审核进度">
      <el-tooltip
        :disabled="!(beikeTone() === 'no' && account.reason)"
        :content="account.reason"
        placement="top"
        :show-after="200"
      >
        <span class="flow-step" :class="beikeTone()">内审 {{ beikeLabel() }}</span>
      </el-tooltip>
      <span class="flow-arrow" aria-hidden="true">→</span>
      <span
        class="flow-step"
        :class="hasCustomer(account) ? customerTone(account.customer_audit_status) : 'wait'"
      >
        客户
        {{
          account.customer_audit_status === CUSTOMER_APPROVED
            ? '通过'
            : account.customer_audit_status === CUSTOMER_REJECTED
              ? '驳回'
              : hasCustomer(account)
                ? '已分发'
                : '待分发'
        }}
      </span>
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
        <div class="cust-head">
          <span class="cust-pill" :class="customerTone(account.customer_audit_status)">
            {{
              account.customer_audit_status === CUSTOMER_APPROVED
                ? '客户通过'
                : account.customer_audit_status === CUSTOMER_REJECTED
                  ? '客户驳回'
                  : account.customer_audit_status || '已分发'
            }}
          </span>
          <span
            v-if="account.customer_level"
            class="level-badge"
            :class="levelClass(account.customer_level)"
          >
            {{ account.customer_level }} 级
          </span>
        </div>
        <p v-if="customerReason(account)" class="cust-reason" :title="customerReason(account)">
          {{ customerReason(account) }}
        </p>
        <p v-if="customerNote(account)" class="cust-note" :title="customerNote(account)">
          {{ customerNote(account) }}
        </p>
        <div v-if="global || account.customer_manual" class="dist-actions">
          <span v-if="account.customer_manual" class="dist-manual-tag">人工修正</span>
          <el-button v-if="global" link type="primary" size="small" @click="$emit('rate', account)">
            修正评级
          </el-button>
        </div>
      </div>
      <div v-else class="account-distribution is-pending dist-pending">待分发</div>
    </div>
    <footer>
      <span class="account-imported">
        <span
          v-if="account.distribute_time"
          class="date-line"
          :title="'分发 ' + date(account.distribute_time)"
        >
          分发 {{ shortDate(account.distribute_time) }}
        </span>
      </span>
    </footer>
  </article>
</template>
