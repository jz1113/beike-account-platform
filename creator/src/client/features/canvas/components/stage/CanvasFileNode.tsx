import { useCanvasNodeIssue } from '../CanvasNodeIssue';
import { useI18n } from '@client/shared/i18n';
import { describeServiceError, type ServiceMessage } from '@client/shared/i18n/serviceError';
import { useRef, useState, type ReactNode } from 'react';
import { Library, Loader2, Upload } from 'lucide-react';
import { canvasLibraryDragType, canvasLibraryMedia, openCanvasMediaLibrary } from '@client/shared/workspace/canvasWorkspace';
import { canvasMediaKind, canvasMediaUploadLimitMb, persistCanvasMedia } from "../../application/canvasNodeFactory";
import { fitCanvasVideoSize } from '../../model/canvasNodeGeometry';
import type { CanvasNode } from '../../model/types';
import { canvasWorkflowUploadAccept, type canvasWorkflowUploadSlot } from "../../model/videoWorkflowMigrations";

export function CanvasFileNode({ node, slot, onUpload, tools, children }: {
  node: CanvasNode;
  slot: ReturnType<typeof canvasWorkflowUploadSlot>;
  onUpload: (media: Partial<CanvasNode>) => void;
  tools?: ReactNode;
  children?: ReactNode;
}) {
  const { t } = useI18n();
  const input = useRef<HTMLInputElement>(null);
  const busyRef = useRef(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<ServiceMessage>();
  useCanvasNodeIssue(error);
  const empty = node.type === 'file';
  const disabled = node.layerLocked || busy;
  const slotMismatch = (kind: string | undefined) => {
    if (!slot || slot.kind === kind) return false;
    setError({ key: slot.kind === 'image' ? 'canvasMedia.chooseImage' : 'canvasMedia.chooseVideoFile' });
    return true;
  };

  const upload = async (file?: File) => {
    if (!file || node.layerLocked || busyRef.current) return;
    const kind = canvasMediaKind(file);
    if (slotMismatch(kind)) return;
    if (!kind) { setError({ key: 'canvasMedia.unsupportedMedia' }); return; }
    busyRef.current = true;
    setBusy(true);
    setError(undefined);
    try {
      const media = await persistCanvasMedia(file, 0, 0);
      const { resultWidth, resultHeight } = media;
      const scale = resultWidth && resultHeight ? 250 / Math.min(resultWidth, resultHeight) : undefined;
      const size = slot?.kind === 'video'
        ? resultWidth && resultHeight
          ? fitCanvasVideoSize(resultWidth, resultHeight, Math.max(node.width, node.height))
          : { width: node.width, height: node.height }
        : {
            width: scale && resultWidth ? Math.round(resultWidth * scale) : 250,
            height: scale && resultHeight ? Math.round(resultHeight * scale) : kind === 'audio' ? 86 : 250,
          };
      onUpload({
        type: media.type,
        title: media.title,
        originalFileName: media.originalFileName,
        imageUrl: media.imageUrl,
        videoUrl: media.videoUrl,
        audioUrl: media.audioUrl,
        resultWidth: media.resultWidth,
        resultHeight: media.resultHeight,
        missingMedia: media.missingMedia,
        ...size,
      });
    } catch (e) {
      setError(describeServiceError(e, 'canvasMedia.uploadFailed'));
    } finally {
      busyRef.current = false;
      setBusy(false);
    }
  };

  const receiveLibraryMedia = (raw: string) => {
    try {
      const media = canvasLibraryMedia(JSON.parse(raw));
      if (!media) { setError({ key: 'canvasMedia.invalidMediaLink' }); return; }
      if (slotMismatch(media.type)) return;
      onUpload({ ...media, width: 250, height: media.type === 'audio' ? 86 : 250, resultWidth: undefined, resultHeight: undefined });
      setError(undefined);
    } catch { setError({ key: 'canvasMedia.invalidMediaLink' }); }
  };

  return <div
    data-upload-node tabIndex={0} aria-label={t(slot?.label ?? 'canvasMedia.fileNode')} aria-busy={busy}
    onMouseDown={event => {
      if (!(event.target as HTMLElement).closest('button,input,video,audio')) event.currentTarget.focus({ preventScroll: true });
    }}
    onKeyDown={event => {
      if (!disabled && (event.ctrlKey || event.metaKey) && event.key.toLowerCase() === 'v') event.stopPropagation();
    }}
    onPaste={event => {
      const file = event.clipboardData.files[0];
      if (file) { event.preventDefault(); event.stopPropagation(); void upload(file); }
    }}
    onDragOver={event => {
      if (!event.dataTransfer.types.some(type => type === 'Files' || type === canvasLibraryDragType)) return;
      event.preventDefault();
      event.stopPropagation();
      event.dataTransfer.dropEffect = disabled ? 'none' : 'copy';
    }}
    onDrop={event => {
      event.preventDefault();
      event.stopPropagation();
      if (disabled || busyRef.current) return;
      const media = event.dataTransfer.getData(canvasLibraryDragType);
      if (media) receiveLibraryMedia(media);
      else void upload(event.dataTransfer.files[0]);
    }}
    className={`relative w-full rounded-2xl outline-none focus-visible:ring-1 focus-visible:ring-zinc-500 ${empty ? 'flex flex-col items-center justify-center bg-white dark:bg-[#1f1f1f]' : ''}`}
    style={empty ? { height: node.height } : undefined}
  >
    {empty && <div className="absolute -top-6 left-0 flex max-w-full items-center gap-1.5 text-xs text-zinc-500 dark:text-zinc-400"><Upload size={14} className="shrink-0" /><span className="truncate">{t(slot?.label ?? 'canvasMedia.upload')}</span></div>}
    {empty && (
      <div className="absolute right-2 top-2 z-20 flex gap-1">
        <button type="button" disabled={disabled} aria-label={t('canvasMedia.fromLibrary')} title={t('canvasMedia.fromLibrary')}
          onMouseDown={event=>event.stopPropagation()} onClick={event=>{event.stopPropagation();openCanvasMediaLibrary(node.id);}}
          className="grid size-7 place-items-center rounded-lg bg-zinc-100 text-zinc-600 hover:bg-zinc-200 disabled:opacity-30 dark:bg-[#292929] dark:text-zinc-300 dark:hover:bg-[#333333]"><Library size={14} /></button>
      </div>
    )}
    <input ref={input} type="file" accept={canvasWorkflowUploadAccept(slot)} className="hidden" aria-label={t('canvasMedia.chooseFile')}
      onChange={event=>{void upload(event.target.files?.[0]);event.target.value='';}} />
    {empty ? <>
      <button type="button" disabled={disabled}
        onMouseDown={event=>event.stopPropagation()} onClick={event=>{event.stopPropagation();input.current?.click();}}
        className="flex items-center gap-2 rounded-lg bg-black px-4 py-2 text-sm font-medium text-white hover:bg-zinc-800 disabled:cursor-not-allowed disabled:opacity-50 dark:border dark:border-zinc-500 dark:bg-transparent dark:text-zinc-100 dark:hover:bg-zinc-800/60">
        {busy ? <Loader2 size={16} className="animate-spin" /> : <Upload size={16} />}
        {busy ? t('canvasMedia.uploading') : t('canvasMedia.upload')}
      </button>
      <div className="mt-2 text-center text-[10px] text-zinc-500">{t('canvasMedia.drop')}<br />{t('canvasMedia.clipboard')}</div>
      <div className="mt-1 text-center text-[9px] text-zinc-400 dark:text-zinc-500">{slot ? t('canvasMedia.slotLimit', { type: t(slot.kind === 'image' ? 'assets.image' : 'assets.video'), size: canvasMediaUploadLimitMb[slot.kind] }) : t('canvasMedia.uploadLimits', { image: canvasMediaUploadLimitMb.image, video: canvasMediaUploadLimitMb.video, audio: canvasMediaUploadLimitMb.audio })}</div>
    </> : children}
    {tools}
    {busy && !empty && <div role="status" className="pointer-events-none absolute inset-0 z-30 flex items-center justify-center gap-2 rounded-2xl bg-zinc-100/85 text-xs text-zinc-700 ring-2 ring-zinc-400 dark:bg-black/65 dark:text-zinc-100 dark:ring-white/40">
      <Loader2 size={15} className="animate-spin" />
      {t('canvasMedia.uploading')}
    </div>}
  </div>;
}
