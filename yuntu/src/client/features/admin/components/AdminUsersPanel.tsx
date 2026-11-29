import { useMemo, useState } from 'react';
import {
  Activity,
  FileSearch,
  KeyRound,
  LockOpen,
  PauseCircle,
  PlayCircle,
  RefreshCw,
  Search,
  ShieldCheck,
  Sparkles,
  Users,
} from 'lucide-react';
import type { AdminUserRow, AdminUsersStats } from '@shared/contracts/admin';
import { formatAdminDateTime } from '../api/adminClient';
import { unlockAdminUser, updateAdminUserStatus } from '../api/adminUsersClient';
import { AdminUserPasswordModal } from './AdminUserPasswordModal';
import {
  ADMIN_BTN_DANGER_SM,
  ADMIN_BTN_SECONDARY,
  ADMIN_BTN_SM,
  ADMIN_CARD_CLASS,
  ADMIN_INPUT_CLASS,
  AdminBadge,
  AdminNoticeBanner,
  AdminPageHeader,
  AdminSelect,
} from './adminUi';

const USER_STATUS_OPTIONS = [
  { value: 'all', label: '+ 全部状态' },
  { value: 'active', label: '正常' },
  { value: 'disabled', label: '已停用' },
] as const;

const USER_ROLE_OPTIONS = [
  { value: 'all', label: '+ 全部角色' },
  { value: 'creator', label: '创作者' },
  { value: 'admin', label: '管理员' },
] as const;

const USER_TIER_OPTIONS = [
  { value: 'all', label: '+ 全部活跃层' },
  { value: 'active', label: '高频活跃' },
  { value: 'recent', label: '近期活跃' },
  { value: 'dormant', label: '静默' },
] as const;

interface AdminUsersPanelProps {
  stats: AdminUsersStats | null;
  users: AdminUserRow[];
  loading: boolean;
  onRefresh: () => Promise<void>;
  onViewUserLogs: (userId: string) => void;
}

