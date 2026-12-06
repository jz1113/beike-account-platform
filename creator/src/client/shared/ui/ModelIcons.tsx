import {
  getModelLogoDataUri,
  getModelLogoPath,
  hasKnownModelLogo,
  isAdaptiveDarkModelLogo,
} from './modelLogoRegistry';

export { getModelLogoDataUri, getModelLogoPath, hasKnownModelLogo };

/**
 * 官方 AI 模型矢量图标组件（内联 SVG，内置深浅色自适应反白；在强制浅色卡片可传入 forceLight）
 */
export function ModelIcon({
  modelId,
  className = 'w-6 h-6',
  forceLight = false,
  forceDark = false,
  monochrome = false,
}: {
  modelId: string;
  className?: string;
  forceLight?: boolean;
  forceDark?: boolean;
  monochrome?: boolean;
}) {
  const isAdaptive = !forceLight && !forceDark && (monochrome || isAdaptiveDarkModelLogo(modelId));
  const dataUri = getModelLogoDataUri(modelId, forceDark && !forceLight, monochrome);

  if (!dataUri) {
    return <LetterBadgeIcon name={modelId || 'A'} className={className} />;
  }

  if (isAdaptive) {
    const darkDataUri = getModelLogoDataUri(modelId, true, monochrome) || dataUri;
    return (
      <>
        <img
          src={dataUri}
          alt={modelId || 'AI Model'}
          role="img"
          draggable={false}
          className={`${className} dark:hidden inline-flex items-center justify-center flex-shrink-0 select-none pointer-events-none object-contain`}
        />
        <img
          src={darkDataUri}
          alt={modelId || 'AI Model'}
          role="img"
          draggable={false}
          className={`${className} hidden dark:inline-flex items-center justify-center flex-shrink-0 select-none pointer-events-none object-contain`}
        />
      </>
    );
  }

  return (
    <img
      src={dataUri}
      alt={modelId || 'AI Model'}
      role="img"
      draggable={false}
      className={`${className} inline-flex items-center justify-center flex-shrink-0 select-none pointer-events-none object-contain`}
    />
  );
}

/**
 * 官方 AI 模型矢量图标（兼容既有调用方）
 */
export function getModelIcon(
  modelId: string,
  className = 'w-6 h-6',
  monochrome = false,
  forceDark = false,
) {
  return <ModelIcon modelId={modelId} className={className} monochrome={monochrome} forceDark={forceDark} />;
}

/** 动态字母徽标兜底 */
function LetterBadgeIcon({
  name,
  className = 'w-6 h-6',
}: {
  name: string;
  className?: string;
}) {
  const firstLetter = (name.replace(/[^a-zA-Z0-9]/g, '')[0] || 'A').toUpperCase();
  return (
    <div className={`${className} rounded-full bg-slate-100 dark:bg-white/10 border border-slate-200 dark:border-white/10 flex items-center justify-center text-slate-700 dark:text-slate-200 font-mono font-bold text-xs shadow-2xs flex-shrink-0 select-none`}>
      {firstLetter}
    </div>
  );
}
