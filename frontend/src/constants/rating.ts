// 客户评级相关常量，需与后端 backend/common.go 保持一致。
export const CUSTOMER_APPROVED = '审核通过'
export const CUSTOMER_REJECTED = '审核不通过'
export const CUSTOMER_PENDING = '待审核'
export const RATING_LEVELS = ['S', 'A', 'B', 'C', 'D'] as const

export type CustomerAuditStatus =
  typeof CUSTOMER_APPROVED | typeof CUSTOMER_REJECTED | typeof CUSTOMER_PENDING

export const RATING_SOURCE_LABELS: Record<string, string> = {
  MANUAL: '人工修正',
  SHEET_OVERRIDE: '评级表覆盖'
}

/** 判断备注/原因是否为空占位（评级表中用 "-" 等表示无）。 */
export const isBlankNote = (value?: string | null) =>
  !value || !value.trim() || ['-', '—', '无', '暂无'].includes(value.trim())
