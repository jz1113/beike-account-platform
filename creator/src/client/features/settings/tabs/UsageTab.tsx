import { useI18n, type SupportedLocale, type TranslationKey } from '@client/shared/i18n';
import { useEffect, useMemo, useRef, useState, type FormEvent } from 'react';
import { ChevronDown, KeyRound, ListOrdered } from 'lucide-react';
import {
  AuthApiError, bindRelayKey, fetchRelayAccount, redeemRelayCode, type UserBoundKeyRecord,
} from '@client/shared/api/authClient';
import { getQuotaToRmbRatio, getUsageLogs, USAGE_LOG_EVENT } from '@client/shared/utils/usageTracker';
import { buildUsageSummary, type UsageRange, type UsageSummary } from '@client/shared/utils/usageSummary';
import { useAuthSession } from '@client/shared/hooks/useAuthSession';
import { PlatformQuotaModal } from '../components/models/PlatformQuotaModal';
import { buildUsageHeatmap, type UsageHeatmapCell } from '../model/usageHeatmap';

const RANGES = ['today', '30d', '90d', '1y', 'all'] as const satisfies readonly UsageRange[];

export function QuotaOverviewCard() {
  const { authenticated, user, quota, enterpriseMode, refresh } = useAuthSession();
  const [accountKey, setAccountKey] = useState<UserBoundKeyRecord | null>(null);
  const [quotaModalOpen, setQuotaModalOpen] = useState(false);
  const [cardInput, setCardInput] = useState('');
  const [bindingCard, setBindingCard] = useState(false);
  const [cardFeedback, setCardFeedback] = useState<{ type: 'ok' | 'err'; text: string } | null>(null);

  const [redeemInput, setRedeemInput] = useState('');
  const [redeeming, setRedeeming] = useState(false);
  const [redeemFeedback, setRedeemFeedback] = useState<{ type: 'ok' | 'err'; text: string } | null>(null);
  const accountRevision = useRef(0);

  const isEnterpriseManaged = Boolean(enterpriseMode && user?.accountType !== 'c_user');

  useEffect(() => {
    if (!authenticated) {
      setAccountKey(null);
      return;
    }
    let cancelled = false;
    const revision = ++accountRevision.current;
    void fetchRelayAccount()
      .then((res) => { if (!cancelled && revision === accountRevision.current) setAccountKey(res.activeKey); })
      .catch(() => {});
    return () => { cancelled = true; };
  }, [authenticated, user?.id, quota?.microsTotal, quota?.keyId]);

  const activeKey = accountKey?.boundUserId === user?.id ? accountKey : null;
  const hasKey = Boolean(authenticated && (quota?.hasActiveKey || activeKey));
  const displayedQuota = activeKey && !isEnterpriseManaged && (
    !quota?.hasActiveKey || quota.keyId !== activeKey.id || quota.microsTotal !== activeKey.microsTotal
  ) ? activeKey : quota ?? activeKey;
  const available = displayedQuota?.pointsAvailable ?? 0;
  const total = displayedQuota?.pointsTotal ?? 0;
  const used = displayedQuota?.pointsUsed ?? 0;

  const updateActiveKey = (key: UserBoundKeyRecord) => {
    accountRevision.current++;
    setAccountKey(key);
  };

  const handleBindCard = async (event: FormEvent) => {
    event.preventDefault();
    if (bindingCard || redeeming) return;
    const trimmed = cardInput.trim();
    if (!trimmed) {
      setCardFeedback({ type: 'err', text: '请输入管理员发放的 sk-bk-... 专属算力卡密' });
      return;
    }
    setCardFeedback(null);
    setBindingCard(true);
    try {
      const res = await bindRelayKey(trimmed);
      setCardInput('');
      updateActiveKey(res.activeKey);
      await refresh();
      setCardFeedback({ type: 'ok', text: `已成功绑定算力卡 ${res.activeKey.keyPrefix}` });
    } catch (err) {
      if (err instanceof AuthApiError && err.code === 'KEY_HAS_BALANCE_OR_ACTIVE_RESERVATION') {
        setCardFeedback({ type: 'err', text: err.message });
      } else {
        setCardFeedback({ type: 'err', text: err instanceof Error ? err.message : '绑定算力卡失败' });
      }
    } finally {
      setBindingCard(false);
    }
  };

  const handleRedeem = async (event: FormEvent) => {
    event.preventDefault();
    const code = redeemInput.trim();
    if (!code || redeeming || bindingCard) return;
    setRedeeming(true);
    setRedeemFeedback(null);
    try {
      // 智能识别：sk-bk- 开头为专属算力卡，仍走绑定接口；bk_rdm_ 开头为一次性兑换码
      if (/^sk-bk-/i.test(code)) {
        const bound = await bindRelayKey(code);
        updateActiveKey(bound.activeKey);
        setRedeemInput('');
        setRedeemFeedback({ type: 'ok', text: `识别为专属算力卡，已绑定 ${bound.activeKey.keyPrefix}` });
        await refresh();
        return;
      }
      if (!/^bk_rdm_/i.test(code)) {
        setRedeemFeedback({ type: 'err', text: '卡密格式不正确：一次性兑换码以 bk_rdm_ 开头，专属算力卡以 sk-bk- 开头' });
        return;
      }
      const receipt = await redeemRelayCode(code);
      updateActiveKey(receipt.activeKey);
      setRedeemInput('');
      setRedeemFeedback({ type: 'ok', text: `已兑换 ${receipt.points.toLocaleString('zh-CN', { maximumFractionDigits: 6 })} 积分` });
      await refresh();
    } catch (err) {
      setRedeemFeedback({ type: 'err', text: err instanceof Error ? err.message : '卡密兑换失败' });
    } finally {
      setRedeeming(false);
    }
  };

  return (
    <section
      aria-label="创作算力概览"
      className="mb-5 rounded-2xl border border-slate-200/85 bg-gradient-to-br from-slate-50 to-slate-100/70 px-5 py-4 dark:border-white/10 dark:from-white/[0.04] dark:to-white/[0.02]"
    >
      <div className="flex flex-wrap items-center justify-between gap-4">
        <div className="grid min-w-[240px] flex-1 grid-cols-3 gap-4">
          <div>
            <div className="text-[11.5px] font-medium text-slate-500 dark:text-slate-400">可用积分</div>
            <div className="mt-1 text-xl font-semibold leading-tight tabular-nums text-blue-600 dark:text-blue-400">
              {hasKey ? available.toFixed(2) : '0.00'}
            </div>
          </div>
          <div>
            <div className="text-[11.5px] font-medium text-slate-500 dark:text-slate-400">已消耗积分</div>
            <div className="mt-1 text-xl font-semibold leading-tight tabular-nums text-slate-800 dark:text-slate-200">
              {hasKey ? used.toFixed(2) : '0.00'}
            </div>
          </div>
          <div>
            <div className="text-[11.5px] font-medium text-slate-500 dark:text-slate-400">总额度配额</div>
            <div className="mt-1 text-xl font-semibold leading-tight tabular-nums text-slate-800 dark:text-slate-200">
              {hasKey ? total.toFixed(2) : '0.00'}
            </div>
          </div>
        </div>
        {authenticated && (
          <button
            type="button"
            onClick={() => setQuotaModalOpen(true)}
            className="inline-flex h-8 shrink-0 items-center gap-1.5 rounded-lg border border-slate-200 bg-white px-3 text-xs font-medium text-slate-700 transition hover:bg-slate-50 dark:border-white/15 dark:bg-white/5 dark:text-slate-200 dark:hover:bg-white/10 cursor-pointer"
          >
            <ListOrdered className="h-3.5 w-3.5" />
            <span>调用明细</span>
          </button>
        )}
      </div>

      {authenticated && activeKey && ((activeKey.grantPoints ?? 0) > 0 || (activeKey.purchasedPoints ?? 0) > 0) && (
        <div className="mt-2 flex flex-wrap gap-x-4 gap-y-1 text-xs tabular-nums text-slate-500 dark:text-slate-400">
          <span>赠送额度 {(activeKey.grantPoints ?? 0).toFixed(2)} 积分</span>
          <span>充值兑换额度 {(activeKey.purchasedPoints ?? 0).toFixed(2)} 积分</span>
        </div>
      )}

      {authenticated && user && !isEnterpriseManaged && (
        <form onSubmit={handleRedeem} className="mt-3.5 border-t border-slate-200/75 pt-3 dark:border-white/10">
          <div className="flex flex-wrap items-center gap-2">
            <input
              aria-label="一次性兑换卡密"
              type="password"
              autoComplete="off"
              spellCheck={false}
              maxLength={128}
              value={redeemInput}
              disabled={redeeming}
              onChange={(event) => setRedeemInput(event.target.value)}
              placeholder="粘贴 bk_rdm_... 一次性兑换码（亦可粘贴 sk-bk-... 专属卡）"
              className="h-8 min-w-[210px] flex-1 rounded-lg border border-slate-200 bg-white px-3 text-xs text-slate-900 placeholder:text-slate-400 focus:border-blue-500 focus:outline-none dark:border-white/15 dark:bg-white/[0.06] dark:text-white"
            />
            <button
              type="submit"
              disabled={redeeming || bindingCard || !redeemInput.trim()}
              className="inline-flex h-8 shrink-0 items-center rounded-lg bg-blue-600 px-3.5 text-xs font-medium text-white transition hover:bg-blue-700 disabled:opacity-60 cursor-pointer"
            >
              {redeeming ? '兑换中...' : '兑换积分'}
            </button>
          </div>
          {redeemFeedback && (
            <div role="status" className={`mt-1.5 text-xs ${redeemFeedback.type === 'ok' ? 'text-emerald-600 dark:text-emerald-400' : 'text-rose-600 dark:text-rose-400'}`}>
              {redeemFeedback.text}
            </div>
          )}
        </form>
      )}

      {authenticated && user && !isEnterpriseManaged && (
        <form onSubmit={handleBindCard} className="mt-3.5 border-t border-slate-200/75 pt-3 dark:border-white/10">
          <div className="flex flex-wrap items-center gap-2">
            <div className="relative min-w-[210px] flex-1">
              <KeyRound className="pointer-events-none absolute left-2.5 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-slate-400" />
              <input
                type="password"
                aria-label="专属算力卡密"
                autoComplete="off"
                spellCheck={false}
                value={cardInput}
                disabled={bindingCard || redeeming}
                onChange={(e) => setCardInput(e.target.value)}
                placeholder={hasKey ? '更换新算力卡密 (sk-bk-...)' : '粘贴 sk-bk-... 专属算力卡密'}
                className="h-8 w-full rounded-lg border border-slate-200 bg-white pl-8 pr-3 text-xs text-slate-900 placeholder:text-slate-400 focus:border-blue-500 focus:outline-none dark:border-white/15 dark:bg-white/[0.06] dark:text-white"
              />
            </div>
            <button
              type="submit"
              disabled={bindingCard || redeeming}
              className="inline-flex h-8 shrink-0 items-center rounded-lg bg-slate-900 px-3.5 text-xs font-medium text-white transition hover:bg-slate-800 disabled:opacity-60 dark:bg-white dark:text-slate-900 dark:hover:bg-zinc-200 cursor-pointer"
            >
              {bindingCard ? '校验中...' : hasKey ? '更换算力卡' : '绑定算力卡'}
            </button>
          </div>
          {cardFeedback && (
            <div
              role="status"
              className={`mt-1.5 text-[11.5px] font-medium ${
                cardFeedback.type === 'ok' ? 'text-emerald-600 dark:text-emerald-400' : 'text-rose-600 dark:text-rose-400'
              }`}
            >
              {cardFeedback.text}
            </div>
          )}
        </form>
      )}

      <PlatformQuotaModal
        open={quotaModalOpen}
        onClose={() => setQuotaModalOpen(false)}
      />
    </section>
  );
}

