import { useEffect, useRef, useState, type ReactNode } from 'react';
import { createPortal } from 'react-dom';
import { type AuthUserSummary } from '@client/shared/api/authClient';
import { useAuthSession } from '@client/shared/hooks/useAuthSession';
import type { AppView } from '@client/store/appView';
import { useAppTheme } from '@client/shared/hooks/useAppTheme';
import { useMediaQuery } from '@client/shared/hooks/useMediaQuery';
import { useModalDialog } from '@client/shared/hooks/useModalDialog';
import { useToast } from '@client/shared/hooks/useToast';
import { useI18n } from '@client/shared/i18n';
import { SidebarTooltip } from './CreatorDockControls';
import { ManageSidebarSection } from './ManageSidebarSection';
import { SidebarHistory } from './SidebarHistory';
import {
  AdminShieldIcon,
  AgiCpuIcon,
  ApiPlugIcon,
  AssetsFolderIcon,
  BrandShellMark,
  BrandSquareBadge,
  CanvasNodesIcon,
  ChatSessionIcon,
  CreateStarIcon,
  JdGraphicBadgeIcon,
  JdVideoBadgeIcon,
  MeituanNovelBadgeIcon,
  RulesSlidersIcon,
  SidebarToggleIcon,
  SkillWandIcon,
  SupplierBuildingIcon,
  WorkplaceGridIcon,
} from './UnifiedSidebarIcons';

const SIDEBAR_COLLAPSED_KEY = 'beike.sidebar.collapsed';

export interface ManageShortcutItem {
  key: string;
  label: string;
  path: string;
  icon: ReactNode;
  children?: ManageShortcutItem[];
}

