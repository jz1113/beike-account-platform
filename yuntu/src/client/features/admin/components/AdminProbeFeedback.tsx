import type { RelayChannelRecord, SyncChannelBalanceResponse } from '@shared/contracts/admin';
import { AlertCircle, CheckCircle2 } from 'lucide-react';

export type ChannelFormBalanceMode = 'none' | 'user_self';

export interface ChannelFormState {
  name: string;
  protocol: string;
  billingCurrency: string;
  quotaPerUsd: string;
  customFxRate: string;
  baseUrl: string;
  apiKeysText: string;
  costFactor: string;
  priority: string;
  weight: string;
  status: 'enabled' | 'disabled';
  balanceQueryMode: ChannelFormBalanceMode;
  balanceInput: string;
  balanceDirty: boolean;
  upstreamUserId: string;
  systemToken: string;
  clearSystemToken: boolean;
}

export const BALANCE_MODE_TABS: ReadonlyArray<{
  id: ChannelFormBalanceMode;
  label: string;
  hint: string;
}> = [
  { id: 'none', label: '本地账本扣减', hint: '官网 Key 记账' },
  { id: 'user_self', label: '站点账户查额', hint: 'New-API 主号 / 查询令牌' },
];

export type ProbeState =
  | { ok: true; data: SyncChannelBalanceResponse }
  | { ok: false; error: string }
  | null;

export interface Props {
  open: boolean;
  originChanged: boolean;
  editingChannel: RelayChannelRecord | null;
  form: ChannelFormState;
  usdToCnyRate?: number;
  onChangeForm: (next: ChannelFormState) => void;
  onRecharged?: (updated: RelayChannelRecord) => void;
}

export function ProbeFeedbackBanner({
  probeResult,
  editingChannel,
  onSwitchMode,
}: {
  probeResult: ProbeState;
  editingChannel: RelayChannelRecord | null;
  onSwitchMode: (mode: ChannelFormBalanceMode) => void;
}) {
  if (probeResult) {
    if (!probeResult.ok) {
      return (
        <div className="rounded-lg border border-red-200 bg-red-50/80 px-3 py-2 text-[11px] text-red-700 flex items-start gap-2">
          <AlertCircle className="w-4 h-4 text-red-500 shrink-0 mt-0.5" />
          <span>
            {probeResult.error}。若该上游不支持在线查额，可改用「本地账本扣减」。
          </span>
        </div>
      );
    }

    if (probeResult.data.unlimitedToken) {
      return (
        <div className="rounded-lg border border-amber-200 bg-amber-50/90 p-3 space-y-2 text-[11px] text-amber-900">
          <div className="flex items-start gap-2">
            <AlertCircle className="w-4 h-4 text-amber-600 shrink-0 mt-0.5" />
            <div className="space-y-0.5">
              <div className="font-semibold">
                检测到无限额度令牌{probeResult.data.endpointUsed ? `（${probeResult.data.endpointUsed}）` : ''}
              </div>
              <p className="text-amber-800/90 leading-relaxed">
                {probeResult.data.usedCnyYuan && probeResult.data.usedCnyYuan > 0
                  ? `上游累计已用约 ¥${probeResult.data.usedCnyYuan.toFixed(2)}，`
                  : ''}
                此类令牌不返回可用余额上限，同步时将保留已有账面余额不覆盖，建议切换记账方式：
              </p>
            </div>
          </div>
          <div className="flex flex-wrap items-center gap-2 pl-6">
            <button
              type="button"
              onClick={() => onSwitchMode('none')}
              className="h-7 px-2.5 rounded-md border border-amber-300 bg-white hover:bg-amber-100/60 text-amber-900 font-medium transition-colors"
            >
              改用「本地账本扣减」
            </button>
          </div>
        </div>
      );
    }

    return (
      <div className="rounded-lg border border-emerald-200 bg-emerald-50/80 px-3 py-2 text-[11px] text-emerald-800 flex items-center gap-2">
        <CheckCircle2 className="w-4 h-4 text-emerald-600 shrink-0" />
        <span>
          {probeResult.data.message || '查额成功'}
          {typeof probeResult.data.balanceRaw === 'number'
            ? `（原币 ${probeResult.data.balanceRaw}）`
            : ''}
        </span>
      </div>
    );
  }

  if (!editingChannel) return null;
  const existingUnlimitedNote =
    editingChannel.balanceSyncNote && editingChannel.balanceSyncNote.includes('无限额度');

  if (existingUnlimitedNote) {
    return (
      <div className="rounded-lg border border-amber-200/90 bg-amber-50/75 px-3 py-2 text-[11px] text-amber-900 flex flex-wrap items-center justify-between gap-2">
        <span>上次同步提示：{editingChannel.balanceSyncNote}</span>
        <button
          type="button"
          onClick={() => onSwitchMode('none')}
          className="underline font-medium hover:text-amber-950"
        >
          改为本地账本扣减
        </button>
      </div>
    );
  }

  if (editingChannel.balanceSyncError) {
    return (
      <div className="rounded-lg border border-red-200/80 bg-red-50/70 px-3 py-2 text-[11px] text-red-700">
        上次同步异常：{editingChannel.balanceSyncError}
      </div>
    );
  }

  return null;
}
