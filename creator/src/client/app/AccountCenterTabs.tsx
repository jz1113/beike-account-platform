import { ShieldCheck } from 'lucide-react';
import {
  resolveAigcManageBaseUrl,
  resolveAigcManageEntryPath,
  type AuthUserSummary,
} from '@client/shared/api/authClient';

export type AccountCenterTabKey = 'usage' | 'account' | 'overview' | 'profile' | 'security';

const ROLE_LABEL_MAP: Record<string, string> = {
  admin: '超级管理员（平台管理部）',
  biz_lead: '业务部负责人',
  biz_auditor: '业务审核运营',
  biz_uploader: '数据提报专员',
  c_user: '贝壳AGI创作者',
};

export function resolveAccountDisplayName(user: AuthUserSummary | null, localName?: string): string {
  return (user && (user.nickname || user.username || user.email)) || localName || '创作者';
}

export function resolveRoleLabel(user: AuthUserSummary | null): string {
  if (!user) return '未登录';
  if (user.isSupplier && !ROLE_LABEL_MAP[user.role || '']) {
    return '外部合作供应商';
  }
  return ROLE_LABEL_MAP[user.role || ''] || (user.isSupplier ? '外部合作供应商' : '内部成员');
}

function hasProjectAccess(user: AuthUserSummary | null, key: string): boolean {
  if (!user) return false;
  if (user.role === 'admin') return true;
  if (Array.isArray(user.allowedProjects) && user.allowedProjects.length > 0) {
    return user.allowedProjects.includes(key);
  }
  return user.bizLine === key || (key === 'quark_account' && user.bizLine === 'quark_supplier');
}

export function AvatarBadge({ src, name, size = 56 }: { src?: string; name: string; size?: number }) {
  return (
    <div
      style={{ width: size, height: size }}
      className="flex shrink-0 items-center justify-center overflow-hidden rounded-full border border-slate-200 bg-[#fff7ed] font-semibold text-[#9a3412] shadow-2xs dark:border-white/15 dark:bg-[#231d19] dark:text-[#fdba74]"
    >
      {src ? (
        <img src={src} alt="用户头像" className="h-full w-full object-cover" />
      ) : (
        <span style={{ fontSize: Math.round(size * 0.38) }}>{name.slice(0, 1)}</span>
      )}
    </div>
  );
}