function formatRegisteredDate(raw?: string | null): string {
  if (!raw) return '-';
  const d = new Date(raw);
  if (Number.isNaN(d.getTime())) return raw.slice(0, 10);
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(
    d.getDate(),
  ).padStart(2, '0')}`;
}

function tierBadge(tier: AdminUserRow['activityTier']) {
  if (tier === 'active') return <AdminBadge tone="success">高频活跃</AdminBadge>;
  if (tier === 'recent') return <AdminBadge tone="info">近期活跃</AdminBadge>;
  return <AdminBadge tone="neutral">静默</AdminBadge>;
}

function roleLabel(role?: string): string {
  const norm = (role || 'creator').toLowerCase();
  if (norm === 'superadmin' || norm === 'admin') return '超级管理员';
  if (norm === 'operator') return '运营管理员';
  return '创作者';
}

function isLoginLocked(user: AdminUserRow): boolean {
  if (!user.loginLockedUntil) return false;
  const ts = new Date(user.loginLockedUntil).getTime();
  return !Number.isNaN(ts) && ts > Date.now();
}

/** 管理用户账号、状态和绑定的密钥。 */
export function AdminUsersPanel({
  stats,
  users,
  loading,
  onRefresh,
  onViewUserLogs,
}: AdminUsersPanelProps) {
  const [notice, setNotice] = useState<{ ok: boolean; text: string } | null>(null);
  const [keyword, setKeyword] = useState('');
  const [tierFilter, setTierFilter] = useState<'all' | 'active' | 'recent' | 'dormant'>('all');
  const [roleFilter, setRoleFilter] = useState<'all' | 'creator' | 'admin'>('all');
  const [statusFilter, setStatusFilter] = useState<'all' | 'active' | 'disabled'>('all');
  const [busyUserId, setBusyUserId] = useState<string | null>(null);
  const [passwordTarget, setPasswordTarget] = useState<AdminUserRow | null>(null);

  const filteredUsers = useMemo(() => {
    const q = keyword.trim().toLowerCase();
    return users.filter((u) => {
      if (tierFilter !== 'all' && u.activityTier !== tierFilter) return false;
      if (statusFilter !== 'all' && u.status !== statusFilter) return false;
      if (roleFilter !== 'all') {
        const isAdminRole = (u.role || 'creator').toLowerCase().includes('admin');
        if (roleFilter === 'admin' && !isAdminRole) return false;
        if (roleFilter === 'creator' && isAdminRole) return false;
      }
      if (q) {
        const text = `${u.nickname || ''} ${u.email} ${u.keyPrefix || ''} ${u.role || ''}`.toLowerCase();
        if (!text.includes(q)) return false;
      }
      return true;
    });
  }, [users, keyword, tierFilter, roleFilter, statusFilter]);

  const boundCount = users.filter((u) => Boolean(u.keyPrefix)).length;
  const active7dFallback = users.filter(
    (u) => u.activityTier === 'active' || u.activityTier === 'recent',
  ).length;
  const hasFilter =
    keyword.trim() !== '' || statusFilter !== 'all' || roleFilter !== 'all' || tierFilter !== 'all';

  const handleToggleStatus = async (user: AdminUserRow) => {
    const next = user.status === 'active' ? 'disabled' : 'active';
    setBusyUserId(user.id);
    setNotice(null);
    try {
      await updateAdminUserStatus(user.id, next);
      setNotice({
        ok: true,
        text: `已将用户「${user.nickname || user.email}」状态切换为${
          next === 'active' ? '正常' : '已停用'
        }。`,
      });
      await onRefresh();
    } catch (err) {
      setNotice({
        ok: false,
        text: err instanceof Error ? err.message : '切换用户状态失败',
      });
    } finally {
      setBusyUserId(null);
    }
  };

  const handleUnlock = async (user: AdminUserRow) => {
    setBusyUserId(user.id);
    setNotice(null);
    try {
      const res = await unlockAdminUser(user.id);
      setNotice({ ok: true, text: res.message || `已解除「${user.email}」的登录限制。` });
      await onRefresh();
    } catch (err) {
      setNotice({ ok: false, text: err instanceof Error ? err.message : '解除登录限制失败' });
    } finally {
      setBusyUserId(null);
    }
  };

  return (
    <div className="space-y-4">
      <AdminPageHeader
        title="用户管理"
        description="查看平台注册创作者账号、绑定 API 密钥消费与活跃等级，支持按状态或角色快速管理。"
        actions={
          <button
            type="button"
            onClick={() => void onRefresh()}
            disabled={loading}
            className={ADMIN_BTN_SECONDARY}
          >
            <RefreshCw className={`h-3.5 w-3.5 ${loading ? 'animate-spin' : ''}`} />
            <span>刷新用户数据</span>
          </button>
        }
      />

      <AdminNoticeBanner notice={notice} onClose={() => setNotice(null)} />

      {/* 顶部 4 等分联排分布指标带 */}
      <div
        className={`${ADMIN_CARD_CLASS} grid grid-cols-2 lg:grid-cols-4 divide-y sm:divide-y-0 lg:divide-x divide-zinc-200/85 overflow-hidden`}
      >
        <div className="p-4 sm:px-5">
          <div className="flex items-center justify-between text-xs font-medium text-zinc-600">
            <span>总注册用户</span>
            <Users className="h-3.5 w-3.5 text-zinc-400" />
          </div>
          <div className="mt-2 text-[24px] leading-tight font-semibold tracking-tight tabular-nums text-zinc-950">
            {(stats?.totalUsers ?? users.length).toLocaleString()}
          </div>
          <div className="mt-1 text-[11px] text-zinc-500">累计注册创作者账户</div>
        </div>

        <div className="p-4 sm:px-5">
          <div className="flex items-center justify-between text-xs font-medium text-zinc-600">
            <span>已绑 Key 账户</span>
            <KeyRound className="h-3.5 w-3.5 text-zinc-400" />
          </div>
          <div className="mt-2 text-[24px] leading-tight font-semibold tracking-tight tabular-nums text-zinc-950">
            {(stats?.boundKeys ?? boundCount).toLocaleString()}
          </div>
          <div className="mt-1 text-[11px] text-zinc-500">已绑定生效专属算力 Key</div>
        </div>

        <div className="p-4 sm:px-5">
          <div className="flex items-center justify-between text-xs font-medium text-zinc-600">
            <span>7日活跃账户</span>
            <Sparkles className="h-3.5 w-3.5 text-zinc-400" />
          </div>
          <div className="mt-2 text-[24px] leading-tight font-semibold tracking-tight tabular-nums text-zinc-950">
            {(stats?.active7d ?? active7dFallback).toLocaleString()}
          </div>
          <div className="mt-1 text-[11px] text-zinc-500">近7日产生过算力计费请求</div>
        </div>

        <div className="p-4 sm:px-5">
          <div className="flex items-center justify-between text-xs font-medium text-zinc-600">
            <span>今日活跃调用</span>
            <Activity className="h-3.5 w-3.5 text-zinc-400" />
          </div>
          <div className="mt-2 text-[24px] leading-tight font-semibold tracking-tight tabular-nums text-zinc-950">
            {(stats?.activeToday ?? 0).toLocaleString()}
          </div>
          <div className="mt-1 text-[11px] text-zinc-500">今日活跃发生过模型调用</div>
        </div>
      </div>

      {/* 工具筛选栏 */}
      <div className="flex flex-wrap items-center justify-between gap-2.5">
        <div className="flex flex-wrap items-center gap-2">
          <div className="relative">
            <Search className="pointer-events-none absolute left-2.5 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-zinc-400" />
            <input
              type="text"
              value={keyword}
              onChange={(e) => setKeyword(e.target.value)}
              placeholder="筛选用户名、邮箱或使用 Key..."
              className={`${ADMIN_INPUT_CLASS} w-64 pl-8`}
            />
          </div>

          <AdminSelect
            value={statusFilter}
            options={USER_STATUS_OPTIONS}
            onChange={(v) => setStatusFilter(v as 'all' | 'active' | 'disabled')}
            className="border-dashed"
            ariaLabel="按账号状态筛选"
          />

          <AdminSelect
            value={roleFilter}
            options={USER_ROLE_OPTIONS}
            onChange={(v) => setRoleFilter(v as 'all' | 'creator' | 'admin')}
            className="border-dashed"
            ariaLabel="按角色筛选"
          />

          <AdminSelect
            value={tierFilter}
            options={USER_TIER_OPTIONS}
            onChange={(v) => setTierFilter(v as 'all' | 'active' | 'recent' | 'dormant')}
            className="border-dashed"
            ariaLabel="按活跃层筛选"
          />

          {hasFilter && (
            <button
              type="button"
              onClick={() => {
                setKeyword('');
                setStatusFilter('all');
                setRoleFilter('all');
                setTierFilter('all');
              }}
              className={ADMIN_BTN_SM}
            >
              清空筛选
            </button>
          )}
        </div>

        <span className="text-xs text-zinc-500 tabular-nums">共 {filteredUsers.length} 位用户</span>
      </div>

      {/* 主表格 */}
      <div className={`${ADMIN_CARD_CLASS} overflow-hidden`}>
        <div className="overflow-x-auto">
          <table className="w-full min-w-[920px] border-collapse text-left text-[13px]">
            <thead>
              <tr className="border-b border-zinc-200 bg-zinc-50/90 text-xs font-medium text-zinc-500 divide-x divide-zinc-200/70">
                <th className="px-4 py-2.5">用户名</th>
                <th className="px-3 py-2.5">邮箱</th>
                <th className="px-3 py-2.5">使用 Key</th>
                <th className="px-3 py-2.5">注册日期</th>
                <th className="px-3 py-2.5">角色</th>
                <th className="px-3 py-2.5">状态</th>
                <th className="px-4 py-2.5 text-right">操作</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-zinc-200/70">
              {filteredUsers.length === 0 ? (
                <tr>
                  <td colSpan={7} className="px-4 py-10 text-center text-zinc-500">
                    {loading ? '正在加载用户列表...' : '当前筛选条件暂无匹配的用户。'}
                  </td>
                </tr>
              ) : (
                filteredUsers.map((u) => {
                  const busy = busyUserId === u.id;
                  return (
                    <tr key={u.id} className="divide-x divide-zinc-200/50 hover:bg-zinc-50/75 transition-colors">
                      {/* 用户名 */}
                      <td className="px-4 py-3 align-middle">
                        <div className="flex items-center gap-2">
                          <span className="font-medium text-zinc-950">
                            {u.nickname || u.email.split('@')[0] || '创作者'}
                          </span>
                          {tierBadge(u.activityTier)}
                        </div>
                      </td>

                      {/* 邮箱 */}
                      <td className="px-3 py-3 align-middle text-xs text-zinc-600">
                        {u.email}
                      </td>

                      {/* 使用 Key */}
                      <td className="px-3 py-3 align-middle">
                        {u.keyPrefix ? (
                          <div>
                            <span className="inline-block rounded border border-zinc-200 bg-zinc-50 px-2 py-0.5 font-mono text-xs text-zinc-900">
                              {u.keyPrefix}
                            </span>
                            <div className="mt-0.5 text-[11px] text-zinc-500 tabular-nums">
                              余 {u.pointsAvailable.toLocaleString()} · 已用{' '}
                              {u.pointsUsed.toLocaleString()} 分
                            </div>
                          </div>
                        ) : (
                          <span className="text-xs text-zinc-400">尚未绑定 Key</span>
                        )}
                      </td>

                      {/* 注册日期 */}
                      <td className="px-3 py-3 align-middle tabular-nums">
                        <div className="text-xs text-zinc-900">
                          {formatRegisteredDate(u.createdAt)}
                        </div>
                        <div className="mt-0.5 text-[11px] text-zinc-500">
                          {u.lastActiveAt
                            ? `活跃 ${formatAdminDateTime(u.lastActiveAt)}`
                            : '暂未产生调用'}
                        </div>
                      </td>

                      {/* 角色 */}
                      <td className="px-3 py-3 align-middle">
                        <span className="inline-flex items-center gap-1 text-xs text-zinc-600">
                          <ShieldCheck className="h-3.5 w-3.5 text-zinc-500" />
                          <span>{roleLabel(u.role)}</span>
                        </span>
                      </td>

                      {/* 状态 */}
                      <td className="px-3 py-3 align-middle">
                        <div className="flex flex-wrap items-center gap-1.5">
                          {u.status === 'active' ? (
                            <AdminBadge tone="success">正常</AdminBadge>
                          ) : (
                            <AdminBadge tone="danger">已停用</AdminBadge>
                          )}
                          {isLoginLocked(u) && (
                            <AdminBadge tone="warning" title={`解除时间：${formatAdminDateTime(u.loginLockedUntil)}`}>
                              登录受限
                            </AdminBadge>
                          )}
                        </div>
                      </td>

                      {/* 操作 */}
                      <td className="px-4 py-3 text-right align-middle">
                        <div className="inline-flex flex-wrap items-center justify-end gap-1.5">
                          {isLoginLocked(u) && (
                            <button
                              type="button"
                              disabled={busy}
                              onClick={() => void handleUnlock(u)}
                              className={ADMIN_BTN_SM}
                            >
                              <LockOpen className="h-3 w-3" />
                              <span>解除锁定</span>
                            </button>
                          )}
                          <button
                            type="button"
                            disabled={busy}
                            onClick={() => setPasswordTarget(u)}
                            className={ADMIN_BTN_SM}
                          >
                            <KeyRound className="h-3 w-3" />
                            <span>重置密码</span>
                          </button>
                          <button
                            type="button"
                            onClick={() => onViewUserLogs(u.id)}
                            className={ADMIN_BTN_SM}
                          >
                            <FileSearch className="h-3 w-3" />
                            <span>调用明细</span>
                          </button>
                          <button
                            type="button"
                            disabled={busy}
                            onClick={() => void handleToggleStatus(u)}
                            className={
                              u.status === 'active' ? ADMIN_BTN_DANGER_SM : ADMIN_BTN_SM
                            }
                          >
                            {u.status === 'active' ? (
                              <>
                                <PauseCircle className="h-3 w-3" />
                                <span>停用</span>
                              </>
                            ) : (
                              <>
                                <PlayCircle className="h-3 w-3" />
                                <span>恢复</span>
                              </>
                            )}
                          </button>
                        </div>
                      </td>
                    </tr>
                  );
                })
              )}
            </tbody>
          </table>
        </div>
      </div>

      <AdminUserPasswordModal
        user={passwordTarget}
        onClose={() => setPasswordTarget(null)}
        onSuccess={async (message) => {
          setNotice({ ok: true, text: message });
          await onRefresh();
        }}
      />
    </div>
  );
}