export function buildManageShortcuts(user: AuthUserSummary | null): ManageShortcutItem[] {
  if (!user || !user.canAccessManage || user.accountType === 'c_user') return [];
  const role = user.role || '';
  const isAdmin = role === 'admin';
  const bizLine = user.bizLine || '';
  const orgId = Number(user.orgId || 0);
  const isSupplier = !isAdmin && (Boolean(user.isSupplier) || bizLine === 'quark_supplier' || orgId > 1);
  const allowed = Array.isArray(user.allowedProjects) ? user.allowedProjects : [];
  const hasProject = (key: string) => {
    if (isAdmin) return true;
    if (allowed.length > 0) return allowed.includes(key);
    return bizLine === key || (key === 'quark_account' && bizLine === 'quark_supplier');
  };

  const canViewAli = isAdmin || hasProject('quark_account') || bizLine === 'quark_supplier';
  const canViewMeituan = isAdmin || hasProject('meituan_novel');
  const canViewJdGraphic = isAdmin || hasProject('jd_graphic');
  const canViewJdVideo = isAdmin || hasProject('jd_video');
  const canViewJd = canViewJdGraphic || canViewJdVideo;
  const canViewSuppliers = isAdmin || (!isSupplier && ['biz_lead', 'biz_auditor'].includes(role)) || (isSupplier && role === 'biz_lead' && orgId > 1);
  const canViewRules = isAdmin || (!isSupplier && ['biz_lead', 'biz_auditor'].includes(role));
  const canViewDataCenter = isAdmin || (!isSupplier && role === 'biz_lead');
  const iconClass = 'h-[var(--shell-nav-icon,20px)] w-[var(--shell-nav-icon,20px)]';
  const subIconClass = 'h-[18px] w-[18px]';

  const items: ManageShortcutItem[] = [
    { key: 'workplace', label: '工作台', path: '/manage/', icon: <WorkplaceGridIcon className={iconClass} /> },
  ];
  if (canViewAli) {
    items.push({
      key: 'ali',
      label: '阿里业务',
      path: '/manage/quark/accounts',
      icon: <BrandSquareBadge><img src="/brands/alibaba.svg" alt="" className="h-full w-full rounded-[4px] object-contain" /></BrandSquareBadge>,
      children: [
        {
          key: 'quark_account',
          label: '夸克引入',
          path: '/manage/quark/accounts',
          icon: <BrandSquareBadge><img src="/brands/quark.png" alt="" className="h-full w-full rounded-[4px] object-contain" /></BrandSquareBadge>,
        },
      ],
    });
  }
  if (canViewJd) {
    const jdChildren: ManageShortcutItem[] = [];
    if (canViewJdGraphic) jdChildren.push({ key: 'jd_graphic', label: '京东图文', path: '/manage/jd/graphic', icon: <JdGraphicBadgeIcon className={subIconClass} /> });
    if (canViewJdVideo) jdChildren.push({ key: 'jd_video', label: '京东视频', path: '/manage/jd/video', icon: <JdVideoBadgeIcon className={subIconClass} /> });
    items.push({
      key: 'jd',
      label: '京东业务',
      path: canViewJdGraphic ? '/manage/jd/graphic' : '/manage/jd/video',
      icon: <BrandSquareBadge><img src="/brands/jd.png" alt="" className="h-full w-full rounded-[4px] object-contain" /></BrandSquareBadge>,
      children: jdChildren,
    });
  }
  if (canViewMeituan) {
    items.push({
      key: 'meituan',
      label: '美团业务',
      path: '/manage/novel/books',
      icon: <BrandSquareBadge><img src="/brands/meituan.svg" alt="" className="h-full w-full rounded-[4px] object-contain" /></BrandSquareBadge>,
      children: [
        {
          key: 'meituan_novel',
          label: '美团小说',
          path: '/manage/novel/books',
          icon: <MeituanNovelBadgeIcon className={subIconClass} />,
        },
      ],
    });
  }
  if (canViewSuppliers) items.push({ key: 'suppliers', label: isSupplier ? '团队管理' : '供应商管理', path: '/manage/suppliers/orgs', icon: <SupplierBuildingIcon className={subIconClass} /> });
  if (canViewRules) items.push({ key: 'rules', label: '业务规则', path: '/manage/rules/config', icon: <RulesSlidersIcon className={subIconClass} /> });
  if (canViewDataCenter) items.push({ key: 'datacenter', label: 'AGI中心', path: '/manage/datacenter/skills', icon: <AgiCpuIcon className={subIconClass} /> });
  if (isAdmin) {
    items.push({ key: 'tech', label: 'AI接口', path: '/manage/ai/channels', icon: <ApiPlugIcon className={subIconClass} /> });
    items.push({ key: 'platform', label: '平台接口', path: '/manage/tech/platform', icon: <ApiPlugIcon className={subIconClass} /> });
    items.push({ key: 'admin', label: '系统管理', path: '/manage/admin/users', icon: <AdminShieldIcon className={subIconClass} /> });
  }
  return items;
}

interface Props {
  currentView: AppView;
  onNavigateHub: () => void;
  onNavigateAssets: () => void;
  onNavigateCanvas: () => void;
  canvasHomeActive: boolean;
  onNavigateSkills: () => void;
  onOpenSettings: () => void;
  onOpenSession: (id: string) => void;
  onCreateConversation: () => void;
}

function readCollapsed() {
  if (typeof window === 'undefined') return false;
  try {
    const raw = window.localStorage.getItem(SIDEBAR_COLLAPSED_KEY);
    return raw === '1' || raw === 'true';
  } catch {
    return false;
  }
}

