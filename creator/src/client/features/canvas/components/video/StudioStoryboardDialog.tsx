import { apiFetch } from '@client/shared/api/apiClient';
import { invalidateGlobalAssetCache } from '@client/shared/api/assetLibraryCache';
import { uploadStudioFile } from '@client/shared/api/uploadStudioFile';
import { useModalDialog } from '@client/shared/hooks/useModalDialog';
import { useI18n } from '@client/shared/i18n';
import { describeServiceError,LocalizedServiceError,type ServiceMessage } from '@client/shared/i18n/serviceError';
import { dataUrlToBlob,fetchMediaBlob } from '@client/shared/media/downloadMedia';
import { saveToDownloadDir } from '@client/shared/media/saveDownload';
import { useCallback,useEffect,useRef,useState,type PointerEvent } from 'react';
import { createPortal } from 'react-dom';
import { compilerSettings, studioEdgeSources, studioNodeMedia } from "../../model/studioConnections";
import { extractStudioStoryboard, isStudioPersonCardSlot, maskStudioPersonCard, paintStudioPersonCardMasks, pendingStudioStoryboards, storyboardSourceChanged, storyboardSourceKey, studioStoryboardNode, studioStoryboardSheet, type StudioStoryboardFrame } from "../../application/studioStoryboard";
import { wireStudioStoryboards } from "../../model/studioStoryboardWiring";
import { studioNodeTaskId,type StudioTaskCommands } from "../../application/studioTaskState";
import type { StudioScene } from '../../model/types';
import { useCanvasStore } from '../../store/useCanvasStore';

