import { studioChannels } from '@client/features/canvas/application/studioGeneration';
import { apiRequest } from '@client/shared/api/apiRequest';
import { describeServiceError,LocalizedServiceError } from '@client/shared/i18n/serviceError';
import { resolveStudioInputs } from "./studioConnections";
import { studioEdgeSources, studioNodeKind, studioNodeLabel, studioNodeMedia } from "../model/studioConnections";
import { findStudioTask,type StudioTaskCommands } from './studioTaskState';
import type { StudioScene } from "../model/types";
import { w3CopyAnalysisPrompt } from "../model/videoWorkflowPrompts";

type Node=StudioScene['nodes'][number];
const w3Settings=(node:Node)=>node.settings as Record<string,unknown>||{};

export function w3PendingDelivery(node:Node):boolean {
  const settings=w3Settings(node);
  return settings.beikeVideoWorkflow==='w3-copy'&&!settings.beikeSilentDelivery
    &&!node.isGenerating&&!node.beikeTaskStopped&&!node.errorMsg
    &&typeof node.beikeLastTaskId==='string'&&Boolean(node.beikeLastTaskId&&studioNodeMedia(node).url);
}

export function w3CopyRunPlan(scene:StudioScene) {
  const videos=scene.nodes.filter(n=>w3Settings(n).beikeVideoWorkflow==='w3-copy');
  if(videos.length!==1)throw new LocalizedServiceError({ key: 'canvasNodes.w3Run.singleVideo' });
  const incoming=(node:Node)=>[...new Set(scene.connections.filter(e=>e.to===node.id&&(!e.inputType||e.inputType==='default')).flatMap(e=>studioEdgeSources(e,scene)))].map(id=>{
    const source=scene.nodes.find(n=>n.id===id);
    if(!source)throw new LocalizedServiceError({ key: 'canvasNodes.w3Run.missingNode' });
    return source;
  });
  const video=videos[0],sources=incoming(video);
  const analysis=sources.find(n=>n.type==='text-node'&&w3Settings(n).beikeTextResultRequired);
  const keyframe=sources.find(n=>n.type==='gen-image'&&w3Settings(n).beikeStoryboardKeyframe);
  if(sources.length!==2||!analysis||!keyframe)throw new LocalizedServiceError({ key: 'canvasNodes.w3Run.videoInputs' });
  const imageInputs=incoming(keyframe),pictures=imageInputs.filter(n=>studioNodeKind(n)==='image');
  const analysisInputs=incoming(analysis),originals=analysisInputs.filter(n=>studioNodeKind(n)==='video');
  const analysisPictures=analysisInputs.filter(n=>studioNodeKind(n)==='image');
  if(pictures.length!==3||pictures.some(n=>n.type!=='input-image')||!imageInputs.some(n=>n.id===analysis.id)
    ||imageInputs.some(n=>!['image','text'].includes(studioNodeKind(n)||''))
    ||originals.length!==1||originals[0].type!=='input-image'||analysisPictures.length!==3
    ||analysisPictures.some(n=>!pictures.some(p=>p.id===n.id)))throw new LocalizedServiceError({ key: 'canvasNodes.w3Run.requiredInputs' });
  return {video,analysis,keyframe,inputs:[originals[0],...pictures],notes:analysisInputs.filter(n=>studioNodeKind(n)==='text')};
}

export function preflightW3Copy(scene:StudioScene) {
  const plan=w3CopyRunPlan(scene);
  for(const node of scene.nodes)if(node.isGenerating||w3Settings(node).isGenerating||w3Settings(node).textNodeIsAnalyzing)
    throw new LocalizedServiceError({ key: 'canvasNodes.w3Run.canvasBusy' });
  for (const node of plan.inputs) {
    if (!studioNodeMedia(node).url || node.missingMedia) {
      throw new LocalizedServiceError({ key: 'canvasNodes.w3Run.missingInput', params: { name: studioNodeLabel(node) } });
    }
  }
  const {beikeVideoMode, resolution, duration}=w3Settings(plan.video);
  if((beikeVideoMode||'first_frame')!=='first_frame'||(resolution||'768P')!=='768P'||(duration||'15s')!=='15s')
    throw new LocalizedServiceError({ key: 'canvasNodes.w3Run.videoSettings' });
  resolveStudioInputs(scene,plan.analysis.id);
  return plan;
}

