import { studioChannels } from '@client/features/canvas/application/studioGeneration';
import type { VideoPromptOptimization } from '@client/shared/agent/videoPromptOptimizer';
import { videoPromptOutput } from '@client/shared/agent/videoPromptOutput';
import { getGatewayClientBaseUrl } from '@client/shared/api/gatewayClient';
import { t } from '@client/shared/i18n';
import { videoModeText } from '@client/shared/i18n/videoModeText';
import { videoPromptSkill,type VideoPromptInput } from '@shared/domain/assistant/skills/videoPromptSkills';
import { veoExtensionKind } from '@shared/domain/media/veoChannels';
import { getVideoModelById,resolveVideoResolution } from '@shared/domain/media/video';
import { resolveVideoDuration,resolveVideoMode,videoDurationFollowsSource,videoDurationOptions,videoModes,videoRatioLocked,videoRatioOptions,videoResolutionOptions } from '@shared/domain/media/videoCapabilities';
import { isMetasoH3 } from '@shared/domain/media/videoChannels';
import { compilerSettings, inheritStudioCompiler, mirrorStudioCompilerConnections, studioCompilerKey, studioCompilerKeyMatches, studioCompilerSource } from "../model/studioConnections";
import { resolveStudioInputs, stripVideoPromptRoles, studioVideoPromptRoles } from "./studioConnections";
import type { StudioTaskCommands } from './studioTaskState';
import type { StudioScene } from "../model/types";

export { compilerSettings,inheritStudioCompiler,mirrorStudioCompilerConnections,stripVideoPromptRoles,studioCompilerKey,studioCompilerKeyMatches,studioCompilerSource,studioVideoPromptRoles };

/** Use the host catalog for channel IDs; vendor predicates in the renderer cannot identify them. */
export function studioVideoSettings(node:StudioScene['nodes'][number],scene?:StudioScene) {
  let inherited:ReturnType<typeof studioCompilerSource>;
  if(scene && node.type==='gen-video')try {
    inherited=studioCompilerSource(scene,node.id);
    if(inherited)node=inheritStudioCompiler(node,scene);
  }catch { /* Keep the controls available to inspect or repair an invalid connection. */ }
  const settings=node.settings as Record<string,unknown> || {};
  if(node.type!=='gen-video' || settings.beikeOperation)return;
  const channel=studioChannels().find(item=>item.kind==='video'&&(item.id===settings.model||item.route===settings.model));
  if(!channel)return;
  const model=channel.modelId,baseUrl=getGatewayClientBaseUrl(channel.route);
  const profile=getVideoModelById(model,baseUrl);
  if(!profile)return;
  let refs:Array<{type:string}>=[];
  let scriptAudio:boolean|undefined,scriptDuration:number|undefined;
  try {if(scene){const inputs=resolveStudioInputs({...scene,nodes:scene.nodes.map(item=>item.id===node.id?node:item)},node.id);refs=inputs.refs;scriptAudio=inputs.audio;scriptDuration=inputs.duration;}}catch { /* Submission reports missing inputs. */ }
  const modes=videoModes(model,baseUrl);
  const preferred=typeof settings.beikeVideoMode==='string'?settings.beikeVideoMode:settings.beikeVideoWorkflow==='w3-copy'?'first_frame':'auto';
  const selected=preferred==='auto'||modes.some(item=>item.id===preferred)?preferred:'auto';
  const copy=settings.beikeVideoWorkflow==='w3-copy' && selected==='first_frame' && isMetasoH3(model,baseUrl);
  const imageCount=refs.filter(item=>item.type==='image').length,videoCount=refs.filter(item=>item.type==='video').length;
  const automatic=resolveVideoMode(model,refs.some(item=>item.type==='audio')?'omni':undefined,imageCount,videoCount,baseUrl);
  const mode=selected==='auto'?automatic:resolveVideoMode(model,selected,imageCount,videoCount,baseUrl);
  const resolutions=videoResolutionOptions(model,mode,baseUrl) || profile.supportedResolutions;
  const resolution=resolveVideoResolution(copy?'768P':String(settings.resolution || resolutions[0]),resolutions);
  const durations=videoDurationOptions(model,resolution,mode,baseUrl);
  const requested=(inherited||settings.beikeScriptOnly===true)&&scriptDuration!==undefined?scriptDuration:parseFloat(String(settings.duration || '5s'));
  const duration=resolveVideoDuration(model,durations,requested);
  const locked=videoRatioLocked(model,mode,baseUrl),ratios=videoRatioOptions(model,mode,baseUrl);
  const ratio=String(settings.ratio || 'adaptive').replace(/^Auto$/i,'adaptive');
  const aspect=locked?'adaptive':ratios.includes(ratio)?ratio:ratios[0];
  const options=modes.map(item=>videoModeText(item,t));
  const automaticLabel=options.find(item=>item.id===automatic)?.label ?? t('videoSettings.modes.omni');
  const extension=veoExtensionKind(model,mode,baseUrl);
  return {
    inheritedFrom:inherited?.id,
    confirmedAudio:inherited?scriptAudio:undefined,
    beikeModeOptions:[{value:'auto',label:t('videoSettings.autoMode',{mode:automaticLabel})},...options.map(item=>({value:item.id,label:item.label}))],
    beikeSelectedMode:selected,modeLayout:'pills',showGenMode:modes.length>1,
    ratioOptions:ratios.map(item=>item==='adaptive'?'Auto':item),selectedRatio:aspect==='adaptive'?'Auto':aspect,
    showRatioSection:mode!=='motion_control' && ratios.length>1,showResolutionSection:resolutions.length>1,showDurationSection:durations.length>1 && !videoDurationFollowsSource(model,mode),
    videoEditLocksAdaptive:locked,ratioHint:locked?t('canvasNodes.video.follow'):undefined,
    resolutionOptions:resolutions,selectedResolution:resolution,resolutionField:'resolution',
    durationHint:extension ? t(`videoSettings.${extension}Duration`) : undefined,
    durationOptions:durations.map(value=>`${value}s`),selectedDuration:`${duration}s`,
    showAudio:!copy && profile.audioSupport==='controllable',audioEnabled:settings.beikeScriptOnly===true?scriptAudio ?? false:typeof settings.beikeVideoAudio==='boolean'?settings.beikeVideoAudio:scriptAudio ?? true,audioField:'beikeVideoAudio',
  };
}

