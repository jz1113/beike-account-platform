import { useI18n } from '@client/shared/i18n';
import { formatServiceError } from '@client/shared/i18n/serviceError';
import { canvasNodeTitle } from "../../application/canvasNodeTitle";
import { useContext, useEffect, useRef, useState } from 'react';
import type React from 'react';
import { calculateDisplayResolution } from "../../model/canvasNodeGeometry";
import { DEFAULT_PORTRAIT_TEXTURE } from "../../model/canvasPortraitTexture";
import { extractVideoFrame } from "../../application/canvasVideoFrame";
import { useSeedancePrecheck } from '@client/shared/api/generation/seedancePrecheck';
import { useCanvasStore } from '../../store/useCanvasStore';
import { NativeStudioCommandsContext } from '../../hooks/useNativeStudioCommands';
import { isStudioPersonCardSlot } from "../../application/studioStoryboard";
import { canvasWorkflowUploadSlot } from "../../model/videoWorkflowMigrations";
import type { CanvasNode } from '../../model/types';

export interface CanvasStageNodeProps {
  isSelected: boolean;
  isPrimarySelected: boolean;
  isRefHighlighted?: boolean;
  multiSelected: boolean;
  handleNodeClick?: (node: CanvasNode, event: React.MouseEvent) => boolean;
  onNodeContextMenu?: (node: CanvasNode, event: React.MouseEvent) => void;
  node: CanvasNode;
  nodes: CanvasNode[];
  projectId: string;
  zoom: number;
  draggingNodeId: string | null;
  draggingNodePos: { x: number; y: number } | null;
  editingDrawingId: string | null;
  editingNodeTitleId: string | null;
  tempNodeTitle: string;
  drawingPress: React.MutableRefObject<{ x: number; y: number } | null>;
  fileInputRef: React.RefObject<HTMLInputElement | null>;
  replacementNodeRef: React.MutableRefObject<string | null>;
  setSelectedNodeId: (id: string | null) => void;
  setEditingDrawingId: (id: string | null) => void;
  setTempNodeTitle: (value: string) => void;
  setEditingNodeTitleId: (id: string | null) => void;
  handleNodeDragStart: (node: CanvasNode, e: React.MouseEvent) => void;
  handleStartEditNodeTitle: (node: CanvasNode, e?: React.MouseEvent) => void;
  handleSaveNodeTitle: (nodeId: string) => void;
  handleAddNodeToComposer: (node: CanvasNode, e?: React.MouseEvent) => void;
  setPreviewMedia: (media: { url: string; type: 'image' | 'video' } | null) => void;
  updateNode: (projectId: string, nodeId: string, patch: Partial<CanvasNode>) => void;
  deleteNode: (projectId: string, nodeId: string) => void;
  onRegenerate: (node: CanvasNode) => void;
}

export interface Props extends CanvasStageNodeProps {
  isSelected: boolean;
  isGenerating: boolean;
}

