import { canvasChatRequest, studioChannels } from '@client/features/canvas/application/studioGeneration';
import { getGatewayClientBaseUrl } from '@client/shared/api/gatewayClient';
import { videoDurationOptions, videoModes } from '@shared/domain/media/videoCapabilities';
import { compilerSettings } from '../model/studioConnections';
import { studioCompilerParameters } from './studioCompilerState';
import { omniCopyReferenceInputs, omniCopyVideoInputs } from './studioConnections';
import { readCanvasTextOperation,requestCanvasText,type CanvasTextContext } from './canvasTextRequest';
import { coverLayoutId,formatCoverSkillReply,isCurrentCoverTextOperation,validateCoverPromptFormat,type CoverDraftInputs } from "../model/coverBatch";
import { studioNodeTaskId,type StudioTaskCommands } from './studioTaskState';
import type { StudioScene } from "../model/types";

const conciseStoryboardFormat = `【05最终输出格式】
以下格式优先，前文要求保留完整原片观察表的部分仅用于核对。输出按以下顺序：
### 视频总体风格
一到两句说明拍摄质感、空间、主光、色调与节奏。
### 分镜分析
#### 分镜一（00:00–00:02）
- 画面风格：只写本镜与全片风格不同或需要复现的光线、背景和道具。
- 主体：说明人物、商品及它们在画面中的位置；未入画的商品不用硬加。
- 动作描述：按起势、接触或移动、收势的顺序写一句，交代方向与可见的接触对象。
- 镜头变化：交代景别、机位、固定或运镜，以及有依据的切换；人物远离不等于拉镜。
- 人物神态：只写可见的视线及表情变化；脸部不可见或辨不清时简短注明。
按遮脸分镜页的时间码从早到晚对照相邻画面，结合原片核验帧确定真实切镜。示例时间仅说明写法，必须换成原片时间。连续一镜内有多个可确认的动作，就在同一镜的动作描述中按时序写清；候选切点和首中尾核验帧都不能直接当作切镜。只写可核实的原片内容，声音或转场影响复刻时补一句，证据不足的内容简记一次。
分镜分析之后依次写完整的【全片一致性】和【参考图制作要求】，两者均使用原有结束标记；参考图要求指定开场格时间、场景、光线、人物身份与商品外观。像素清晰度由07配置负责，分镜正文只注明构图所需的画幅。最后按已确认的生成参数写一条可执行的目标视频片段。在本地时间轴每行只标一个成片区间，正文用源镜号追溯原片，避免加入第二组秒数。依据目标人物和商品完成改编，保留明确的动作、景别、视线和收势。不要复述逐帧原片核对稿。`;

function storyboardVideoTarget(scene: StudioScene, nodeId: string) {
  const targetIds = new Set(scene.connections.filter(edge => edge.from === nodeId).map(edge => edge.to));
  return scene.nodes.find(node => {
    const settings = compilerSettings(node);
    return targetIds.has(node.id) && settings.beikeScriptOnly === true &&
      (settings.beikePromptCompiler === true || settings.beikeInlineVideoPrompt === true);
  });
}

