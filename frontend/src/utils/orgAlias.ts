/** 演示开关。关掉后，高级管理员界面恢复显示供应商原名。 */
export const maskSupplierOrgs = false

const digits = ['一', '二', '三', '四', '五', '六', '七', '八', '九', '十']

/** 与后端 delivery.supplierGroupNo 保持一致：0 是一组。 */
export function groupNo(index: number) {
  const n = index + 1
  if (n >= 1 && n <= 10) return `${digits[n - 1]}组`
  if (n > 10 && n < 20) return `十${digits[n - 11]}组`
  return `${n}组`
}

export type AliasOrg = { id: number; name: string; kind?: string }

export function aliasOrgName(name: string | undefined, orgs: AliasOrg[], masked: boolean) {
  const raw = (name || '').trim()
  if (!raw || !masked || !maskSupplierOrgs) return raw
  const suppliers = orgs
    .filter((o) => o.kind === 'SUPPLIER')
    .slice()
    .sort((a, b) => Number(a.id) - Number(b.id))
  const index = suppliers.findIndex((o) => o.name === raw)
  return index < 0 ? raw : groupNo(index)
}

export function orgFieldLabel(masked: boolean) {
  return masked && maskSupplierOrgs ? '组号' : '机构'
}

export function allOrgsLabel(masked: boolean) {
  return masked && maskSupplierOrgs ? '全部组号' : '全部机构'
}
