import { useCallback, useEffect, useRef, useState } from 'react';
import type { VideoPromptOptimization } from '@client/shared/agent/videoPromptOptimizer';
import { canvasGroupPatches, canvasUngroupPatches, expandCanvasGroups } from "../application/canvasAlignment";
import { syncEdgesWithNodeReferences } from "../model/canvasGraph";
import { copyCanvasSpecialized } from "../model/canvasNodeDefaults";
import type { VideoPromptReview } from "../application/studioPromptOperation";
import type { CanvasNode } from '../model/types';
import { useAppStore } from '@client/store';
import { canRemoveCanvasNode } from '../application/canvasTaskState';
import { saveCanvasProjects, useCanvasStore } from '../store/useCanvasStore';

/** Resolving this gate requires an explicit UI confirmation; cancellation returns no prompt. */
export function useVideoPromptReview() {
  const [pending, setPending] = useState<VideoPromptReview[]>([]);
  const stops = useRef(new Set<() => void>());
  useEffect(
    () => () => {
      for (const stop of stops.current) stop();
    },
    [],
  );
  const requestReview = useCallback(
    (optimization: VideoPromptOptimization, signal: AbortSignal, onDraft?: (prompt: string) => void, saveOnly?: boolean, photography?: string) =>
      new Promise<string | undefined>((resolve) => {
        if (signal.aborted) {
          resolve(undefined);
          return;
        }
        const id = crypto.randomUUID();
        let finished = false;
        const finish = (prompt?: string) => {
          if (finished) return;
          finished = true;
          signal.removeEventListener('abort', cancel);
          stops.current.delete(cancel);
          setPending((items) => items.filter((item) => item.id !== id));
          resolve(signal.aborted ? undefined : prompt);
        };
        const cancel = () => finish();
        stops.current.add(cancel);
        signal.addEventListener('abort', cancel, { once: true });
        setPending((items) => [...items, { id, optimization, onDraft, saveOnly, photography, confirm: finish, cancel }]);
      }),
    [],
  );
  return { requestReview, review: pending[0] };
}

let internalNodeClipboard: { projectId: string; nodes: CanvasNode[] } | null = null;

function isEphemeralProjectUrl(url: unknown): boolean {
  return typeof url === 'string' && /^(?:blob:|local-asset:\/\/)/i.test(url);
}

function sanitizeCrossProjectNode(node: CanvasNode): CanvasNode {
  const strippedImage = isEphemeralProjectUrl(node.imageUrl);
  const strippedVideo = isEphemeralProjectUrl(node.videoUrl);
  const strippedAudio = isEphemeralProjectUrl(node.audioUrl);
  const hadPrimaryMedia = Boolean(node.imageUrl || node.videoUrl || node.audioUrl);
  const nextImageUrl = strippedImage ? undefined : node.imageUrl;
  const nextVideoUrl = strippedVideo ? undefined : node.videoUrl;
  const nextAudioUrl = strippedAudio ? undefined : node.audioUrl;
  const lostPrimaryMedia = hadPrimaryMedia && !nextImageUrl && !nextVideoUrl && !nextAudioUrl;
  const rawSettings = (node.studioRaw?.settings as Record<string, unknown> | undefined) ?? undefined;
  return {
    ...node,
    imageUrl: nextImageUrl,
    videoUrl: nextVideoUrl,
    audioUrl: nextAudioUrl,
    ...(lostPrimaryMedia ? { missingMedia: true } : {}),
    ...(node.drawing ? {
      drawing: {
        ...node.drawing,
        references: node.drawing.references.filter((url) => !isEphemeralProjectUrl(url)),
        referenceOrder: node.drawing.referenceOrder?.filter((url) => !isEphemeralProjectUrl(url)),
      },
    } : {}),
    ...(node.studioRaw ? {
      studioRaw: {
        ...node.studioRaw,
        ...(isEphemeralProjectUrl(node.studioRaw.imageUrl) ? { imageUrl: undefined } : {}),
        ...(isEphemeralProjectUrl(node.studioRaw.videoUrl) ? { videoUrl: undefined } : {}),
        ...(typeof node.studioRaw.content === 'string' && isEphemeralProjectUrl(node.studioRaw.content) ? { content: '' } : {}),
        _blobUrl: undefined,
        _localCacheAssetId: undefined,
        _contentAssetId: undefined,
        _assetId: undefined,
        assetId: undefined,
        ...(rawSettings ? {
          settings: {
            ...rawSettings,
            ...(typeof rawSettings.imageUrl === 'string' && isEphemeralProjectUrl(rawSettings.imageUrl) ? { imageUrl: undefined } : {}),
            ...(typeof rawSettings.videoUrl === 'string' && isEphemeralProjectUrl(rawSettings.videoUrl) ? { videoUrl: undefined } : {}),
            ...(typeof rawSettings.audioUrl === 'string' && isEphemeralProjectUrl(rawSettings.audioUrl) ? { audioUrl: undefined } : {}),
            _blobUrl: undefined,
            _localCacheAssetId: undefined,
            _contentAssetId: undefined,
            _assetId: undefined,
          },
        } : {}),
      },
    } : {}),
  };
}

