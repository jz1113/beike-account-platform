<script setup lang="ts">
import {
  customerNote,
  customerReason,
  beikeFail,
  hasCustomer,
  showBeike,
  validHomepage
} from '../utils/account'
import { CUSTOMER_APPROVED, CUSTOMER_PENDING, CUSTOMER_REJECTED } from '../constants/rating'
import { count, date, shortDate } from '../utils/format'
import { ElMessage } from '../plugins/element'

const props = defineProps<{
  account: any
  /** 机构名对应的配色 class，如 tone-3。 */
  orgTone: string
  /** 管理员端显示的组号；不传时用账号上的原名。 */
  orgLabel?: string
}>()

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

const approved = () => props.account.customer_audit_status === CUSTOMER_APPROVED
const rejected = () => props.account.customer_audit_status === CUSTOMER_REJECTED
const pending = () => props.account.customer_audit_status === CUSTOMER_PENDING

/** 客户流程色：通过 / 驳回 / 已分发 / 待分发。 */
const customerFlowClass = () => {
  if (approved()) return 'ok'
  if (pending()) return 'wait'
  if (rejected()) return 'no'
  if (hasCustomer(props.account)) return 'sent'
  return 'wait'
}
const customerFlowLabel = () => {
  if (approved()) return '通过'
  if (pending()) return '待审核'
  if (rejected()) return '驳回'
  if (hasCustomer(props.account)) return '已分发'
  return '待分发'
}

const levelClass = (level?: string) => {
  const letter = (level || '').trim().slice(0, 1).toUpperCase()
  return ['S', 'A', 'B', 'C', 'D'].includes(letter) ? 'lvl-' + letter.toLowerCase() : ''
}

async function copyId() {
  const id = String(props.account.account_id || '')
  if (!id) return
  try {
    await navigator.clipboard.writeText(id)
    ElMessage.success('已复制账号 ID')
  } catch {
    ElMessage.error('复制失败，请手动选择')
  }
}
const levelOnly = () =>
  !!props.account.customer_level && !customerReason(props.account) && !customerNote(props.account)

/** 通过、驳回才展示结果板；没有等级、原因或备注时不留空盒。 */
const showResult = () => {
  if (approved()) {
    return !!(
      props.account.customer_level ||
      customerNote(props.account) ||
      props.account.customer_manual
    )
  }
  if (rejected()) {
    return !!(
      props.account.customer_level ||
      customerReason(props.account) ||
      customerNote(props.account) ||
      props.account.customer_manual
    )
  }
  if (pending()) {
    return !!(props.account.customer_level || customerNote(props.account))
  }
  return false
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
        <div class="account-name-row">
          <h3 :title="account.nickname">{{ account.nickname }}</h3>
          <span v-if="account.category" class="account-category" :title="account.category">
            {{ account.category }}
          </span>
        </div>
        <small class="account-id-inline" :title="account.account_id">
          ID {{ account.account_id }}
          <button type="button" class="account-id-copy" aria-label="复制账号 ID" @click="copyId">
            复制
          </button>
        </small>
        <small v-if="account.reporter || account.group_name" class="account-reporter">
          <template v-if="account.group_name">分组 {{ account.group_name }}</template>
          <template v-if="account.group_name && account.reporter">·</template>
          <template v-if="account.reporter">提报人 {{ account.reporter }}</template>
        </small>
      </div>
      <div class="account-meta-stack">
        <span class="account-org-badge" :class="orgTone">{{ orgLabel || account.org_name }}</span>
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
        <span class="flow-step is-beike" :class="beikeTone()">内审 {{ beikeLabel() }}</span>
      </el-tooltip>
      <span class="flow-arrow" aria-hidden="true">→</span>
      <span class="flow-step is-customer" :class="customerFlowClass()">
        客户 {{ customerFlowLabel() }}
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
        v-if="showResult()"
        class="account-distribution"
        :class="{
          'is-approved': approved(),
          'is-rejected': rejected(),
          'is-level-only': levelOnly()
        }"
      >
        <div v-if="account.customer_level || account.customer_manual" class="cust-head">
          <span
            v-if="account.customer_level"
            class="level-badge"
            :class="levelClass(account.customer_level)"
          >
            {{ account.customer_level }} 级
          </span>
          <span v-if="account.customer_manual" class="dist-manual-tag">已修正</span>
        </div>
        <p
          v-if="rejected() && customerReason(account)"
          class="cust-reason"
          :title="customerReason(account)"
        >
          {{ customerReason(account) }}
        </p>
        <p v-if="customerNote(account)" class="cust-note" :title="customerNote(account)">
          {{ customerNote(account) }}
        </p>
      </div>
      <p v-else class="account-wait-note">待客户校准</p>
    </div>
    <footer>
      <span class="account-imported">
        <span v-if="account.distribute_time" :title="'分发 ' + date(account.distribute_time)">
          分发 {{ shortDate(account.distribute_time) }}
        </span>
        <span v-else :title="'提报 ' + date(account.imported_at)">
          提报 {{ shortDate(account.imported_at) }}
        </span>
      </span>
      <a
        v-if="validHomepage(account.homepage)"
        :href="account.homepage"
        target="_blank"
        rel="noopener noreferrer"
      >
        访问主页 ↗
      </a>
    </footer>
  </article>
</template>
