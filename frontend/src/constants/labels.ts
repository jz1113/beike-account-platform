/** 角色名称（数据库仅允许这三种角色）。 */
export const roleNames: Record<string, string> = {
  SUPER_ADMIN: '高级管理员',
  ORG_ADMIN: '机构管理员',
  OPERATOR: '普通用户'
}

/** 状态码到中文标签。 */
export const statusLabels: Record<string, string> = {
  QUEUED: '排队中',
  RUNNING: '处理中',
  COMPLETED: '已完成',
  FAILED: '处理失败',
  READY: '待导出',
  REJECTED: '未通过',
  EXPORTED: '已导出',
  ACCEPTED: '已接收',
  DUPLICATE: '重复'
}

export const importKindNames: Record<string, string> = {
  HISTORY: '历史查重',
  SUPPLIER: '供应商提报'
}
