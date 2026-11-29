import type { RelayChannelRecord, UpsertChannelInput } from '@shared/contracts/admin';
import { useState } from 'react';
import { CheckCheck, Plus, RefreshCw, Search, ShieldCheck } from 'lucide-react';
import { confirmAction } from '@client/shared/utils/confirmAction';
import {
  deleteAdminChannel,
  syncAllAdminChannelBalances,
  updateAdminChannel,
  upsertChannelBinding,
  verifyAllChannelBindings,
} from '../api/adminClient';
import { AdminChannelBindingsSection } from './AdminChannelBindingsSection';
import { AdminChannelFormModal } from './AdminChannelFormModal';
import { AdminChannelsDistributionBar } from './AdminChannelsDistributionBar';
import { AdminChannelsTable } from './AdminChannelsTable';
import {
  ADMIN_BTN_PRIMARY,
  ADMIN_BTN_SECONDARY,
  ADMIN_BTN_SM,
  ADMIN_INPUT_CLASS,
  AdminModal,
  AdminNoticeBanner,
  AdminPageHeader,
} from './adminUi';
import { useAdminChannels } from "./useAdminChannels";
import type { Props } from "./useAdminChannels";

function channelInputFromRecord(ch: RelayChannelRecord, status: 'enabled' | 'disabled'): UpsertChannelInput {
  const mode = ch.balanceQueryMode;
  return {
    name: ch.name,
    protocol: ch.protocol || 'openai',
    billingCurrency: ch.billingCurrency || 'CNY',
    quotaPerUsd: ch.quotaPerUsd || 500000,
    customFxRate: ch.customFxRate || '',
    baseUrl: ch.baseUrl,
    costFactor: ch.costFactor || 1,
    balanceQueryMode:
      mode === 'auto' || mode === 'token_quota' || mode === 'user_self' || mode === 'usage_only'
        ? mode
        : 'none',
    upstreamUserId: ch.upstreamUserId || '',
    priority: ch.priority || 100,
    weight: ch.weight || 100,
    status,
  };
}