/** Ignore generated results and viewport movement; changing inputs, prompts or wiring stops the remaining steps. */
export function w3CopyInputKey(scene:StudioScene) {
  const plan=w3CopyRunPlan(scene),critical=new Set([plan.analysis.id,plan.keyframe.id,plan.video.id]);
  return JSON.stringify({
    inputs:plan.inputs.map(n=>{const m=studioNodeMedia(n);return [n.id,m.assetId||m.url];}),
    notes:plan.notes.map(n=>[n.id,w3Settings(n).text||n.content||n.prompt]),
    analysis:[w3Settings(plan.analysis).textNodeDraftPrompt,w3Settings(plan.analysis).textNodeChatModel],
    image:[plan.keyframe.prompt,w3Settings(plan.keyframe).model,w3Settings(plan.keyframe).ratio,w3Settings(plan.keyframe).gptImageQuality],
    video:[plan.video.prompt,w3Settings(plan.video).model,w3Settings(plan.video).beikeVideoMode,w3Settings(plan.video).resolution,w3Settings(plan.video).duration,w3Settings(plan.video).beikeVideoAudio,w3Settings(plan.video).beikeOptimizePrompt],
    edges:scene.connections.filter(e=>critical.has(e.to)).map(e=>[e.to,studioEdgeSources(e,scene),e.inputType||'default']),
  });
}

/** Sends only the completed task receipt to the local media processor. */
export async function finishW3CopyVideo(node:StudioScene['nodes'][number],signal:AbortSignal):Promise<string> {
  const task=findStudioTask(String(node.beikeLastTaskId||''));
  if(!task?.taskId||task.status!=='SUCCESS')throw new LocalizedServiceError({ key: 'canvasNodes.w3Run.missingReceipt' });
  signal.throwIfAborted();
  const response=await apiRequest('POST','/api/generate/video/silent',{signal,headers:{'Content-Type':'application/json'},body:JSON.stringify({taskId:task.taskId,recordId:task.dbId})});
  const data:unknown=await response.json().catch(()=>null);
  signal.throwIfAborted();
  const result=data as {success?:boolean;url?:unknown;durationSec?:number;hasAudio?:boolean;error?:string}|null;
  if(!response.ok||!result?.success||typeof result.url!=='string'||!result.url.startsWith('/storage/')||result.durationSec!==15||result.hasAudio!==false)
    throw new LocalizedServiceError(describeServiceError({ status: response.status, error: result?.error }, 'canvasNodes.w3Run.silentFailed'));
  return new URL(result.url,window.location.origin).href;
}

export type W3CopyStage='preflight'|'analysis'|'keyframe'|'video'|'delivery'|'complete';
export interface W3CopyRunHost {
  commands:()=>StudioTaskCommands;
  save:(scene:StudioScene)=>Promise<void>;
  stopTask:(taskId:string)=>void;
  finishVideo:(node:StudioScene['nodes'][number],signal:AbortSignal)=>Promise<string>;
}

