import { compilerSettings, mirrorStudioCompilerConnections, studioEdgeSources } from "./studioConnections";
import type { CanvasProject,StudioScene } from '@client/features/canvas/model/types';

function upgradeStudioCompilerMedia(scene:StudioScene):StudioScene {
 let nodes=scene.nodes,connections=scene.connections,changed=false;
 for(const video of nodes.filter(n=>compilerSettings(n).beikeCompilerSource)) {
  const compiler=nodes.find(n=>n.id===compilerSettings(video).beikeCompilerSource);
  if(!compiler||compilerSettings(compiler).beikePreparedReferences===true||compilerSettings(compiler).beikeCompilerMediaVersion===1)continue;
  const prefix=video.id.endsWith('-video')?video.id.slice(0,-6):'';
  const sources=nodes.filter(n=>prefix&&['product','person','background'].some(k=>n.id===`${prefix}-${k}`));
  for(const source of sources)if(!connections.some(e=>e.from===source.id&&e.to===compiler.id))connections=[...connections,{id:`${source.id}-compiler-ref`,from:source.id,to:compiler.id}];
  nodes=nodes.map(n=>n===compiler?{...n,width:380,height:340,settings:{...compilerSettings(n),beikeCompilerMediaVersion:1}}:n);
  changed=true;
 }
 const mirrored=mirrorStudioCompilerConnections({...scene,nodes,connections});
 if(JSON.stringify(mirrored)!==JSON.stringify(connections)){connections=mirrored;changed=true;}
 return changed?{...scene,nodes,connections}:scene;
}

/** Insert one explicit compiler, retaining user media, previous results and supplementary inputs. */
export function upgradeStudioCompiler(project:CanvasProject):CanvasProject {
 const scene=project.studioScene;
 if(!scene)return project;
 if(scene.nodes.some(n=>compilerSettings(n).beikePromptCompiler)){const next=upgradeStudioCompilerMedia(scene);
  const rename=next.nodes.some(n=>compilerSettings(n).beikeCompilerSource&&n.nodeName==='08 视频生成 · 继承07');
  return rename?{...project,studioScene:{...next,nodes:next.nodes.map(n=>compilerSettings(n).beikeCompilerSource&&n.nodeName==='08 视频生成 · 继承07'?{...n,nodeName:'08 视频生成'}:n)}}:next===scene?project:{...project,studioScene:next};}
 const video=scene.nodes.find(n=>n.id.endsWith('-video')&&compilerSettings(n).beikeVideoWorkflow==='depth-copy');
 if(!video||compilerSettings(video).beikeInlineVideoPrompt===true)return project;
 const baseId=video.id.slice(0,-6)+'-prompt',s=compilerSettings(video);
 let id=baseId,index=1;
 while(scene.nodes.some(n=>n.id===id))id=`${baseId}-${index++}`;
 const compiler={id,type:'text-node',nodeName:'07 视频提示词优化',x:Number(video.x)-380,y:Number(video.y)-300,width:360,height:340,prompt:video.prompt,
   settings:{model:s.model,beikeVideoAudio:s.beikeVideoAudio,ratio:s.ratio||'9:16',resolution:s.resolution||'480P',duration:s.duration||'15s',beikeVideoMode:'omni',beikeScriptOnly:true,beikePromptCompiler:true,aiGenerated:true,text:'选中文本节点，选择优化模型并提交。优化后确认提示词，再运行 08。'}};
 const nodes=scene.nodes.map(n=>n===video?{...n,nodeName:'08 视频生成',prompt:'',settings:{...s,beikeCompilerSource:id,beikeScriptOnly:false,beikeOptimizePrompt:false}}:n.id.endsWith('-depth')?{...n,nodeName:'辅助 · 本地深度检查'}:n.id.endsWith('-guide')?{...n,settings:{...compilerSettings(n),text:'05分析分镜 → 06生成外观参考图 → 07选中节点，选择优化模型并提交，确认视频参数后优化提示词 → 确认保存07文本 → 08继承07配置与稿件生成。上游或07配置变化后须重新优化确认，08不重复优化。保留原声时生成片段静音，再由09回贴原音轨。'}}:n);
 const connections=scene.connections.map(e=>e.to===video.id?{...e,to:id}:e);
 connections.push({id:id+'-video',from:id,to:video.id});
 return {...project,studioScene:upgradeStudioCompilerMedia({...scene,nodes:[...nodes,compiler],connections})};
}