function CreatorMilestones({
  usageRange,
  setUsageRange,
  usageSummary,
}: {
  usageRange: UsageRange;
  setUsageRange: (range: UsageRange) => void;
  usageSummary: UsageSummary;
}) {
  const { t, locale } = useI18n();
  const [open, setOpen] = useState(false);
  const rootRef = useRef<HTMLDivElement>(null);
  useEffect(() => {
    if (!open) return;
    const close = (event: MouseEvent) => {
      if (!rootRef.current?.contains(event.target as Node)) setOpen(false);
    };
    window.addEventListener('mousedown', close);
    return () => window.removeEventListener('mousedown', close);
  }, [open]);
  const rangeLabels: Record<UsageRange, string> = {
    today: t('assets.timeline.today'), '30d': t('canvas.lastDays', { days: 30 }),
    '90d': t('canvas.lastDays', { days: 90 }), '1y': t('settings.usage.lastYear'), all: t('canvas.allTime'),
  };
  const metrics = [
    { label: t('settings.usage.images'), value: usageSummary.imageCount.toLocaleString(locale), unit: locale === 'zh-CN' ? '张' : '' },
    { label: t('settings.usage.videos'), value: usageSummary.videoCount.toLocaleString(locale), unit: locale === 'zh-CN' ? '支' : '' },
    { label: t('settings.usage.tokens'), value: usageSummary.totalTokens.toLocaleString(locale) },
    { label: t('settings.usage.currentStreak'), value: t('settings.usage.days', { count: usageSummary.currentStreakDays }) },
    { label: t('settings.usage.longestStreak'), value: t('settings.usage.days', { count: usageSummary.longestStreakDays }) },
  ];

  return (
    <section className="settings-milestone-wrap" aria-label={t('settings.usage.milestones')}>
      <div className="settings-milestone-head">
        <h3>{t('settings.usage.milestones')}</h3>
        <div className="settings-range" ref={rootRef}>
          <button type="button" aria-expanded={open} aria-haspopup="listbox" onClick={() => setOpen(value => !value)}>
            <span>{rangeLabels[usageRange]}</span><ChevronDown className="h-3.5 w-3.5" />
          </button>
          {open && (
            <div role="listbox" aria-label={t('settings.usage.timeRange')}>
              {RANGES.map(id => (
                <button
                  key={id}
                  type="button"
                  role="option"
                  aria-selected={id === usageRange}
                  onClick={() => { setUsageRange(id); setOpen(false); }}
                >
                  {rangeLabels[id]}
                </button>
              ))}
            </div>
          )}
        </div>
      </div>
      <div className="settings-milestone">
        <div className="settings-milestone-grid">
          {metrics.map(metric => (
            <div key={metric.label}>
              <div className="settings-milestone-value">
                <strong>{metric.value}</strong>
                {metric.unit && <small>{metric.unit}</small>}
              </div>
              <span>{metric.label}</span>
            </div>
          ))}
        </div>
      </div>
    </section>
  );
}

