import { useEffect, useCallback, useRef } from 'react';
import { modelFetch } from '@client/shared/api/modelRequests';
import { recordChatTokens } from '@client/shared/utils/modelUsage';
import { pickOrderedMultimodalFallbacks } from '@shared/domain/models/workflowModels';
import type { BaseStyleSkill, ExtractedRecipeData } from './RecipeEditorPanel';

function currentSessionGuard(signal: AbortSignal, isCurrent: () => boolean) {
  return () => {
    signal.throwIfAborted();
    if (!isCurrent()) throw new DOMException('素材会话已结束', 'AbortError');
  };
}

export async function extractStyleRecipe(input: {
  images: string[]; userHint: string; model: string; modelIds: string[];
  baseSkill?: BaseStyleSkill;
}, signal: AbortSignal, isCurrent: () => boolean): Promise<ExtractedRecipeData> {
  const assertCurrent = currentSessionGuard(signal, isCurrent);
  assertCurrent();
  const response = await modelFetch('/api/catalog/styles/extract', {
    method: 'POST', signal, headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ imageUrls: input.images, userHint: input.userHint.trim(), baseSkill: input.baseSkill, model: input.model,
      fallbackModels: pickOrderedMultimodalFallbacks(input.model, input.modelIds) }),
  }, { fallback: true });
  const data = await response.json();
  assertCurrent();
  if (!response.ok || !data.success) throw new Error(data.error || '风格提炼失败');
  try {
    recordChatTokens({ modelId: data.model || input.model, type: 'vision', usage: data.usage, mediaCount: input.images.length });
  } catch {}
  return data.recipe;
}

type Operation = { session: symbol; controller: AbortController };

/** Locks take effect synchronously; a result must still belong to the currently open material session. */
export function useStyleExtractSession(key: string, isOpen: boolean) {
  const current = useRef({ key, token: Symbol(), isOpen });
  const running = useRef<Operation | null>(null);
  if (current.current.key !== key) current.current = { key, token: Symbol(), isOpen };
  current.current.isOpen = isOpen;

  const active = useCallback((token: symbol | null) => Boolean(token && current.current.isOpen && current.current.token === token), []);
  const capture = useCallback(() => current.current.isOpen ? current.current.token : null, []);
  const isCurrent = useCallback((operation: Operation) => active(operation.session) &&
    running.current === operation && !operation.controller.signal.aborted, [active]);
  const begin = useCallback((): Operation | null => {
    if (!current.current.isOpen) return null;
    const previous = running.current;
    if (previous && isCurrent(previous)) return null;
    previous?.controller.abort();
    const operation = { session: current.current.token, controller: new AbortController() };
    running.current = operation;
    return operation;
  }, [isCurrent]);
  const finish = useCallback((operation: Operation) => {
    const visible = isCurrent(operation);
    if (running.current === operation) running.current = null;
    return visible;
  }, [isCurrent]);

  useEffect(() => {
    const token = current.current.token;
    const operation = running.current;
    current.current.isOpen = isOpen;
    if (operation && operation.session !== token) operation.controller.abort();
    return () => {
      if (current.current.token === token) current.current.isOpen = false;
      const pending = running.current;
      if (pending?.session === token) pending.controller.abort();
    };
  }, [isOpen, key]);

  return { active, capture, isCurrent, begin, finish };
}

export interface UseStyleExtractWorkflowOptions {
  isOpen: boolean;
  onClose: () => void;
  onRecipeCreated?: (recipe: unknown) => void;
  initialImages?: string[];
  baseSkill?: BaseStyleSkill;
}
