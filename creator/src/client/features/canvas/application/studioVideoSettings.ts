import { studioChannels } from '@client/features/canvas/application/studioGeneration';
import { getGatewayClientBaseUrl } from '@client/shared/api/gatewayClient';
import { t } from '@client/shared/i18n';
import { videoModeText } from '@client/shared/i18n/videoModeText';
import { veoExtensionKind } from '@shared/domain/media/veoChannels';
import { getVideoModelById,resolveVideoResolution } from '@shared/domain/media/video';
import { resolveVideoDuration,resolveVideoMode,videoDurationFollowsSource,videoDurationOptions,videoModes,videoRatioLocked,videoRatioOptions,videoResolutionOptions } from '@shared/domain/media/videoCapabilities';
import { isMetasoH3 } from '@shared/domain/media/videoChannels';
import { resolveStudioInputs } from "./studioConnections";
import type { StudioScene } from "../model/types";


/** Use the host catalog for channel IDs; vendor predicates in the renderer cannot identify them. */
export function studioVideoSettings(node:StudioScene['nodes'][number],scene?:StudioScene) {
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
  const requested=settings.beikeScriptOnly===true&&scriptDuration!==undefined?scriptDuration:parseFloat(String(settings.duration || '5s'));
  const duration=resolveVideoDuration(model,durations,requested);
  const locked=videoRatioLocked(model,mode,baseUrl),ratios=videoRatioOptions(model,mode,baseUrl);
  const ratio=String(settings.ratio || 'adaptive').replace(/^Auto$/i,'adaptive');
  const aspect=locked?'adaptive':ratios.includes(ratio)?ratio:ratios[0];
  const options=modes.map(item=>videoModeText(item,t));
  const automaticLabel=options.find(item=>item.id===automatic)?.label ?? t('videoSettings.modes.omni');
  const extension=veoExtensionKind(model,mode,baseUrl);
  return {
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
