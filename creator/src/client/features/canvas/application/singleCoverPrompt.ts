import { getMultimodalClientOverrides } from '@client/shared/api/gatewayClient';
import { usageDigest } from '@client/shared/utils/usageScope';
import { saveCanvasProjects, useCanvasStore } from '../store/useCanvasStore';
import { canReference, canReferenceVideo, isTextSource } from "../model/canvasGraph";
import { mediaData } from './canvasNodeFactory';
import { requestCanvasText } from './canvasTextRequest';
import {
  batchCoverLayouts, batchCoverSkill, coverLayoutInstructions, coverPromptFormat, coverSquareSafeArea,
  formatCoverSkillReply, isCurrentCoverTextOperation, newCoverTextOperationId, validateCoverPromptFormat,
} from "../model/coverBatch";
import { commerceBriefPlaceholder, validateNativeCommerceInputs } from "../model/creativeWorkflowProjects";
import { sortStudioMediaReferences } from "../model/studioConnections";
import type { CanvasNode } from "../model/types";

type CoverPromptRun = {
  projectId: string;
  nodeId: string;
  model: string;
  upstreamModel: string;
  ratio?: '3:4' | '1:1';
  signal: AbortSignal;
};

function readInputs(projectId: string, nodeId: string) {
  const project = useCanvasStore.getState().projects.find(item => item.id === projectId);
  const node = project?.nodes.find(item => item.id === nodeId);
  if (!node || !project || node.layerLocked) throw new Error('封面提示词节点已锁定或不存在');
  const sources = (node.referenceNodeIds || []).flatMap(id => project.nodes.filter(source => source.id === id));
  const ordered = sortStudioMediaReferences(
    sources.filter(source => canReference(source) || canReferenceVideo(source)),
    node.studioRaw?.settings,
    source => source.videoUrl || source.imageUrl,
  );
  const style = ordered.find(source => source.imageUrl && !source.videoUrl &&
    (source.id === projectId + '-reference' || (source.id.endsWith('-reference') &&
      sources.some(item => item.id === source.id.replace(/-reference$/, '-product')))));
  const media = style ? [...ordered.filter(source => source !== style), style] : ordered;
  const upstream = sources.filter(isTextSource).map(source => source.content?.trim())
    .filter(value => value && value !== commerceBriefPlaceholder).join('\n\n');
  return { project, node, media, style, upstream };
}

