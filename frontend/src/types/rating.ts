import type { CustomerAuditStatus } from '../constants/rating'

/** 账号当前的客户评级字段。 */
export interface RatingState {
  level: string
  audit_status: string
  reject_reason: string
  note: string
}

/** 人工修正表单。 */
export interface RatingForm {
  audit_status: CustomerAuditStatus
  level: string
  reject_reason: string
  note: string
  reason: string
}

/** 可修正的账号（来自 /api/accounts 列表项）。 */
export interface RatingAccount {
  id: number
  nickname: string
  account_id: string
  org_name?: string
  customer_level?: string
  customer_audit_status?: string
  customer_reject_reason?: string
  customer_note?: string
  customer_manual?: boolean
}

export interface RatingHistoryItem {
  id: number
  source: string
  before: RatingState
  after: RatingState
  reason: string
  actor_name: string
  created_at: string
}

/** 评级表与库内人工修正值冲突的行。 */
export interface ConflictRow {
  row_no: number
  nickname: string
  account_id: string
  level: string
  audit_status: string
  reject_reason: string
  note: string
  matched_org_name: string
  matched_internal_id: number
  current_rating?: { level: string; audit_status: string; reject_reason: string; note: string }
}
