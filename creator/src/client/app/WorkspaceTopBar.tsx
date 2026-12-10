import { resolveSessionUserKey } from '@client/shared/api/authClient';
import { Suspense, useEffect, useLayoutEffect, useRef, useState } from 'react';
import { createPortal } from 'react-dom';
import { ChevronDown, LogIn } from 'lucide-react';
import { useAuthSession } from '@client/shared/hooks/useAuthSession';
import { useAppTheme } from '@client/shared/hooks/useAppTheme';
import { useCreatorProfile } from '@client/features/settings/hooks/useCreatorProfile';
import type { AppView } from '@client/store/appView';
import { CreatorAvatar } from './CreatorDockControls';
import { lazyWithRetry } from './routes';
import { resolveAccountDisplayName, type AccountCenterTabKey } from './AccountCenterTabs';
import {
  clearUnifiedTabsStorage,
  CreatorWorkspaceTabs,
  hasInitialCreatorTabs,
} from './CreatorWorkspaceTabs';
import { UserAccountPopover } from './UserAccountPopover';

const AccountCenterModal = lazyWithRetry(async () => ({
  default: (await import('./AccountCenterModal')).AccountCenterModal,
}));
const PlatformQuotaModal = lazyWithRetry(async () => ({
  default: (await import('@client/features/settings/components/models/PlatformQuotaModal')).PlatformQuotaModal,
}));

export const OPEN_ACCOUNT_CENTER_EVENT = 'beike:open-account-center';

export function openAccountCenterModal(tab: AccountCenterTabKey = 'usage') {
  if (typeof window === 'undefined') return;
  window.dispatchEvent(new CustomEvent<{ tab: AccountCenterTabKey }>(OPEN_ACCOUNT_CENTER_EVENT, { detail: { tab } }));
}

const NOOP = () => {};

