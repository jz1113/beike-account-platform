/** 与 Go User.IsExternalSupplier 对齐，兼容历史供应商部门和机构归属。 */
export function isExternalSupplier(user?: {
  role?: string;
  access?: string;
  isSupplier?: boolean;
  deptCode?: string;
  bizLine?: string;
  orgId?: number;
}) {
  return Boolean(
    user &&
      (user.role || user.access) !== 'admin' &&
      (user.isSupplier ||
        user.deptCode === 'supplier' ||
        user.bizLine === 'quark_supplier' ||
        Number(user.orgId) > 1),
  );
}
