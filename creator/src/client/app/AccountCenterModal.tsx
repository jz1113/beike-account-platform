import '@client/features/settings/settingsWorkspace.css';
import { useEffect, useState } from 'react';
import { createPortal } from 'react-dom';
import { Activity, ArrowLeft, Settings2, ShieldCheck, User, X } from 'lucide-react';
import { useAuthSession } from '@client/shared/hooks/useAuthSession';
import { useModalDialog } from '@client/shared/hooks/useModalDialog';
import { useScrollLock } from '@client/shared/hooks/useSafeTimeout';
import { useToast } from '@client/shared/hooks/useToast';
import { useCreatorProfile } from '@client/features/settings/hooks/useCreatorProfile';
import UsageTab from '@client/features/settings/tabs/UsageTab';
import {
  AccountOverviewTab,
  type AccountCenterTabKey,
} from './AccountCenterTabs';
import {
  AccountProfileFormTab,
  AccountSecurityTab,
} from './AccountCenterForms';

type PrimaryTabKey = 'usage' | 'account';
type AccountSubMode = 'view' | 'profile' | 'security';

const TABS: ReadonlyArray<{ id: PrimaryTabKey; label: string; icon: typeof User }> = [
  { id: 'usage', label: '创作算力', icon: Activity },
  { id: 'account', label: '账号与安全', icon: ShieldCheck },
];

function resolveTabMapping(tab: AccountCenterTabKey): {
  primary: PrimaryTabKey;
  subMode: AccountSubMode;
} {
  if (tab === 'usage') return { primary: 'usage', subMode: 'view' };
  if (tab === 'profile') return { primary: 'account', subMode: 'profile' };
  if (tab === 'security') return { primary: 'account', subMode: 'security' };
  return { primary: 'account', subMode: 'view' };
}

