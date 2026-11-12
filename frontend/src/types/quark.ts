export interface QuarkFilters {
  linked?: string
  channelResult?: string
  tag?: string
}

export interface QuarkUploadReceipt {
  filename: string
  kind: 'SUPPLIER' | 'CUSTOMER'
  state: 'QUEUED' | 'RUNNING' | 'COMPLETED' | 'FAILED'
  job_id?: number
  batch_id?: number
  total?: number
  processed?: number
  created?: number
  matched?: number
  pending?: number
  rejected?: number
  sheet_issues?: number
  error?: string
}
