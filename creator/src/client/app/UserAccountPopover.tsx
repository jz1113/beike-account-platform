import { useEffect, useRef, useState } from 'react';
import { Check, ChevronRight, Copy, LogOut, Moon, Sun } from 'lucide-react';
import type { AuthKeyQuotaSummary, AuthUserSummary } from '@client/shared/api/authClient';
import { CreatorAvatar, formatDockPoints } from './CreatorDockControls';
import type { AccountCenterTabKey } from './AccountCenterTabs';

interface UserAccountPopoverProps {
  user: AuthUserSummary;
  quota: AuthKeyQuotaSummary | null;
  displayName: string;
  avatar: string;
  isDark: boolean;
  menuRef: React.RefObject<HTMLDivElement | null>;
  portalStyle?: React.CSSProperties;
  portalClassName: string;
  onToggleTheme: () => void;
  onOpenAccount: (tab: AccountCenterTabKey) => void;
  onOpenQuotaModal: () => void;
  onOpenSettings?: (section?: string) => void;
  onNavigateAssets?: () => void;
  onSignOut: () => void;
}

const COMPACT_ROLE_LABEL: Record<string, string> = {
  admin: '超级管理员',
  biz_lead: '业务负责人',
  biz_auditor: '审核运营',
  biz_uploader: '提报专员',
  c_user: '创作者',
};

function resolveCompactRole(user: AuthUserSummary): string {
  if (user.isSupplier && !COMPACT_ROLE_LABEL[user.role || '']) return '合作供应商';
  return COMPACT_ROLE_LABEL[user.role || ''] || (user.isSupplier ? '合作供应商' : '平台成员');
}

function resolveUidText(user: AuthUserSummary): string {
  if (user.aigcUserId && Number(user.aigcUserId) > 0) return String(user.aigcUserId);
  return String(user.id || '').replace(/^ent_(?:u_)?/, '') || '-';
}

