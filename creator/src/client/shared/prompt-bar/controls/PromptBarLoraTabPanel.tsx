import { useCallback, useEffect, useState } from 'react';
import { createPortal } from 'react-dom';
import { Copy, CornerDownLeft, RefreshCw, Star } from 'lucide-react';
import { proxyMediaUrl } from '@client/shared/api/apiClient';
import { useModalDialog } from '@client/shared/hooks/useModalDialog';
import { useI18n } from '@client/shared/i18n';
import { SkillCard } from '@client/shared/skills/components/SkillCard';
import MarkdownBody from '@client/shared/ui/markdown/MarkdownBody';
import {
  fetchH3Loras,
  filterH3LoraCards,
  loraCardToSkillItem,
  resolveH3LoraCardMeta,
  type H3LoraCardMeta,
  type H3LoraOption,
} from './preferences/h3LoraCatalog';
import { findLoraSpec } from './preferences/h3LoraSpecs';
import {
  loadPromptPreferences,
  promptPreferencesChanged,
  savePromptPreferences,
  type PromptComposerPreferences,
} from '../promptBarPreferencesTypes';

export const LORA_SCALE_PRESETS = [0.5, 0.6, 0.8, 0.9, 1.0] as const;

export interface PromptBarLoraTabPanelProps {
  options: readonly H3LoraOption[];
  loading: boolean;
  warning: string;
  searchQuery: string;
  activeLora?: string;
  favorites: Set<string>;
  onRefresh: () => void;
  onToggleFavorite: (alias: string) => void;
  onSelectLora: (alias: string, examplePrompt?: string) => void;
  onClearLora: () => void;
  onOpenDetail: (alias: string) => void;
}

export function LoraFavoriteKey(alias: string): string {
  return `lora:${alias.trim()}`;
}

export function buildLoraCards(
  options: readonly H3LoraOption[],
  activeLora?: string,
): H3LoraCardMeta[] {
  const seen = new Set<string>();
  const cards: H3LoraCardMeta[] = [];
  for (const item of options) {
    const alias = item.alias.trim();
    if (!alias || seen.has(alias)) continue;
    seen.add(alias);
    cards.push(resolveH3LoraCardMeta(item));
  }
  const activeTrimmed = activeLora?.trim();
  if (activeTrimmed && !seen.has(activeTrimmed)) {
    cards.unshift(resolveH3LoraCardMeta(activeTrimmed));
  }
  return cards;
}