/** A failed durable save retains the editable draft, but never authorizes downstream submission. */
export async function saveStudioCompilerApproval({commands,nodeId,key,input,optimization,edited,save}:{
 commands:StudioTaskCommands;nodeId:string;key:string;input:VideoPromptInput;optimization:VideoPromptOptimization;edited:string;save:(scene:StudioScene)=>Promise<void>;
}) {
 const assertCurrent=()=>{
  const scene=commands.read(),node=scene.nodes.find(n=>n.id===nodeId);
  if(!node||studioCompilerKey(node,resolveStudioInputs(scene,nodeId))!==key)throw new Error('上游或配置已修改，请重新优化');
 };
 assertCurrent();
 const text=videoPromptOutput(edited,input);
 commands.update(nodeId,undefined,{content:text,errorMsg:'',beikePromptOptimization:{...optimization,draft:edited,submitted:text},settings:{text,error:undefined,beikeCompilerApproved:text,beikeCompilerInputKey:key,textNodeDisplayText:text}});
 try {await save(commands.read());assertCurrent();}
 catch(error) {
  const node=commands.read().nodes.find(n=>n.id===nodeId),settings=node&&compilerSettings(node);
  if(settings?.beikeCompilerApproved===text&&settings.beikeCompilerInputKey===key)commands.update(nodeId,undefined,{settings:{beikeCompilerApproved:undefined,beikeCompilerInputKey:undefined}});
  throw error;
 }
}

export type StudioCompilerPreview={value:VideoPromptOptimization;key:string;input:VideoPromptInput};

function draftKey(node:StudioScene['nodes'][number],inputs:ReturnType<typeof resolveStudioInputs>) {
 return studioCompilerKey(node,{...inputs,refs:inputs.refs.map(ref=>ref.assetId&&/^(blob:|local-asset:)/.test(ref.url)?{...ref,url:`local-asset://${encodeURIComponent(ref.assetId)}`}:ref)});
}

