import { proxyMediaUrl } from '@client/shared/api/apiClient';
import { useI18n } from '@client/shared/i18n';
import { downloadMediaOrOpen } from '@client/shared/media/downloadMedia';
import { Download, Eye, Loader2, Maximize2, Pause, Play, Scan } from 'lucide-react';
import React, { useRef, useState } from 'react';
import type { CanvasNode } from '../../model/types';
import { useCanvasStore } from '../../store/useCanvasStore';
import type { SimpleNodeProps } from "./CanvasCompareNode";

export const CanvasMonitorNode: React.FC<SimpleNodeProps> = ({ node, nodes, projectId, selected, onPreview }) => {
  const { t } = useI18n();
  const updateNode = useCanvasStore((s) => s.updateNode);
  const videoRef = useRef<HTMLVideoElement>(null);
  const [isPlaying, setIsPlaying] = useState(false);

  const linkedNodes = (node.referenceNodeIds || [])
    .map((id) => nodes.find((n) => n.id === id))
    .filter((source): source is CanvasNode => Boolean(source));
  const linkedNode = linkedNodes.find(source => !source.missingMedia && Boolean(source.videoUrl || source.imageUrl));
  const isUpstreamGenerating = linkedNodes.some(source => source.status === 'generating');
  const isUpstreamError = linkedNodes.some(source => source.status === 'error' || source.missingMedia);
  const emptyMessage = !linkedNodes.length
    ? '连接任一生成或视频节点以接入画面'
    : isUpstreamGenerating
      ? '上游正在生成，完成后会自动显示'
      : isUpstreamError
        ? '上游素材不可用，请检查上游节点'
        : '已连接上游，等待生成结果或素材';

  const mediaUrl = linkedNode?.videoUrl || linkedNode?.imageUrl || node.videoUrl || node.imageUrl;
  const videoSource = linkedNode?.videoUrl || (!linkedNode ? node.videoUrl : undefined);
  const isVideo = Boolean(videoSource && mediaUrl === videoSource);
  const fitMode = node.previewFit || 'contain';

  const togglePlay = (e: React.MouseEvent) => {
    e.stopPropagation();
    if (!videoRef.current) return;
    if (isPlaying) {
      videoRef.current.pause();
      setIsPlaying(false);
    } else {
      void videoRef.current.play();
      setIsPlaying(true);
    }
  };

  const toggleFit = (e: React.MouseEvent) => {
    e.stopPropagation();
    updateNode(projectId, node.id, { previewFit: fitMode === 'contain' ? 'cover' : 'contain' });
  };

  const handleDownload = (e: React.MouseEvent) => {
    e.stopPropagation();
    if (!mediaUrl) return;
    const ext = isVideo ? 'mp4' : 'png';
    void downloadMediaOrOpen(mediaUrl, `${node.title || linkedNode?.title || '预览素材'}.${ext}`);
  };

  return (
    <div
      data-testid="monitor-preview"
      onDoubleClick={(e) => {
        if (!mediaUrl || !onPreview) return;
        e.preventDefault();
        e.stopPropagation();
        onPreview(mediaUrl, isVideo ? 'video' : 'image');
      }}
      className={`relative flex flex-col w-full overflow-hidden rounded-[18px] select-none group/monitor cursor-grab active:cursor-grabbing transition-[border-color,box-shadow] ${
        mediaUrl
          ? selected
            ? 'border border-slate-400 dark:border-white/45 bg-slate-100 dark:bg-[#141416]'
            : 'border border-slate-200/90 dark:border-white/10 bg-slate-100 dark:bg-[#141416]'
          : selected
            ? 'border border-slate-400 dark:border-white/45 bg-white dark:bg-[#1f1f1f]'
            : 'border border-slate-200/90 dark:border-white/[0.08] bg-white dark:bg-[#1f1f1f]'
      }`}
      style={{ height: `${node.height || 300}px` }}
    >
      {mediaUrl && (
        <div
          className={`nodrag absolute top-2.5 right-2.5 z-20 flex items-center gap-1.5 transition-opacity ${
            selected ? 'opacity-100' : 'opacity-0 group-hover/monitor:opacity-100 focus-within:opacity-100'
          }`}
          onMouseDown={(e) => e.stopPropagation()}
          onClick={(e) => e.stopPropagation()}
        >
          <button
            type="button"
            onClick={toggleFit}
            title={fitMode === 'contain' ? t('canvasNodes.tools.fill') : t('canvasNodes.tools.fit')}
            aria-label={fitMode === 'contain' ? t('canvasNodes.tools.fill') : t('canvasNodes.tools.fit')}
            className="flex h-7 w-7 items-center justify-center rounded-lg border border-white/15 bg-black/55 text-white/90 backdrop-blur-md transition-colors hover:bg-black/75 cursor-pointer"
          >
            <Scan className="w-3.5 h-3.5" />
          </button>
          {onPreview && (
            <button
              type="button"
              onClick={(e) => {
                e.stopPropagation();
                onPreview(mediaUrl, isVideo ? 'video' : 'image');
              }}
              title={t('canvasNodes.tools.fullPreview')}
              aria-label={t('canvasNodes.tools.fullPreview')}
              className="flex h-7 w-7 items-center justify-center rounded-lg border border-white/15 bg-black/55 text-white/90 backdrop-blur-md transition-colors hover:bg-black/75 cursor-pointer"
            >
              <Maximize2 className="w-3.5 h-3.5" />
            </button>
          )}
          <button
            type="button"
            onClick={handleDownload}
            title={t('canvasNodes.tools.downloadMedia')}
            aria-label={t('canvasNodes.tools.downloadMedia')}
            className="flex h-7 w-7 items-center justify-center rounded-lg border border-white/15 bg-black/55 text-white/90 backdrop-blur-md transition-colors hover:bg-black/75 cursor-pointer"
          >
            <Download className="w-3.5 h-3.5" />
          </button>
        </div>
      )}

      <div className="relative flex-1 w-full h-full flex items-center justify-center overflow-hidden">
        {!mediaUrl ? (
          <div className="pointer-events-none flex flex-col items-center justify-center gap-2 px-6 text-center">
            {isUpstreamGenerating ? (
              <Loader2 aria-hidden="true" className="h-8 w-8 animate-spin text-slate-400 dark:text-white/35 stroke-[1.7]" />
            ) : (
              <Eye aria-hidden="true" className="h-9 w-9 text-slate-400 dark:text-white/28 stroke-[1.7]" />
            )}
            <p className="text-xs font-medium text-slate-500 dark:text-zinc-400">
              {isUpstreamGenerating ? t('canvasNodes.tools.syncing') : linkedNodes.length > 0 ? t('canvasNodes.tools.waitingMedia') : t('canvasNodes.titles.monitor')}
            </p>
            <p className="text-[11px] leading-relaxed text-slate-400 dark:text-zinc-500">{emptyMessage}</p>
          </div>
        ) : isVideo ? (
          <div className="relative w-full h-full flex items-center justify-center">
            <video
              ref={videoRef}
              src={proxyMediaUrl(mediaUrl)}
              loop
              playsInline
              className={`w-full h-full ${fitMode === 'cover' ? 'object-cover' : 'object-contain'}`}
              onPlay={() => setIsPlaying(true)}
              onPause={() => setIsPlaying(false)}
            />
            <div
              onMouseDown={(e) => e.stopPropagation()}
              onClick={(e) => e.stopPropagation()}
              className="nodrag absolute bottom-3 left-3 right-3 flex items-center justify-between gap-2 px-3 py-2 rounded-xl border border-white/10 bg-black/65 backdrop-blur-md opacity-0 group-hover/monitor:opacity-100 transition-opacity z-20"
            >
              <button
                type="button"
                onClick={togglePlay}
                className="flex items-center gap-1.5 text-white text-xs font-medium hover:text-zinc-200 cursor-pointer"
              >
                {isPlaying ? <Pause className="w-3.5 h-3.5" /> : <Play className="w-3.5 h-3.5" />}
                <span>{isPlaying ? t('canvasNodes.tools.pause') : t('canvasNodes.tools.play')}</span>
              </button>
              <span className="truncate text-[11px] text-zinc-300">{linkedNode?.title || node.title || t('canvasNodes.tools.videoPreview')}</span>
            </div>
          </div>
        ) : (
          <img
            src={proxyMediaUrl(mediaUrl)}
            alt={node.title || t('canvasNodes.titles.monitor')}
            draggable={false}
            className={`w-full h-full pointer-events-none select-none ${fitMode === 'cover' ? 'object-cover' : 'object-contain'}`}
          />
        )}
      </div>
    </div>
  );
};
