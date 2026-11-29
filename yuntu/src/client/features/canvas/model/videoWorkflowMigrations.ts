import { t as translate,type Translator } from '@client/shared/i18n';
import type { CanvasProject,StudioScene } from '@client/features/canvas/model/types';
import {
depthCopyVideoPrompt,
legacyDepthCopyVideoPrompt,
legacyScriptVideoPrompt,
legacyVideoCopyAnalysisPrompt,
legacyVideoCopyKeyframePrompt,
previousAssetAnalysisPrompt,
previousAssetKeyframePrompt,
previousDepthCopyVideoPrompt,
previousDurationAnalysisPrompt,
previousVideoCopyAnalysisPrompt,
previousVideoCopyKeyframePrompt,
unstyledDepthCopyVideoPrompt,
unstyledVideoCopyAnalysisPrompt,
unstyledVideoCopyKeyframePrompt,
videoCopyAnalysisPrompt,
videoCopyKeyframePrompt,
} from '@client/features/canvas/model/videoWorkflowPrompts';

const settings=(n:StudioScene['nodes'][number])=>n.settings as Record<string,unknown>||{};

export function videoWorkflowKind(scene?:StudioScene) {
 if(scene?.nodes.some(n=>settings(n).beikeVideoWorkflow==='w3-copy'))return 'w3-copy';
 if(scene?.nodes.some(n=>settings(n).beikeVideoWorkflow==='depth-copy'))return 'depth-copy';
 if(scene?.nodes.some(n=>settings(n).beikeOperation==='depth-video')&&scene.nodes.some(n=>settings(n).beikeOperation==='compose-original'))return 'depth-copy';
}

const copyUploadSlots = {
 source: { kind: 'video', label: 'canvasMedia.sourceSlot' },
 product: { kind: 'image', label: 'canvasMedia.productSlot' },
 person: { kind: 'image', label: 'canvasMedia.personSlot', hideRoleLabel: true },
 background: { kind: 'image', label: 'canvasMedia.backgroundSlot' },
} as const;

export function canvasWorkflowUploadSlot(project: CanvasProject | undefined, nodeId: string) {
 if (!project) return;
 const role = nodeId.slice(nodeId.lastIndexOf('-') + 1);
 if (project.nativeCommerce) {
  if (role === 'product') return { kind: 'image', label: project.nativeCommerce.kind === 'poster' ? 'canvasMedia.productAssetSlot' : 'canvasMedia.productReferenceSlot' } as const;
  if (role === 'reference' && project.nativeCommerce.kind === 'poster') return { kind: 'image', label: 'canvasMedia.coverStyleSlot' } as const;
 }
 const workflow = videoWorkflowKind(project.studioScene);
 if ((workflow || project.studioScene?.nodes.some(node => settings(node).beikeStoryboardSceneSourceId)) && Object.hasOwn(copyUploadSlots, role)) {
  return copyUploadSlots[role as keyof typeof copyUploadSlots];
 }
}

export function canvasWorkflowUploadAccept(slot: ReturnType<typeof canvasWorkflowUploadSlot>) {
 if (slot?.kind === 'image') return 'image/*';
 if (slot?.kind === 'video') return 'video/*,.mkv,.avi,.flv';
 return 'image/*,video/*,audio/*,.mkv,.avi,.flv,.opus';
}

export function canvasWorkflowUploadError(slot: ReturnType<typeof canvasWorkflowUploadSlot>, kind: string | undefined, t: Translator = translate) {
 return slot && slot.kind !== kind ? t(slot.kind === 'image' ? 'canvasMedia.onlyImageSlot' : 'canvasMedia.onlyVideoSlot', { slot: t(slot.label) }) : undefined;
}

/** Restore the missing result handoff without recreating optional processing nodes. */
export function restoreAnalysisHandoff(project:CanvasProject):CanvasProject {
 const scene=project.studioScene;
 if(!scene||!videoWorkflowKind(scene))return project;
 const video=scene.nodes.find(n=>n.id.endsWith('-video'));
 if(!video)return project;
 if(settings(video).beikeAnalysisHandoffVersion===1)return project;
 const prefix=video.id.slice(0,-6),connections=[...scene.connections];
 for(const target of ['keyframe','video']) {
  const from=`${prefix}-analysis`,to=target==='video'?String(settings(video).beikeCompilerSource||video.id):`${prefix}-${target}`;
  if(scene.nodes.some(n=>n.id===from)&&scene.nodes.some(n=>n.id===to)&&!connections.some(e=>e.from===from&&e.to===to))connections.push({id:`${from}-handoff-${target}`,from,to});
 }
 const nodes=scene.nodes.map(n=>n===video?{...n,settings:{...settings(n),beikeAnalysisHandoffVersion:1}}:n);
 return {...project,studioScene:{...scene,nodes,connections}};
}