export function usePromptBarLoraState({
  isOpen,
  loraBaseUrl,
  favorites,
  setFavorites,
  saveFavorites,
  onApplyLora,
  onClose,
  showToast,
}: {
  isOpen: boolean;
  loraBaseUrl?: string;
  favorites: Set<string>;
  setFavorites: (next: Set<string>) => void;
  saveFavorites: (next: Set<string>) => void;
  onApplyLora?: (loraAlias: string, scale: number, examplePrompt?: string) => void;
  onClose: () => void;
  showToast: (msg: string) => void;
}) {
  const [prefs, setPrefs] = useState<PromptComposerPreferences>(() => loadPromptPreferences());
  const [options, setOptions] = useState<H3LoraOption[]>([]);
  const [loading, setLoading] = useState(false);
  const [warning, setWarning] = useState('');
  const [detailAlias, setDetailAlias] = useState<string | null>(null);

  const refresh = useCallback(() => {
    setLoading(true);
    fetchH3Loras(loraBaseUrl)
      .then((data) => {
        setOptions(data.loras);
        setWarning(data.warning);
        if (data.supported && !data.warning) {
          const validAliases = new Set(data.loras.map((item) => item.alias.trim()).filter(Boolean));
          const latest = loadPromptPreferences();
          const cachedLora = latest.image.lora?.trim();
          if (cachedLora && !validAliases.has(cachedLora)) {
            const next = { ...latest, image: { ...latest.image, lora: undefined } };
            setPrefs(next);
            savePromptPreferences(next);
          }
        }
      })
      .catch(() => {
        setWarning('无法连接到 LoRA 服务端点');
      })
      .finally(() => {
        setLoading(false);
      });
  }, [loraBaseUrl]);

  useEffect(() => {
    const syncPrefs = () => setPrefs(loadPromptPreferences());
    window.addEventListener(promptPreferencesChanged, syncPrefs);
    return () => window.removeEventListener(promptPreferencesChanged, syncPrefs);
  }, []);

  useEffect(() => {
    if (!isOpen) {
      setDetailAlias(null);
      return;
    }
    setPrefs(loadPromptPreferences());
    refresh();
  }, [isOpen, refresh]);

  const activeLora = prefs.image.lora?.trim() || '';
  const loraScale = prefs.image.loraScale ?? 1.0;

  const favoriteCards = (query: string) =>
    filterH3LoraCards(buildLoraCards(options, activeLora), query).filter((c) =>
      favorites.has(LoraFavoriteKey(c.alias)),
    );

  const toggleFavorite = (alias: string) => {
    const key = LoraFavoriteKey(alias);
    const next = new Set(favorites);
    if (next.has(key)) next.delete(key);
    else next.add(key);
    setFavorites(next);
    saveFavorites(next);
  };

  const setScale = (scale: number) => {
    const clamped = Math.min(1.5, Math.max(0.1, Number(scale.toFixed(2))));
    const next = { ...prefs, image: { ...prefs.image, loraScale: clamped } };
    setPrefs(next);
    savePromptPreferences(next);
  };

  const clear = () => {
    const next = { ...prefs, image: { ...prefs.image, lora: undefined } };
    setPrefs(next);
    savePromptPreferences(next);
    showToast('已切回原版底模');
  };

  const select = (alias: string, examplePrompt?: string) => {
    const spec = findLoraSpec(alias.trim());
    const nextScale = alias.trim() !== activeLora && spec ? spec.recommendedScale : loraScale;
    const next = { ...prefs, image: { ...prefs.image, lora: alias, loraScale: nextScale } };
    setPrefs(next);
    savePromptPreferences(next);
    setDetailAlias(null);
    onApplyLora?.(alias, nextScale, examplePrompt);
    onClose();
  };

  return {
    options,
    loading,
    warning,
    activeLora,
    loraScale,
    detailAlias,
    setDetailAlias,
    refresh,
    favoriteCards,
    toggleFavorite,
    setScale,
    clear,
    select,
  };
}

