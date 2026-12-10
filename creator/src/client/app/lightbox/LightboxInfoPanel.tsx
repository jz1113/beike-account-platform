import { extractTaskReferenceImages } from './smartEditTypes';
import React, { useMemo, useState } from 'react';
import {
  Download,
  Film,
  ChevronDown,
  ChevronUp,
  RotateCcw,
  Image as ImageIcon,
  Check,
} from 'lucide-react';
import {
  formatPromptParagraphs,
  formatDisplayModel,
  formatDepthQualityLabel,
  formatImageQualityLabel,
  getAspectRatioFromSize,
  isDepthMediaType,
} from '@shared/domain/media/drawing';
import { isTaskVideoReference } from '@client/shared/media/mediaHelper';
import { openExternalUrl } from '@client/shared/media/downloadMedia';
import { proxyMediaUrl } from '@client/shared/api/apiClient';
import { useI18n } from '@client/shared/i18n';
import { formatAssetVideoDuration } from '@client/shared/utils/assetTaskData';
import type { GenerationTask } from '@client/store';

function ReferenceThumbnail({ url, video }: { url: string; video: boolean }) {
  const { t } = useI18n();
  const [useOriginal, setUseOriginal] = useState(false);
  const [failed, setFailed] = useState(false);
  const [ready, setReady] = useState(false);
  const source = useOriginal ? url : proxyMediaUrl(url, video ? { asVideo: true } : { thumb: true, width: 64 });
  const onError = () => {
    setReady(false);
    if (!useOriginal && source !== url) setUseOriginal(true);
    else setFailed(true);
  };
  return (
    <span className="relative w-5 h-5 shrink-0 rounded-xs overflow-hidden inline-flex items-center justify-center bg-slate-100 dark:bg-white/10 text-slate-400">
      {(!ready || failed) && (video ? <Film className="w-3.5 h-3.5" /> : <ImageIcon className="w-3.5 h-3.5" />)}
      {!failed && (video ? (
        <video key={source} src={source} muted playsInline preload="auto" aria-label={t('mediaPreview.referenceVideoThumbnail')}
          className={`absolute inset-0 w-full h-full object-cover ${ready ? '' : 'opacity-0'}`}
          onLoadedMetadata={(event) => {
            const element = event.currentTarget;
            if (Number.isFinite(element.duration) && element.duration > 0.1) element.currentTime = Math.min(0.1, element.duration / 2);
          }}
          onLoadedData={() => setReady(true)} onSeeked={() => setReady(true)} onError={onError} />
      ) : (
        <img key={source} src={source} alt="" loading="lazy"
          className={`absolute inset-0 w-full h-full object-cover ${ready ? '' : 'opacity-0'}`}
          onLoad={() => setReady(true)} onError={onError} />
      ))}
    </span>
  );
}

export interface LightboxInfoPanelProps {
  previewTask: GenerationTask;
  isVideo: boolean;
  actualVideoDuration?: number;
  dateStr?: string;
  isDownloading?: boolean;
  downloadSuccess?: boolean;
  handleDownload?: () => void;
  isPromptExpanded?: boolean;
  setIsPromptExpanded?: (exp: boolean) => void;
  onUsePromptOnly?: () => void;
  onUseAsReference?: () => void;
  authorName?: string;
  fallbackReferenceImages?: string[];
}