export async function runSingleCoverPrompt({ projectId, nodeId, model, upstreamModel, ratio, signal }: CoverPromptRun) {
  const inputs = readInputs(projectId, nodeId);
  const { node, media, style, upstream } = inputs;
  const instruction = [upstream && `上游文本：\n${upstream}`, node.textPrompt || ''].filter(Boolean).join('\n\n');
  const original = node.content;
  const previous = isCurrentCoverTextOperation(node.coverPromptOperationId) && (!node.coverSourceUrl || node.coverSourceUrl === media[0]?.imageUrl)
    ? original?.match(/^画幅与构图[：:][^\n]*\b(PHONE-\d{2})\b/im)?.[1]?.toUpperCase() : undefined;
  const preferred = node.textPrompt?.match(/(?:^|\n)\s*(?:版式[：:]|(?:请)?(?:使用|用|指定))\s*(PHONE-\d{2})\b/im)?.[1]?.toUpperCase();
  if (preferred && !batchCoverLayouts.some(layout => layout.id === preferred)) throw new Error('没有找到这个手机版式编号');
  const lockedTitle = [node.textPrompt, upstream].filter(Boolean).map(value => (value || '').split(/\r?\n/)
    .flatMap(line => /^(?:主标题|副标题)[：:]\s*(.+)$/.exec(line.trim())?.[1] ?? []).join('')).find(Boolean);
  const selection = { offset: 0, preferred, previous, title: lockedTitle, ratio: ratio || '3:4' };
  const keyFor = (inputs: ReturnType<typeof readInputs>) => usageDigest(JSON.stringify([
    inputs.node.textPrompt, inputs.upstream, inputs.media.map(source => [source.id, source.imageUrl, source.videoUrl, source.originalFileName]), model, ratio,
  ]));
  const inputKey = keyFor(inputs);
  const runId = newCoverTextOperationId();
  const patch = (updates: Partial<CanvasNode>) => useCanvasStore.getState().updateNode(projectId, nodeId, updates);
  let operationId: string | undefined;
  let operationInput: unknown;
  try {
    const data = await requestCanvasText(async () => {
      const live = readInputs(projectId, nodeId);
      if (keyFor(live) !== inputKey) throw new Error('封面素材或标题已更改，请重新生成');
      validateNativeCommerceInputs(live.project, nodeId);
      if (!batchCoverSkill || media.length !== (style ? 2 : 1) || !media[0].imageUrl || media.some(source => source.videoUrl)) {
        throw new Error('请连接一张目标商品图');
      }
      const overrides = getMultimodalClientOverrides(model);
      const content: Array<Record<string, unknown>> = [{
        type: 'text',
        text: `根据以下要求生成可直接使用的文字，仅返回正文。\n\n${instruction || '描述所连接的素材。'}${media[0].originalFileName ? `\n商品原文件名（仅作原标题线索）：${media[0].originalFileName}` : ''}`,
      }];
      for (const source of media) {
        const url = source.imageUrl;
        if (!url) continue;
        const resolved = new URL(url, location.origin);
        const reference = resolved.origin === location.origin || node.textBase64Image
          ? await mediaData(url, 'image', signal) : resolved.href;
        content.push({ type: 'image_url', image_url: { url: reference } });
      }
      const effort = node.textReasoningEffort;
      return {
        model: upstreamModel, ...overrides,
        messages: [
          { role: 'system', content: [
            batchCoverSkill.prompt, coverPromptFormat,
            coverLayoutInstructions(selection),
            style && '第二张图片是用户提供的风格参考，只观察排版、光线和色调。商品品类、可见面和外观一律以第一张商品图为准。在正文只用 @图片1 指代商品，生成阶段将另行接入目录中选定的版式样张。',
            ratio === '1:1' && coverSquareSafeArea,
            '当前仅执行画布提示词撰写。按上面的 JSON 字段填写完整的绘图设计。titleLines 按实际排版逐行填写，每行只列一次。以 @图片1 指代本次商品图。优先沿用用户提供的原标题主题，其次从文件名提取主题线索。体验或售后只有被选为本次唯一主线时才可写成中性问题，不当成事实。自动改写时副标题只补充同一主题，缺少关联信息就省略。不要用构图中的拍摄方式替换原标题主题。若用户以「主标题：」或「副标题：」指定上图文字，逐字保留相应文案。自动改写时用主题短句作为主标题，型号优先放小字，不补「性能旗舰」等无依据标签。输入不足或商品有歧义时，在 JSON 的 error 字段说明原因。在 layout 字段填写实际选择的 PHONE 编号，供下次换版识别，编号不是上图文字。禁止输出文件名或代码围栏。',
          ].filter(Boolean).join('\n\n') },
          { role: 'user', content },
        ],
        response_format: { type: 'json_object' }, max_tokens: 8192,
        ...(effort && effort !== 'auto' ? { reasoning_effort: effort === 'xhigh' || effort === 'max' ? 'high' : effort } : {}),
        ...(node.textWebSearch ? { canvasWebSearch: true } : {}),
      };
    }, {
      usageModel: model, projectId, nodeId, runId,
      previousOperationId: node.textOperationId, recoveryOnly: node.textRecoveryRequired, acceptSettledIncomplete: true,
      onOperation: async id => {
        operationId = id;
        const current = readInputs(projectId, nodeId).node;
        operationInput = id === runId ? inputKey : current.textOperationId === id ? current.coverPromptInputKey : undefined;
        if (current.textOperationId === id && current.textRecoveryRequired) return;
        patch({
          textOperationId: id, textRecoveryRequired: true,
          coverPromptInputKey: typeof operationInput === 'string' ? operationInput : undefined,
        });
        await saveCanvasProjects();
      },
    }, signal);
    const latest = readInputs(projectId, nodeId);
    if (latest.node.textOperationId !== operationId) throw new Error('封面提示词任务已变更，请重新核对');
    patch({ textRecoveryRequired: false });
    if (latest.node.content !== original || keyFor(latest) !== inputKey) throw new Error('封面输入已更改，请重新生成');
    if ((ratio || operationInput) && operationInput !== inputKey) throw new Error('已核对上一份提示词，请按当前设置重新生成');
    if (!isCurrentCoverTextOperation(operationId)) throw new Error('旧版提示词回执已核对，请重新撰写以使用新版素材');
    const choices = data.choices as Array<{ message?: { content?: string } }> | undefined;
    const result = typeof data.text === 'string' ? data.text : choices?.[0]?.message?.content;
    if (!result?.trim()) throw new Error('模型没有返回可显示的正文');
    if (result.trim().startsWith('NEED_INPUT:')) throw new Error(result.trim().slice('NEED_INPUT:'.length).trim());
    const formatted = formatCoverSkillReply(result, lockedTitle, selection);
    validateCoverPromptFormat(formatted, lockedTitle);
    const content = /@图片1(?!\d)/.test(formatted) ? formatted : `以 @图片1 为商品外观基准，保留实物结构和配色。\n\n${formatted}`;
    patch({ content, status: 'success', coverSourceUrl: media[0]?.imageUrl, coverPromptOperationId: operationId,
      textHtml: undefined, textRecoveryRequired: false });
    await saveCanvasProjects();
  } catch (cause) {
    if (cause instanceof Error && ('submissionRejected' in cause || 'submissionSettled' in cause)) {
      patch({ textRecoveryRequired: false, status: 'error', errorMessage: cause.message });
      await saveCanvasProjects();
    }
    if (cause instanceof Error) cause.message = cause.message.replace('原文本或05分析结果', '封面提示词结果');
    throw cause;
  }
}
