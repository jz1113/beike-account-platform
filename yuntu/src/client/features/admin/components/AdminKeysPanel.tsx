import { AdminIssuedKeyDialog, renderAdminKeyCreateModal } from "./AdminKeyCreateModal";
import { renderAdminKeyTopupModal } from "./AdminKeyTopupModal";
import {
  Ban,
  Download,
  KeyRound,
  PauseCircle,
  PlayCircle,
  Plus,
  RefreshCw,
  Search,
  WalletCards,
} from 'lucide-react';
import { formatAdminDateTime } from '../api/adminClient';
import { ADMIN_BTN_DANGER_SM, ADMIN_BTN_PRIMARY, ADMIN_BTN_SECONDARY, ADMIN_BTN_SM, ADMIN_CARD_CLASS, ADMIN_INPUT_CLASS, AdminNoticeBanner, AdminPageHeader } from './adminUi';
import { useAdminKeys, resolveEffectiveState, formatDateShort } from "./useAdminKeys";
import type { KeyStatusTab, AdminKeysPanelProps } from "./useAdminKeys";

function StatusDotBadge({ state }: { state: Exclude<KeyStatusTab, 'all'> }) {
  const map: Record<
    Exclude<KeyStatusTab, 'all'>,
    { dot: string; box: string; label: string }
  > = {
    active: {
      dot: 'bg-[#10b981]',
      box: 'border-[#d1fae5] bg-[#ecfdf5] text-[#047857]',
      label: '生效中',
    },
    expired: {
      dot: 'bg-[#ef4444]',
      box: 'border-[#fecaca] bg-[#fef2f2] text-[#b91c1c]',
      label: '已过期',
    },
    disabled: {
      dot: 'bg-[#f59e0b]',
      box: 'border-[#fde68a] bg-[#fffbeb] text-[#b45309]',
      label: '已停用',
    },
    revoked: {
      dot: 'bg-zinc-500',
      box: 'border-zinc-200 bg-zinc-100 text-zinc-600',
      label: '已作废',
    },
  };
  const cfg = map[state];
  return (
    <span
      className={`inline-flex items-center gap-1.5 rounded-full border px-2 py-0.5 text-[11px] font-medium ${cfg.box}`}
    >
      <span className={`h-1.5 w-1.5 rounded-full ${cfg.dot}`} />
      <span>{cfg.label}</span>
    </span>
  );
}

