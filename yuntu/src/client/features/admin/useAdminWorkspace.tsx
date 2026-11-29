import type {
  AdminAuthPolicyDTO,
  AdminIdentity,
  AdminLogRow,
  AdminOverviewData,
  AdminUserRow,
  AdminUsersStats,
  ModelPricingMatrixItem,
  PlatformKeyRecord,
  PricingSetting,
  RelayChannelRecord,
  SMTPConfigDTO,
} from '@shared/contracts/admin';
import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { KeyRound, LayoutDashboard, LayoutGrid, Network, ScrollText, Settings, Users } from 'lucide-react';
import { refreshPlatformRelayCatalog } from '@client/shared/hooks/useAuthSession';
import {
  type AdminLogsQueryFilters,
  fetchAdminAuthPolicy,
  fetchAdminChannels,
  fetchAdminKeys,
  fetchAdminLogsPage,
  fetchAdminMe,
  fetchAdminOverview,
  fetchAdminPricing,
  fetchAdminSMTP,
  logoutAdmin,
} from './api/adminClient';
import { fetchAdminUsers } from './api/adminUsersClient';
import { type AdminSettingsSectionId } from './components/AdminSettingsPanel';
import { isMainstreamPricingModel } from './model/pricingCatalogOrder';

type AdminTabId =
  | 'overview'
  | 'channels'
  | 'plaza'
  | 'logs'
  | 'keys'
  | 'users'
  | 'settings';

interface NavEntry {
  id: AdminTabId;
  label: string;
  keywords: string;
  icon: typeof LayoutDashboard;
}

interface NavGroup {
  title: string;
  items: NavEntry[];
}

export const NAV_GROUPS: NavGroup[] = [
  {
    title: '总览',
    items: [
      { id: 'overview', label: '仪表盘', keywords: 'overview dashboard 仪表盘 概览 统计 毛利', icon: LayoutDashboard },
    ],
  },
  {
    title: '算力与模型',
    items: [
      { id: 'channels', label: '算力渠道', keywords: 'channels 算力渠道 探活 绑定 协议', icon: Network },
      { id: 'plaza', label: '模型广场', keywords: 'plaza pricing models 模型广场 模型定价 渠道 积分 成本 毛利 调价', icon: LayoutGrid },
    ],
  },
  {
    title: '密钥与日志',
    items: [
      { id: 'keys', label: 'API 密钥签发', keywords: 'keys api 密钥签发 续费', icon: KeyRound },
      { id: 'users', label: '用户管理', keywords: 'users 用户管理 创作者 额度', icon: Users },
      { id: 'logs', label: 'API 调用日志', keywords: 'logs api 调用日志 流水 对账 预扣', icon: ScrollText },
    ],
  },
  {
    title: '系统设置',
    items: [
      { id: 'settings', label: '系统设置', keywords: 'settings smtp account 系统设置 个人中心 账号 安全 改密 邮箱 注册策略 汇率', icon: Settings },
    ],
  },
];

const ALL_NAV_ITEMS = NAV_GROUPS.flatMap((g) => g.items.map((item) => ({ ...item, groupTitle: g.title })));

export function resolveAdminSettingsSectionFromPath(pathname?: string): AdminSettingsSectionId {
  const rawPath = pathname ?? (typeof window !== 'undefined' ? window.location.pathname : '');
  const parts = rawPath.replace(/^\/admin\/?/, '').split('/').filter(Boolean);
  const sub = parts[0];
  const nested = parts[1];
  if (sub === 'smtp' || (sub === 'settings' && nested === 'smtp')) return 'smtp';
  if (sub === 'policy' || (sub === 'settings' && nested === 'policy')) return 'policy';
  if (sub === 'settings' && nested === 'pricing') return 'pricing';
  if (sub === 'account' || (sub === 'settings' && nested === 'account')) return 'account';
  return 'account';
}

