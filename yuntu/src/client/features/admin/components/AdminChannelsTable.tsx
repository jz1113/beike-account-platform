import type { RelayChannelRecord } from '@shared/contracts/admin';
import {
  AlertTriangle,
  Check,
  Copy,
  Network,
  Power,
  RefreshCw,
  Trash2,
  Wrench,
} from 'lucide-react';
import { formatAdminDateTime } from '../api/adminClient';
import { ADMIN_BTN_DANGER_SM, ADMIN_BTN_SM, ADMIN_CARD_CLASS, AdminBadge, AdminSelect } from './adminUi';

const PAGE_SIZE_OPTIONS = [
  { value: '25', label: '25' },
  { value: '50', label: '50' },
  { value: '100', label: '100' },
] as const;

function syncModeLabel(mode?: string): string {
  switch (mode) {
    case 'user_self':
    case 'token_quota':
    case 'auto':
      return '账户查额';
    default:
      return '本地账本';
  }
}

interface Props {
  rows: RelayChannelRecord[];
  filteredTotal: number;
  page: number;
  pageSize: number;
  totalPages: number;
  syncingChannelId: string | null;
  togglingChannelId: string | null;
  copiedUrlId: string | null;
  onCopyUrl: (ch: RelayChannelRecord) => void;
  onSyncOne: (ch: RelayChannelRecord) => void;
  onEdit: (ch: RelayChannelRecord) => void;
  onOpenBindings: (channelId: string) => void;
  onToggleStatus: (ch: RelayChannelRecord) => void;
  onDelete: (ch: RelayChannelRecord) => void;
  onChangePage: (page: number) => void;
  onChangePageSize: (size: number) => void;
}

