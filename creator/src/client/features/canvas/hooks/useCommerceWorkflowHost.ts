import { studioChannels } from '@client/features/canvas/application/studioGeneration';
import {
registerCanvasWorkflowHost,
type CanvasWorkflowRequest,
type CanvasWorkflowRun,
type CanvasWorkflowStatus,
} from '@client/shared/workspace/canvasWorkspace';
import { useEffect,useRef } from 'react';
import { commerceBriefPlaceholder } from "../model/creativeWorkflowProjects";
import { compilerSettings, studioNodeMedia } from "../model/studioConnections";
import { selectStudioModelFor } from "../application/studioHostRuntime";
import { stopStudioTask,studioNodeTaskId,type StudioTaskCommands } from "../application/studioTaskState";
import type { CanvasNode,CanvasProject,StudioScene } from '../model/types';
import { saveCanvasProjects,useCanvasStore } from '../store/useCanvasStore';
import { buildCoverMediaPatch,nodeMedia,persistAssistantMedia,stripWorkflowNoteSuffix } from '../application/coverWorkflowMedia';

type CommerceKind = 'workshop' | 'sales';

function hasEdge(project: CanvasProject, fromNode?: CanvasNode, toNode?: CanvasNode): boolean {
  if (!fromNode || !toNode) return false;
  return Boolean(
    toNode.referenceNodeIds?.includes(fromNode.id)
    || project.edges?.some((edge) => edge.sourceNodeId === fromNode.id && edge.targetNodeId === toNode.id)
    || project.studioScene?.connections.some((conn) => conn.from === fromNode.id && conn.to === toNode.id),
  );
}

function readNodeRatio(node: CanvasNode | undefined, fallback: string): string {
  const settings = node?.studioRaw ? compilerSettings(node.studioRaw) : undefined;
  const raw = node?.drawing?.aspect || node?.aspectRatio || settings?.aspectRatio || settings?.ratio;
  return typeof raw === 'string' && raw.trim() ? raw.trim().slice(0, 16) : fallback;
}

function readBriefContent(node: CanvasNode | undefined, studioNode?: StudioScene['nodes'][number]): string {
  const settings = studioNode ? compilerSettings(studioNode) : node?.studioRaw ? compilerSettings(node.studioRaw) : undefined;
  const raw = String(settings?.text ?? studioNode?.content ?? node?.content ?? '')
    .replace(commerceBriefPlaceholder, '')
    .trim();
  return raw;
}

function readTextResult(scene: StudioScene, nodeId: string): string {
  const node = scene.nodes.find((item) => item.id === nodeId);
  if (!node) return '';
  const settings = compilerSettings(node);
  return String(settings.textNodeDisplayText || settings.text || node.content || '').trim();
}

function findCommerceNodes(project: CanvasProject, kind: CommerceKind) {
  const { nodes } = project;
  const product =
    nodes.find((node) => node.id === `${project.id}-product`) ??
    nodes.find((node) => node.id.endsWith('-product') && (node.type === 'image' || node.type === 'file'));
  const stem = product?.id.endsWith('-product') ? product.id.slice(0, -'-product'.length) : project.id;
  const find = (suffix: string) =>
    nodes.find((node) => node.id === `${stem}-${suffix}`) ??
    nodes.find((node) => node.id.endsWith(`-${suffix}`));
  const brief = find('brief');
  if (kind === 'workshop') {
    return {
      stem,
      product,
      brief,
      design: find('design'),
      image: find('image'),
      copy: find('copy'),
    };
  }
  return {
    stem,
    product,
    brief,
    script: find('script'),
    keyframe: find('keyframe'),
    video: find('video'),
    spoken: find('spoken'),
    voice: find('voice'),
  };
}

/**
 * 商品图文（workshop）与商品短片（sales）工作流的无界面宿主。
 * 助手仅负责写入商品素材与商品事实摘要，所有绘图/分镜/文案提示词均由画布上的工作流节点构建。
 */
