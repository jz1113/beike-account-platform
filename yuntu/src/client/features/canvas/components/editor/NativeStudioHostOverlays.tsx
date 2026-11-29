import { useI18n } from '@client/shared/i18n';
import { describeServiceError, formatServiceError, type ServiceMessage } from '@client/shared/i18n/serviceError';
import { createPortal } from 'react-dom';
import { useCallback, useEffect, useMemo, useRef, useState, type MouseEvent, type ReactNode } from 'react';
import { History, ListTodo, X } from 'lucide-react';
import { hasVideoPromptRecovery } from '@client/shared/agent/videoPromptOperation';
import type { VideoPromptOptimization } from '@client/shared/agent/videoPromptOptimizer';
import { useAppStore } from '@client/store';
import { isImageTaskActive, isImageTaskFailed, isImageTaskSucceeded } from '@shared/domain/core/taskStatus';
import { useCommerceWorkflowHost } from '../../hooks/useCommerceWorkflowHost';
import { useCoverWorkflowHost } from '../../hooks/useCoverWorkflowHost';
import { NativeStudioCommandsContext, useNativeStudioCommands } from '../../hooks/useNativeStudioCommands';
import { compilerSettings, studioNodeLabel } from "../../model/studioConnections";
import {
  recoverStudioVideoPromptOperation,
  studioMatchingPromptOptimization,
  studioPromptBadge,
  studioPromptSkill,
} from "../../application/studioPromptOperation";
import { findStudioTask, prepareStudioRetry, stopStudioTask, studioNodeTaskId, studioProjectGenerationHistory, type StudioTaskCommands } from "../../application/studioTaskState";
import { applyStudioTaskResult } from "../../application/studioHostRuntime";
import type { CanvasProject, StudioScene } from '../../model/types';
import { videoWorkflowKind } from "../../model/videoWorkflowMigrations";
import { createW3CopyRunner, finishW3CopyVideo, w3PendingDelivery, type W3CopyStage } from "../../application/w3CopyRunner";
import {
  StudioPromptCompilerDialog,
  StudioStoryboardTools,
  VideoPromptOptimizationDetails,
  VideoPromptReviewDialog,
  VideoPromptSkillBadge,
} from '../video/StudioStoryboardDialog';
import { StudioGenerationHistory, CANCELLED_TASK_PREFIX } from "./StudioGenerationHistory";

export { StudioGenerationHistory } from "./StudioGenerationHistory";

/** Saving stays automatic; only failures need space over the canvas. */


function StudioW3Run({commands,enabled,onSave,scene}:{commands:StudioTaskCommands;enabled:boolean;scene?:StudioScene;onSave:(scene:StudioScene)=>Promise<void>}) {
  const { t } = useI18n();
  const save=useRef(onSave);save.current=onSave;
  const directRef=useRef(commands);directRef.current=commands;
  const locked=useRef(false);
  const [busy,setBusy]=useState(false),[stage,setStage]=useState<W3CopyStage|null>(null);
  const [error, setError] = useState<ServiceMessage>();
  const [runner]=useState(()=>createW3CopyRunner({
    commands:()=>directRef.current,
    save:scene=>save.current(scene),stopTask:stopStudioTask,finishVideo:finishW3CopyVideo,
  }));
  useEffect(()=>()=>{runner.cancel();},[runner]);
  const run=async(finishOnly=false)=>{
    if(locked.current)return;locked.current=true;setBusy(true);setError(undefined);
    try{await (finishOnly?runner.finish(setStage):runner.run(setStage));}
    catch (cause) {
      setError(cause instanceof Error && cause.name === 'AbortError'
        ? { key: 'canvasNodes.w3Run.stopped' }
        : describeServiceError(cause, 'canvasNodes.w3Run.failed'));
    }
    finally{locked.current=false;setBusy(false);}
  };
  if(!enabled)return null;
  const canFinish=!busy&&scene?.nodes.some(w3PendingDelivery);
  return <aside aria-label={t('canvasNodes.w3Run.title')} className="canvas-fixed-ui absolute bottom-16 right-4 z-30 w-52 text-xs text-stone-200">
    <div className="flex h-8 items-center justify-end gap-2">
      <button title={t('canvasNodes.w3Run.hint')} disabled={busy||canFinish} onClick={()=>void run()}
        className="h-8 flex-1 rounded-lg border border-white/15 bg-[#252527]/95 px-3 font-medium text-white hover:bg-[#353537] disabled:opacity-50">{t(busy ? 'canvasNodes.w3Run.running' : 'canvasNodes.w3Run.start')}</button>
      {busy && <button onClick={()=>runner.cancel()} title={t('canvasNodes.w3Run.stopHint')} className="h-8 rounded-lg border border-white/20 bg-[#252527] px-2">{t('canvasNodes.w3Run.stop')}</button>}
    </div>
    {(stage||error||canFinish) && <div className="mt-2 grid gap-2 rounded-lg border border-white/15 bg-[#202023]/95 p-3 shadow-lg">
      {stage&&!error&&<p role="status" aria-live="polite">{t(`canvasNodes.w3Run.stage.${stage}`)}</p>}
      {error&&<p role="alert" className="break-words text-red-300">{t(error.key, error.params)}</p>}
      {(!busy&&error&&stage==='delivery'||canFinish) && <button onClick={()=>void run(true)} className="rounded-lg border border-white/20 p-2">{t(error && stage === 'delivery' ? 'canvasNodes.w3Run.retry' : 'canvasNodes.w3Run.resume')}</button>}
    </div>}
  </aside>;
}

