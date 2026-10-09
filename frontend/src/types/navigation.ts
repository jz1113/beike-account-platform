/** 页面跳转时携带的预置筛选，由 App 壳层应用到对应页面。 */
export type AccountViewFilter = 'all' | 'pending' | 'customer_approved' | 'customer_rejected'

export interface NavPreset {
  historyStatus?: string
  historyTab?: string
  accountViewFilter?: AccountViewFilter
}
