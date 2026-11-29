import { studioChannels } from './studioGeneration';
import { resolveStudioInputs } from './studioConnections';
import { studioVideoSettings } from './studioVideoSettings';
import { photographyPrompt } from '../model/canvasPhotography';
import type { CanvasNode, StudioScene } from '../model/types';

/** Track inputs rather than UI/busy state, so saving a draft or moving a node does not invalidate it. */
export function studioPromptPreparationKey(scene:StudioScene,nodeId:string):string {
  const node=scene.nodes.find(item=>item.id===nodeId);
  if(!node)throw new Error('生成节点已不存在');
  const settings={...node.settings as Record<string,unknown>};
  // Renderer controls and inherited settings can use different aliases for
  // the same effective values (for example a first-frame model's Auto ratio).
  if(node.type==='gen-video'){
    const video=studioVideoSettings(node,scene);
    if(video)Object.assign(settings,{beikeVideoMode:video.beikeSelectedMode,ratio:video.selectedRatio,resolution:video.selectedResolution,duration:video.selectedDuration,...(video.showAudio?{beikeVideoAudio:video.audioEnabled}:{})});
  }
  const channel=studioChannels().find(item=>item.id===settings.model || item.kind==='video'&&item.route===settings.model);
  const inputs=resolveStudioInputs(scene,nodeId);
  return JSON.stringify({type:node.type,model:settings.model,route:channel?.route,upstream:channel?.modelId,metasoH3:channel && 'metasoH3' in channel ? channel.metasoH3 : undefined,
    prompt:inputs.prompt,photography:photographyPrompt(settings.beikeDrawingExtras as CanvasNode['drawing']) || undefined,refs:inputs.refs,ratio:settings.ratio,resolution:settings.resolution,duration:('duration' in inputs ? inputs.duration : undefined) ?? settings.duration,audio:'audio' in inputs ? inputs.audio : undefined,workflow:settings.beikeVideoWorkflow,
    videoMode:settings.beikeVideoMode,videoAudio:settings.beikeVideoAudio,quality:settings.gptImageQuality,operation:settings.beikeOperation});
}

export function assertStudioPromptPreparation(scene:StudioScene,nodeId:string,taskId:string,key:string):void {
  const node=scene.nodes.find(item=>item.id===nodeId);
  if(!node?.isGenerating || node.beikeTaskId!==taskId || studioPromptPreparationKey(scene,nodeId)!==key)
    throw new Error('模型、参数或上游内容已修改，视频尚未提交，请检查当前设置后重试');
}