export function LoraDetailModal({
  card,
  selected,
  loraScale,
  isFavorite,
  onClose,
  onToggleFavorite,
  onLoraScaleChange,
  onUse,
  onClear,
  showToast,
}: {
  card: H3LoraCardMeta;
  selected: boolean;
  loraScale: number;
  isFavorite: boolean;
  onClose: () => void;
  onToggleFavorite: () => void;
  onLoraScaleChange: (scale: number) => void;
  onUse: (examplePrompt?: string) => void;
  onClear: () => void;
  showToast?: (msg: string) => void;
}) {
  const { t } = useI18n();
  const dialogRef = useModalDialog(true, onClose);

  return createPortal(
    <div
      className="fixed inset-0 z-[130] flex items-center justify-center bg-black/50 p-3 backdrop-blur-sm sm:p-5"
      onMouseDown={(event) => {
        if (event.target === event.currentTarget) onClose();
      }}
    >
      <div
        ref={dialogRef}
        role="dialog"
        aria-modal="true"
        aria-label={card.title}
        tabIndex={-1}
        className="flex max-h-[calc(100dvh-3rem)] w-full max-w-[600px] sm:max-h-[min(1050px,88dvh)] flex-col overflow-hidden rounded-[32px] border border-slate-200/90 bg-white text-slate-900 outline-none shadow-[0_24px_70px_rgba(0,0,0,0.28)] dark:border-white/10 dark:bg-[#252525] dark:text-slate-100"
      >
        <div className="min-h-0 flex-1 overflow-y-auto scrollbar-none no-scrollbar">
          {/* 顶部 16:9 作品预览 */}
          <div className="px-[11px] pt-[11px]">
            <div className="relative aspect-[16/9] w-full overflow-hidden rounded-[24px] bg-slate-900">
              <img
                src={proxyMediaUrl(card.coverUrl)}
                alt={card.title}
                className="h-full w-full object-cover"
              />
              <button
                type="button"
                aria-label={t('skills.detail.close')}
                onClick={onClose}
                className="absolute left-2 top-2 z-10 flex cursor-pointer items-center gap-1.5 rounded-lg bg-black/55 px-1.5 py-1 text-[11px] font-normal text-white backdrop-blur-md transition hover:bg-black/75 focus-visible:outline-2 focus-visible:outline-white"
              >
                <span className="rounded bg-white/15 px-1.5 py-0.5 font-mono text-[10px] font-semibold tracking-wider">
                  ESC
                </span>
                <span>{t('common.close')}</span>
              </button>
            </div>
          </div>

          {/* 标题、标识与强度设置 */}
          <div className="space-y-4 px-4 pb-3 pt-4 sm:px-[27px]">
            <div className="flex items-center justify-between gap-3">
              <h2 className="min-w-0 text-base font-semibold text-slate-900 dark:text-white">{card.title}</h2>
              <button
                type="button"
                onClick={onToggleFavorite}
                aria-pressed={isFavorite}
                aria-label={t(isFavorite ? 'skills.cards.unfavorite' : 'skills.cards.favorite', { name: card.title })}
                className="flex shrink-0 cursor-pointer items-center gap-1.5 rounded-full px-3 py-2 text-xs text-slate-500 hover:bg-slate-100 focus-visible:outline-2 focus-visible:outline-blue-500 dark:text-neutral-300 dark:hover:bg-white/5"
              >
                <Star size={14} className={isFavorite ? 'fill-current' : ''} />
                {t(isFavorite ? 'skills.detail.favorited' : 'skills.detail.favorite')}
              </button>
            </div>

            <dl className="flex flex-wrap gap-x-6 gap-y-2 text-xs text-slate-500 dark:text-neutral-400">
              <div className="flex gap-2">
                <dt>{t('skills.detail.author')}</dt>
                <dd className="text-slate-700 dark:text-neutral-200">贝壳</dd>
              </div>
              <div className="flex gap-2">
                <dt>LoRA 标识</dt>
                <dd className="font-mono text-slate-700 dark:text-neutral-200">{card.alias}</dd>
              </div>
              {card.sizeMb > 0 && (
                <div className="flex gap-2">
                  <dt>体积</dt>
                  <dd className="font-mono text-slate-700 dark:text-neutral-200">{card.sizeMb.toFixed(0)} MB</dd>
                </div>
              )}
            </dl>

            <div className="border-t border-slate-100 pt-3 dark:border-white/[0.08]">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <p className="text-xs text-slate-400 dark:text-slate-500">
                  {t('skills.detail.model')}{' '}
                  <strong className="ml-1 font-mono font-semibold text-slate-700 dark:text-slate-200">
                    MiniMax-H3-Image
                  </strong>
                </p>
                {selected && (
                  <span className="rounded-full bg-blue-500/10 px-2.5 py-0.5 text-[11px] font-medium text-blue-600 dark:bg-blue-500/20 dark:text-blue-300">
                    当前使用中
                  </span>
                )}
              </div>

              <div className="mt-3 rounded-xl border border-slate-200/80 bg-slate-50/80 px-3 py-2.5 dark:border-white/10 dark:bg-white/[0.03]">
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <div className="flex items-center gap-2">
                    <span className="text-xs font-medium text-slate-600 dark:text-slate-300">
                      LoRA 强度（lora_scale）
                    </span>
                    <button
                      type="button"
                      onClick={() => onLoraScaleChange(card.recommendedScale)}
                      title="点击恢复该 LoRA 的推荐强度"
                      className="cursor-pointer rounded-full bg-blue-500/10 px-2 py-0.5 text-[10px] font-medium text-blue-600 hover:bg-blue-500/20 dark:bg-blue-500/15 dark:text-blue-300"
                    >
                      推荐 {card.recommendedScale.toFixed(1)}
                    </button>
                  </div>
                  <div className="flex flex-wrap items-center gap-1.5">
                    {LORA_SCALE_PRESETS.map((preset) => (
                      <button
                        key={preset}
                        type="button"
                        onClick={() => onLoraScaleChange(preset)}
                        className={`cursor-pointer rounded-lg px-2 py-1 text-[11px] font-medium transition-colors ${
                          Math.abs(loraScale - preset) < 0.01
                            ? 'bg-slate-900 text-white dark:bg-white dark:text-slate-950'
                            : 'bg-white text-slate-600 hover:bg-slate-200/70 dark:bg-white/10 dark:text-slate-300 dark:hover:bg-white/20'
                        }`}
                      >
                        {preset.toFixed(1)}
                      </button>
                    ))}
                    <input
                      type="range"
                      aria-label="LoRA 强度"
                      min={0.1}
                      max={1.5}
                      step={0.05}
                      value={loraScale}
                      onChange={(e) => onLoraScaleChange(Number(e.target.value))}
                      className="ml-1 w-20 accent-slate-900 dark:accent-white"
                    />
                    <span className="w-8 text-right font-mono text-[11px] font-semibold text-slate-800 dark:text-slate-200">
                      {loraScale.toFixed(2)}
                    </span>
                  </div>
                </div>
              </div>

              <p className="mt-3 text-[13px] leading-6 text-slate-600 dark:text-slate-300">
                {card.description}
              </p>
              <div className="mt-3 flex flex-wrap gap-2">
                {[card.isBuiltin ? '内置 LoRA' : card.isPreset ? '预设 LoRA' : '动态 LoRA', card.badge, 'MiniMax-H3-Image'].filter(Boolean).map((tag) => (
                  <span key={tag} className="rounded-md bg-slate-100 px-2 py-1 text-[11px] text-slate-500 dark:bg-white/5 dark:text-neutral-400">
                    {tag}
                  </span>
                ))}
              </div>
            </div>

            <section aria-labelledby="lora-usage-heading" className="pt-2">
              <h3 id="lora-usage-heading" className="mb-3 text-[15px] font-medium">使用指南与提示词规范</h3>
              <div className="rounded-2xl border border-slate-200/75 bg-[#F9FAFB] p-4 sm:p-5 dark:border-white/[0.08] dark:bg-white/[0.02]">
                <MarkdownBody
                  content={card.usageGuide}
                  accentColor="slate"
                  className="break-words text-[12px]/[18px]! font-normal [&_p]:leading-[18px] [&_h3]:text-[14px] [&_h3]:font-semibold"
                />
              </div>
            </section>
          </div>
        </div>

        {/* 固定底部主要操作 */}
        <footer className="flex shrink-0 flex-wrap items-center justify-end gap-2 bg-white/95 px-4 pb-4 pt-3 backdrop-blur-md sm:pt-5 dark:bg-[#252525]/95">
          {selected && (
            <button
              type="button"
              onClick={() => {
                onClear();
                onClose();
              }}
              className="mr-auto cursor-pointer rounded-full px-3 py-2 text-xs text-slate-500 hover:bg-slate-100 dark:text-neutral-400 dark:hover:bg-white/5"
            >
              {t('skills.stopUsing')}
            </button>
          )}
          <button
            type="button"
            onClick={async () => {
              try {
                await navigator.clipboard.writeText(card.alias);
                showToast?.(`已复制 LoRA 标识：${card.alias}`);
              } catch {
                showToast?.(t('skills.detail.copyFailed'));
              }
            }}
            className="flex cursor-pointer items-center gap-1.5 rounded-full border border-slate-200 px-4 py-2.5 text-xs text-slate-600 hover:bg-slate-50 dark:border-white/15 dark:text-neutral-300 dark:hover:bg-white/5"
          >
            <Copy size={13} />
            复制标识
          </button>
          <button
            type="button"
            onClick={() => onUse()}
            className="flex min-h-[40px] min-w-[104px] cursor-pointer items-center justify-center gap-1.5 rounded-full px-4 text-xs font-medium text-slate-600 transition hover:bg-slate-100 active:scale-95 dark:text-neutral-300 dark:hover:bg-white/5"
          >
            <span>{t('skills.detail.useNow')}</span>
            <CornerDownLeft size={13} />
          </button>
          <button
            type="button"
            onClick={() => onUse(card.examplePrompt)}
            className="flex cursor-pointer items-center gap-1.5 rounded-full bg-slate-950 px-5 py-2.5 text-xs font-semibold text-white transition hover:bg-slate-800 focus-visible:outline-2 focus-visible:outline-blue-500 dark:bg-white dark:text-slate-950 dark:hover:bg-slate-200"
          >
            {t('skills.cards.example')}
            <CornerDownLeft size={13} />
          </button>
        </footer>
      </div>
    </div>,
    document.body,
  );
}