export function storyboardAnalysisInstruction(scene: StudioScene, nodeId: string, prompt: string): string {
  const target = storyboardVideoTarget(scene, nodeId);
  if (!target) return prompt;
  const settings = compilerSettings(target);
  const channel = studioChannels().find(item => item.kind === 'video' && (item.id === settings.model || item.route === settings.model));
  if (!channel) throw new Error('请先在07选择支持全能参考的视频模型，再运行05');
  const base = getGatewayClientBaseUrl(channel.route);
  if (!videoModes(channel.modelId, base).some(mode => mode.id === 'omni')) throw new Error('07当前模型不支持全能参考，请更换后再运行05');
  const { resolution } = studioCompilerParameters(target);
  const duration = Number(String(settings.duration || '15s').trim().replace(/(?:s|秒)$/, ''));
  if (!videoDurationOptions(channel.modelId, resolution, 'omni', base).includes(duration)) {
    throw new Error(`07所选视频模型在${resolution}全能参考下不支持${duration}秒，请调整07时长或模型后再运行05`);
  }
  return `${prompt}

【07当前生成参数】
视频模型：${channel.modelId}；模式：全能参考；分辨率：${resolution}；当前片段：${String(target.prompt || '').match(/【使用片段[：:]\s*(\d+)】/)?.[1] || '01'}；目标时长：单条 ${duration} 秒。
此处已确认模型兼容所选时长。原片测量值只用于源片观察，成片时间轴按上述整数秒执行。原片略短就延长自然收势，略长就取舍重复停顿；不要改变动作速度或把目标时长标为待确认。素材齐全时必须输出闭合的【视频片段 NN｜时长 X 秒】及【视频片段结束】，逐行自检时间轴连续覆盖目标时长。只把确实缺失的素材或无法兼容的动作记入观察说明。\n\n${conciseStoryboardFormat}${settings.beikeWardrobeStage==='video'
  ? '\n按新版交接输出：06制作白底试穿三视图，05无需输出【参考图制作要求】。全片一致性和成片分镜用具体文字写清场景、光线、目标商品和动作。'
  : ''}`;
}

export function validateStoryboardAnalysis(scene: StudioScene, nodeId: string, text: string) {
  const target = storyboardVideoTarget(scene, nodeId);
  if (!target) return;
  const settings = compilerSettings(target);
  try {
    const singleWardrobe=settings.beikeWardrobeStage==='video';
    if (settings.beikeStoryboardSceneSourceId&&!singleWardrobe) omniCopyReferenceInputs([text], '');
    const selection = String(target.prompt || '').match(/【使用片段[：:]\s*\d+】/g)?.join('\n') || '';
    const inputs = omniCopyVideoInputs([text], selection, { analysisIndex: 0, singleWardrobe });
    const duration = Number(String(settings.duration || '15s').trim().replace(/(?:s|秒)$/, ''));
    if (inputs.duration !== duration) throw new Error(`片段时长为${inputs.duration}秒，07选择了${duration}秒`);
  } catch (error) {
    throw Object.assign(new Error(`05 的分镜交接不完整：${error instanceof Error ? error.message : '输出格式不完整'}。`), { submissionSettled: true });
  }
}

export function recoverStudioTextNode(projectId:string,node:StudioScene['nodes'][number]):StudioScene['nodes'][number] {
  if(node.type!=='text-node')return node;
  const nodeSettings=node.settings as Record<string,unknown> || {};
  try {
    const stored=readCanvasTextOperation({projectId,nodeId:node.id});
    const saved=nodeSettings.beikeTextResultRequired && node.beikeTextOperationId && stored?.id!==node.beikeTextOperationId ? undefined : stored;
    const unknown=saved?.status==='pending' || node.beikeTextRecoveryRequired || nodeSettings.textNodeIsAnalyzing;
    if(!unknown)return node;
    return {...node,beikeTextOperationId:saved?.id || node.beikeTextOperationId,beikeTextRecoveryRequired:true,
      settings:{...nodeSettings,textNodeIsAnalyzing:false,beikeTextRunError:nodeSettings.beikeCoverPromptWriter === true ? '封面提示词结果待核对，可查询原请求回执' : '上次文本或05分析结果待核对，再次运行将查询原回执，不会重新调用模型'}};
  } catch {
    return {...node,beikeTextRecoveryRequired:true,settings:{...nodeSettings,textNodeIsAnalyzing:false,beikeTextRunError:'原文本记录暂不可读，请恢复存储后查询，不会重新提交'}};
  }
}