export function UserAccountPopover({
  user,
  quota,
  displayName,
  avatar,
  isDark,
  menuRef,
  portalStyle,
  portalClassName,
  onToggleTheme,
  onOpenAccount,
  onOpenQuotaModal,
  onOpenSettings,
  onNavigateAssets,
  onSignOut,
}: UserAccountPopoverProps) {
  void onOpenSettings;
  void onNavigateAssets;
  const [copiedUid, setCopiedUid] = useState(false);
  const copyTimerRef = useRef<number | null>(null);

  useEffect(() => {
    return () => {
      if (copyTimerRef.current !== null) {
        window.clearTimeout(copyTimerRef.current);
      }
    };
  }, []);

  const uidText = resolveUidText(user);
  const hasActiveKey = Boolean(quota?.hasActiveKey);
  const isEnterpriseManaged = Boolean(user.enterpriseMode && user.accountType !== 'c_user');
  const pointsText = hasActiveKey
    ? `${formatDockPoints(quota?.pointsAvailable ?? 0)} 积分`
    : user.enterpriseMode
      ? '待分配'
      : '未绑定';
  const hasRealCardPrefix = Boolean(quota?.keyPrefix && !quota.keyPrefix.startsWith('ent_'));
  const quotaHint = hasActiveKey
    ? isEnterpriseManaged || !hasRealCardPrefix
      ? '企业统配算力 · 实时结算'
      : `卡密 ${quota?.keyPrefix}`
    : isEnterpriseManaged
      ? '等待管理员分配算力'
      : '兑换算力卡后即可使用全平台模型';

  const handleCopyUid = () => {
    if (!uidText || uidText === '-') return;
    if (typeof navigator !== 'undefined' && navigator.clipboard?.writeText) {
      void navigator.clipboard.writeText(uidText).catch(() => {});
    }
    setCopiedUid(true);
    if (copyTimerRef.current !== null) {
      window.clearTimeout(copyTimerRef.current);
    }
    copyTimerRef.current = window.setTimeout(() => {
      copyTimerRef.current = null;
      setCopiedUid(false);
    }, 1600);
  };

  const rowClass =
    'flex w-full items-center justify-between gap-2.5 rounded-[11px] px-2.5 py-2.5 text-left text-[14px] font-medium text-slate-700 transition-colors hover:bg-slate-100/90 hover:text-slate-950 dark:text-zinc-200 dark:hover:bg-white/[0.07] dark:hover:text-white cursor-pointer';

  return (
    <div
      ref={menuRef}
      role="menu"
      aria-label="账号快捷菜单"
      style={portalStyle}
      className={`${portalClassName} w-[348px] max-w-[calc(100vw-24px)] xl:w-[364px] rounded-[20px] border border-slate-200/90 bg-white p-[15px] text-slate-900 shadow-[0_20px_50px_-12px_rgba(15,23,42,0.18)] dark:border-white/[0.1] dark:bg-[#1f2024] dark:text-zinc-100 dark:shadow-[0_24px_60px_-12px_rgba(0,0,0,0.72)]`}
    >
      {/* 顶部身份区：第一行 昵称 + 角色徽章，第二行 独立单行 UID 复制，右侧 个人中心 */}
      <div className="flex items-center justify-between gap-3 px-1 pt-0.5 pb-3.5">
        <div className="flex min-w-0 flex-1 items-center gap-3">
          <CreatorAvatar name={displayName} avatar={avatar} size="lg" />
          <div className="min-w-0 flex-1">
            <div className="flex items-center gap-2">
              <span className="truncate text-[16px] font-semibold leading-snug text-slate-950 dark:text-white">
                {displayName}
              </span>
              <span className="inline-flex shrink-0 items-center whitespace-nowrap rounded-md bg-blue-50 px-2 py-0.5 text-[11.5px] font-medium leading-4 text-blue-700 dark:bg-blue-500/15 dark:text-blue-300">
                {resolveCompactRole(user)}
              </span>
            </div>
            <div className="mt-1 flex items-center">
              <button
                type="button"
                onClick={handleCopyUid}
                title="点击复制 UID"
                className="inline-flex max-w-full items-center gap-1.5 whitespace-nowrap rounded-md px-1.5 py-0.5 -ml-1.5 text-[12.5px] text-slate-500 transition-colors hover:bg-slate-100 hover:text-slate-800 dark:text-zinc-400 dark:hover:bg-white/[0.08] dark:hover:text-zinc-200 cursor-pointer"
              >
                <span className="tabular-nums">UID {uidText}</span>
                {copiedUid ? (
                  <Check className="h-3.5 w-3.5 shrink-0 text-emerald-500" />
                ) : (
                  <Copy className="h-3.5 w-3.5 shrink-0 opacity-70" />
                )}
              </button>
            </div>
          </div>
        </div>
        <button
          type="button"
          onClick={() => onOpenAccount('overview')}
          className="inline-flex shrink-0 self-center items-center gap-0.5 whitespace-nowrap rounded-lg px-2 py-1.5 text-[13px] font-medium text-slate-500 transition-colors hover:bg-slate-100 hover:text-slate-900 dark:text-zinc-400 dark:hover:bg-white/[0.08] dark:hover:text-white cursor-pointer"
        >
          <span>个人中心</span>
          <ChevronRight className="h-3.5 w-3.5" />
        </button>
      </div>

      {/* 中部算力高亮内嵌卡片 */}
      <div className="mb-2.5 rounded-[14px] border border-slate-200/70 bg-slate-100/80 p-3.5 dark:border-white/[0.06] dark:bg-white/[0.055]">
        <div className="flex items-baseline gap-2">
          <span className="text-[13.5px] font-medium text-slate-600 dark:text-zinc-300">创作算力</span>
          <span className="text-[16.5px] font-bold tabular-nums text-slate-950 dark:text-white">
            {pointsText}
          </span>
        </div>
        <div className="mt-2.5 flex items-center justify-between gap-2">
          <span className="min-w-0 truncate text-[12.5px] text-slate-500 dark:text-zinc-400">
            {quotaHint}
          </span>
          {!isEnterpriseManaged ? (
            <button
              type="button"
              onClick={() => onOpenAccount('usage')}
              className="inline-flex h-8 shrink-0 items-center rounded-[10px] bg-slate-900 px-3 text-[13px] font-semibold text-white shadow-xs transition hover:bg-slate-800 dark:bg-white dark:text-slate-950 dark:hover:bg-zinc-200 cursor-pointer"
            >
              {hasActiveKey ? '更换算力卡' : '兑换算力卡'}
            </button>
          ) : (
            <button
              type="button"
              onClick={onOpenQuotaModal}
              className="inline-flex h-8 shrink-0 items-center rounded-[10px] bg-slate-900 px-3 text-[13px] font-semibold text-white shadow-xs transition hover:bg-slate-800 dark:bg-white dark:text-slate-950 dark:hover:bg-zinc-200 cursor-pointer"
            >
              调用明细
            </button>
          )}
        </div>
      </div>

      {/* 极简底部操作区：深浅模式 + 退出登录 */}
      <button
        type="button"
        role="menuitem"
        aria-label={isDark ? '切换为浅色模式' : '切换为深色模式'}
        onClick={onToggleTheme}
        className={rowClass}
      >
        <span className="inline-flex items-center gap-2.5">
          {isDark ? (
            <Sun className="h-[17px] w-[17px] shrink-0 text-amber-500" />
          ) : (
            <Moon className="h-[17px] w-[17px] shrink-0 text-slate-500 dark:text-zinc-400" />
          )}
          <span>{isDark ? '切换为浅色模式' : '切换为深色模式'}</span>
        </span>
        <span className="inline-flex items-center gap-1 text-[12px] text-slate-400 dark:text-zinc-500">
          <span>{isDark ? '深色' : '浅色'}</span>
          <ChevronRight className="h-4 w-4" />
        </span>
      </button>

      <div className="my-1.5 h-px bg-slate-200/80 dark:bg-white/[0.08]" />

      <button
        type="button"
        role="menuitem"
        onClick={onSignOut}
        className="flex w-full items-center gap-2.5 rounded-[11px] px-2.5 py-2 text-left text-[14px] font-medium text-rose-600 transition-colors hover:bg-rose-50 dark:text-rose-400 dark:hover:bg-rose-500/12 cursor-pointer"
      >
        <LogOut className="h-[17px] w-[17px] shrink-0" />
        <span>退出登录</span>
      </button>
    </div>
  );
}
