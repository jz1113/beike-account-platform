import type { AdminLogRow } from '@shared/contracts/admin';

export function statusIndicator(status: string): { dot: string; label: string; tone: 'success' | 'warning' | 'info' | 'danger' } {
  switch (status) {
    case 'success':
      return { dot: 'bg-emerald-500', label: '成功', tone: 'success' };
    case 'reserved':
      return { dot: 'bg-sky-500', label: '预扣中', tone: 'info' };
    case 'refunded':
      return { dot: 'bg-amber-500', label: '已退回', tone: 'warning' };
    default:
      return { dot: 'bg-red-500', label: status || '失败', tone: 'danger' };
  }
}

export function formatTokenUsage(row: AdminLogRow): string {
  const inTok = row.promptTokens ?? 0;
  const outTok = row.completionTokens ?? 0;
  const total = row.totalTokens ?? inTok + outTok;
  if (total > 0) {
    return `入 ${inTok.toLocaleString()} / 出 ${outTok.toLocaleString()} (共 ${total.toLocaleString()})`;
  }
  const units = row.units ?? 0;
  if (row.modality === 'multimodal') {
    if (row.status === 'success' && row.points > 0) {
      return '未上报 Token（兜底计费）';
    }
    return '—';
  }
  if (units > 0) {
    const unitLabel = row.modality === 'image' ? '张' : row.modality === 'video' ? '秒' : '次';
    return `${Number.isInteger(units) ? units : units.toFixed(1)} ${unitLabel}`;
  }
  return '—';
}

export function renderTokenUsageCell(row: AdminLogRow) {
  const inTok = row.promptTokens ?? 0;
  const outTok = row.completionTokens ?? 0;
  const total = row.totalTokens ?? inTok + outTok;
  if (total > 0) {
    return (
      <div>
        <div className="font-medium text-zinc-900">
          入 {inTok.toLocaleString()} · 出 {outTok.toLocaleString()}
        </div>
        <div className="text-[11px] text-zinc-400">共 {total.toLocaleString()} tokens</div>
      </div>
    );
  }
  if (row.modality === 'multimodal') {
    if (row.status === 'success' && row.points > 0) {
      return (
        <span className="text-[11px] text-amber-600" title="上游未返回 Token 明细，已按保底单价或预扣比例结算">
          未上报（兜底计费）
        </span>
      );
    }
    return '—';
  }
  return formatTokenUsage(row);
}

export function csvCell(value: unknown): string {
  const str = String(value ?? '').replace(/"/g, '""');
  return `"${str}"`;
}
