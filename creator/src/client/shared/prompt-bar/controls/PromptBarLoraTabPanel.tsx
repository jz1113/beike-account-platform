import { useCallback, useEffect, useState } from 'react';
import { RefreshCw } from 'lucide-react';
import { SkillCard } from '@client/shared/skills/components/SkillCard';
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