export function WorkspaceTopBar({
  currentView,
  homeMode,
  onOpenSettings,
  onNavigateHub = NOOP,
  onNavigateCanvas = NOOP,
  onNavigateSkills = NOOP,
  onNavigateAssets = NOOP,
  onOpenSession = NOOP,
  defaultMenuOpen = false,
}: {
  currentView: AppView;
  homeMode: 'generate' | 'canvas';
  onOpenSettings: (section?: string) => void;
  onNavigateHub?: () => void;
  onNavigateCanvas?: () => void;
  onNavigateSkills?: () => void;
  onNavigateAssets?: () => void;
  onOpenSession?: (id: string) => void;
  onCreateConversation?: () => void;
  /** @internal 仅供单测直接展开右上角下拉菜单检查结构 */
  defaultMenuOpen?: boolean;
}) {
  const { authenticated, ready, user, quota, openAuthModal, signOut } = useAuthSession();
  const { isDark, setTheme } = useAppTheme();
  const { profile } = useCreatorProfile();
  const [menuOpen, setMenuOpen] = useState(defaultMenuOpen);
  const [hasOpenTabs, setHasOpenTabs] = useState(() =>
    hasInitialCreatorTabs(currentView, homeMode, user, authenticated),
  );
  const [menuPos, setMenuPos] = useState<{ top: number; right: number }>({ top: 56, right: 16 });
  const [accountOpen, setAccountOpen] = useState(false);
  const [quotaModalOpen, setQuotaModalOpen] = useState(false);
  const [accountTab, setAccountTab] = useState<AccountCenterTabKey>('usage');
  const triggerRef = useRef<HTMLButtonElement>(null);
  const menuPortalRef = useRef<HTMLDivElement>(null);

  const openAccount = (tab: AccountCenterTabKey = 'usage') => {
    triggerRef.current?.focus();
    setMenuOpen(false);
    setAccountTab(tab);
    setAccountOpen(true);
  };

  useEffect(() => {
    const handleOpen = (event: Event) => {
      const detail = (event as CustomEvent<{ tab?: AccountCenterTabKey }>).detail;
      openAccount(detail?.tab || 'usage');
    };
    window.addEventListener(OPEN_ACCOUNT_CENTER_EVENT, handleOpen);
    return () => window.removeEventListener(OPEN_ACCOUNT_CENTER_EVENT, handleOpen);
  }, []);

  useLayoutEffect(() => {
    if (!menuOpen || typeof window === 'undefined') return;
    const syncPosition = () => {
      const rect = triggerRef.current?.getBoundingClientRect();
      if (!rect) return;
      setMenuPos({
        top: Math.round(rect.bottom + 8),
        right: Math.max(12, Math.round(window.innerWidth - rect.right)),
      });
    };
    syncPosition();
    window.addEventListener('resize', syncPosition);
    return () => window.removeEventListener('resize', syncPosition);
  }, [menuOpen]);

  useEffect(() => {
    if (!menuOpen) return;
    const handlePointerDown = (event: PointerEvent) => {
      const target = event.target as Node;
      if (!triggerRef.current?.contains(target) && !menuPortalRef.current?.contains(target)) {
        setMenuOpen(false);
      }
    };
    const handleKeyDown = (event: KeyboardEvent) => {
      if (event.key === 'Escape') setMenuOpen(false);
    };
    window.addEventListener('pointerdown', handlePointerDown);
    window.addEventListener('keydown', handleKeyDown);
    return () => {
      window.removeEventListener('pointerdown', handlePointerDown);
      window.removeEventListener('keydown', handleKeyDown);
    };
  }, [menuOpen]);

  const displayName = resolveAccountDisplayName(user, profile.name);
  const avatar = (authenticated && user?.avatar) || '/app_logo.png';

  const menuNode = menuOpen && authenticated && user ? (
    <UserAccountPopover
      user={user}
      quota={quota}
      displayName={displayName}
      avatar={avatar}
      isDark={isDark}
      menuRef={menuPortalRef}
      portalStyle={typeof document !== 'undefined' ? { top: `${menuPos.top}px`, right: `${menuPos.right}px` } : undefined}
      portalClassName={typeof document !== 'undefined' ? 'fixed z-[220]' : 'absolute right-0 top-[calc(100%+6px)] z-[220]'}
      onToggleTheme={() => setTheme(isDark ? 'light' : 'dark')}
      onOpenAccount={(tab) => openAccount(tab)}
      onOpenQuotaModal={() => {
        setMenuOpen(false);
        setQuotaModalOpen(true);
      }}
      onOpenSettings={(section) => onOpenSettings(section)}
      onNavigateAssets={onNavigateAssets}
      onSignOut={() => {
        setMenuOpen(false);
        clearUnifiedTabsStorage();
        void signOut();
      }}
    />
  ) : null;

  return (
    <>
      <header
        aria-label="全局顶部操作栏"
        className={`relative z-40 flex h-[var(--shell-topbar-h,52px)] shrink-0 items-center justify-between gap-3 pr-4 transition-colors duration-150 sm:pr-6 ${
          hasOpenTabs
            ? 'bg-[#eef2f6] pl-2 dark:bg-[#141519]'
            : 'bg-transparent pl-4 sm:pl-6'
        }`}
      >
        <CreatorWorkspaceTabs
          key={authenticated ? resolveSessionUserKey(user) : ''}
          currentView={currentView}
          homeMode={homeMode}
          onNavigateHub={onNavigateHub}
          onNavigateCanvas={onNavigateCanvas}
          onNavigateSkills={onNavigateSkills}
          onNavigateAssets={onNavigateAssets}
          onOpenSession={onOpenSession}
          onTabsPresenceChange={setHasOpenTabs}
        />

        <div className="flex shrink-0 items-center gap-2">
          {authenticated && user ? (
            <div className="relative">
              <button
                ref={triggerRef}
                type="button"
                aria-label={displayName}
                aria-expanded={menuOpen}
                aria-haspopup="menu"
                onClick={() => setMenuOpen((prev) => !prev)}
                className="inline-flex h-9 items-center gap-2.5 rounded-full pl-1.5 pr-2.5 text-[14px] xl:text-[14.5px] font-medium text-slate-800 transition hover:bg-black/[0.05] dark:text-zinc-100 dark:hover:bg-white/[0.08]"
              >
                <CreatorAvatar name={displayName} avatar={avatar} size="dock" />
                <span className="hidden max-w-[128px] truncate sm:inline">{displayName}</span>
                <ChevronDown className="h-3.5 w-3.5 text-slate-400" aria-hidden="true" />
              </button>
              {typeof document === 'undefined' ? menuNode : null}
            </div>
          ) : ready ? (
            <button
              type="button"
              onClick={() => openAuthModal()}
              className="inline-flex h-9 items-center gap-1.5 rounded-full bg-slate-900 px-3.5 text-[14px] font-medium text-white hover:bg-slate-800 dark:bg-white dark:text-slate-900 dark:hover:bg-zinc-200"
            >
              <LogIn className="h-4 w-4" />
              <span>登录</span>
            </button>
          ) : null}
        </div>
      </header>

      {typeof document !== 'undefined' && menuNode ? createPortal(menuNode, document.body) : null}

      <Suspense fallback={null}>
        {accountOpen && !user?.mustChangePwd && <AccountCenterModal
          open
          initialTab={accountTab === 'usage' && user?.yuntuEnabled === false ? 'account' : accountTab}
          onClose={() => setAccountOpen(false)}
          onOpenApiSettings={() => onOpenSettings('api')}
        />}
        {quotaModalOpen && <PlatformQuotaModal open onClose={() => setQuotaModalOpen(false)} />}
      </Suspense>
    </>
  );
}