export function useCanvasStageToolbar({
  node, nodes, isSelected, isGenerating, editingNodeTitleId, tempNodeTitle, projectId,
  fileInputRef, replacementNodeRef,
  setTempNodeTitle, setEditingNodeTitleId, handleSaveNodeTitle, handleStartEditNodeTitle,
  setPreviewMedia,
  setSelectedNodeId, setEditingDrawingId, updateNode,
}: Props) {
  const { t } = useI18n();
  const displayTitle = canvasNodeTitle(node, t);
  const [extracting, setExtracting] = useState(false);
  const [toolsMenuOpen, setToolsMenuOpen] = useState(false);
  const [pinMenuOpen, setPinMenuOpen] = useState(false);
  const [precheckRequested] = useState(false);
  const toolbarRef = useRef<HTMLDivElement>(null);
  const studioCommands = useContext(NativeStudioCommandsContext);

  const addNode = useCanvasStore((s) => s.addNode);
  const switchNodeRun = useCanvasStore((s) => s.switchNodeRun);

  const isVideo = node.type === 'video' || (node.type === 'drawing' && node.generationKind === 'video');
  const videoUrl = node.videoUrl;
  const imageUrl = node.imageUrl;
  const isImage = !isVideo && Boolean(imageUrl);
  const imageTool = isImage ? node.activeUploadTool : null;
  const toolsLabel = t(isVideo ? 'canvasMedia.toolbar.videoTools' : 'canvasMedia.toolbar.imageTools');
  const project = useCanvasStore.getState().projects.find(project => project.id === projectId);
  const settings = node.studioRaw?.settings as Record<string, unknown> | undefined;
  const mediaSlot = node.type === 'image' || node.type === 'video' ? canvasWorkflowUploadSlot(project, node.id) : undefined;
  const mediaRole = settings?.beikeStoryboardSourceId && settings.beikeStoryboardActive === false
    ? t('canvasMedia.toolbar.disabledStoryboard')
    : mediaSlot && !('hideRoleLabel' in mediaSlot) ? t(mediaSlot.label) : undefined;
  const personMaskStatus = toolsMenuOpen && isImage && isStudioPersonCardSlot(
    project?.studioScene, node.id,
  ) ? (settings?.beikePersonMaskedUrl === imageUrl ? t('canvasMedia.toolbar.masked') : t('canvasNodes.audio.auto')) : undefined;
  const hasMedia = Boolean(isVideo ? videoUrl : imageUrl);
  const mediaUrl = (isVideo ? videoUrl : imageUrl) || '';

  const precheckMap = useSeedancePrecheck(
    hasMedia && precheckRequested ? [{ url: mediaUrl, mediaType: isVideo ? 'video' : 'image' }] : [],
    Boolean(hasMedia && precheckRequested),
  );
  const mediaPrecheck = mediaUrl ? precheckMap.get(mediaUrl) : undefined;

  useEffect(() => {
    if (!isSelected) {
      setToolsMenuOpen(false);
      setPinMenuOpen(false);
    }
  }, [isSelected]);

  useEffect(() => {
    if (!toolsMenuOpen && !pinMenuOpen) return;
    const onPointerDown = (e: PointerEvent) => {
      const target = e.target as Element | null;
      if (target?.closest?.('[data-grid-skills-submenu="true"], [data-quick-grid-split-picker="true"]')) {
        return;
      }
      if (!toolbarRef.current?.contains(e.target as Node)) {
        setToolsMenuOpen(false);
        setPinMenuOpen(false);
      }
    };
    document.addEventListener('pointerdown', onPointerDown);
    return () => document.removeEventListener('pointerdown', onPointerDown);
  }, [toolsMenuOpen, pinMenuOpen]);

  const closeAllMenus = () => {
    setToolsMenuOpen(false);
    setPinMenuOpen(false);
  };

  const createDepthVideo = (resolution: '480p' | '720p') => {
    if (!studioCommands?.insert || !studioCommands.connect) return;
    const scene = studioCommands.read();
    const id = crypto.randomUUID();
    const x = node.x + node.width + 64;
    const height = 250;
    const y = Math.max(node.y, ...scene.nodes.filter(item => Number(item.x || 0) < x + 344 && Number(item.x || 0) + Number(item.width || 0) > x)
      .map(item => Number(item.y || 0) + Number(item.height || 0) + 32));
    studioCommands.insert({
      id, type: 'gen-video', nodeName: `深度视频 · ${resolution}`, x, y, width: 320, height,
      prompt: '深度动作捕捉',
      settings: { beikeOperation: 'depth-video', resolution },
    });
    studioCommands.connect([...scene.connections, { id: crypto.randomUUID(), from: node.id, to: id }]);
    void studioCommands.run(id).catch(error => {
      studioCommands.update(id, undefined, { errorMsg: error instanceof Error ? error.message : '深度视频生成失败' });
    });
  };

  const handleExtractSingleFrame = async (atSec: number, suffix: string) => {
    if (!videoUrl || extracting) return;
    try {
      setExtracting(true);
      const { dataUrl, width, height } = await extractVideoFrame(videoUrl, atSec);
      const w = Math.min(width || 280, 320);
      const h = Math.round(w * ((height || 280) / (width || 280)));
      const x = node.x + node.width + 64;
      let y = node.y;
      const siblings = useCanvasStore.getState().projects.find(project => project.id === projectId)?.nodes ?? [];
      const column = siblings.filter(item => !item.layerHidden && item.x < x + w && item.x + item.width > x);
      for (const item of column.sort((a, b) => a.y - b.y)) {
        if (item.y < y + h + 24 && item.y + item.height + 24 > y) y = item.y + item.height + 24;
      }
      addNode(projectId, {
        type: 'image', title: `${node.title || '视频'}-${suffix}`, imageUrl: dataUrl,
        x, y,
        width: w, height: h, resultWidth: width, resultHeight: height,
        referenceNodeIds: [node.id],
      });
    } catch (err) {
      window.alert(formatServiceError(err, t, 'canvasMedia.toolbar.extractFailed'));
    } finally {
      setExtracting(false);
    }
  };

  const handleSpawnDownstream = (kind: 'gen-image' | 'gen-video' | 'doodle' | 'panorama' | 'extract-audio' | 'hd' | 'json' | 'portrait-texture') => {
    const nextId = crypto.randomUUID();
    const x = node.x + node.width + 68;
    const y = node.y;
    if (kind === 'gen-image') {
      addNode(projectId, { id: nextId, type: 'drawing', generationKind: 'image', title: `${node.title || '图片'} · 智能改图`, referenceNodeIds: [node.id], x, y, width: 250, height: 250 });
      setSelectedNodeId(nextId); setEditingDrawingId(nextId);
    } else if (kind === 'portrait-texture') {
      const existing = useCanvasStore.getState().projects.find((p) => p.id === projectId)?.nodes.find(
        (n) =>
          n.type === 'drawing' &&
          (n.title === '人像质感调节' || n.drawing?.portraitTexture?.isActive) &&
          (n.referenceNodeIds || []).includes(node.id),
      );
      if (existing) {
        if (existing.drawing?.portraitTexture?.isActive === false && !existing.layerLocked && existing.status !== 'generating') {
          updateNode(projectId, existing.id, { drawing: { ...existing.drawing, portraitTexture: { ...existing.drawing.portraitTexture, isActive: true } } });
        }
        setSelectedNodeId(existing.id);
        setEditingDrawingId(existing.id);
      } else {
        addNode(projectId, {
          id: nextId,
          type: 'drawing',
          generationKind: 'image',
          title: '人像质感调节',
          referenceNodeIds: [node.id],
          x: node.x + node.width + 88,
          y: node.y,
          width: 540,
          height: 304,
          drawing: {
            model: '',
            quality: 'medium',
            aspect: '16:9',
            count: 1,
            references: imageUrl ? [imageUrl] : [],
            portraitTexture: { ...DEFAULT_PORTRAIT_TEXTURE, isActive: true },
          },
        });
        setSelectedNodeId(nextId);
        setEditingDrawingId(nextId);
      }
    } else if (kind === 'gen-video') {
      addNode(projectId, { id: nextId, type: 'drawing', generationKind: 'video', title: `${node.title || '图片'} · 图生视频`, referenceNodeIds: [node.id], x, y, width: 444, height: 250 });
      setSelectedNodeId(nextId); setEditingDrawingId(nextId);
    } else if (kind === 'doodle') {
      addNode(projectId, { id: nextId, type: 'drawing', studioSubType: 'doodle-canvas', generationKind: 'image', title: '画板节点', referenceImageUrl: imageUrl, referenceNodeIds: [node.id], x, y, width: 360, height: 360 });
      setSelectedNodeId(nextId);
    } else if (kind === 'panorama') {
      addNode(projectId, { id: nextId, type: 'drawing', studioSubType: 'global-perspective', generationKind: 'image', title: '360 全景视角', referenceImageUrl: imageUrl, referenceNodeIds: [node.id], x, y, width: 340, height: 360 });
      setSelectedNodeId(nextId);
    } else if (kind === 'extract-audio' && videoUrl) {
      addNode(projectId, { id: nextId, type: 'audio', title: `${node.title || '视频'} · 提取音频`, audioUrl: videoUrl, referenceNodeIds: [node.id], x, y, width: 320, height: 120 });
      setSelectedNodeId(nextId);
    } else if (kind === 'hd') {
      const existing = useCanvasStore.getState().projects.find((p) => p.id === projectId)?.nodes.find(
        (n) => n.studioSubType === 'jimeng-super-resolution' && (n.referenceNodeIds || []).includes(node.id),
      );
      if (existing) {
        setSelectedNodeId(existing.id);
      } else {
        addNode(projectId, {
          id: nextId,
          type: 'drawing',
          studioSubType: 'jimeng-super-resolution',
          title: '图片增强',
          referenceNodeIds: [node.id],
          x: node.x + node.width + 88,
          y: node.y,
          width: 250,
          height: 250,
        });
        setSelectedNodeId(nextId);
      }
    } else if (kind === 'json') {
      const info = JSON.stringify({
        id: node.id,
        title: node.title || '图片',
        type: node.type,
        resolution: calculateDisplayResolution(node, t('canvasNodes.video.autoFit')) || `${Math.round(node.width)}x${Math.round(node.height)}`,
        url: imageUrl || videoUrl || '',
      }, null, 2);
      addNode(projectId, { id: nextId, type: 'prompt', title: `${node.title || '图片'} · JSON`, content: info, referenceNodeIds: [node.id], x, y, width: 320, height: 220 });
      setSelectedNodeId(nextId);
    }
  };

  const toggleInlineTool = (toolKey: string) => {
    closeAllMenus();
    updateNode(projectId, node.id, {
      activeUploadTool: node.activeUploadTool === toolKey ? null : toolKey,
    });
  };

  const handleTogglePinColor = (color: string) => {
    const current = node.colorPins || [];
    const next = current.includes(color) ? current.filter((c) => c !== color) : [...current, color];
    updateNode(projectId, node.id, { colorPins: next });
  };

  const isCoverDrawing = node.type === 'drawing' && nodes.some(
    item => item.studioSubType === 'cover-prompt-writer' && node.referenceNodeIds?.includes(item.id),
  );
  const usesResultFan = node.type === 'drawing' && (!node.studioSubType || node.studioSubType === 'motion-control');
  const totalRuns = isCoverDrawing || usesResultFan ? 0 : (node.runs?.length ?? 0);
  const activeRun = node.activeRunIndex ?? 0;
  const activePins = node.colorPins || [];
  const hasActiveTool = Boolean(toolsMenuOpen || imageTool);

  return {
    editingNodeTitleId, node, isGenerating, isSelected, t, tempNodeTitle, setTempNodeTitle,
    handleSaveNodeTitle, setEditingNodeTitleId, isVideo, mediaRole, handleStartEditNodeTitle, displayTitle, activePins,
    totalRuns, activeRun, switchNodeRun, projectId, precheckRequested, hasMedia, mediaPrecheck,
    imageTool, toolbarRef, isImage, closeAllMenus, updateNode, toggleInlineTool,
    handleSpawnDownstream, hasActiveTool, toolsLabel, toolsMenuOpen, setPinMenuOpen, setToolsMenuOpen, extracting,
    videoUrl, studioCommands, createDepthVideo, handleExtractSingleFrame, personMaskStatus, settings, setSelectedNodeId,
    setEditingDrawingId, pinMenuOpen, handleTogglePinColor, replacementNodeRef, fileInputRef, mediaUrl, setPreviewMedia,
  };
}
