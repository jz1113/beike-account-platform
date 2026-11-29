import { useI18n, type TranslationKey } from '@client/shared/i18n';
import { useEffect, useRef, useState, type ComponentType } from 'react';
import { buildQuickCanvasNode } from "../../application/canvasQuickNode";
import { persistCanvasMedia } from "../../application/canvasNodeFactory";
import { useCanvasStore } from '../../store/useCanvasStore';
import type { CanvasNode, CanvasSpecializedSettings } from '../../model/types';
import type { ViewfinderRatio } from './CanvasThreeDViewerModal';

export type ThreeDModelId =
  | 'hunyuan-3d-pro-fal'
  | 'hunyuan-3d-rapid-fal'
  | 'hunyuan-3d-smart-topology-fal'
  | 'tripo-h3'
  | 'hunyuan-3d-v3.1-huya'
  | 'hunyuan-3d-v3.0-huya'
  | 'tripo-3d-v3.1-huya';

type ThreeDMaterialMode = 'geometry' | 'texture' | 'pbr';

interface ThreeDModelMenuItem {
  id: string;
  label: string;
  brand: 'hunyuan' | 'tripo';
  defaultModelId: ThreeDModelId;
}

export const THREE_D_MODEL_MENU_ITEMS: readonly ThreeDModelMenuItem[] = [
  { id: 'hunyuan-3d-fal', label: 'Hunyuan 3D - Fal', brand: 'hunyuan', defaultModelId: 'hunyuan-3d-pro-fal' },
  { id: 'hunyuan-3d-smart-topology-fal', label: 'Hunyuan 3D Topology - Fal', brand: 'hunyuan', defaultModelId: 'hunyuan-3d-smart-topology-fal' },
  { id: 'tripo-h3', label: 'Tripo H3.1 - Fal', brand: 'tripo', defaultModelId: 'tripo-h3' },
  { id: 'hunyuan-3d-v3.1-huya', label: '海艺腾讯混元-v3.1', brand: 'hunyuan', defaultModelId: 'hunyuan-3d-v3.1-huya' },
  { id: 'hunyuan-3d-v3.0-huya', label: '海艺腾讯混元-v3.0', brand: 'hunyuan', defaultModelId: 'hunyuan-3d-v3.0-huya' },
  { id: 'tripo-3d-v3.1-huya', label: '海艺Tripo-v3.1', brand: 'tripo', defaultModelId: 'tripo-3d-v3.1-huya' },
] as const;

export const THREE_D_MATERIAL_OPTIONS: ReadonlyArray<{ id: ThreeDMaterialMode; label?: TranslationKey }> = [
  { id: 'geometry', label: 'canvasNodes.threeD.geometry' },
  { id: 'texture', label: 'canvasNodes.threeD.texture' },
  { id: 'pbr' },
];

export function resolveThreeDModelId(raw?: string): ThreeDModelId {
  switch (raw) {
    case 'hunyuan-3d-rapid-fal':
    case 'hunyuan-3d-smart-topology-fal':
    case 'tripo-h3':
    case 'hunyuan-3d-v3.1-huya':
    case 'hunyuan-3d-v3.0-huya':
    case 'tripo-3d-v3.1-huya':
      return raw;
    default:
      return 'hunyuan-3d-pro-fal';
  }
}

export function resolveThreeDMaterial(state: CanvasSpecializedSettings): ThreeDMaterialMode {
  if (state.threeDMaterial === 'geometry' || state.threeDMaterial === 'texture' || state.threeDMaterial === 'pbr') {
    return state.threeDMaterial;
  }
  return state.textured === false ? 'geometry' : 'texture';
}

export interface CanvasThreeDNodeProps {
  node: CanvasNode;
  sources: CanvasNode[];
  projectId: string;
  selected?: boolean;
  busy: boolean;
  locked: boolean;
  disabled: boolean;
  error: string;
  ModelPreview: ComponentType<{ url: string; className?: string }>;
  onStart: () => void;
  onPoll: () => void;
  onChange: (patch: Partial<CanvasNode>) => void;
  patchState: (patch: Partial<CanvasSpecializedSettings>, result?: Partial<CanvasNode>) => void;
}

