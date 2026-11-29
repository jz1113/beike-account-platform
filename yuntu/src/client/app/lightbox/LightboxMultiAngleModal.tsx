import { useI18n } from '@client/shared/i18n';
import { imageOutputTier } from '@shared/domain/media/imageCapabilities';
import React, { useState, useMemo, useCallback, useId } from 'react';
import {
  X,
  RotateCcw,
  ImageOff,
  ArrowUp,
  ArrowDown,
  ArrowLeft,
  ArrowRight,
  ArrowUpLeft,
  ArrowUpRight,
  ArrowDownLeft,
  ArrowDownRight,
  Circle,
} from 'lucide-react';
import { useCanvasToolConfig } from '@client/shared/hooks/useCanvasToolConfig';
import { useModalDialog } from '@client/shared/hooks/useModalDialog';
import { useLightboxEditImage } from './LightboxMediaPanel';
import { IsometricCameraChassis } from './IsometricCameraChassis';
import { LightboxGenConfigToolbar } from '@client/shared/modals/LightboxGenConfigToolbar';

export interface MultiAngleModalProps {
  onClose: () => void;
  imageUrl: string;
  originalPrompt?: string;
  onSubmitNovelView: (params: {
    azimuth: number;
    elevation: number;
    angleName: string;
    model: string;
    quality: string;
    aspectRatio?: string;
  }) => void | boolean;
}

interface PresetAngle {
  id: string;
  label: string;
  azimuth: number;
  elevation: number;
  Icon: React.ComponentType<{ className?: string }>;
}

const PRESET_ANGLES = [
  { id: 'top-left', label: '左上', azimuth: 315, elevation: 30, Icon: ArrowDownRight },
  { id: 'top', label: '俯视', azimuth: 0, elevation: 60, Icon: ArrowDown },
  { id: 'top-right', label: '右上', azimuth: 45, elevation: 30, Icon: ArrowDownLeft },
  { id: 'left', label: '左视', azimuth: 270, elevation: 0, Icon: ArrowRight },
  { id: 'front', label: '正视', azimuth: 0, elevation: 0, Icon: Circle },
  { id: 'right', label: '右视', azimuth: 90, elevation: 0, Icon: ArrowLeft },
  { id: 'bottom-left', label: '左下', azimuth: 315, elevation: -30, Icon: ArrowUpRight },
  { id: 'bottom', label: '仰视', azimuth: 0, elevation: -45, Icon: ArrowUp },
  { id: 'bottom-right', label: '右下', azimuth: 45, elevation: -30, Icon: ArrowUpLeft },
] as const satisfies readonly PresetAngle[];

