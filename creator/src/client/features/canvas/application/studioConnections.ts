import { resolveRefMediaIdentity } from '@client/shared/media/refMediaRegistry';
import { parseSubjectMention,PROMPT_MENTION_REGEX } from '@shared/domain/prompts/prompt-engine/mentions';
import type { StudioScene } from '@client/features/canvas/model/types';
import { compilerSettings, isWardrobeVideoReference, sortStudioMediaReferences, studioStoryboardRoleBlock, studioNodeKind, studioEdgeSources, studioVideoFrameRole, studioReferenceEdges, studioNodeMedia, studioNodeLabel } from '../model/studioConnections';

type Node = StudioScene['nodes'][number];
const settingsOf = compilerSettings;
const text = (value: unknown) => typeof value === 'string' ? value.trim() : '';


export function wardrobeReferenceKey(refs:ReadonlyArray<{nodeId:string;url:string;assetId?:string}>) {
 return JSON.stringify(refs.map(ref=>[ref.nodeId,ref.assetId&&/^(blob:|local-asset:)/.test(ref.url)?`asset:${ref.assetId}`:ref.url]).sort());
}

export function studioVideoPromptRoles(scene:StudioScene,refs:ReadonlyArray<{nodeId:string;position1Based?:number}>,storyboardSceneSource:unknown) {
 const nodes=new Map(scene.nodes.map(node=>[node.id,node]));
 const role=(node:Node)=>{
  if(compilerSettings(node).beikeStoryboardFacesMasked===true)return '原片逐秒分镜参考：保留动作顺序、镜头构图、机位、场景、道具与接触关系、光线和切点；遮挡区域不是目标外观，不生成黑块，不采用原人物身份、原脸或原服装。最终输出连续视频，不输出宫格、时间码或拼图';
  if(node.id.endsWith('-keyframe'))return storyboardSceneSource
   ?'目标人物身份与服装商品外观参考；各镜场景、道具和光线以遮脸分镜对应画面为准。静态图不锁定姿势、表情、视线或首尾帧，逐段表情和视线随文字时间轴的动作变化'
   :'整体外观与光色参考；已连接文字若限定更小范围则按其要求，不锁定姿势或首尾帧';
  if(node.id.endsWith('-product'))return '仅提供商品或服装款式、结构、固有色与材质，不采用原背景';
  if(node.id.endsWith('-person'))return '仅提供人物身份、面容、发型和体态，不采用原服装与背景'+(storyboardSceneSource?'，也不沿用照片的表情、视线和打光':'');
  if(node.id.endsWith('-background'))return '仅提供场景布局、地面、透视及现场光向';
  return `参考用途以已连接文字中对「${studioNodeLabel(node)}」的要求为准，不猜测画面`;
 };
 const rows=refs.flatMap((ref,index)=>{
  const node=nodes.get(ref.nodeId);
  return node?[`@图片${ref.position1Based??index+1}：${role(node)}`]:[];
 });
 return rows.length?`【素材职责】\n${rows.join('\n')}\n【素材职责结束】`:'';
}

function labelSource(value: string, index: number, names?: readonly string[]) {
  const name = names?.[index]?.replace(/[】\r\n]/g, ' ').trim();
  return names ? `【@文本${index+1} · ${name || '上游文字'}】\n${value}` : value;
}

/** Only the selected executable segment crosses into image/video generation. */
export function selectVideoCopyStoryboard(texts: string[], prompt: string, names?: readonly string[]) {
  const selected = Number(prompt.match(/【使用片段[：:]\s*(\d+)】/)?.[1] || 1);
  const scripts = texts.filter(value => value.includes('【全片一致性】') && value.includes('【视频片段 '));
  if (scripts.length !== 1) throw new Error('请先运行 05 分镜分析，并连接一份包含全片一致性和视频片段标记的分镜结果');
  const script = scripts[0];
  const consistency = script.match(/【全片一致性】([\s\S]*?)【全片一致性结束】/)?.[1].trim();
  const segments = [...script.matchAll(/【视频片段\s+(\d+)｜时长\s+(\d+)\s+秒】([\s\S]*?)【视频片段结束】/g)];
  const matches = segments.filter(segment => Number(segment[1]) === selected);
  if (!consistency || matches.length !== 1 || !matches[0][3].trim()) throw new Error(`分镜片段 ${selected} 缺失、重复或未完成，请检查 05 分镜结果和“使用片段”编号`);
  const segment = matches[0], duration = Number(segment[2]);
  if (duration < 4 || duration > 15) throw new Error('秘塔 H3 每个分镜片段需要 4–15 秒，请重新拆分脚本');
  const audioModes=[...consistency.matchAll(/【声音模式[：:](静音|生成声音)】/g)];
  if(audioModes.length!==1)throw new Error('请在全片一致性中明确【声音模式：静音】或【声音模式：生成声音】');
  const sourceIndex=texts.indexOf(script);
  const segmentText=`【全片一致性】\n${consistency}\n【本次生成片段 ${segment[1]}｜时长 ${duration} 秒】\n${segment[3].trim()}`;
  return { prompt: `${labelSource(segmentText,sourceIndex,names)}\n${prompt}`, duration, audio:audioModes[0][1]==='生成声音', sourceIndex };
}