/** 算力渠道管理（分布概览 + 规整表格 + 渠道维护弹窗）。 */
export function AdminChannelsPanel(props: Props) {
  const {
    setSyncingAll, setNotice, onRefresh, setVerifyingChannelId, setTogglingChannelId, setCopiedUrlId, syncingAll,
    loading, openCreate, summary, statusTab, setStatusTab, setPage, search,
    setSearch, hasActiveFilter, filtered, notice, paged, safePage, pageSize,
    totalPages, syncingChannelId, togglingChannelId, copiedUrlId, handleSyncOne, openEdit, setBindingsModalChannelId,
    setPageSize, showForm, editingChannel, form, saving, usdToCnyRate, quickBindCaps,
    quickBindNativeProto, catalogModels, changeForm, setQuickBindCaps, setQuickBindNativeProto, handleRecharged, closeForm,
    originChanged, missingReplacement,
    handleSaveChannel, bindingsModalChannel, verifyingChannelId,
  } = useAdminChannels(props);
  const [bypassingChannelId, setBypassingChannelId] = useState<string | null>(null);

  const handleSyncAll = async () => {
    setSyncingAll(true);
    setNotice(null);
    try {
      const res = await syncAllAdminChannelBalances();
      setNotice({
        ok: res.failed === 0,
        text: `批量查额完成：成功 ${res.synced} 个，失败 ${res.failed} 个，未绑定自动查额跳过 ${res.skipped} 个。`,
      });
      await onRefresh();
    } catch (err: unknown) {
      setNotice({ ok: false, text: err instanceof Error ? err.message : '批量同步渠道额度失败' });
    } finally {
      setSyncingAll(false);
    }
  };

  const handleVerifyAll = async (channelId: string) => {
    setVerifyingChannelId(channelId);
    setNotice(null);
    try {
      const res = await verifyAllChannelBindings(channelId);
      setNotice({
        ok: res.passed === res.checked,
        text: `渠道探活完成：${res.passed}/${res.checked} 个启用模型通过真实连接检查`,
      });
      await onRefresh();
    } catch (err: unknown) {
      setNotice({ ok: false, text: err instanceof Error ? err.message : '批量探活失败' });
    } finally {
      setVerifyingChannelId(null);
    }
  };

  const handleBypassUnverified = async (ch: RelayChannelRecord) => {
    const targets = (ch.bindings ?? []).filter(
      (b) => b.enabled && b.verifiedStatus !== 'passed' && b.verifiedStatus !== 'bypassed',
    );
    if (targets.length === 0) return;
    setBypassingChannelId(ch.id);
    setNotice(null);
    let updatedCount = 0;
    try {
      for (const b of targets) {
        await upsertChannelBinding(ch.id, {
          canonicalModelId: b.canonicalModelId,
          upstreamModelId: b.upstreamModelId,
          modality: b.modality,
          protocolOverride: b.protocolOverride,
          endpointOverride: b.endpointOverride,
          unitCostCurrency: b.unitCostCurrency,
          unitCostOverrideMicros: b.unitCostOverrideMicros,
          unitCostOutOverrideMicros: b.unitCostOutOverrideMicros,
          verifiedStatus: 'bypassed',
          enabled: b.enabled,
        });
        updatedCount += 1;
      }
      setNotice({
        ok: true,
        text: `已将 ${updatedCount} 个未验证模型设为跳过验证并同步上架至前台目录`,
      });
      await onRefresh();
    } catch (err: unknown) {
      setNotice({ ok: false, text: err instanceof Error ? err.message : '批量放行未验证模型失败' });
      if (updatedCount > 0) await onRefresh();
    } finally {
      setBypassingChannelId(null);
    }
  };

  const handleToggleStatus = async (ch: RelayChannelRecord) => {
    const nextStatus = ch.status === 'enabled' ? 'disabled' : 'enabled';
    setTogglingChannelId(ch.id);
    setNotice(null);
    try {
      await updateAdminChannel(ch.id, channelInputFromRecord(ch, nextStatus));
      setNotice({
        ok: true,
        text: `渠道「${ch.name}」已${nextStatus === 'enabled' ? '启用' : '停用'}`,
      });
      await onRefresh();
    } catch (err: unknown) {
      setNotice({ ok: false, text: err instanceof Error ? err.message : '切换渠道状态失败' });
    } finally {
      setTogglingChannelId(null);
    }
  };

  const handleDelete = async (ch: RelayChannelRecord) => {
    const confirmed = await confirmAction({
      title: `删除算力渠道「${ch.name}」？`,
      description: '将同时移除该渠道名下全部模型映射绑定，不可恢复。',
      confirmText: '确认删除',
      cancelText: '取消',
      danger: true,
    });
    if (!confirmed) return;
    try {
      await deleteAdminChannel(ch.id);
      setNotice({ ok: true, text: `已删除算力渠道「${ch.name}」` });
      await onRefresh();
    } catch (err: unknown) {
      setNotice({ ok: false, text: err instanceof Error ? err.message : '删除失败' });
    }
  };

  const handleCopyUrl = (ch: RelayChannelRecord) => {
    if (typeof navigator !== 'undefined' && navigator.clipboard) {
      void navigator.clipboard.writeText(ch.baseUrl);
      setCopiedUrlId(ch.id);
      window.setTimeout(() => setCopiedUrlId((prev) => (prev === ch.id ? null : prev)), 1500);
    }
  };

  return (
    <div className="space-y-4">
      <AdminPageHeader
        title="算力渠道"
        description="管理上游渠道接入端点、实时余额同步与模型路由映射"
        actions={
          <>
            <button
              type="button"
              onClick={() => void handleSyncAll()}
              disabled={syncingAll || loading}
              className={ADMIN_BTN_SECONDARY}
            >
              <RefreshCw className={`w-3.5 h-3.5 ${syncingAll ? 'animate-spin' : ''}`} />
              <span>{syncingAll ? '同步额度中…' : '一键同步额度'}</span>
            </button>
            <button
              type="button"
              onClick={() => void onRefresh()}
              disabled={loading}
              className={ADMIN_BTN_SECONDARY}
            >
              <RefreshCw className={`w-3.5 h-3.5 ${loading ? 'animate-spin' : ''}`} />
              <span>刷新</span>
            </button>
            <button type="button" onClick={openCreate} className={ADMIN_BTN_PRIMARY}>
              <Plus className="w-3.5 h-3.5" />
              <span>新增算力渠道</span>
            </button>
          </>
        }
      />

      <AdminChannelsDistributionBar summary={summary} />

      {/* 状态切换与搜索过滤条 */}
      <div className="border-b border-zinc-200 flex flex-wrap items-center justify-between gap-3">
        <div className="flex items-center gap-6 text-[13px]">
          {[
            { id: 'all' as const, label: '全部渠道', count: summary.all },
            { id: 'enabled' as const, label: '启用中', count: summary.enabled },
            { id: 'disabled' as const, label: '已停用', count: summary.disabled },
          ].map((tab) => {
            const active = statusTab === tab.id;
            return (
              <button
                key={tab.id}
                type="button"
                onClick={() => {
                  setStatusTab(tab.id);
                  setPage(1);
                }}
                className={`-mb-px pb-2.5 border-b-2 transition-colors flex items-center gap-1.5 ${
                  active
                    ? 'border-zinc-950 text-zinc-950 font-medium'
                    : 'border-transparent text-zinc-500 hover:text-zinc-900'
                }`}
              >
                <span>{tab.label}</span>
                <span className="text-xs text-zinc-400 tabular-nums">{tab.count}</span>
              </button>
            );
          })}
        </div>

        <div className="flex flex-wrap items-center gap-2 pb-2">
          <div className="relative w-56 sm:w-64">
            <Search className="w-3.5 h-3.5 text-zinc-400 absolute left-3 top-1/2 -translate-y-1/2" />
            <input
              value={search}
              onChange={(e) => {
                setSearch(e.target.value);
                setPage(1);
              }}
              placeholder="搜索渠道名称或接入地址…"
              className={`${ADMIN_INPUT_CLASS} h-8 pl-8 text-xs`}
            />
          </div>
          {hasActiveFilter && (
            <button
              type="button"
              onClick={() => {
                setStatusTab('all');
                setSearch('');
                setPage(1);
              }}
              className={ADMIN_BTN_SM}
            >
              清空筛选 ({filtered.length})
            </button>
          )}
        </div>
      </div>

      <AdminNoticeBanner notice={notice} onClose={() => setNotice(null)} />

      <AdminChannelsTable
        rows={paged}
        filteredTotal={filtered.length}
        page={safePage}
        pageSize={pageSize}
        totalPages={totalPages}
        syncingChannelId={syncingChannelId}
        togglingChannelId={togglingChannelId}
        copiedUrlId={copiedUrlId}
        onCopyUrl={handleCopyUrl}
        onSyncOne={(ch) => void handleSyncOne(ch)}
        onEdit={openEdit}
        onOpenBindings={setBindingsModalChannelId}
        onToggleStatus={(ch) => void handleToggleStatus(ch)}
        onDelete={(ch) => void handleDelete(ch)}
        onChangePage={setPage}
        onChangePageSize={(size) => {
          setPageSize(size);
          setPage(1);
        }}
      />

      {/* 新增 / 编辑渠道弹窗 */}
      <AdminChannelFormModal
        open={showForm}
        editingChannel={editingChannel}
        form={form}
        saving={saving}
        usdToCnyRate={usdToCnyRate}
        quickBindCaps={quickBindCaps}
        quickBindNativeProto={quickBindNativeProto}
        catalogModels={catalogModels}
        onChangeForm={changeForm}
        originChanged={originChanged}
        missingReplacement={missingReplacement}
        onChangeQuickBindCaps={setQuickBindCaps}
        onChangeQuickBindNativeProto={setQuickBindNativeProto}
        onRecharged={handleRecharged}
        onClose={closeForm}
        onSubmit={handleSaveChannel}
      />

      {/* 模型映射与探活管理弹窗 */}
      <AdminModal
        open={Boolean(bindingsModalChannel)}
        onClose={() => setBindingsModalChannelId(null)}
        maxWidth="max-w-5xl"
      >
        {bindingsModalChannel && (
          <div className="max-h-[88vh] overflow-y-auto">
            <div className="px-5 py-4 border-b border-zinc-200 flex items-center justify-between gap-3">
              <div>
                <h3 className="text-sm font-semibold text-zinc-950">
                  渠道模型映射管理 · {bindingsModalChannel.name}
                </h3>
                <p className="text-xs text-zinc-500 mt-0.5">
                  已绑定 {(bindingsModalChannel.bindings ?? []).length} 个模型，配置后会同步出现在「模型广场」
                </p>
              </div>
              <div className="flex items-center gap-2 shrink-0">
                <button
                  type="button"
                  onClick={() => void handleBypassUnverified(bindingsModalChannel)}
                  disabled={
                    bypassingChannelId === bindingsModalChannel.id ||
                    !(bindingsModalChannel.bindings ?? []).some(
                      (b) => b.enabled && b.verifiedStatus !== 'passed' && b.verifiedStatus !== 'bypassed',
                    )
                  }
                  className={ADMIN_BTN_SECONDARY}
                >
                  <CheckCheck aria-hidden="true" className="w-3.5 h-3.5 text-amber-600" />
                  <span>{bypassingChannelId === bindingsModalChannel.id ? '放行中…' : '一键放行未验证'}</span>
                </button>
                <button
                  type="button"
                  onClick={() => void handleVerifyAll(bindingsModalChannel.id)}
                  disabled={
                    verifyingChannelId === bindingsModalChannel.id ||
                    (bindingsModalChannel.bindings ?? []).length === 0
                  }
                  className={ADMIN_BTN_SECONDARY}
                >
                  <ShieldCheck aria-hidden="true" className="w-3.5 h-3.5 text-emerald-600" />
                  <span>{verifyingChannelId === bindingsModalChannel.id ? '探活中…' : '批量探活'}</span>
                </button>
                <button
                  type="button"
                  onClick={() => setBindingsModalChannelId(null)}
                  className={ADMIN_BTN_SECONDARY}
                >
                  关闭
                </button>
              </div>
            </div>
            <AdminChannelBindingsSection
              channel={bindingsModalChannel}
              catalogModels={catalogModels}
              onNotice={setNotice}
              onRefresh={onRefresh}
            />
          </div>
        )}
      </AdminModal>
    </div>
  );
}
