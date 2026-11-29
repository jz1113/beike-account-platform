import { createContext, useCallback, useEffect, useMemo, useRef } from 'react';
import { validateNativeCommerceInputs } from "../model/creativeWorkflowProjects";
import { useAppStore } from '@client/store';
import { isImageTaskFailed } from '@shared/domain/core/taskStatus';
import { filterStudioConnections } from "../model/studioConnections";
import {
  executeStudioNodeGeneration,
  executeStudioTextNodeAnalysis,
} from "../application/studioHostExecution";
import {
  applyStudioTaskResult,
  normalizeStudioNode,
  recoverLoadedStudioScene,
} from "../application/studioHostRuntime";
import { syncStudioPreviews } from "../application/studioPreview";
import { syncCanvasGraphToStudioScene } from "../model/studioSceneAdapter";
import {
  recoverStudioTaskRecord,
  stopStudioNode,
  studioNodeTaskId,
  type StudioTaskCommands,
} from "../application/studioTaskState";
import type { StudioScene } from '../model/types';
import { replaceCanvasRuntimeProjection, setCanvasProjectSerializer } from '../store/canvasProjectDefaults';
import { hydrateCanvasScene, readCanvasAsset } from "../application/canvasArchiveStorage";
import { saveCanvasProjects, useCanvasStore } from '../store/useCanvasStore';
import { useVideoPromptReview } from './useCanvasSelectionActions';

export const NativeStudioCommandsContext = createContext<StudioTaskCommands | null>(null);

export interface UseNativeStudioCommandsOptions {
  projectId: string;
  onFocusNode?: (nodeId: string) => void;
  onOpenCompiler?: (payload: {
    nodeId: string;
    commands: StudioTaskCommands;
    textModel?: string;
    finish: (approved: boolean) => void;
  }) => void;
}

