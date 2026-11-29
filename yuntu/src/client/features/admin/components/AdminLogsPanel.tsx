import type { AdminLogRow, RelayChannelRecord } from '@shared/contracts/admin';
import { useMemo, useState, type FormEvent } from 'react';
import { Download, RefreshCw, RotateCcw, Search, ShieldCheck } from 'lucide-react';
import { confirmAction } from '@client/shared/utils/confirmAction';
import { formatAdminDateTime, refundAdminReservation, type AdminLogsQueryFilters } from '../api/adminClient';
import {
  ADMIN_BTN_DANGER_SM,
  ADMIN_BTN_PRIMARY,
  ADMIN_BTN_SECONDARY,
  ADMIN_BTN_SM,
  ADMIN_CARD_CLASS,
  AdminBadge,
  AdminNoticeBanner,
  AdminPageHeader,
  AdminSelect,
} from './adminUi';
import { AdminReservationReview } from './AdminReservationReview';
import { csvCell, formatTokenUsage, statusIndicator, renderTokenUsageCell } from "./AdminLogFormatting";

interface Props {
  logs: AdminLogRow[];
  total: number;
  channels: RelayChannelRecord[];
  loading: boolean;
  filters: AdminLogsQueryFilters;
  onChangeFilters: (next: AdminLogsQueryFilters) => void;
  onRefresh: () => void;
}

