import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { createPortal } from 'react-dom';
import { Check, ChevronDown, RefreshCw, X } from 'lucide-react';
import {
  fetchRelayAccount,
  type RelayAccountResponse,
  type RelayUsageLogItem,
} from '@client/shared/api/authClient';
import { useAuthSession } from '@client/shared/hooks/useAuthSession';
import { useModalDialog } from '@client/shared/hooks/useModalDialog';
import { useScrollLock } from '@client/shared/hooks/useSafeTimeout';

interface PlatformQuotaModalProps {
  open: boolean;
  onClose: () => void;
}

type LogStatusFilter = 'all' | 'consumed' | 'refunded' | 'reserved';

const FILTER_OPTIONS: ReadonlyArray<{ id: LogStatusFilter; label: string }> = [
  { id: 'all', label: '全部' },
  { id: 'consumed', label: '已消耗' },
  { id: 'refunded', label: '已退回' },
  { id: 'reserved', label: '预冻中' },
];

const MODALITY_LABELS: Record<string, string> = {
  multimodal: '对话与多模态',
  image: '图像生成',
  video: '视频生成',
  voice: '语音合成',
};

function getLogCategory(status: string): Exclude<LogStatusFilter, 'all'> {
  if (status === 'refunded' || status === 'failed') return 'refunded';
  if (status === 'reserved' || status === 'pending') return 'reserved';
  return 'consumed';
}

function getStatusMeta(status: string): { label: string; textClass: string } {
  if (status === 'success' || status === 'settled') {
    return { label: '已消耗', textClass: 'text-slate-400 dark:text-[#8E939E]' };
  }
  if (status === 'refunded') {
    return { label: '失败已退回', textClass: 'text-emerald-600 dark:text-emerald-400' };
  }
  if (status === 'reserved' || status === 'pending') {
    return { label: '预冻中', textClass: 'text-sky-600 dark:text-sky-400' };
  }
  if (status === 'failed') {
    return { label: '已失败', textClass: 'text-rose-500 dark:text-rose-400' };
  }
  return { label: status, textClass: 'text-slate-400 dark:text-[#8E939E]' };
}

function formatPointsChange(item: RelayUsageLogItem): { text: string; cls: string } {
  const value = Math.abs(item.points).toFixed(2);
  if (item.status === 'refunded') {
    return item.points > 0
      ? { text: `+${value}`, cls: 'text-emerald-600 dark:text-emerald-400' }
      : { text: '已退回', cls: 'text-emerald-600 dark:text-emerald-400' };
  }
  if (item.status === 'failed') {
    return { text: '0.00', cls: 'text-slate-400 dark:text-[#8E939E]' };
  }
  if (item.status === 'success' || item.status === 'settled' || item.status === 'reserved') {
    return { text: `-${value}`, cls: 'text-slate-900 dark:text-[#EDEDEF]' };
  }
  return { text: value, cls: 'text-slate-700 dark:text-[#C5C8D2]' };
}

/**
 * 平台积分与调用明细弹窗（对标即梦点数用量极简结构）：
 * 聚焦可用积分、比例进度条、自绘圆角筛选下拉与 3 列清爽调用流水。
 */
