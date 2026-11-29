import { useCanvasNodeIssue } from '../CanvasNodeIssue';
import { canvasSaveNodeItems, downloadCanvasSaveItem } from '../../application/canvasSaveNodeExport';
import { proxyMediaUrl } from '@client/shared/api/apiClient';
import { useI18n } from '@client/shared/i18n';
import { describeServiceError,formatServiceError,type ServiceMessage } from '@client/shared/i18n/serviceError';
import { CheckCircle2, Download, FileText, Film, FolderArchive, Grid2X2, Loader2, Music2, Send } from 'lucide-react';
import { openProjectDelivery } from '@client/shared/workspace/projectDeliveryBus';
import { useAuthSession } from '@client/shared/hooks/useAuthSession';
import React, { useRef, useState } from 'react';
import { canvasNodeTitle } from "../../application/canvasNodeTitle";
import { extractVideoFrame } from "../../application/canvasVideoFrame";
import type { CanvasNode } from '../../model/types';
import { useCanvasStore } from '../../store/useCanvasStore';
import { CanvasTableEditorNode } from './CanvasTableEditorNode';
import type { SimpleNodeProps } from "./CanvasCompareNode";

export { CanvasCompareNode } from "./CanvasCompareNode";

export { CanvasMonitorNode } from "./CanvasMonitorNode";

export const CanvasSaveNode: React.FC<SimpleNodeProps> = ({ node, nodes, projectId }) => {
  const { t } = useI18n();
  const { authenticated, user } = useAuthSession();
  const canDeliverToProject = Boolean(authenticated && user?.canAccessManage);
  const [downloading, setDownloading] = useState(false);
  const [success, setSuccess] = useState(false);

  const poster = useCanvasStore(state => state.projects.find(project => project.id === projectId)?.nativeCommerce?.kind === 'poster');
  const { items: mediaItems, waitingForReview } = canvasSaveNodeItems(node, nodes, poster ? projectId + '-image' : undefined);
  const deliverableUrls = mediaItems
    .filter((item): item is Extract<typeof item, { url: string }> =>
      (item.type === 'image' || item.type === 'video') && 'url' in item && Boolean(item.url),
    )
    .map((item) => item.url);
  const hasVideoDelivery = mediaItems.some((item) => item.type === 'video');

  const handleExportAll = async (e: React.MouseEvent) => {
    e.stopPropagation();
    if (!mediaItems.length || downloading) return;
    try {
      setDownloading(true);
      setSuccess(false);
      for (let i = 0; i < mediaItems.length; i++) {
        await downloadCanvasSaveItem(mediaItems[i], node.savePrefix || '短剧产出', i + 1);
      }
      setSuccess(true);
      setTimeout(() => setSuccess(false), 3000);
    } catch (err) {
      window.alert(formatServiceError(err, t, 'canvasNodes.tools.exportFailed'));
    } finally {
      setDownloading(false);
    }
  };

  return (
    <div
      className="relative flex flex-col w-full h-full rounded-2xl bg-white dark:bg-[#1f1f1f] border border-zinc-200 dark:border-white/10 p-4 select-none"
      style={{ minHeight: `${node.height || 260}px` }}
    >
      <div className="flex items-center justify-between pb-3 border-b border-slate-100 dark:border-white/5">
        <div className="flex items-center gap-2">
          <FolderArchive className="w-4 h-4 text-zinc-500" />
          <span className="font-semibold text-xs text-slate-800 dark:text-slate-100">{node.title || t('canvasNodes.tools.exportBatch')}</span>
        </div>
        <span className="px-2 py-0.5 rounded-full bg-zinc-100 dark:bg-white/10 text-zinc-600 dark:text-zinc-300 text-[10px] font-bold">
          {t('canvasNodes.tools.exportCount', { count: mediaItems.length })}
        </span>
      </div>
      <div className="flex-1 py-3 overflow-y-auto max-h-[160px] space-y-1.5">
        {mediaItems.length === 0 ? (
          <div className="flex flex-col items-center justify-center h-full text-slate-400 text-xs py-6 text-center">
            <FileText className="w-6 h-6 mb-1 opacity-40" />
            <p className="text-[11px]">{waitingForReview ? t('canvasNodes.tools.reviewCover') : t('canvasNodes.tools.noMedia')}</p>
            <p className="text-[10px] text-slate-500 mt-0.5 dark:text-slate-400">{t('canvasNodes.tools.exportAuto')}</p>
          </div>
        ) : (
          mediaItems.map((item, idx) => (
            <div key={item.id} className="flex items-center gap-2.5 p-1.5 rounded-xl bg-slate-50 dark:bg-white/5 border border-slate-200/60 dark:border-white/5 text-xs">
              <div className="grid size-9 place-items-center rounded-lg overflow-hidden bg-black/20 shrink-0">
                {item.type === 'video' ? (
                  <video src={proxyMediaUrl(item.url)} className="w-full h-full object-cover" muted />
                ) : item.type === 'audio' ? (
                  <Music2 size={16} aria-hidden="true" />
                ) : item.type === 'text' ? (
                  <FileText size={16} aria-hidden="true" />
                ) : (
                  <img src={proxyMediaUrl(item.url)} alt="" className="w-full h-full object-contain" />
                )}
              </div>
              <div className="flex-1 min-w-0">
                <p className="truncate font-medium text-slate-700 dark:text-slate-200 text-[11px]">{item.title}</p>
                <p className="text-[10px] text-slate-400">{t('canvasNodes.tools.exportShot', { index: idx + 1, type: item.type.toUpperCase() })}</p>
              </div>
            </div>
          ))
        )}
      </div>
      <div className="space-y-1.5 pt-2 border-t border-slate-100 dark:border-white/5">
        <button
          type="button"
          disabled={mediaItems.length === 0 || downloading}
          onClick={handleExportAll}
          className="w-full py-2.5 px-3 rounded-xl bg-black hover:bg-zinc-800 text-white dark:bg-white dark:hover:bg-zinc-200 dark:text-zinc-900 font-medium text-xs flex items-center justify-center gap-2 transition-all cursor-pointer shadow-sm active:scale-98 disabled:opacity-40 disabled:cursor-not-allowed"
        >
          {downloading ? (
            <>
              <Loader2 className="w-3.5 h-3.5 animate-spin" />
              <span>{t('canvasNodes.tools.exporting')}</span>
            </>
          ) : success ? (
            <>
              <CheckCircle2 className="w-3.5 h-3.5 text-emerald-200" />
              <span>{t('canvasNodes.tools.exportDone')}</span>
            </>
          ) : (
            <>
              <Download className="w-3.5 h-3.5" />
              <span>{t('canvasNodes.tools.exportAll', { count: mediaItems.length })}</span>
            </>
          )}
        </button>
        {canDeliverToProject && deliverableUrls.length > 0 && (
          <button
            type="button"
            onClick={(e) => {
              e.stopPropagation();
              openProjectDelivery({
                mediaUrls: deliverableUrls,
                defaultTitle: node.title || node.savePrefix || '',
                suggestedProject: hasVideoDelivery ? 'jd_video' : 'jd_graphic',
              });
            }}
            className="w-full py-2 px-3 rounded-xl border border-indigo-500/30 bg-indigo-500/10 hover:bg-indigo-500/15 text-indigo-700 dark:text-indigo-300 font-medium text-xs flex items-center justify-center gap-1.5 transition-all cursor-pointer"
          >
            <Send className="w-3.5 h-3.5" />
            <span>投递至管理项目</span>
          </button>
        )}
      </div>
    </div>
  );
};