export const inlineVideoWorkflowGuide = '上传01原片、02商品图和03人物图，按需填写创作要求。检查自动抽出的分镜人脸遮挡与顺序。\n运行05分析分镜，再用06生成一张开场整合图，检查人物、商品和光线。\n在07选择视频模型并开始生成。节点会按当前模型整理分镜提示词，确认稿件后提交视频。需要保留原声时，单独运行回贴原声节点。';

/** Fold the template compiler into its video node once all of its paid work is settled. */
export function inlineStudioVideoPrompt(project:CanvasProject,{archiveCompiler=true}={}):CanvasProject {
  const scene=project.studioScene;
  const video=scene?.nodes.find(node=>node.id.endsWith('-video')&&compilerSettings(node).beikeVideoWorkflow==='depth-copy');
  if(!scene||!video)return project;
  const settings={...compilerSettings(video)};
  const compiler=scene.nodes.find(node=>node.id===settings.beikeCompilerSource);
  if(!compiler||compilerSettings(compiler).beikePromptCompiler!==true||compilerSettings(compiler).beikeScriptOnly!==true||video.isGenerating||
    video.beikePromptRecoveryRequired||video.beikePromptReviewPending||compiler.isGenerating||compiler.beikeCompilerRunning||
    compiler.beikePromptOptimizing||compiler.beikePromptRecoveryRequired)return project;
  const outgoing=scene.connections.filter(edge=>studioEdgeSources(edge,scene).includes(compiler.id));
  if(outgoing.length!==1||outgoing[0].from!==compiler.id||outgoing[0].to!==video.id||
    scene.groups.some(group=>Array.isArray((group as {nodeIds?:string[]}|null)?.nodeIds)&&
      (group as {nodeIds:string[]}).nodeIds.includes(compiler.id)))return project;

  const legacy=compilerSettings(compiler);
  const inherited=Object.fromEntries(['model','duration','ratio','resolution','beikeVideoAudio','beikeVideoMode',
    'inputItemOrder','inputImageOrder','beikeStoryboardSceneSourceId'].map(key=>[key,legacy[key]]));
  if(settings.beikeVideoModelOverride)Object.assign(inherited,{
    model:settings.beikeVideoModelOverride,ratio:settings.ratio??inherited.ratio,resolution:settings.resolution??inherited.resolution,
  });
  delete settings.beikeCompilerSource;
  delete settings.beikeVideoModelOverride;
  const prompt=String(compiler.prompt||video.prompt||'').trim();
  const extra=typeof legacy.textNodeDraftPrompt==='string'&&legacy.textNodeDraftPrompt.trim()!==prompt?legacy.textNodeDraftPrompt.trim():'';
  const nodes=scene.nodes.filter(node=>node!==compiler).map(node=>node===video?{
    ...node,nodeName:!node.nodeName||/^08 视频生成(?: · 继承07)?$/.test(String(node.nodeName))?'07 生成视频 · 模型提示词优化':node.nodeName,
    prompt:[prompt.includes('【使用片段')?prompt:`【使用片段：01】\n${prompt}`,extra].filter(Boolean).join('\n'),
    settings:{...settings,...inherited,beikeVideoMode:'omni',beikeScriptOnly:true,beikeScriptModeVersion:2,beikeOptimizePrompt:true,beikeInlineVideoPrompt:true,
      beikePromptTextModel:legacy.textNodeChatModel,...(archiveCompiler?{beikeArchivedPromptCompiler:compiler}:{})},
  }:node.id===video.id.replace(/-video$/,'-guide')?{
    ...node,settings:{...compilerSettings(node),text:inlineVideoWorkflowGuide},
  }:node);
  const incoming=scene.connections.filter(edge=>edge.to===compiler.id);
  const mirrored=new Set(incoming.filter(edge=>!edge.fromGroupId&&!edge.fromGroupNodeIds).map(edge=>edge.from));
  const connections=scene.connections.flatMap(edge=>{
    if(edge.from===compiler.id||edge.to===video.id&&mirrored.has(edge.from)&&!edge.fromGroupId&&!edge.fromGroupNodeIds)return [];
    return [edge.to===compiler.id?{...edge,to:video.id}:edge];
  });
  return {...project,studioScene:{...scene,nodes,connections}};
}