function StudioTasksDialog({projectId,commands,onStop,onRetry,onResume,onRecoverPrompt,onClose}:{
  projectId:string; onRecoverPrompt:(id:string)=>Promise<unknown>; commands:StudioTaskCommands; onStop:(id:string,taskId:string)=>Promise<void>;
  onRetry:(id:string,taskId:string)=>Promise<void>; onResume:(id:string,taskId:string)=>Promise<void>; onClose:()=>void;
}) {
  const { t } = useI18n();
  const tasks=useAppStore(state=>state.generationTasks);
  const sessions=useAppStore(state=>state.sessions);
  const [tab,setTab]=useState<'history'|'tasks'>('history');
  const [busy,setBusy]=useState<string[]>([]);
  const [error,setError]=useState<ServiceMessage>();
  const locks=useRef(new Set<string>());
  const scene=commands.read();
  const nodes=scene.nodes.filter(node=>['gen-image','gen-video'].includes(node.type));
  const historyReady=useAppStore(state=>state.generationHistoryReady);
  const entries=useMemo(()=>studioProjectGenerationHistory(projectId,scene,tasks,sessions),[projectId,scene,tasks,sessions]);
  const taskById=new Map(entries.map(entry=>[entry.id,entry.task]));
  const actionable=nodes.filter(node=>{
    const id=studioNodeTaskId(node),task=id?taskById.get(id):undefined;
    return !!(node.isGenerating || node.beikePromptRecoveryRequired || (node.type==='gen-video' && hasVideoPromptRecovery({projectId,nodeId:node.id,stage:'video'}))
      || (task && (isImageTaskActive(task.status) || task.submissionRecoveryRequired || isImageTaskFailed(task.status) || (node.beikeTaskStopped && task.resultUrl))));
  });
  async function run(id:string,action:()=>Promise<unknown>) {
    if(locks.current.has(id))return;
    locks.current.add(id);setBusy([...locks.current]);setError(undefined);
    try{await action();}
    catch(cause){setError(describeServiceError(cause));}
    finally{locks.current.delete(id);setBusy([...locks.current]);}
  }
  return <aside aria-label={t('canvas.generationHistory')} onKeyDown={event=>{if(event.key==='Escape'){event.stopPropagation();onClose();}}}
    className="flex min-h-0 w-full flex-col overflow-hidden border-r border-white/10 bg-[#121214] text-sm text-stone-200">
    <header className="flex h-[52px] shrink-0 items-center gap-1.5 px-3">
      <h2 className="mr-auto font-semibold">{t('canvas.generationHistory')}</h2>
      <button type="button" aria-pressed={tab==='tasks'} title={tab==='history'?t('canvasMedia.history.tasks'):t('canvasMedia.history.back')} aria-label={tab==='history'?t('canvasMedia.history.tasks'):t('canvasMedia.history.back')}
        className="rounded p-1.5 text-zinc-400 hover:bg-white/10 hover:text-white" onClick={()=>setTab(tab==='history'?'tasks':'history')}>
        {tab==='history'?<ListTodo size={15}/>:<History size={15}/>}
      </button>
      <button type="button" title={t('canvasMedia.history.close')} aria-label={t('canvasMedia.history.close')} className="rounded p-1.5 text-zinc-400 hover:bg-white/10 hover:text-white" onClick={onClose}>
        <X size={15}/>
      </button>
    </header>
    {tab==='history' ? <StudioGenerationHistory entries={entries} ready={historyReady}/> : <div className="grid min-h-0 content-start gap-3 overflow-y-auto px-3 pb-3">
      <h2 className="font-medium">{t('canvasMedia.history.tasks')}</h2>
      {!actionable.length && <p className="py-8 text-center text-stone-400">{t('canvasMedia.history.noTasks')}</p>}
      <p className="text-xs text-stone-400">{t('canvasMedia.history.tasksHint')}</p>
      {error && <p role="alert" className="break-words text-red-300">{t(error.key, error.params)}</p>}
      <ul className="grid min-w-0 gap-3">
        {actionable.map(node=>{
          const promptRecovery=node.type==='gen-video'&&hasVideoPromptRecovery({projectId,nodeId:node.id,stage:'video',recoveryOnly:node.beikePromptRecoveryRequired===true});
          const taskId=studioNodeTaskId(node),task=taskId?taskById.get(taskId):undefined;
          const operation=(node.settings as Record<string,unknown>)?.beikeOperation;
          const compose=operation==='compose-original',depth=operation==='depth-video';
          const active=!!task && (isImageTaskActive(task.status) || !!task.submissionRecoveryRequired);
          const stopped=!!node.beikeTaskStopped;
          const routeIssue=active?task?.routeQueryBlock:undefined;
          const completed=!!task && (!!task.resultUrl || isImageTaskSucceeded(task.status));
          const status=promptRecovery?t('canvasMedia.history.optimizationPending'):routeIssue?t('canvasMedia.history.restoreRoute'):active ? task?.submissionRecoveryRequired?t('canvasMedia.history.checking'):t('canvasMedia.history.generating')
            : completed?t('canvasNodes.threeD.complete'):task?.failReason?.startsWith(CANCELLED_TASK_PREFIX)?t('canvasMedia.history.cancelled'):task && isImageTaskFailed(task.status)?t('serviceErrors.generationFailed')
            : node.isGenerating?compose?t('canvasMedia.history.composing'):node.beikePromptReviewPending?t('canvasMedia.history.reviewPrompt'):node.beikePromptOptimizing?t('canvasMedia.history.optimizing'):t('canvasMedia.history.preparing')
            : !historyReady&&taskId?t('canvasMedia.history.restoring'):stopped?t('canvasMedia.history.stopped'):node.errorMsg?compose?t('canvasMedia.history.composeFailed'):t('serviceErrors.generationFailed'):node.content?compose?t('canvasMedia.history.composed'):depth?t('canvasMedia.history.depthResult'):t('canvasMedia.history.hasResults'):t('canvasMedia.history.notRun');
          const refs=task?.referenceImages||task?.images||[];
          const videos=task?.referenceVideoUrls||[];
          const versions=(node.settings as {generationVersions?:unknown[]})?.generationVersions?.length || 0;
          const prompt=compose||depth?String(node.prompt||''):task?.prompt||String(node.prompt||'');
          const issue=routeIssue||task?.failReason||node.errorMsg;
          return <li key={node.id} className="min-w-0" aria-label={studioNodeLabel(node)}><SpotlightCard className="grid min-w-0 gap-2 !rounded-lg !border-white/15 !bg-[#202023] p-3 !shadow-none">
            <h3 className="break-words font-medium">{compose?t('canvasMedia.history.compose'):depth?t('canvasMedia.history.depth'):studioNodeLabel(node)}</h3>
            {node.type==='gen-video' && <VideoPromptSkillBadge skillId={studioPromptSkill(node,scene)?.id} model={studioPromptSkill(node,scene)?.modelIcon} label={studioPromptBadge(node,scene)}/>}
            <p role="status">{stopped && ![t('canvasMedia.history.cancelled'),t('canvasMedia.history.stopped')].includes(status)?`${t('canvasMedia.history.stopped')} · `:''}{status}{active && !routeIssue && task?.progress?` ${task.progress}`:''}</p>
            {compose||depth
              ? <p className="text-xs text-stone-400">{t('canvasMedia.history.local')}</p>
              : <p className="text-xs text-stone-400">
                {versions ? t('canvasMedia.history.versionCount', { count: versions }) : node.content ? t('canvasMedia.history.inCanvas') : t('canvasNodes.editor.historyEmpty')}
                {task && <> · {t('canvasMedia.imageVideoRefs', { images: refs.filter(url => !videos.includes(url)).length, videos: videos.length })}
                  {task.referenceAudioUrls?.length ? ` · ${t('canvasMedia.audioRefs', { count: task.referenceAudioUrls.length })}` : ''}
                </>}
              </p>}
            <VideoPromptOptimizationDetails dark historical={!studioMatchingPromptOptimization(node,scene)} value={node.beikePromptOptimization as VideoPromptOptimization|undefined}/>
            {prompt && <details className="text-xs"><summary className="cursor-pointer">{compose||depth?t('canvasMedia.history.instructions'):task?t('canvasMedia.history.taskPrompt'):t('canvasMedia.history.nodePrompt')}</summary><p className="mt-2 max-h-40 overflow-auto whitespace-pre-wrap break-words">{prompt}</p></details>}
            {Boolean(issue) && <p className={`break-words text-xs ${active?'text-amber-200':'text-red-300'}`}>{formatServiceError(issue, t, routeIssue ? 'serviceErrors.receiptRoute' : 'serviceErrors.canvasGenerationFailed')}</p>}
            <div className="flex flex-wrap gap-2">
              {promptRecovery && <button disabled={busy.includes(node.id)} className="rounded border border-white/20 px-3 py-2"
                onClick={()=>void run(node.id,()=>onRecoverPrompt(node.id))}>{t('canvasNodes.drawing.checkOptimization')}</button>}
              {!!node.isGenerating && taskId && <button disabled={busy.includes(node.id)} className="rounded border border-white/20 px-3 py-2"
                onClick={()=>void run(node.id,()=>onStop(node.id,taskId))}>{t('canvasMedia.history.stopWaiting')}</button>}
              {stopped && taskId && active && <button disabled={busy.includes(node.id)} className="rounded border border-white/20 px-3 py-2"
                onClick={()=>void run(node.id,()=>onResume(node.id,taskId))}>{t('canvasMedia.history.resume')}</button>}
              {!node.isGenerating && taskId && task?.resultUrl && node.content!==task.resultUrl && <button disabled={busy.includes(node.id)} className="rounded border border-white/20 px-3 py-2"
                onClick={()=>void run(node.id,()=>onResume(node.id,taskId))}>{t('canvasMedia.history.restore')}</button>}
              {!node.isGenerating && taskId && task && isImageTaskFailed(task.status) && !active && !completed && <button disabled={busy.includes(node.id)} className="rounded border border-white/20 px-3 py-2"
                onClick={()=>void run(node.id,()=>onRetry(node.id,taskId))}>{t('canvasMedia.history.retry')}</button>}
            </div>
          </SpotlightCard></li>;
        })}
      </ul>
    </div>}
  </aside>;
}

