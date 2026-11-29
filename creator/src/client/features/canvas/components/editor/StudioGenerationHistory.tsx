import { useI18n } from '@client/shared/i18n';
import { createPortal } from 'react-dom';
import { useEffect, useRef, useState } from 'react';
import { AudioLines, Copy, Download, Image, Play, Search, X } from 'lucide-react';
import { proxyMediaUrl } from '@client/shared/api/apiClient';
import { useModalDialog } from '@client/shared/hooks/useModalDialog';
import { downloadMedia } from '@client/shared/media/downloadMedia';
import { isImageTaskFailed } from '@shared/domain/core/taskStatus';
import { createStudioVideoPosterQueue } from "../../application/studioVideoPosters";
import { useCanvasImagePreview } from "../../hooks/useCanvasImagePreview";
import { releaseCanvasPlayer } from '../stage/releaseCanvasMedia';
import { studioHistoryThumbnail, type StudioHistoryEntry } from "../../application/studioTaskState";

export const CANCELLED_TASK_PREFIX = '已取消';
const historySuffix={image:'.png',video:'.mp4',audio:'.mp3'};
const historyPageSize = 12;
export function StudioGenerationHistory({entries,ready}:{entries:StudioHistoryEntry[];ready:boolean}) {
  const { t } = useI18n();
  const [videoPosters,setVideoPosters]=useState<ReturnType<typeof createStudioVideoPosterQueue>>();
  useEffect(()=>{
    const queue=createStudioVideoPosterQueue();
    setVideoPosters(queue);
    return ()=>queue.dispose();
  },[]);
  const [filter,setFilter]=useState<'all'|StudioHistoryEntry['kind']>('all');
  const [query,setQuery]=useState('');
  const [playingId,setPlayingId]=useState<string>();
  const [preview,setPreview]=useState<HistoryPreviewMedia>();
  const [limit,setLimit]=useState(historyPageSize);
  const loadMoreMarker=useRef<HTMLDivElement>(null);
  const canObserve=typeof IntersectionObserver!=='undefined';
  const [notice,setNotice]=useState('');
  const terms=query.trim().toLocaleLowerCase().split(/\s+/).filter(Boolean);
  const matches=entries.filter((entry): entry is StudioHistoryEntry & {result:string} => Boolean(entry.result)
    && !(entry.task && (isImageTaskFailed(entry.task.status) || entry.task.failReason?.startsWith(CANCELLED_TASK_PREFIX)))
    && (filter==='all'||entry.kind===filter)
    && terms.every(term=>[entry.title,entry.prompt,entry.model].some(value=>value?.toLocaleLowerCase().includes(term))));
  const hasMore=matches.length>limit;
  useEffect(()=>{
    const marker=loadMoreMarker.current;
    if(!canObserve || !hasMore || !marker)return;
    const observer=new IntersectionObserver(([entry])=>{
      if(!entry?.isIntersecting)return;
      observer.disconnect();
      setLimit(current=>current===limit ? current+historyPageSize : current);
    },{root:marker.closest('[data-history-scroll]')});
    observer.observe(marker);
    return ()=>observer.disconnect();
  },[canObserve,hasMore,limit,filter,query]);
  return <>
    <div className="shrink-0 px-3 pb-2">
      <div className="flex gap-0.5 rounded-full bg-[#0d0d0f] p-1" role="group" aria-label={t('home.mediaType')}>
        {(['all','image','video','audio'] as const).map(kind=><button key={kind} type="button" aria-pressed={kind===filter}
          className="flex-1 rounded-full px-1 py-1 text-[11px] font-semibold text-zinc-400 hover:text-white aria-pressed:bg-[#efeff1] aria-pressed:text-[#151517]"
          onClick={()=>{if(kind!==filter)setPlayingId(undefined);setFilter(kind);setLimit(historyPageSize);}}>{kind==='all'?t('assets.all'):t(`assets.${kind}`)}</button>)}
      </div>
      <label className="mt-2 flex h-8 items-center gap-1.5 rounded-full border border-[#39393e] bg-[#242427] px-2 py-0.5 text-zinc-400 focus-within:border-zinc-400">
        <Search size={12} className="shrink-0"/>
        <input type="search" aria-label={t('canvasMedia.history.search')} placeholder={t('canvasMedia.history.search')} value={query}
          className="min-w-0 flex-1 bg-transparent text-[11px] text-zinc-200 outline-none placeholder:text-zinc-500"
          onChange={event=>{setPlayingId(undefined);setQuery(event.target.value);setLimit(historyPageSize);}}/>
      </label>
    </div>
    {notice && <p role="status" className="px-4 pb-2 text-xs text-zinc-400">{notice}</p>}
    <div data-history-scroll className="min-h-0 flex-1 overflow-y-auto overscroll-contain px-3 pt-2 pb-3">
      {!ready && <p role="status" className="px-1 py-3 text-xs text-zinc-400">{t('canvasMedia.history.loading')}</p>}
      {ready && !matches.length && <p className="py-10 text-center text-xs text-zinc-500">{query.trim()?t('canvasMedia.history.noMatch'):filter==='all'?t('canvasMedia.history.noResults'):t('canvasMedia.history.noType')}</p>}
      <ol className="grid gap-2">
        {matches.slice(0,limit).map(entry=><HistoryCard key={entry.id+'|'+entry.result} entry={entry}
          videoPosters={videoPosters} playing={playingId===entry.id} onPlay={()=>setPlayingId(entry.id)} onStop={()=>setPlayingId(undefined)} onPreview={media=>{setPlayingId(undefined);setPreview(media);}} onNotice={setNotice}/>)}
      </ol>
      {hasMore && (canObserve
        ? <div ref={loadMoreMarker} aria-hidden="true" className="h-px"/>
        : <button type="button" className="mt-2 w-full rounded-md p-2 text-xs hover:bg-white/10" onClick={()=>setLimit(n=>n+historyPageSize)}>{t('canvasMedia.history.more')}</button>)}
    </div>
    {preview && <HistoryPreview media={preview} onClose={()=>setPreview(undefined)}/>}
  </>;
}