export function PlatformQuotaModal({
  open,
  onClose,
}: PlatformQuotaModalProps) {
  const { authenticated, quota, refresh } = useAuthSession();
  const [account, setAccount] = useState<RelayAccountResponse | null>(null);
  const [loading, setLoading] = useState(false);
  const [errorText, setErrorText] = useState('');
  const [statusFilter, setStatusFilter] = useState<LogStatusFilter>('all');
  const [filterOpen, setFilterOpen] = useState(false);
  const filterWrapRef = useRef<HTMLDivElement>(null);

  const handleEscapeOrClose = useCallback(() => {
    if (filterOpen) {
      setFilterOpen(false);
      return;
    }
    onClose();
  }, [filterOpen, onClose]);

  const dialogRef = useModalDialog(open, handleEscapeOrClose);
  useScrollLock(open, 'body');

  const loadAccount = useCallback(async () => {
    if (!authenticated) {
      setAccount(null);
      return;
    }
    setLoading(true);
    setErrorText('');
    try {
      const [next] = await Promise.all([fetchRelayAccount(), refresh()]);
      setAccount(next);
    } catch (err) {
      setErrorText(err instanceof Error ? err.message : '读取平台积分明细失败');
    } finally {
      setLoading(false);
    }
  }, [authenticated, refresh]);

  useEffect(() => {
    if (open) {
      setStatusFilter('all');
      setFilterOpen(false);
      void loadAccount();
    }
  }, [open, loadAccount]);

  useEffect(() => {
    if (!filterOpen) return;
    const handleOutside = (event: PointerEvent) => {
      if (!filterWrapRef.current?.contains(event.target as Node | null)) {
        setFilterOpen(false);
      }
    };
    window.addEventListener('pointerdown', handleOutside);
    return () => window.removeEventListener('pointerdown', handleOutside);
  }, [filterOpen]);

  const activeKey = account?.activeKey ?? (
    quota?.hasActiveKey
      ? {
          keyPrefix: quota.keyPrefix || 'sk-bk-...',
          pointsAvailable: quota.pointsAvailable,
          pointsReserved: quota.pointsReserved,
          pointsUsed: quota.pointsUsed,
        }
      : null
  );
  const available = activeKey?.pointsAvailable ?? quota?.pointsAvailable ?? 0;
  const reserved = activeKey?.pointsReserved ?? quota?.pointsReserved ?? 0;
  const used = activeKey?.pointsUsed ?? quota?.pointsUsed ?? 0;
  const totalPool = Math.max(0.01, available + reserved + used);
  const availRatio = Math.min(100, Math.round((available / totalPool) * 100));
  const reservedRatio = Math.min(100 - availRatio, Math.round((reserved / totalPool) * 100));

  const filteredLogs = useMemo(() => {
    const logs = account?.recentLogs ?? [];
    if (statusFilter === 'all') return logs;
    return logs.filter(item => getLogCategory(item.status) === statusFilter);
  }, [account?.recentLogs, statusFilter]);

  const activeFilterLabel = FILTER_OPTIONS.find(opt => opt.id === statusFilter)?.label ?? '全部';

  if (!open || typeof document === 'undefined') return null;

  return createPortal(
    <div
      className="fixed inset-0 z-[110] flex items-center justify-center bg-black/55 p-4 backdrop-blur-sm"
      onClick={(e) => {
        if (e.target === e.currentTarget) onClose();
      }}
    >
      <div
        ref={dialogRef}
        role="dialog"
        aria-modal="true"
        aria-label="平台积分与调用"
        tabIndex={-1}
        className="flex max-h-[86vh] w-full max-w-[680px] flex-col overflow-hidden rounded-[22px] border border-slate-200/80 bg-white text-slate-900 shadow-[0_28px_80px_-20px_rgba(0,0,0,0.5)] outline-none dark:border-white/[0.08] dark:bg-[#222326] dark:text-[#EDEDEF]"
      >
        {/* 头部 */}
        <div className="flex items-center justify-between px-7 pt-6 pb-3">
          <h2 className="text-[18px] font-semibold tracking-tight text-slate-950 dark:text-white">
            平台积分与调用
          </h2>
          <button
            type="button"
            onClick={onClose}
            aria-label="关闭平台积分弹窗"
            className="inline-flex h-8 w-8 items-center justify-center rounded-full text-slate-400 transition hover:bg-slate-100 hover:text-slate-900 dark:text-[#989CA6] dark:hover:bg-white/[0.08] dark:hover:text-white"
          >
            <X className="h-4.5 w-4.5" />
          </button>
        </div>

        {/* 主体 */}
        <div className="flex-1 overflow-y-auto px-7 pb-7">
          {/* 额度总览 + 紫调进度条 */}
          <div className="pt-1">
            <div className="text-xs font-medium text-slate-500 dark:text-[#989CA6]">可用积分</div>
            <div className="mt-1 flex flex-wrap items-baseline justify-between gap-4">
              <div className="text-[32px] font-bold leading-tight tracking-tight tabular-nums text-slate-950 dark:text-white">
                {available.toFixed(2)}
              </div>
            </div>

            {/* 状态分布细条 */}
            <div className="mt-3.5 flex h-[3px] w-full overflow-hidden rounded-full bg-slate-100 dark:bg-white/[0.08]">
              <div
                className="h-full bg-gradient-to-r from-violet-500 to-purple-500 transition-all duration-300"
                style={{ width: `${availRatio}%` }}
              />
              {reservedRatio > 0 && (
                <div
                  className="h-full bg-sky-400 transition-all duration-300"
                  style={{ width: `${reservedRatio}%` }}
                />
              )}
            </div>

            {/* 细项指标 */}
            <div className="mt-3 flex flex-wrap items-center gap-x-5 gap-y-1.5 text-xs text-slate-500 dark:text-[#A4A8B3]">
              <span className="inline-flex items-center gap-1.5">
                <i className="h-2.5 w-[2.5px] rounded-full bg-violet-500" aria-hidden="true" />
                <span>可用积分</span>
                <strong className="font-medium tabular-nums text-slate-800 dark:text-[#EDEDEF]">
                  {available.toFixed(2)}
                </strong>
              </span>
              <span className="inline-flex items-center gap-1.5">
                <i className="h-2.5 w-[2.5px] rounded-full bg-sky-400" aria-hidden="true" />
                <span>在途预冻</span>
                <strong className="font-medium tabular-nums text-slate-800 dark:text-[#EDEDEF]">
                  {reserved.toFixed(2)}
                </strong>
              </span>
              <span className="inline-flex items-center gap-1.5">
                <i className="h-2.5 w-[2.5px] rounded-full bg-zinc-400 dark:bg-zinc-500" aria-hidden="true" />
                <span>累计已消耗</span>
                <strong className="font-medium tabular-nums text-slate-800 dark:text-[#EDEDEF]">
                  {used.toFixed(2)}
                </strong>
              </span>
            </div>
          </div>

          {/* 筛选下拉条 + 规则说明 */}
          <div className="mt-7 flex flex-wrap items-center justify-between gap-3">
            <div ref={filterWrapRef} className="relative">
              <button
                type="button"
                aria-haspopup="listbox"
                aria-expanded={filterOpen}
                aria-label="筛选调用状态"
                onClick={() => setFilterOpen(prev => !prev)}
                className="inline-flex h-9 min-w-[144px] items-center justify-between gap-3 rounded-xl border border-slate-200/85 bg-slate-100/80 px-3.5 text-xs font-medium text-slate-800 transition hover:bg-slate-200/60 dark:border-white/[0.06] dark:bg-white/[0.06] dark:text-[#EDEDEF] dark:hover:bg-white/[0.09]"
              >
                <span>{activeFilterLabel}</span>
                <ChevronDown className={`h-3.5 w-3.5 text-slate-400 transition-transform ${filterOpen ? 'rotate-180' : ''}`} />
              </button>

              {filterOpen && (
                <div
                  role="listbox"
                  aria-label="调用状态筛选选项"
                  className="absolute left-0 top-[calc(100%+6px)] z-20 w-[188px] rounded-2xl border border-slate-200/90 bg-white p-1.5 shadow-[0_14px_38px_rgba(15,23,42,0.14)] dark:border-white/[0.08] dark:bg-[#232428] dark:shadow-[0_18px_48px_rgba(0,0,0,0.55)] animate-fade-in"
                >
                  {FILTER_OPTIONS.map((opt) => {
                    const selected = opt.id === statusFilter;
                    return (
                      <button
                        key={opt.id}
                        type="button"
                        role="option"
                        aria-selected={selected}
                        onClick={() => {
                          setStatusFilter(opt.id);
                          setFilterOpen(false);
                        }}
                        className={`flex w-full items-center justify-between rounded-xl px-3 py-2 text-xs transition ${
                          selected
                            ? 'bg-slate-100 font-medium text-slate-900 dark:bg-white/[0.09] dark:text-white'
                            : 'text-slate-600 hover:bg-slate-50 hover:text-slate-900 dark:text-[#C5C8D2] dark:hover:bg-white/[0.05] dark:hover:text-white'
                        }`}
                      >
                        <span>{opt.label}</span>
                        {selected && <Check className="h-3.5 w-3.5 text-slate-900 dark:text-white" />}
                      </button>
                    );
                  })}
                </div>
              )}
            </div>

            <div className="flex items-center gap-3 text-[11.5px] text-slate-400 dark:text-[#8E939E]">
              <span>¥1 = 10 积分 · 失败自动退回</span>
              <button
                type="button"
                disabled={loading}
                onClick={() => void loadAccount()}
                className="inline-flex items-center gap-1 rounded-lg px-2 py-1 text-xs font-medium text-slate-500 transition hover:bg-slate-100 hover:text-slate-900 disabled:opacity-50 dark:text-[#B8BDC7] dark:hover:bg-white/[0.08] dark:hover:text-white"
              >
                <RefreshCw className={`h-3 w-3 ${loading ? 'animate-spin' : ''}`} />
                <span>刷新</span>
              </button>
            </div>
          </div>

          {errorText && (
            <p role="alert" className="mt-3 text-xs text-rose-600 dark:text-rose-400">
              {errorText}
            </p>
          )}

          <div className="mt-3.5 overflow-hidden rounded-2xl border border-slate-200/75 bg-slate-50/65 dark:border-white/[0.05] dark:bg-white/[0.035]">
            <div className="grid grid-cols-[1.6fr_1.1fr_0.75fr] items-center border-b border-slate-200/60 px-5 pt-4 pb-3 text-xs font-medium text-slate-400 dark:border-white/[0.05] dark:text-[#8E939E]">
              <span>调用项目</span>
              <span>创建时间</span>
              <span className="text-right">积分变化</span>
            </div>

            {loading && !account ? (
              <div className="py-14 text-center text-xs text-slate-400 dark:text-[#787C86]">
                正在读取调用明细…
              </div>
            ) : filteredLogs.length === 0 ? (
              <div className="py-14 text-center text-xs text-slate-400 dark:text-[#787C86]">
                {activeKey ? '暂无符合条件的算力调用明细' : '暂无可用算力配额记录'}
              </div>
            ) : (
              <div>
                {filteredLogs.slice(0, 20).map((item) => {
                  const statusMeta = getStatusMeta(item.status);
                  const modalityLabel = MODALITY_LABELS[item.modality] || item.modality;
                  const points = formatPointsChange(item);
                  return (
                    <div
                      key={item.id}
                      className="grid grid-cols-[1.6fr_1.1fr_0.75fr] items-center px-5 py-3.5 text-xs"
                    >
                      <div className="min-w-0 pr-3">
                        <div className="truncate text-[13px] font-medium text-slate-900 dark:text-[#EDEDEF]">
                          {item.model}
                        </div>
                        <div className="mt-0.5 flex items-center gap-1.5 text-[11px] text-slate-400 dark:text-[#8E939E]">
                          <span>{modalityLabel}</span>
                          <span>·</span>
                          <span className={statusMeta.textClass}>{statusMeta.label}</span>
                        </div>
                      </div>
                      <span className="text-xs tabular-nums text-slate-500 dark:text-[#A4A8B3]">
                        {item.createdAt ? item.createdAt.replace('T', ' ').slice(0, 16) : '—'}
                      </span>
                      <span className={`text-right text-[13px] font-medium tabular-nums ${points.cls}`}>
                        {points.text}
                      </span>
                    </div>
                  );
                })}
                <div className="flex flex-col items-center gap-2 pt-4 pb-6 text-[11px] text-slate-400 dark:text-[#787C86]">
                  <span className="h-px w-8 bg-slate-200 dark:bg-white/[0.08]" aria-hidden="true" />
                  <span>已显示最近 {Math.min(filteredLogs.length, 20)} 条记录</span>
                </div>
              </div>
            )}
          </div>
        </div>
      </div>
    </div>,
    document.body,
  );
}