export interface NativeStudioHostOverlaysProps {
  project: CanvasProject;
  onFocusNode?: (nodeId: string) => void;
  historyHost: HTMLElement | null;
  onCloseTasks: () => void;
  children: React.ReactNode;
}

export function NativeStudioHostOverlays({
  project,
  onFocusNode,
  historyHost,
  onCloseTasks,
  children,
}: NativeStudioHostOverlaysProps) {
  const projectId = project.id;
  const [compiler, setCompiler] = useState<{
    nodeId: string;
    commands: StudioTaskCommands;
    textModel?: string;
    finish?: (approved: boolean) => void;
  } | null>(null);
  const compilerPending = useRef<typeof compiler>(null);

  const { taskCommands, saveScene, review } = useNativeStudioCommands({
    projectId,
    onFocusNode,
    onOpenCompiler: (payload) => {
      if (compilerPending.current) {
        payload.finish(false);
        return;
      }
      compilerPending.current = payload;
      setCompiler(payload);
    },
  });

  useCoverWorkflowHost(project, taskCommands, onFocusNode);
  useCommerceWorkflowHost(project, taskCommands, onFocusNode);

  useEffect(
    () => () => {
      compilerPending.current?.finish?.(false);
      compilerPending.current = null;
      setCompiler(null);
    },
    [projectId],
  );

  useEffect(() => {
    const onOpenCompilerEvent = (event: Event) => {
      const detail = (event as CustomEvent<{ nodeId?: string }>).detail;
      if (detail?.nodeId) void taskCommands.runCompiler?.(detail.nodeId);
    };
    window.addEventListener('canvas:open-prompt-compiler', onOpenCompilerEvent);
    return () => window.removeEventListener('canvas:open-prompt-compiler', onOpenCompilerEvent);
  }, [taskCommands]);

  const wfKind = videoWorkflowKind(project.studioScene);

  return (
    <NativeStudioCommandsContext.Provider value={taskCommands}>
      {children}
      <StudioStoryboardTools key={`native-storyboard:${projectId}`} commands={taskCommands} onSave={saveScene} />
      <StudioW3Run key={`native-w3:${projectId}`} commands={taskCommands} enabled={wfKind === 'w3-copy'} scene={project.studioScene} onSave={saveScene} />
      {compiler && (
        <StudioPromptCompilerDialog
          projectId={projectId}
          key={compiler.nodeId}
          {...compiler}
          onSave={saveScene}
          onClose={(approved) => {
            compilerPending.current = null;
            const node = compiler.commands.read().nodes.find((n) => n.id === compiler.nodeId);
            if (node) compiler.commands.update(node.id, studioNodeTaskId(node), { beikeCompilerRunning: false });
            compiler.finish?.(approved === true);
            setCompiler(null);
          }}
        />
      )}
      {review && <VideoPromptReviewDialog key={review.id} review={review} />}
      {historyHost && createPortal(
        <StudioTasksDialog
          projectId={projectId}
          commands={taskCommands}
          onRecoverPrompt={(nodeId) => recoverStudioVideoPromptOperation(projectId, nodeId, taskCommands, saveScene)}
          onClose={onCloseTasks}
          onStop={async (nodeId, taskId) => {
            stopStudioTask(taskId);
            taskCommands.stop(nodeId, taskId);
            await saveScene(taskCommands.read());
          }}
          onResume={async (nodeId, taskId) => {
            const node = taskCommands.read().nodes.find(item => item.id === nodeId);
            const task = findStudioTask(taskId);
            if (!node || studioNodeTaskId(node) !== taskId || !task) {
              throw new Error('节点任务已改变，请重新检查');
            }
            const resumed = {
              ...node,
              beikeTaskId: taskId,
              beikeLastTaskId: taskId,
              beikeTaskStopped: false,
              isGenerating: true,
              errorMsg: undefined,
              settings: { ...(node.settings as Record<string, unknown>), isGenerating: true, error: undefined },
            };
            const completed = task.resultUrl || isImageTaskFailed(task.status);
            taskCommands.update(nodeId, taskId, completed
              ? applyStudioTaskResult(resumed, taskId, task.resultUrl, task.resultUrl ? undefined : task.failReason || '生成失败')
              : resumed);
            await saveScene(taskCommands.read());
          }}
          onRetry={async (nodeId, taskId) => {
            const attempt = await prepareStudioRetry(taskId);
            const previous = taskCommands.read().nodes.find((node) => node.id === nodeId);
            if (!previous || previous.isGenerating || studioNodeTaskId(previous) !== taskId) {
              throw new Error('节点任务已改变，请重新检查');
            }
            const previousSettings = compilerSettings(previous);
            const coverAttempt = previousSettings.beikeCoverImageAttempt as { runId?: string; taskId?: string } | undefined;
            taskCommands.update(nodeId, taskId, {
              beikeTaskId: attempt.id,
              beikeTaskRecord: attempt,
              beikeLastTaskId: attempt.id,
              beikeTaskStopped: false,
              isGenerating: true,
              errorMsg: undefined,
              ...(typeof previous.beikeLastTaskPrompt === 'string' ? { prompt: previous.beikeLastTaskPrompt } : {}),
              settings: {
                ...((previous.beikeLastTaskSettings as Record<string, unknown>) || {}),
                ...(previousSettings.beikeCoverReviewTaskId === taskId ? {
                  beikeCoverReviewTaskId: attempt.id, beikeCoverReview: undefined, beikeCoverReviewUrl: undefined,
                } : {}),
                ...(coverAttempt?.taskId === taskId ? { beikeCoverImageAttempt: { ...coverAttempt, taskId: attempt.id } } : {}),
                isGenerating: true,
                progress: 0,
                error: undefined,
              },
            });
            try {
              await saveScene(taskCommands.read());
            } catch (error) {
              taskCommands.update(nodeId, attempt.id, { ...previous, settings: {
                beikeCoverReviewTaskId: undefined, beikeCoverReview: undefined, beikeCoverReviewUrl: undefined,
                beikeCoverImageAttempt: undefined, ...previousSettings,
              } });
              throw error;
            }
            const current = taskCommands.read().nodes.find(node => node.id === nodeId);
            if (!current?.isGenerating || current.beikeTaskStopped || current.beikeTaskId !== attempt.id) return;
            useAppStore.getState().addGenerationTask({ ...attempt, canvasProjectId: projectId }, false);
          }}
        />,
        historyHost,
      )}
    </NativeStudioCommandsContext.Provider>
  );
}

