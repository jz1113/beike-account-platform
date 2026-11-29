import { useI18n } from '@client/shared/i18n';
import React, { useState, useEffect } from 'react';
import {
  X,
  RotateCcw,
  Sun,
  ArrowUp,
  HelpCircle,
  Loader2,
} from 'lucide-react';
import { LightboxGenConfigToolbar } from '@client/shared/modals/LightboxGenConfigToolbar';
import { useAppTheme } from '@client/shared/hooks/useAppTheme';
import { useCanvasToolConfig } from '@client/shared/hooks/useCanvasToolConfig';
import { useCanvasToolSubmission } from '@client/shared/hooks/useCanvasToolSubmission';
import {
  DEFAULT_LIGHTING_PARAMS,
  LIGHT_DIRECTION_COORDS_BY_VIEW,
  PRESET_LIGHT_COLORS,
  type LightingParams,
  type MainLightDirection,
} from "../../application/canvasNodeFactory";
import { CanvasLightingPreview } from "./CanvasLightingPreview";
import type { CanvasLightingModalProps } from "./CanvasLightingPreview";

export { CanvasLightingPreview } from "./CanvasLightingPreview";

export {
  DEFAULT_LIGHTING_PARAMS,
  LIGHT_DIRECTION_COORDS_BY_VIEW,
  PRESET_LIGHT_COLORS,
  type LightingParams,
  type MainLightDirection,
};