export function resolveAdminTabFromPath(pathname?: string): AdminTabId {
  const rawPath = pathname ?? (typeof window !== 'undefined' ? window.location.pathname : '');
  const sub = rawPath.replace(/^\/admin\/?/, '').split('/')[0];
  switch (sub) {
    case 'channels':
    case 'plaza':
    case 'logs':
    case 'keys':
    case 'users':
      return sub;
    case 'settings':
    case 'smtp':
    case 'account':
    case 'policy':
      return 'settings';
    case 'pricing':
      return 'plaza';
    default:
      return 'overview';
  }
}

export type AdminWorkspaceViewProps = { onExitToApp: () => void };

export function useAdminWorkspace({ onExitToApp }: { onExitToApp: () => void }) {
  const isEmbeddedManage =
    typeof window !== 'undefined' &&
    new URLSearchParams(window.location.search).get('embed') === 'manage';

  const [checkingAuth, setCheckingAuth] = useState(true);
  const [admin, setAdmin] = useState<AdminIdentity | null>(null);
  const [passwordConfigured, setPasswordConfigured] = useState(true);
  const [activeTab, setActiveTab] = useState<AdminTabId>(() => resolveAdminTabFromPath());
  const [settingsSection, setSettingsSection] = useState<AdminSettingsSectionId>(() =>
    resolveAdminSettingsSectionFromPath(),
  );

  const [sidebarCollapsed, setSidebarCollapsed] = useState(false);
  const [mobileNavOpen, setMobileNavOpen] = useState(false);
  const [menuOpen, setMenuOpen] = useState(false);
  const [commandOpen, setCommandOpen] = useState(false);
  const [commandQuery, setCommandQuery] = useState('');
  const menuRef = useRef<HTMLDivElement | null>(null);

  const [range, setRange] = useState<'24h' | '7d' | '14d' | '30d'>('7d');
  const [overview, setOverview] = useState<AdminOverviewData | null>(null);
  const [channels, setChannels] = useState<RelayChannelRecord[]>([]);
  const [pricingSetting, setPricingSetting] = useState<PricingSetting | null>(null);
  const [pricingModels, setPricingModels] = useState<ModelPricingMatrixItem[]>([]);
  const [keys, setKeys] = useState<PlatformKeyRecord[]>([]);
  const [usersStats, setUsersStats] = useState<AdminUsersStats | null>(null);
  const [users, setUsers] = useState<AdminUserRow[]>([]);
  const [logs, setLogs] = useState<AdminLogRow[]>([]);
  const [logsTotal, setLogsTotal] = useState(0);
  const [logFilters, setLogFilters] = useState<AdminLogsQueryFilters>({
    model: '',
    channelId: '',
    status: '',
    userId: '',
    tokenName: '',
    startAt: '',
    endAt: '',
  });
  const [smtp, setSmtp] = useState<SMTPConfigDTO | null>(null);
  const [authPolicy, setAuthPolicy] = useState<AdminAuthPolicyDTO | null>(null);
  const [busyTab, setBusyTab] = useState<AdminTabId | null>(null);

  const loadOverview = useCallback(
    async (nextRange = range) => {
      setBusyTab('overview');
      try {
        setOverview(await fetchAdminOverview(nextRange));
      } finally {
        setBusyTab(null);
      }
    },
    [range],
  );

  const loadChannels = useCallback(async () => {
    setBusyTab('channels');
    try {
      setChannels(await fetchAdminChannels());
    } finally {
      setBusyTab(null);
    }
  }, []);

  const loadPricing = useCallback(async () => {
    setBusyTab('plaza');
    try {
      const res = await fetchAdminPricing();
      setPricingSetting(res.setting);
      setPricingModels(res.models);
    } finally {
      setBusyTab(null);
    }
  }, []);

  const loadKeys = useCallback(async () => {
    setBusyTab('keys');
    try {
      setKeys(await fetchAdminKeys());
    } finally {
      setBusyTab(null);
    }
  }, []);

  const loadUsers = useCallback(async () => {
    setBusyTab('users');
    try {
      const res = await fetchAdminUsers();
      setUsersStats(res.stats);
      setUsers(res.users);
    } finally {
      setBusyTab(null);
    }
  }, []);

  const loadLogs = useCallback(
    async (nextFilters = logFilters) => {
      setBusyTab('logs');
      try {
        const page = await fetchAdminLogsPage({ ...nextFilters, limit: 200 });
      setLogs(page.logs);
      setLogsTotal(page.total);
      } finally {
        setBusyTab(null);
      }
    },
    [logFilters],
  );

  const loadSettings = useCallback(async () => {
    setBusyTab('settings');
    try {
      const [smtpCfg, policyCfg, pricingRes] = await Promise.all([
        fetchAdminSMTP(),
        fetchAdminAuthPolicy(),
        fetchAdminPricing(),
      ]);
      setSmtp(smtpCfg);
      setAuthPolicy(policyCfg);
      setPricingSetting(pricingRes.setting);
      setPricingModels(pricingRes.models);
    } finally {
      setBusyTab(null);
    }
  }, []);

  const refreshActiveTab = useCallback(
    async (tab: AdminTabId) => {
      switch (tab) {
        case 'overview':
          await loadOverview();
          return;
        case 'channels':
          if (pricingModels.length === 0) {
            void fetchAdminPricing().then((res) => {
              setPricingSetting(res.setting);
              setPricingModels(res.models);
            }).catch(() => {});
          }
          await loadChannels();
          return;
        case 'plaza':
          if (channels.length === 0) {
            void fetchAdminChannels().then(setChannels).catch(() => {});
          }
          await loadPricing();
          return;
        case 'keys':
          await loadKeys();
          return;
        case 'users':
          await loadUsers();
          return;
        case 'logs':
          if (channels.length === 0) void loadChannels();
          await loadLogs();
          return;
        case 'settings':
          await loadSettings();
          return;
      }
    },
    [channels.length, loadChannels, loadKeys, loadLogs, loadOverview, loadPricing, loadSettings, loadUsers, pricingModels.length],
  );

  useEffect(() => {
    let active = true;
    void fetchAdminMe()
      .then((res) => {
        if (!active) return;
        setPasswordConfigured(res.passwordConfigured ?? true);
        setAdmin(res.authenticated ? res.admin : null);
      })
      .catch(() => {
        if (active) setAdmin(null);
      })
      .finally(() => {
        if (active) setCheckingAuth(false);
      });
    return () => {
      active = false;
    };
  }, []);

  useEffect(() => {
    if (!admin) return;
    void refreshActiveTab(activeTab);
  }, [admin, activeTab, refreshActiveTab]);

  useEffect(() => {
    if (!admin || activeTab !== 'overview') return;
    void loadOverview(range);
  }, [admin, activeTab, range, loadOverview]);

  useEffect(() => {
    if (!admin || activeTab !== 'logs') return;
    void loadLogs(logFilters);
  }, [admin, activeTab, logFilters, loadLogs]);

  useEffect(() => {
    if (typeof window === 'undefined') return;
    const onPopState = () => {
      setActiveTab(resolveAdminTabFromPath());
      setSettingsSection(resolveAdminSettingsSectionFromPath());
    };
    window.addEventListener('popstate', onPopState);
    return () => window.removeEventListener('popstate', onPopState);
  }, []);

  useEffect(() => {
    const onShortcut = (event: KeyboardEvent) => {
      if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === 'k') {
        event.preventDefault();
        setCommandQuery('');
        setCommandOpen((prev) => !prev);
      }
    };
    window.addEventListener('keydown', onShortcut);
    return () => window.removeEventListener('keydown', onShortcut);
  }, []);

  useEffect(() => {
    if (!menuOpen) return;
    const onDocClick = (event: MouseEvent) => {
      if (menuRef.current && !menuRef.current.contains(event.target as Node)) {
        setMenuOpen(false);
      }
    };
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === 'Escape') setMenuOpen(false);
    };
    document.addEventListener('mousedown', onDocClick);
    window.addEventListener('keydown', onKeyDown);
    return () => {
      document.removeEventListener('mousedown', onDocClick);
      window.removeEventListener('keydown', onKeyDown);
    };
  }, [menuOpen]);

  const adminUrlForTab = (tab: AdminTabId, section: AdminSettingsSectionId) => {
    const suffix = isEmbeddedManage ? '?embed=manage' : '';
    if (tab === 'overview') return `/admin${suffix}`;
    if (tab === 'settings') {
      if (section === 'policy') return `/admin/settings/policy${suffix}`;
      if (section === 'smtp') return `/admin/smtp${suffix}`;
      if (section === 'pricing') return `/admin/settings/pricing${suffix}`;
      return `/admin/settings${suffix}`;
    }
    return `/admin/${tab}${suffix}`;
  };

  const selectTab = (tab: AdminTabId, nextSection?: AdminSettingsSectionId) => {
    const resolvedSection = nextSection ?? (tab === 'settings' ? 'account' : settingsSection);
    setActiveTab(tab);
    if (tab === 'settings') {
      setSettingsSection(resolvedSection);
    }
    setMenuOpen(false);
    setMobileNavOpen(false);
    setCommandOpen(false);
    if (typeof window !== 'undefined') {
      const nextUrl = adminUrlForTab(tab, resolvedSection);
      if (window.location.pathname + window.location.search !== nextUrl) {
        window.history.pushState({ adminTab: tab, settingsSection: resolvedSection }, '', nextUrl);
      }
    }
  };

  const selectSettingsSection = (nextSection: AdminSettingsSectionId) => {
    setSettingsSection(nextSection);
    if (typeof window !== 'undefined') {
      const nextUrl = adminUrlForTab('settings', nextSection);
      if (window.location.pathname + window.location.search !== nextUrl) {
        window.history.pushState({ adminTab: 'settings', settingsSection: nextSection }, '', nextUrl);
      }
    }
  };

  const handleLogout = () => {
    setMenuOpen(false);
    void logoutAdmin().finally(() => setAdmin(null));
  };

  const commandResults = useMemo(() => {
    const q = commandQuery.trim().toLowerCase();
    if (!q) return ALL_NAV_ITEMS;
    return ALL_NAV_ITEMS.filter(
      (item) =>
        item.label.toLowerCase().includes(q) ||
        item.groupTitle.toLowerCase().includes(q) ||
        item.keywords.toLowerCase().includes(q),
    );
  }, [commandQuery]);

  const countForTab = (tab: AdminTabId): number | null => {
    if (tab === 'channels' && channels.length > 0) return channels.length;
    if (tab === 'plaza' && pricingModels.length > 0) {
      return pricingModels.filter((m) => isMainstreamPricingModel(m)).length;
    }
    if (tab === 'keys' && keys.length > 0) return keys.length;
    if (tab === 'users' && (usersStats?.totalUsers ?? users.length) > 0) {
      return usersStats?.totalUsers ?? users.length;
    }
    return null;
  };

  const handleExitToApp = () => {
    void refreshPlatformRelayCatalog(true);
    onExitToApp();
  };

  return {
    isEmbeddedManage, checkingAuth, admin, passwordConfigured, setAdmin, onExitToApp, selectTab, setSidebarCollapsed,
    setMobileNavOpen, activeTab, countForTab, menuRef, handleExitToApp, menuOpen, handleLogout,
    setMenuOpen, sidebarCollapsed, mobileNavOpen, overview, busyTab, range, setRange,
    loadOverview, channels, pricingModels, pricingSetting, loadChannels, loadPricing, keys,
    loadKeys, usersStats, users, loadUsers, setLogFilters, logFilters, logs,
    logsTotal, loadLogs, settingsSection, smtp, authPolicy, selectSettingsSection, loadSettings,
    commandOpen, setCommandOpen, commandQuery, setCommandQuery, commandResults,
  };
}