function HistoryCard({entry,videoPosters,playing,onPlay,onStop,onPreview,onNotice}:{
  videoPosters?:ReturnType<typeof createStudioVideoPosterQueue>;
  entry:StudioHistoryEntry & {result:string};playing:boolean;onPlay:()=>void;onStop:()=>void;onPreview:(media:HistoryPreviewMedia)=>void;onNotice:(message:string)=>void;
}) {
  const { t, locale } = useI18n();
  const [open,setOpen]=useState(false);
  const [failed,setFailed]=useState(false);
  const task=entry.task,result=entry.result;
  const videos=task?.referenceVideoUrls||[];
  const images=(task?.referenceImages||task?.images||[]).filter(url=>!videos.includes(url));
  const audio=task?.referenceAudioUrls||[];
  const references = [
    images.length > 0 && t('canvasMedia.history.images', { count: images.length }),
    videos.length > 0 && t('canvasMedia.history.videos', { count: videos.length }),
    audio.length > 0 && t('canvasMedia.history.audio', { count: audio.length }),
  ].filter(Boolean).join(' · ');
  const time=entry.createdAt?new Date(entry.createdAt).toLocaleString(locale,{month:'2-digit',day:'2-digit',hour:'2-digit',minute:'2-digit',second:'2-digit',hour12:false}).replace('/','-'):undefined;
  return <li className="min-w-0 overflow-hidden rounded-lg bg-[#1b1b1e]">
    <div className="relative flex h-[120px] items-center justify-center overflow-hidden bg-[#272729]">
      {entry.kind==='image' ? (
        <button type="button" aria-label={t('canvasMedia.history.zoomImage')} aria-haspopup="dialog" className="grid h-full w-full place-items-center" onClick={()=>onPreview({kind:'image',url:result,title:entry.title})}>
          {failed ? <span className="flex items-center gap-2 text-xs text-zinc-400"><Image size={16}/>{t('canvasMedia.history.noThumb')}</span>
            : <HistoryThumbnail result={result} title={entry.title} onError={()=>setFailed(true)}/>}
        </button>
      ) : entry.kind==='audio' && playing ? (
        <HistoryPlayer kind="audio" url={result} title={entry.title} onStop={onStop} onError={()=>{setFailed(true);onStop();}}/>
      ) : (
        <button type="button" className="relative grid h-full w-full place-items-center hover:bg-white/5"
          aria-label={entry.kind==='video'?t('canvasMedia.history.zoomVideo'):t('canvasNodes.audio.playAudio')} aria-haspopup={entry.kind==='video'?'dialog':undefined}
          onClick={()=>entry.kind==='video' ? onPreview({kind:'video',url:result,title:entry.title}) : onPlay()}>
          {entry.kind==='video' && <HistoryThumbnail result={result} title={entry.title+t('canvasMedia.history.cover')} video videoPosters={videoPosters}/>}
          <span className="relative grid size-9 place-items-center rounded-full bg-zinc-200 text-zinc-900 shadow-sm">
            {entry.kind==='audio' ? <AudioLines size={18}/> : <Play size={15} className="translate-x-px" fill="currentColor"/>}
          </span>
          {failed && <span className="absolute bottom-1 text-[10px] text-zinc-300">{t('canvasMedia.history.playFailed')}</span>}
        </button>
      )}
    </div>
    <div className="flex flex-col gap-1.5 px-2.5 py-2">
      <div className="flex items-center gap-1 border-b border-white/5 pb-1">
        <button type="button" className="min-w-0 flex-1 truncate text-left text-[11px] font-medium hover:text-white"
          title={entry.title} aria-expanded={open} onClick={()=>setOpen(!open)}>{entry.title}</button>
        {entry.prompt && <button type="button" className="rounded p-0.5 text-zinc-500 hover:text-white" aria-label={t('canvasMedia.history.copyPrompt')} title={t('canvasMedia.history.copyPrompt')}
          onClick={()=>void navigator.clipboard.writeText(entry.prompt!).then(()=>onNotice(t('canvasMedia.history.copiedPrompt')),()=>onNotice(t('canvasMedia.history.copyFailed')))}><Copy size={12}/></button>}
        {result && <button type="button" className="rounded p-0.5 text-zinc-500 hover:text-white" aria-label={t('canvasMedia.history.download')} title={t('canvasMedia.history.download')}
          onClick={()=>{onNotice('');void downloadMedia(result,entry.title+historySuffix[entry.kind]).catch(()=>onNotice(t('canvasMedia.history.downloadFailed')));}}><Download size={12}/></button>}
      </div>
      <p className="truncate text-[11px] text-zinc-400" title={[time,entry.model].filter(Boolean).join(' · ')}>{[time,entry.model].filter(Boolean).join(' · ') || t(`assets.${entry.kind}`)}</p>
      {open && references && <p className="text-[10px] text-zinc-400">{t('canvasMedia.history.refs', { refs: references })}</p>}
      {open && entry.prompt && <p className="max-h-32 overflow-auto whitespace-pre-wrap break-words text-[11px] text-zinc-300">{entry.prompt}</p>}
    </div>
  </li>;
}

