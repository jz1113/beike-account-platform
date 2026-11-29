import { canvasMediaKind, persistCanvasMedia } from "../application/canvasNodeFactory";
import { buildQuickCanvasNode } from "../application/canvasQuickNode";
import { fitCanvasVideoSize } from '../model/canvasNodeGeometry';
import { canvasWorkflowUploadError, canvasWorkflowUploadSlot } from "../model/videoWorkflowMigrations";
import { t } from '@client/shared/i18n';
import { formatServiceError } from '@client/shared/i18n/serviceError';
import { canvasNodeTitle } from "../application/canvasNodeTitle";
import type { CanvasQuickNodeType } from '../model/types';
import type { CanvasNode, CanvasProject, CanvasSubject } from '../model/types';
import { useAppStore } from '@client/store';
import { useCanvasStore } from '../store/useCanvasStore';
import { useCallback, useEffect, useMemo, useRef, useState, type ChangeEvent, type MouseEvent, type RefObject } from 'react';

type CanvasStore = ReturnType<typeof useCanvasStore.getState>;

type StarterNodeKind = 'text-video' | 'image-background' | 'first-frame-video';

export function useCanvasNodeActions(options: {
  currentProject: CanvasProject | undefined;
  readView: () => { pan: { x: number; y: number }; zoom: number };
  canvasViewportRef: RefObject<HTMLDivElement | null>;
  selectedNodeId: string | null;
  setSelectedNodeId: (id: string | null) => void;
  draggingNodeId: string | null;
  addNode: CanvasStore['addNode'];
  updateNode: CanvasStore['updateNode'];
  deleteNode: CanvasStore['deleteNode'];
}) {
  const {
    currentProject, readView, canvasViewportRef, setSelectedNodeId,
    addNode, updateNode,
  } = options;

  const [editingDrawingId, setEditingDrawingId] = useState<string | null>(null);
  const drawingPress = useRef<{ x: number; y: number } | null>(null);
  const [editingNodeTitleId, setEditingNodeTitleId] = useState<string | null>(null);
  const [tempNodeTitle, setTempNodeTitle] = useState('');
  const [previewMedia, setPreviewMedia] = useState<{ url: string; type: 'image' | 'video' } | null>(null);
  const fileInputRef = useRef<HTMLInputElement>(null);
  const replacementNodeRef = useRef<string | null>(null);
  const [nodeMenu, setNodeMenu] = useState<{ screenX: number; screenY: number; x: number; y: number; centerNode?: boolean } | null>(null);

  const handleStartEditNodeTitle = (node: CanvasNode, e?: MouseEvent) => {
    e?.stopPropagation();
    setEditingNodeTitleId(node.id);
    setTempNodeTitle(canvasNodeTitle(node, t) || '');
  };

  const handleSaveNodeTitle = (nodeId: string) => {
    if (currentProject) {
      const trimmed = tempNodeTitle.trim();
      const node = currentProject.nodes.find((item) => item.id === nodeId);
      if (node && trimmed === canvasNodeTitle(node, t)) {
        setEditingNodeTitleId(null);
        return;
      }
      updateNode(currentProject.id, nodeId, {
        title: trimmed || (node?.type === 'video' ? '视频素材' : '图片素材'),
        defaultTitleKind: null,
      });
    }
    setEditingNodeTitleId(null);
  };

  const handleAddNodeToComposer = (node: CanvasNode, e?: MouseEvent) => {
    e?.stopPropagation();
    if (!currentProject) return;
    setEditingDrawingId(null);
    useAppStore.getState().requestAssistantCanvasReference(currentProject.id, node.id);
  };

  const closeNodeMenu = useCallback(() => setNodeMenu(null), []);
  useEffect(() => {
    closeNodeMenu();
    replacementNodeRef.current = null;
    setEditingDrawingId(null);
    setEditingNodeTitleId(null);
    setPreviewMedia(null);
  }, [currentProject?.id, closeNodeMenu]);

  const handleFileChange = async (e: ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0];
    const replacementId = replacementNodeRef.current;
    replacementNodeRef.current = null;
    e.target.value = '';
    if (!file || !currentProject) return;
    const targetProject = currentProject;
    const { pan, zoom } = readView();
    const viewCenterX = (-pan.x + (canvasViewportRef.current?.clientWidth || 900) / 2) / zoom;
    const viewCenterY = (-pan.y + (canvasViewportRef.current?.clientHeight || 600) / 2) / zoom;
    try {
      if (replacementId) {
        const mismatch = canvasWorkflowUploadError(canvasWorkflowUploadSlot(targetProject, replacementId), canvasMediaKind(file));
        if (mismatch) { window.alert(mismatch); return; }
      }
      const media = await persistCanvasMedia(file, viewCenterX, viewCenterY);
      if (replacementId) {
        const current = useCanvasStore.getState().projects.find(project => project.id === targetProject.id)
          ?.nodes.find(node => node.id === replacementId);
        if (!current || current.layerLocked) return;
        const { resultWidth, resultHeight } = media;
        const size = media.type === 'video' && resultWidth && resultHeight
          ? fitCanvasVideoSize(resultWidth, resultHeight, Math.max(current.width, current.height))
          : undefined;
        updateNode(targetProject.id, replacementId, {
          ...size,
          missingMedia: media.missingMedia,
          imageUrl: media.imageUrl,
          videoUrl: media.videoUrl,
          audioUrl: media.audioUrl,
          type: media.type,
          resultWidth,
          resultHeight,
        });
      } else addNode(targetProject.id, media);
    } catch (error) {
      window.alert(formatServiceError(error, t, 'canvasMedia.uploadFailed'));
    }
  };

  const nodes = useMemo(() => currentProject?.nodes ?? [], [currentProject?.nodes]);

  const canvasSubjects = useMemo<CanvasSubject[]>(() => {
    return nodes
      .filter((n) => (n.type === 'image' || n.type === 'video') && (n.imageUrl || n.videoUrl))
      .map((n) => ({
        id: n.id,
        name: n.title || (n.type === 'video' ? '视频素材' : '图片素材'),
        type: n.type as 'image' | 'video',
        url: (n.imageUrl || n.videoUrl)!,
      }));
  }, [nodes]);

  const handleCreateStarterNode = useCallback((kind: StarterNodeKind) => {
    if (!currentProject) return;
    const viewport = canvasViewportRef.current;
    const { pan, zoom } = readView();
    const centerX = (-pan.x + (viewport?.clientWidth || 900) / 2) / zoom;
    const centerY = (-pan.y + (viewport?.clientHeight || 600) / 2) / zoom;
    const isImage = kind === 'image-background';
    const title = kind === 'text-video' ? '文字生视频' : kind === 'image-background' ? '图片换背景' : '首帧生成视频';
    const id = crypto.randomUUID();
    const width = isImage ? 250 : 444;
    const height = 250;

    addNode(currentProject.id, {
      id,
      type: 'drawing',
      generationKind: isImage ? 'image' : 'video',
      title,
      x: Math.round(centerX - width / 2),
      y: Math.round(centerY - height / 2),
      width,
      height,
      drawing: isImage
        ? { model: '', quality: 'medium', aspect: '1:1', count: 1, references: [] }
        : {
            model: '',
            quality: '480P',
            aspect: '16:9',
            count: 1,
            references: [],
            ...(kind === 'first-frame-video' ? { refMode: 'first_frame' } : {}),
          },
    });
    setSelectedNodeId(id);
    setEditingDrawingId(id);
  }, [addNode, currentProject, readView, setSelectedNodeId, canvasViewportRef]);

  const openNodeMenuAt = useCallback((clientX: number, clientY: number, centerNode = false) => {
    const rect = canvasViewportRef.current?.getBoundingClientRect();
    if (!rect) return;
    const { pan, zoom } = readView();
    setNodeMenu({
      screenX: clientX,
      screenY: clientY,
      x: (clientX - rect.left - pan.x) / zoom,
      y: (clientY - rect.top - pan.y) / zoom,
      centerNode,
    });
  }, [readView, canvasViewportRef]);

  const handleCreateQuickNode = useCallback((kind: CanvasQuickNodeType) => {
    if (!currentProject) return;
    const id = crypto.randomUUID();
    const { pan, zoom } = readView();
    const centerX = nodeMenu?.x ?? ((canvasViewportRef.current?.clientWidth || 1000) / 2 - pan.x) / zoom - 150;
    const centerY = nodeMenu?.y ?? ((canvasViewportRef.current?.clientHeight || 700) / 2 - pan.y) / zoom - 140;
    const newNode = buildQuickCanvasNode(kind, { x: centerX, y: centerY }, { id });
    if (nodeMenu?.centerNode && kind !== 'storyboard-node') {
      newNode.x -= newNode.width / 2;
      newNode.y -= newNode.height / 2;
    }
    const viewport = canvasViewportRef.current;
    if (kind === 'storyboard-node' && viewport) {
      const left = (16 - pan.x) / zoom;
      const top = (16 - pan.y) / zoom;
      const right = (viewport.clientWidth - 16 - pan.x) / zoom;
      const bottom = (viewport.clientHeight - 16 - pan.y) / zoom;
      newNode.x = Math.round(Math.max(left, Math.min(newNode.x, right - newNode.width)));
      newNode.y = Math.round(Math.max(top, Math.min(newNode.y, bottom - newNode.height)));
    }

    addNode(currentProject.id, newNode);
    setSelectedNodeId(id);
    if (newNode.type === 'drawing' && !newNode.studioSubType) {
      setEditingDrawingId(id);
    }
    closeNodeMenu();
  }, [addNode, closeNodeMenu, currentProject, nodeMenu, setSelectedNodeId, canvasViewportRef, readView]);

  return {
    canvasSubjects,
    editingDrawingId,
    setEditingDrawingId,
    drawingPress,
    editingNodeTitleId,
    setEditingNodeTitleId,
    tempNodeTitle,
    setTempNodeTitle,
    previewMedia,
    setPreviewMedia,
    fileInputRef,
    replacementNodeRef,
    nodeMenu,
    closeNodeMenu,
    handleStartEditNodeTitle,
    handleSaveNodeTitle,
    handleAddNodeToComposer,
    handleFileChange,
    handleCreateStarterNode,
    openNodeMenuAt,
    handleCreateQuickNode,
  };
}