export function StudioStoryboardTools({commands:directCommands,onSave}:{commands:StudioTaskCommands;onSave:(scene:StudioScene)=>Promise<void>}) {
 const {t}=useI18n();
 const [sourceId,setSourceId]=useState<string|null>(null),[status,setStatus]=useState<ServiceMessage>();
 const [mask,setMask]=useState<{nodeId:string;person:boolean}|null>(null);
 const editingPersonId=mask?.person?mask.nodeId:undefined;
 const active=useRef<AbortController|null>(null),saveRef=useRef(onSave);saveRef.current=onSave;
 const directRef=useRef(directCommands);directRef.current=directCommands;
 const commands=useCallback(()=>directRef.current,[]);
 useEffect(()=>{
  const seen=new Map<string,string>();
  const extract=async(id:string,previousKey=seen.get(id))=>{
   if(active.current)return;
   const controller=new AbortController();active.current=controller;
   try {
    const c=commands(),source=c.read().nodes.find(n=>n.id===id);if(!source)throw new Error('视频节点已不存在');
    if(!c.insert||!c.connect)throw new Error('请刷新画布后重试');
    const sourceKey=storyboardSourceKey(source);seen.set(id,sourceKey);
    const pagesBefore=c.read().nodes.filter(n=>compilerSettings(n).beikeStoryboardSourceId===id);
    if(storyboardSourceChanged(pagesBefore,sourceKey,previousKey)){const analysis=c.read().nodes.find(n=>n.id===id.replace(/-source$/,'-analysis'));if(analysis)c.update(analysis.id,typeof analysis.beikeTaskId==='string'?analysis.beikeTaskId:undefined,{settings:{beikeSourceVideoChangedAt:Date.now()}});}
    for (const page of pagesBefore) c.update(page.id, studioNodeTaskId(page), { settings: { beikeStoryboardActive: false } });
    await saveRef.current(c.read());
    const items=await extractStudioStoryboard(studioNodeMedia(source).url,(n,total)=>setStatus({key:'videoSettings.storyboard.extracting',params:{done:n,total}}),controller.signal);
    const pages=await Promise.all(Array.from({length:Math.ceil(items.length/16)},(_,page)=>studioStoryboardSheet(items.slice(page*16,page*16+16))));
    const urls=await Promise.all(pages.map((sheet,page)=>uploadStudioFile(new File([dataUrlToBlob(sheet)],`video-storyboard-${page+1}.jpg`,{type:'image/jpeg'}),'canvas-storyboards',controller.signal)));
    controller.signal.throwIfAborted();
    const current=c.read(),live=current.nodes.find(n=>n.id===id);if(!live||storyboardSourceKey(live)!==sourceKey)throw new LocalizedServiceError({key:'videoSettings.storyboard.sourceChanged'});
    const previous=current.nodes.filter(n=>compilerSettings(n).beikeStoryboardSourceId===id);
    for(let page=0;page<urls.length;page++) {
     const old=previous.find(n=>Number(compilerSettings(n).beikeStoryboardPageIndex||0)===page),node=studioStoryboardNode(live,urls[page],items.slice(page*16,page*16+16).length,old?.id||crypto.randomUUID(),page,items[1]?.time||.5);
     if(old)c.update(old.id,typeof old.beikeTaskId==='string'?old.beikeTaskId:undefined,{content:node.content,nodeName:node.nodeName,settings:{...node.settings as object,beikeStoryboardSourceKey:sourceKey}});else c.insert({...node,settings:{...node.settings as object,beikeStoryboardSourceKey:sourceKey}});
    }
    for(const old of previous)if(Number(compilerSettings(old).beikeStoryboardPageIndex||0)>=urls.length)c.update(old.id,typeof old.beikeTaskId==='string'?old.beikeTaskId:undefined,{settings:{beikeStoryboardActive:false}});
    c.connect(wireStudioStoryboards(c.read()).connections);
    await saveRef.current(c.read());setStatus({key:'videoSettings.storyboard.extracted',params:{frames:items.length,pages:urls.length}});
   }catch(e){if(!controller.signal.aborted)setStatus(describeServiceError(e,'canvasMedia.toolbar.extractFailed'));}finally{if(active.current===controller)active.current=null;}
  };
  const receive=(event:MessageEvent)=>{
   if(event.origin!==location.origin || event.source!==window)return;
   if(typeof event.data?.nodeId==='string'){
    if(event.data.kind==='studio:storyboard-mask')setMask({nodeId:event.data.nodeId,person:false});
    if(event.data.kind==='studio:person-reference-mask')setMask({nodeId:event.data.nodeId,person:true});
   }
   if(event.data?.kind==='studio:storyboard'){
    const id=event.data.nodeId;if(typeof id!=='string')return;
    if(event.data.preview)setSourceId(id);else void extract(id);
   }
  };
  let disposed=false, queued=false;
  const scan=()=>{
   if(disposed||queued)return;
   queued=true;
   queueMicrotask(()=>{
    queued=false;
    if(disposed)return;
    const previous=new Map(seen);
    const scene=commands().read();
    if(scene.nodes.some(node=>node.type==='input-image'&&studioNodeMedia(node).url.startsWith('local-asset://')))return;
    const pending=pendingStudioStoryboards(scene,seen);
    if(!pending.length)return;
    active.current?.abort();active.current=null;
    void (async()=>{
     for(const id of pending){
      if(disposed||active.current)return;
      await extract(id,previous.get(id)||'');
     }
    })();
   });
  };
  const unsubscribe=useCanvasStore.subscribe((state,before)=>{if(state.projects!==before.projects)scan();});
  scan();
  window.addEventListener('message',receive);
  return()=>{disposed=true;unsubscribe();window.removeEventListener('message',receive);active.current?.abort();};

 },[commands]);
 useEffect(()=>{
  const checked = new Map<string,string>();
  const controller = new AbortController();
  const hasActiveWork = (scene: StudioScene) => scene.nodes.some(node =>
   node.isGenerating || compilerSettings(node).textNodeIsAnalyzing);
  let busy = false;
  const scan = async () => {
   if (busy || controller.signal.aborted) return;
   const c = commands();
   const scene = c.read();
   if (hasActiveWork(scene)) return;
   const person = scene.nodes.find(node => {
    if (editingPersonId === node.id || !isStudioPersonCardSlot(scene, node.id) || node.type !== 'input-image' || node.missingMedia || compilerSettings(node).beikeLayerLocked) return false;
    const url = studioNodeMedia(node).url;
    return Boolean(url && !url.startsWith('local-asset://') && checked.get(node.id) !== url && compilerSettings(node).beikePersonMaskedUrl !== url);
   });
   if (!person) return;
   const url = studioNodeMedia(person).url;
   checked.set(person.id,url);
   busy = true;
   try {
    const blob = await maskStudioPersonCard(url, controller.signal);
    if (!blob) return;
    controller.signal.throwIfAborted();
    const next = await uploadStudioFile(new File([blob], 'person-reference-masked.png', {type:'image/png'}), 'assets', controller.signal);
    controller.signal.throwIfAborted();
    const current = c.read();
    const live = current.nodes.find(node => node.id === person.id);
    if (!live || studioNodeMedia(live).url !== url || compilerSettings(live).beikeLayerLocked) return;
    if (hasActiveWork(current)) {
     checked.delete(live.id);
     return;
    }
    checked.set(live.id,next);
    c.update(live.id,studioNodeTaskId(live),{content:next,imageUrl:next,_contentAssetId:undefined,assetId:undefined,
     settings:{_localCacheAssetId:undefined,_contentAssetId:undefined,_assetId:undefined,_blobUrl:undefined,beikePersonMaskedUrl:next}});
    const linked = new Set(current.connections.filter(edge => studioEdgeSources(edge,current).includes(live.id)).map(edge => edge.to));
    for (const analysis of current.nodes.filter(node => linked.has(node.id) && compilerSettings(node).beikeTextResultRequired)) {
     c.update(analysis.id,studioNodeTaskId(analysis),{settings:{beikePersonReferenceEditedAt:Math.max(Date.now(),Number(compilerSettings(analysis)._chatCompletedAt||0)+1)}});
    }
    await saveRef.current(c.read());
   } catch (cause) {
    if (!controller.signal.aborted) setStatus(describeServiceError(cause,'videoSettings.storyboard.autoMaskFailed'));
   } finally {
    busy = false;
    queueMicrotask(scan);
   }
  };
  const unsubscribe = useCanvasStore.subscribe((state,before) => {if (state.projects !== before.projects) queueMicrotask(scan);});
  void scan();
  return () => {controller.abort();unsubscribe();};
 },[commands,editingPersonId]);
 const currentScene=mask?commands().read():undefined;
 const maskNode=mask&&currentScene?.nodes.find(node=>node.id===mask.nodeId&&
  (mask.person ? node.type==='input-image'&&isStudioPersonCardSlot(currentScene,node.id) : compilerSettings(node).beikeStoryboardSourceId));
 return <>{status&&<div role="status" className="absolute right-3 top-14 z-30 flex items-center gap-3 rounded-lg bg-zinc-800 px-3 py-2 text-xs text-white">{t(status.key,status.params)}<button aria-label={t('videoSettings.storyboard.closeStatus')} onClick={()=>setStatus(undefined)}>×</button></div>}{sourceId&&<StudioStoryboardDialog sourceId={sourceId} commands={commands} onSave={onSave} onClose={()=>setSourceId(null)}/>}
 {maskNode&&mask&&<ReferenceMaskDialog key={maskNode.id} nodeId={maskNode.id} person={mask.person} commands={commands} onSave={onSave} onClose={()=>setMask(null)}/>}</>;
}

