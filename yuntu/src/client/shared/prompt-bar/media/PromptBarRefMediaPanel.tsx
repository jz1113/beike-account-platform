import { useState, useMemo } from 'react';
import { Plus, X, Minimize2, AlertCircle } from 'lucide-react';
import { useI18n, type TranslationKey } from '@client/shared/i18n';
import { PromptBarRefImageStack } from './PromptBarRefImageStack';
import { RefMediaThumb } from './PromptBarRefMediaThumb';
import { PromptBarRefMediaLightbox } from './PromptBarRefMediaLightbox';
import type { QuickGenMode } from '@shared/domain/media/depthVideo';
import {
  PromptBarVideoFramesPanel,
  type PromptBarRefMediaPanelProps,
  type RefMediaLightboxState,
} from './PromptBarVideoFramesPanel';

export type { PromptBarRefMediaPanelProps, RefMediaLightboxState };

const uploadLabels: Partial<Record<QuickGenMode, TranslationKey>> = {
  'depth-image': 'promptBar.referenceMedia.uploadDepthImage',
  'depth-video': 'promptBar.referenceMedia.uploadDepthVideo',
  video: 'promptBar.uploadReference',
};


function StripEmptyUpload({
  onClick,
  label,
  title,
}: {
  onClick: () => void;
  label: string;
  title: string;
}) {
  return (
    <button
      type="button"
      onClick={onClick}
      className="w-full min-h-[72px] rounded-2xl bg-[#F2F4F7] hover:bg-[#EAECEF] border border-slate-200/60 hover:border-slate-300/80 text-slate-400 hover:text-slate-600 flex items-center justify-center gap-2.5 transition-all duration-200 cursor-pointer group/upload shadow-[0_2px_8px_rgba(0,0,0,0.02)] hover:shadow-xs dark:border-white/10 dark:bg-white/5 dark:text-slate-400 dark:hover:bg-white/10 dark:hover:text-slate-200"
      title={title}
    >
      <div className="w-8 h-8 rounded-xl bg-white/90 border border-slate-200/80 flex items-center justify-center shadow-2xs group-hover/upload:scale-105 transition-transform dark:border-white/15 dark:bg-white/10">
        <Plus className="w-4.5 h-4.5 text-[#98A2B3] group-hover/upload:text-slate-700 stroke-[1.6] dark:text-slate-300 dark:group-hover/upload:text-slate-100" />
      </div>
      <span className="text-xs font-semibold text-slate-500 group-hover/upload:text-slate-700 dark:text-slate-400">{label}</span>
    </button>
  );
}