function NavItem({
  label,
  active,
  onClick,
  icon,
  showLabel,
}: {
  label: string;
  active: boolean;
  onClick: (event: React.MouseEvent<HTMLButtonElement>) => void;
  icon: ReactNode;
  showLabel: boolean;
}) {
  return (
    <button
      type="button"
      onClick={onClick}
      aria-label={label}
      aria-current={active ? 'page' : undefined}
      className={`group relative flex h-10 w-10 shrink-0 items-center justify-center rounded-xl transition-colors duration-100 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-slate-950/25 ${
        showLabel
          ? 'md:h-[var(--shell-nav-h,39px)] md:w-full md:justify-start md:gap-[11px] md:rounded-[10px] md:px-[12px]'
          : ''
      } ${
        active
          ? 'bg-[#eff6ff] font-semibold text-[#1d4ed8] dark:bg-white/[0.1] dark:text-white'
          : 'text-slate-700 hover:bg-black/[0.04] dark:text-zinc-200 dark:hover:bg-white/[0.06]'
      }`}
    >
      {active && showLabel && (
        <span aria-hidden="true" className="hidden md:block absolute left-0 top-[7px] bottom-[7px] w-[3px] rounded-full bg-[#1d4ed8] dark:bg-blue-400" />
      )}
      <span className={`grid shrink-0 place-items-center ${showLabel ? 'h-5 w-5 md:h-[var(--shell-nav-icon,20px)] md:w-[var(--shell-nav-icon,20px)]' : 'h-5 w-5'}`}>{icon}</span>
      {showLabel && (
        <span className={`hidden min-w-0 flex-1 truncate text-left text-[length:var(--shell-nav-font,14.5px)] leading-[22px] md:inline ${active ? 'font-semibold' : 'font-medium'}`}>
          {label}
        </span>
      )}
      <SidebarTooltip desktopHidden={showLabel}>{label}</SidebarTooltip>
    </button>
  );
}

