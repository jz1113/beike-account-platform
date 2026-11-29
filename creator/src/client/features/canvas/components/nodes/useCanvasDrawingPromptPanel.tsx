import { useCanvasReferenceCandidates } from '../../hooks/useCanvasReferenceCandidates';
import { useI18n } from '@client/shared/i18n';
import { type RefObject, useEffect, useRef, useState } from 'react';
import { type resolveVideoMode } from '@shared/domain/media/videoCapabilities';
import type { CanvasNode } from '../../model/types';
import { canReference, canReferenceVideo, isTextSource } from "../../model/canvasGraph";
import { DEFAULT_PORTRAIT_TEXTURE, portraitTextureEnabled } from "../../model/canvasPortraitTexture";
import { getCanvasGridSkillPreset } from '../stage/CanvasImageToolSubmenus';
import { videoPromptSkill } from '@shared/domain/assistant/skills/videoPromptSkills';
import { linkCanvasPromptPreset } from '../../application/canvasPromptPresetReference';
import type { CanvasPromptTemplate } from '../../model/canvasPromptPresets';
import { useCanvasStore } from '../../store/useCanvasStore';
import type { loadCanvasGenerationModels } from "../../application/canvasNodeFactory";
import type { VideoPromptOptimization } from '@client/shared/agent/videoPromptOptimizer';

type CanvasDrawingConfig = NonNullable<CanvasNode['drawing']>;

export interface Props {
  editorAnchor: RefObject<HTMLDivElement | null>;
  node: CanvasNode;
  projectId: string;
  nodes: CanvasNode[];
  isVideo: boolean;
  config: CanvasDrawingConfig;
  models: ReturnType<typeof loadCanvasGenerationModels>;
  selectedModel: string;
  videoModel: string;
  videoMode: ReturnType<typeof resolveVideoMode>;
  duration: number;
  busy: boolean;
  uploading: boolean;
  recovering: boolean;
  optimizing: boolean;
  error: string;
  refs: string[];
  frameUrls?: { first?: string; last?: string };
  referenceNames: string[];
  linkedNodes: CanvasNode[];
  linkedTextNodes: CanvasNode[];
  matchingOptimization?: VideoPromptOptimization;
  resultOptimization?: VideoPromptOptimization;
  onChangeConfig: (patch: Partial<CanvasDrawingConfig>) => void;
  onUploadFiles: (files: File[]) => void;
  onMoveMediaRef: (index: number, direction: -1 | 1) => void;
  onReorderMediaRef?: (fromIndex: number, toIndex: number) => void;
  onCancelOptimize: () => void;
  onOptimize?: () => void;
  onGenerate: () => void;
}

export function useCanvasDrawingPromptPanel({
  editorAnchor,
  node,
  projectId,
  nodes,
  isVideo,
  config,
  models,
  selectedModel,
  videoModel,
  videoMode,
  duration,
  busy,
  uploading,
  recovering,
  optimizing,
  error,
  refs,
  frameUrls,
  referenceNames,
  linkedNodes,
  linkedTextNodes,
  matchingOptimization,
  onChangeConfig,
  onUploadFiles,
  onMoveMediaRef,
  onReorderMediaRef,
  onCancelOptimize,
  onOptimize,
  onGenerate,
}: Props) {
  const { t } = useI18n();
  const updateNode = useCanvasStore((s) => s.updateNode);
  const addEdge = useCanvasStore((s) => s.addEdge);
  const fileInput = useRef<HTMLInputElement>(null);
  const promptInput = useRef<{
    insertReference: (index: number) => void;
    insertToken: (token: string) => void;
    insertText?: (text: string) => void;
  }>(null);
  const [showUpstreamTextPreview, setShowUpstreamTextPreview] = useState(false);
  const [showPromptLibrary, setShowPromptLibrary] = useState(false);
  const isPortraitTextureMode = Boolean(
    !isVideo && portraitTextureEnabled(node),
  );
  const activeGridSkill = !isVideo
    ? getCanvasGridSkillPreset(
        node.specialized?.operation?.startsWith('skill:')
          ? node.specialized.operation.slice('skill:'.length)
          : node.title,
      )
    : undefined;
  const [portraitPopoverOpen, setPortraitPopoverOpen] = useState(false);
  const [portraitChipHover, setPortraitChipHover] = useState(false);
  const portraitTexture = {
    ...DEFAULT_PORTRAIT_TEXTURE,
    ...(config.portraitTexture || {}),
    isActive: isPortraitTextureMode,
  };

  useEffect(() => {
    if (!portraitPopoverOpen) return;
    const onPointerDown = (event: PointerEvent) => {
      const target = event.target as Element | null;
      if (!target?.closest('[data-portrait-texture-root="true"]') && !target?.closest('[data-portrait-texture-toggle="true"]')) {
        setPortraitPopoverOpen(false);
      }
    };
    document.addEventListener('pointerdown', onPointerDown);
    return () => document.removeEventListener('pointerdown', onPointerDown);
  }, [portraitPopoverOpen]);

  const candidates = useCanvasReferenceCandidates(projectId, node, nodes);
  const referenceUrls = new Set(refs);
  const availableCanvasMediaNodes = candidates.filter((candidate) => {
    if (isTextSource(candidate)) return true;
    const url = isVideo ? candidate.videoUrl || candidate.imageUrl : candidate.imageUrl;
    return Boolean(url && !referenceUrls.has(url) && (canReference(candidate) || (isVideo && canReferenceVideo(candidate))));
  });

  const connectedOptimizer = isVideo
    ? linkedNodes.find((item) => item.studioSubType === 'video-prompt-optimizer')
    : undefined;
  const matchedVideoSkill = isVideo ? videoPromptSkill(videoModel, videoMode) : undefined;
  const isMotionControl = isVideo && node.studioSubType === 'motion-control';

  function disconnectTextReference(id: string) {
    const state = useCanvasStore.getState();
    const current = state.projects.find(item => item.id === projectId);
    const edges = current?.edges?.filter(edge => edge.sourceNodeId === id && edge.targetNodeId === node.id);
    if (edges?.length) edges.forEach(edge => state.deleteEdge(projectId, edge.id));
    else {
      const target = current?.nodes.find(item => item.id === node.id);
      if (target) updateNode(projectId, node.id, { referenceNodeIds: target.referenceNodeIds?.filter(ref => ref !== id) });
    }
  }

  const handleApplyPromptTemplate = (preset: CanvasPromptTemplate) =>
    !busy && linkCanvasPromptPreset(projectId, node.id, preset);

  return {
    editorAnchor, isVideo, t, videoMode, frameUrls, uploading, busy,
    node, fileInput, refs, referenceNames, linkedNodes, linkedTextNodes, availableCanvasMediaNodes,
    showUpstreamTextPreview, setShowUpstreamTextPreview, onUploadFiles, promptInput, onChangeConfig, onMoveMediaRef, onReorderMediaRef,
    addEdge, projectId, updateNode, showPromptLibrary, handleApplyPromptTemplate, disconnectTextReference,
    setShowPromptLibrary, isPortraitTextureMode, portraitPopoverOpen, setPortraitChipHover, setPortraitPopoverOpen, portraitChipHover, portraitTexture,
    activeGridSkill, onGenerate, models, selectedModel, config, duration, isMotionControl,
    optimizing, onCancelOptimize, connectedOptimizer, matchedVideoSkill,
    recovering, matchingOptimization, error, onOptimize,
  };
}