/** A draft is reusable only for the exact scene inputs and current model Skill. */
export function restoreStudioCompilerDraft(scene:StudioScene,nodeId:string):StudioCompilerPreview|undefined {
 const node=scene.nodes.find(n=>n.id===nodeId);
 if(!node||compilerSettings(node).beikeCompilerApproved)return;
 const value=node.beikePromptOptimization as VideoPromptOptimization|undefined;
 const binding=node.beikeCompilerReview as Omit<StudioCompilerPreview,'value'>|undefined;
 if(!value?.compiler||typeof value.optimized!=='string'||!binding?.input||typeof binding.key!=='string')return;
 const skill=videoPromptSkill(binding.input.model,binding.input.mode);
 if(!skill||value.skillId!==skill.id||value.revision!==skill.source?.revision||value.videoModel!==binding.input.model||value.videoMode!==binding.input.mode)return;
 try {
  const inputs=resolveStudioInputs(scene,nodeId);
  if(draftKey(node,inputs)!==binding.key)return;
  return {...binding,key:studioCompilerKey(node,inputs),value:{...value,submitted:undefined}};
 }catch{return;}
}

export async function saveStudioCompilerDraft(commands:StudioTaskCommands,nodeId:string,preview:StudioCompilerPreview,draft:string,save:(scene:StudioScene)=>Promise<void>) {
 const scene=commands.read(),node=scene.nodes.find(n=>n.id===nodeId);
 if(!node||studioCompilerKey(node,resolveStudioInputs(scene,nodeId))!==preview.key)throw new Error('上游或配置已修改，请重新优化');
 commands.update(nodeId,undefined,{errorMsg:'',settings:{error:undefined},...(preview.value.operationId?{beikePromptRecoveryRequired:false}:{}),beikePromptOptimization:{...preview.value,draft,submitted:undefined},beikeCompilerReview:{key:draftKey(node,resolveStudioInputs(scene,nodeId)),input:preview.input}});
 try{await save(commands.read());}catch(error){if(preview.value.operationId)commands.update(nodeId,undefined,{beikePromptRecoveryRequired:true});throw error;}
}

/** Upgrade old compiler graphs once; no media or existing outputs are removed. */
export function studioCompilerSelectionPrompt(prompt:string,segment:string) {
 if(!/^\d+$/.test(segment.trim())||Number(segment)<=0)throw new Error('请选择有效的分镜片段编号');
 const marker=`【使用片段：${segment.trim().padStart(2,'0')}】`;
 return `${marker}\n${prompt.replace(/【使用片段[：:]\s*\d+】/g,'').trim()}`;
}

/** Read the selected storyboard duration without letting stale node defaults override it. */
export function studioCompilerSelectionDuration(scene:StudioScene,nodeId:string,segment:string):string|undefined {
 const nodes=scene.nodes.map(node=>node.id===nodeId?{...node,prompt:studioCompilerSelectionPrompt(String(node.prompt||''),segment),settings:{...compilerSettings(node),duration:undefined}}:node);
 try {
  const duration=resolveStudioInputs({...scene,nodes},nodeId).duration;
  return duration?`${duration}s`:undefined;
 }catch{return undefined;}
}

export function studioCompilerParameters(node:StudioScene['nodes'][number],scene?:StudioScene) {
 const settings=compilerSettings(node);
 const storedDuration=String(settings.duration??'');
 const duration=settings.beikeCompilerDurationEdited===true
  ? /^\d+$/.test(storedDuration)?`${storedDuration}s`:storedDuration : (scene&&settings.beikeScriptOnly===true&&studioCompilerSelectionDuration(scene,node.id,String(node.prompt||'').match(/【使用片段[：:]\s*(\d+)】/)?.[1]||'01'))||String(settings.duration||(settings.beikeScriptOnly===false?'5s':'15s'));
 const config=studioVideoSettings({...node,type:'gen-video',settings:{...settings,duration}});
 return {duration:settings.beikeScriptOnly===false&&settings.beikeCompilerDurationEdited!==true?config?.selectedDuration||duration:duration,resolution:config?.selectedResolution||String(settings.resolution||'480P'),resolutions:config?.resolutionOptions||[],
  audio:typeof settings.beikeVideoAudio==='boolean'?String(settings.beikeVideoAudio):'script'};
}

/** A skill selection carries its exact video route, so optimization and generation stay paired. */
export function studioCompilerSkills() {
 return studioChannels().flatMap(channel=>{
  if(channel.kind!=='video'||!videoModes(channel.modelId,getGatewayClientBaseUrl(channel.route)).some(mode=>mode.id==='omni'))return [];
  const skill=videoPromptSkill(channel.modelId,'omni');
  if(!skill)return [];
  const skillName=skill.displayName||skill.name;
  return [{...channel,skillName,label:`${skillName} · ${channel.name}`}];
 });
}