export default function AppSidebar({
  currentView,
  onNavigateHub,
  onNavigateAssets,
  onNavigateCanvas,
  canvasHomeActive,
  onNavigateSkills,
  onOpenSettings,
  onOpenSession,
  onCreateConversation,
}: Props) {
  void onOpenSettings;
  const [collapsed, setCollapsed] = useState(readCollapsed);
  const [logoHover, setLogoHover] = useState(false);
  const [collapsedHistoryOpen, setCollapsedHistoryOpen] = useState(false);
  const [historyPos, setHistoryPos] = useState<{ left: number; top: number }>({ left: 74, top: 80 });
  const collapsedHistoryBtnRef = useRef<HTMLButtonElement>(null);
  const desktop = useMediaQuery('(min-width: 768px)');
  const compactHistory = collapsed || !desktop;
  const collapsedHistoryPopoverRef = useModalDialog(collapsedHistoryOpen && compactHistory, () => setCollapsedHistoryOpen(false), { escapeCapture: false });
  const { message: toastMsg } = useToast(2500);
  const { backgroundStyle = 'clean' } = useAppTheme();
  const hasDynamicBg = backgroundStyle !== 'clean';
  const { t } = useI18n();
  const { authenticated, user } = useAuthSession();
  const manageShortcuts = authenticated ? buildManageShortcuts(user) : [];
  const showLabel = !collapsed && desktop;
  const showExpandOnLogo = collapsed && logoHover;

  useEffect(() => {
    if (!compactHistory) setCollapsedHistoryOpen(false);
  }, [compactHistory]);

  useEffect(() => {
    if (!collapsedHistoryOpen || typeof window === 'undefined') return;
    const syncPosition = () => {
      const rect = collapsedHistoryBtnRef.current?.getBoundingClientRect();
      if (!rect) return;
      const estimatedHeight = 420;
      const top = Math.max(12, Math.min(rect.top - 120, window.innerHeight - estimatedHeight - 12));
      setHistoryPos({ left: Math.round(rect.right + 10), top: Math.round(top) });
    };
    const handlePointerDown = (event: PointerEvent) => {
      const target = event.target as Node;
      if (
        !collapsedHistoryBtnRef.current?.contains(target) &&
        !collapsedHistoryPopoverRef.current?.contains(target) &&
        !(target instanceof Element && target.closest('[data-history-overlay]'))
      ) {
        setCollapsedHistoryOpen(false);
      }
    };
    syncPosition();
    window.addEventListener('resize', syncPosition);
    window.addEventListener('pointerdown', handlePointerDown);
    return () => {
      window.removeEventListener('resize', syncPosition);
      window.removeEventListener('pointerdown', handlePointerDown);
    };
  }, [collapsedHistoryOpen, collapsedHistoryPopoverRef]);

  const toggleCollapsed = () => {
    setCollapsed((current) => {
      const next = !current;
      try {
        window.localStorage.setItem(SIDEBAR_COLLAPSED_KEY, next ? '1' : '0');
      } catch {
        /* 记住失败时仍切换当前这次 */
      }
      return next;
    });
  };

  const createActive = currentView === 'home' && !canvasHomeActive;

  return (
    <aside
      className={`relative z-20 flex h-full w-13 flex-shrink-0 cursor-default select-none flex-col items-center overflow-visible px-1.5 py-3 antialiased transition-[width,background-color] duration-200 ${
        hasDynamicBg
          ? 'border-r border-slate-900/[0.14] bg-transparent dark:border-white/[0.16]'
          : 'border-r border-slate-200/85 bg-white dark:border-white/[0.1] dark:bg-[#16161a]'
      } ${
        collapsed
          ? 'md:w-[64px] md:px-[8px] md:pt-0 md:pb-[12px]'
          : 'md:w-[var(--shell-sidebar-w,240px)] md:items-stretch md:px-[12px] md:pt-0 md:pb-[12px]'
      }`}
    >
      <div className={`flex w-full shrink-0 items-center justify-center ${collapsed ? 'md:h-[var(--shell-topbar-h,52px)]' : 'md:h-[var(--shell-topbar-h,52px)] md:justify-between md:gap-2 md:px-[8px]'}`}>
        <button
          type="button"
          onMouseEnter={() => {
            if (window.matchMedia('(min-width: 768px)').matches) setLogoHover(true);
          }}
          onMouseLeave={() => setLogoHover(false)}
          onClick={() => {
            if (collapsed && desktop) toggleCollapsed();
            else onNavigateHub();
          }}
          aria-label={t(collapsed && desktop ? 'sidebar.expand' : 'sidebar.home')}
          className={`group flex h-10 w-10 items-center justify-center gap-2 rounded-xl focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-slate-950/25 ${
            collapsed ? '' : 'md:h-[42px] md:min-w-0 md:flex-1 md:justify-start md:gap-[9px]'
          }`}
        >
          {showExpandOnLogo ? (
            <span className="hidden h-8 w-8 items-center justify-center rounded-lg text-slate-500 dark:text-white/60 md:flex">
              <SidebarToggleIcon className="h-[18px] w-[18px]" />
            </span>
          ) : null}
          <BrandShellMark
            className={`shrink-0 drop-shadow-[0_2px_8px_rgba(239,68,68,0.22)] ${showLabel ? 'h-7 w-7 md:h-[28px] md:w-[28px]' : 'h-8 w-8'} ${showExpandOnLogo ? 'md:hidden' : ''}`}
          />
          {showLabel && <span className="hidden truncate text-[length:var(--shell-brand-font,17px)] font-bold tracking-tight text-slate-950 dark:text-white md:inline">{t('app.brand')}</span>}
        </button>
        {!collapsed && (
          <button
            type="button"
            onClick={toggleCollapsed}
            aria-label={t('sidebar.collapse')}
            aria-expanded
            className="hidden h-[30px] w-[30px] shrink-0 items-center justify-center rounded-[7px] text-slate-400 hover:bg-black/[0.05] hover:text-slate-900 dark:text-white/60 dark:hover:bg-white/[0.08] dark:hover:text-white focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-slate-950/25 md:flex"
          >
            <SidebarToggleIcon className="h-[17px] w-[17px]" />
          </button>
        )}
      </div>

      <div className="mt-1.5 flex min-h-0 w-full flex-1 flex-col gap-3 overflow-y-auto overflow-x-visible pr-0.5">
        <nav className={`flex w-full flex-col items-center gap-1 ${collapsed ? '' : 'md:items-stretch md:gap-[3px]'}`} aria-label={t('sidebar.navigation')}>
          {manageShortcuts.length > 0 && showLabel && (
            <div className="px-3 pt-[5px] pb-[3px] text-xs font-semibold leading-[18px] text-slate-600 dark:text-zinc-400">创作空间</div>
          )}
          <NavItem
            label={t('sidebar.create')}
            active={createActive}
            onClick={onNavigateHub}
            showLabel={showLabel}
            icon={<CreateStarIcon active={createActive} className="h-[var(--shell-nav-icon,20px)] w-[var(--shell-nav-icon,20px)]" />}
          />
          <NavItem
            label={t('assets.canvas')}
            active={canvasHomeActive || currentView === 'canvas'}
            onClick={onNavigateCanvas}
            showLabel={showLabel}
            icon={<CanvasNodesIcon className="h-[var(--shell-nav-icon,20px)] w-[var(--shell-nav-icon,20px)]" />}
          />
          <NavItem
            label={t('sidebar.skills')}
            active={currentView === 'skills'}
            onClick={onNavigateSkills}
            showLabel={showLabel}
            icon={<SkillWandIcon className="h-[var(--shell-nav-icon,20px)] w-[var(--shell-nav-icon,20px)]" />}
          />
          <NavItem
            label={t('assets.materialLibrary')}
            active={currentView === 'assets' || currentView === 'asset_library'}
            onClick={onNavigateAssets}
            showLabel={showLabel}
            icon={<AssetsFolderIcon className="h-[var(--shell-nav-icon,20px)] w-[var(--shell-nav-icon,20px)]" />}
          />

          <ManageSidebarSection items={manageShortcuts} collapsed={collapsed} showLabel={showLabel} />
        </nav>

        {!compactHistory && authenticated && (
          <div className="mt-2 w-full">
            <SidebarHistory
              currentView={currentView}
              onOpenSession={onOpenSession}
              onCreateConversation={onCreateConversation}
            />
          </div>
        )}
      </div>

      {compactHistory && authenticated && (
        <div className="mt-2 flex w-full shrink-0 justify-center">
          <button
            ref={collapsedHistoryBtnRef}
            type="button"
            aria-label={t('sidebar.history.heading')}
            aria-expanded={collapsedHistoryOpen}
            onClick={() => setCollapsedHistoryOpen((prev) => !prev)}
            className={`group relative flex h-10 w-10 shrink-0 items-center justify-center rounded-xl transition-colors duration-100 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-slate-950/25 ${
              currentView === 'generate' || collapsedHistoryOpen
                ? 'bg-[#eff6ff] text-[#1d4ed8] dark:bg-white/[0.1] dark:text-white'
                : 'text-slate-700 hover:bg-black/[0.04] dark:text-zinc-200 dark:hover:bg-white/[0.06]'
            }`}
          >
            <ChatSessionIcon className="h-[20px] w-[20px]" />
            <SidebarTooltip desktopHidden={false}>{t('sidebar.history.heading')}</SidebarTooltip>
          </button>
        </div>
      )}

      {compactHistory && collapsedHistoryOpen && typeof document !== 'undefined' &&
        createPortal(
          <div
            ref={collapsedHistoryPopoverRef}
            role="dialog"
            aria-label={t('sidebar.history.heading')}
            style={{ left: `${historyPos.left}px`, top: `${historyPos.top}px` }}
            className="fixed z-[230] flex max-h-[min(70vh,440px)] w-[min(272px,calc(100vw-76px))] flex-col overflow-y-auto rounded-2xl border border-slate-200/90 bg-white p-2.5 shadow-xl dark:border-white/12 dark:bg-[#1e1e24]"
          >
            <SidebarHistory
              currentView={currentView}
              onOpenSession={(id) => {
                setCollapsedHistoryOpen(false);
                onOpenSession(id);
              }}
              onCreateConversation={() => {
                setCollapsedHistoryOpen(false);
                onCreateConversation();
              }}
            />
          </div>,
          document.body,
        )}

      {toastMsg && (
        <div
          role="status"
          aria-live="polite"
          className="fixed top-5 left-1/2 -translate-x-1/2 z-[100] px-4 py-2 rounded-xl bg-slate-900/90 backdrop-blur text-white text-xs font-semibold shadow-xl flex items-center gap-2 border border-slate-700/80 pointer-events-none animate-fade-in"
        >
          <span>{toastMsg}</span>
        </div>
      )}
    </aside>
  );
}
