import { useEffect, useState } from 'react';
import { Coins, Info, Plus, RefreshCw, RotateCcw, Trash2 } from 'lucide-react';
import { probeAdminChannelBalance, rechargeAdminChannel } from '../api/adminClient';
import {
  ADMIN_BTN_SECONDARY,
  ADMIN_BTN_SM,
  ADMIN_INPUT_CLASS,
  ADMIN_SUBCARD_CLASS,
  AdminBadge,
} from './adminUi';
import { BALANCE_MODE_TABS, ProbeFeedbackBanner } from "./AdminProbeFeedback";
import type { Props, ProbeState, ChannelFormBalanceMode } from "./AdminProbeFeedback";

export type { ChannelFormBalanceMode, ChannelFormState } from "./AdminProbeFeedback";

/** 算力渠道弹窗内的「记账与额度管理」双模式面板（支持本地账本扣减、New-API / SoonStudio 站点账户查额）。 */
export function AdminChannelAccountingSection({
  open,
  originChanged,
  editingChannel,
  form,
  usdToCnyRate = 7.25,
  onChangeForm,
  onRecharged,
}: Props) {
  const [probing, setProbing] = useState(false);
  const [probeResult, setProbeResult] = useState<ProbeState>(null);
  const [rechargeInput, setRechargeInput] = useState('');
  const [recharging, setRecharging] = useState(false);
  const [rechargeFeedback, setRechargeFeedback] = useState<{ ok: boolean; text: string } | null>(null);

  const editingId = editingChannel?.id ?? null;
  const hasExistingSystemToken = Boolean(editingChannel?.hasSystemToken);
  const maskedSystemToken = editingChannel?.maskedSystemToken;

  useEffect(() => {
    setProbeResult(null);
  }, [
    open,
    editingId,
    form.baseUrl,
    form.balanceQueryMode,
    form.billingCurrency,
    form.quotaPerUsd,
    form.customFxRate,
    form.upstreamUserId,
    form.systemToken,
    form.clearSystemToken,
    form.apiKeysText,
  ]);

  useEffect(() => {
    if (open) {
      setRechargeInput('');
      setRechargeFeedback(null);
    }
  }, [open, editingId]);

  const effectiveMode: ChannelFormBalanceMode =
    form.balanceQueryMode === 'user_self' ? 'user_self' : 'none';

  const effectiveFxRate =
    Number(form.customFxRate.trim()) > 0 ? Number(form.customFxRate.trim()) : usdToCnyRate > 0 ? usdToCnyRate : 7.25;
  const isSoonStudioLike = /soonstudio\./i.test(form.baseUrl);
  const parsedQuotaPerUsd = Number(form.quotaPerUsd.trim());
  const effectiveQuotaPerUsd =
    Number.isFinite(parsedQuotaPerUsd) && parsedQuotaPerUsd > 0 ? Math.round(parsedQuotaPerUsd) : 500000;
  const hasCustomQuotaRate = !isSoonStudioLike && effectiveQuotaPerUsd !== 500000;
  const parsedBalance = Number(form.balanceInput.trim());
  const previewBalanceYuan =
    form.balanceInput.trim() !== '' && Number.isFinite(parsedBalance) && parsedBalance >= 0
      ? form.billingCurrency === 'CNY'
        ? parsedBalance
        : parsedBalance * effectiveFxRate
      : 0;

  const switchMode = (nextMode: ChannelFormBalanceMode) => {
    setProbeResult(null);
    setRechargeFeedback(null);
    onChangeForm({ ...form, balanceQueryMode: nextMode });
  };

  const handleTestProbe = async () => {
    const keys = form.apiKeysText
      .split(/[\n,]+/)
      .map((k) => k.trim())
      .filter(Boolean);
    setProbing(true);
    setProbeResult(null);
    try {
      const data = await probeAdminChannelBalance(editingId, {
        baseUrl: form.baseUrl.trim(),
        billingCurrency: form.billingCurrency,
        quotaPerUsd: effectiveQuotaPerUsd,
        customFxRate: form.customFxRate.trim(),
        balanceQueryMode: effectiveMode,
        ...(keys.length > 0 ? { apiKeys: keys } : {}),
        upstreamUserId: form.upstreamUserId.trim(),
        ...(form.systemToken.trim() ? { systemToken: form.systemToken.trim() } : {}),
        ...(form.clearSystemToken ? { clearSystemToken: true } : {}),
      });
      setProbeResult({ ok: true, data });
    } catch (err: unknown) {
      setProbeResult({
        ok: false,
        error: err instanceof Error ? err.message : '探测上游余额失败',
      });
    } finally {
      setProbing(false);
    }
  };

  const handleQuickRecharge = async () => {
    if (!editingChannel) return;
    const yuan = Number(rechargeInput.trim());
    if (!Number.isFinite(yuan) || yuan <= 0) {
      setRechargeFeedback({ ok: false, text: '请输入大于 0 的充入金额' });
      return;
    }
    setRecharging(true);
    setRechargeFeedback(null);
    try {
      const rawDelta =
        form.billingCurrency === 'CNY' ? yuan : Number((yuan / effectiveFxRate).toFixed(4));
      const updated = await rechargeAdminChannel(editingChannel.id, rawDelta, yuan);
      setRechargeInput('');
      setRechargeFeedback({ ok: true, text: `已充入 ¥${yuan.toFixed(2)}` });
      onRecharged?.(updated);
    } catch (err: unknown) {
      setRechargeFeedback({
        ok: false,
        text: err instanceof Error ? err.message : '快捷加款失败',
      });
    } finally {
      setRecharging(false);
    }
  };

  return (
    <section className="space-y-3 pt-3.5 border-t border-zinc-100">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <span className="flex items-center gap-1.5 font-semibold text-zinc-900">
          <Coins className="w-3.5 h-3.5 text-zinc-500" />
          <span>记账与额度管理</span>
        </span>
        <div className="flex items-center gap-2">
          {editingChannel && (editingChannel.spentYuan ?? 0) > 0 && (
            <span className="text-[11px] text-zinc-500 tabular-nums">
              累计已耗 ¥{(editingChannel.spentYuan ?? 0).toFixed(3)}
            </span>
          )}
          {hasExistingSystemToken &&
            (form.clearSystemToken && !form.systemToken.trim() ? (
              <AdminBadge tone="warning">待清除系统令牌</AdminBadge>
            ) : (
              <AdminBadge tone="success">已绑系统令牌 ({maskedSystemToken})</AdminBadge>
            ))}
        </div>
      </div>

      {/* 双模式记账方式切换 */}
      <div
        role="tablist"
        aria-label="记账与额度同步方式"
        className="grid grid-cols-2 gap-1.5 rounded-lg border border-zinc-200/80 bg-zinc-100/80 p-1"
      >
        {BALANCE_MODE_TABS.map((tab) => {
          const active = effectiveMode === tab.id;
          return (
            <button
              key={tab.id}
              type="button"
              role="tab"
              aria-selected={active}
              onClick={() => switchMode(tab.id)}
              className={`rounded-md px-3 py-2 text-left transition-all ${
                active
                  ? 'bg-white text-zinc-950 shadow-2xs border border-zinc-200/70'
                  : 'text-zinc-600 hover:text-zinc-950 border border-transparent'
              }`}
            >
              <div className={`text-xs leading-tight ${active ? 'font-semibold' : 'font-medium'}`}>
                {tab.label}
              </div>
              <div className="text-[11px] text-zinc-400 leading-tight mt-0.5 truncate">
                {tab.hint}
              </div>
            </button>
          );
        })}
      </div>

      {/* 记账详情一体化面板 */}
      <div className={`${ADMIN_SUBCARD_CLASS} p-3.5 space-y-3`}>
        {effectiveMode === 'none' && (
          <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
            <div className="space-y-1.5">
              <label className="block space-y-1">
                <span className="font-medium text-zinc-800">
                  当前账面余额（{form.billingCurrency === 'CNY' ? '人民币' : 'USD 等值'}）
                </span>
                <div className="flex items-center rounded-md border border-zinc-200 bg-white overflow-hidden focus-within:border-zinc-400 focus-within:ring-2 focus-within:ring-zinc-900/10">
                  <span className="px-2.5 h-9 inline-flex items-center bg-zinc-50 border-r border-zinc-200 text-zinc-500 font-medium shrink-0">
                    {form.billingCurrency === 'CNY' ? '¥' : '$'}
                  </span>
                  <input
                    type="number"
                    step="any"
                    min="0"
                    value={form.balanceInput}
                    onChange={(e) =>
                      onChangeForm({
                        ...form,
                        balanceInput: e.target.value,
                        balanceDirty: true,
                      })
                    }
                    placeholder={form.billingCurrency === 'CNY' ? '0.00' : '0'}
                    className="w-full h-9 px-2.5 text-[13px] text-zinc-950 placeholder:text-zinc-400 focus:outline-none tabular-nums bg-transparent"
                  />
                </div>
              </label>
              <p className="text-[11px] text-zinc-500 leading-relaxed">
                {form.billingCurrency !== 'CNY'
                  ? `按汇率 ${effectiveFxRate} 折算约 ¥${previewBalanceYuan.toFixed(2)}，调用后按实耗自动扣减。`
                  : '每次调用后按实扣微元精确自动扣减，无需请求上游查额接口。'}
              </p>
            </div>

            {editingChannel ? (
              <div className="rounded-lg border border-zinc-200/85 bg-white p-2.5 space-y-2">
                <div className="flex items-center justify-between">
                  <span className="font-medium text-zinc-800">快捷充值加款</span>
                  <span className="text-[11px] text-zinc-400">即时入账</span>
                </div>
                <div className="flex items-center gap-1.5">
                  <input
                    type="number"
                    step="0.01"
                    min="0"
                    value={rechargeInput}
                    onChange={(e) => setRechargeInput(e.target.value)}
                    placeholder="输入充入金额 (¥)"
                    className={`${ADMIN_INPUT_CLASS} h-8 text-xs tabular-nums`}
                  />
                  <button
                    type="button"
                    onClick={() => void handleQuickRecharge()}
                    disabled={recharging}
                    className={`${ADMIN_BTN_SM} h-8 px-3`}
                  >
                    <Plus className="w-3 h-3" />
                    <span>{recharging ? '入账中' : '充入'}</span>
                  </button>
                </div>
                {rechargeFeedback && (
                  <p className={`text-[11px] ${rechargeFeedback.ok ? 'text-emerald-700' : 'text-red-600'}`}>
                    {rechargeFeedback.text}
                  </p>
                )}
              </div>
            ) : (
              <div className="rounded-lg border border-zinc-200/70 bg-white/80 p-2.5 text-[11px] text-zinc-500 leading-relaxed flex items-start gap-2">
                <Info className="w-3.5 h-3.5 text-zinc-400 shrink-0 mt-0.5" />
                <span>
                  适合 OpenAI 官网普通 API Key、Fal、订阅转接等渠道。填好起始额度后按实耗自动扣减；留空或填 0 则仅累计统计实际花费。
                </span>
              </div>
            )}
          </div>
        )}

        {effectiveMode === 'user_self' && (
          <>
            <p className="text-[11px] text-zinc-600 leading-relaxed">
              {isSoonStudioLike ? (
                <>
                  SoonStudio 支持通过个人只读查询令牌 (<span className="font-mono text-zinc-800">sk-soon-query_...</span>) 或上方 API Key 直接请求{' '}
                  <span className="font-mono text-zinc-800">/v1/account/balance</span> 读取主账户积分余额（1 积分 = ¥1）。
                </>
              ) : (
                <>
                  使用 New-API 个人中心「系统访问令牌」请求 <span className="font-mono text-zinc-800">/api/user/self</span>（或{' '}
                  <span className="font-mono text-zinc-800">/v1/account/balance</span>），穿透读取主账号剩余总额度。
                </>
              )}
            </p>
            <div className="grid grid-cols-1 sm:grid-cols-12 gap-2.5">
              <label className="space-y-1 sm:col-span-4">
                <span className="font-medium text-zinc-800">
                  {isSoonStudioLike ? (
                    '用户 ID（免填）'
                  ) : (
                    <>
                      用户 ID (New-API) <span className="text-red-500">*</span>
                    </>
                  )}
                </span>
                <input
                  value={form.upstreamUserId}
                  onChange={(e) => onChangeForm({ ...form, upstreamUserId: e.target.value })}
                  placeholder={isSoonStudioLike ? 'SoonStudio 无需填写' : '如 1234'}
                  className={`${ADMIN_INPUT_CLASS} h-8 text-xs tabular-nums`}
                />
              </label>
              <label className="space-y-1 sm:col-span-8">
                <div className="flex items-center justify-between gap-2">
                  <span className="font-medium text-zinc-800">
                    {isSoonStudioLike ? '只读查询令牌 sk-soon-query_...' : '系统访问令牌 (非 API Key)'}
                    {!isSoonStudioLike && !hasExistingSystemToken && <span className="text-red-500"> *</span>}
                  </span>
                  {hasExistingSystemToken && (
                    <button
                      type="button"
                      onClick={() =>
                        onChangeForm({
                          ...form,
                          clearSystemToken: !form.clearSystemToken,
                          systemToken: !form.clearSystemToken ? '' : form.systemToken,
                        })
                      }
                      className={`inline-flex items-center gap-1 text-[11px] font-medium transition-colors ${
                        form.clearSystemToken
                          ? 'text-amber-700 hover:text-zinc-900'
                          : 'text-red-600 hover:text-red-700'
                      }`}
                    >
                      {form.clearSystemToken ? (
                        <>
                          <RotateCcw className="w-3 h-3" />
                          <span>撤销清除</span>
                        </>
                      ) : (
                        <>
                          <Trash2 className="w-3 h-3" />
                          <span>清除已存令牌</span>
                        </>
                      )}
                    </button>
                  )}
                </div>
                <input
                  type="password"
                  autoComplete="off"
                  spellCheck={false}
                  value={form.systemToken}
                  onChange={(e) =>
                    onChangeForm({ ...form, systemToken: e.target.value, clearSystemToken: false })
                  }
                  placeholder={
                    form.clearSystemToken && !form.systemToken.trim()
                      ? '已标记：保存修改后清除原有系统令牌'
                      : hasExistingSystemToken
                        ? originChanged ? '粘贴新地址的令牌，或清除已存令牌' : '已存入独立加密凭据库，留空保留'
                        : isSoonStudioLike ? '留空可复用上方 API Key（或填入 sk-soon-query_...）' : '粘贴个人中心系统令牌'
                  }
                  className={`${ADMIN_INPUT_CLASS} h-8 text-xs font-mono ${
                    form.clearSystemToken && !form.systemToken.trim() ? 'border-amber-300 bg-amber-50/40' : ''
                  }`}
                />
              </label>
            </div>
            <div className="flex flex-wrap items-center justify-between gap-2 pt-0.5">
              <span className="text-[11px] text-zinc-500">
                {isSoonStudioLike ? (
                  <>
                    按 <span className="font-mono text-zinc-700">credits 1:1</span> 实时折算人民币（无需 500000 换算）
                  </>
                ) : (
                  <>
                    按 New-API 标准 <span className="font-mono text-zinc-700">quota ÷ {effectiveQuotaPerUsd}</span>{' '}
                    折算（可在下方高级参数中调整配额基数）
                  </>
                )}
              </span>
              <button
                type="button"
                onClick={() => void handleTestProbe()}
                disabled={probing}
                className={ADMIN_BTN_SECONDARY}
              >
                <RefreshCw className={`w-3.5 h-3.5 ${probing ? 'animate-spin' : ''}`} />
                <span>{probing ? '探测中…' : '测试查额'}</span>
              </button>
            </div>
          </>
        )}

        {effectiveMode === 'user_self' && (
          <>
            {(hasCustomQuotaRate ||
              (!isSoonStudioLike &&
                probeResult?.ok &&
                !probeResult.data.unlimitedToken &&
                (probeResult.data.balanceCnyCents ?? 0) >= 100_000_000)) && (
              <div className="rounded-lg border border-amber-200 bg-amber-50/90 px-3 py-2 text-[11px] text-amber-900 flex flex-wrap items-center justify-between gap-2">
                <span>
                  {hasCustomQuotaRate ? (
                    <>
                      当前配额换算基数为 <strong className="font-mono">{effectiveQuotaPerUsd}</strong>
                      （New-API 标准为 <strong className="font-mono">500000</strong>），若查额金额异常偏大请恢复默认基数。
                    </>
                  ) : (
                    '探测金额超过 ¥100 万，请确认上方结算币种与下方配额基数是否正确。'
                  )}
                </span>
                {hasCustomQuotaRate && (
                  <button
                    type="button"
                    onClick={() => {
                      setProbeResult(null);
                      onChangeForm({ ...form, quotaPerUsd: '500000' });
                    }}
                    className="h-6 px-2.5 rounded-md border border-amber-300 bg-white hover:bg-amber-100/60 text-amber-900 font-medium transition-colors inline-flex items-center gap-1 shrink-0"
                  >
                    <RotateCcw className="w-3 h-3" />
                    <span>恢复标准 500000</span>
                  </button>
                )}
              </div>
            )}
            <ProbeFeedbackBanner
              probeResult={probeResult}
              editingChannel={editingChannel}
              onSwitchMode={switchMode}
            />
          </>
        )}
      </div>
    </section>
  );
}