/** Each click produces new upstream results; old completed versions cannot satisfy this run. */
export function createW3CopyRunner(host:W3CopyRunHost) {
  let controller:AbortController|undefined;
  let currentNode:string|undefined;
  let pendingSave: { nodeId: string; taskId: string } | undefined;
  const deliver=async(video:Node,signal:AbortSignal,report:(stage:W3CopyStage)=>void,assertCurrent:()=>void)=>{
    const commands=host.commands(),taskId=String(video.beikeLastTaskId);
    report('delivery');
    const url=await host.finishVideo(video,signal);assertCurrent();
    const current=commands.read().nodes.find(node=>node.id===video.id);
    if(!current||current.beikeLastTaskId!==taskId||!w3PendingDelivery(current))throw new LocalizedServiceError({ key: 'canvasNodes.w3Run.taskChanged' });
    if(!url)throw new LocalizedServiceError({ key: 'canvasNodes.w3Run.silentFailed' });
    const versions=w3Settings(current).generationVersions as Array<Record<string,unknown>>|undefined;
    const index=versions?.findIndex(version=>version.id===taskId)??-1;
    const version=index>=0?versions?.[index]:undefined;
    const raw=String(version?.originalUrl||version?.content||studioNodeMedia(current).url);
    const generatedImages=[{fullUrl:url}];
    commands.update(video.id,taskId,{
      content:url,videoUrl:url,videoPosterUrl:undefined,generatedImages,
      settings:{generatedImages,videoPosterUrl:undefined,beikeRawVideoUrl:raw,beikeSilentDelivery:true,
        ...(version&&versions?{
          activeGenerationVersionIndex:index,
          generationVersions:versions.map((item,i)=>i===index?{...item,content:url,originalUrl:url,generatedImages,thumbnailUrl:'',beikeRawVideoUrl:raw}:item),
        }:{})},
    });
    pendingSave = { nodeId: video.id, taskId };
    await host.save(commands.read());
    pendingSave = undefined;
    assertCurrent();
    report('complete');
  };
  const cancel=()=>{
    if(!controller)return;
    controller?.abort();
    const commands=host.commands(),node=commands.read().nodes.find(n=>n.id===currentNode);
    if(node?.isGenerating&&typeof node.beikeTaskId==='string'){
      host.stopTask(node.beikeTaskId);commands.stop(node.id,node.beikeTaskId);
    }
  };
  return {cancel,async finish(report:(stage:W3CopyStage)=>void) {
    if(controller)throw new LocalizedServiceError({ key: 'canvasNodes.w3Run.busy' });
    const active=new AbortController();controller=active;
    try{
      const scene = host.commands().read();
      if (pendingSave) {
        const { nodeId, taskId } = pendingSave;
        const node = scene.nodes.find(item => item.id === nodeId);
        if (node?.beikeLastTaskId === taskId && w3Settings(node).beikeSilentDelivery === true) {
          report('delivery');
          await host.save(scene);
          pendingSave = undefined;
          active.signal.throwIfAborted();
          report('complete');
          return;
        }
        pendingSave = undefined;
      }
      const videos=scene.nodes.filter(w3PendingDelivery);
      if(videos.length!==1)throw new LocalizedServiceError({ key: 'canvasNodes.w3Run.singlePendingVideo' });
      await deliver(videos[0],active.signal,report,()=>active.signal.throwIfAborted());
    }finally{if(controller===active)controller=undefined;}
  },async run(report:(stage:W3CopyStage)=>void) {
    if (pendingSave) throw new LocalizedServiceError({ key: 'canvasNodes.w3Run.savePending' });
    if(controller)throw new LocalizedServiceError({ key: 'canvasNodes.w3Run.busy' });
    const active=new AbortController();controller=active;
    try {
      report('preflight');
      const commands=host.commands(),plan=preflightW3Copy(commands.read());
      if(!studioChannels().some(channel=>channel.kind==='video'&&channel.metasoH3))
        throw new LocalizedServiceError({ key: 'canvasNodes.w3Run.channelRequired' });
      if(!commands.runText)throw new LocalizedServiceError({ key: 'canvasNodes.promptNode.unavailable' });
      const update=(id:string,patch:Partial<StudioScene['nodes'][number]>)=>{
        const node=commands.read().nodes.find(n=>n.id===id);
        const expected=node?.beikeTaskId||node?.beikeLastTaskId;
        commands.update(id,typeof expected==='string'?expected:undefined,patch);
      };
      const instruction=String(w3Settings(plan.analysis).textNodeDraftPrompt||w3CopyAnalysisPrompt);
      update(plan.analysis.id,{prompt:instruction,content:'',errorMsg:undefined,settings:{text:'',textNodeDisplayText:undefined,aiGenerated:true,textNodeDraftPrompt:instruction,beikeTextRunError:undefined,_chatCompletedAt:undefined,_executeTrigger:undefined,textNodeIsAnalyzing:false}});
      const key=w3CopyInputKey(commands.read());
      const assertCurrent=()=>{
        active.signal.throwIfAborted();
        if(w3CopyInputKey(commands.read())!==key)throw new LocalizedServiceError({ key: 'canvasNodes.w3Run.inputsChanged' });
      };
      await host.save(commands.read());assertCurrent();
      currentNode=plan.analysis.id;report('analysis');
      await commands.runText(plan.analysis.id,active.signal);assertCurrent();
      const script=resolveStudioInputs(commands.read(),plan.keyframe.id);
      const analyzed=commands.read().nodes.find(n=>n.id===plan.analysis.id)!;
      const text=String(w3Settings(analyzed).textNodeDisplayText||w3Settings(analyzed).text||analyzed.content||'');
      if(script.duration!==15||script.audio!==false||[...text.matchAll(/【视频片段\s+\d+｜/g)].length!==1)
        throw new LocalizedServiceError({ key: 'canvasNodes.w3Run.scriptFormat' });
      await host.save(commands.read());assertCurrent();
      for(const [stage,id] of [['keyframe',plan.keyframe.id],['video',plan.video.id]] as const) {
        assertCurrent();
        const inputs=resolveStudioInputs(commands.read(),id);
        if(inputs.duration!==15||inputs.audio!==false)throw new LocalizedServiceError({ key: 'canvasNodes.w3Run.scriptFormat' });
        if(stage==='video'&&(inputs.refs.length!==1||inputs.refs[0].nodeId!==plan.keyframe.id||inputs.refs[0].type!=='image'))throw new LocalizedServiceError({ key: 'canvasNodes.w3Run.firstFrameRequired' });
        const before=commands.read().nodes.find(n=>n.id===id)?.beikeLastTaskId;
        currentNode=id;report(stage);
        const succeeded=await commands.run(id,active.signal);assertCurrent();
        const result=commands.read().nodes.find(n=>n.id===id);
        if(!succeeded||!result||result.isGenerating||result.errorMsg||!result.beikeLastTaskId||result.beikeLastTaskId===before||!studioNodeMedia(result).url)
          throw new LocalizedServiceError(describeServiceError(result?.errorMsg, stage === 'keyframe'
            ? 'canvasNodes.w3Run.keyframeFailed'
            : 'canvasNodes.w3Run.videoFailed'));
        await host.save(commands.read());assertCurrent();
      }
      const video=commands.read().nodes.find(node=>node.id===plan.video.id);
      if(!video||!w3PendingDelivery(video))throw new LocalizedServiceError({ key: 'canvasNodes.w3Run.deliveryRequiresVideo' });
      await deliver(video,active.signal,report,assertCurrent);
    } finally {if(controller===active){controller=undefined;currentNode=undefined;}}
  }};
}
