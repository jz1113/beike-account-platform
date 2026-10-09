import { CUSTOMER_APPROVED, CUSTOMER_REJECTED, isBlankNote } from '../constants/rating'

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