export function PromptBarLoraTabPanel({
  options,
  loading,
  warning,
  searchQuery,
  activeLora,
  favorites,
  onRefresh,
  onToggleFavorite,
  onSelectLora,
  onClearLora,
  onOpenDetail,
}: PromptBarLoraTabPanelProps) {
  const selectedAlias = activeLora?.trim() || '';
  const allCards = buildLoraCards(options, selectedAlias);
  const filtered = filterH3LoraCards(allCards, searchQuery);

  if (loading && !filtered.length) {
    return (
      <div className="grid grid-cols-1 gap-x-5 gap-y-6 sm:grid-cols-2 lg:grid-cols-3">
        {[1, 2, 3].map((i) => (
          <div key={i} className="aspect-[16/11] animate-pulse rounded-2xl bg-slate-200/60 dark:bg-white/[0.04]" />
        ))}
      </div>
    );
  }

  return (
    <div className="space-y-4">
      {warning && (
        <div className="flex flex-wrap items-center justify-between gap-2 rounded-xl bg-amber-50 px-3.5 py-2.5 text-xs text-amber-700 dark:bg-amber-500/10 dark:text-amber-300">
          <span>远端 LoRA 服务提示：{warning}</span>
          <button
            type="button"
            onClick={onRefresh}
            className="inline-flex cursor-pointer items-center gap-1 font-medium underline underline-offset-2"
          >
            <RefreshCw className={`h-3 w-3 ${loading ? 'animate-spin' : ''}`} />
            重试刷新
          </button>
        </div>
      )}

      <div className="grid grid-cols-1 gap-x-5 gap-y-6 sm:grid-cols-2 lg:grid-cols-3">
        {filtered.map((card) => (
          <SkillCard
            key={card.alias}
            skill={loraCardToSkillItem(card)}
            isActive={selectedAlias === card.alias}
            isFavorite={favorites.has(LoraFavoriteKey(card.alias))}
            onToggleFavorite={() => onToggleFavorite(card.alias)}
            onUseSkill={(_, example) => {
              if (!example && selectedAlias === card.alias) {
                onClearLora();
                return;
              }
              onSelectLora(card.alias, example ? card.examplePrompt : undefined);
            }}
            onDetail={() => onOpenDetail(card.alias)}
            onEdit={() => onOpenDetail(card.alias)}
            onDelete={() => {}}
            onFeed={() => {}}
          />
        ))}
        {!filtered.length && !loading && (
          <p className="col-span-full py-10 text-center text-xs text-slate-500">
            {warning
              ? '暂未拉取到远端 LoRA 列表，请检查推理通道连通性后点击右上角刷新'
              : searchQuery.trim()
                ? '暂无匹配的 LoRA'
                : '当前云端尚未安装 LoRA（将权重放入 /root/autodl-tmp/loras/ 后点击右上角刷新即可自动拉取）'}
          </p>
        )}
      </div>
    </div>
  );
}