/** 管理平台密钥的签发、查询和续费。 */
export function AdminKeysPanel(props: AdminKeysPanelProps) {
  const {
    onRefresh, loading, setCreateOpen, notice, setNotice, issuedSecret,
    setIssuedSecret, counts, statusTab, setStatusTab, keyword, setKeyword,
    handleExportCsv, filtered, keys, busyKeyId, setTopupTarget, handleReplace, handleStatusChange,
    createOpen, handleCreate, pointsTotal, setPointsTotal, paidYuan, setPaidYuan, assignedEmail,
    setAssignedEmail, expiresDate, setExpiresDate, note, setNote, creating, topupTarget,
    handleTopup, topupPoints, setTopupPoints, topupYuan, setTopupYuan, topupNote, setTopupNote,
    toppingUp,
  } = useAdminKeys(props);

  return (
    <div className="space-y-4">
      <AdminPageHeader
        title="API 密钥签发"
        description="建议为已发放的密钥逐一手动换发。换发后旧密钥立即作废，请及时将新密钥交给使用方。"
        actions={
          <>
            <button
              type="button"
              onClick={() => void onRefresh()}
              disabled={loading}
              className={ADMIN_BTN_SECONDARY}
            >
              <RefreshCw className={`h-3.5 w-3.5 ${loading ? 'animate-spin' : ''}`} />
              <span>刷新列表</span>
            </button>
            <button
              type="button"
              onClick={() => setCreateOpen(true)}
              className={ADMIN_BTN_PRIMARY}
            >
              <Plus className="h-3.5 w-3.5" />
              <span>签发专属 Key</span>
            </button>
          </>
        }
      />

      <AdminNoticeBanner notice={notice} onClose={() => setNotice(null)} />

      {issuedSecret && <AdminIssuedKeyDialog secret={issuedSecret} onClose={() => setIssuedSecret('')} />}

      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="inline-flex flex-wrap items-center gap-1 rounded-lg bg-zinc-100 p-1">
          {[
            { id: 'all' as const, label: '全部', count: counts.all },
            { id: 'active' as const, label: '生效中', count: counts.active },
            { id: 'expired' as const, label: '已过期', count: counts.expired },
            { id: 'disabled' as const, label: '已停用', count: counts.disabled },
            { id: 'revoked' as const, label: '已作废', count: counts.revoked },
          ].map((tab) => {
            const active = statusTab === tab.id;
            return (
              <button
                key={tab.id}
                type="button"
                onClick={() => setStatusTab(tab.id)}
                className={`inline-flex items-center gap-1.5 rounded-md px-3 py-1 text-[13px] font-medium transition-all ${
                  active
                    ? 'bg-white text-zinc-950 shadow-xs'
                    : 'text-zinc-500 hover:text-zinc-950'
                }`}
              >
                <span>{tab.label}</span>
                <span className="text-xs text-zinc-400 tabular-nums">{tab.count}</span>
              </button>
            );
          })}
        </div>

        <div className="flex flex-wrap items-center gap-2">
          <div className="relative">
            <Search className="pointer-events-none absolute left-2.5 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-zinc-400" />
            <input
              type="text"
              value={keyword}
              onChange={(e) => setKeyword(e.target.value)}
              placeholder="搜索用户名、邮箱或密钥标识"
              className={`${ADMIN_INPUT_CLASS} w-56 pl-8`}
            />
          </div>
          <button type="button" onClick={handleExportCsv} className={ADMIN_BTN_SECONDARY}>
            <Download className="h-3.5 w-3.5" />
            <span>导出 CSV</span>
          </button>
        </div>
      </div>

      {/* 主表格 */}
      <div className={`${ADMIN_CARD_CLASS} overflow-hidden`}>
        <div className="border-b border-zinc-100 bg-zinc-50/70 px-4 py-2.5 text-xs font-medium text-zinc-500 tabular-nums">
          当前显示 {filtered.length} 个 API 密钥（共签发 {keys.length} 个）
        </div>
        <div className="overflow-x-auto">
          <table className="w-full min-w-[920px] border-collapse text-left text-[13px]">
            <thead>
              <tr className="border-b border-zinc-200 bg-white text-xs font-medium text-zinc-500 divide-x divide-zinc-200/70">
                <th className="px-4 py-2.5">用户名称</th>
                <th className="px-3 py-2.5">密钥标识</th>
                <th className="px-3 py-2.5">可用 / 总额度</th>
                <th className="px-3 py-2.5">已用积分</th>
                <th className="px-3 py-2.5">状态</th>
                <th className="px-4 py-2.5 text-right">操作</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-zinc-200/70">
              {filtered.length === 0 ? (
                <tr>
                  <td colSpan={6} className="px-4 py-10 text-center text-zinc-500">
                    {loading ? '正在加载 API 密钥列表...' : '当前筛选下暂无匹配的 API 密钥。'}
                  </td>
                </tr>
              ) : (
                filtered.map((item) => {
                  const state = resolveEffectiveState(item);
                  const primaryOwner =
                    item.boundUserName ||
                    item.boundUserEmail ||
                    item.assignedEmail ||
                    '未绑定用户';
                  const emailText = item.boundUserEmail || item.assignedEmail || '';
                  const isBusy = busyKeyId === item.id;
                  const availPct =
                    item.pointsTotal > 0
                      ? Math.max(0, Math.min(100, Math.round((item.pointsAvailable / item.pointsTotal) * 100)))
                      : 0;

                  return (
                    <tr key={item.id} className="divide-x divide-zinc-200/50 hover:bg-zinc-50/75 transition-colors">
                      {/* 用户名称 */}
                      <td className="px-4 py-3 align-middle">
                        <div className="font-medium text-zinc-950">{primaryOwner}</div>
                        <div className="mt-0.5 flex flex-wrap items-center gap-1.5 text-xs text-zinc-500">
                          {emailText && <span>{emailText}</span>}
                          {emailText && item.note && <span>·</span>}
                          {item.note && <span className="text-zinc-600">{item.note}</span>}
                        </div>
                      </td>

                      {/* Key */}
                      <td className="px-3 py-3 align-middle">
                        <div className="inline-flex items-center gap-1.5 rounded-md border border-zinc-200 bg-zinc-50 px-2 py-1 font-mono text-xs text-zinc-900">
                          <span>{item.keyPrefix}</span>
                        </div>
                      </td>

                      {/* 额度 */}
                      <td className="px-3 py-3 align-middle tabular-nums min-w-[190px]">
                        <div className="font-semibold text-zinc-950">
                          可用 {item.pointsAvailable.toLocaleString()}
                          <span className="font-normal text-zinc-500">
                            {' '}
                            / {item.pointsTotal.toLocaleString()} 分
                          </span>
                        </div>
                        <div className="mt-1.5 h-1.5 w-full max-w-[170px] rounded-full bg-zinc-100 overflow-hidden">
                          <div
                            className={`h-full rounded-full ${availPct > 20 ? 'bg-zinc-900' : 'bg-amber-500'}`}
                            style={{ width: `${availPct}%` }}
                          />
                        </div>
                        <div className="mt-1 text-[11px] text-zinc-500">
                          实付 ¥{(item.paidCents / 100).toFixed(2)} · ¥
                          {item.realizedYuanPerPoint.toFixed(4)}/分
                        </div>
                      </td>

                      {/* 已用 */}
                      <td className="px-3 py-3 align-middle tabular-nums">
                        <div className="font-medium text-zinc-950">
                          {item.pointsUsed.toLocaleString()} 分
                        </div>
                        <div className="mt-0.5 text-[11px] text-zinc-500">
                          {item.pointsReserved > 0
                            ? `冻结中 ${item.pointsReserved.toLocaleString()} 分`
                            : item.lastUsedAt
                              ? `最近使用 ${formatAdminDateTime(item.lastUsedAt)}`
                              : '尚无调用记录'}
                        </div>
                      </td>

                      {/* 状态 */}
                      <td className="px-3 py-3 align-middle">
                        <StatusDotBadge state={state} />
                        <div className="mt-1 text-[10px] text-[#737373]">
                          {item.expiresAt
                            ? `到期 ${formatDateShort(item.expiresAt)}`
                            : '长期有效'}
                        </div>
                      </td>

                      {/* 操作 */}
                      <td className="px-4 py-3 text-right align-middle">
                        <div className="inline-flex flex-wrap items-center justify-end gap-1.5">
                          {state !== 'revoked' && (
                            <>
                              <button
                                type="button"
                                disabled={isBusy}
                                onClick={() => setTopupTarget(item)}
                                className={ADMIN_BTN_SM}
                              >
                                <WalletCards className="h-3 w-3" />
                                <span>续费</span>
                              </button>
                              <button
                                type="button"
                                disabled={isBusy}
                                onClick={() => void handleReplace(item)}
                                className={ADMIN_BTN_SM}
                              >
                                <KeyRound className="h-3 w-3" />
                                <span>换发</span>
                              </button>
                              <button
                                type="button"
                                disabled={isBusy}
                                onClick={() =>
                                  void handleStatusChange(
                                    item,
                                    item.status === 'active' ? 'disabled' : 'active',
                                  )
                                }
                                className={ADMIN_BTN_SM}
                              >
                                {item.status === 'active' ? (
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
                              <button
                                type="button"
                                disabled={isBusy}
                                onClick={() => void handleStatusChange(item, 'revoked')}
                                className={ADMIN_BTN_DANGER_SM}
                              >
                                <Ban className="h-3 w-3" />
                                <span>作废</span>
                              </button>
                            </>
                          )}
                          {state === 'revoked' && (
                            <span className="text-xs text-zinc-400">已归档作废</span>
                          )}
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

      {/* 签发专属 Key 弹窗 */}
      {renderAdminKeyCreateModal({
        createOpen, setCreateOpen, handleCreate, pointsTotal, setPointsTotal, paidYuan, setPaidYuan,
        assignedEmail, setAssignedEmail, expiresDate, setExpiresDate, note, setNote, creating,
      })}

      {/* 追加续费弹窗 */}
      {renderAdminKeyTopupModal({
        topupTarget, setTopupTarget, handleTopup, topupPoints, setTopupPoints, topupYuan, setTopupYuan,
        topupNote, setTopupNote, toppingUp,
      })}
    </div>
  );
}