/** Explicit node correlation prevents overlapping text runs from borrowing another node's identity. */
export async function studioTextRequest(projectId:string,payload:Record<string,unknown>,signal:AbortSignal,commands:StudioTaskCommands,save:(scene:StudioScene)=>Promise<void>) {
  const supplied=payload.beikeTextContext as Partial<CanvasTextContext>|undefined;
  if(!supplied || typeof supplied.nodeId!=='string' || typeof supplied.runId!=='string')throw new Error('无法核对原文本节点，未提交模型请求');
  const node=commands.read().nodes.find(node=>node.id===supplied.nodeId && node.type==='text-node');
  if(!node)throw new Error('原文本节点已不存在，未提交模型请求');
  const context:CanvasTextContext={projectId,nodeId:node.id,runId:supplied.runId,
    previousOperationId:typeof supplied.previousOperationId==='string'?supplied.previousOperationId:undefined,recoveryOnly:supplied.recoveryOnly===true,
    submitNew: supplied.submitNew === true,
    acceptSettledIncomplete: supplied.acceptSettledIncomplete === true,
    onOperation:async id=>{
      const current=commands.read().nodes.find(row=>row.id===node.id);
      if(!current)throw new Error('原文本节点已不存在');
      if (context.submitNew && node.beikeTextOperationId === context.runId && current.beikeTextOperationId !== id) throw new Error('分镜分析已被新任务替换');
      commands.update(node.id,studioNodeTaskId(current),{beikeTextOperationId:id,beikeTextRecoveryRequired:true,settings:{beikeTextUnconfirmedFinal:false}});
      await save(commands.read());
    }};
  try {return await canvasChatRequest(payload,signal,context);}
  catch(error) {
    if(error instanceof Error && ('submissionRejected' in error || 'submissionSettled' in error)) {
      const current=commands.read().nodes.find(row=>row.id===node.id);
      if(current && (!context.submitNew || current.beikeTextOperationId===context.runId)){commands.update(node.id,studioNodeTaskId(current),{beikeTextRecoveryRequired:false});await save(commands.read());}
    }
    throw error;
  }
}