/** Image generation needs the opening pose, not the executable motion timeline. */
export function selectVideoCopyKeyframe(texts: string[], prompt: string, names?: readonly string[]) {
  const selected=selectVideoCopyStoryboard(texts,prompt.match(/【使用片段[：:]\s*\d+】/)?.[0] || '【使用片段：01】');
  const consistency=selected.prompt.split('【本次生成片段')[0].trim();
  const opening=selected.prompt.match(/(?:^|\n)首帧[：:]([\s\S]*?)(?=\n(?:本地时间轴[：:]|结束状态[：:]|声音[：:]|【)|$)/)?.[1].trim();
  if(!opening)throw new Error('所选分镜缺少首帧描述，请先补充分镜首帧');
  const openingText=`${consistency}\n【只生成一张0秒首帧】\n${opening}`;
  const sources=names ? texts.map((value,index)=>labelSource(index===selected.sourceIndex ? openingText : value,index,names)).join('\n') : openingText;
  return {...selected,prompt:`${sources}\n${prompt}\n只画单张完整画面，不画分镜表、宫格、拼图、连续动作或多个时刻。`};
}

/** Keep observation reports and other segments outside the generation boundary. */
function section(value:string,name:string) {
 const start=`【${name}】`,end=`【${name}结束】`;
 if(value.split(start).length!==2||value.split(end).length!==2)throw new Error(`请重新运行05，确保只有一份完整的${name}`);
 if(value.indexOf(end)<value.indexOf(start))throw new Error(`05的${name}标记顺序错误`);
 const extracted=value.split(start)[1].split(end)[0].trim();
 if(!extracted)throw new Error(`05缺少${name}`);
 return extracted;
}
function scriptOf(texts:string[]) {
 const scripts=texts.filter(t=>t.includes('【全片一致性】'));
 if(scripts.length!==1)throw new Error('请连接一份已完成的05分镜结果');
 return scripts[0];
}
function appearanceText(value:string) {return value.replace(/(?:@(?:图片|视频|音频|文本|img)?|图片|图)\s*\d+(?:中的|所示)?/g,'');}
function sourceText(index:number,value:string) {
 return `【@文本${index+1} · 已连接文本（提取后）】\n${value}`;
}
export function omniCopyReferenceInputs(texts:string[],prompt:string) {
 const script=scriptOf(texts);
 const consistency=appearanceText(section(script,'全片一致性'));
 const reference=appearanceText(section(script,'参考图制作要求'));
 const appearance=`【全片一致性】\n${consistency}\n【全片一致性结束】\n【参考图制作要求】\n${reference}\n【参考图制作要求结束】`;
 const sources=texts.map((value,index)=>sourceText(index,value===script?appearance:value));
 return {prompt:[...sources,prompt].join('\n')};
}
function assertNoCompetingScript(value:string,source:string) {
 const ranges=[...value.matchAll(/(\d+(?:\.\d+)?)\s*(?:–|—|－|-|至|到|~|～)\s*\d+(?:\.\d+)?\s*(?:秒|s\b)/gi)];
 if(/【(?:全片一致性|视频片段|本次片段|使用片段|素材职责|07整理要求)|(?:开场画面|本地时间轴|结束状态|素材职责)[* \t]*(?:[：:]|[（(])|^\s*@图片\d+\s*[：:]/m.test(value)||ranges.length>1||ranges.some(m=>Number(m[1])===0))
  throw new Error(`${source}含第二套分镜脚本或素材职责。请移除冲突内容，只保留简短补充要求；时间轴和素材职责由05与当前连线确定。`);
}
export function omniCopyVideoInputs(texts:string[],prompt:string,{textNames=[],analysisIndex=-1,singleWardrobe=false}:{textNames?:string[];analysisIndex?:number;singleWardrobe?:boolean}={}) {
 const sourceIndex=analysisIndex>=0?analysisIndex:texts.findIndex(value=>value.includes('【全片一致性】'));
 texts.forEach((value,index)=>{if(index!==sourceIndex)assertNoCompetingScript(value,`已连接文本「${textNames[index]||`文本${index+1}`}」`);});
 assertNoCompetingScript(prompt.replace(/【使用片段[：:]\s*\d+】/g,''),'07节点正文');
 const script=scriptOf(texts),consistency=section(script,'全片一致性');
 const selections=[...prompt.matchAll(/【使用片段[：:]\s*(\d+)】/g)];
 if(selections.length!==1)throw new Error('所选分镜片段缺失或重复，请在视频节点填写一个【使用片段：01】编号');
 const selected=Number(selections[0][1]);
 const segments=[...script.matchAll(/【视频片段\s+(\d+)｜时长\s+(\d+)\s+秒】([\s\S]*?)【视频片段结束】/g)];
 const matches=segments.filter(m=>Number(m[1])===selected);
 if(!segments.length)throw new Error('05分镜尚无可执行视频片段');
 if(matches.length!==1||!matches[0][3].trim())throw new Error('所选分镜片段缺失、重复或不完整，请检查05分镜与视频节点的片段编号');
 const segment=matches[0],duration=Number(segment[2]);
 if(!Number.isSafeInteger(duration)||duration<=0)throw new Error('分镜时长必须为正整数秒');
 const modes=[...consistency.matchAll(/【声音模式[：:]\s*(静音|保留原声|生成声音)】/g)];
 if(modes.length!==1)throw new Error('请在05全片一致性中只填写一个声音模式标记：静音、保留原声或生成声音');
 const soundMode=modes[0][1],audio=soundMode==='生成声音';
 // Models may render the handoff fields as Markdown list items or bold labels.
 const body=segment[3].replace(/^[ \t]*(?:[-*+][ \t]+)?(?:\*\*)?(源片范围|源片取舍|目标时长|开场画面|本地时间轴|镜头风格与表演|结束状态|声音)(?:\*\*)?[ \t]*[：:](?:\*\*)?[ \t]*/gm,'$1：').trim();
 for(const label of ['开场画面','本地时间轴','结束状态'])if(!new RegExp(`(?:^|\\n)${label}[：:]`).test(body))throw new Error(`所选分镜缺少${label}`);
 const timelines=body.split(/(?:^|\n)本地时间轴[：:]/);
 if(timelines.length!==2)throw new Error('05所选片段必须只有一套本地时间轴');
 const timeline=timelines[1].split(/\n(?:镜头风格与表演|结束状态|声音)[：:]/)[0];
 const ranges=[...timeline.matchAll(/(\d+(?:\.\d+)?)\s*(?:–|—|-|至|到)\s*(\d+(?:\.\d+)?)\s*秒/g)];
 let end=0;
 for(const range of ranges){const start=Number(range[1]),next=Number(range[2]);if(start!==end||next<=start)throw new Error('分镜时间轴有空档、重叠或倒序，请修正05');end=next;}
 if(!ranges.length||end!==duration)throw new Error('分镜时间轴必须从0秒连续覆盖目标时长，请修正05');
 const cleanConsistency=consistency.replace(/【声音模式[：:]\s*(静音|保留原声|生成声音)】/g,'');
 const cleanBody=body.replace(/(?:^|\n)(?:源片范围|源片取舍)[：:][^\n]*/g,'').replace(audio?/$^/:/(?:^|\n)声音[：:][^\n]*/g,'').trim();
 if(singleWardrobe&&/(?:@?\s*(?:图片|图像|视频|图|音频)|@(?:img|video|image|audio))\s*\d+|参考(?:上图|分镜页|原片)/i.test(cleanConsistency+'\n'+cleanBody))
  throw new Error('05的执行分镜仍引用原片或素材编号，请把场景、光线和动作写成具体描述后再生成');
 const instruction=prompt.replace(/【使用片段[：:]\s*\d+】/g,'').trim();
 const selectedText=`【全片一致性】\n${cleanConsistency.trim()}\n【本次片段｜时长 ${duration} 秒】\n${cleanBody}`;
 const sources=texts.map((value,index)=>sourceText(index,value===script?selectedText:value));
 return {duration,audio,soundMode,prompt:`${sources.join('\n')}\n${instruction}\n声音：${audio?'仅按已确认的台词和声音要求生成。':'全程静音，无台词、音乐、环境声或音效。'}`};
}

export function omniCopyPreparationInputs(texts:string[],prompt:string,role:string) {
 const script=scriptOf(texts);
 const name=role==='identity'?'身份参考要求':role==='product'?'服装参考要求':'场景光线要求';
 const value=script.includes(`【${name}】`)?section(script,name):role==='scene'?section(script,'参考图制作要求'):section(script,'全片一致性');
 return {prompt:`【${name}】\n${appearanceText(value)}\n【${name}结束】\n${prompt}`};
}

/** Native thumbnail blob URLs belong to the old document; rebuild them from the retained media. */
/** Every visible upstream input must be ready; never silently downgrade an incomplete graph to text-only. */
export function resolveStudioInputs(scene:StudioScene,targetId:string):{
  prompt:string; refs:Array<{nodeId:string;type:'image'|'video'|'audio';url:string;assetId?:string}>; duration?:number; audio?:boolean; soundMode?:string;
} {
  const target=scene.nodes.find(node=>node.id===targetId);
  if(!target)throw new Error('生成节点已不存在');
  const nodes=new Map(scene.nodes.map(node=>[node.id,node]));
  const ids=[...new Set(studioReferenceEdges(scene, true).filter(edge=>edge.to===targetId)
    .flatMap(edge=>studioEdgeSources(edge,scene)))];
  const texts:string[]=[],textIds:string[]=[];
  const targetSettings=settingsOf(target);
  const wardrobeStage=targetSettings.beikeWardrobeStage;
  const singleWardrobe=wardrobeStage==='video';
  const storyboardSceneSource=targetSettings.beikeStoryboardSceneSourceId;
  if(typeof storyboardSceneSource==='string'&&!singleWardrobe) {
    if (target.id.endsWith('-analysis') || targetSettings.beikeOmniReferenceImage === true) {
      for (const role of ['product', 'person']) {
        if (!ids.includes(storyboardSceneSource.replace(/-source$/, '-' + role))) {
          throw new Error('请连接02商品图和03目标人物图');
        }
      }
    }
    if(targetSettings.beikeTextResultRequired&&!ids.includes(storyboardSceneSource))throw new Error('请连接01原片视频');
    if(targetSettings.beikeOmniReferenceImage===true&&!ids.includes(storyboardSceneSource.replace(/-source$/, '-analysis')))throw new Error('请连接05分镜分析结果');
    const source=nodes.get(storyboardSceneSource),media=source&&studioNodeMedia(source);
    const key=media?.assetId?`asset:${media.assetId}`:media?.url;
    const hasReadyStoryboard = ids.some(id => {
      const node = nodes.get(id);
      if (!node) return false;
      const settings = settingsOf(node);
      return settings.beikeStoryboardSourceId === storyboardSceneSource
        && settings.beikeStoryboardFacesMasked === true
        && settings.beikeStoryboardActive !== false
        && (!settings.beikeStoryboardSourceKey || settings.beikeStoryboardSourceKey === key);
    });
    if (!hasReadyStoryboard) {
      throw new Error('请等待01原片的遮脸分镜图生成，或从原视频菜单重新抽帧');
    }
  }
  const storyboardVideo=targetSettings.beikeVideoWorkflow==='w3-copy';
  const scriptOnly=target.type==='gen-video'&&targetSettings.beikeScriptOnly===true;
  const inlinePrompt=targetSettings.beikeInlineVideoPrompt===true;
  const storyboardFirstFrame=storyboardVideo && (!targetSettings.beikeVideoMode || targetSettings.beikeVideoMode==='first_frame');
  const refs:Array<{nodeId:string;type:'image'|'video'|'audio';url:string;assetId?:string}>=[];
  for(const id of ids) {
    const source=nodes.get(id);
    if(!source)throw new Error('连线中的上游节点已不存在，请断开或重连');
    const name=studioNodeLabel(source),settings=settingsOf(source);
    if(settings.beikeStoryboardActive===false)continue;
    if(storyboardSceneSource&&settings.beikeStoryboardSourceId&&(settings.beikeStoryboardSourceId!==storyboardSceneSource||settings.beikeStoryboardFacesMasked!==true))continue;
    if (typeof settings.beikeStoryboardSourceKey === 'string') {
      const original = nodes.get(String(settings.beikeStoryboardSourceId));
      const media = original && studioNodeMedia(original);
      const key = media?.assetId ? `asset:${media.assetId}` : media?.url;
      if (key !== settings.beikeStoryboardSourceKey) {
        throw new Error('原视频已更换，请等待新分镜图完成后重新分析，再生成视频');
      }
    }
    if(source.isGenerating || settings.isGenerating || settings.textNodeIsAnalyzing)throw new Error(`请先完成上游节点：${name}`);
    if(source.errorMsg && !text(source.content))throw new Error(`上游节点生成失败，请先重试或切换已有版本：${name}`);
    const type=studioNodeKind(source);
    if(type==='text') {
      if(singleWardrobe&&Number(settings.beikeWardrobeScriptUpdatedAt)>Number(settings._chatCompletedAt||0))throw new Error('素材流程已改为单张试穿三视图，请先重新运行05分析分镜');
      if(Number(settings.beikeSourceVideoChangedAt)>Number(settings._chatCompletedAt||0))throw new Error('原视频已更换，请先重新运行05分析，再生成06参考图');
      if(Number(settings.beikePersonReferenceEditedAt)>Number(settings._chatCompletedAt||0))throw new Error('目标人物参考图已更新，请先重新运行05分析，再生成06参考图');
      if(Number(settings.beikeStoryboardEditedAt)>Number(settings._chatCompletedAt||0))throw new Error('分镜图已更新，请先重新运行05分析，再生成06参考图');
      const value=(settings.beikeTextResultRequired ? text(settings.textNodeDisplayText) : '')||text(settings.text)||text(source.content)||(settings.beikeTextResultRequired ? '' : text(source.prompt));
      if(!value && settings.beikeTextResultRequired)throw new Error(`请先运行分镜分析并检查结果：${name}`);
      if(!value)throw new Error(`请先填写上游文字节点：${name}`);
      texts.push(value);textIds.push(id);continue;
    }
    if(targetSettings.beikeReferencePreparationRole==='scene'&&typeof targetSettings.beikeSceneFrameUrl==='string'&&type==='image')continue;
    if(!type)throw new Error(`此参考节点尚未接入生成：${name}`);
    if(type==='video'&&storyboardSceneSource&&targetSettings.beikeTextResultRequired===true&&id!==storyboardSceneSource)
      throw new Error('05逐镜分析只接受01原片，请断开额外的视频参考');
    if((scriptOnly||storyboardFirstFrame) && type!=='image')throw new Error('分镜复刻生成不接收视频或音频，请断开原片连线，只连接分析分镜和目标参考图');
    const media=studioNodeMedia(source);
    if(!media.url || source.missingMedia) {
      if(singleWardrobe && settings.beikeWardrobeStage==='reference')throw new Error('06 试穿三视图尚未生成或已失效');
      throw new Error(`上游素材未就绪，请生成或替换素材：${name}`);
    }
    if(target.type==='gen-image'&&type!=='image')throw new Error('图片生成只支持图片和文字参考，请断开视频或音频参考');
    refs.push({nodeId:id,type,...media});
  }
  const frame=target.id.endsWith('-analysis')?nodes.get(target.id.replace(/-analysis$/,'-keyframe')):ids.map(id=>nodes.get(id)).find(n=>n?.id.endsWith('-keyframe'));
  const selectedScene=frame&&settingsOf(frame).beikeSceneFrameUrl;
  if(!storyboardSceneSource&&typeof selectedScene==='string')for(const ref of refs)if(ref.nodeId.endsWith('-background'))ref.url=selectedScene;
  const targetFrameEdges = target.type === 'gen-video' ? scene.connections.filter(edge => edge.to === targetId && studioVideoFrameRole(edge)) : [];
  if ((targetFrameEdges.length || targetSettings.beikeExplicitVideoFrames) && (!targetSettings.beikeVideoMode || targetSettings.beikeVideoMode === 'first_last_frame')) {
    const first = targetFrameEdges.find(edge => studioVideoFrameRole(edge) === 'first');
    const last = targetFrameEdges.find(edge => studioVideoFrameRole(edge) === 'last');
    if (targetFrameEdges.length !== 2 || !first || !last || first.from === last.from
      || [first.from, last.from].some(id => !refs.some(ref => ref.nodeId === id && ref.type === 'image'))) {
      throw new Error('请选择首帧和尾帧各一张不同的图片');
    }
  }
  if (!targetFrameEdges.length) {
    sortStudioMediaReferences(refs, targetSettings, ref => ref.url);
  }
  if(wardrobeStage==='reference') {
    const prefix=target.id.replace(/-wardrobe$/,'');
    const product=refs.findIndex(ref=>ref.nodeId===prefix+'-product');
    const person=refs.findIndex(ref=>ref.nodeId===prefix+'-person');
    if(refs.length!==2||product<0||person<0)throw new Error('06三视图只需要02白底商品图和03目标人物图');
    return {prompt:[`@图片${product+1}：目标商品及服装实物细节。\n@图片${person+1}：目标人物身份、面部与体态。`,text(target.prompt),...texts].join('\n\n'),refs};
  }
  if(scriptOnly) {
    if(singleWardrobe&&!textIds.includes(targetId.replace(/-video$/,'-analysis')))
      throw new Error('请先运行 05 分镜分析，并将结果连接到 07');
    if(singleWardrobe&&(refs.length!==1||!isWardrobeVideoReference(nodes.get(refs[0].nodeId)!,target)))
      throw new Error('07需要05文字分镜和一张穿着目标商品的白底三视图。请只连接06成图或一张现成的试穿三视图');
    if(!refs.length)throw new Error('全能参考复刻需要连接06参考图与05分镜');
    if(singleWardrobe) {
      const source=nodes.get(refs[0].nodeId)!;
      const settings=settingsOf(source);
      if(settings.beikeWardrobeStage==='reference'&&Array.isArray(settings.generationVersions)) {
        const versions=settings.generationVersions;
        const version=versions[Number(settings.activeGenerationVersionIndex??versions.length-1)];
        if(version&&version.recipe?.settings?.beikeWardrobeInputKey!==wardrobeReferenceKey(resolveStudioInputs(scene,source.id).refs))
          throw new Error('02商品或03人物参考已变更，请重新生成06试穿三视图或连接一张已确认的试穿图');
      }
    }
    if(!singleWardrobe&&inlinePrompt&&(!refs.some(ref=>ref.nodeId===targetId.replace(/-video$/,'-keyframe'))||
       !textIds.includes(targetId.replace(/-video$/,'-analysis'))))throw new Error('请连接并完成05分镜分析和06开场整合图');
    if(!inlinePrompt&&refs.length!==1)throw new Error('全能参考复刻只连接一张06参考图与05分镜');
    const inputs=omniCopyVideoInputs(texts,text(target.prompt),{singleWardrobe,textNames:textIds.map(id=>studioNodeLabel(nodes.get(id)!)),analysisIndex:textIds.findIndex(id=>id.endsWith('-analysis')&&settingsOf(nodes.get(id)!).beikeTextResultRequired===true)});
    if(inlinePrompt) {
      const audio=typeof targetSettings.beikeVideoAudio==='boolean'?targetSettings.beikeVideoAudio:inputs.audio;
      if(audio && inputs.soundMode!=='生成声音')throw new Error('05尚未确认生成声音的台词，请先在分镜中确认声音要求');
      if(!audio)inputs.prompt=inputs.prompt.replace(/(?:^|\n)声音[：:][^\n]*/g,'')+'\n声音：全程静音，无台词、音乐、环境声或音效。';
      for(const [label,suffix] of [['人物','person'],['服装','product'],['场景','background']]){
        const index=refs.findIndex(ref=>ref.nodeId.endsWith('-'+suffix));
        inputs.prompt=inputs.prompt.replace(new RegExp(`(目标${label}[：:]\\s*)(?:@?图片|图)\\d+(?:中的|所示)?`,'g'),`$1${index<0?'':`@图片${index+1}中的`}`);
      }
      const roles=singleWardrobe
        ? '【素材职责】\n@图片1：同一目标人物实际穿着目标商品的白底正、侧、背三视图。只提供身份和服装外观，包括材质、色彩与可见结构。按文字分镜还原真实场景、动作、光线和机位，不复制白底、三栏或定格姿态。\n【素材职责结束】'
        : studioVideoPromptRoles(scene,refs,storyboardSceneSource);
      if(roles)inputs.prompt+='\n'+roles;
      return {...inputs,audio,soundMode:typeof targetSettings.beikeVideoAudio==='boolean'?(audio?'生成声音':'静音'):inputs.soundMode,prompt:inputs.prompt,refs};
    }
    return {...inputs,refs};
  }
  if(targetSettings.beikeReferencePreparationRole==='scene'&&typeof targetSettings.beikeSceneFrameUrl==='string')return {prompt:text(target.prompt),refs:[{nodeId:target.id,type:'image' as const,url:targetSettings.beikeSceneFrameUrl}]};
  if(typeof targetSettings.beikeReferencePreparationRole==='string')return {...omniCopyPreparationInputs(texts,text(target.prompt),targetSettings.beikeReferencePreparationRole),refs};
  if(targetSettings.beikeOmniReferenceImage===true){
    if(!storyboardSceneSource&&typeof targetSettings.beikeSceneFrameUrl==='string') {
      const ids=targetSettings.beikeReferenceInputIds;
      const sceneId=Array.isArray(ids)?ids[2]:undefined;
      const index=refs.findIndex(ref=>ref.nodeId===sceneId||ref.nodeId.endsWith('-background')||settingsOf(nodes.get(ref.nodeId)!).beikeReferencePreparationRole==='scene');
      if(index<0)throw new Error('请连接场景参考后再使用所选抽帧');
      refs[index]={...refs[index],url:targetSettings.beikeSceneFrameUrl};
    }
    const inputs=omniCopyReferenceInputs(texts,text(target.prompt));
    const roles=studioStoryboardRoleBlock(scene,targetId,refs,textIds);
    if (storyboardSceneSource) inputs.prompt += '\n出图验收：仅输出一张竖屏成图。开场格提供现场空间和受光；目标人物参考锁定身份，不迁移参考照滤镜；商品图锁定可见扣件、接缝、轮廓和固有色，手和头发自然避开关键结构。保持衣物受力、人体比例和接触阴影可信。';
    return {...inputs,prompt:(roles?roles+'\n':'')+inputs.prompt+(!storyboardSceneSource&&targetSettings.beikeSceneFrameUrl?'\n场景参考来自原片抽帧：只保留空间布局、透视和光影，替换原人物与服装，补全遮挡区域，不复制遮脸块、字幕或水印。':''),refs};
  }
  if(storyboardVideo || targetSettings.beikeStoryboardKeyframe) {
    const names=textIds.map(id=>studioNodeLabel(nodes.get(id)!));
    const selected=storyboardVideo ? selectVideoCopyStoryboard(texts,text(target.prompt),names) : selectVideoCopyKeyframe(texts,text(target.prompt),names);
    if(storyboardFirstFrame && !refs.length)throw new Error('请先生成并连接本片段的目标关键帧');
    return {...selected,refs};
  }
  const labeledTexts=texts.map((value,index)=>`【@文本${index+1}】\n${value}`);
  const draft = target.type === 'text-node' && targetSettings.beikeTextResultRequired === true
    ? text(targetSettings.textNodeDraftPrompt) : '';
  const instruction = draft || text(target.prompt);
  const prompt = targetSettings.beikeTextResultRequired === true && storyboardSceneSource
    ? instruction.replace(new RegExp(PROMPT_MENTION_REGEX.source, 'gi'), token => {
        const mention = parseSubjectMention(token);
        if (!mention) return token;
        const nodeIdentity = mention.id.startsWith('canvas-node:');
        const url = nodeIdentity ? undefined : resolveRefMediaIdentity(mention.id);
        const oldSlot = !nodeIdentity && !url ? /^(图片|视频)(\d+)$/.exec(mention.name) : null;
        const match = nodeIdentity ? refs.find(ref => ref.nodeId === mention.id.slice('canvas-node:'.length))
          : url ? refs.find(ref => ref.url === url)
          : oldSlot ? refs.filter(ref => ref.type === (oldSlot[1] === '视频' ? 'video' : 'image'))[Number(oldSlot[2]) - 1]
          : undefined;
        if (!match) throw new Error(`提示词引用的${mention.name}已失效，请重新选择素材`);
        return `@${match.type === 'video' ? '视频' : '图片'}${refs.indexOf(match) + 1}`;
      })
    : instruction;
  return {prompt:[...labeledTexts,prompt].filter(Boolean).join('\n'),refs};
}