/** Add the missing scene input once, retaining uploaded media, outputs and user instructions. */
export function upgradeDepthReferences(project:CanvasProject):CanvasProject {
 const scene=project.studioScene;
 if(videoWorkflowKind(scene)!=='depth-copy'||!scene)return project;
 const video=scene.nodes.find(n=>n.id.endsWith('-video')&&settings(n).beikeVideoWorkflow!=='w3-copy');
 if(!video||settings(video).beikeOriginalStoryboardScene===true||Number(settings(video).beikeReferenceVersion)>=2)return project;
 const prefix=video.id.slice(0,-6),backgroundId=`${prefix}-background`;
 const nodes=[...scene.nodes];
 if(!nodes.some(n=>n.id===backgroundId))nodes.push({id:backgroundId,type:'input-image',nodeName:'04 上传场景 / 背景图',x:80,y:1290,width:340,height:300,prompt:'',settings:{mediaType:'image'}});
 const defaults=new Map([['analysis',videoCopyAnalysisPrompt],['keyframe',videoCopyKeyframePrompt],['video',depthCopyVideoPrompt]]);
 const updated=nodes.map(n=>{
  const key=n.id.slice(prefix.length+1),fallback=defaults.get(key);
  if(!fallback)return n;
  const draft=key==='analysis'?settings(n).textNodeDraftPrompt:undefined;
  const old=typeof draft==='string'&&draft.trim()?draft:typeof n.prompt==='string'?n.prompt:'';
  const prompt=!old.trim()?fallback:(settings(video).beikeReferenceVersion===1||old.includes('输入对应：'))?old:`${fallback}\n用户补充要求：\n${old}`;
  return {...n,prompt,settings:{...settings(n),...(key==='analysis'?{textNodeDraftPrompt:prompt,beikeTextImageCount:3}:{}),...(key==='video'?{beikeReferenceVersion:2}:{})}};
 });
 const connections=[...scene.connections];
 for(const key of ['analysis','keyframe']) {
  const to=`${prefix}-${key}`;
  for(const source of ['source','product','person','background','brief']) {
   if(key==='keyframe'&&source==='source')continue;
   const from=`${prefix}-${source}`;
   if(updated.some(n=>n.id===from)&&updated.some(n=>n.id===to)&&!connections.some(e=>e.from===from&&e.to===to))connections.push({id:`${from}-${key}`,from,to});
  }
 }
 return {...project,studioScene:{...scene,nodes:updated,connections}};
}

/** Remove only the exact previous template; retain any genuine appended requirements. */
export function removeLegacyDuplicate(prompt:string,fallback:string,frame:boolean,analysis:boolean):string {
 let legacy=frame?videoCopyKeyframePrompt.split('\n').filter((_,index)=>index!==0&&index!==2).join('\n'):fallback.split('\n').slice(1).join('\n');
 if(analysis)legacy=legacy.replace('场景图确定空间布局、透视、地面、光线与色调；','').replace(/每段提示词必须独立完整：[\s\S]*?最后按模型支持时长分段，/,'最后按模型支持时长分段，');
 const duplicate=`${fallback}\n用户补充要求：\n${legacy}`;
 if(!prompt.startsWith(duplicate))return prompt;
 const custom=prompt.slice(duplicate.length);
 return custom.trim()?`${fallback}\n用户补充要求：\n${custom.trim()}`:fallback;
}