interface SpotlightCardProps {
  children: ReactNode;
  className?: string;
  spotlightColor?: string;
  onClick?: () => void;
  title?: string;
  role?: string;
  ariaLabel?: string;
}

function SpotlightCard({
  children,
  className = '',
  spotlightColor,
  onClick,
  title,
  role,
  ariaLabel,
}: SpotlightCardProps) {
  const cardRef = useRef<HTMLDivElement>(null);
  const [position, setPosition] = useState<{ x: number; y: number }>({ x: 0, y: 0 });
  const [isHovered, setIsHovered] = useState(false);

  const handleMouseMove = useCallback((e: MouseEvent<HTMLDivElement>) => {
    if (!cardRef.current) return;
    const rect = cardRef.current.getBoundingClientRect();
    setPosition({
      x: e.clientX - rect.left,
      y: e.clientY - rect.top,
    });
  }, []);

  const handleMouseEnter = useCallback(() => setIsHovered(true), []);
  const handleMouseLeave = useCallback(() => setIsHovered(false), []);

  return (
    <div
      ref={cardRef}
      onMouseMove={handleMouseMove}
      onMouseEnter={handleMouseEnter}
      onMouseLeave={handleMouseLeave}
      onClick={onClick}
      role={role}
      aria-label={ariaLabel}
      title={title}
      className={`relative overflow-hidden rounded-2xl border border-slate-200/80 bg-white shadow-xs transition-all duration-300 hover:shadow-md dark:border-white/10 dark:bg-[#13161C] dark:shadow-none ${className}`}
    >
      {/* 聚光灯光晕层 (GPU 加速) */}
      <div
        className="pointer-events-none absolute -inset-px transition-opacity duration-300"
        style={{
          opacity: isHovered ? 1 : 0,
          background: `radial-gradient(400px circle at ${position.x}px ${position.y}px, ${
            spotlightColor || 'rgba(128, 128, 128, 0.12)'
          }, transparent 80%)`,
        }}
      />
      {children}
    </div>
  );
}