/** API 调用日志面板，仅展示调用、用量与状态元数据。 */
export function AdminLogsPanel({ logs, total, channels, loading, filters, onChangeFilters, onRefresh }: Props) {
  const [draft, setDraft] = useState<AdminLogsQueryFilters>(filters);
  const [reviewRow, setReviewRow] = useState<AdminLogRow | null>(null);
  const [refundingId, setRefundingId] = useState<string | null>(null);
  const [notice, setNotice] = useState<{ ok: boolean; text: string } | null>(null);

  // 从当前真实调用日志构建迷你时间柱状分布条（纯统计计数，无虚构数据）
  const timelineBuckets = useMemo(() => {
    if (logs.length === 0) return [] as Array<{ label: string; count: number; hasFailure: boolean }>;
    const map = new Map<string, { count: number; hasFailure: boolean }>();
    for (const row of logs) {
      const formatted = formatAdminDateTime(row.createdAt);
      const label = formatted.slice(11, 16) || formatted.slice(0, 10);
      const prev = map.get(label);
      const fail = row.status !== 'success' && row.status !== 'reserved';
      if (prev) {
        prev.count += 1;
        prev.hasFailure = prev.hasFailure || fail;
      } else {
        map.set(label, { count: 1, hasFailure: fail });
      }
    }
    return Array.from(map.entries())
      .map(([label, info]) => ({ label, ...info }))
      .reverse()
      .slice(-36);
  }, [logs]);

  const maxBucket = timelineBuckets.reduce((m, b) => Math.max(m, b.count), 0);
  const maxLatency = logs.reduce((m, r) => Math.max(m, r.latencyMs || 0), 0);
  const settledPoints = logs.reduce((sum, r) => (r.status === 'success' ? sum + (r.points || 0) : sum), 0);

  const handleSearchSubmit = (e: FormEvent) => {
    e.preventDefault();
    onChangeFilters({ ...draft, offset: 0 });
  };

  const handleReset = () => {
    const empty: AdminLogsQueryFilters = {
      model: '',
      channelId: '',
      status: '',
      userId: '',
      tokenName: '',
      startAt: '',
      endAt: '',
      limit: filters.limit ?? 80,
      offset: 0,
    };
    setDraft(empty);
    onChangeFilters(empty);
  };

  const handleExportCsv = () => {
    const headers = ['时间', '分组(渠道)', '令牌', '模型', '接口', 'Token/用量', '用户', '消耗积分', 'IP', '耗时(ms)', '状态'];
    const lines = [
      headers.map(csvCell).join(','),
      ...logs.map((row) =>
        [
          formatAdminDateTime(row.createdAt),
          row.channelName || row.channelId || '-',
          row.keyPrefix || row.keyId || '-',
          row.model,
          row.endpoint || '-',
          formatTokenUsage(row),
          row.userEmail || row.userId || '-',
          row.status === 'reserved'
            ? (row.reservedPoints ?? row.points ?? 0).toFixed(3)
            : (row.points ?? 0).toFixed(3),
          row.clientIp || '-',
          row.latencyMs || 0,
          statusIndicator(row.status).label,
        ]
          .map(csvCell)
          .join(','),
      ),
    ];
    const blob = new Blob([`\uFEFF${lines.join('\n')}`], { type: 'text/csv;charset=utf-8;' });
    const url = URL.createObjectURL(blob);
    const a = document.createElement('a');
    a.href = url;
    a.download = `api-logs-${new Date().toISOString().slice(0, 10)}.csv`;
    a.click();
    URL.revokeObjectURL(url);
  };

  const handleManualRefund = async (row: AdminLogRow) => {
    const targetId = row.reservationId || row.id;
    if (!targetId) return;
    const pts = (row.reservedPoints ?? row.points ?? 0).toFixed(2);
    const confirmed = await confirmAction({
      title: '退回预扣冻结积分？',
      description: `将释放流水 ${targetId} 冻结中的 ${pts} 积分并全额退回原 Key 余额。请确认上游任务已停止。`,
      confirmText: '确认退回',
      cancelText: '取消',
      danger: true,
    });
    if (!confirmed) return;

    setRefundingId(targetId);
    setNotice(null);
    try {
      const res = await refundAdminReservation(targetId);
      setNotice({ ok: true, text: res.message || `已释放冻结单 ${targetId}` });
      onRefresh();
    } catch (err: unknown) {
      setNotice({ ok: false, text: err instanceof Error ? err.message : '退回冻结失败' });
    } finally {
      setRefundingId(null);
    }
  };

  const currentOffset = filters.offset ?? 0;
  const pageSize = filters.limit ?? 80;

  return (
    <div className="space-y-5">
      {reviewRow && (
        <AdminReservationReview
          row={reviewRow}
          onClose={() => setReviewRow(null)}
          onReviewed={(text) => { setReviewRow(null); setNotice({ ok: true, text }); onRefresh(); }}
        />
      )}
      <AdminPageHeader
        title="API 调用日志"
        description="仅保留脱敏调用流水（时间、渠道分组、令牌、模型、接口、Token、用户、积分、IP、耗时），绝不留存 Prompt、图片或响应正文"
        actions={
          <AdminBadge tone="success">
            <ShieldCheck className="w-3 h-3" />
            <span>无用户内容留存</span>
          </AdminBadge>
        }
      />

      <AdminNoticeBanner notice={notice} onClose={() => setNotice(null)} />

      <form onSubmit={handleSearchSubmit} className={`${ADMIN_CARD_CLASS} p-4 space-y-3`}>
        <div className="grid grid-cols-1 sm:grid-cols-2 xl:grid-cols-4 gap-2.5 text-xs">
          {/* 时间范围 */}
          <div className="flex items-center h-9 rounded-md border border-zinc-200 bg-zinc-50/60 overflow-hidden">
            <input
              type="date"
              aria-label="开始日期"
              value={draft.startAt ?? ''}
              onChange={(e) => setDraft({ ...draft, startAt: e.target.value })}
              className="flex-1 min-w-0 h-full bg-transparent px-2 text-xs text-zinc-900 focus:outline-none"
            />
            <span className="text-zinc-400 px-1">~</span>
            <input
              type="date"
              aria-label="结束日期"
              value={draft.endAt ?? ''}
              onChange={(e) => setDraft({ ...draft, endAt: e.target.value })}
              className="flex-1 min-w-0 h-full bg-transparent px-2 text-xs text-zinc-900 focus:outline-none"
            />
          </div>

          {/* 令牌名称 */}
          <div className="flex items-center h-9 rounded-md border border-zinc-200 bg-white overflow-hidden">
            <span className="h-full px-3 bg-zinc-50 border-r border-zinc-200 flex items-center text-zinc-500 whitespace-nowrap">
              令牌名称
            </span>
            <input
              value={draft.tokenName ?? ''}
              onChange={(e) => setDraft({ ...draft, tokenName: e.target.value })}
              placeholder="Key 前缀或备注…"
              className="flex-1 min-w-0 h-full px-2.5 text-xs text-zinc-950 focus:outline-none font-mono"
            />
          </div>

          {/* 模型名称 */}
          <div className="flex items-center h-9 rounded-md border border-zinc-200 bg-white overflow-hidden">
            <span className="h-full px-3 bg-zinc-50 border-r border-zinc-200 flex items-center text-zinc-500 whitespace-nowrap">
              模型名称
            </span>
            <input
              value={draft.model ?? ''}
              onChange={(e) => setDraft({ ...draft, model: e.target.value })}
              placeholder="如 gpt-6-luna…"
              className="flex-1 min-w-0 h-full px-2.5 text-xs text-zinc-950 focus:outline-none"
            />
          </div>

          {/* 分组 (渠道) */}
          <div className="flex items-center h-9 rounded-md border border-zinc-200 bg-white overflow-hidden">
            <span className="h-full px-3 bg-zinc-50 border-r border-zinc-200 flex items-center text-zinc-500 whitespace-nowrap">
              分组
            </span>
            <AdminSelect
              variant="embedded"
              ariaLabel="按分组渠道筛选"
              value={draft.channelId ?? ''}
              options={[
                { value: '', label: '全部分组（渠道）' },
                ...channels.map((ch) => ({ value: ch.id, label: ch.name })),
              ]}
              onChange={(val) => setDraft({ ...draft, channelId: val })}
              className="flex-1 min-w-0"
            />
          </div>
        </div>

        <div className="flex flex-wrap items-center justify-between gap-2.5 pt-0.5">
          <div className="flex flex-wrap items-center gap-2 text-xs">
            <button type="submit" disabled={loading} className={ADMIN_BTN_PRIMARY}>
              <Search className="w-3.5 h-3.5" />
              <span>查询</span>
            </button>
            <button type="button" onClick={handleReset} className={ADMIN_BTN_SECONDARY}>
              重置
            </button>
            <button
              type="button"
              onClick={handleExportCsv}
              disabled={logs.length === 0}
              className={ADMIN_BTN_SECONDARY}
            >
              <Download className="w-3.5 h-3.5" />
              <span>导出</span>
            </button>
          </div>

          <div className="flex flex-wrap items-center gap-2 text-xs">
            <div className="inline-flex items-center rounded-md border border-zinc-200 bg-zinc-50/80 p-0.5">
              {[
                { value: '', label: '全部状态' },
                { value: 'success', label: '成功' },
                { value: 'reserved', label: '预扣中' },
                { value: 'refunded', label: '已退回' },
              ].map((st) => (
                <button
                  key={st.label}
                  type="button"
                  onClick={() => {
                    const next = { ...draft, status: st.value, offset: 0 };
                    setDraft(next);
                    onChangeFilters(next);
                  }}
                  className={`px-2.5 py-1 rounded-[5px] transition-colors ${
                    (filters.status ?? '') === st.value
                      ? 'bg-white text-zinc-950 font-medium shadow-2xs border border-zinc-200/80'
                      : 'text-zinc-500 hover:text-zinc-900'
                  }`}
                >
                  {st.label}
                </button>
              ))}
            </div>
          </div>
        </div>
      </form>

      <div className={`${ADMIN_CARD_CLASS} overflow-hidden`}>
        <div className="px-4 py-3 border-b border-zinc-200 flex flex-wrap items-center justify-between gap-2 text-xs">
          <div className="flex items-center gap-3 text-zinc-600 tabular-nums">
            <span>
              当前展示 <span className="font-semibold text-zinc-950">{logs.length}</span> / 总计{' '}
              <span className="font-semibold text-zinc-950">{total}</span> 条
            </span>
            <span className="text-zinc-300">|</span>
            <span>
              本页实扣 <span className="font-semibold text-zinc-950 tabular-nums">{settledPoints.toFixed(2)}</span> 积分
            </span>
          </div>
          <button type="button" onClick={onRefresh} disabled={loading} className={ADMIN_BTN_SM}>
            <RefreshCw className={`w-3.5 h-3.5 ${loading ? 'animate-spin' : ''}`} />
            <span>实时刷新</span>
          </button>
        </div>

        {timelineBuckets.length > 0 && (
          <div className="px-4 py-2.5 border-b border-zinc-200 bg-zinc-50/40 flex items-end justify-between gap-4">
            <div className="h-8 flex items-end gap-1.5 flex-1 min-w-0">
              {timelineBuckets.map((b) => {
                const heightPct = maxBucket > 0 ? Math.max(20, Math.round((b.count / maxBucket) * 100)) : 25;
                return (
                  <div
                    key={b.label}
                    title={`${b.label}: ${b.count} 次`}
                    className={`w-2.5 shrink-0 rounded-t-[2px] ${b.hasFailure ? 'bg-zinc-600' : 'bg-zinc-400 hover:bg-zinc-800'}`}
                    style={{ height: `${heightPct}%` }}
                  />
                );
              })}
            </div>
            <span className="text-[11px] text-zinc-400 tabular-nums shrink-0">
              活跃时段 {timelineBuckets.length} 个
            </span>
          </div>
        )}

        <div className="overflow-x-auto">
          <table className="w-full text-left text-xs">
            <thead className="bg-zinc-50/80 text-zinc-500 border-b border-zinc-200 whitespace-nowrap">
              <tr className="divide-x divide-zinc-200/70">
                <th className="px-3 py-2.5 font-medium">时间</th>
                <th className="px-2 py-2.5 font-medium">分组</th>
                <th className="px-2 py-2.5 font-medium">令牌</th>
                <th className="px-2 py-2.5 font-medium">模型</th>
                <th className="px-2 py-2.5 font-medium">接口</th>
                <th className="px-2 py-2.5 font-medium">Token / 用量</th>
                <th className="px-2 py-2.5 font-medium">用户</th>
                <th className="px-2 py-2.5 font-medium text-right">积分</th>
                <th className="px-2 py-2.5 font-medium">IP</th>
                <th className="px-3 py-2.5 font-medium text-right">耗时</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-zinc-200/80">
              {logs.length === 0 ? (
                <tr>
                  <td colSpan={10} className="px-4 py-12 text-center text-zinc-500">
                    暂无匹配的 API 调用日志
                  </td>
                </tr>
              ) : (
                logs.map((row) => {
                  const st = statusIndicator(row.status);
                  const isReserved = row.status === 'reserved';
                  const pts = isReserved ? row.reservedPoints ?? row.points : row.points;
                  const targetReservationId = row.reservationId || (isReserved ? row.id : '');
                  const latencyPct = maxLatency > 0 && row.latencyMs > 0 ? Math.max(8, Math.round((row.latencyMs / maxLatency) * 100)) : 0;
                  const fullTime = formatAdminDateTime(row.createdAt);

                  return (
                    <tr key={row.id} className="divide-x divide-zinc-200/50 hover:bg-zinc-50/75 transition-colors">
                      <td className="px-3 py-2.5 whitespace-nowrap" title={fullTime}>
                        <div className="flex items-center gap-1.5 text-xs text-zinc-700 tabular-nums">
                          <span className={`h-2 w-2 rounded-[2px] shrink-0 ${st.dot}`} title={st.label} />
                          <span>{fullTime.slice(5)}</span>
                        </div>
                      </td>
                      <td className="px-2 py-2.5 whitespace-nowrap font-medium text-zinc-900 max-w-[90px] truncate" title={row.channelName || row.channelId}>
                        {row.channelName || row.channelId || '待路由'}
                      </td>
                      <td className="px-2 py-2.5 whitespace-nowrap max-w-[110px]">
                        <span className="font-mono text-zinc-800 block truncate" title={row.keyPrefix || row.keyId}>
                          {row.keyPrefix || row.keyId || '—'}
                        </span>
                        {row.keyNote && <div className="text-[10px] text-zinc-400 truncate">{row.keyNote}</div>}
                      </td>
                      <td className="px-2 py-2.5 whitespace-nowrap max-w-[115px]">
                        <span className="font-medium text-zinc-950 block truncate" title={row.model}>
                          {row.model}
                        </span>
                      </td>
                      <td className="px-2 py-2.5 whitespace-nowrap font-mono text-[11px] text-zinc-600 max-w-[125px] truncate" title={row.endpoint || ''}>
                        {row.endpoint || '—'}
                      </td>
                      <td className="px-2 py-2.5 whitespace-nowrap text-xs text-zinc-700 tabular-nums">
                        {renderTokenUsageCell(row)}
                      </td>
                      <td className="px-2 py-2.5 whitespace-nowrap text-zinc-700 max-w-[125px] truncate" title={row.userEmail || row.userId}>
                        {row.userEmail || row.userId || '—'}
                      </td>
                      <td className="px-2 py-2.5 whitespace-nowrap text-right font-medium text-zinc-950 tabular-nums">
                        {isReserved ? `冻结 ${pts.toFixed(3)}` : pts.toFixed(3)}
                      </td>
                      <td className="px-2 py-2.5 whitespace-nowrap font-mono text-[11px] text-zinc-600">
                        {row.clientIp || '—'}
                      </td>
                      <td className="px-3 py-2.5 whitespace-nowrap text-right">
                        <div className="inline-flex items-center justify-end gap-1.5">
                          {isReserved && row.canReconcile ? (
                            <button type="button" className={ADMIN_BTN_SM} onClick={() => setReviewRow(row)}>核对上游</button>
                          ) : isReserved && row.settlementIntent ? (
                            <span>{row.settlementIntent === 'awaiting' ? '等待上游' : '等待入账'}</span>
                          ) : isReserved && targetReservationId ? (
                            <button
                              type="button"
                              disabled={refundingId === targetReservationId}
                              onClick={() => void handleManualRefund(row)}
                              className={ADMIN_BTN_DANGER_SM}
                            >
                              <RotateCcw className="w-3 h-3" />
                              {refundingId === targetReservationId ? '退回中…' : '退回冻结'}
                            </button>
                          ) : (
                            <AdminBadge tone={st.tone}>{st.label}</AdminBadge>
                          )}
                          <span className="text-xs text-zinc-600 text-right tabular-nums">
                            {row.latencyMs > 0 ? `${row.latencyMs}ms` : '—'}
                          </span>
                          {latencyPct > 0 && (
                            <span className="hidden xl:inline-block w-8 h-1.5 rounded-full bg-zinc-100 overflow-hidden align-middle">
                              <span className="block h-full bg-zinc-700 rounded-full" style={{ width: `${latencyPct}%` }} />
                            </span>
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

        {/* 底部分页信息条 */}
        <div className="px-4 py-2.5 border-t border-zinc-200 bg-zinc-50/40 flex items-center justify-between text-[11px] text-zinc-500 tabular-nums">
          <span>
            第 {logs.length === 0 ? 0 : currentOffset + 1} – {currentOffset + logs.length} 条 · 共 {total} 条（已开启脱敏与零正文存盘）
          </span>
          {(total > pageSize || currentOffset > 0) && (
            <div className="flex items-center gap-1.5">
              <button
                type="button"
                disabled={currentOffset <= 0}
                onClick={() => onChangeFilters({ ...filters, offset: Math.max(0, currentOffset - pageSize) })}
                className={ADMIN_BTN_SM}
              >
                上一页
              </button>
              <button
                type="button"
                disabled={currentOffset + logs.length >= total}
                onClick={() => onChangeFilters({ ...filters, offset: currentOffset + pageSize })}
                className={ADMIN_BTN_SM}
              >
                下一页
              </button>
            </div>
          )}
        </div>
      </div>
    </div>
  );
}