type FootprintMetric = 'all' | 'image' | 'video' | 'token';

const METRICS: { id: FootprintMetric; label: TranslationKey | null }[] = [
  { id: 'all', label: 'sidebar.create' },
  { id: 'image', label: 'assets.image' },
  { id: 'video', label: 'assets.video' },
  { id: 'token', label: null },
];

const LEVELS = ['is-0', 'is-1', 'is-2', 'is-3', 'is-4'];

function metricValue(day: UsageHeatmapCell, metric: FootprintMetric) {
  if (metric === 'image') return day.imageCount;
  if (metric === 'video') return day.videoCount;
  if (metric === 'token') return day.tokens;
  return day.count;
}

function heatLevel(value: number, max: number) {
  if (value <= 0 || max <= 0) return 0;
  const ratio = value / max;
  if (ratio > 0.75) return 4;
  if (ratio > 0.4) return 3;
  if (ratio > 0.15) return 2;
  return 1;
}

function heatmapTokenText(value: number, locale: SupportedLocale) {
  return value > 0 ? value.toLocaleString(locale) : '—';
}

function UsageHeatmapPanel({ usageSummary }: { usageSummary: UsageSummary }) {
  const { t, locale } = useI18n();
  const dateFormat = useMemo(() => new Intl.DateTimeFormat(locale, { dateStyle: 'full', timeZone: 'UTC' }), [locale]);
  const monthFormat = useMemo(() => new Intl.DateTimeFormat(locale, { month: 'short', timeZone: 'UTC' }), [locale]);
  const [metric, setMetric] = useState<FootprintMetric>('all');
  const [hoveredDay, setHoveredDay] = useState<UsageHeatmapCell | null>(null);
  const [pinnedDay, setPinnedDay] = useState<UsageHeatmapCell | null>(null);
  const weeks = useMemo(
    () => buildUsageHeatmap(usageSummary, 'rolling', new Date().getFullYear()),
    [usageSummary],
  );
  const days = weeks.flatMap(week => week.days).filter(day => !day.isFuture);
  const max = Math.max(0, ...days.map(day => metricValue(day, metric)));
  const activeDays = days.filter(day => metricValue(day, metric) > 0).length;
  const shown = hoveredDay ?? pinnedDay ?? days.find(day => day.isToday) ?? null;
  const highlightedKey = hoveredDay?.dateKey ?? pinnedDay?.dateKey;

  return (
    <section className="settings-footprint" aria-label={t('settings.usage.footprint')}>
      <header>
        <div>
          <h3>{t('settings.usage.footprint')} <span>{t('settings.usage.activeDays', { count: activeDays })}</span></h3>
          <p>{t('settings.usage.calendarHint')}</p>
        </div>
        <div role="group" aria-label={t('settings.usage.metric')}>
          {METRICS.map(item => (
            <button key={item.id} type="button" aria-pressed={metric === item.id} onClick={() => setMetric(item.id)}>{item.label ? t(item.label) : 'Token'}</button>
          ))}
        </div>
      </header>
      <div className="settings-footprint-scroll">
        <div className="settings-footprint-months">
          {weeks.map(week => <span key={week.weekIdx}>{week.monthLabel && (locale === 'zh-CN' ? week.monthLabel : monthFormat.format(Date.UTC(2000, Number.parseInt(week.monthLabel, 10) - 1, 1)))}</span>)}
        </div>
        <div className="settings-footprint-grid">
          {weeks.map(week => (
            <div key={week.weekIdx}>
              {week.days.map(day => (
                <button
                  key={day.dateKey}
                  type="button"
                  disabled={day.isFuture}
                  aria-label={locale === 'zh-CN' ? `${day.dateKey} ${day.dayName}` : dateFormat.format(new Date(day.dateKey))}
                  className={`${LEVELS[heatLevel(metricValue(day, metric), max)]} ${day.isToday ? 'is-today' : ''} ${highlightedKey === day.dateKey ? 'is-selected' : ''}`}
                  onMouseEnter={() => { if (!day.isFuture) setHoveredDay(day); }}
                  onMouseLeave={() => setHoveredDay(null)}
                  onFocus={() => { if (!day.isFuture) setHoveredDay(day); }}
                  onBlur={() => setHoveredDay(null)}
                  onClick={() => setPinnedDay(prev => prev?.dateKey === day.dateKey ? null : day)}
                />
              ))}
            </div>
          ))}
        </div>
      </div>
      <footer>
        <span>{activeDays === 0 ? t('settings.usage.noActivity') : t('settings.usage.totalActive', { count: activeDays })}</span>
        <div className="settings-footprint-scale"><span>{t('settings.usage.less')}</span>{LEVELS.map(level => <i key={level} className={level} />)}<span>{t('settings.usage.more')}</span></div>
      </footer>
      <div className="settings-footprint-detail">
        <strong>{shown?.dateKey || '—'}</strong>
        <div>
          <span><b className="is-image" />{t('assets.image')} <em>{shown?.imageCount || 0}</em></span>
          <span><b className="is-video" />{t('assets.video')} <em>{shown?.videoCount || 0}</em></span>
          <span>{t('settings.usage.input')} <em>{heatmapTokenText(shown?.promptTokens || 0, locale)}</em></span>
          <span>{t('settings.usage.output')} <em>{heatmapTokenText(shown?.completionTokens || 0, locale)}</em> Token</span>
        </div>
      </div>
    </section>
  );
}