export const MultiAngleModal: React.FC<MultiAngleModalProps> = ({
  onClose,
  imageUrl,
  originalPrompt = '',
  onSubmitNovelView,
}) => {
  const { t } = useI18n();
  const [azimuth, setAzimuth] = useState<number>(0); // 水平方位角 -180 ~ 180°
  const [elevation, setElevation] = useState<number>(0); // 垂直俯仰角 -60 ~ 80°

  const titleId = useId();
  const gradientId = useId();
  const dialogRef = useModalDialog(true, onClose, { initialFocusSelector: '[data-lightbox-close]' });
  const { src, size, imageProps } = useLightboxEditImage(imageUrl);
  const {
    availableImageModels, selectedModelId, selectedQuality, selectedAspectId,
    handleSelectModel, handleSelectQuality, handleSelectAspect,
  } = useCanvasToolConfig();

  const normalizedAzimuth = (azimuth + 360) % 360;
  const activePreset = PRESET_ANGLES.find(preset => preset.azimuth === normalizedAzimuth && preset.elevation === elevation);
  const canSubmit = Boolean(selectedModelId && size);

  const handleSelectPreset = useCallback((preset: PresetAngle) => {
    setAzimuth(preset.azimuth > 180 ? preset.azimuth - 360 : preset.azimuth);
    setElevation(preset.elevation);
  }, []);

  const handleReset = useCallback(() => {
    setAzimuth(0);
    setElevation(0);
  }, []);

  const handleSubmit = () => {
    if (!canSubmit) return;
    const submitted = onSubmitNovelView({
      azimuth: normalizedAzimuth,
      elevation,
      angleName: activePreset?.label || `${azimuth}° / ${elevation}°`,
      model: selectedModelId,
      quality: imageOutputTier(selectedQuality),
      aspectRatio: selectedAspectId,
    });
    if (submitted !== false) onClose();
  };

  // 将机位投影限制在中心参考图之外，避免两者重叠。
  const cameraPos = useMemo(() => {
    const Rx = 118; // 水平外轨半轴 (px)
    const Ry = 114; // 垂直外轨半轴 (px)
    const RyFront = 92; // 平视正前方外轨偏置 (px)

    const radA = (azimuth * Math.PI) / 180;

    // 1. 水平 X: 由 azimuth 方位角主导，在极点处经线微收拢，避免两极畸变
    const converge = Math.cos(((elevation * 0.4) * Math.PI) / 180);
    let x = Rx * Math.sin(radA) * converge;

    // 2. 垂直 Y: 由 elevation 仰角主导 (负仰角向下/仰视，正仰角向上/俯视)
    let yElev = 0;
    if (elevation >= 0) {
      // 俯视 0° ~ 80°，在 60° 达到标称顶端外轨 (-114px)
      const t = elevation / 60;
      yElev = -Ry * Math.pow(t, 0.82);
    } else {
      // 仰视 -60° ~ 0°，在 -45° 达到标称底端外轨 (+114px)
      const t = Math.abs(elevation) / 45;
      yElev = Ry * Math.pow(t, 0.82);
    }

    // 3. 平视赤道前沿分量：在平视 (elevation 接近 0) 时提供正前方舒适外环轨道 (+92px)，不挡中心主图
    const blendEquator = Math.max(0, 1 - Math.pow(Math.abs(elevation) / 28, 1.2));
    const yEquator = RyFront * Math.cos(radA) * blendEquator;

    let y = yElev * (1 - blendEquator * 0.4) + yEquator;

    // 4. 安全避障软外推：保证任意手动滑块输入下，摄像机机身绝不贴近或遮挡中心原图
    const safeRx = 92;
    const safeRy = 94;
    const normDist = Math.sqrt(Math.pow(x / safeRx, 2) + Math.pow(y / safeRy, 2));
    if (normDist < 1.0) {
      const push = 1.0 / Math.max(0.01, normDist);
      x *= push;
      y *= push;
    }

    return { x, y };
  }, [azimuth, elevation]);

  return (
    <div
      className="fixed inset-0 z-[100] flex items-center justify-center bg-black/65 p-4 select-none animate-fade-in"
      onClick={(event) => { event.stopPropagation(); onClose(); }}
    >
      <div
        ref={dialogRef} role="dialog" aria-modal="true" aria-labelledby={titleId} tabIndex={-1}
        className="bg-white dark:bg-[#1B1B1E] text-slate-900 dark:text-[#EDEDED] rounded-3xl p-6 sm:p-7 shadow-2xl dark:shadow-[0_20px_50px_rgba(0,0,0,0.6)] border border-slate-100 dark:border-white/10 max-w-[840px] w-full max-h-[calc(100dvh-2rem)] overflow-y-auto relative animate-scale-up"
        onClick={(e) => e.stopPropagation()}
      >
        {/* 顶部标题栏与关闭键 */}
        <div className="flex items-center justify-between pb-4 border-b border-slate-100 dark:border-white/10">
          <h3 id={titleId} className="text-[17px] font-bold text-slate-900 dark:text-white tracking-tight">{t('resultTools.angle.title')}</h3>
          <button
            type="button"
            onClick={onClose}
            className="p-1.5 rounded-xl text-slate-400 hover:text-slate-700 dark:hover:text-white hover:bg-slate-100 dark:hover:bg-white/10 transition-colors cursor-pointer"
            data-lightbox-close aria-label={t('common.close')} title={t('resultTools.closeEsc')}
          >
            <X className="w-5 h-5 stroke-[2.2]" />
          </button>
        </div>

        {/* 主体两栏布局：左侧 3D 球体视角视口 + 右侧参数方位控制器 */}
        <div className="mt-5 grid grid-cols-1 md:grid-cols-12 gap-6 items-center">
          {/* 左侧 3D 球体视口 */}
          <div className="md:col-span-7 bg-[#F8F9FA] dark:bg-[#151518] rounded-2xl p-6 relative flex flex-col items-center justify-center min-h-[310px] sm:min-h-[360px] overflow-hidden border border-slate-100/80 dark:border-white/10">
            {/* 球体外围 4 个微小方位指示箭头 */}
            <div className="absolute top-3 text-slate-300 dark:text-slate-600 pointer-events-none">
              <ArrowUp className="w-3.5 h-3.5 stroke-[2.5]" />
            </div>
            <div className="absolute bottom-3 text-slate-300 dark:text-slate-600 pointer-events-none">
              <ArrowDown className="w-3.5 h-3.5 stroke-[2.5]" />
            </div>
            <div className="absolute left-3 text-slate-300 dark:text-slate-600 pointer-events-none">
              <ArrowLeft className="w-3.5 h-3.5 stroke-[2.5]" />
            </div>
            <div className="absolute right-3 text-slate-300 dark:text-slate-600 pointer-events-none">
              <ArrowRight className="w-3.5 h-3.5 stroke-[2.5]" />
            </div>

            {/* 3D 经纬线立体微光球体 (290x290 开阔视界，带柔和立体内发光、淡灰经纬网格) */}
            <div className="relative w-[290px] h-[290px] max-sm:scale-75 flex items-center justify-center">
              <svg
                viewBox="0 0 290 290"
                className="absolute inset-0 w-full h-full pointer-events-none"
              >
                <defs>
                  {/* 球体立体微光底色 (径向发光渐变) */}
                  <radialGradient id={gradientId} cx="45%" cy="40%" r="55%">
                    <stop offset="0%" stopColor="#FFFFFF" stopOpacity="0.85" />
                    <stop offset="60%" stopColor="#F1F5F9" stopOpacity="0.5" />
                    <stop offset="100%" stopColor="#E2E8F0" stopOpacity="0.25" />
                  </radialGradient>
                </defs>

                {/* 球体微光实体底面 */}
                <circle cx="145" cy="145" r="126" fill={`url(#${gradientId})`} />

                {/* 外轮廓纤细实线 */}
                <circle
                  cx="145"
                  cy="145"
                  r="126"
                  fill="none"
                  stroke="#CBD5E1"
                  strokeWidth="0.85"
                  strokeOpacity="0.6"
                />

                {/* 纬线网络 (呈不同俯仰角椭圆) */}
                <ellipse cx="145" cy="145" rx="126" ry="42" fill="none" stroke="#CBD5E1" strokeWidth="0.75" strokeOpacity="0.45" />
                <ellipse cx="145" cy="145" rx="126" ry="84" fill="none" stroke="#CBD5E1" strokeWidth="0.75" strokeOpacity="0.45" />
                <ellipse cx="145" cy="110" rx="118" ry="32" fill="none" stroke="#CBD5E1" strokeWidth="0.6" strokeOpacity="0.35" />
                <ellipse cx="145" cy="180" rx="118" ry="32" fill="none" stroke="#CBD5E1" strokeWidth="0.6" strokeOpacity="0.35" />

                {/* 经线网络 (从北极到南极) */}
                <ellipse cx="145" cy="145" rx="42" ry="126" fill="none" stroke="#CBD5E1" strokeWidth="0.75" strokeOpacity="0.45" />
                <ellipse cx="145" cy="145" rx="84" ry="126" fill="none" stroke="#CBD5E1" strokeWidth="0.75" strokeOpacity="0.45" />
              </svg>

              <div className="relative z-10 flex w-28 h-24 items-center justify-center overflow-hidden rounded-xl bg-slate-100 shadow-lg dark:bg-zinc-800">
                {src ? (
                  <img {...imageProps} alt={originalPrompt || t('resultTools.angle.reference')} className="w-full h-full object-contain" />
                ) : (
                  <div className="flex flex-col items-center gap-1 text-xs text-slate-600 dark:text-slate-300">
                    <ImageOff className="w-5 h-5" />
                    {t('resultTools.imageFailed')}
                  </div>
                )}
              </div>

              <div
                className="absolute z-20 transition-all duration-300 ease-out motion-reduce:transition-none pointer-events-none"
                style={{
                  transform: `translate(${cameraPos.x}px, ${cameraPos.y}px)`,
                }}
              >
                <IsometricCameraChassis
                  imgSrc={size ? src : ''}
                  hasError={!src}
                  azimuth={normalizedAzimuth}
                  elevation={elevation}
                />
              </div>
            </div>

            {/* 左下角重置参数按钮 */}
            <button
              type="button"
              onClick={handleReset}
              className="absolute bottom-3 left-4 flex items-center gap-1.5 text-xs text-slate-500 hover:text-slate-800 transition-colors cursor-pointer py-1 px-2 rounded-lg hover:bg-slate-200/60 dark:hover:text-slate-100 dark:text-slate-400"
            >
              <span>{t('resultTools.angle.reset')}</span>
              <RotateCcw className="w-3.5 h-3.5 stroke-[2]" />
            </button>
          </div>

          {/* 右侧摄像机方位控制器 */}
          <div className="md:col-span-5 flex flex-col justify-between h-full space-y-5">
            {/* 摄像机方位 9 宫格预设 */}
            <div>
              <div className="text-[13px] font-bold text-slate-800 mb-3 dark:text-slate-100">{t('resultTools.angle.position')}</div>
              <div className="grid grid-cols-3 gap-2">
                {PRESET_ANGLES.map((preset) => {
                  const isSelected = activePreset?.id === preset.id;
                  const Icon = preset.Icon;
                  return (
                    <button
                      key={preset.id}
                      type="button"
                      onClick={() => handleSelectPreset(preset)}
                      aria-pressed={isSelected}
                      className={`h-9 rounded-xl text-[12px] font-medium transition-all flex items-center justify-center gap-1.5 cursor-pointer active:scale-95 ${
                        isSelected
                          ? 'bg-blue-100 text-blue-800 font-semibold ring-1 ring-inset ring-blue-400 dark:bg-blue-500/25 dark:text-blue-100 dark:ring-blue-400/70'
                          : 'bg-slate-100 hover:bg-slate-200 text-slate-700 dark:bg-white/8 dark:hover:bg-white/15 dark:text-slate-100'
                      }`}
                    >
                      <Icon className="w-3.5 h-3.5 stroke-[2.2]" />
                      <span>{t(`resultTools.angle.presets.${preset.id}`)}</span>
                    </button>
                  );
                })}
              </div>
            </div>

            {/* 水平与垂直精确滑块控制 */}
            <div className="space-y-4 pt-1">
              {/* 水平方位角滑块 (-180° ~ 180°) */}
              <div>
                <div className="flex items-center justify-between text-[12px] text-slate-700 dark:text-slate-300 mb-1.5">
                  <span className="font-medium text-slate-800 dark:text-white">{t('resultTools.angle.horizontal')}</span>
                  <span className="font-mono text-slate-500 dark:text-slate-400 text-[11px]">{azimuth}°</span>
                </div>
                <input
                  type="range"
                  aria-label={t('resultTools.angle.horizontal')}
                  min="-180"
                  max="180"
                  step="1"
                  value={azimuth}
                  onChange={(e) => setAzimuth(Number(e.target.value))}
                  className="w-full h-1.5 bg-[#E2E8F0] dark:bg-white/10 rounded-lg appearance-none cursor-pointer [&::-webkit-slider-thumb]:appearance-none [&::-webkit-slider-thumb]:w-4 [&::-webkit-slider-thumb]:h-4 [&::-webkit-slider-thumb]:rounded-full [&::-webkit-slider-thumb]:bg-white dark:[&::-webkit-slider-thumb]:bg-[#2C2C32] [&::-webkit-slider-thumb]:shadow-[0_2px_6px_rgba(0,0,0,0.2)] [&::-webkit-slider-thumb]:border [&::-webkit-slider-thumb]:border-slate-200/80 dark:[&::-webkit-slider-thumb]:border-white/30 transition-all"
                />
              </div>

              {/* 垂直俯仰角滑块 (-60° ~ 80°) */}
              <div>
                <div className="flex items-center justify-between text-[12px] text-slate-700 dark:text-slate-300 mb-1.5">
                  <span className="font-medium text-slate-800 dark:text-white">{t('resultTools.angle.vertical')}</span>
                  <span className="font-mono text-slate-500 dark:text-slate-400 text-[11px]">{elevation}°</span>
                </div>
                <input
                  type="range"
                  aria-label={t('resultTools.angle.vertical')}
                  min="-60"
                  max="80"
                  step="1"
                  value={elevation}
                  onChange={(e) => setElevation(Number(e.target.value))}
                  className="w-full h-1.5 bg-[#E2E8F0] dark:bg-white/10 rounded-lg appearance-none cursor-pointer [&::-webkit-slider-thumb]:appearance-none [&::-webkit-slider-thumb]:w-4 [&::-webkit-slider-thumb]:h-4 [&::-webkit-slider-thumb]:rounded-full [&::-webkit-slider-thumb]:bg-white dark:[&::-webkit-slider-thumb]:bg-[#2C2C32] [&::-webkit-slider-thumb]:shadow-[0_2px_6px_rgba(0,0,0,0.2)] [&::-webkit-slider-thumb]:border [&::-webkit-slider-thumb]:border-slate-200/80 dark:[&::-webkit-slider-thumb]:border-white/30 transition-all"
                />
              </div>
            </div>

            {/* 右下角参数配置工具条与生成按钮 */}
            <div className="pt-2 flex flex-wrap items-center justify-between gap-2">
              <LightboxGenConfigToolbar
                availableImageModels={availableImageModels}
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
                disabled={!canSubmit}
                className="px-5 py-2 rounded-xl bg-black dark:bg-white hover:bg-slate-800 dark:hover:bg-slate-200 text-white dark:text-slate-900 text-[13px] font-medium transition-all active:scale-95 cursor-pointer shadow-sm flex items-center justify-center shrink-0 min-w-[76px] disabled:cursor-not-allowed disabled:opacity-50"
              >
                {t('resultTools.generate')}
              </button>
            </div>
          </div>
        </div>
      </div>
    </div>
  );
};

export default MultiAngleModal;