export function AccountOverviewTab({
  user,
  localAvatar,
  onSwitchTab,
  onClose,
}: {
  user: AuthUserSummary;
  localAvatar?: string;
  onSwitchTab: (tab: AccountCenterTabKey) => void;
  onClose: () => void;
}) {
  const isAdmin = user.role === 'admin';
  const isCUser = user.accountType === 'c_user';
  const isSupplier = Boolean(!isAdmin && (user.isSupplier || user.bizLine === 'quark_supplier' || Number(user.orgId || 0) > 1));
  const role = user.role || '';
  const displayName = resolveAccountDisplayName(user);
  const avatar = user.avatar || localAvatar;

  const deptText = isCUser
    ? '公众创作账号'
    : isSupplier
      ? `${
          hasProjectAccess(user, 'quark_account')
            ? '阿里业务部 · 夸克引入供应商'
            : hasProjectAccess(user, 'meituan_novel')
              ? '美团业务部 · 美团小说供应商'
              : hasProjectAccess(user, 'jd_graphic')
                ? '京东业务部 · 图文供应商'
                : '京东业务部 · 视频供应商'
        }${user.orgName ? ` · ${user.orgName}` : ''}`
      : user.department || '平台管理团队';

  const canUpload = isAdmin || ['biz_lead', 'biz_auditor', 'biz_uploader'].includes(role);
  const canAudit = isAdmin || (!isSupplier && ['biz_lead', 'biz_auditor'].includes(role));
  const canDelete = isAdmin || (!isSupplier && role === 'biz_lead');
  const canViewDataCenter = isAdmin || (!isSupplier && role === 'biz_lead');
  const canViewTechCenter = isAdmin;

  const projectTags: Array<{ label: string; colorClass: string }> = [];
  if (user.yuntuEnabled !== false) {
    projectTags.push({ label: 'AI 创作空间', colorClass: 'bg-indigo-50 text-indigo-700 border-indigo-200/80 dark:bg-indigo-500/15 dark:text-indigo-300 dark:border-indigo-400/25' });
  }
  if (!isCUser) {
    if (user.deptAllProjects && !isAdmin) {
      projectTags.push({ label: '本部门全部子项目', colorClass: 'bg-blue-50 text-blue-700 border-blue-200/80 dark:bg-blue-500/15 dark:text-blue-300 dark:border-blue-400/25' });
    }
    if (hasProjectAccess(user, 'quark_account')) {
      projectTags.push({
        label: isSupplier ? `阿里业务部 · 夸克引入（${user.orgName || '供应商空间'}）` : '阿里业务部 · 夸克引入',
        colorClass: 'bg-cyan-50 text-cyan-700 border-cyan-200/80 dark:bg-cyan-500/15 dark:text-cyan-300 dark:border-cyan-400/25',
      });
    }
    if (hasProjectAccess(user, 'meituan_novel')) {
      projectTags.push({ label: '美团业务部 · 美团小说', colorClass: 'bg-amber-50 text-amber-700 border-amber-200/80 dark:bg-amber-500/15 dark:text-amber-300 dark:border-amber-400/25' });
    }
    if (hasProjectAccess(user, 'jd_graphic')) {
      projectTags.push({ label: '京东业务部 · 京东图文', colorClass: 'bg-rose-50 text-rose-700 border-rose-200/80 dark:bg-rose-500/15 dark:text-rose-300 dark:border-rose-400/25' });
    }
    if (hasProjectAccess(user, 'jd_video')) {
      projectTags.push({ label: '京东业务部 · 京东视频', colorClass: 'bg-orange-50 text-orange-700 border-orange-200/80 dark:bg-orange-500/15 dark:text-orange-300 dark:border-orange-400/25' });
    }
    if (canViewDataCenter) {
      projectTags.push({ label: isAdmin ? 'AGI中心（全局管理）' : 'AGI中心（本业务）', colorClass: 'bg-sky-50 text-sky-700 border-sky-200/80 dark:bg-sky-500/15 dark:text-sky-300 dark:border-sky-400/25' });
    }
    if (canViewTechCenter) {
      projectTags.push({ label: 'API 接口中心', colorClass: 'bg-yellow-50 text-yellow-700 border-yellow-200/80 dark:bg-yellow-500/15 dark:text-yellow-300 dark:border-yellow-400/25' });
    }
  }

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center justify-between gap-3 rounded-xl border border-slate-200/90 bg-gradient-to-br from-slate-50 to-slate-100/80 px-4 py-3.5 dark:border-white/10 dark:from-white/[0.05] dark:to-white/[0.02]">
        <div className="flex min-w-0 items-center gap-3.5">
          <AvatarBadge src={avatar} name={displayName} size={56} />
          <div className="min-w-0">
            <div className="flex flex-wrap items-center gap-2">
              <span className="truncate text-base font-semibold text-slate-900 dark:text-white">{displayName}</span>
              <span className="inline-flex items-center rounded-md border border-blue-200 bg-blue-50 px-2 py-0.5 text-[11px] font-medium text-blue-700 dark:border-blue-400/30 dark:bg-blue-500/15 dark:text-blue-300">
                {resolveRoleLabel(user)}
              </span>
            </div>
            <p className="mt-1 truncate text-xs text-slate-500 dark:text-zinc-400">
              登录账号：{user.username || user.email || '-'}
              {user.phone ? ` · 手机：${user.phone}` : ''}
            </p>
          </div>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          {user.canAccessManage && (
            <button
              type="button"
              onClick={() => {
                onClose();
                window.location.assign(`${resolveAigcManageBaseUrl()}${resolveAigcManageEntryPath(user)}`);
              }}
              className="inline-flex h-7 items-center rounded-md border border-slate-200 bg-white px-2.5 text-xs font-medium text-slate-700 hover:bg-slate-50 dark:border-white/15 dark:bg-white/5 dark:text-zinc-200 dark:hover:bg-white/10"
            >
              {isSupplier ? '进入交稿工作台' : '前往管理中心'}
            </button>
          )}
          <button
            type="button"
            onClick={() => onSwitchTab('profile')}
            className="inline-flex h-7 items-center rounded-md border border-slate-200 bg-white px-2.5 text-xs font-medium text-slate-700 hover:bg-slate-50 dark:border-white/15 dark:bg-white/5 dark:text-zinc-200 dark:hover:bg-white/10"
          >
            编辑资料
          </button>
          <button
            type="button"
            onClick={() => onSwitchTab('security')}
            className="inline-flex h-7 items-center rounded-md border border-slate-200 bg-white px-2.5 text-xs font-medium text-slate-700 hover:bg-slate-50 dark:border-white/15 dark:bg-white/5 dark:text-zinc-200 dark:hover:bg-white/10"
          >
            改密
          </button>
        </div>
      </div>

      <div className="overflow-hidden rounded-xl border border-slate-200 text-xs dark:border-white/10">
        <div className="grid grid-cols-1 divide-y divide-slate-200 sm:grid-cols-2 sm:divide-x sm:divide-y-0 dark:divide-white/10">
          {!isCUser && (
            <>
              <div className="flex border-b border-slate-200 dark:border-white/10">
                <div className="w-28 shrink-0 bg-slate-50 px-3 py-2.5 font-medium text-slate-600 dark:bg-white/[0.04] dark:text-zinc-400">所属部门</div>
                <div className="min-w-0 flex-1 px-3 py-2.5 text-slate-900 dark:text-zinc-100">{deptText}</div>
              </div>
              <div className="flex border-b border-slate-200 dark:border-white/10">
                <div className="w-28 shrink-0 bg-slate-50 px-3 py-2.5 font-medium text-slate-600 dark:bg-white/[0.04] dark:text-zinc-400">岗位职务</div>
                <div className="min-w-0 flex-1 px-3 py-2.5 text-slate-900 dark:text-zinc-100">{user.title || '-'}</div>
              </div>
            </>
          )}
          {user.orgName && !isCUser && (
            <div className="col-span-full flex border-b border-slate-200 dark:border-white/10">
              <div className="w-28 shrink-0 bg-slate-50 px-3 py-2.5 font-medium text-slate-600 dark:bg-white/[0.04] dark:text-zinc-400">绑定合作机构</div>
              <div className="min-w-0 flex-1 px-3 py-2.5 text-slate-900 dark:text-zinc-100">
                {user.orgName}{user.groupName ? ` · ${user.groupName}` : ''}
              </div>
            </div>
          )}
          <div className="flex border-b border-slate-200 dark:border-white/10">
            <div className="w-28 shrink-0 bg-slate-50 px-3 py-2.5 font-medium text-slate-600 dark:bg-white/[0.04] dark:text-zinc-400">工作邮箱</div>
            <div className="min-w-0 flex-1 truncate px-3 py-2.5 text-slate-900 dark:text-zinc-100">{user.email || '未绑定'}</div>
          </div>
          <div className="flex border-b border-slate-200 dark:border-white/10">
            <div className="w-28 shrink-0 bg-slate-50 px-3 py-2.5 font-medium text-slate-600 dark:bg-white/[0.04] dark:text-zinc-400">联系电话</div>
            <div className="min-w-0 flex-1 px-3 py-2.5 text-slate-900 dark:text-zinc-100">{user.phone || '未登记'}</div>
          </div>
          <div className="col-span-full flex border-b border-slate-200 dark:border-white/10">
            <div className="w-28 shrink-0 bg-slate-50 px-3 py-2.5 font-medium text-slate-600 dark:bg-white/[0.04] dark:text-zinc-400">授权子项目</div>
            <div className="flex min-w-0 flex-1 flex-wrap gap-1.5 px-3 py-2">
              {projectTags.length > 0 ? projectTags.map((tag) => (
                <span key={tag.label} className={`inline-flex items-center rounded border px-2 py-0.5 text-[11px] font-medium ${tag.colorClass}`}>
                  {tag.label}
                </span>
              )) : <span className="text-slate-400">暂无</span>}
            </div>
          </div>
          {!isCUser && (
            <div className="col-span-full flex border-b border-slate-200 dark:border-white/10">
              <div className="w-28 shrink-0 bg-slate-50 px-3 py-2.5 font-medium text-slate-600 dark:bg-white/[0.04] dark:text-zinc-400">操作权限</div>
              <div className="flex min-w-0 flex-1 flex-wrap gap-1.5 px-3 py-2">
                {canUpload && (
                  <span className="inline-flex items-center gap-1 rounded border border-emerald-200/80 bg-emerald-50 px-2 py-0.5 text-[11px] font-medium text-emerald-700 dark:border-emerald-400/25 dark:bg-emerald-500/15 dark:text-emerald-300">
                    <ShieldCheck className="h-3 w-3" />数据提报与编辑
                  </span>
                )}
                {canAudit && (
                  <span className="inline-flex items-center rounded border border-blue-200/80 bg-blue-50 px-2 py-0.5 text-[11px] font-medium text-blue-700 dark:border-blue-400/25 dark:bg-blue-500/15 dark:text-blue-300">
                    运营终审与导出
                  </span>
                )}
                {canDelete && (
                  <span className="inline-flex items-center rounded border border-rose-200/80 bg-rose-50 px-2 py-0.5 text-[11px] font-medium text-rose-700 dark:border-rose-400/25 dark:bg-rose-500/15 dark:text-rose-300">
                    异常档案清理
                  </span>
                )}
                {!canUpload && !canAudit && !canDelete && <span className="text-slate-400">仅只读与创作</span>}
              </div>
            </div>
          )}
          {user.signature && (
            <div className="col-span-full flex">
              <div className="w-28 shrink-0 bg-slate-50 px-3 py-2.5 font-medium text-slate-600 dark:bg-white/[0.04] dark:text-zinc-400">职责备注</div>
              <div className="min-w-0 flex-1 px-3 py-2.5 text-slate-800 dark:text-zinc-200">{user.signature}</div>
            </div>
          )}
        </div>
      </div>
    </div>
  );
}