function ReferenceMaskDialog({nodeId,person,commands,onSave,onClose}:{
 nodeId:string;person:boolean;commands:()=>StudioTaskCommands;onSave:(scene:StudioScene)=>Promise<void>;onClose:()=>void;
}) {
 const {t}=useI18n();
 const canvas=useRef<HTMLCanvasElement>(null),original=useRef<HTMLImageElement|null>(null);
 const last=useRef<{x:number;y:number}|null>(null),appliedUrl=useRef('');
 const [url]=useState(()=>studioNodeMedia(commands().read().nodes.find(node=>node.id===nodeId)!).url);
 const [ready,setReady]=useState(false),[dirty,setDirty]=useState(false),[saving,setSaving]=useState(false),[error,setError]=useState<ServiceMessage>();
 const [brush,setBrush]=useState(24);
 const [fitsPreset,setFitsPreset]=useState(false);
 const title=t(person?'canvasMedia.toolbar.personMask':'canvasMedia.toolbar.faceMask');
 const close=()=>{if(!saving)onClose();};
 const dialog=useModalDialog(true,close);
 useEffect(()=>{
  let disposed=false,objectUrl='';
  void (async()=>{
   try {
    const blob=await fetchMediaBlob(url);
    if(disposed)return;
    objectUrl=URL.createObjectURL(blob);
    const image=new Image();
    image.src=objectUrl;await image.decode();
    const surface=canvas.current;
    if(disposed||!surface)return;
    surface.width=image.naturalWidth;surface.height=image.naturalHeight;
    const context=surface.getContext('2d');
    if(!context)throw new Error('浏览器无法打开打码画布');
    context.drawImage(image,0,0);original.current=image;
    setFitsPreset(person&&Math.abs(surface.width/surface.height-16/9)<=0.035);
    setReady(true);
   } catch(cause) {if(!disposed)setError(describeServiceError(cause,'videoSettings.storyboard.maskLoadFailed'));}
  })();
  return ()=>{disposed=true;if(objectUrl)URL.revokeObjectURL(objectUrl);};
 },[url,person]);

 const paint=(event:PointerEvent<HTMLCanvasElement>)=>{
  const surface=event.currentTarget,rect=surface.getBoundingClientRect(),context=surface.getContext('2d');
  if(!context||!rect.width||!rect.height)return;
  const scale=surface.width/rect.width;
  const point={x:(event.clientX-rect.left)*scale,y:(event.clientY-rect.top)*surface.height/rect.height};
  context.strokeStyle=context.fillStyle='#252525';
  context.lineCap='round';context.lineWidth=brush*scale;context.beginPath();
  if(last.current){
   context.moveTo(last.current.x,last.current.y);context.lineTo(point.x,point.y);context.stroke();
  }else{
   context.arc(point.x,point.y,context.lineWidth/2,0,Math.PI*2);context.fill();
  }
  last.current=point;setDirty(true);
 };
 const save=async()=>{
  const surface=canvas.current;
  if(!surface||!dirty||saving)return;
  setSaving(true);setError(undefined);
  try {
   const c=commands();
   const check=(expected:string)=>{
    const scene=c.read(),node=scene.nodes.find(item=>item.id===nodeId);
    if(!node||studioNodeMedia(node).url!==expected||compilerSettings(node).beikeStoryboardActive===false||compilerSettings(node).beikeLayerLocked)
     throw new LocalizedServiceError({key:'videoSettings.storyboard.maskChanged'});
    if(scene.nodes.some(item=>item.isGenerating||compilerSettings(item).textNodeIsAnalyzing))
     throw new LocalizedServiceError({key:'videoSettings.storyboard.maskWait'});
    return {scene,node};
   };
   check(appliedUrl.current||url);
   if(!appliedUrl.current){
    const mime=person?'image/png':'image/jpeg';
    const blob=await new Promise<Blob>((resolve,reject)=>surface.toBlob(result=>result?resolve(result):reject(new Error('无法导出打码图片')),mime,0.95));
    const file=new File([blob],person?'person-reference-masked.png':'storyboard-masked.jpg',{type:mime});
    const next=await uploadStudioFile(file,person?'assets':'canvas-storyboards');
    const {scene,node}=check(url);
    c.update(nodeId,studioNodeTaskId(node),{content:next,imageUrl:next,_contentAssetId:undefined,assetId:undefined,
     settings:{_localCacheAssetId:undefined,_contentAssetId:undefined,_assetId:undefined,_blobUrl:undefined,...(person?{beikePersonMaskedUrl:next}:{})}});
    const linked=new Set(scene.connections.filter(edge=>studioEdgeSources(edge,scene).includes(nodeId)).map(edge=>edge.to));
    for(const analysis of scene.nodes.filter(item=>linked.has(item.id)&&compilerSettings(item).beikeTextResultRequired))
     c.update(analysis.id,studioNodeTaskId(analysis),{settings:{[person?'beikePersonReferenceEditedAt':'beikeStoryboardEditedAt']:Math.max(Date.now(),Number(compilerSettings(analysis)._chatCompletedAt||0)+1)}});
    appliedUrl.current=next;
   }
   await onSave(c.read());onClose();
  }catch(cause){setError(describeServiceError(cause,'videoSettings.storyboard.maskSaveFailed'));}
  finally{setSaving(false);}
 };
 return createPortal(<div className="fixed inset-0 z-[200] grid place-items-center bg-black/70 p-4" onPointerDown={event=>event.stopPropagation()}>
  <section ref={dialog} role="dialog" aria-modal="true" aria-label={title} className="flex max-h-[92dvh] max-w-full flex-col gap-3 rounded-xl bg-zinc-900 p-4 text-sm text-stone-100">
   <h2 className="font-semibold">{title}</h2>
   <p>{t(person?'videoSettings.storyboard.maskPersonHint':'videoSettings.storyboard.maskStoryboardHint')}{' '}{t('videoSettings.storyboard.maskRerun')}</p>
   <div className="flex flex-wrap items-center gap-4">
    {fitsPreset&&<button type="button" disabled={saving||!!appliedUrl.current} onClick={()=>{
     const context=canvas.current?.getContext('2d');
     if(context){paintStudioPersonCardMasks(context);setDirty(true);}
    }}>{t('videoSettings.storyboard.maskFrontSide')}</button>}
    <label className="flex items-center gap-2">{t('videoSettings.storyboard.brush')}<input type="range" className="accent-neutral-700 dark:accent-neutral-300" min={8} max={80} value={brush} onChange={event=>setBrush(Number(event.target.value))}/></label>
    <button type="button" disabled={!dirty||saving||!!appliedUrl.current} onClick={()=>{
     if(original.current)canvas.current?.getContext('2d')?.drawImage(original.current,0,0);
     setDirty(false);
    }}>{t('videoSettings.storyboard.resetMask')}</button>
    <button type="button" disabled={!dirty||saving} onClick={()=>void save()}>{t(saving?'canvasMedia.saving':'videoSettings.storyboard.saveMask')}</button>
    <button type="button" disabled={saving} onClick={close}>{t('common.close')}</button>
   </div>
   {error&&<p role="alert" className="text-red-300">{t(error.key,error.params)}</p>}
   {!ready&&!error&&<p role="status">{t('videoSettings.storyboard.maskLoading')}</p>}
   <div className="min-h-0 overflow-auto">
    <canvas ref={canvas} aria-label={t(person?'videoSettings.storyboard.maskCanvasPerson':'videoSettings.storyboard.maskCanvasStoryboard')} className={ready?'mx-auto block max-h-[68dvh] max-w-full cursor-crosshair touch-none':'hidden'}
     onPointerDown={event=>{if(event.button!==0||saving||appliedUrl.current)return;event.currentTarget.setPointerCapture(event.pointerId);paint(event);}}
     onPointerMove={event=>{if(last.current&&event.currentTarget.hasPointerCapture(event.pointerId))paint(event);}}
     onLostPointerCapture={()=>{last.current=null;}}/>
   </div>
  </section>
 </div>,document.body);
}

