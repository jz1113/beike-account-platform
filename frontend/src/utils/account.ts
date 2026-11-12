import {
  CUSTOMER_APPROVED,
  CUSTOMER_REJECTED,
  CUSTOMER_PENDING,
  isBlankNote
} from '../constants/rating'

export function validHomepage(url?: string) {
  return /^https?:\/\//.test(url || '')
}

const failWords =
  /不通过|失败|拒绝|驳回|不符合|不符|无法|异常|注销|重复|不完整|缺失|不足|未提供|无效/
export const isBeikeFail = (reason: string) => failWords.test(reason || '')

/** 贝壳内审是否判为不通过。 */
export function beikeFail(a: any) {
  if (a?.review_state === 'REJECTED' || a?.status === 'REJECTED') return true
  if (a?.review_state === 'APPROVED') return false
  return isBeikeFail(a?.reason || '')
}

/** 是否已有内审结论可展示。 */
export function showBeike(a: any) {
  return (
    a?.review_state === 'APPROVED' ||
    a?.review_state === 'REJECTED' ||
    a?.status === 'REJECTED' ||
    !!(a?.reason || '').trim()
  )
}

export function customerReason(a: any) {
  return a.customer_audit_status === CUSTOMER_REJECTED && !isBlankNote(a.customer_reject_reason)
    ? a.customer_reject_reason.trim()
    : ''
}

export function customerNote(a: any) {
  return !isBlankNote(a.customer_note) ? a.customer_note.trim() : ''
}

export function hasCustomer(a: any) {
  return !!(
    a.distribute_time ||
    a.customer_level ||
    a.customer_audit_status ||
    customerReason(a) ||
    customerNote(a)
  )
}

/** 流程阶段由业务状态决定，不因等级、原因或备注留空而退回等待。 */
export function accountStageNote(a: any): string {
  if (a.customer_audit_status === CUSTOMER_APPROVED) return '客户审核已通过'
  if (a.customer_audit_status === CUSTOMER_REJECTED) return '客户审核已驳回'
  if (a.customer_audit_status === CUSTOMER_PENDING) return '等待客户审核结果'
  if (hasCustomer(a)) return '已分发，等待客户审核结果'
  if (beikeFail(a)) return '内审未通过，未进入客户审核'
  if (!showBeike(a)) return '等待内审，暂未进入客户审核'
  if (a.status === 'EXPORTED') return '已导出，等待客户结果同步'
  return '内审已通过，等待导出交付'
}

export function customerFlowLabel(a: any): string {
  if (a.customer_audit_status === CUSTOMER_APPROVED) return '客户通过'
  if (a.customer_audit_status === CUSTOMER_REJECTED) return '客户驳回'
  if (a.customer_audit_status === CUSTOMER_PENDING) return '待客户审核'
  if (hasCustomer(a)) return '已分发待结果'
  if (beikeFail(a) || !showBeike(a)) return '未进入'
  if (a.status === 'EXPORTED') return '待结果同步'
  return '待交付'
}

/** 客户审核状态对应的样式后缀：ok / no / wait。 */
export function customerTone(status?: string) {
  if (status === CUSTOMER_APPROVED) return 'ok'
  if (status === CUSTOMER_REJECTED) return 'no'
  return 'wait'
}

/** 机构名对应的配色 class（tone-0 ~ tone-5），同一机构始终同色。 */
export function orgToneClass(name: string, orgs: { id: number; name: string }[]) {
  const id = Number(orgs.find((o) => o.name === name)?.id)
  const n =
    Number.isFinite(id) && id > 0
      ? id
      : Array.from(name || '').reduce((sum, ch) => sum + ch.charCodeAt(0), 0)
  return 'tone-' + (Math.abs(n) % 6)
}

/** 内审状态统一文案；保留显式审核结论与旧数据兼容判断。 */
export function internalReviewLabel(a: any): string {
  return showBeike(a) ? (beikeFail(a) ? '未通过' : '通过') : '待内审'
}

export function accountNextStep(a: any, global: boolean) {
  if (a.customer_audit_status === CUSTOMER_APPROVED)
    return {
      title: '客户审核已通过',
      description: '当前审核流程已完成，可在下方查看等级与客户备注。',
      action: ''
    }
  if (a.customer_audit_status === CUSTOMER_REJECTED)
    return {
      title: '核对客户驳回结果',
      description: '先查看下方驳回原因和备注；未提供原因时请联系客户确认，不代表审核仍在等待。',
      action: global ? 'imports' : ''
    }
  if (a.customer_audit_status === CUSTOMER_PENDING || hasCustomer(a))
    return {
      title: '跟进客户审核结果',
      description: global
        ? '等待客户返回结果后同步评级数据；可先查看导入导出记录。'
        : '等待管理员同步客户结果，可联系本机构负责人跟进。',
      action: global ? 'imports' : ''
    }
  if (beikeFail(a))
    return {
      title: '核对内审未通过原因',
      description: '查看下方内审说明，联系提报人核对资料；本页不会自动重提或覆盖已有结论。',
      action: ''
    }
  if (!showBeike(a))
    return {
      title: '等待内审',
      description: global
        ? '进入此账号的待审队列，核对资料后再决定通过或驳回。'
        : '由平台审核人员处理，当前账号尚未进入客户审核。',
      action: global ? 'review' : ''
    }
  if (a.status === 'EXPORTED')
    return {
      title: '跟进客户结果同步',
      description: global
        ? '账号已导出，可到导入导出记录核对交付批次与客户结果同步记录。'
        : '账号已导出，等待管理员同步客户结果。',
      action: global ? 'imports' : ''
    }
  return {
    title: '准备交付账号',
    description: global
      ? '内审已通过，可查看待交付明细；导出全部待交付的范围会另行说明。'
      : '内审已通过，等待平台管理员导出交付。',
    action: global ? 'delivery' : ''
  }
}