type Props = { node: CanvasNode; nodes: CanvasNode[]; projectId: string; selected?: boolean; updateNode: (projectId: string, nodeId: string, patch: Partial<CanvasNode>) => void };
const action = 'rounded-md border border-black/10 px-2.5 py-1.5 text-xs hover:bg-black/5 disabled:opacity-40 dark:border-white/10 dark:hover:bg-white/10';

function loadImage(url: string): Promise<HTMLImageElement> {
  return new Promise((resolve, reject) => {
    const image = new Image();
    image.crossOrigin = 'anonymous';
    image.onload = () => resolve(image);
    image.onerror = () => reject(new Error('图片加载失败，请检查上游素材'));
    image.src = proxyMediaUrl(url);
  });
}

export function CanvasLocalToolNode(props: Props) {
  const { t } = useI18n();
  const { node, nodes, projectId, updateNode } = props;
  const [value, setValue] = useState('');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<ServiceMessage>();
  useCanvasNodeIssue(error);
  const busyRef = useRef(false);
  const table = node.studioSubType === 'table-editor-node';
  const tile = node.studioSubType === 'image-tile';
  const sequence = node.studioSubType === 'shot-breakdown';
  const refs = (node.referenceNodeIds ?? []).map(id => nodes.find(candidate => candidate.id === id)).filter(Boolean) as CanvasNode[];
  const video = node.videoUrl || refs.find(ref => ref?.videoUrl)?.videoUrl;
  const images = refs.flatMap(ref => ref?.imageUrl && !ref.missingMedia ? [ref.imageUrl] : []).slice(0, 16);
  const Icon = tile ? Grid2X2 : Film;
  const title = canvasNodeTitle(node, t);

  if (table) return <CanvasTableEditorNode {...props} />;

  const run = async () => {
    if (busyRef.current || node.layerLocked) return;
    busyRef.current = true;
    setBusy(true);
    setError(undefined);
    try {
      if (tile) {
        const loaded = await Promise.all(images.map(loadImage));
        const columns = Math.min(loaded.length, Math.max(1, Math.min(4, Math.round(Number(value) || 2))));
        const canvas = document.createElement('canvas');
        canvas.width = columns * 384;
        canvas.height = Math.ceil(loaded.length / columns) * 384;
        const context = canvas.getContext('2d');
        if (!context) throw new Error('无法创建拼图画布');
        loaded.forEach((image, index) => {
          const scale = 384 / Math.max(image.naturalWidth, image.naturalHeight);
          const width = image.naturalWidth * scale;
          const height = image.naturalHeight * scale;
          context.drawImage(image, (index % columns) * 384 + (384 - width) / 2, Math.floor(index / columns) * 384 + (384 - height) / 2, width, height);
        });
        updateNode(projectId, node.id, { imageUrl: canvas.toDataURL('image/png') });
      } else if (video) {
        const first = await extractVideoFrame(video, sequence ? 0 : Math.max(0, Number(value) || 0));
        if (!sequence) {
          updateNode(projectId, node.id, { imageUrl: first.dataUrl });
        } else {
          const count = Math.min(12, Math.max(2, Math.round(Number(value) || 6)));
          const frames = [first];
          for (let index = 1; index < count; index += 1) {
            frames.push(await extractVideoFrame(video, first.duration * index / count));
          }
          const state = useCanvasStore.getState();
          const current = state.projects.find(project => project.id === projectId)?.nodes.find(candidate => candidate.id === node.id);
          if (!current || current.layerLocked) return;
          frames.forEach((frame, index) => state.addNode(projectId, {
            id: crypto.randomUUID(), type: 'image', imageUrl: frame.dataUrl,
            title: `画面 · ${(first.duration * index / count).toFixed(2)} 秒`,
            width: 200, height: Math.round(200 * frame.height / frame.width),
            x: current.x + current.width + 72 + (index % 3) * 248,
            y: current.y + Math.floor(index / 3) * (Math.round(200 * first.height / first.width) + 52),
          }));
          updateNode(projectId, node.id, { content: `已输出 ${count} 张画面` });
        }
      }
    } catch (reason) {
      setError(describeServiceError(reason, 'canvasNodes.tools.localFailed'));
    } finally {
      busyRef.current = false;
      setBusy(false);
    }
  };

  return <section aria-label={title} style={{ height: node.height }} className="flex flex-col gap-3 rounded-xl border border-black/10 bg-white p-3 text-slate-800 dark:border-white/10 dark:bg-[#202022] dark:text-zinc-200">
    <header className="flex items-center gap-2 text-xs font-medium"><Icon size={15} className="text-[#d2987a]" />{title}</header>
    <p className="text-xs opacity-65">{tile ? t('canvasNodes.tools.connectedTiles', { count: images.length }) : video ? t('canvasNodes.tools.linkedVideo') : t('canvasNodes.tools.connectFromVideo')}</p>
    <div className="flex items-center gap-2">
      <label className="text-xs">{tile ? t('canvasNodes.tools.columns') : sequence ? t('canvasNodes.tools.frames') : t('canvasNodes.tools.time')}
        <input type="number" min={sequence ? 2 : tile ? 1 : 0} max={tile ? 4 : sequence ? 12 : undefined} step={tile || sequence ? 1 : 0.1} placeholder={tile ? '2' : sequence ? '6' : '0'} disabled={busy || node.layerLocked} value={value} onChange={event => setValue(event.target.value)} className="ml-2 w-16 rounded border border-black/10 bg-transparent p-1 dark:border-white/15" />
      </label>
      <button type="button" className={action} disabled={busy || node.layerLocked || (tile ? images.length === 0 : !video)} onClick={() => void run()}>{busy ? t('canvasNodes.tools.processing') : tile ? t('canvasNodes.tools.tile') : sequence ? t('canvasNodes.tools.outputImage') : t('canvasNodes.tools.extract')}</button>
    </div>
    {node.imageUrl && <img alt={t('canvasNodes.tools.imageOutput')} className="min-h-0 flex-1 rounded-lg object-contain" src={proxyMediaUrl(node.imageUrl)} />}
    {sequence && node.content && <p role="status" className="text-xs">{node.content}</p>}
  </section>;
}