/** Keep generated media intact; only retire video references from the generation input. */
export function upgradeDepthScriptInputs(project:CanvasProject):CanvasProject {
 const scene=project.studioScene;
 if(!scene||videoWorkflowKind(scene)!=='depth-copy')return project;
 const video=scene.nodes.find(n=>n.id.endsWith('-video'));
 if(!video||settings(video).beikeCompilerSource||settings(video).beikeScriptOnly===true&&settings(video).beikeScriptModeVersion===2)return project;
 const prefix=video.id.slice(0,-6),old=typeof video.prompt==='string'?video.prompt:'';
 const prompt=old.startsWith(legacyScriptVideoPrompt)?depthCopyVideoPrompt+old.slice(legacyScriptVideoPrompt.length):old.startsWith(legacyDepthCopyVideoPrompt)?depthCopyVideoPrompt+old.slice(legacyDepthCopyVideoPrompt.length):old.startsWith('输入对应：@视频')?depthCopyVideoPrompt:old||depthCopyVideoPrompt;
 const nodes=scene.nodes.map(n=>n!==video?n:{...n,prompt,settings:{...settings(n),beikeScriptOnly:true,beikeScriptModeVersion:2,beikeReferenceVersion:3,beikeOptimizePrompt:true,beikeVideoMode:'omni',beikeRequiredInputs:[`${prefix}-keyframe`,`${prefix}-analysis`]}});
 const connections=scene.connections.filter(e=>e.to!==video.id||[e.from,...(Array.isArray(e.fromGroupNodeIds)?e.fromGroupNodeIds as string[]:[])].every(id=>{const n=nodes.find(n=>n.id===id);return n&&['text-node','gen-image'].includes(n.type);}));
 return {...project,studioScene:{...scene,nodes,connections}};
}

/** Upgrade recognized defaults only, retaining appended user requirements and all outputs. */
export function upgradeOmniReferencePrompts(project:CanvasProject):CanvasProject {
 const scene=project.studioScene;
 if(!scene||videoWorkflowKind(scene)!=='depth-copy')return project;
 let changed=false;
 const normalize=(text:string)=>text.replace(/@(图片|视频)\d+/g,'@$1');
 const nodes=scene.nodes.map(n=>{
  const analysis=n.id.endsWith('-analysis'),frame=n.id.endsWith('-keyframe'),video=n.id.endsWith('-video');
  if(!analysis&&!frame&&!video||video&&settings(n).beikeCompilerSource)return n;
  const fallback=analysis?videoCopyAnalysisPrompt:frame?videoCopyKeyframePrompt:depthCopyVideoPrompt,legacy=analysis?legacyVideoCopyAnalysisPrompt:frame?legacyVideoCopyKeyframePrompt:unstyledDepthCopyVideoPrompt;
  const previous=analysis?previousVideoCopyAnalysisPrompt:frame?previousVideoCopyKeyframePrompt:previousDepthCopyVideoPrompt;
  const unstyled=analysis?unstyledVideoCopyAnalysisPrompt:frame?unstyledVideoCopyKeyframePrompt:unstyledDepthCopyVideoPrompt;
  const matches=(value:string)=>{
   const base=value.split('\n用户补充要求：\n')[0];
   return (analysis&&[previousDurationAnalysisPrompt,previousAssetAnalysisPrompt].some(template=>base.replace(/\s/g,'').endsWith(template.slice(template.indexOf('【节点交接规范】')).replace(/\s/g,''))))||[...(analysis?[previousDurationAnalysisPrompt,previousAssetAnalysisPrompt]:frame?[previousAssetKeyframePrompt]:[]),fallback.split('\n【节点交接规范】')[0],previous,legacy,legacy.split('\n【节点交接规范】')[0],unstyled].some(item=>normalize(item)===normalize(base));
  };
  const saved=typeof n.prompt==='string'?n.prompt:'';
  const draft=analysis?settings(n).textNodeDraftPrompt:undefined;
  const old=matches(saved)?saved:typeof draft==='string'&&matches(draft)?draft:saved;
  const base=old.split('\n用户补充要求：\n')[0];
  const prompt=matches(old)?fallback+old.slice(base.length):old;
  const name=frame&&(!n.nodeName||n.nodeName==='06 制作人物、商品与场景参考图')?'06 人物、服装与场景整合图 · 默认1张':n.nodeName;
  if(prompt===old&&name===n.nodeName&&(!frame||settings(n).beikeOmniReferenceImage===true))return n;
  changed=true;
  return {...n,nodeName:name,prompt,settings:{...settings(n),...(analysis?{textNodeDraftPrompt:prompt}:frame?{beikeOmniReferenceImage:true}:{})}};
 });
 return changed?{...project,studioScene:{...scene,nodes}}:project;
}