interface UsageTabProps {
  usageRange?: UsageRange;
  setUsageRange?: (range: UsageRange) => void;
}

export default function UsageTab({
  usageRange: controlledRange,
  setUsageRange: setControlledRange,
}: UsageTabProps) {
  const [internalRange, setInternalRange] = useState<UsageRange>('30d');
  const usageRange = controlledRange ?? internalRange;
  const setUsageRange = setControlledRange ?? setInternalRange;
  const [usageRevision, setUsageRevision] = useState(0);

  useEffect(() => {
    const refresh = () => setUsageRevision(revision => revision + 1);
    window.addEventListener(USAGE_LOG_EVENT, refresh);
    return () => window.removeEventListener(USAGE_LOG_EVENT, refresh);
  }, []);

  const usageData = useMemo(() => {
    void usageRevision;
    return { logs: getUsageLogs(), quotaToRmbRatio: getQuotaToRmbRatio() };
  }, [usageRevision]);
  const heatmapSummary = useMemo(
    () => buildUsageSummary(usageData.logs, usageData.quotaToRmbRatio, 'all'),
    [usageData],
  );
  const usageSummary = useMemo(
    () => usageRange === 'all' ? heatmapSummary : buildUsageSummary(usageData.logs, usageData.quotaToRmbRatio, usageRange),
    [usageData, usageRange, heatmapSummary],
  );

  return (
    <div className="settings-creator animate-fade-in">
      <QuotaOverviewCard />
      <CreatorMilestones usageRange={usageRange} setUsageRange={setUsageRange} usageSummary={usageSummary} />
      <UsageHeatmapPanel usageSummary={heatmapSummary} />
    </div>
  );
}
