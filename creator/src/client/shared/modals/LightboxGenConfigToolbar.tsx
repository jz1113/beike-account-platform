import React, { useState, useRef, useEffect } from 'react';
import { ChevronDown, Check } from 'lucide-react';
import { useI18n } from '@client/shared/i18n';
import { getModelIcon } from '../ui/ModelIcons';
import { type ImageCapabilityResolution } from '@shared/domain/media/imageCapabilities';
import { resolveLightboxImageParameters, type useLightboxImageModels } from '../hooks/useCanvasToolConfig';

export interface LightboxGenConfigToolbarProps {
  availableImageModels: ReturnType<typeof useLightboxImageModels>;
  selectedModelId: string;
  onSelectModel: (modelId: string) => void;
  selectedQuality: ImageCapabilityResolution;
  onSelectQuality: (quality: ImageCapabilityResolution) => void;
  selectedAspectId: string;
  onSelectAspect: (aspectId: string) => void;
  hideAspect?: boolean;
  className?: string;
  theme?: 'light' | 'dark';
}

export const LightboxGenConfigToolbar: React.FC<LightboxGenConfigToolbarProps> = ({
  availableImageModels,
  selectedModelId,
  onSelectModel,
  selectedQuality,
  onSelectQuality,
  selectedAspectId,
  onSelectAspect,
  hideAspect = false,
  className = '',
  theme = 'light',
}) => {
  const { t } = useI18n();
  const isDark = theme === 'dark';
  const params = resolveLightboxImageParameters(selectedModelId, selectedAspectId, selectedQuality);
  const showResolution = params.resolutions.length > 1;
  const showAspect = !hideAspect && params.ratios.length > 1;
  const showSize = Boolean(selectedModelId) && (showResolution || showAspect);
  const sizeSummary = [
    showResolution ? params.resolution : '',
    showAspect ? (params.aspect === 'smart' ? t('resultTools.smartRatio') : params.aspect) : '',
  ].filter(Boolean).join(' · ');

  // 下拉菜单显示控制
  const [showModelDropdown, setShowModelDropdown] = useState<boolean>(false);
  const [showSizeDropdown, setShowSizeDropdown] = useState<boolean>(false);
  const modelDropdownRef = useRef<HTMLDivElement>(null);
  const sizeDropdownRef = useRef<HTMLDivElement>(null);

  useEffect(() => {
    const handlePointerDown = (e: PointerEvent) => {
      if (
        modelDropdownRef.current &&
        !modelDropdownRef.current.contains(e.target as Node)
      ) {
        setShowModelDropdown(false);
      }
      if (
        sizeDropdownRef.current &&
        !sizeDropdownRef.current.contains(e.target as Node)
      ) {
        setShowSizeDropdown(false);
      }
    };
    document.addEventListener('pointerdown', handlePointerDown);
    return () => document.removeEventListener('pointerdown', handlePointerDown);
  }, []);

  const activeModel = availableImageModels.find(model => model.id === selectedModelId);
  const modelLabel = activeModel?.name || t('resultTools.noModel');

  return (
    <div className={`relative flex flex-wrap items-center gap-1.5 sm:gap-2 ${className}`}>
      {/* 1. 模型选择下拉框 */}
      <div ref={modelDropdownRef}>
        <button
          type="button"
          onClick={() => {
            setShowModelDropdown((prev) => !prev);
            setShowSizeDropdown(false);
          }}
          className={`flex items-center gap-1.5 px-2.5 py-1.5 rounded-xl text-[11px] font-medium transition-all cursor-pointer border ${
            isDark
              ? showModelDropdown
                ? 'bg-zinc-800 border-zinc-500 text-white shadow-xs'
                : 'bg-zinc-800/80 hover:bg-zinc-800 border-zinc-700/60 text-zinc-200'
              : showModelDropdown
                ? 'bg-slate-100 border-slate-300 text-slate-950 shadow-2xs dark:border-white/25 dark:text-slate-100 dark:bg-white/10'
                : 'bg-slate-100/80 hover:bg-slate-100 border-slate-200/60 text-slate-700 dark:text-slate-200 dark:hover:bg-white/10 dark:bg-white/10 dark:border-white/10'
          }`}
          disabled={!availableImageModels.length}
          aria-expanded={Boolean(availableImageModels.length && showModelDropdown)}
          title={t(availableImageModels.length ? 'resultTools.switchModel' : 'resultTools.settingsEnableModel')}
        >
          <div className="w-3.5 h-3.5 flex items-center justify-center shrink-0">
            {activeModel && getModelIcon(activeModel.modelId, 'w-3.5 h-3.5', true, isDark)}
          </div>
          <span className="truncate max-w-[85px] sm:max-w-[120px] inline-block font-semibold">
            {modelLabel}
          </span>
          <ChevronDown className="w-3 h-3 opacity-60 shrink-0 ml-0.5" />
        </button>

        {/* 模型下拉菜单 (向上弹出) */}
        {availableImageModels.length > 0 && showModelDropdown && (
          <div
            className={`absolute left-0 sm:left-auto sm:right-0 bottom-full mb-2 w-60 max-w-[calc(100vw-4rem)] sm:w-72 rounded-2xl border shadow-2xl p-2.5 z-50 animate-fade-in origin-bottom space-y-1.5 text-left ${
              isDark
                ? 'bg-[#1e1f22] border-zinc-700/90 text-zinc-200'
                : 'bg-white border-slate-200/90 text-slate-800 dark:text-slate-100 dark:border-white/10 dark:bg-[#18191c]'
            }`}
          >
            <div
              className={`px-2 py-1 text-[11px] font-mono border-b pb-1.5 flex items-center justify-between ${
                isDark
                  ? 'text-zinc-400 border-zinc-800'
                  : 'text-slate-400 border-slate-100 dark:border-white/10'
              }`}
            >
              <span>{t('resultTools.modelSettings')}</span>
              <span className={`text-[10px] ${isDark ? 'text-zinc-500' : 'text-slate-400'}`}>
                {t('resultTools.modelCount', { count: availableImageModels.length })}
              </span>
            </div>
            <div className="max-h-56 overflow-y-auto space-y-1 pr-0.5">
              {availableImageModels.map((m) => {
                const isSelected = selectedModelId === m.id;
                const label = m.name;
                return (
                  <button
                    key={m.id}
                    type="button"
                    onClick={() => {
                      onSelectModel(m.id);
                      setShowModelDropdown(false);
                    }}
                    className={`w-full text-left p-2 rounded-xl text-xs flex items-center justify-between transition-all cursor-pointer group ${
                      isDark
                        ? isSelected
                          ? 'bg-zinc-800 border border-zinc-700 text-white font-semibold shadow-xs'
                          : 'hover:bg-zinc-800/60 text-zinc-300'
                        : isSelected
                          ? 'bg-slate-50 border border-slate-200 text-slate-900 font-semibold shadow-2xs dark:text-slate-100 dark:bg-white/5 dark:border-white/10'
                          : 'hover:bg-slate-50 text-slate-700 dark:text-slate-200 dark:hover:bg-white/5'
                    }`}
                  >
                    <div className="flex items-center gap-2 min-w-0 flex-1">
                      <div
                        className={`w-6 h-6 rounded-lg flex items-center justify-center shrink-0 p-0.5 group-hover:scale-105 transition-transform border ${
                          isDark
                            ? 'bg-zinc-800/80 border-zinc-700/60'
                            : 'bg-slate-50 border-slate-100 dark:bg-white/5 dark:border-white/10'
                        }`}
                      >
                        {getModelIcon(m.modelId, 'w-4 h-4', true, isDark)}
                      </div>
                      <div className="min-w-0 flex-1">
                        <span
                          className={`truncate text-[11px] font-bold ${
                            isDark ? 'text-zinc-100' : 'text-slate-900 dark:text-slate-100'
                          }`}
                        >
                          {label}
                        </span>
                      </div>
                    </div>
                    {isSelected && (
                      <Check
                        className={`w-3.5 h-3.5 stroke-[2.5] shrink-0 ml-1.5 ${
                          isDark ? 'text-white' : 'text-slate-900 dark:text-slate-100'
                        }`}
                      />
                    )}
                  </button>
                );
              })}
            </div>
          </div>
        )}
      </div>

      {/* 2. 分辨率与尺寸选择下拉框 */}
      {showSize && <div ref={sizeDropdownRef}>
        <button
          type="button"
          onClick={() => {
            setShowSizeDropdown((prev) => !prev);
            setShowModelDropdown(false);
          }}
          className={`flex items-center gap-1 px-2.5 py-1.5 rounded-xl text-[11px] font-medium transition-all cursor-pointer border ${
            isDark
              ? showSizeDropdown
                ? 'bg-zinc-800 border-zinc-500 text-white shadow-xs'
                : 'bg-zinc-800/80 hover:bg-zinc-800 border-zinc-700/60 text-zinc-200'
              : showSizeDropdown
                ? 'bg-slate-100 border-slate-300 text-slate-950 shadow-2xs dark:border-white/25 dark:text-slate-100 dark:bg-white/10'
                : 'bg-slate-100/80 hover:bg-slate-100 border-slate-200/60 text-slate-700 dark:text-slate-200 dark:hover:bg-white/10 dark:bg-white/10 dark:border-white/10'
          }`}
          aria-expanded={showSizeDropdown}
          title={t('resultTools.sizeSettings')}
        >
          <span className="font-mono font-bold">{sizeSummary}</span>
          <ChevronDown className="w-3 h-3 opacity-60 shrink-0 ml-0.5" />
        </button>

        {/* 分辨率与尺寸下拉菜单 (向上弹出) */}
        {showSizeDropdown && (
          <div
            className={`absolute left-0 sm:left-auto sm:right-0 bottom-full mb-2 w-64 max-w-[calc(100vw-4rem)] rounded-2xl border shadow-2xl p-3 z-50 animate-fade-in origin-bottom space-y-3 text-left ${
              isDark
                ? 'bg-[#1e1f22] border-zinc-700/90 text-zinc-200'
                : 'bg-white border-slate-200/90 text-slate-800 dark:text-slate-100 dark:border-white/10 dark:bg-[#18191c]'
            }`}
          >
            {showResolution && <div className="space-y-1.5">
              <div className="text-[11px] font-bold">{t('canvasFields.resolution')}</div>
              <div className={`flex gap-1.5 rounded-xl p-1 ${isDark ? 'bg-zinc-900/90' : 'bg-slate-100/80 dark:bg-white/10'}`}>
                {params.resolutions.map((q) => {
                  const isSelected = params.resolution === q;
                  return (
                    <button
                      key={q}
                      type="button"
                      onClick={() => onSelectQuality(q)}
                      aria-pressed={isSelected}
                      className={`flex-1 py-1 text-xs font-mono font-bold rounded-lg transition-all cursor-pointer text-center ${
                        isDark
                          ? isSelected
                            ? 'bg-zinc-700 text-white shadow-xs'
                            : 'text-zinc-400 hover:text-zinc-200'
                          : isSelected
                            ? 'bg-white text-slate-900 shadow-xs dark:text-slate-100 dark:bg-[#18191c]'
                            : 'text-slate-500 hover:text-slate-800 dark:hover:text-slate-100 dark:text-slate-400'
                      }`}
                    >
                      {q}
                    </button>
                  );
                })}
              </div>
            </div>}

            {showAspect && (
              <div className="space-y-1.5">
                <div
                  className={`text-[11px] font-bold flex items-center justify-between ${
                    isDark ? 'text-zinc-200' : 'text-slate-700 dark:text-slate-200'
                  }`}
                >
                  <span>{t('resultTools.outputAspect')}</span>
                  <span
                    className={`text-[10px] font-normal ${
                      isDark ? 'text-zinc-400' : 'text-slate-400'
                    }`}
                  >
                    {t('resultTools.aspect')}
                  </span>
                </div>
                <div className="grid grid-cols-4 gap-1">
                  {params.ratios.map((ratio) => {
                    const isSelected = params.aspect === ratio.id;
                    return (
                      <button
                        key={ratio.id}
                        type="button"
                        aria-pressed={isSelected}
                        onClick={() => {
                          onSelectAspect(ratio.id);
                          setShowSizeDropdown(false);
                        }}
                        className={`py-1 px-1.5 rounded-lg text-[11px] font-mono font-medium transition-all text-center cursor-pointer ${
                          isDark
                            ? isSelected
                              ? 'bg-white text-zinc-950 font-bold shadow-xs'
                              : 'bg-zinc-800/70 hover:bg-zinc-800 border border-zinc-700/40 text-zinc-300'
                            : isSelected
                              ? 'bg-slate-900 text-white font-bold shadow-xs dark:bg-white dark:text-slate-950'
                              : 'bg-slate-50 hover:bg-slate-100 text-slate-700 dark:text-slate-200 dark:hover:bg-white/10 dark:bg-white/5'
                        }`}
                      >
                        {ratio.id === 'smart' ? t('resultTools.smartRatio') : ratio.label}
                      </button>
                    );
                  })}
                </div>
              </div>
            )}
          </div>
        )}
      </div>}
    </div>
  );
};