export const CanvasLightingModal: React.FC<CanvasLightingModalProps> = ({
  isOpen,
  inline = false,
  onClose,
  node,
  onSubmit,
}) => {
  const { t } = useI18n();
  const { isDark } = useAppTheme();
  const { availableImageModels, selectedModelId, selectedQuality, selectedAspectId, handleSelectModel, handleSelectQuality, handleSelectAspect } = useCanvasToolConfig();

  const [params, setParams] = useState<LightingParams>(DEFAULT_LIGHTING_PARAMS);
  const [showColorPicker, setShowColorPicker] = useState(false);
  const { isSubmitting, submitError, submit } = useCanvasToolSubmission(isOpen, onClose);

  useEffect(() => {
    if (isOpen) {
      setParams(DEFAULT_LIGHTING_PARAMS);
      setShowColorPicker(false);
    }
  }, [isOpen]);

  const handleSelectDirection = (dir: MainLightDirection) => {
    setParams((prev) => ({
      ...prev,
      mainLight: dir,
      lightCoords: LIGHT_DIRECTION_COORDS_BY_VIEW[prev.viewMode][dir],
    }));
  };

  const handleReset = () => {
    setParams(DEFAULT_LIGHTING_PARAMS);
  };

  const handleSubmit = () => {
    const finalParams: LightingParams = {
      ...params,
      model: selectedModelId,
      quality: selectedQuality,
      aspectRatio: selectedAspectId,
    };
    void submit(() => onSubmit(finalParams, {
      model: selectedModelId,
      quality: selectedQuality,
      aspectRatio: selectedAspectId,
    }));
  };

  if (!isOpen || !node) return null;

  const panelContent = (
    <div
      data-lighting-panel="true"
      className="relative w-[496px] max-w-[calc(100vw-24px)] rounded-2xl border border-slate-200 bg-white text-zinc-900 dark:border-white/10 dark:bg-[#202024] dark:text-zinc-100 p-4 shadow-xl dark:shadow-[0_20px_50px_rgba(0,0,0,0.65)] select-none"
      onMouseDown={(e) => e.stopPropagation()}
      onPointerDown={(e) => e.stopPropagation()}
      onClick={(e) => e.stopPropagation()}
    >
      {/* 顶部标题栏 */}
      <div className="flex items-center justify-between mb-3">
        <h3 className="text-[13px] font-medium text-zinc-800 dark:text-zinc-200 tracking-wide">{t('canvasFields.lighting.lighting')}</h3>
        <button
          type="button"
          onClick={onClose}
          aria-label={t('canvasFields.lighting.closeDialog')}
          className="p-0.5 rounded-md text-zinc-500 hover:text-zinc-900 dark:text-zinc-400 dark:hover:text-white transition-colors cursor-pointer"
          title={t('common.close')}
        >
          <X className="w-4 h-4" />
        </button>
      </div>

      {/* 主体两栏布局 */}
      <div className="flex items-stretch gap-4">
        <CanvasLightingPreview node={node} params={params} setParams={setParams} />

        {/* 右侧：参数控制面板 */}
        <div className="flex-1 min-w-0 flex flex-col gap-3.5 text-xs">
          {/* 1. 全局 / 智能模式 */}
          <div className="flex items-center justify-between">
            <span className="font-medium text-zinc-800 dark:text-zinc-200">{t('canvasFields.lighting.global')}</span>
            <label className="flex items-center gap-2 cursor-pointer">
              <span className="text-zinc-600 dark:text-zinc-400 text-xs">{t('canvasFields.lighting.smart')}</span>
              <input
                type="checkbox"
                role="switch"
                aria-label={t('canvasFields.lighting.toggleSmart')}
                checked={params.smartMode}
                onChange={(e) => setParams((prev) => ({ ...prev, smartMode: e.target.checked }))}
                className="sr-only peer"
              />
              <div className="w-8 h-4 rounded-full border border-slate-300 bg-slate-300 dark:border-white/20 dark:bg-[#2a2a2e] peer-focus:outline-none peer-checked:after:translate-x-4 after:content-[''] after:absolute after:top-[2px] after:left-[2px] after:bg-white after:rounded-full after:h-2.5 after:w-2.5 after:transition-all peer-checked:bg-neutral-700 dark:peer-checked:bg-neutral-500 relative" />
            </label>
          </div>

          {/* 2. 亮度 */}
          <div className="flex items-center justify-between gap-2">
            <div className="flex items-center gap-1 shrink-0">
              <span className="text-zinc-700 dark:text-zinc-300">{t('canvasFields.lighting.brightness')}</span>
              <HelpCircle className="w-3 h-3 text-zinc-500 hover:text-zinc-800 dark:hover:text-zinc-300 cursor-help" />
            </div>
            <div className="flex items-center gap-2 flex-1 justify-end">
              <input
                type="range"
                min="0"
                max="100"
                aria-label={t('canvasFields.lighting.brightness')}
                value={params.brightness}
                onChange={(e) => setParams((prev) => ({ ...prev, brightness: Number(e.target.value) }))}
                className="multi-angle-slider flex-1 cursor-pointer"
              />
              <div className="flex items-center gap-1 border border-slate-200 bg-slate-100 dark:border-white/10 dark:bg-[#252529] rounded-md px-1.5 py-0.5 text-[11px] text-zinc-700 dark:text-zinc-300 w-14 justify-center shrink-0 tabular-nums">
                <Sun className="w-3 h-3 text-zinc-600 dark:text-zinc-400" />
                <span>{params.brightness} %</span>
              </div>
            </div>
          </div>

          {/* 3. 颜色 */}
          <div className="flex items-center gap-3 relative">
            <div className="flex items-center gap-1">
              <span className="text-zinc-700 dark:text-zinc-300">{t('canvasFields.lighting.color')}</span>
              <HelpCircle className="w-3 h-3 text-zinc-500 hover:text-zinc-800 dark:hover:text-zinc-300 cursor-help" />
            </div>

            <div className="relative">
              <button
                type="button"
                onClick={() => setShowColorPicker(!showColorPicker)}
                className="w-11 h-5 rounded border border-slate-300 bg-white dark:border-white/25 relative overflow-hidden shadow-xs cursor-pointer hover:border-slate-500 dark:hover:border-white/50 transition-colors"
                title={t('canvasFields.lighting.chooseColor')}
              >
                {params.color === 'original' ? (
                  <div className="absolute inset-0 flex items-center justify-center">
                    <div className="w-[120%] h-[1.5px] bg-red-500 rotate-[-22deg]" />
                  </div>
                ) : (
                  <div
                    className="w-full h-full"
                    style={{ backgroundColor: params.color }}
                  />
                )}
              </button>

              {showColorPicker && (
                <div className="absolute left-0 top-7 z-30 border border-slate-200 bg-white dark:border-white/10 dark:bg-[#202024] rounded-xl p-2.5 shadow-[0_16px_40px_rgba(0,0,0,0.65)] flex flex-col gap-2 w-48">
                  <div className="text-[11px] font-medium text-zinc-600 dark:text-zinc-400">{t('canvasFields.lighting.colors')}</div>
                  <div className="grid grid-cols-3 gap-1.5">
                    {PRESET_LIGHT_COLORS.map((item) => (
                      <button
                        key={item.value}
                        type="button"
                        onClick={() => {
                          setParams((prev) => ({ ...prev, color: item.value }));
                          setShowColorPicker(false);
                        }}
                        className={`flex flex-col items-center gap-1 p-1 rounded-lg border transition-all cursor-pointer ${
                          params.color === item.value
                            ? 'border-neutral-500 bg-neutral-100 font-medium dark:border-white dark:bg-white/15'
                            : 'border-white/10 hover:border-slate-300 bg-white dark:border-white/25/5'
                        }`}
                        title={t(`canvasFields.lighting.presetColors.${item.labelKey}`)}
                      >
                        {item.value === 'original' ? (
                          <div className="w-5 h-5 rounded-full bg-white relative overflow-hidden border border-slate-300 dark:border-white/20">
                            <div className="absolute inset-0 flex items-center justify-center">
                              <div className="w-full h-[2px] bg-red-500 rotate-[-30deg]" />
                            </div>
                          </div>
                        ) : (
                          <div
                            className="w-5 h-5 rounded-full border border-slate-300 dark:border-white/20 shadow-xs"
                            style={{ backgroundColor: item.color }}
                          />
                        )}
                        <span className="text-[9px] text-zinc-700 dark:text-zinc-300 truncate w-full text-center">
                          {t(`canvasFields.lighting.presetColors.${item.labelKey}`)}
                        </span>
                      </button>
                    ))}
                  </div>

                  <div className="pt-1.5 border-t border-slate-200 dark:border-white/10 flex items-center justify-between">
                    <span className="text-[10px] text-zinc-600 dark:text-zinc-400">{t('canvasFields.lighting.customColor')}</span>
                    <input
                      type="color"
                      aria-label={t('canvasFields.lighting.customColor')}
                      value={params.color === 'original' ? '#ffffff' : params.color}
                      onChange={(e) => setParams((prev) => ({ ...prev, color: e.target.value }))}
                      className="w-6 h-6 rounded cursor-pointer bg-transparent border-0"
                    />
                  </div>
                </div>
              )}
            </div>
          </div>

          {/* 4. 主光源 (6 个方位按钮组) */}
          <div className="flex flex-col gap-2 pt-0.5">
            <span className="text-zinc-700 dark:text-zinc-300">{t('canvasFields.lighting.key')}</span>
            <div className="grid grid-cols-3 gap-2">
              {(
                [
                  { key: 'left' },
                  { key: 'top' },
                  { key: 'right' },
                  { key: 'front' },
                  { key: 'bottom' },
                  { key: 'back' },
                ] as const
              ).map((dir) => {
                const isSelected = params.mainLight === dir.key;
                return (
                  <button
                    key={dir.key}
                    type="button"
                    onClick={() => handleSelectDirection(dir.key)}
                    className={`h-8 rounded-lg text-xs font-medium transition-all cursor-pointer flex items-center justify-center border ${
                      isSelected
                        ? 'border-neutral-500 bg-neutral-100 text-neutral-800 shadow-xs font-semibold dark:bg-[#38383d] dark:text-white dark:border-white/30'
                        : 'border-slate-200 bg-slate-50 text-zinc-700 hover:border-slate-400 hover:text-zinc-900 dark:border-white/[0.08] dark:bg-[#252529] dark:text-zinc-400 dark:hover:border-white/20 dark:hover:text-zinc-200'
                    }`}
                  >
                    {t(`canvasFields.lighting.${dir.key}`)}
                  </button>
                );
              })}
            </div>
          </div>

          {/* 5. 轮廓光 */}
          <div className="flex items-center justify-between pt-0.5">
            <div className="flex items-center gap-1">
              <span className="text-zinc-700 dark:text-zinc-300">{t('canvasFields.lighting.rim')}</span>
              <HelpCircle className="w-3 h-3 text-zinc-500 hover:text-zinc-800 dark:hover:text-zinc-300 cursor-help" />
            </div>
            <label className="flex items-center cursor-pointer">
              <input
                type="checkbox"
                role="switch"
                aria-label={t('canvasFields.lighting.toggleRim')}
                checked={params.rimLight}
                onChange={(e) => setParams((prev) => ({ ...prev, rimLight: e.target.checked }))}
                className="sr-only peer"
              />
              <div className="w-8 h-4 rounded-full border border-slate-300 bg-slate-300 dark:border-white/20 dark:bg-[#2a2a2e] peer-focus:outline-none peer-checked:after:translate-x-4 after:content-[''] after:absolute after:top-[2px] after:left-[2px] after:bg-white after:rounded-full after:h-2.5 after:w-2.5 after:transition-all peer-checked:bg-neutral-700 dark:peer-checked:bg-neutral-500 relative" />
            </label>
          </div>
        </div>
      </div>

      {submitError && <p role="alert" className="pt-2.5 text-xs text-rose-700 dark:text-rose-400">{submitError}</p>}

      {/* 底部控制栏 (Footer) */}
      <div className="mt-4 pt-3 border-t border-slate-200 dark:border-white/[0.08] flex items-center justify-between">
        <button
          type="button"
          onClick={handleReset}
          className="flex items-center gap-1.5 text-[11px] text-zinc-600 hover:text-zinc-900 dark:text-zinc-400 dark:hover:text-zinc-200 transition-colors cursor-pointer"
        >
          <RotateCcw className="w-3.5 h-3.5" />
          <span>{t('canvasFields.lighting.reset')}</span>
        </button>

        {inline ? (
          <div className="flex items-center gap-2.5">
            <button
              type="button"
              onClick={handleSubmit}
              disabled={isSubmitting}
              className="w-7 h-7 rounded-lg bg-zinc-900 text-white hover:bg-zinc-700 dark:bg-[#d4d4d8] dark:hover:bg-white dark:text-zinc-900 flex items-center justify-center shadow-xs transition-all cursor-pointer active:scale-95 disabled:opacity-50"
              title={t('canvasFields.lighting.apply')}
              aria-label={t('canvasFields.lighting.apply')}
            >
              {isSubmitting ? (
                <Loader2 className="w-3.5 h-3.5 animate-spin" />
              ) : (
                <ArrowUp className="w-3.5 h-3.5 stroke-[2.2]" />
              )}
            </button>
          </div>
        ) : (
          <div className="flex items-center gap-2 sm:gap-3">
            <LightboxGenConfigToolbar
              availableImageModels={availableImageModels}
              theme={isDark ? 'dark' : 'light'}
              selectedModelId={selectedModelId}
              onSelectModel={handleSelectModel}
              selectedQuality={selectedQuality}
              onSelectQuality={handleSelectQuality}
              selectedAspectId={selectedAspectId}
              onSelectAspect={handleSelectAspect}
            />
            <button
              type="button"
              onClick={handleSubmit}
              disabled={isSubmitting}
              className="w-9 h-8 rounded-lg flex items-center justify-center transition-all cursor-pointer active:scale-95 bg-zinc-900 text-white hover:bg-zinc-700 dark:bg-white dark:hover:bg-zinc-200 dark:text-zinc-900 shadow-sm disabled:opacity-50"
              title={t('canvasFields.lighting.apply')}
            >
              {isSubmitting ? (
                <Loader2 className="w-4 h-4 animate-spin" />
              ) : (
                <ArrowUp className="w-4 h-4 stroke-[2.5]" />
              )}
            </button>
          </div>
        )}
      </div>
    </div>
  );

  if (inline) {
    return panelContent;
  }

  return (
    <div
      data-testid="lighting-modal-backdrop"
      className="fixed inset-0 z-50 flex items-center justify-center bg-black/50 backdrop-blur-xs p-4 animate-in fade-in duration-200"
      onClick={onClose}
    >
      {panelContent}
    </div>
  );
};

export default CanvasLightingModal;