export function useCommerceWorkflowHost(
  project: CanvasProject,
  commands: StudioTaskCommands,
  onFocusNode?: (nodeId: string) => void,
) {
  const rawKind = project.nativeCommerce?.kind;
  const kind: CommerceKind | undefined = rawKind === 'workshop' || rawKind === 'sales' ? rawKind : undefined;
  const projectId = project.id;
  const live = useRef({ commands, onFocusNode });
  live.current = { commands, onFocusNode };

  useEffect(() => {
    if (!kind) return undefined;
    let disposed = false;
    let activeRun: AbortController | null = null;
    const readProject = () => useCanvasStore.getState().projects.find((item) => item.id === projectId);

    const resolveModels = (scene: StudioScene | undefined, ids: Record<string, string | undefined>) => {
      const channels = studioChannels();
      const pick = (nodeType: string, id: string | undefined, settingKey: string) => {
        if (!id) return undefined;
        const sNode = scene?.nodes.find((item) => item.id === id);
        const sSettings = sNode ? compilerSettings(sNode) : undefined;
        const route = selectStudioModelFor(nodeType, sSettings?.[settingKey], channels);
        const found = channels.find((ch) => ch.id === route);
        return found ? { id: route, name: found.name } : undefined;
      };
      return {
        text: pick('text-node', ids.text, 'textNodeChatModel'),
        secondaryText: pick('text-node', ids.secondaryText, 'textNodeChatModel'),
        image: pick('gen-image', ids.image, 'model'),
        video: pick('gen-video', ids.video, 'model'),
        speech: pick('gen-speech', ids.speech, 'model'),
      };
    };

    const status = (): CanvasWorkflowStatus => {
      const current = readProject();
      const active = !disposed && activeRun !== null;
      if (!current) {
        return { kind, ready: false, running: active, ratio: kind === 'sales' ? '9:16' : '3:4', hasProduct: false, hasStyle: false };
      }
      const scene = live.current.commands.read();
      const found = findCommerceNodes(current, kind);
      const studioBrief = scene.nodes.find((item) => item.id === found.brief?.id);
      const briefText = readBriefContent(found.brief, studioBrief);

      if (kind === 'workshop') {
        const models = resolveModels(scene, {
          text: found.design?.id,
          secondaryText: found.copy?.id,
          image: found.image?.id,
        });
        const sceneLinked =
          hasEdge(current, found.product, found.design) &&
          hasEdge(current, found.brief, found.design) &&
          hasEdge(current, found.product, found.image) &&
          hasEdge(current, found.design, found.image);
        const copyLinked = hasEdge(current, found.brief, found.copy);
        return {
          kind: 'workshop',
          ready: Boolean(sceneLinked && models.text && models.image),
          copyReady: Boolean(copyLinked && models.secondaryText),
          running: active,
          ratio: readNodeRatio(found.image, '3:4'),
          hasProduct: Boolean(nodeMedia(found.product, '商品参考图')),
          hasStyle: false,
          hasBrief: Boolean(briefText),
          ...(briefText ? { title: briefText.slice(0, 200) } : {}),
          ...(models.text ? { textModel: models.text.name.slice(0, 200) } : {}),
          ...(models.image ? { imageModel: models.image.name.slice(0, 200) } : {}),
        };
      }

      const models = resolveModels(scene, {
        text: found.script?.id,
        secondaryText: found.spoken?.id,
        image: found.keyframe?.id,
        video: found.video?.id,
        speech: found.voice?.id,
      });
      const videoLinked =
        hasEdge(current, found.product, found.script) &&
        hasEdge(current, found.brief, found.script) &&
        hasEdge(current, found.product, found.keyframe) &&
        hasEdge(current, found.script, found.keyframe) &&
        hasEdge(current, found.keyframe, found.video) &&
        hasEdge(current, found.script, found.video);
      const spokenLinked = hasEdge(current, found.brief, found.spoken);
      return {
        kind: 'sales',
        ready: Boolean(videoLinked && models.text && models.image && models.video),
        spokenReady: Boolean(spokenLinked && models.secondaryText),
        running: active,
        ratio: readNodeRatio(found.video, '9:16'),
        hasProduct: Boolean(nodeMedia(found.product, '商品参考图')),
        hasStyle: false,
        hasBrief: Boolean(briefText),
        ...(briefText ? { title: briefText.slice(0, 200) } : {}),
        ...(models.text ? { textModel: models.text.name.slice(0, 200) } : {}),
        ...(models.image ? { imageModel: models.image.name.slice(0, 200) } : {}),
        ...(models.video ? { videoModel: models.video.name.slice(0, 200) } : {}),
        ...(models.speech ? { speechModel: models.speech.name.slice(0, 200) } : {}),
      };
    };

    const stopActiveNodes = () => {
      const current = readProject();
      if (!current) return;
      const found = findCommerceNodes(current, kind);
      const targetIds = new Set(
        [found.design?.id, found.image?.id, found.copy?.id, found.script?.id, found.keyframe?.id, found.video?.id, found.spoken?.id, found.voice?.id]
          .filter((id): id is string => Boolean(id)),
      );
      for (const node of live.current.commands.read().nodes) {
        if (!targetIds.has(node.id)) continue;
        const settings = compilerSettings(node);
        if (!node.isGenerating && !settings.textNodeIsAnalyzing) continue;
        const taskId = studioNodeTaskId(node);
        if (taskId) {
          stopStudioTask(taskId);
          live.current.commands.stop(node.id, taskId);
        } else {
          live.current.commands.update(node.id, undefined, {
            isGenerating: false,
            settings: { textNodeIsAnalyzing: false, isGenerating: false },
          });
        }
      }
    };

    const stop = () => {
      activeRun?.abort();
      stopActiveNodes();
    };

    const focus = (nodeId?: string) => {
      const current = readProject();
      if (!current) return;
      const found = findCommerceNodes(current, kind);
      const target = nodeId || (kind === 'workshop' ? found.image?.id || found.design?.id : found.video?.id || found.script?.id) || found.product?.id;
      if (!target) return;
      live.current.commands.focus?.(target);
      live.current.onFocusNode?.(target);
    };

    const runSingle = async (request: CanvasWorkflowRequest, report: (run: Partial<CanvasWorkflowRun>) => void) => {
      if (disposed) {
        report({ stage: 'stopped', error: '画布已切换，已取消本轮执行' });
        return;
      }
      const current = readProject();
      if (activeRun || !current) {
        report({ stage: 'error', error: activeRun ? '当前工作流正在运行中，请稍后再试' : '画布项目不存在' });
        return;
      }

      const run = new AbortController();
      activeRun = run;
      const { signal } = run;
      const { commands: liveCommands, onFocusNode: focusCallback } = live.current;
      const found = findCommerceNodes(current, kind);

      const patchNode = (
        node: CanvasNode,
        updates: Partial<CanvasNode>,
        studioSettings?: Record<string, unknown>,
        studioUpdates?: Partial<StudioScene['nodes'][number]>,
      ) => {
        useCanvasStore.getState().updateNode(projectId, node.id, updates);
        const studioNode = liveCommands.read().nodes.find((item) => item.id === node.id);
        if (!studioNode) return;
        liveCommands.update(node.id, studioNodeTaskId(studioNode), {
          ...(updates.imageUrl !== undefined ? { imageUrl: updates.imageUrl, content: updates.imageUrl } : {}),
          ...(updates.content !== undefined && updates.imageUrl === undefined ? { content: updates.content } : {}),
          ...studioUpdates,
          ...(studioSettings ? { settings: { ...compilerSettings(studioNode), ...studioSettings } } : {}),
        });
      };

      try {
        const existingBrief = stripWorkflowNoteSuffix(
          readBriefContent(found.brief, liveCommands.read().nodes.find((item) => item.id === found.brief?.id)),
        );
        const incomingBrief = stripWorkflowNoteSuffix(request.brief?.trim() || existingBrief || request.title?.trim() || '');
        const finalBrief = [incomingBrief, request.note?.trim() && `补充要求：${request.note.trim()}`].filter(Boolean).join('\n\n');
        if (!finalBrief) {
          throw new Error('请提供商品信息与核心卖点（或在画布「商品信息与创作要求」节点中填写）');
        }
        if (!found.brief) throw new Error('工作流缺少「商品信息与创作要求」节点');
        patchNode(found.brief, { content: finalBrief }, { aiGenerated: false, text: finalBrief, textNodeDisplayText: finalBrief });

        const runTextNode = async (id: string) => {
          if (!liveCommands.runText) throw new Error('画布文本节点执行器未就绪');
          await liveCommands.runText(id, signal);
        };

        if (kind === 'workshop') {
          const stage = request.stage === 'scene' || request.stage === 'copy' ? request.stage : 'all';
          const needScene = stage === 'all' || stage === 'scene';
          const needCopy = stage === 'all' || stage === 'copy';

          if (needScene) {
            if (!found.product || !found.design || !found.image) {
              throw new Error('商品图文工作流缺少商品图、场景提示词或图片生成节点');
            }
            const productMedia = request.product
              ? await persistAssistantMedia(request.product, signal)
              : nodeMedia(found.product, '商品参考图');
            if (!productMedia) throw new Error('请在对话中附上一张商品参考图，或在画布「商品参考图」节点上传');
            const mediaPatch = buildCoverMediaPatch(found.product, productMedia);
            patchNode(found.product, mediaPatch.canvasUpdates, mediaPatch.studioSettings, mediaPatch.studioUpdates);
            if (request.ratio) {
              patchNode(
                found.image,
                { aspectRatio: request.ratio, ...(found.image.drawing ? { drawing: { ...found.image.drawing, aspect: request.ratio } } : {}) },
                { aspectRatio: request.ratio, ratio: request.ratio },
              );
            }
          }
          await saveCanvasProjects();
          signal.throwIfAborted();

          let resultUrl: string | undefined;
          let textExcerpt: string | undefined;

          if (needScene && found.design && found.image) {
            focusCallback?.(found.design.id);
            report({ stage: 'prompting', stepLabel: '正在由场景设计节点构建生图提示词…', focusNodeId: found.design.id });
            await runTextNode(found.design.id);
            signal.throwIfAborted();

            focusCallback?.(found.image.id);
            report({ stage: 'rendering', stepLabel: '正在生成商品场景图…', focusNodeId: found.image.id });
            const ok = await liveCommands.run(found.image.id, signal);
            signal.throwIfAborted();
            const sImage = liveCommands.read().nodes.find((item) => item.id === found.image!.id);
            resultUrl = (sImage && studioNodeMedia(sImage).url) || readProject()?.nodes.find((item) => item.id === found.image!.id)?.imageUrl;
            if (!ok || !resultUrl) throw new Error(String(sImage?.errorMsg || '商品场景图生成未完成，请重试'));
          }

          if (needCopy && found.copy && hasEdge(current, found.brief, found.copy)) {
            focusCallback?.(found.copy.id);
            report({
              stage: 'prompting',
              stepLabel: '正在由文案节点撰写商品发布文案…',
              focusNodeId: found.copy.id,
              ...(resultUrl ? { resultUrl } : {}),
            });
            try {
              await runTextNode(found.copy.id);
              textExcerpt = readTextResult(liveCommands.read(), found.copy.id).slice(0, 320) || undefined;
            } catch (err) {
              if (signal.aborted || stage === 'copy') throw err;
            }
          } else if (stage === 'copy') {
            throw new Error('商品发布文案节点未连接，请检查画布连线');
          }

          await saveCanvasProjects();
          report({
            stage: 'done',
            stepLabel: stage === 'copy' ? '发布文案已生成' : stage === 'scene' ? '商品场景图已生成' : '商品图文已全部生成',
            ...(resultUrl ? { resultUrl } : {}),
            ...(textExcerpt ? { textExcerpt } : {}),
            focusNodeId: resultUrl ? found.image?.id : found.copy?.id,
          });
          return;
        }

        const stage = request.stage === 'all' || request.stage === 'spoken' ? request.stage : 'video';
        const needVideo = stage === 'video' || stage === 'all';
        const needSpoken = stage === 'all' || stage === 'spoken';

        if (needVideo) {
          if (!found.product || !found.script || !found.keyframe || !found.video) {
            throw new Error('商品短片工作流缺少商品图、分镜、首帧或视频生成节点');
          }
          const productMedia = request.product
            ? await persistAssistantMedia(request.product, signal)
            : nodeMedia(found.product, '商品参考图');
          if (!productMedia) throw new Error('请在对话中附上一张商品参考图，或在画布「商品参考图」节点上传');
          const mediaPatch = buildCoverMediaPatch(found.product, productMedia);
          patchNode(found.product, mediaPatch.canvasUpdates, mediaPatch.studioSettings, mediaPatch.studioUpdates);
        }
        await saveCanvasProjects();
        signal.throwIfAborted();

        let keyframeUrl: string | undefined;
        let videoUrl: string | undefined;
        let audioUrl: string | undefined;
        let textExcerpt: string | undefined;

        if (needVideo && found.script && found.keyframe && found.video) {
          focusCallback?.(found.script.id);
          report({ stage: 'prompting', stepLabel: '正在由分镜节点构建短片脚本…', focusNodeId: found.script.id });
          await runTextNode(found.script.id);
          signal.throwIfAborted();

          focusCallback?.(found.keyframe.id);
          report({ stage: 'rendering', stepLabel: '正在生成短片首帧图…', focusNodeId: found.keyframe.id });
          const kfOk = await liveCommands.run(found.keyframe.id, signal);
          signal.throwIfAborted();
          const sKeyframe = liveCommands.read().nodes.find((item) => item.id === found.keyframe!.id);
          keyframeUrl = (sKeyframe && studioNodeMedia(sKeyframe).url) || readProject()?.nodes.find((item) => item.id === found.keyframe!.id)?.imageUrl;
          if (!kfOk || !keyframeUrl) throw new Error(String(sKeyframe?.errorMsg || '短片首帧图生成未完成，请重试'));

          focusCallback?.(found.video.id);
          report({
            stage: 'rendering',
            stepLabel: '正在生成商品短片视频…',
            focusNodeId: found.video.id,
            resultUrl: keyframeUrl,
          });
          const vidOk = await liveCommands.run(found.video.id, signal);
          signal.throwIfAborted();
          const sVideo = liveCommands.read().nodes.find((item) => item.id === found.video!.id);
          videoUrl = (sVideo && studioNodeMedia(sVideo).url) || readProject()?.nodes.find((item) => item.id === found.video!.id)?.videoUrl;
          if (!vidOk || !videoUrl) throw new Error(String(sVideo?.errorMsg || '商品短片视频生成未完成，请重试'));
        }

        if (needSpoken) {
          if (!found.spoken || !hasEdge(current, found.brief, found.spoken)) {
            if (stage === 'spoken') throw new Error('独立旁白节点未连接，请检查画布连线');
          } else {
            focusCallback?.(found.spoken.id);
            report({
              stage: 'prompting',
              stepLabel: '正在撰写独立旁白文稿…',
              focusNodeId: found.spoken.id,
              ...(keyframeUrl ? { resultUrl: keyframeUrl } : {}),
              ...(videoUrl ? { videoUrl } : {}),
            });
            await runTextNode(found.spoken.id);
            signal.throwIfAborted();
            textExcerpt = readTextResult(liveCommands.read(), found.spoken.id).slice(0, 320) || undefined;

            const models = resolveModels(liveCommands.read(), { speech: found.voice?.id });
            if (found.voice && hasEdge(current, found.spoken, found.voice) && models.speech) {
              focusCallback?.(found.voice.id);
              report({
                stage: 'rendering',
                stepLabel: '正在合成旁白配音…',
                focusNodeId: found.voice.id,
                ...(keyframeUrl ? { resultUrl: keyframeUrl } : {}),
                ...(videoUrl ? { videoUrl } : {}),
                ...(textExcerpt ? { textExcerpt } : {}),
              });
              const voiceOk = await liveCommands.run(found.voice.id, signal);
              signal.throwIfAborted();
              const sVoice = liveCommands.read().nodes.find((item) => item.id === found.voice!.id);
              const sVoiceSettings = sVoice ? compilerSettings(sVoice) : undefined;
              audioUrl = String(sVoiceSettings?.audioUrl || sVoice?.content || '').trim() || undefined;
              if (!voiceOk && stage === 'spoken') {
                throw new Error(String(sVoice?.errorMsg || '旁白配音合成未完成，请检查语音模型配置'));
              }
            }
          }
        }

        await saveCanvasProjects();
        report({
          stage: 'done',
          stepLabel: stage === 'spoken' ? '旁白已生成' : stage === 'all' ? '商品短片与旁白已全部生成' : '商品短片已生成',
          ...(keyframeUrl ? { resultUrl: keyframeUrl } : {}),
          ...(videoUrl ? { videoUrl } : {}),
          ...(audioUrl ? { audioUrl } : {}),
          ...(textExcerpt ? { textExcerpt } : {}),
          focusNodeId: videoUrl ? found.video?.id : found.voice?.id || found.spoken?.id,
        });
      } catch (error) {
        if (signal.aborted) {
          stopActiveNodes();
          report({ stage: 'stopped', error: '已停止本轮工作流执行' });
        } else {
          report({ stage: 'error', error: error instanceof Error ? error.message : '工作流执行失败' });
        }
      } finally {
        if (activeRun === run) activeRun = null;
      }
    };

    const unregister = registerCanvasWorkflowHost({ projectId, status, runSingle, stop, focus });
    return () => {
      stop();
      disposed = true;
      activeRun = null;
      unregister();
    };
  }, [kind, projectId]);
}
