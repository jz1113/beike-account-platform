import type { QuarkFilters } from './quark'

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

export type ImportRecordTab = 'SUPPLIER' | 'SYSTEM' | 'HISTORY' | 'RATING' | 'EXPORT'

export interface NavigationItem {
  id: string
  label: string
}

export interface NavigationGroup {
  label: string
  workspace: 'submit' | 'quark' | null
  items: NavigationItem[]
}

export interface NavPreset {
  historyStatus?: string
  historyTab?: string
  accountViewFilter?: AccountViewFilter
  importRecordTab?: ImportRecordTab
  reviewAccountId?: number
  quarkOrgId?: number
  quarkFilters?: QuarkFilters
  quarkConfirmationId?: number
}