export default function PromptBarRefMediaPanel({
  layout = 'sidebar',
  quickGenMode,
  quickVideoRefMode,
  quickVideoFirstFrame,
  quickVideoLastFrame,
  quickVideoMultiFrames,
  quickRefImages,
  isExpandedRefImages,
  setIsExpandedRefImages,
  setQuickVideoFirstFrame,
  setQuickVideoLastFrame,
  swapVideoFirstLastFrames,
  removeQuickVideoMultiFrame,
  removeQuickRefImage,
  onUploadClick,
  onFirstFrameClick,
  onLastFrameClick,
  onMultiFrameClick,
  refImagesContainerRef,
  onMouseEnterRefImages,
  onMouseLeaveRefImages,
  resolveMediaFile,
  resolveMediaKind,
  animateVideo,
  onClearAll,
}: PromptBarRefMediaPanelProps) {
  const { t } = useI18n();
  const isStrip = layout === 'strip';

  const [activeMediaTab, setActiveMediaTab] = useState<'all' | 'image' | 'video' | 'audio'>('all');
  const [lightboxState, setLightboxState] = useState<RefMediaLightboxState | null>(null);

  // 分类统计
  const mediaStats = useMemo(() => {
    let imagesCount = 0;
    let videosCount = 0;
    quickRefImages.forEach((url) => {
      if (url.startsWith('agent-file:')) return;
      const kind = resolveMediaKind?.(url);
      if (kind === 'video') videosCount++;
      else imagesCount++;
    });
    return {
      all: imagesCount + videosCount,
      image: imagesCount,
      video: videosCount,
      audio: 0,
    };
  }, [quickRefImages, resolveMediaKind]);

  // 根据当前选中的 Tab 过滤展示的素材
  const displayedImages = useMemo(() => {
    const visual = quickRefImages.filter((url) => !url.startsWith('agent-file:'));
    if (activeMediaTab === 'all') return visual;
    if (activeMediaTab === 'image') {
      return visual.filter((url) => resolveMediaKind?.(url) !== 'video');
    }
    if (activeMediaTab === 'video') {
      return visual.filter((url) => resolveMediaKind?.(url) === 'video');
    }
    return [];
  }, [activeMediaTab, quickRefImages, resolveMediaKind]);
  const visualRefImages = quickRefImages.filter((url) => !url.startsWith('agent-file:'));
  const removeVisualRef = (index: number) => {
    const url = visualRefImages[index];
    const realIdx = url ? quickRefImages.indexOf(url) : -1;
    if (realIdx >= 0) removeQuickRefImage(realIdx);
  };

  const renderPanelBody = () => {
    if (quickGenMode === 'video' && (quickVideoRefMode === 'first_last_frame' || quickVideoRefMode === 'multi_frame')) {
      return (
        <PromptBarVideoFramesPanel
          setLightboxState={setLightboxState}
          quickGenMode={quickGenMode}
          quickVideoRefMode={quickVideoRefMode}
          quickVideoFirstFrame={quickVideoFirstFrame}
          quickVideoLastFrame={quickVideoLastFrame}
          quickVideoMultiFrames={quickVideoMultiFrames}
          setQuickVideoFirstFrame={setQuickVideoFirstFrame}
          setQuickVideoLastFrame={setQuickVideoLastFrame}
          swapVideoFirstLastFrames={swapVideoFirstLastFrames}
          removeQuickVideoMultiFrame={removeQuickVideoMultiFrame}
          onFirstFrameClick={onFirstFrameClick}
          onLastFrameClick={onLastFrameClick}
          onMultiFrameClick={onMultiFrameClick}
        />
      );
    }

    if (isExpandedRefImages && visualRefImages.length > 0) {
      return (
        <div
          ref={refImagesContainerRef}
          onMouseEnter={onMouseEnterRefImages}
          onMouseLeave={onMouseLeaveRefImages}
          className="w-full select-none pt-2 pb-3 px-1 space-y-2.5 animate-fade-in"
        >
          {/* 顶部栏：分类 Tab + 清空全部素材 + 收起图标按钮 */}
          <div className="flex flex-wrap items-center justify-between gap-2 border-b border-slate-100/80 pb-2 dark:border-white/10">
            {/* 左侧 Tab 列表 */}
            <div className="flex flex-wrap items-center gap-1 sm:gap-1.5">
              <button
                type="button"
                onClick={() => setActiveMediaTab('all')}
                className={`px-3 py-1 rounded-lg text-xs font-bold transition-all cursor-pointer ${
                  activeMediaTab === 'all'
                    ? 'bg-slate-100 text-slate-900 shadow-2xs dark:text-slate-100 dark:bg-white/10'
                    : 'text-slate-500 hover:text-slate-800 dark:hover:text-slate-100 dark:text-slate-400'
                }`}
              >
                {t('assets.all')} ({mediaStats.all})
              </button>
              <button
                type="button"
                onClick={() => setActiveMediaTab('image')}
                className={`px-3 py-1 rounded-lg text-xs font-bold transition-all cursor-pointer ${
                  activeMediaTab === 'image'
                    ? 'bg-slate-100 text-slate-900 shadow-2xs dark:text-slate-100 dark:bg-white/10'
                    : 'text-slate-500 hover:text-slate-800 dark:hover:text-slate-100 dark:text-slate-400'
                }`}
              >
                {t('assets.image')} ({mediaStats.image})
              </button>
              <button
                type="button"
                onClick={() => setActiveMediaTab('video')}
                className={`px-3 py-1 rounded-lg text-xs font-bold transition-all cursor-pointer ${
                  activeMediaTab === 'video'
                    ? 'bg-slate-100 text-slate-900 shadow-2xs dark:text-slate-100 dark:bg-white/10'
                    : 'text-slate-500 hover:text-slate-800 dark:hover:text-slate-100 dark:text-slate-400'
                }`}
              >
                {t('assets.video')}{mediaStats.video > 0 ? ` (${mediaStats.video})` : ''}
              </button>
              <button
                type="button"
                onClick={() => setActiveMediaTab('audio')}
                className={`px-3 py-1 rounded-lg text-xs font-bold transition-all cursor-pointer ${
                  activeMediaTab === 'audio'
                    ? 'bg-slate-100 text-slate-900 shadow-2xs dark:text-slate-100 dark:bg-white/10'
                    : 'text-slate-500 hover:text-slate-800 dark:hover:text-slate-100 dark:text-slate-400'
                }`}
              >
                {t('assets.audio')}
              </button>
            </div>

            {/* 右侧：清空全部素材 + 折叠收起按钮 */}
            <div className="flex items-center gap-3">
              <button
                type="button"
                onClick={onClearAll}
                className="text-xs text-slate-400 hover:text-rose-600 transition-colors cursor-pointer font-medium"
                title={t('promptBar.referenceMedia.clearCurrent')}
              >
                {t('promptBar.referenceMedia.clearAll')}
              </button>
              <button
                type="button"
                onClick={() => setIsExpandedRefImages(false)}
                className="p-1 rounded-lg text-slate-400 hover:text-slate-800 hover:bg-slate-100 transition-all cursor-pointer dark:hover:text-slate-100 dark:hover:bg-white/10"
                title={t('promptBar.referenceMedia.collapse')}
              >
                <Minimize2 className="w-4 h-4 stroke-[2.2]" />
              </button>
            </div>
          </div>

          {/* 中间素材卡片平铺行 (含未通过遮罩支持和末尾灰底加号) */}
          <div className="flex items-center gap-2.5 sm:gap-3 overflow-x-auto py-1 scrollbar-none">
            {displayedImages.map((img, idx) => {
              const mediaStatus = img as string & { rejected?: boolean; status?: string };
              const isRejected = mediaStatus.rejected || mediaStatus.status === 'rejected';

              return (
                <div
                  key={`${img}-${idx}`}
                  onClick={() => {
                    setLightboxState({
                      items: displayedImages,
                      currentIndex: idx,
                    });
                  }}
                  className="relative group/card flex-shrink-0 w-16 h-20 sm:w-18 sm:h-22 rounded-xl bg-white border border-slate-200/90 shadow-2xs overflow-hidden transition-all duration-200 hover:scale-105 hover:shadow-md cursor-zoom-in active:scale-98 dark:border-white/15 dark:bg-[#222328]"
                  title={t('promptBar.openReference')}
                >
                  <RefMediaThumb
                    url={img}
                    file={resolveMediaFile?.(img)}
                    mediaKind={resolveMediaKind?.(img)}
                    animateVideo={animateVideo}
                    alt={t('promptBar.numberedReference', { index: idx + 1 })}
                    className="w-full h-full object-cover pointer-events-none"
                  />

                  {isRejected && (
                    <div className="absolute inset-0 bg-black/60 backdrop-blur-[0.5px] flex flex-col items-center justify-center gap-0.5 text-white pointer-events-none">
                      <AlertCircle className="w-4 h-4 text-white/90 stroke-[2.2]" />
                      <span className="text-[10px] font-bold text-white/95">{t('promptBar.referenceMedia.rejected')}</span>
                    </div>
                  )}

                  {/* 单张删除按钮 (hover 出现) */}
                  <button
                    type="button"
                    onClick={(e) => {
                      e.stopPropagation();
                      const realIdx = quickRefImages.indexOf(img);
                      if (realIdx >= 0) removeQuickRefImage(realIdx);
                    }}
                    className="absolute top-1 right-1 w-5 h-5 rounded-full bg-[#18191C] hover:bg-black text-white shadow-md border border-white/20 flex items-center justify-center transition-all cursor-pointer z-30 hover:scale-110 active:scale-95 opacity-0 group-hover/card:opacity-100"
                    title={t('promptBar.removeReferenceAt', { index: idx + 1 })}
                  >
                    <X className="w-3 h-3 stroke-[2.2]" />
                  </button>
                </div>
              );
            })}

            {/* 列表末尾浅色精致槽位 + 按钮 */}
            <button
              type="button"
              onClick={onUploadClick}
              className="w-16 h-20 sm:w-18 sm:h-22 rounded-xl bg-white hover:bg-slate-50 border-2 border-white shadow-[0_2px_8px_rgba(0,0,0,0.06)] hover:shadow-[0_4px_12px_rgba(0,0,0,0.08)] p-1 flex items-center justify-center transition-all cursor-pointer flex-shrink-0 group/add dark:border-white/15 dark:bg-[#222328] dark:hover:bg-[#2a2b30]"
              title={t('promptBar.addReference')}
            >
              <div className="w-full h-full rounded-lg border border-dashed border-slate-200/90 group-hover/add:border-slate-300 bg-slate-50/50 group-hover/add:bg-slate-100/70 flex flex-col items-center justify-center gap-1 transition-colors dark:border-white/15 dark:bg-white/[0.04] dark:group-hover/add:border-white/30 dark:group-hover/add:bg-white/[0.08]">
                <div className="w-6 h-6 rounded-full bg-white shadow-xs border border-slate-200/60 flex items-center justify-center text-slate-500 group-hover/add:text-slate-800 group-hover/add:border-slate-300 transition-all dark:border-white/15 dark:bg-white/10 dark:text-slate-100 dark:group-hover/add:border-white/30 dark:group-hover/add:text-white">
                  <Plus className="w-3.5 h-3.5 stroke-[2.2] group-hover/add:rotate-90 transition-transform duration-300" />
                </div>
                <span className="text-[10px] font-medium text-slate-400 group-hover/add:text-slate-600 transition-colors dark:text-slate-400 dark:group-hover/add:text-slate-200">
                  {t('common.add')}
                </span>
              </div>
            </button>
          </div>
        </div>
      );
    }

    if (isStrip) {
      const uploadLabel = t(uploadLabels[quickGenMode] ?? 'promptBar.uploadReferenceImage');
      return (
        <div
          ref={refImagesContainerRef}
          onMouseEnter={onMouseEnterRefImages}
          onMouseLeave={onMouseLeaveRefImages}
          className="w-full select-none"
        >
          {visualRefImages.length === 0 ? (
            <StripEmptyUpload
              onClick={onUploadClick}
              label={uploadLabel}
              title={t('promptBar.dropOrPaste', { label: uploadLabel })}
            />
          ) : (
            <PromptBarRefImageStack
              images={visualRefImages}
              setIsExpanded={setIsExpandedRefImages}
              onUploadClick={onUploadClick}
              onRemove={removeVisualRef}
              resolveMediaFile={resolveMediaFile}
              resolveMediaKind={resolveMediaKind}
              animateVideo={animateVideo}
              onPreviewImage={(idx) => {
                setLightboxState({
                  items: visualRefImages,
                  currentIndex: idx,
                });
              }}
            />
          )}
        </div>
      );
    }

    if (visualRefImages.length === 0) {
      return null;
    }

    return (
      <div
        ref={refImagesContainerRef}
        onMouseEnter={onMouseEnterRefImages}
        onMouseLeave={onMouseLeaveRefImages}
        className="flex-shrink-0 relative select-none flex items-start"
      >
        <PromptBarRefImageStack
          images={visualRefImages}
          setIsExpanded={setIsExpandedRefImages}
          onUploadClick={onUploadClick}
          onRemove={removeVisualRef}
          resolveMediaFile={resolveMediaFile}
          resolveMediaKind={resolveMediaKind}
          animateVideo={animateVideo}
          onPreviewImage={(idx) => {
            setLightboxState({
              items: visualRefImages,
              currentIndex: idx,
            });
          }}
        />
      </div>
    );
  };

  return (
    <>
      {renderPanelBody()}
      {lightboxState && (
        <PromptBarRefMediaLightbox
          items={lightboxState.items}
          currentIndex={lightboxState.currentIndex}
          onClose={() => setLightboxState(null)}
          onIndexChange={(next) =>
            setLightboxState((prev) => (prev ? { ...prev, currentIndex: next } : null))
          }
          resolveMediaFile={resolveMediaFile}
          resolveMediaKind={resolveMediaKind}
        />
      )}
    </>
  );
}
