import { useRef, useState, type MouseEvent, type PointerEvent } from 'react';
import { imageOutputTier } from '@shared/domain/media/imageCapabilities';
import { useCanvasToolConfig } from '@client/shared/hooks/useCanvasToolConfig';
import { useLightboxEditImage } from './LightboxMediaPanel';
import type { DragBox, MarkerPoint, SmartEditModalProps } from './smartEditTypes';

type Point = { x: number; y: number };

function imagePoint(event: PointerEvent<HTMLDivElement>): Point {
  const rect = event.currentTarget.getBoundingClientRect();
  const percentage = (delta: number, length: number) => Math.max(0, Math.min(100, delta / length * 100));
  return { x: percentage(event.clientX - rect.left, rect.width), y: percentage(event.clientY - rect.top, rect.height) };
}

function selectionBox(start: Point, end: Point): DragBox {
  return { x: Math.min(start.x, end.x), y: Math.min(start.y, end.y), width: Math.abs(end.x - start.x), height: Math.abs(end.y - start.y) };
}

export function useSmartEditState({ onClose, imageUrl, onSubmitSmartEdit }: SmartEditModalProps) {
  const [history, setHistory] = useState<MarkerPoint[][]>([[]]);
  const [historyIndex, setHistoryIndex] = useState(0);
  const [activeMarkerId, setActiveMarkerId] = useState('');
  const [zoomLevel, setZoomLevel] = useState(100);
  const [prompt, setPrompt] = useState('');
  const [editMode, setEditMode] = useState<'box' | 'point'>('box');
  const [currentDragBox, setCurrentDragBox] = useState<DragBox | null>(null);
  const drag = useRef<{ pointerId: number; start: Point } | null>(null);
  const image = useLightboxEditImage(imageUrl);
  const config = useCanvasToolConfig();
  const markers = history[historyIndex];

  const saveMarkers = (next: MarkerPoint[]) => {
    setHistory([...history.slice(0, historyIndex + 1), next]);
    setHistoryIndex(historyIndex + 1);
  };

  const addMarker = (type: 'box' | 'point', position: Point | DragBox) => {
    const id = crypto.randomUUID();
    saveMarkers([...markers, { id, type, ...position, index: markers.length + 1 }]);
    setActiveMarkerId(id);
  };

  const isMarkerControl = (event: PointerEvent<HTMLDivElement>) =>
    (event.target as Element).closest('button, [data-edit-marker]');

  const handlePointerDown = (event: PointerEvent<HTMLDivElement>) => {
    if (!image.size || !event.isPrimary || event.button !== 0 || isMarkerControl(event)) return;
    const start = imagePoint(event);
    drag.current = { pointerId: event.pointerId, start };
    event.currentTarget.setPointerCapture(event.pointerId);
  };

  const handlePointerMove = (event: PointerEvent<HTMLDivElement>) => {
    if (editMode !== 'box' || drag.current?.pointerId !== event.pointerId) return;
    setCurrentDragBox(selectionBox(drag.current.start, imagePoint(event)));
  };

  const handlePointerCancel = (event: PointerEvent<HTMLDivElement>) => {
    if (drag.current?.pointerId !== event.pointerId) return;
    drag.current = null;
    setCurrentDragBox(null);
  };

  const handlePointerUp = (event: PointerEvent<HTMLDivElement>) => {
    if (drag.current?.pointerId !== event.pointerId) return;
    const box = selectionBox(drag.current.start, imagePoint(event));
    handlePointerCancel(event);
    if (editMode === 'box' && box.width > 1.5 && box.height > 1.5) addMarker('box', box);
    if (editMode === 'point' && box.width <= 1.5 && box.height <= 1.5) addMarker('point', imagePoint(event));
  };

  const handleRemoveMarker = (id: string, event: MouseEvent) => {
    event.stopPropagation();
    const remaining = markers.filter(marker => marker.id !== id).map((marker, index) => ({ ...marker, index: index + 1 }));
    saveMarkers(remaining);
    if (activeMarkerId === id) setActiveMarkerId(remaining.at(-1)?.id || '');
  };

  const changeHistory = (index: number) => {
    setHistoryIndex(index);
    setActiveMarkerId(history[index].at(-1)?.id || '');
  };

  const canSubmit = Boolean(image.size && config.selectedModelId && prompt.trim());
  const handleSubmit = () => {
    if (!canSubmit) return;
    const submitted = onSubmitSmartEdit({
      markers,
      prompt: prompt.trim(),
      model: config.selectedModelId,
      quality: imageOutputTier(config.selectedQuality),
      aspectRatio: config.selectedAspectId,
    });
    if (submitted !== false) onClose();
  };

  return {
    markers, activeMarkerId, setActiveMarkerId, zoomLevel, prompt, setPrompt, editMode, setEditMode, currentDragBox,
    image, config, handlePointerDown, handlePointerMove, handlePointerUp, handlePointerCancel, handleRemoveMarker,
    canUndo: historyIndex > 0,
    canRedo: historyIndex + 1 < history.length,
    handleUndo: () => changeHistory(historyIndex - 1),
    handleRedo: () => changeHistory(historyIndex + 1),
    handleZoomIn: () => setZoomLevel(level => Math.min(200, level + 25)),
    handleZoomOut: () => setZoomLevel(level => Math.max(50, level - 25)),
    canSubmit, handleSubmit,
  };
}
