import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { useI18n } from '@client/shared/i18n';
import { useAppStore } from '@client/store';
import { loadCanvasGenerationModels } from "../../application/canvasNodeFactory";
import { MARKER_COLOR, clampSmartEdit as clamp, drawMarkerPin, drawVisualElement, type SmartEditElement, type SmartEditPoint } from "../../application/smartEditRenderer";
import type { CanvasNode } from '../../model/types';

export type SmartEditTool = 'mark' | 'brush' | 'arrow' | 'text' | 'circle';

interface TextDraftState { id: string; x: number; y: number; value: string; color: string; fontSize: number; }

export const SMART_EDIT_COLORS = ['#e51739', '#ffc944', '#66d675', '#3eadff', '#111111', '#ffffff'] as const;
const MAX_MARKERS = 6;
export const MAX_SMART_EDIT_HISTORY = 50;

export type CanvasSmartEditModalProps = {
  node: CanvasNode;
  projectId: string;
  updateNode: (projectId: string, nodeId: string, patch: Partial<CanvasNode>) => void;
  setSelectedNodeId: (id: string | null) => void;
  setEditingDrawingId: (id: string | null) => void;
};

export function useCanvasSmartEdit({
  node, projectId, updateNode, setSelectedNodeId, setEditingDrawingId,
}: {
  node: CanvasNode;
  projectId: string;
  updateNode: (projectId: string, nodeId: string, patch: Partial<CanvasNode>) => void;
  setSelectedNodeId: (id: string | null) => void;
  setEditingDrawingId: (id: string | null) => void;
}) {
  const { t } = useI18n();
  const imageRef = useRef<HTMLImageElement>(null);
  const canvasRef = useRef<HTMLCanvasElement>(null);
  const textInputRef = useRef<HTMLInputElement>(null);
  const promptInputRef = useRef<HTMLInputElement>(null);
  const modelMenuRef = useRef<HTMLDivElement>(null);

  const [tool, setTool] = useState<SmartEditTool>('mark');
  const [color, setColor] = useState<string>(SMART_EDIT_COLORS[0]);
  const [prompt, setPrompt] = useState('');
  const [submitting, setSubmitting] = useState(false);
  const [modelMenuOpen, setModelMenuOpen] = useState(false);
  const [stageSize, setStageSize] = useState({ width: 0, height: 0 });
  const [naturalSize, setNaturalSize] = useState({
    width: node.resultWidth || node.width || 1024,
    height: node.resultHeight || node.height || 1024,
  });
  const [history, setHistory] = useState<{ past: SmartEditElement[][]; present: SmartEditElement[]; future: SmartEditElement[][] }>({ past: [], present: [], future: [] });
  const [draftElement, setDraftElement] = useState<SmartEditElement | null>(null);
  const [textDraft, setTextDraft] = useState<TextDraftState | null>(null);

  const pointerInteractionRef = useRef<
    | { mode: 'mark'; id: string; startX: number; startY: number }
    | { mode: 'brush'; id: string; color: string; lineWidth: number; points: SmartEditPoint[] }
    | { mode: 'arrow' | 'circle'; id: string; color: string; lineWidth: number; startX: number; startY: number }
    | { mode: 'drag-text'; id: string; offsetX: number; offsetY: number; moved: boolean; snapshot: SmartEditElement[] }
    | null
  >(null);

  const configuredModels = useMemo(() => {
    const list = loadCanvasGenerationModels(false);
    return list.length > 0 ? list : [{ id: 'gpt-image-2', name: 'GPT Image 2' }];
  }, []);

  const [selectedModelId, setSelectedModelId] = useState<string>(() => {
    const quickModel = useAppStore.getState().quickModel;
    return quickModel && configuredModels.some((item) => item.id === quickModel)
      ? quickModel
      : configuredModels[0]?.id || 'gpt-image-2';
  });

  const selectedModel = useMemo(
    () => configuredModels.find((item) => item.id === selectedModelId) || configuredModels[0],
    [configuredModels, selectedModelId]
  );

  const elements = history.present;
  const markers = useMemo(
    () => elements.filter((item): item is Extract<SmartEditElement, { type: 'marker' }> => item.type === 'marker'),
    [elements]
  );

  const canUndo = history.past.length > 0;
  const canRedo = history.future.length > 0;
  const canSubmit = !submitting && (prompt.trim().length > 0 || elements.length > 0 || Boolean(textDraft?.value.trim()));

  const pushElements = useCallback((next: SmartEditElement[]) => {
    setHistory((prev) => ({
      past: [...prev.past.slice(-(MAX_SMART_EDIT_HISTORY - 1)), prev.present],
      present: next,
      future: [],
    }));
  }, []);

  const commitTextDraft = useCallback(
    (draft: TextDraftState | null) => {
      if (!draft) return;
      const trimmed = draft.value.trim();
      setTextDraft(null);
      if (!trimmed) return;
      pushElements([
        ...history.present,
        { id: draft.id, type: 'text', color: draft.color, fontSize: draft.fontSize, x: draft.x, y: draft.y, text: trimmed },
      ]);
    },
    [history.present, pushElements]
  );

  const handleClose = useCallback(() => {
    updateNode(projectId, node.id, { activeUploadTool: null });
  }, [node.id, projectId, updateNode]);

  useEffect(() => {
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === 'Escape') {
        event.stopPropagation();
        if (textDraft) { setTextDraft(null); return; }
        handleClose();
      }
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, [handleClose, textDraft]);

  useEffect(() => {
    if (!modelMenuOpen) return;
    const onMouseDown = (event: MouseEvent) => {
      if (modelMenuRef.current && !modelMenuRef.current.contains(event.target as Node)) {
        setModelMenuOpen(false);
      }
    };
    window.addEventListener('mousedown', onMouseDown);
    return () => window.removeEventListener('mousedown', onMouseDown);
  }, [modelMenuOpen]);

  const syncStageMetrics = useCallback(() => {
    const img = imageRef.current;
    if (!img) return;
    const rect = img.getBoundingClientRect();
    const width = Math.max(1, Math.round(rect.width));
    const height = Math.max(1, Math.round(rect.height));
    setStageSize((prev) => (prev.width === width && prev.height === height ? prev : { width, height }));
    if (img.naturalWidth > 0 && img.naturalHeight > 0) {
      setNaturalSize((prev) =>
        prev.width === img.naturalWidth && prev.height === img.naturalHeight
          ? prev
          : { width: img.naturalWidth, height: img.naturalHeight }
      );
    }
  }, []);

  useEffect(() => {
    syncStageMetrics();
    const img = imageRef.current;
    if (!img) return;
    const observer = typeof ResizeObserver !== 'undefined' ? new ResizeObserver(() => syncStageMetrics()) : null;
    observer?.observe(img);
    window.addEventListener('resize', syncStageMetrics);
    return () => {
      observer?.disconnect();
      window.removeEventListener('resize', syncStageMetrics);
    };
  }, [syncStageMetrics]);

  useEffect(() => {
    const canvas = canvasRef.current;
    if (!canvas || stageSize.width <= 0 || stageSize.height <= 0) return;
    const dpr = typeof window !== 'undefined' ? window.devicePixelRatio || 1 : 1;
    canvas.width = Math.max(1, Math.round(stageSize.width * dpr));
    canvas.height = Math.max(1, Math.round(stageSize.height * dpr));
    const ctx = canvas.getContext('2d');
    if (!ctx) return;

    ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
    ctx.clearRect(0, 0, stageSize.width, stageSize.height);

    const allItems = draftElement ? [...elements, draftElement] : elements;
    let markerIdx = 0;

    allItems.forEach((item) => {
      if (item.type === 'marker') {
        markerIdx += 1;
        if (typeof item.endX === 'number' && typeof item.endY === 'number') {
          const x = Math.min(item.x, item.endX), y = Math.min(item.y, item.endY);
          const w = Math.abs(item.endX - item.x), h = Math.abs(item.endY - item.y);
          ctx.save();
          ctx.fillStyle = 'rgba(0, 158, 250, 0.14)';
          ctx.strokeStyle = MARKER_COLOR;
          ctx.lineWidth = 2;
          ctx.setLineDash([6, 4]);
          ctx.fillRect(x, y, w, h);
          ctx.strokeRect(x, y, w, h);
          ctx.restore();
          drawMarkerPin(ctx, x + w, y + h, markerIdx, 1);
        } else {
          drawMarkerPin(ctx, item.x, item.y, markerIdx, 1);
        }
        return;
      }
      drawVisualElement(ctx, item, 1, 1);
    });
  }, [draftElement, elements, stageSize.height, stageSize.width]);

  const getLocalPoint = (event: React.PointerEvent<HTMLCanvasElement>): SmartEditPoint => {
    const canvas = canvasRef.current;
    if (!canvas) return { x: 0, y: 0 };
    const rect = canvas.getBoundingClientRect();
    return {
      x: clamp(event.clientX - rect.left, 0, Math.max(1, rect.width)),
      y: clamp(event.clientY - rect.top, 0, Math.max(1, rect.height)),
    };
  };

  const hitTestTextElement = (pt: SmartEditPoint) => {
    for (let i = elements.length - 1; i >= 0; i -= 1) {
      const el = elements[i];
      if (el.type !== 'text') continue;
      const lines = el.text.split('\n');
      const maxChars = Math.max(...lines.map((l) => l.length), 1);
      const boxW = Math.max(36, maxChars * el.fontSize * 0.95);
      const boxH = Math.max(24, lines.length * el.fontSize * 1.25);
      if (pt.x >= el.x - 6 && pt.x <= el.x + boxW + 6 && pt.y >= el.y - 6 && pt.y <= el.y + boxH + 6) return el;
    }
    return null;
  };

  const handleCanvasPointerDown = (event: React.PointerEvent<HTMLCanvasElement>) => {
    if (event.button !== 0) return;
    event.preventDefault();
    event.stopPropagation();
    const pt = getLocalPoint(event);

    if (textDraft) { commitTextDraft(textDraft); return; }

    const hitText = hitTestTextElement(pt);
    if (hitText && tool === 'text') {
      pointerInteractionRef.current = {
        mode: 'drag-text',
        id: hitText.id,
        offsetX: pt.x - hitText.x,
        offsetY: pt.y - hitText.y,
        moved: false,
        snapshot: elements,
      };
      event.currentTarget.setPointerCapture(event.pointerId);
      return;
    }

    if (tool === 'text') {
      setTextDraft({
        id: `smart-text-${Date.now()}`,
        x: clamp(pt.x, 12, Math.max(12, stageSize.width - 140)),
        y: clamp(pt.y, 12, Math.max(12, stageSize.height - 48)),
        value: '',
        color,
        fontSize: 22,
      });
      window.setTimeout(() => textInputRef.current?.focus(), 0);
      return;
    }

    if (tool === 'mark') {
      if (markers.length >= MAX_MARKERS) return;
      const id = `smart-mark-${Date.now()}`;
      pointerInteractionRef.current = { mode: 'mark', id, startX: pt.x, startY: pt.y };
      setDraftElement({ id, type: 'marker', x: pt.x, y: pt.y });
      event.currentTarget.setPointerCapture(event.pointerId);
      return;
    }

    if (tool === 'brush') {
      const id = `smart-brush-${Date.now()}`;
      pointerInteractionRef.current = { mode: 'brush', id, color, lineWidth: 4.5, points: [pt] };
      setDraftElement({ id, type: 'brush', color, lineWidth: 4.5, points: [pt] });
      event.currentTarget.setPointerCapture(event.pointerId);
      return;
    }

    if (tool === 'arrow' || tool === 'circle') {
      const id = `smart-${tool}-${Date.now()}`;
      pointerInteractionRef.current = { mode: tool, id, color, lineWidth: 4, startX: pt.x, startY: pt.y };
      setDraftElement({ id, type: tool, color, lineWidth: 4, startX: pt.x, startY: pt.y, endX: pt.x, endY: pt.y });
      event.currentTarget.setPointerCapture(event.pointerId);
    }
  };

  const handleCanvasPointerMove = (event: React.PointerEvent<HTMLCanvasElement>) => {
    const active = pointerInteractionRef.current;
    if (!active) return;
    event.preventDefault();
    const pt = getLocalPoint(event);

    if (active.mode === 'drag-text') {
      active.moved = true;
      setHistory((prev) => ({
        ...prev,
        present: prev.present.map((item) =>
          item.id === active.id && item.type === 'text'
            ? {
                ...item,
                x: clamp(pt.x - active.offsetX, 8, Math.max(8, stageSize.width - 60)),
                y: clamp(pt.y - active.offsetY, 8, Math.max(8, stageSize.height - 32)),
              }
            : item
        ),
      }));
      return;
    }

    if (active.mode === 'mark') {
      const dist = Math.hypot(pt.x - active.startX, pt.y - active.startY);
      setDraftElement(
        dist < 6
          ? { id: active.id, type: 'marker', x: active.startX, y: active.startY }
          : { id: active.id, type: 'marker', x: active.startX, y: active.startY, endX: pt.x, endY: pt.y }
      );
      return;
    }

    if (active.mode === 'brush') {
      const last = active.points[active.points.length - 1];
      if (!last || Math.hypot(pt.x - last.x, pt.y - last.y) >= 1.5) {
        active.points = [...active.points, pt];
        setDraftElement({ id: active.id, type: 'brush', color: active.color, lineWidth: active.lineWidth, points: active.points });
      }
      return;
    }

    if (active.mode === 'arrow' || active.mode === 'circle') {
      setDraftElement({
        id: active.id,
        type: active.mode,
        color: active.color,
        lineWidth: active.lineWidth,
        startX: active.startX,
        startY: active.startY,
        endX: pt.x,
        endY: pt.y,
      });
    }
  };

  const finishPointerInteraction = (event?: React.PointerEvent<HTMLCanvasElement>) => {
    const active = pointerInteractionRef.current;
    if (!active) return;
    pointerInteractionRef.current = null;
    if (event && event.currentTarget.hasPointerCapture(event.pointerId)) {
      event.currentTarget.releasePointerCapture(event.pointerId);
    }

    if (active.mode === 'drag-text') {
      if (active.moved) {
        setHistory((prev) => ({
          past: [...prev.past.slice(-(MAX_SMART_EDIT_HISTORY - 1)), active.snapshot],
          present: prev.present,
          future: [],
        }));
      }
      return;
    }

    if (!draftElement) return;
    const completed = draftElement;
    setDraftElement(null);
    if ((completed.type === 'arrow' || completed.type === 'circle') && Math.hypot(completed.endX - completed.startX, completed.endY - completed.startY) < 4) {
      return;
    }
    pushElements([...elements, completed]);
    if (completed.type === 'marker') {
      window.setTimeout(() => promptInputRef.current?.focus(), 0);
    }
  };

  return {
    textDraft, setTextDraft, setHistory, pushElements, elements, canSubmit, setSubmitting,
    stageSize, naturalSize, prompt, node, projectId, t, selectedModel,
    updateNode, setSelectedNodeId, setEditingDrawingId, handleClose, imageRef, syncStageMetrics, canvasRef,
    handleCanvasPointerDown, handleCanvasPointerMove, finishPointerInteraction, tool, textInputRef, commitTextDraft, setTool,
    canUndo, canRedo, color, setColor, promptInputRef, markers, setPrompt,
    modelMenuRef, setModelMenuOpen, modelMenuOpen, configuredModels, setSelectedModelId,
  };
}
