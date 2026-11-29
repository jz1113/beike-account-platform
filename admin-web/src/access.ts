/**
 * 贝壳AIGC内容管理平台 - 四大一级部门 + 子项目勾选授权 + 独立治理权限模型
 */
export default function access(
  initialState:
    | {
        currentUser?: API.CurrentUser & {
          role?: string;
          bizLine?: string;
          deptCode?: string;
          projectScopes?: string;
          deptAllProjects?: boolean;
          allowedProjects?: string[];
          aiEnabledProjects?: string[];
          projectAiCapabilities?: Record<string, string[]>;
          orgId?: number;
          orgName?: string;
          isSupplier?: boolean;
        };
      }
    | undefined,
) {
  const { currentUser } = initialState ?? {};
  const role = currentUser?.role || currentUser?.access || '';
  const bizLine = currentUser?.bizLine || '';
  const deptCode = currentUser?.deptCode || '';
  const deptAllProjects = Boolean(currentUser?.deptAllProjects);
  const allowedProjects = Array.isArray(currentUser?.allowedProjects)
    ? currentUser.allowedProjects
    : [];
  const orgId = Number(currentUser?.orgId || 0);
  const isPlatformAdmin = role === 'admin';

  // 口径需与后端 model.IsExternalSupplier() 严格对齐：
  // 非超管且（后端显式 isSupplier 标记 || quark_supplier 业务线 || 机构 ID > 1）
  const isSupplier =
    !isPlatformAdmin &&
    (Boolean(currentUser?.isSupplier) ||
      bizLine === 'quark_supplier' ||
      orgId > 1);
  const hasProject = (projKey: string): boolean => {
    if (isPlatformAdmin) return true;
    if (allowedProjects.length > 0) {
      return allowedProjects.includes(projKey);
    }
    return (
      bizLine === projKey ||
      (projKey === 'quark_account' && bizLine === 'quark_supplier')
    );
  };
  const isQuarkInternal =
    isPlatformAdmin || (hasProject('quark_account') && !isSupplier);

  const canUpload =
    isPlatformAdmin ||
    ['biz_lead', 'biz_auditor', 'biz_uploader'].includes(role);
  const canInternalAudit =
    isPlatformAdmin ||
    (!isSupplier && ['biz_lead', 'biz_auditor'].includes(role));
  const canDelete = isPlatformAdmin || (!isSupplier && role === 'biz_lead');

  // 夸克内部审核权限（终审工作台、客户交付包、规则底库、评级分发、官方表同步、高价值派单）
  const canQuarkInternalAudit =
    isPlatformAdmin ||
    (isQuarkInternal && ['biz_lead', 'biz_auditor'].includes(role));

  // 夸克机构与成员管理（内部主管/审核管全部机构，供应商机构管理员仅管本机构小组与提报员）
  const canQuarkManageOrg =
    canQuarkInternalAudit ||
    (isSupplier &&
      hasProject('quark_account') &&
      role === 'biz_lead' &&
      orgId > 1);

  // 各业务通用供应商管理权限
  const canManageBizSuppliers =
    isPlatformAdmin ||
    (!isSupplier && ['biz_lead', 'biz_auditor'].includes(role)) ||
    (isSupplier && role === 'biz_lead' && orgId > 1);

  // 独立一级治理菜单权限守卫
  const canViewGovernanceSuppliers = canManageBizSuppliers;
  const canViewGovernanceRules =
    isPlatformAdmin ||
    (!isSupplier && ['biz_lead', 'biz_auditor'].includes(role));

  const aiEnabledProjects = Array.isArray(currentUser?.aiEnabledProjects)
    ? currentUser.aiEnabledProjects
    : undefined;
  const projectAiCapabilities =
    currentUser?.projectAiCapabilities &&
    typeof currentUser.projectAiCapabilities === 'object'
      ? currentUser.projectAiCapabilities
      : {};
  const hasAnyAiEnabledProject =
    isPlatformAdmin ||
    (aiEnabledProjects === undefined ? true : aiEnabledProjects.length > 0);

  return {
    role,
    bizLine,
    deptCode,
    deptAllProjects,
    allowedProjects,
    aiEnabledProjects: aiEnabledProjects || [],
    projectAiCapabilities,
    orgId,
    isPlatformAdmin,
    isAdmin: isPlatformAdmin,
    isSupplier,
    isQuarkInternal,
    canAdmin: isPlatformAdmin,

    // 三大集团部门及下方子项目可见性（按大厂部门 + 授权子项目严格水平隔离）
    canViewMeituan: isPlatformAdmin || hasProject('meituan_novel'),
    canViewAli:
      isPlatformAdmin ||
      hasProject('quark_account') ||
      bizLine === 'quark_supplier',
    canViewQuark:
      isPlatformAdmin ||
      hasProject('quark_account') ||
      bizLine === 'quark_supplier',
    canViewJd:
      isPlatformAdmin || hasProject('jd_graphic') || hasProject('jd_video'),
    canViewJdGraphic: isPlatformAdmin || hasProject('jd_graphic'),
    canViewJdVideo: isPlatformAdmin || hasProject('jd_video'),

    // 独立治理与中台权限
    canViewGovernanceSuppliers,
    canViewGovernanceRules,
    canQuarkInternalAudit,
    canQuarkManageOrg,
    canManageBizSuppliers,
    canManageSupplierAiQuota:
      isPlatformAdmin || (!isSupplier && role === 'biz_lead'),
    canViewDataCenter:
      isPlatformAdmin ||
      (!isSupplier && role === 'biz_lead' && hasAnyAiEnabledProject),
    canManageGlobalAiCenter: isPlatformAdmin,
    canViewTechCenter: isPlatformAdmin,

    // 操作细粒度权限
    canUploadData: canUpload,
    canAuditData: canInternalAudit,
    canDeleteData: canDelete,
    canPublishBook: canInternalAudit,
    canExportBookList: canInternalAudit,
    canEditBook: canUpload,
    canDeleteBook: canDelete,
    canEditChapter: canUpload,
    canManageGateway: isPlatformAdmin,
  };
}