function HistoryThumbnail({result,title,video=false,videoPosters,onError}:{
  result:string;title:string;video?:boolean;videoPosters?:ReturnType<typeof createStudioVideoPosterQueue>;onError?:()=>void;
}) {
  const placeholder=useRef<HTMLSpanElement>(null);
  const [visible,setVisible]=useState(false);
  const [fallback,setFallback]=useState(false);
  const [poster,setPoster]=useState<string>();
  const {preview:imagePreview,ready:imageReady}=useCanvasImagePreview(visible && !video ? result : undefined);
  useEffect(()=>{
    const element=placeholder.current;
    if(!element)return;
    if(typeof IntersectionObserver==='undefined'){setVisible(true);return;}
    const observer=new IntersectionObserver(([entry])=>{if(entry?.isIntersecting){setVisible(true);observer.disconnect();}},
      {root:element.closest('[data-history-scroll]'),rootMargin:'120px 0px'});
    observer.observe(element);
    return ()=>observer.disconnect();
  },[]);
  useEffect(()=>{
    if(!video || !visible || !videoPosters)return;
    const controller=new AbortController();
    void videoPosters.request(result,controller.signal).then(source=>{
      if(!controller.signal.aborted)setPoster(source);
    },()=>{});
    return ()=>controller.abort();
  },[result,video,visible,videoPosters]);
  const localThumbnail = visible && !video ? studioHistoryThumbnail(result, window.location.origin) : undefined;
  const thumbnail = imagePreview?.url ?? (localThumbnail === result ? proxyMediaUrl(result, {thumb:true,width:384}) : localThumbnail);
  const source = video ? poster : imageReady ? (fallback ? result : thumbnail) : undefined;
  return <span ref={placeholder} className={video?'absolute inset-0':'block h-full w-full'}>
    {source && <img className="h-full w-full object-contain" decoding="async" src={source} alt={title}
      onError={()=>{if(!video && !fallback && thumbnail!==result)setFallback(true);else onError?.();}}/>}
  </span>;
}