export const LightboxInfoPanel = React.memo(function LightboxInfoPanel({
  previewTask,
  isVideo,
  actualVideoDuration,
  dateStr,
  isDownloading = false,
  downloadSuccess = false,
  handleDownload = () => {},
  isPromptExpanded = false,
  setIsPromptExpanded = () => {},
  onUsePromptOnly,
  onUseAsReference,
  authorName: customAuthorName,
  fallbackReferenceImages,
}: LightboxInfoPanelProps) {
  const { t } = useI18n();
  const authorName = customAuthorName || t('app.brand');
  const promptText = previewTask.prompt || '';
  const promptParagraphs = useMemo(() => formatPromptParagraphs(promptText), [promptText]);
  const isLongPrompt = promptText.length > 120 || promptParagraphs.length > 2;

  const modelLabel = previewTask?.model
    ? formatDisplayModel(previewTask.model, isVideo)
    : isVideo
      ? '即梦视频 2.0'
      : 'GPT Image 2';

  const aspectRatio =
    previewTask?.aspectRatio ||
    getAspectRatioFromSize(previewTask?.size) ||
    '3:4';

  const rawQuality =
    previewTask?.quality ||
    previewTask?.params?.quality ||
    previewTask?.options?.quality;

  const qualityLabel = useMemo(() => {
    if (isVideo) {
      return previewTask?.videoResolution || rawQuality || '720P';
    }
    if (isDepthMediaType(previewTask?.mediaType)) {
      return formatDepthQualityLabel(rawQuality);
    }

    if (rawQuality) {
      const q = String(rawQuality).toLowerCase();
      if (q === 'low' || q === '1k') return '1K';
      if (q === 'high' || q === '4k') return '4K';
      if (q === 'medium' || q === '2k') return '2K';
    }

    const model = String(previewTask?.model || '').toLowerCase();
    if (model.includes('4k')) return '4K';
    if (model.includes('2k')) return '2K';
    if (model.includes('1k')) return '1K';

    const sizeStr = String(previewTask?.size || '');
    if (/^\d+\s*x\s*\d+$/i.test(sizeStr.trim())) {
      const parts = sizeStr.split(/x/i).map((v) => parseInt(v.trim(), 10));
      const maxEdge = Math.max(parts[0] || 0, parts[1] || 0);
      if (maxEdge >= 3000) return '4K';
      if (maxEdge >= 1500) return '2K';
      if (maxEdge > 0) return '1K';
    }

    return formatImageQualityLabel(rawQuality) || '2K';
  }, [
    isVideo,
    previewTask?.mediaType,
    previewTask?.videoResolution,
    previewTask?.model,
    previewTask?.size,
    rawQuality,
  ]);

  const displayDateStr = dateStr || '2026-08-19';

  const referenceImagesList = useMemo(() => {
    if (!previewTask) return [];
    const list: string[] = [];
    const pushIfValid = (val: unknown) => {
      if (typeof val === 'string' && val.trim().length > 0) {
        list.push(val.trim());
      } else if (Array.isArray(val)) {
        val.forEach(pushIfValid);
      }
    };

    const extractFromTask = (task: unknown) => {
      extractTaskReferenceImages(task).forEach(pushIfValid);
    };

    extractFromTask(previewTask);

    // 子任务可能只保存部分引用，从共享素材池补齐。
    if (fallbackReferenceImages && fallbackReferenceImages.length > 0) {
      fallbackReferenceImages.forEach(pushIfValid);
    }

    return Array.from(new Set(list)).filter((url) => Boolean(url) && url !== previewTask.resultUrl);
  }, [previewTask, fallbackReferenceImages]);

  const durationLabel = isVideo ? formatAssetVideoDuration(previewTask, actualVideoDuration) : null;

  return (
    <div className="w-full bg-white dark:bg-[#1B1B1E] rounded-3xl p-6 shadow-2xl dark:shadow-[0_20px_50px_rgba(0,0,0,0.6)] border border-slate-100 dark:border-white/10 flex flex-col justify-between flex-shrink-0 select-none relative animate-fade-in text-slate-900 dark:text-[#EDEDED]">
      <div className="space-y-4">
        <div className="flex items-center justify-between gap-2 pb-3.5 border-b border-slate-100 dark:border-white/10">
          <div className="flex items-center gap-2.5 min-w-0">
            <div className="w-8 h-8 rounded-full overflow-hidden bg-transparent flex items-center justify-center shrink-0 select-none p-0.5">
              <img
                src="/app_logo.png"
                alt={authorName}
                draggable={false}
                data-no-context-menu="true"
                className="w-full h-full object-contain"
              />
            </div>
            <span className="text-[14px] font-semibold text-slate-900 dark:text-white truncate max-w-[150px] sm:max-w-[180px]">
              {authorName}
            </span>
          </div>

          <div className="flex items-center gap-1.5 shrink-0">
            <button
              type="button"
              onClick={handleDownload}
              disabled={isDownloading}
              className="w-9 h-9 rounded-xl bg-transparent hover:bg-transparent hover:opacity-70 text-slate-700 dark:text-slate-300 flex items-center justify-center transition-all cursor-pointer active:scale-95 disabled:opacity-50"
              title={t(isVideo ? 'mediaPreview.downloadVideo' : 'mediaPreview.downloadImage')}
            >
              {downloadSuccess ? (
                <Check className="w-4.5 h-4.5 text-emerald-600 stroke-[2.2]" />
              ) : (
                <Download className="w-4.5 h-4.5 stroke-[1.8]" />
              )}
            </button>
          </div>
        </div>

        <div className="text-xs text-slate-400 dark:text-slate-500 font-sans">
          <span>{`${displayDateStr} | ${t('mediaPreview.aiGenerated')}`}</span>
        </div>

        <div className="space-y-2 pt-1">
          <div className="flex items-center justify-between">
            <div className="flex items-center gap-1.5 min-w-0">
              <span className="text-xs font-normal text-slate-400 dark:text-slate-500 shrink-0">
                {t(isVideo ? 'mediaPreview.videoPrompt' : 'mediaPreview.imagePrompt')}
              </span>
            </div>
            {isLongPrompt && (
              <button
                type="button"
                onClick={() => setIsPromptExpanded(!isPromptExpanded)}
                className="inline-flex items-center gap-0.5 text-xs text-indigo-600 dark:text-indigo-400 hover:text-indigo-700 dark:hover:text-indigo-300 font-medium transition-colors cursor-pointer py-0.5 px-2 rounded-lg hover:bg-indigo-50 dark:hover:bg-indigo-950/40"
                title={t(isPromptExpanded ? 'mediaPreview.collapsePromptHint' : 'mediaPreview.expandPromptHint')}
              >
                <span>{t(isPromptExpanded ? 'mediaPreview.collapsePrompt' : 'mediaPreview.expandPrompt')}</span>
                {isPromptExpanded ? (
                  <ChevronUp className="w-3.5 h-3.5 stroke-[2.5]" />
                ) : (
                  <ChevronDown className="w-3.5 h-3.5 stroke-[2.5]" />
                )}
              </button>
            )}
          </div>

          <div className="relative">
            <div
              className={`text-[13px] sm:text-[13.5px] text-slate-800 dark:text-slate-200 leading-relaxed font-normal select-text transition-all duration-300 overflow-y-auto scrollbar-thin scrollbar-thumb-slate-300 hover:scrollbar-thumb-slate-400 pr-1 space-y-2.5 ${
                isPromptExpanded ? 'max-h-[36vh] pb-2' : 'max-h-36'
              }`}
            >
              {promptParagraphs.map((para, pIdx) => (
                <p key={pIdx} className="break-words leading-relaxed">
                  {para}
                </p>
              ))}
            </div>

            {/* 收起状态且为长文本时，底部半透明渐变平滑遮罩（点击亦可展开全文） */}
            {!isPromptExpanded && isLongPrompt && (
              <div
                onClick={() => setIsPromptExpanded(true)}
                className="absolute bottom-0 inset-x-0 h-12 bg-gradient-to-t from-white via-white/70 to-transparent dark:from-[#1B1B1E] dark:via-[#1B1B1E]/70 pointer-events-auto cursor-pointer"
                title={t('mediaPreview.expandPromptOverlay')}
              />
            )}
          </div>
        </div>

        <div className="pt-3 border-t border-slate-100 dark:border-white/10 flex items-center flex-wrap gap-x-2.5 gap-y-1.5 text-[12px] sm:text-[12.5px] text-slate-500 dark:text-slate-400 select-none">
          {/* 素材统一在参数行展示，保留所有参考图的查看入口。 */}
          {referenceImagesList.map((refUrl, index) => {
            const referenceIsVideo = isTaskVideoReference(previewTask, refUrl);
            const label = referenceIsVideo ? t('mediaPreview.referenceVideo') : isVideo && previewTask?.videoRefMode === 'first_last_frame' && index < 2
              ? t(index === 0 ? 'mediaPreview.firstFrame' : 'mediaPreview.lastFrame')
              : referenceImagesList.length === 1 ? t('mediaPreview.referenceImage') : `@${t('mediaPreview.numberedImage', { index: index + 1 }).replace(' ', '')}`;
            return (
              <React.Fragment key={refUrl}>
                <button
                  type="button"
                  onClick={() => void openExternalUrl(refUrl)}
                  className="inline-flex items-center gap-1.5 cursor-pointer hover:opacity-80 transition-opacity"
                  title={t(referenceIsVideo ? 'mediaPreview.openReferenceVideo' : 'mediaPreview.openReferenceImage')}
                >
                  <ReferenceThumbnail key={refUrl} url={refUrl} video={referenceIsVideo} />
                  <span className="text-slate-600 dark:text-slate-300 font-normal">{label}</span>
                </button>
                <span className="text-slate-300 dark:text-slate-600 font-light select-none">|</span>
              </React.Fragment>
            );
          })}

          <span className="text-slate-600 dark:text-slate-300 font-normal truncate max-w-[160px]">{modelLabel}</span>

          {isVideo ? (
            durationLabel && (
              <>
                <span className="text-slate-300 dark:text-slate-600 font-light select-none">|</span>
                <span className="text-slate-500 dark:text-slate-400 font-normal">{durationLabel}</span>
              </>
            )
          ) : (
            qualityLabel && (
              <>
                <span className="text-slate-300 dark:text-slate-600 font-light select-none">|</span>
                <span className="text-slate-500 dark:text-slate-400 font-normal">{qualityLabel}</span>
              </>
            )
          )}

          {aspectRatio && (
            <>
              <span className="text-slate-300 dark:text-slate-600 font-light select-none">|</span>
              <span className="text-slate-500 dark:text-slate-400 font-normal">{aspectRatio}</span>
            </>
          )}
        </div>
      </div>

      <div className="pt-5 mt-4 border-t border-slate-100 dark:border-white/10 flex items-center gap-3">
        <button
          type="button"
          onClick={onUsePromptOnly}
          className="flex-1 h-11 sm:h-12 rounded-xl sm:rounded-2xl bg-transparent hover:bg-transparent hover:opacity-70 text-slate-800 dark:text-slate-200 font-medium text-[13.5px] sm:text-[14px] flex items-center justify-center gap-2 transition-all active:scale-98 cursor-pointer"
          title={t('mediaPreview.recreateHint')}
        >
          <RotateCcw className="w-4 h-4 text-slate-700 dark:text-slate-300 stroke-[2.2]" />
          <span>{t('mediaPreview.recreate')}</span>
        </button>

        <button
          type="button"
          onClick={onUseAsReference}
          className="flex-1 h-11 sm:h-12 rounded-xl sm:rounded-2xl bg-transparent hover:bg-transparent hover:opacity-70 text-slate-800 dark:text-slate-200 font-medium text-[13.5px] sm:text-[14px] flex items-center justify-center gap-2 transition-all active:scale-98 cursor-pointer"
          title={t('mediaPreview.imageReferenceHint')}
        >
          <ImageIcon className="w-4 h-4 text-slate-700 dark:text-slate-300 stroke-[2.2]" />
          <span>{t(isVideo ? 'mediaPreview.useMedia' : 'mediaPreview.useImage')}</span>
        </button>
      </div>
    </div>
  );
});

export default LightboxInfoPanel;
