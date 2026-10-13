/** 页面跳转时携带的预置筛选，由 App 壳层应用到对应页面。 */
export type AccountViewFilter =
  | 'all'
  | 'pending'
  | 'beike_approved'
  | 'rejected'
  | 'customer_any'
  | 'customer_approved'
  | 'customer_rejected'
  | 'customer_pending'

export interface NavPreset {
  historyStatus?: string
  historyTab?: string
  accountViewFilter?: AccountViewFilter
}