type HistoryPreviewMedia = {kind:'image'|'video';url:string;title:string};

function HistoryPreview({media,onClose}:{media:HistoryPreviewMedia;onClose:()=>void}) {
  const { t } = useI18n();
  const dialog=useModalDialog(true,onClose);
  const [failed,setFailed]=useState(false);
  const [direct,setDirect]=useState(false);
  const preferred=media.kind==='image' ? proxyMediaUrl(media.url) : media.url;
  return createPortal(
    <div className="fixed inset-0 z-[300] grid place-items-center bg-black/75 p-4" onWheel={event=>event.stopPropagation()}
      onClick={event=>{if(event.target===event.currentTarget)onClose();}}>
      <div ref={dialog} role="dialog" aria-modal="true" aria-label={t('canvasMedia.history.preview')} tabIndex={-1}
        className="flex max-h-[92dvh] w-full max-w-5xl flex-col overflow-hidden rounded-2xl bg-zinc-950 text-zinc-100 shadow-2xl">
        <header className="flex items-center gap-3 border-b border-white/10 px-4 py-2">
          <h2 className="min-w-0 flex-1 truncate text-sm font-semibold" title={media.title}>{media.title}</h2>
          <button type="button" aria-label={t('canvasNodes.editor.closePreview')} className="grid size-9 shrink-0 place-items-center rounded-lg hover:bg-white/10" onClick={onClose}><X size={18}/></button>
        </header>
        <div className="relative grid min-h-28 place-items-center overflow-hidden">
          {failed ? <p role="status" className="p-6 text-sm text-zinc-400">{t('canvasNodes.editor.unavailable')}</p>
            : media.kind==='video' ? <HistoryPlayer kind="video" url={media.url} title={media.title} onError={()=>setFailed(true)}/>
            : <img className="max-h-[80dvh] max-w-full object-contain" alt={media.title} src={direct?media.url:preferred}
              onError={()=>{if(!direct && preferred!==media.url)setDirect(true);else setFailed(true);}}/>}
        </div>
      </div>
    </div>,document.body);
}

function HistoryPlayer({kind,url,title,onStop,onError}:{
  kind:'video'|'audio';url:string;title:string;onStop?:()=>void;onError:()=>void;
}) {
  const { t } = useI18n();
  const [waiting,setWaiting]=useState(true);
  const [slow,setSlow]=useState(false);
  const [direct,setDirect]=useState(false);
  const preferred=kind==='video'?proxyMediaUrl(url,{asVideo:true}):url;
  const source=direct?url:preferred;
  useEffect(()=>{
    if(!waiting)return;
    const timer=window.setTimeout(()=>setSlow(true),4000);
    return ()=>window.clearTimeout(timer);
  },[source,waiting]);
  const ready=()=>{setWaiting(false);setSlow(false);};
  const events={onWaiting:()=>setWaiting(true),onPlaying:ready,onCanPlay:ready,onEnded:onStop,
    onError:()=>{if(!direct && preferred!==url){setWaiting(true);setSlow(false);setDirect(true);}else onError();}};
  return <>
    {kind==='video'
      ? <video ref={releaseCanvasPlayer} key={source} tabIndex={0} className="max-h-[80dvh] w-full" aria-label={title} src={source} autoPlay controls playsInline preload="auto" {...events}/>
      : <audio ref={releaseCanvasPlayer} className="w-[95%]" aria-label={title} src={source} autoPlay controls preload="auto" {...events}/>}
    {waiting && <span role="status" className="pointer-events-none absolute top-2 max-w-[80%] rounded bg-black/65 px-2 py-1 text-[11px] text-zinc-200">{slow?t('canvasNodes.editor.slowSource'):t('canvasNodes.editor.buffering')}</span>}
    {onStop && <button type="button" aria-label={t('canvasNodes.editor.closePlayer')} title={t('canvasNodes.editor.closePlayer')} className="absolute right-1 top-1 rounded bg-black/60 p-1 text-zinc-200 hover:bg-black" onClick={onStop}><X size={13}/></button>}
  </>;
}