export function useCanvasSelectionActions(
  projectId: string,
  ids: string[],
  select: (ids: string[]) => void,
  history: { undo: () => void; redo: () => void },
) {
  const remove = (targetIds = ids) => {
    const state = useCanvasStore.getState();
    const tasks = useAppStore.getState();
    const selected = new Set(targetIds);
    const allowed = new Set(
      state.projects
        .find((p) => p.id === projectId)
        ?.nodes.filter((n) => selected.has(n.id) && canRemoveCanvasNode(n, tasks))
        .map((n) => n.id),
    );
    state.deleteNodes(projectId, allowed);
    if (ids.some((id) => allowed.has(id))) select(ids.filter((id) => !allowed.has(id)));
  };

  const duplicateNodes = (sourceNodes: CanvasNode[], sourceProjectId = projectId) => {
    if (!sourceNodes.length) return;
    const state = useCanvasStore.getState();
    const project = state.projects.find(item => item.id === projectId);
    if (!project) return;
    const crossProject = sourceProjectId !== projectId;
    const mapping = new Map(sourceNodes.map((n) => [n.id, crypto.randomUUID()]));
    const validNodeIds = new Set([...project.nodes.map((n) => n.id), ...mapping.values()]);
    const resolveRefId = (id?: string) => {
      if (!id) return undefined;
      const mapped = mapping.get(id) || (crossProject ? undefined : id);
      return mapped && validNodeIds.has(mapped) ? mapped : undefined;
    };
    const groups = new Map<string, string>();
    for (const node of sourceNodes) {
      if (node.groupId && !groups.has(node.groupId)) groups.set(node.groupId, crypto.randomUUID());
    }
    const copies: CanvasNode[] = sourceNodes.map((rawNode) => {
      const n = crossProject ? sanitizeCrossProjectNode(rawNode) : rawNode;
      const firstFrameId = resolveRefId(n.videoFrameNodes?.first);
      const lastFrameId = resolveRefId(n.videoFrameNodes?.last);
      return {
        ...n,
        id: mapping.get(n.id)!,
        groupId: n.groupId ? groups.get(n.groupId) : undefined,
        x: n.x + 48,
        y: n.y + 48,
        title: `${n.title || '节点'} · 副本`,
        specialized: copyCanvasSpecialized(n.specialized, mapping),
        taskId: undefined,
        generationIntent: undefined,
        speechOperationId: undefined,
        speechRecoveryRequired: undefined,
        promptOperationId: undefined,
        promptRecoveryRequired: undefined,
        textOperationId: undefined,
        textRecoveryRequired: undefined,
        layerTask: undefined,
        layerOperationId: undefined,
        layerRetryAllowed: undefined,
        layerPrompt: undefined,
        layerSourceNodeId: undefined,
        status: n.status === 'generating' ? 'idle' : n.status,
        referenceNodeIds: n.referenceNodeIds?.map(resolveRefId).filter((id): id is string => Boolean(id)),
        videoFrameNodes: firstFrameId || lastFrameId ? { first: firstFrameId, last: lastFrameId } : undefined,
        createdAt: Date.now(),
      };
    });
    const nodes = [...project.nodes, ...copies];
    state.replaceGraph(projectId, nodes, syncEdgesWithNodeReferences(nodes, project.edges));
    select(copies.map((n) => n.id));
  };

  const duplicate = (targetIds = ids) => {
    const state = useCanvasStore.getState();
    const selected = new Set(targetIds);
    const nodes = state.projects.find((p) => p.id === projectId)?.nodes.filter((n) => selected.has(n.id)) || [];
    duplicateNodes(nodes, projectId);
  };

  const copySelection = () => {
    const state = useCanvasStore.getState();
    const selected = new Set(ids);
    const nodes = state.projects.find((p) => p.id === projectId)?.nodes.filter((n) => selected.has(n.id)) || [];
    if (nodes.length > 0) {
      internalNodeClipboard = { projectId, nodes: nodes.map((n) => ({ ...n })) };
    }
  };

  const pasteSelection = () => {
    if (!internalNodeClipboard?.nodes.length) return;
    duplicateNodes(internalNodeClipboard.nodes, internalNodeClipboard.projectId);
    internalNodeClipboard = {
      projectId: internalNodeClipboard.projectId,
      nodes: internalNodeClipboard.nodes.map((n) => ({ ...n, x: n.x + 24, y: n.y + 24 })),
    };
  };

  const changeGroup = (ungroup: boolean) => {
    const state = useCanvasStore.getState();
    const nodes = state.projects.find((project) => project.id === projectId)?.nodes || [];
    const patches = ungroup ? canvasUngroupPatches(nodes, ids) : canvasGroupPatches(nodes, ids, crypto.randomUUID());
    if (!Object.keys(patches).length) return;
    const selected = expandCanvasGroups(nodes, ids);
    state.patchNodes(projectId, patches);
    select(selected);
  };

  const keyHandlersRef = useRef({
    history,
    changeGroup,
    duplicate,
    ids,
    copySelection,
    pasteSelection,
    projectId,
    select,
    remove,
  });
  keyHandlersRef.current = {
    history,
    changeGroup,
    duplicate,
    ids,
    copySelection,
    pasteSelection,
    projectId,
    select,
    remove,
  };

  useEffect(() => {
    const down = (event: KeyboardEvent) => {
      if (!document.querySelector('[data-testid="canvas-viewport"]')?.getClientRects().length) return;
      if (
        event.defaultPrevented ||
        event.isComposing ||
        (event.target as HTMLElement)?.closest?.(
          'input, textarea, select, [contenteditable="true"], [role="dialog"], [role="menu"]',
        )
      ) {
        return;
      }
      const overlayOpen = [...document.querySelectorAll('dialog:modal, [role="dialog"]:not([aria-modal="false"]), [role="menu"]')]
        .some(overlay => overlay.getClientRects().length > 0 && !overlay.closest('[inert], [aria-hidden="true"]'));
      if (overlayOpen) return;
      const current = keyHandlersRef.current;
      const mod = event.metaKey || event.ctrlKey;
      if (mod && !event.altKey && event.key.toLowerCase() === 's') {
        event.preventDefault();
        void saveCanvasProjects().catch(() => {});
        return;
      }
      if (mod && ['z', 'y'].includes(event.key.toLowerCase())) {
        event.preventDefault();
        if (event.shiftKey || event.key.toLowerCase() === 'y') current.history.redo();
        else current.history.undo();
        return;
      }
      if ((event.target as Element)?.closest?.('[data-connection-edge]')) return;
      if (mod && !event.altKey && event.key.toLowerCase() === 'g') {
        event.preventDefault();
        current.changeGroup(event.shiftKey);
        return;
      }
      if (mod && event.key.toLowerCase() === 'd') {
        event.preventDefault();
        current.duplicate();
        return;
      }
      if (mod && event.key.toLowerCase() === 'c' && current.ids.length) {
        event.preventDefault();
        current.copySelection();
        return;
      }
      if (mod && event.key.toLowerCase() === 'v' && internalNodeClipboard?.nodes.length) {
        event.preventDefault();
        current.pasteSelection();
        return;
      }
      if (mod && event.key.toLowerCase() === 'a') {
        event.preventDefault();
        current.select(
          useCanvasStore
            .getState()
            .projects.find((p) => p.id === current.projectId)
            ?.nodes.filter((n) => !n.layerHidden)
            .map((n) => n.id) || [],
        );
        return;
      }
      if (!mod && ['Delete', 'Backspace'].includes(event.key) && current.ids.length) {
        event.preventDefault();
        current.remove();
        return;
      }
      if (event.key === 'Escape') current.select([]);
    };
    window.addEventListener('keydown', down);
    return () => window.removeEventListener('keydown', down);
  }, []);
  return { duplicate, remove };
}