export function AccountCenterModal({
  open,
  initialTab = 'usage',
  onClose,
  onOpenApiSettings,
}: {
  open: boolean;
  initialTab?: AccountCenterTabKey;
  onClose: () => void;
  onOpenApiSettings?: () => void;
}) {
  void onOpenApiSettings;
  const { authenticated, user, refresh, signOut, openAuthModal } = useAuthSession();
  const { profile } = useCreatorProfile();
  const { message: toastMsg, show: showToast } = useToast(3000);
  const [activeTab, setActiveTab] = useState<PrimaryTabKey>(() => resolveTabMapping(initialTab).primary);
  const [subMode, setSubMode] = useState<AccountSubMode>(() => resolveTabMapping(initialTab).subMode);
  const forcePasswordChange = Boolean(authenticated && user?.mustChangePwd);
  const effectiveTab: PrimaryTabKey = forcePasswordChange ? 'account' : activeTab;
  const effectiveSubMode: AccountSubMode = forcePasswordChange ? 'security' : subMode;
  const handleRequestClose = forcePasswordChange ? undefined : onClose;
  const dialogRef = useModalDialog(open, handleRequestClose);
  useScrollLock(open, 'body');

  useEffect(() => {
    if (open) {
      const mapped = resolveTabMapping(forcePasswordChange ? 'security' : initialTab);
      setActiveTab(mapped.primary);
      setSubMode(mapped.subMode);
    }
  }, [open, initialTab, forcePasswordChange]);

  if (!open || typeof document === 'undefined') return null;

  return createPortal(
    <div
      className="fixed inset-0 z-[90] flex items-center justify-center bg-slate-950/45 p-4 backdrop-blur-[2px]"
      onClick={handleRequestClose}
    >
      <div
        ref={dialogRef}
        role="dialog"
        aria-modal="true"
        aria-label="个人中心"
        tabIndex={-1}
        onClick={(e) => e.stopPropagation()}
        className="relative flex max-h-[min(86vh,760px)] w-[min(700px,calc(100vw-24px))] flex-col overflow-hidden rounded-2xl border border-slate-200/90 bg-white text-slate-900 shadow-2xl outline-none dark:border-white/10 dark:bg-[#16161a] dark:text-zinc-100"
      >
        <div className="flex items-center justify-between border-b border-slate-200/80 px-5 py-3.5 dark:border-white/10">
          <div className="flex items-center gap-2">
            <Settings2 className="h-4 w-4 text-slate-600 dark:text-zinc-300" />
            <h2 className="text-base font-semibold tracking-tight">个人中心</h2>
          </div>
          {!forcePasswordChange && (
            <button
              type="button"
              aria-label="关闭个人中心"
              onClick={onClose}
              className="flex h-7 w-7 items-center justify-center rounded-lg text-slate-500 hover:bg-slate-100 hover:text-slate-900 dark:text-zinc-400 dark:hover:bg-white/10 dark:hover:text-white"
            >
              <X className="h-4 w-4" />
            </button>
          )}
        </div>

        {toastMsg && (
          <div role="status" className="mx-5 mt-3 rounded-lg border border-emerald-200 bg-emerald-50 px-3 py-2 text-xs font-medium text-emerald-700 dark:border-emerald-400/30 dark:bg-emerald-500/15 dark:text-emerald-200">
            {toastMsg}
          </div>
        )}

        {!authenticated || !user ? (
          <div className="flex flex-col items-center justify-center gap-3 px-6 py-14 text-center">
            <p className="text-sm text-slate-600 dark:text-zinc-300">请先登录您的「贝壳AGI」账号后查看个人中心。</p>
            <button
              type="button"
              onClick={() => {
                onClose();
                openAuthModal();
              }}
              className="inline-flex h-9 items-center rounded-lg bg-[#1677ff] px-5 text-xs font-medium text-white hover:bg-[#1668dc]"
            >
              立即登录
            </button>
          </div>
        ) : (
          <div className="flex min-h-0 flex-1 flex-col overflow-hidden">
            {!forcePasswordChange && (
              <div className="shrink-0 px-5 pt-3.5">
                <div
                  role="tablist"
                  aria-label="个人中心分类"
                  className="grid grid-cols-2 gap-1 rounded-xl bg-slate-100 p-1 dark:bg-white/[0.06]"
                >
                  {TABS.map(({ id, label, icon: Icon }) => {
                    const selected = effectiveTab === id;
                    return (
                      <button
                        key={id}
                        type="button"
                        role="tab"
                        aria-selected={selected}
                        onClick={() => {
                          setActiveTab(id);
                          if (id === 'account') setSubMode('view');
                        }}
                        className={`inline-flex h-8 items-center justify-center gap-1.5 rounded-lg px-2 text-xs font-medium transition ${
                          selected
                            ? 'bg-white text-slate-900 shadow-2xs dark:bg-[#24242a] dark:text-white'
                            : 'text-slate-600 hover:text-slate-900 dark:text-zinc-400 dark:hover:text-white'
                        }`}
                      >
                        <Icon className="h-3.5 w-3.5 shrink-0" />
                        <span className="truncate">{label}</span>
                      </button>
                    );
                  })}
                </div>
              </div>
            )}

            <div className="min-h-0 flex-1 overflow-y-auto px-5 py-4">
              {effectiveTab === 'usage' && (
                <div className="settings-workspace !block">
                  <UsageTab />
                </div>
              )}
              {effectiveTab === 'account' && effectiveSubMode === 'view' && (
                <AccountOverviewTab
                  user={user}
                  localAvatar={profile.avatar}
                  onSwitchTab={(next) => {
                    if (next === 'profile') setSubMode('profile');
                    else if (next === 'security') setSubMode('security');
                    else setSubMode('view');
                  }}
                  onClose={onClose}
                />
              )}
              {effectiveTab === 'account' && effectiveSubMode === 'profile' && (
                <div className="space-y-3">
                  <button
                    type="button"
                    onClick={() => setSubMode('view')}
                    className="inline-flex h-7 items-center gap-1 rounded-md border border-slate-200 bg-white px-2.5 text-xs font-medium text-slate-700 hover:bg-slate-50 dark:border-white/15 dark:bg-white/5 dark:text-zinc-200 dark:hover:bg-white/10"
                  >
                    <ArrowLeft className="h-3.5 w-3.5" />
                    <span>返回账号概览</span>
                  </button>
                  <AccountProfileFormTab
                    user={user}
                    onSaved={async () => {
                      await refresh();
                      setSubMode('view');
                    }}
                    onCancel={() => setSubMode('view')}
                    showToast={showToast}
                  />
                </div>
              )}
              {effectiveTab === 'account' && effectiveSubMode === 'security' && (
                <div className="space-y-3">
                  {!forcePasswordChange && (
                    <button
                      type="button"
                      onClick={() => setSubMode('view')}
                      className="inline-flex h-7 items-center gap-1 rounded-md border border-slate-200 bg-white px-2.5 text-xs font-medium text-slate-700 hover:bg-slate-50 dark:border-white/15 dark:bg-white/5 dark:text-zinc-200 dark:hover:bg-white/10"
                    >
                      <ArrowLeft className="h-3.5 w-3.5" />
                      <span>返回账号概览</span>
                    </button>
                  )}
                  <AccountSecurityTab
                    user={user}
                    onPasswordChanged={async () => {
                      onClose();
                      await signOut();
                      openAuthModal();
                    }}
                    onCancel={forcePasswordChange ? undefined : () => setSubMode('view')}
                  />
                </div>
              )}
            </div>
          </div>
        )}
      </div>
    </div>,
    document.body,
  );
}
