import { Activity, ChevronRight, ChevronsUpDown, ExternalLink, LayoutDashboard, LogOut, PanelLeft, Search, Settings, ShieldAlert, UserCog, X } from 'lucide-react';
import { useAuthSession } from '@client/shared/hooks/useAuthSession';
import { AdminChannelsPanel } from './components/AdminChannelsPanel';
import { AdminKeysPanel } from './components/AdminKeysPanel';
import { AdminLoginScreen } from './components/AdminLoginScreen';
import { AdminLogsPanel } from './components/AdminLogsPanel';
import { AdminOverviewPanel } from './components/AdminOverviewPanel';
import { AdminPlazaPanel } from './components/AdminPlazaPanel';
import { AdminSettingsPanel } from './components/AdminSettingsPanel';
import { AdminUsersPanel } from './components/AdminUsersPanel';
import { AdminModal } from './components/adminUi';
import { useAdminWorkspace, NAV_GROUPS } from "./useAdminWorkspace";
export { resolveAdminTabFromPath, resolveAdminSettingsSectionFromPath } from "./useAdminWorkspace";
import type { AdminWorkspaceViewProps } from "./useAdminWorkspace";

/** 云图后台独立控制台（左侧分组侧栏 + 极简白底工作区）。 */
export default function AdminWorkspaceView(props: AdminWorkspaceViewProps) {
  const { enterpriseMode, signOut } = useAuthSession();
  const {
    isEmbeddedManage, checkingAuth, admin, passwordConfigured, setAdmin, onExitToApp, selectTab, setSidebarCollapsed,
    setMobileNavOpen, activeTab, countForTab, menuRef, handleExitToApp, menuOpen, handleLogout,
    setMenuOpen, sidebarCollapsed, mobileNavOpen, overview, busyTab, range, setRange,
    loadOverview, channels, pricingModels, pricingSetting, loadChannels, loadPricing, keys,
    loadKeys, usersStats, users, loadUsers, setLogFilters, logFilters, logs,
    logsTotal, loadLogs, settingsSection, smtp, authPolicy, selectSettingsSection, loadSettings,
    commandOpen, setCommandOpen, commandQuery, setCommandQuery, commandResults,
  } = useAdminWorkspace(props);

  if (checkingAuth) {
    return (
      <div className="admin-console-root min-h-screen w-full bg-[#FAFAFB] text-zinc-500 flex items-center justify-center text-[13px] gap-2">
        <Activity className="w-4 h-4 animate-pulse text-zinc-900" />
        <span>正在校验管理员身份…</span>
      </div>
    );
  }

  if (!admin) {
    if (isEmbeddedManage || enterpriseMode) {
      return (
        <div className="admin-console-root min-h-screen w-full bg-[#FAFAFB] text-zinc-900 flex flex-col items-center justify-center px-6 text-center gap-4">
          <ShieldAlert className="w-9 h-9 text-amber-500" />
          <div className="space-y-1">
            <h2 className="text-base font-semibold">需要平台超级管理员权限</h2>
            <p className="text-xs text-zinc-500">云图算力与商业化总控台已合并至统一账号体系，请使用平台管理部超管账号登录。</p>
          </div>
          <div className="flex items-center gap-2.5">
            <button
              type="button"
              onClick={() => window.top?.location.assign('/?auth=login&redirect=/manage/dashboard/workplace')}
              className="inline-flex h-9 items-center rounded-lg bg-zinc-950 px-4 text-xs font-medium text-white hover:bg-zinc-800"
            >
              前往统一登录
            </button>
            <button
              type="button"
              onClick={onExitToApp}
              className="inline-flex h-9 items-center rounded-lg border border-zinc-200 bg-white px-4 text-xs font-medium text-zinc-700 hover:bg-zinc-50"
            >
              返回创作空间
            </button>
          </div>
        </div>
      );
    }
    return (
      <AdminLoginScreen
        passwordConfigured={passwordConfigured}
        onSuccess={(identity) => setAdmin(identity)}
        onExitToApp={onExitToApp}
      />
    );
  }

  const sidebarContent = (
    <div className="h-full flex flex-col bg-zinc-50/70">
      {/* 品牌抬头（无白底边框纯黑 Logo） */}
      <div className="h-14 px-4 flex items-center justify-between border-b border-zinc-200/70 shrink-0">
        <button
          type="button"
          onClick={() => selectTab('overview')}
          className="flex items-center gap-2.5 text-left min-w-0"
        >
          <span
            aria-hidden="true"
            className="size-6 shrink-0 bg-zinc-950 [mask:url('/app_logo.png')_center/contain_no_repeat]"
          />
          <div className="min-w-0">
            <div className="text-[13px] font-semibold text-zinc-950 leading-tight truncate">算力调度</div>
            <div className="text-[11px] text-zinc-500 leading-tight truncate">统一算力调度中枢</div>
          </div>
        </button>

        <button
          type="button"
          onClick={() => setSidebarCollapsed(true)}
          className="hidden md:inline-flex p-1.5 rounded-md text-zinc-400 hover:text-zinc-950 hover:bg-zinc-200/60 transition-colors"
          aria-label="收起侧边栏"
          title="收起侧边栏"
        >
          <PanelLeft className="w-4 h-4" />
        </button>

        <button
          type="button"
          onClick={() => setMobileNavOpen(false)}
          className="md:hidden p-1.5 rounded-md text-zinc-500 hover:bg-zinc-200/60"
          aria-label="关闭导航"
        >
          <X className="w-4 h-4" />
        </button>
      </div>

      {/* 菜单导航 */}
      <nav aria-label="主导航" className="flex-1 overflow-y-auto px-3 py-4 space-y-1">
        {NAV_GROUPS.map((group, groupIdx) => (
          <div key={group.title} className="space-y-1">
            {groupIdx > 0 && <div className="my-2.5 border-t border-zinc-200/70" />}
            {group.items.map((item) => {
              const Icon = item.icon;
              const active = activeTab === item.id;
              const count = countForTab(item.id);
              return (
                <button
                  key={item.id}
                  type="button"
                  onClick={() => selectTab(item.id)}
                  className={`w-full flex items-center justify-between gap-2 px-2.5 py-2 rounded-md text-[13px] transition-colors ${
                    active
                      ? 'bg-zinc-200/70 text-zinc-950 font-medium'
                      : 'text-zinc-600 hover:bg-zinc-100 hover:text-zinc-950'
                  }`}
                >
                  <span className="inline-flex items-center gap-2.5 min-w-0">
                    <Icon className="w-4 h-4 shrink-0" />
                    <span className="truncate">{item.label}</span>
                  </span>
                  {count !== null ? (
                    <span className="text-xs font-medium text-zinc-400 tabular-nums">{count}</span>
                  ) : (
                    <ChevronRight className={`w-3.5 h-3.5 shrink-0 ${active ? 'text-zinc-700' : 'text-zinc-300'}`} />
                  )}
                </button>
              );
            })}
          </div>
        ))}
      </nav>

      {/* 底部返回入口与管理员账号卡片 */}
      <div className="p-3 border-t border-zinc-200/80 relative shrink-0 space-y-2" ref={menuRef}>
        <button
          type="button"
          onClick={() => window.location.assign('/manage/dashboard/workplace')}
          className="w-full flex items-center justify-between gap-2 px-2.5 py-1.5 rounded-md border border-zinc-200/80 bg-white hover:bg-zinc-100 text-xs text-zinc-700 font-medium transition-colors"
        >
          <span className="inline-flex items-center gap-2">
            <LayoutDashboard className="w-3.5 h-3.5 text-zinc-500" />
            <span>返回管理中心</span>
          </span>
          <ExternalLink className="w-3.5 h-3.5 text-zinc-400" />
        </button>
        <button
          type="button"
          onClick={handleExitToApp}
          className="w-full flex items-center justify-between gap-2 px-2.5 py-1.5 rounded-md border border-zinc-200/80 bg-white hover:bg-zinc-100 text-xs text-zinc-700 font-medium transition-colors"
        >
          <span className="inline-flex items-center gap-2">
            <span className="h-1.5 w-1.5 rounded-full bg-emerald-500" title="服务运行中" />
            <span>返回创作空间</span>
          </span>
          <ExternalLink className="w-3.5 h-3.5 text-zinc-400" />
        </button>
        {menuOpen && (
          <div className="absolute bottom-full left-3 right-3 mb-2 rounded-lg border border-zinc-200 bg-white shadow-lg p-1.5 z-40 text-xs">
            <button
              type="button"
              onClick={() => selectTab('settings', 'account')}
              className="w-full flex items-center gap-2 px-2.5 py-2 rounded-md text-zinc-700 hover:bg-zinc-100 transition-colors text-left"
            >
              <UserCog className="w-3.5 h-3.5 text-zinc-600" />
              <span>账号与安全</span>
            </button>
            <button
              type="button"
              onClick={() => selectTab('settings', 'policy')}
              className="w-full flex items-center gap-2 px-2.5 py-2 rounded-md text-zinc-700 hover:bg-zinc-100 transition-colors text-left"
            >
              <Settings className="w-3.5 h-3.5 text-zinc-600" />
              <span>系统配置</span>
            </button>
            <button
              type="button"
              onClick={onExitToApp}
              className="w-full flex items-center gap-2 px-2.5 py-2 rounded-md text-zinc-700 hover:bg-zinc-100 transition-colors text-left"
            >
              <ExternalLink className="w-3.5 h-3.5 text-zinc-600" />
              <span>返回官网首页</span>
            </button>
            <div className="my-1 border-t border-zinc-100" />
            <button
              type="button"
              onClick={() => {
                if (enterpriseMode) void signOut().then(() => window.location.replace('/'));
                else handleLogout();
              }}
              className="w-full flex items-center gap-2 px-2.5 py-2 rounded-md text-red-600 hover:bg-red-50 transition-colors text-left"
            >
              <LogOut className="w-3.5 h-3.5" />
              <span>退出登录</span>
            </button>
          </div>
        )}

        <button
          type="button"
          onClick={() => setMenuOpen((prev) => !prev)}
          className="w-full flex items-center justify-between gap-2.5 px-2 py-1.5 rounded-md hover:bg-zinc-100 transition-colors text-left"
        >
          <div className="flex items-center gap-2.5 min-w-0">
            <span className="h-8 w-8 rounded-md bg-zinc-900 text-white font-semibold flex items-center justify-center text-xs uppercase shrink-0">
              {admin.username.slice(0, 1)}
            </span>
            <div className="min-w-0">
              <div className="text-[13px] font-semibold text-zinc-950 truncate">{admin.username}</div>
              <div className="text-[11px] text-zinc-500 truncate">超级管理员</div>
            </div>
          </div>
          <ChevronsUpDown className="w-3.5 h-3.5 text-zinc-400 shrink-0" />
        </button>
      </div>
    </div>
  );

  return (
    <div className="admin-console-root min-h-screen w-full bg-[#FAFAFB] text-zinc-950 flex overflow-x-clip">
      {/* 桌面端固定侧边栏（在 ?embed=manage 嵌入贝壳AGI时自动隐藏） */}
      {!isEmbeddedManage && (
        <aside
          className={`hidden md:block shrink-0 bg-white border-r border-zinc-200 transition-all duration-200 ${
            sidebarCollapsed ? 'w-0 overflow-hidden border-r-0' : 'w-[244px]'
          }`}
        >
          <div className="w-[244px] h-screen sticky top-0">{sidebarContent}</div>
        </aside>
      )}

      {/* 移动端抽屉侧边栏 */}
      {!isEmbeddedManage && mobileNavOpen && (
        <div
          className="fixed inset-0 z-50 md:hidden bg-zinc-950/35 backdrop-blur-[2px] flex"
          onClick={() => setMobileNavOpen(false)}
        >
          <aside className="w-[260px] h-full border-r border-zinc-200 bg-white" onClick={(e) => e.stopPropagation()}>
            {sidebarContent}
          </aside>
        </div>
      )}

      {/* 右侧主工作区 */}
      <div className="flex-1 min-w-0 flex flex-col bg-[#FAFAFB]">
        {!isEmbeddedManage && (
          <div
            className={`px-4 sm:px-8 pt-4 flex items-center gap-2 ${
              sidebarCollapsed ? '' : 'md:hidden'
            }`}
          >
            <button
              type="button"
              onClick={() => setMobileNavOpen((prev) => !prev)}
              aria-label="打开导航"
              className="md:hidden inline-flex items-center gap-1.5 px-2.5 py-1.5 rounded-md border border-zinc-200 bg-white text-xs text-zinc-700 hover:bg-zinc-50 transition-colors"
            >
              <PanelLeft className="w-3.5 h-3.5" />
              <span>菜单</span>
            </button>
            {sidebarCollapsed && (
              <button
                type="button"
                onClick={() => setSidebarCollapsed(false)}
                aria-label="展开侧边栏"
                title="展开侧边栏"
                className="hidden md:inline-flex items-center gap-1.5 px-2.5 py-1.5 rounded-md border border-zinc-200 bg-white text-xs text-zinc-700 hover:bg-zinc-50 transition-colors"
              >
                <PanelLeft className="w-3.5 h-3.5" />
                <span>展开菜单</span>
              </button>
            )}
          </div>
        )}

        {/* 主内容区 */}
        <main
          className={
            activeTab === 'overview'
              ? 'flex-1 min-w-0 flex flex-col w-full px-4 sm:px-6 pt-5 pb-5'
              : activeTab === 'plaza'
                ? 'flex-1 min-w-0 flex flex-col w-full max-w-[1680px] mx-auto px-4 sm:px-7 pt-5 pb-8'
                : 'flex-1 min-w-0 flex flex-col px-4 sm:px-8 pt-6 pb-8 max-w-[1440px] w-full mx-auto'
          }
        >
          {activeTab === 'overview' && (
            <AdminOverviewPanel
              overview={overview}
              loading={busyTab === 'overview'}
              range={range}
              onChangeRange={setRange}
              onRefresh={() => void loadOverview(range)}
            />
          )}

          {activeTab === 'channels' && (
            <AdminChannelsPanel
              channels={channels}
              catalogModels={pricingModels}
              usdToCnyRate={pricingSetting?.usdToCnyRate}
              loading={busyTab === 'channels'}
              onRefresh={loadChannels}
            />
          )}

          {activeTab === 'plaza' && (
            <AdminPlazaPanel
              setting={pricingSetting}
              models={pricingModels}
              channels={channels}
              loading={busyTab === 'plaza'}
              onRefresh={loadPricing}
              onJumpChannels={() => selectTab('channels')}
            />
          )}

          {activeTab === 'keys' && (
            <AdminKeysPanel keys={keys} loading={busyTab === 'keys'} onRefresh={loadKeys} />
          )}

          {activeTab === 'users' && (
            <AdminUsersPanel
              stats={usersStats}
              users={users}
              loading={busyTab === 'users'}
              onRefresh={loadUsers}
              onViewUserLogs={(userId) => {
                setLogFilters({ ...logFilters, userId });
                selectTab('logs');
              }}
            />
          )}

          {activeTab === 'logs' && (
            <AdminLogsPanel
              logs={logs}
              total={logsTotal}
              channels={channels}
              loading={busyTab === 'logs'}
              filters={logFilters}
              onChangeFilters={setLogFilters}
              onRefresh={() => void loadLogs(logFilters)}
            />
          )}

          {activeTab === 'settings' && (
            <AdminSettingsPanel
              admin={admin}
              section={settingsSection}
              smtp={smtp}
              authPolicy={authPolicy}
              pricingSetting={pricingSetting}
              onChangeSection={selectSettingsSection}
              onRefresh={loadSettings}
              onLogout={handleLogout}
            />
          )}
        </main>
      </div>

      {/* 快捷命令跳转面板 (⌘K) */}
      <AdminModal open={commandOpen} onClose={() => setCommandOpen(false)} maxWidth="max-w-md">
        <div className="border-b border-zinc-200 px-3.5 py-2.5 flex items-center gap-2">
          <Search className="w-4 h-4 text-zinc-400 shrink-0" />
          <input
            autoFocus
            value={commandQuery}
            onChange={(e) => setCommandQuery(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === 'Enter' && commandResults.length > 0) {
                selectTab(commandResults[0].id);
              }
            }}
            placeholder="输入功能名称快捷跳转…"
            className="flex-1 text-xs text-zinc-950 placeholder:text-zinc-400 focus:outline-none bg-transparent"
          />
          <button
            type="button"
            onClick={() => setCommandOpen(false)}
            className="p-1 rounded-md text-zinc-400 hover:text-zinc-900"
          >
            <X className="w-3.5 h-3.5" />
          </button>
        </div>
        <div className="p-1.5 max-h-72 overflow-y-auto">
          {commandResults.length === 0 ? (
            <div className="py-8 text-center text-xs text-zinc-400">未找到匹配的控制台页面</div>
          ) : (
            commandResults.map((item) => {
              const Icon = item.icon;
              return (
                <button
                  key={item.id}
                  type="button"
                  onClick={() => selectTab(item.id)}
                  className="w-full flex items-center justify-between gap-2 px-3 py-2 rounded-md text-xs text-zinc-700 hover:bg-zinc-100 hover:text-zinc-950 transition-colors text-left"
                >
                  <span className="inline-flex items-center gap-2.5">
                    <Icon className="w-3.5 h-3.5 text-zinc-500" />
                    <span className="font-medium">{item.label}</span>
                  </span>
                  <span className="text-[11px] text-zinc-400">{item.groupTitle}</span>
                </button>
              );
            })
          )}
        </div>
      </AdminModal>
    </div>
  );
}
