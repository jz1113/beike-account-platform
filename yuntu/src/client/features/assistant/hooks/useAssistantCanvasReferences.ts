import { useCallback, useEffect, useMemo } from 'react';
import { useShallow } from 'zustand/react/shallow';
import { useAppStore } from '@client/store';
import {
  canvasAssistantProjectId, canvasReferenceLimit, getCanvasWorkspaceTurn, nextCanvasReference, useCanvasWorkspaceSelection,
} from '@client/shared/workspace/canvasWorkspace';

export function useAssistantCanvasReferences(sessionId: string, open: boolean, showToast: (message: string) => void) {
  const { activeProject, selectedNodeIds } = useCanvasWorkspaceSelection();
  const { explicit, request } = useAppStore(useShallow(state => ({
    explicit: state.assistantCanvasReferences, request: state.assistantCanvasReferenceRequest,
  })));
  const projectId = activeProject?.id;
  const sessionProjectId = canvasAssistantProjectId(sessionId);
  const projectMatches = Boolean(projectId && sessionProjectId === projectId);
  const references = useMemo(() => explicit ?? selectedNodeIds.slice(0, canvasReferenceLimit)
    .map((id, index) => ({ id, mentionName: `节点${index + 1}` })), [explicit, selectedNodeIds]);
  const candidates = activeProject?.nodes;
  const byId = useMemo(() => new Map(candidates?.map(node => [node.id, node])), [candidates]);
  const include = useCallback((id: string) => {
    const state = useAppStore.getState();
    if (!projectMatches || state.currentAssistantSessionId !== sessionId || !byId.has(id)) return;
    const existing = references.find(ref => ref.id === id);
    if (existing) {
      if (explicit === null) state.setAssistantCanvasReferences(references);
      return existing.mentionName;
    }
    if (references.length >= canvasReferenceLimit) {
      showToast(`一轮最多引用 ${canvasReferenceLimit} 个画布节点，请先移除一个引用`);
      return;
    }
    const ref = nextCanvasReference(id, references);
    state.setAssistantCanvasReferences([...references, ref]);
    return ref.mentionName;
  }, [byId, explicit, projectMatches, references, sessionId, showToast]);

  useEffect(() => {
    if (!open || !projectId || !sessionProjectId || projectMatches) return;
    useAppStore.getState().openCanvasAssistant(projectId);
  }, [open, projectId, sessionProjectId, projectMatches]);

  useEffect(() => {
    if (!request || !open || !projectId) return;
    if (request.projectId !== projectId) {
      useAppStore.getState().clearAssistantCanvasReferenceRequest();
      return;
    }
    if (!projectMatches) return;
    const mentionName = include(request.nodeId);
    if (mentionName) {
      const state = useAppStore.getState();
      const currentDraft = state.assistantInputDraft || '';
      const token = `@${mentionName}`;
      if (!new RegExp(`${token}(?![0-9])`).test(currentDraft)) {
        const separator = currentDraft && !/\s$/.test(currentDraft) ? ' ' : '';
        state.setAssistantInputDraft(`${currentDraft}${separator}${token} `);
      }
    }
    useAppStore.getState().clearAssistantCanvasReferenceRequest();
  }, [include, open, projectId, projectMatches, request]);

  const getContext = useCallback(() => {
    if (!projectMatches) return;
    const context = getCanvasWorkspaceTurn(explicit === null ? undefined : references);
    if (context.snapshot.projectId !== projectId) throw new Error('画布已切换，请打开对应项目的助手后发送');
    if (explicit !== null && context.snapshot.references?.length !== references.length) throw new Error('有引用节点已不可用，请移除后再发送');
    return context;
  }, [explicit, projectId, projectMatches, references]);

  const remove = useCallback((id: string) => {
    if (useAppStore.getState().currentAssistantSessionId === sessionId) {
      useAppStore.getState().setAssistantCanvasReferences(references.filter(ref => ref.id !== id));
    }
  }, [references, sessionId]);

  const removeByMentionName = useCallback((mentionName: string) => {
    if (useAppStore.getState().currentAssistantSessionId !== sessionId) return;
    const target = references.find(ref => ref.mentionName === mentionName);
    if (target) {
      useAppStore.getState().setAssistantCanvasReferences(references.filter(ref => ref.id !== target.id));
    }
  }, [references, sessionId]);

  return {
    projectId,
    getContext,
    composer: projectMatches && projectId ? {
      projectId,
      candidates: candidates || [],
      references: references.map(ref => ({ ...ref, node: byId.get(ref.id) })),
      followsSelection: explicit === null,
      include,
      remove,
      removeByMentionName,
      resumeSelection: () => useAppStore.getState().setAssistantCanvasReferences(null),
    } : undefined,
  };
}