function StudioStoryboardDialog({sourceId,commands,onSave,onClose}:{sourceId:string;commands:()=>StudioTaskCommands;onSave:(scene:StudioScene)=>Promise<void>;onClose:()=>void}) {
 const {t}=useI18n();
 const controller=useRef(new AbortController()),modal=useModalDialog(true,onClose);
 const [frames,setFrames]=useState<StudioStoryboardFrame[]>([]),[sheet,setSheet]=useState(''),[busy,setBusy]=useState(false),[status,setStatus]=useState<ServiceMessage>(),[error,setError]=useState<ServiceMessage>();
 const followsStoryboard=commands().read().nodes.some(n=>compilerSettings(n).beikeStoryboardSceneSourceId===sourceId&&compilerSettings(n).beikeOmniReferenceImage===true);
 const [title,setTitle]=useState<string>(),[saved,setSaved]=useState(false);
 const defaultTitle=t('videoSettings.storyboard.defaultSceneName');
 useEffect(()=>{controller.current=new AbortController();return()=>controller.current.abort();},[]);
 const extract=async()=>{
  setBusy(true);setError(undefined);try {
   const scene=commands().read(),source=scene.nodes.find(n=>n.id===sourceId);
   if(!source)throw new LocalizedServiceError({key:'videoSettings.storyboard.sourceRequired'});
   const items=await extractStudioStoryboard(studioNodeMedia(source).url,(n,total)=>setStatus({key:'videoSettings.storyboard.extracting',params:{done:n,total}}),controller.current.signal);
   const image=await studioStoryboardSheet(items);setFrames(items);setSheet(image);setStatus({key:followsStoryboard?'videoSettings.storyboard.ready':'videoSettings.storyboard.pick'});
  }catch(e){setError(describeServiceError(e,'canvasMedia.toolbar.extractFailed'));}finally{setBusy(false);}
 };
 const choose=async(item:StudioStoryboardFrame)=>{
  setBusy(true);setError(undefined);try {
   const c=commands(),scene=c.read(),target=scene.nodes.find(n=>n.id.endsWith('-keyframe')&&compilerSettings(n).beikeOmniReferenceImage);
   if(!target)throw new LocalizedServiceError({key:'videoSettings.storyboard.targetRequired'});
   if(scene.nodes.some(n=>n.isGenerating||compilerSettings(n).textNodeIsAnalyzing))throw new LocalizedServiceError({key:'videoSettings.storyboard.targetWait'});
   const url=await uploadStudioFile(new File([dataUrlToBlob(item.dataUrl)],'source-scene-frame.jpg',{type:'image/jpeg'}),'canvas-scenes',controller.current.signal);
   const prompt=`以本次提供的原片${item.time}秒抽帧为场景与摄影依据，制作一个相似风格的真实无人空场景。移除原片人物、人体、猫等可移动主体及原服装，不复制字幕水印；根据可见墙面、门窗、家具和地面连续性合理补全遮挡区域，不声称还原了不可见区域。保持原片可辨的空间布局、机位、透视、日光方向、阴影边界、明暗反差和色彩质感，不改成均匀棚拍。保留目标人物可站立、坐下或蹲下的空间，后续整合以此图为场景依据，不混入旧白墙或商品红背景。单张完整写实场景，不拼图。`;
   c.update(target.id,undefined,{settings:{beikeSceneFrameUrl:url,beikeSceneFrameTime:item.time,beikeSceneSourceMode:'original-frame',beikeSavedSceneAssetId:undefined,beikeSceneFramePrompt:prompt}});
   const analysis=scene.nodes.find(n=>n.id.endsWith('-analysis'));
   if(analysis){const s=compilerSettings(analysis),base=String(s.textNodeDraftPrompt||analysis.prompt||'').replace(/\n【场景来源选择】[\s\S]*?【场景来源选择结束】/g,'');c.update(analysis.id,undefined,{prompt:base,settings:{textNodeDraftPrompt:base+`\n【场景来源选择】目标场景改为原片${item.time}秒抽帧重建的真实场景，保留原片对应空间与光影；旧上传背景仅作备用，不作为目标依据。先按此场景重做分析，不沿用旧白墙描述。【场景来源选择结束】`}});}
   await onSave(c.read());setSaved(false);setStatus({key:'videoSettings.storyboard.selected',params:{time:item.time}});
  }catch(e){setError(describeServiceError(e,'videoSettings.storyboard.selectFailed'));}finally{setBusy(false);}
 };
 const saveAsset=async()=>{
  setBusy(true);setError(undefined);try {
   const c=commands(),node=c.read().nodes.find(n=>compilerSettings(n).beikeReferencePreparationRole==='scene'||compilerSettings(n).beikeSceneSourceMode==='retained-reference');
   if(!node||node.isGenerating)throw new LocalizedServiceError({key:'videoSettings.storyboard.sceneRequired'});
   if(compilerSettings(node).beikeSavedSceneAssetId){setSaved(true);setStatus({key:'videoSettings.storyboard.saved'});return;}
   const archived=compilerSettings(node).beikeRetiredReferenceNodes,sceneRecord=Array.isArray(archived)?archived.find(item=>item&&typeof item==='object'&&(item.settings as Record<string,unknown>|undefined)?.beikeReferencePreparationRole==='scene'):undefined;
   const scenePrompt=String(sceneRecord?.prompt||compilerSettings(node).beikeSceneFramePrompt||(compilerSettings(node).beikeReferencePreparationRole==='scene'?node.prompt:'')||'已确认的独立场景参考');
   const source=String(compilerSettings(node).beikeSceneSourceMode==='retained-reference'?compilerSettings(node).beikeSceneFrameUrl:studioNodeMedia(node).url);if(!source)throw new LocalizedServiceError({key:'videoSettings.storyboard.sceneRequired'});
   const blob=await fetchMediaBlob(source),url=await uploadStudioFile(new File([blob],'approved-scene.jpg',{type:blob.type||'image/jpeg'}),'scene-assets',controller.current.signal);
   const response=await apiFetch('/api/catalog/assets/library',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({assetType:'scene',data:{title:title?.trim()||defaultTitle,description:'用户确认的独立真实场景。\n'+scenePrompt,coverUrl:url,sourceImages:[url],reversePrompt:scenePrompt,provenance:'canvas',tags:['原片场景','已确认']}})});
   const data=await response.json();if(!response.ok)throw Object.assign(new Error('Scene save failed'),{status:response.status,error:data.error,code:data.code});
   const id=data.item?.id;if(!id)throw new LocalizedServiceError({key:'videoSettings.storyboard.receiptMissing'});
   invalidateGlobalAssetCache();c.update(node.id,undefined,{settings:{beikeSavedSceneAssetId:id}});await onSave(c.read());setSaved(true);setStatus({key:'videoSettings.storyboard.saved'});
  }catch(e){setError(describeServiceError(e,'videoSettings.storyboard.saveFailed'));}finally{setBusy(false);}
 };
 return createPortal(
  <div className="fixed inset-0 z-[200] grid place-items-center bg-black/70 p-4" onPointerDown={e=>e.stopPropagation()}>
   <section ref={modal} role="dialog" aria-modal="true" aria-label={t('videoSettings.storyboard.title')} className="max-h-[75dvh] w-full max-w-2xl overflow-y-auto rounded-xl bg-zinc-900 p-5 text-stone-100">
    <h2>{t('videoSettings.storyboard.title')}</h2>
    <p className="my-3 text-sm">{t('videoSettings.storyboard.description')}{' '}{t(followsStoryboard?'videoSettings.storyboard.follows':'videoSettings.storyboard.chosenRoute')}</p>
    <div className="flex gap-3">
     <button disabled={busy} onClick={()=>void extract()}>{t('videoSettings.storyboard.extract')}</button>
     <button disabled={!sheet||busy} onClick={()=>void saveToDownloadDir('原片分镜图.jpg',dataUrlToBlob(sheet))}>{t('videoSettings.storyboard.download')}</button>
     <button onClick={onClose}>{t('common.close')}</button>
    </div>
    {status&&<p className="my-3" role="status">{t(status.key,status.params)}</p>}
    {error&&<p role="alert" className="my-3 text-red-300">{t(error.key,error.params)}</p>}
    <div className="grid max-h-[40dvh] grid-cols-4 gap-2 overflow-y-auto">
     {frames.map(item=>{
      const thumbnail=<img src={item.dataUrl} alt={t('videoSettings.storyboard.frame',{time:item.time})} className="max-h-28 w-full object-contain"/>;
      return followsStoryboard
       ? <div key={item.time}>{thumbnail}<span>{item.time}s</span></div>
       : <button key={item.time} disabled={busy} onClick={()=>void choose(item)} aria-label={t('videoSettings.storyboard.useFrame',{time:item.time})}>
          {thumbnail}<span>{item.time}s · {t('videoSettings.storyboard.useAsScene')}</span>
         </button>;
     })}
    </div>
    {!followsStoryboard&&<div className="mt-4 flex gap-3">
     <input aria-label={t('videoSettings.storyboard.assetName')} value={title ?? defaultTitle} onChange={e=>setTitle(e.target.value)} className="bg-zinc-800 p-2"/>
     <button disabled={busy||saved} onClick={()=>void saveAsset()}>{t(saved?'videoSettings.storyboard.saved':'videoSettings.storyboard.save')}</button>
    </div>}
   </section>
  </div>,
  document.body,
 );
}