/** Query before loading references or validating today's models; an old receipt owns its inputs. */
export async function recoverStudioTextRun(
  projectId: string, nodeId: string, commands: StudioTaskCommands, save: (scene: StudioScene) => Promise<void>,
  signal = new AbortController().signal, recoveryOnly = false,
): Promise<boolean> {
  const node=commands.read().nodes.find(node=>node.id===nodeId && node.type==='text-node');
  if(!node)return false;
  const stored=readCanvasTextOperation({projectId,nodeId});
  const isStoryboard = (node.settings as Record<string, unknown> | undefined)?.beikeTextResultRequired === true;
  const saved=isStoryboard && node.beikeTextOperationId && stored?.id!==node.beikeTextOperationId ? undefined : stored;
  if(!recoveryOnly && saved?.status!=='pending' && !node.beikeTextRecoveryRequired)return false;
  const originalText=(node.settings as Record<string,unknown>|undefined)?.text;
  const operationId=saved?.id || (typeof node.beikeTextOperationId==='string'?node.beikeTextOperationId:undefined);
  const data=await requestCanvasText(()=>{throw new Error('恢复不提交新请求')},{projectId,nodeId,runId:crypto.randomUUID(),
    previousOperationId:operationId,recoveryOnly:true, exactReceipt:isStoryboard,
    acceptSettledIncomplete: Boolean((node.settings as Record<string, unknown> | undefined)?.beikeBatchCoverWriter ||
      (node.settings as Record<string, unknown> | undefined)?.beikeTextResultRequired)},signal).catch(async error=>{
    if(error instanceof Error && ('submissionRejected' in error || 'submissionSettled' in error || 'unconfirmedFinal' in error)) {
      const current=commands.read().nodes.find(row=>row.id===nodeId);
      if(current && current.beikeTextOperationId===node.beikeTextOperationId &&
          (!('operationId' in error) || error.operationId===operationId)){
        commands.update(nodeId,studioNodeTaskId(current),{
          beikeTextOperationId:operationId,beikeTextRecoveryRequired:false,errorMsg:error.message,
          settings:{textNodeIsAnalyzing:false,beikeTextUnconfirmedFinal:'unconfirmedFinal' in error,beikeTextRunError:error.message},
        });
        await save(commands.read());
      }
    }
    throw error;
  });
  const choices=data.choices as Array<{message?:{content?:unknown}}>|undefined;
  const text=typeof data.text==='string'?data.text:choices?.[0]?.message?.content;
  if(typeof text!=='string'||!text.trim())throw new Error('原回执没有可恢复的文本，请核对原操作');
  const current=commands.read().nodes.find(node=>node.id===nodeId);
  if(!current || current.beikeTextOperationId!==node.beikeTextOperationId || (current.settings as Record<string,unknown>|undefined)?.text!==originalText)throw new Error('文本已修改，原回执未覆盖新内容');
  const writer = current.settings as Record<string, unknown> | undefined;
  if (writer?.beikeLayerLocked === true) throw new Error('节点已锁定，原回执仍可查询');
  const coverWriter = writer?.beikeBatchCoverWriter === true;
  const draft = writer?.beikeCoverDraftRequest as Partial<CoverDraftInputs> | undefined;
  if (coverWriter && !isCurrentCoverTextOperation(operationId)) {
    commands.update(nodeId, studioNodeTaskId(current), {
      beikeTextOperationId: operationId,
      beikeTextRecoveryRequired: false,
      settings: { textNodeIsAnalyzing: false },
    });
    await save(commands.read());
    throw new Error('旧版提示词回执已核对，请重新执行以使用新版素材');
  }
  let recovered = text;
  if (!coverWriter) {
    try { validateStoryboardAnalysis(commands.read(), nodeId, text); }
    catch (error) {
      const message = error instanceof Error ? error.message : '05 分镜输出不完整';
      commands.update(nodeId, studioNodeTaskId(current), {
        beikeTextRecoveryRequired: false, errorMsg: message,
        settings: { textNodeIsAnalyzing: false, beikeTextRunError: message },
      });
      await save(commands.read());
      throw error;
    }
  }
  if (coverWriter) {
    try {
      if (!draft?.sourceUrl || typeof draft.offset !== 'number') throw new Error('原回执缺少商品图或轮换信息，请重新撰写');
      recovered = formatCoverSkillReply(text, draft.exactTitle, {
        offset: draft.offset, used: draft.used, title: draft.exactTitle ?? draft.title, ratio: draft.ratio,
      });
      validateCoverPromptFormat(recovered, draft.exactTitle, true);
    } catch (error) {
      const message = error instanceof Error ? error.message : '原提示词回执不符合版式要求';
      commands.update(nodeId, studioNodeTaskId(current), {
        beikeTextRecoveryRequired: false,
        errorMsg: message,
        settings: { textNodeIsAnalyzing: false, beikeTextRunError: message },
      });
      await save(commands.read());
      throw error;
    }
  }
  commands.update(nodeId,studioNodeTaskId(current),{
    errorMsg: undefined, isGenerating: false,
    content: recovered, beikeTextOperationId: operationId, beikeTextRecoveryRequired: false,
    settings:{text: recovered, textNodeDisplayText: recovered, beikeTextHtml: undefined, error: undefined, isGenerating: false, ...(coverWriter ? {
      beikeCoverSourceUrl: draft?.sourceUrl,
      beikeBatchCoverLayout: coverLayoutId(recovered),
    } : {}),
      aiGenerated:true,_chatCompletedAt:typeof writer?.beikeWardrobeAnalysisStartedAt==='number'?writer.beikeWardrobeAnalysisStartedAt:Date.now(),
      textNodeIsAnalyzing:false,beikeTextRunError:undefined}});
  await save(commands.read());return true;
}