export function useNativeStudioCommands({
  projectId,
  onFocusNode,
  onOpenCompiler,
}: UseNativeStudioCommandsOptions) {
  const { requestReview, review } = useVideoPromptReview();
  const mediaSession = useRef<Awaited<ReturnType<typeof hydrateCanvasScene>> | undefined>(
    undefined,
  );
  const focusRef = useRef(onFocusNode);
  focusRef.current = onFocusNode;
  const compilerRef = useRef(onOpenCompiler);
  compilerRef.current = onOpenCompiler;

  const readCurrentScene = useCallback((): StudioScene => {
    const project = useCanvasStore.getState().projects.find((item) => item.id === projectId);
    if (!project) {
      return {
        nodes: [],
        connections: [],
        groups: [],
        strokes: [],
        textBoxes: [],
        view: { x: 0, y: 0, zoom: 1 },
      };
    }
    if (project.nodes.length > 0) {
      return syncCanvasGraphToStudioScene(project);
    }
    return (
      project.studioScene || {
        nodes: [],
        connections: [],
        groups: [],
        strokes: [],
        textBoxes: [],
        view: project.viewport || { x: 0, y: 0, zoom: 1 },
      }
    );
  }, [projectId]);

  const commitScene = useCallback(
    (scene: StudioScene): StudioScene => {
      const synced = syncStudioPreviews(scene);
      useCanvasStore.getState().syncStudioScene(projectId, synced);
      return synced;
    },
    [projectId],
  );

  const saveScene = useCallback(
    async (scene?: StudioScene) => {
      if (scene) commitScene(scene);
      await saveCanvasProjects();
    },
    [commitScene],
  );

  const taskCommands = useMemo<StudioTaskCommands>(() => {
    const commands: StudioTaskCommands = {
      read: () => readCurrentScene(),
      connect: (connections) => {
        const current = readCurrentScene();
        commitScene({
          ...current,
          connections: filterStudioConnections(current, connections),
        });
      },
      insert: (node) => {
        const current = readCurrentScene();
        commitScene({
          ...current,
          nodes: [...current.nodes.filter((item) => item.id !== node.id), normalizeStudioNode(node)],
        });
      },
      update: (nodeId, expectedTaskId, updates) => {
        const current = readCurrentScene();
        let changed = false;
        const nodes = current.nodes.map((node) => {
          if (node.id !== nodeId) return node;
          if (expectedTaskId !== undefined && studioNodeTaskId(node) !== expectedTaskId) {
            return node;
          }
          changed = true;
          const nextSettings = updates.settings
            ? {
                ...((node.settings as Record<string, unknown>) || {}),
                ...(updates.settings as Record<string, unknown>),
              }
            : node.settings;
          return normalizeStudioNode({
            ...node,
            ...updates,
            ...(updates.settings ? { settings: nextSettings } : {}),
          });
        });
        if (changed) commitScene({ ...current, nodes });
      },
      stop: (nodeId, taskId) => {
        const current = readCurrentScene();
        commitScene({
          ...current,
          nodes: current.nodes.map((node) =>
            node.id === nodeId ? stopStudioNode(node, taskId) : node,
          ),
        });
      },
      focus: (nodeId) => {
        useCanvasStore.getState().selectNode(nodeId);
        focusRef.current?.(nodeId);
      },
      run: async (nodeId, signal, options) => {
        const project = useCanvasStore.getState().projects.find((item) => item.id === projectId);
        validateNativeCommerceInputs(project, nodeId);
        const submitted = await executeStudioNodeGeneration(nodeId, {
          projectId,
          projectTitle: project?.title || '未命名项目',
          commands,
          saveScene,
          requestReview,
        }, signal, options);
        if (!submitted || !signal || options?.optimizeOnly) return submitted;
        signal.throwIfAborted();
        const taskId = commands.read().nodes.find((node) => node.id === nodeId)?.beikeLastTaskId;
        return new Promise<boolean>((resolve, reject) => {
          const cleanup = () => {
            unsubscribe();
            signal.removeEventListener('abort', abort);
          };
          const abort = () => {
            cleanup();
            reject(signal.reason);
          };
          const check = () => {
            const node = commands.read().nodes.find((item) => item.id === nodeId);
            const sameTask = Boolean(taskId && node?.beikeLastTaskId === taskId);
            if (sameTask && node?.isGenerating) return;
            cleanup();
            resolve(sameTask && !node?.beikeTaskStopped && !node?.errorMsg);
          };
          const unsubscribe = useCanvasStore.subscribe(check);
          signal.addEventListener('abort', abort, { once: true });
          check();
        });
      },
      runCompiler: (nodeId) =>
        new Promise<boolean>((resolve) => {
          const node = commands.read().nodes.find((item) => item.id === nodeId);
          if (!node || !compilerRef.current) {
            resolve(false);
            return;
          }
          const settings = (node.settings as Record<string, unknown>) || {};
          commands.update(nodeId, studioNodeTaskId(node), {
            beikeCompilerRunning: true,
            errorMsg: '',
          });
          compilerRef.current({
            nodeId,
            commands,
            textModel:
              typeof settings.textNodeChatModel === 'string'
                ? settings.textNodeChatModel
                : undefined,
            finish: resolve,
          });
        }),
      runText: (nodeId, signal, recoveryOnly, submitNew) =>
        executeStudioTextNodeAnalysis(projectId, nodeId, commands, saveScene, signal, {
          recoveryOnly, submitNew,
          loadAsset: (_url, id) => id ? readCanvasAsset(projectId, id) : Promise.resolve(undefined),
        }),
    };
    return commands;
  }, [projectId, readCurrentScene, commitScene, saveScene, requestReview]);

  // Hydrate cached local-asset:// references and recover interrupted tasks on mount or after Undo restores unhydrated refs
  useEffect(() => {
    let cancelled = false;
    let hydrating = false;
    const failedLocalRefs = new Set<string>();
    const collectUnhydratedLocalRefs = (nodes: ReadonlyArray<{ missingMedia?: boolean; imageUrl?: string; videoUrl?: string; audioUrl?: string; drawing?: { references?: string[] } }>) => {
      const refs: string[] = [];
      for (const node of nodes) {
        if (!node.missingMedia) {
          for (const url of [node.imageUrl, node.videoUrl, node.audioUrl]) {
            if (url?.startsWith('local-asset://') && !failedLocalRefs.has(url)) refs.push(url);
          }
        }
        for (const url of node.drawing?.references || []) {
          if (url.startsWith('local-asset://') && !failedLocalRefs.has(url)) refs.push(url);
        }
      }
      return refs;
    };
    const hydrate = async () => {
      if (hydrating || cancelled) return;
      hydrating = true;
      try {
        while (!cancelled) {
          const store = useCanvasStore.getState();
          const project = store.projects.find(item => item.id === projectId);
          if (!project?.studioScene) return;
          const pendingBefore = collectUnhydratedLocalRefs(project.nodes);
          const source = project.nodes.length > 0 ? syncCanvasGraphToStudioScene(project) : project.studioScene;
          const origStudioScene = project.studioScene;
          const graphNodes = new Map(project.nodes.map(node => [node.id, node]));
          const recovered = recoverLoadedStudioScene(projectId, {
            ...source,
            nodes: source.nodes.map(node => {
              const graph = graphNodes.get(node.id);
              if (!graph?.taskId || node.beikeTaskId || node.beikeLastTaskId || node.beikeCanvasTaskId) return node;
              return { ...node, beikeCanvasTaskId: graph.taskId };
            }),
          });
          const session = await hydrateCanvasScene(projectId, recovered).catch(() => undefined);
          const current = useCanvasStore.getState().projects.find(item => item.id === projectId);
          if (cancelled || current?.studioScene !== origStudioScene) {
            session?.dispose();
            continue;
          }
          if (session) {
            const prevSession = mediaSession.current;
            mediaSession.current = session;
            setCanvasProjectSerializer(projectId, session.serialize);
            prevSession?.dispose();
          }
          store.syncStudioScene(projectId, session?.scene ?? recovered, true);
          const latest = useCanvasStore.getState().projects.find(item => item.id === projectId);
          for (const ref of collectUnhydratedLocalRefs(latest?.nodes || [])) {
            if (pendingBefore.includes(ref)) failedLocalRefs.add(ref);
          }
          return;
        }
      } finally {
        hydrating = false;
      }
    };
    void hydrate();
    const unsubscribe = useCanvasStore.subscribe((state, previous) => {
      if (cancelled || hydrating || state.projects === previous.projects) return;
      const curr = state.projects.find(item => item.id === projectId);
      if (curr?.studioScene && collectUnhydratedLocalRefs(curr.nodes).length > 0) {
        void hydrate();
      }
    });
    return () => {
      cancelled = true;
      unsubscribe();
      const session = mediaSession.current;
      if (!session) return;
      useCanvasStore.setState(state => ({
        projects: state.projects.map(project => project.id === projectId
          ? replaceCanvasRuntimeProjection(project, session.serialize(project)) : project),
      }));
      setCanvasProjectSerializer(projectId);
      session.dispose();
      mediaSession.current = undefined;
    };
  }, [projectId]);

  // Synchronize completed/failed background generationTasks back into StudioScene & CanvasNodes
  useEffect(() => {
    const restoredTaskIds = new Set<string>();
    const current = readCurrentScene();
    for (const node of current.nodes) {
      const id = studioNodeTaskId(node);
      if (id && (node.isGenerating || (node.beikeTaskStopped && node.beikeTaskRecord))) {
        restoredTaskIds.add(id);
      }
    }

    const syncTasks = () => {
      const state = useAppStore.getState();
      if (!state.generationHistoryReady) return;
      const scene = readCurrentScene();
      const waiting = scene.nodes.filter(
        (node) =>
          node.type !== 'gen-speech' &&
          ((node.beikeTaskId && node.isGenerating) ||
            (node.beikeTaskStopped && node.beikeTaskRecord)),
      );
      if (!waiting.length) return;
      const allTasks = [...state.generationTasks, ...state.sessions.flatMap((s) => s.tasks)];
      let mutated = false;
      const nextNodes = scene.nodes.map((node) => {
        if (node.type === 'gen-speech' || !(node.beikeTaskId && node.isGenerating)) return node;
        const taskId = studioNodeTaskId(node);
        const task = allTasks.find((item) => item.id === taskId);
        if (!task && taskId && restoredTaskIds.delete(taskId)) {
          const recovered = recoverStudioTaskRecord(node);
          if (recovered) {
            state.addGenerationTask({ ...recovered, canvasProjectId: projectId }, false);
            return node;
          }
          mutated = true;
          return applyStudioTaskResult(
            node,
            taskId,
            undefined,
            '上次提交准备已中断或任务记录缺失，请检查生成历史后重试',
          );
        }
        if (node.beikeTaskStopped || !task || (!task.resultUrl && !isImageTaskFailed(task.status))) {
          return node;
        }
        mutated = true;
        return applyStudioTaskResult(
          node,
          task.id,
          task.resultUrl,
          task.resultUrl
            ? undefined
            : task.failReason || '生成失败，请在贝壳AGI的「生成历史」查看详情。',
        );
      });
      if (mutated) {
        commitScene({ ...scene, nodes: nextNodes });
      }
    };

    syncTasks();
    return useAppStore.subscribe((state, prev) => {
      if (
        state.generationTasks !== prev.generationTasks ||
        state.sessions !== prev.sessions ||
        state.generationHistoryReady !== prev.generationHistoryReady
      ) {
        syncTasks();
      }
    });
  }, [projectId, readCurrentScene, commitScene]);

  return {
    taskCommands,
    saveScene,
    review,
  };
}