export function useCanvasThreeDNode({
  node,
  sources,
  projectId,
  selected = true,
  busy,
  locked,
  disabled,
  error,
  ModelPreview,
  onStart,
  onPoll,
  onChange,
  patchState,
}: CanvasThreeDNodeProps) {
  const { t } = useI18n();
  const state = node.specialized ?? {};
  const modelId = resolveThreeDModelId(state.threeDModel);
  const material = resolveThreeDMaterial(state);
  const isHunyuanFalFamily = modelId === 'hunyuan-3d-pro-fal' || modelId === 'hunyuan-3d-rapid-fal';
  const isTopology = modelId === 'hunyuan-3d-smart-topology-fal';
  const hasContent = Boolean(node.modelUrl || node.imageUrl);

  const activeMenuItem = isHunyuanFalFamily
    ? THREE_D_MODEL_MENU_ITEMS[0]
    : THREE_D_MODEL_MENU_ITEMS.find((item) => item.defaultModelId === modelId) || THREE_D_MODEL_MENU_ITEMS[0];

  const activeMaterialOption =
    THREE_D_MATERIAL_OPTIONS.find((item) => item.id === material) || THREE_D_MATERIAL_OPTIONS[1];

  const [openPopover, setOpenPopover] = useState<'model' | 'variant' | 'material' | 'more' | null>(null);
  const [viewerOpen, setViewerOpen] = useState(false);
  const [editingLabel, setEditingLabel] = useState(false);
  const [labelDraft, setLabelDraft] = useState(node.title || '3D');
  const [uploadingRef, setUploadingRef] = useState(false);
  const editorAnchor = useRef<HTMLDivElement>(null);
  const panelRef = useRef<HTMLDivElement>(null);
  const fileInputRef = useRef<HTMLInputElement>(null);
  const pointerDownPosRef = useRef<{ x: number; y: number } | null>(null);

  useEffect(() => {
    setLabelDraft(node.title || '3D');
  }, [node.title]);

  useEffect(() => {
    if (!openPopover) return;
    const handlePointerDown = (event: PointerEvent) => {
      if (!panelRef.current?.contains(event.target as Node)) {
        setOpenPopover(null);
      }
    };
    document.addEventListener('pointerdown', handlePointerDown);
    return () => document.removeEventListener('pointerdown', handlePointerDown);
  }, [openPopover]);

  const imageSources = sources.filter((source) => Boolean(source.imageUrl && !source.missingMedia));
  const modelSources = sources.filter((source) => Boolean(source.modelUrl));
  const textFromSources = sources
    .filter((source) => ['prompt', 'note'].includes(source.type) && source.content)
    .map((source) => source.content)
    .join('\n');

  const handleUploadReferenceImage = async (file?: File) => {
    if (!file || uploadingRef || locked) return;
    setUploadingRef(true);
    try {
      const media = await persistCanvasMedia(file, node.x - 320, node.y);
      const refId = crypto.randomUUID();
      useCanvasStore.getState().addNode(projectId, {
        ...media,
        id: refId,
        x: Math.round(node.x - (media.width || 250) - 64),
        y: Math.round(node.y + imageSources.length * 44),
      });
      const nextRefs = Array.from(new Set([...(node.referenceNodeIds || []), refId]));
      onChange({ referenceNodeIds: nextRefs });
    } catch {
      // Upload errors are surfaced if needed on next action
    } finally {
      setUploadingRef(false);
    }
  };

  const handleCaptureToCanvas = (dataUrl: string, width: number, height: number, ratio: ViewfinderRatio) => {
    const targetW = 280;
    const targetH = Math.max(160, Math.round((targetW * height) / Math.max(1, width)));
    useCanvasStore.getState().addNode(projectId, {
      type: 'image',
      title: `${node.title || '3D'} 视角 (${ratio})`,
      imageUrl: dataUrl,
      x: Math.round(node.x + (node.width || 375) + 72),
      y: Math.round(node.y),
      width: targetW,
      height: targetH,
      resultWidth: width,
      resultHeight: height,
      referenceNodeIds: [node.id],
    });
  };

  const handleImportToDirector = () => {
    const store = useCanvasStore.getState();
    const project = store.projects.find((item) => item.id === projectId);
    const existingDirector = project?.nodes.find(
      (item) => item.studioSubType === 'director-3d' && (item.referenceNodeIds || []).includes(node.id),
    );
    let directorId = existingDirector?.id;

    if (!directorId) {
      directorId = crypto.randomUUID();
      const baseDirector = buildQuickCanvasNode(
        'director-3d',
        { x: Math.round(node.x + (node.width || 375) + 88), y: Math.round(node.y) },
        { referenceNodeIds: [node.id] },
      );
      store.addNode(projectId, {
        ...baseDirector,
        id: directorId,
        specialized: {
          ...baseDirector.specialized,
          objects: [
            {
              label: node.title || '3D模型',
              x: 0,
              z: 0,
              width: 1.8,
              height: 2.2,
              depth: 1.4,
              color: '#d2987a',
            },
          ],
        },
      });
    }

    const targetDirectorId = directorId;
    window.setTimeout(() => {
      window.dispatchEvent(
        new CustomEvent('canvas:open-director-3d', {
          detail: { nodeId: targetDirectorId, sourceNodeId: node.id },
        }),
      );
    }, 40);
  };

  const cardHeight = node.height || 250;
  const showPromptPanel = selected;

  return {
    editorAnchor, node, cardHeight, hasContent, selected, setViewerOpen, t,
    setEditingLabel, editingLabel, labelDraft, setLabelDraft, onChange, pointerDownPosRef, ModelPreview,
    state, busy, viewerOpen, handleCaptureToCanvas, handleImportToDirector, showPromptPanel, panelRef,
    fileInputRef, handleUploadReferenceImage, isTopology, locked, uploadingRef, imageSources, modelSources,
    textFromSources, error, setOpenPopover, activeMenuItem, openPopover, modelId, patchState,
    isHunyuanFalFamily, activeMaterialOption, material, onPoll, disabled, onStart,
  };
}