/** 算力渠道结构化单行列表（左对齐文本身份 + 右对齐额度指标 + 精简三操作）。 */
export function AdminChannelsTable({
  rows,
  filteredTotal,
  page,
  pageSize,
  totalPages,
  syncingChannelId,
  togglingChannelId,
  copiedUrlId,
  onCopyUrl,
  onSyncOne,
  onEdit,
  onOpenBindings,
  onToggleStatus,
  onDelete,
  onChangePage,
  onChangePageSize,
}: Props) {
  return (
    <div className={`${ADMIN_CARD_CLASS} overflow-hidden`}>
      <div className="overflow-x-auto">
        <table className="w-full border-collapse text-left text-[13px]">
          <thead>
            <tr className="bg-zinc-50/90 text-xs font-medium text-zinc-500 border-b border-zinc-200 divide-x divide-zinc-200/70 whitespace-nowrap">
              <th className="px-4 py-3 text-left">渠道名称</th>
              <th className="px-3.5 py-3 text-left">接入地址</th>
              <th className="px-3.5 py-3 text-left">密钥</th>
              <th className="px-3.5 py-3 text-right">剩余额度</th>
              <th className="px-3 py-3 text-center">绑定模型</th>
              <th className="px-3.5 py-3 text-right">可用率 / 延迟</th>
              <th className="px-4 py-3 text-right">操作</th>
            </tr>
          </thead>
          <tbody className="divide-y divide-zinc-200/75">
            {rows.length === 0 ? (
              <tr>
                <td colSpan={7} className="px-4 py-12 text-center text-xs text-zinc-500">
                  暂无匹配的算力渠道记录
                </td>
              </tr>
            ) : (
              rows.map((ch) => {
                const bindings = ch.bindings ?? [];
                const passedCount = bindings.filter(
                  (b) => b.verifiedStatus === 'passed' || b.verifiedStatus === 'bypassed',
                ).length;
                const survivalPct = Math.max(0, Math.min(100, ch.successRate * 100));
                const mode = ch.balanceQueryMode || 'none';
                const modeTag = syncModeLabel(mode);
                const isLocalLedger = mode === 'none' || mode === 'usage_only';
                const isAbnormalQuota =
                  !isLocalLedger &&
                  ch.quotaPerUsd > 0 &&
                  ch.quotaPerUsd !== 500000 &&
                  ch.balanceCnyCents >= 100_000_000;
                const isUnlimitedHint =
                  !isLocalLedger &&
                  Boolean(ch.balanceSyncNote && ch.balanceSyncNote.includes('无限额度')) &&
                  ch.balanceCnyCents === 0;
                const syncHint = ch.balanceSyncError
                  ? `同步异常：${ch.balanceSyncError}`
                  : isAbnormalQuota
                    ? `配额换算基数为 ${ch.quotaPerUsd}（New-API 标准 500000），点渠道名称编辑可一键恢复`
                    : isLocalLedger
                      ? (ch.spentYuan ?? 0) > 0
                        ? `本地账本扣减 · 累计已耗 ¥${(ch.spentYuan ?? 0).toFixed(4)}`
                        : '本地账本扣减（调用后自动扣减）'
                      : ch.balanceSyncNote
                        ? ch.balanceSyncAt
                          ? `${ch.balanceSyncNote} · ${formatAdminDateTime(ch.balanceSyncAt)}`
                          : ch.balanceSyncNote
                        : ch.balanceSyncAt
                          ? `${modeTag} · 最近同步 ${formatAdminDateTime(ch.balanceSyncAt)}`
                          : modeTag;
                const keyHint = `共 ${ch.keyCount} 把密钥${ch.hasSystemToken ? ' · 已配系统令牌' : ''}`;
                const isEnabled = ch.status === 'enabled';
                const isSyncing = syncingChannelId === ch.id;
                const isToggling = togglingChannelId === ch.id;

                return (
                  <tr
                    key={ch.id}
                    className={`divide-x divide-zinc-200/60 hover:bg-zinc-50/75 transition-colors ${
                      !isEnabled ? 'opacity-65 bg-zinc-50/30' : ''
                    }`}
                  >
                    {/* 1. 渠道名称 */}
                    <td className="px-4 py-3.5 align-middle whitespace-nowrap min-w-[160px]">
                      <div className="flex items-center gap-2">
                        <span
                          className={`h-2 w-2 rounded-full shrink-0 ${
                            isEnabled ? 'bg-emerald-500' : 'bg-zinc-300'
                          }`}
                          title={isEnabled ? '已启用' : '已停用'}
                        />
                        <button
                          type="button"
                          onClick={() => onEdit(ch)}
                          className="font-semibold text-[13px] text-zinc-950 hover:underline text-left truncate max-w-[140px]"
                        >
                          {ch.name}
                        </button>
                        {!isEnabled && <AdminBadge tone="neutral">已停用</AdminBadge>}
                      </div>
                    </td>

                    {/* 2. 接入地址 */}
                    <td className="px-3.5 py-3.5 align-middle min-w-[205px] max-w-[260px]">
                      <div className="flex items-center gap-1.5 group">
                        <span className="truncate font-mono text-xs text-zinc-700" title={ch.baseUrl}>
                          {ch.baseUrl}
                        </span>
                        <button
                          type="button"
                          onClick={() => onCopyUrl(ch)}
                          aria-label={`复制 ${ch.name} 接入地址`}
                          title="复制地址"
                          className="p-1 rounded text-zinc-300 opacity-0 group-hover:opacity-100 hover:bg-zinc-100 hover:text-zinc-700 transition-all shrink-0"
                        >
                          {copiedUrlId === ch.id ? (
                            <Check className="w-3 h-3 text-emerald-600" />
                          ) : (
                            <Copy className="w-3 h-3" />
                          )}
                        </button>
                      </div>
                    </td>

                    {/* 3. 密钥（单行） */}
                    <td className="px-3.5 py-3.5 align-middle whitespace-nowrap min-w-[130px]" title={keyHint}>
                      <div className="inline-flex items-center gap-1.5 font-mono text-xs text-zinc-900">
                        <span>{ch.maskedKeys[0] || '未配置'}</span>
                        {ch.keyCount > 1 && (
                          <span className="rounded bg-zinc-100 px-1.5 py-0.5 text-[11px] font-sans text-zinc-500 tabular-nums">
                            +{ch.keyCount - 1}
                          </span>
                        )}
                      </div>
                    </td>

                    {/* 4. 剩余额度（单行） */}
                    <td
                      className="px-3.5 py-3.5 text-right align-middle whitespace-nowrap min-w-[135px] tabular-nums"
                      title={syncHint}
                    >
                      {isLocalLedger ? (
                        <div className="inline-flex items-center justify-end gap-1.5">
                          <span className="text-[13px] font-semibold text-zinc-950">
                            ¥{(ch.balanceCnyCents / 100).toFixed(2)}
                          </span>
                          <span className="rounded bg-zinc-100 px-1.5 py-0.5 text-[10px] font-medium text-zinc-500">
                            账本
                          </span>
                        </div>
                      ) : (
                        <div className="inline-flex items-center justify-end gap-1.5">
                          {(ch.balanceSyncError || isAbnormalQuota) && (
                            <AlertTriangle
                              className={`w-3.5 h-3.5 shrink-0 ${
                                ch.balanceSyncError ? 'text-red-500' : 'text-amber-500'
                              }`}
                            />
                          )}
                          {isUnlimitedHint ? (
                            <AdminBadge tone="info">无限额</AdminBadge>
                          ) : (
                            <span className="text-[13px] font-semibold text-zinc-950">
                              ¥{(ch.balanceCnyCents / 100).toFixed(2)}
                            </span>
                          )}
                          <button
                            type="button"
                            onClick={() => onSyncOne(ch)}
                            disabled={isSyncing}
                            title={`同步余额（${syncHint}）`}
                            aria-label={`同步 ${ch.name} 余额`}
                            className="p-1 rounded text-zinc-400 hover:bg-zinc-100 hover:text-zinc-900 disabled:opacity-50 transition-colors"
                          >
                            <RefreshCw className={`w-3 h-3 ${isSyncing ? 'animate-spin text-sky-600' : ''}`} />
                          </button>
                        </div>
                      )}
                    </td>

                    {/* 5. 绑定模型（单行胶囊） */}
                    <td className="px-3.5 py-3.5 text-center align-middle whitespace-nowrap min-w-[120px]">
                      <button
                        type="button"
                        onClick={() => onOpenBindings(ch.id)}
                        className="inline-flex items-center justify-center gap-1.5 h-7 px-2.5 rounded-md border border-zinc-200 bg-zinc-50/80 hover:bg-zinc-100 text-xs font-medium text-zinc-900 tabular-nums transition-colors"
                        title="管理该渠道绑定的模型映射"
                      >
                        <Network className="w-3 h-3 text-zinc-500" />
                        <span>{bindings.length} 个</span>
                        <span className="text-[11px] text-zinc-400">{passedCount} 过</span>
                      </button>
                    </td>

                    {/* 6. 可用率 / 延迟（单行） */}
                    <td className="px-3.5 py-3.5 text-right align-middle whitespace-nowrap min-w-[115px] tabular-nums">
                      <span
                        className={`text-[13px] font-semibold ${
                          survivalPct >= 95
                            ? 'text-emerald-700'
                            : survivalPct >= 75
                              ? 'text-amber-600'
                              : 'text-red-600'
                        }`}
                      >
                        {survivalPct.toFixed(1)}%
                      </span>
                      {ch.avgLatencyMs > 0 && (
                        <span className="ml-1.5 text-xs text-zinc-400">{ch.avgLatencyMs}ms</span>
                      )}
                    </td>

                    {/* 7. 操作（编辑 / 停用或启用 / 删除） */}
                    <td className="px-4 py-3.5 text-right align-middle whitespace-nowrap min-w-[180px]">
                      <div className="inline-flex items-center justify-end gap-1.5">
                        <button
                          type="button"
                          onClick={() => onEdit(ch)}
                          disabled={isToggling}
                          className={ADMIN_BTN_SM}
                        >
                          <Wrench className="w-3 h-3 text-zinc-600" />
                          <span>编辑</span>
                        </button>
                        <button
                          type="button"
                          onClick={() => onToggleStatus(ch)}
                          disabled={isToggling}
                          className={ADMIN_BTN_SM}
                          title={isEnabled ? '停用此渠道' : '启用此渠道'}
                        >
                          <Power className={`w-3 h-3 ${isEnabled ? 'text-zinc-500' : 'text-emerald-600'}`} />
                          <span>{isEnabled ? '停用' : '启用'}</span>
                        </button>
                        <button
                          type="button"
                          onClick={() => onDelete(ch)}
                          disabled={isToggling}
                          className={ADMIN_BTN_DANGER_SM}
                          title="删除渠道"
                        >
                          <Trash2 className="w-3 h-3" />
                          <span>删除</span>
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

      {filteredTotal > 25 && (
        <div className="px-4 py-3 border-t border-zinc-200 bg-zinc-50/40 flex flex-wrap items-center justify-between gap-2 text-xs text-zinc-500">
          <span className="tabular-nums">
            显示 {(page - 1) * pageSize + 1}–{Math.min(page * pageSize, filteredTotal)} 条，共 {filteredTotal} 个渠道
          </span>
          <div className="flex items-center gap-2">
            <span>每页</span>
            <AdminSelect
              value={String(pageSize)}
              options={PAGE_SIZE_OPTIONS}
              onChange={(val) => onChangePageSize(Number(val) || 25)}
              size="sm"
              ariaLabel="每页条数"
            />
            <span className="tabular-nums">
              第 {page} / {totalPages} 页
            </span>
            <button type="button" disabled={page <= 1} onClick={() => onChangePage(page - 1)} className={ADMIN_BTN_SM}>
              上一页
            </button>
            <button
              type="button"
              disabled={page >= totalPages}
              onClick={() => onChangePage(page + 1)}
              className={ADMIN_BTN_SM}
            >
              下一页
            </button>
          </div>
        </div>
      )}
    </div>
  );
}
