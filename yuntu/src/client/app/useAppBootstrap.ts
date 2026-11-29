import { useState, useEffect } from 'react';
import { useAppStore } from '@client/store';
import { requestEcommerceCanvas } from '@client/store/appView';
import { syncAppTokenCookie } from '@client/shared/api/apiClient';
import { syncWorkspaceCookie } from '@client/shared/api/workspaceClient';
import { repairWorkflowModelsInStorage, resolveStoredMultimodalModelId } from '@client/shared/models/modelPreferences';
import { useCanvasStore } from '@client/features/canvas/store/useCanvasStore';
import { compilerSettings } from '@client/features/canvas/model/studioConnections';
import type { WorkshopSkill } from '@shared/domain/skills/library';
import { isBuiltInCanvasProject } from '@client/features/canvas/store/canvasProjectDefaults';

export function useWorkspaceBootstrap() {
  useEffect(() => {
    syncAppTokenCookie();
    syncWorkspaceCookie();
    repairWorkflowModelsInStorage();
    resolveStoredMultimodalModelId();
    void useAppStore.getState().refreshAssistantSkills().catch(() => {});
  }, []);
}

/** 首次打开前延后加载；打开后保持挂载，保留后台处理和编辑状态。 */
export function useMountedAfterFirstOpen(isOpen: boolean): boolean {
  const [hasOpened, setHasOpened] = useState(isOpen);
  useEffect(() => {
    if (isOpen) setHasOpened(true);
  }, [isOpen]);
  return isOpen || hasOpened;
}

function isEcommerceCanvas(project: { workshop?: unknown; nativeCommerce?: { kind?: string } }) {
  return project.nativeCommerce?.kind === 'workshop' || Boolean(project.workshop);
}

/** A new collected product must have its own project so existing drafts are never mixed. */
export function applyHydratedRouteView(targetView: 'canvas' | 'home') {
  const app = useAppStore.getState();
  if (app.currentView === 'settings') {
    useAppStore.setState({ previousView: targetView });
    return;
  }
  app.setCurrentView(targetView);
}

interface WorkshopSkillApplication {
  skill: WorkshopSkill;
  brief?: string;
  referenceImages?: string[];
}

export function openEcommerceCanvas(preserveSettings = false, application?: WorkshopSkillApplication) {
  const canvas = useCanvasStore.getState();
  const { product, images } = useAppStore.getState();
  const firstImage = application?.referenceImages?.[0] || product?.picUrl || images[0]?.url;
  const productKey = product ? JSON.stringify([product.platform, product.itemId || product.id, product.skuId, product.title, firstImage]) : undefined;
  const projects = canvas.projects.filter(project => !isBuiltInCanvasProject(project.id));
  const existing = productKey
    ? projects.find(project => project.nativeCommerce?.kind === 'workshop' && project.nativeCommerce.productKey === productKey)
    : projects.find(project => project.id === canvas.activeProjectId && isEcommerceCanvas(project)) || projects.find(isEcommerceCanvas);
  if (existing && !application) canvas.selectProject(existing.id);
  else {
    const created = canvas.createProject(undefined, 'workshop');
    if (created.studioScene && (product || application)) {
      const brief = [product?.title && `商品名称：${product.title}`, product?.price && `参考价格：${product.price}`, application?.brief?.trim()]
        .filter(Boolean).join('\n');
      const rules = application?.skill.promptSnippet.trim();
      const scene = { ...created.studioScene, nodes: created.studioScene.nodes.map(node => {
        if (node.id === `${created.id}-product` && firstImage) return { ...node, content: firstImage };
        if (node.id === `${created.id}-brief` && brief) {
          return { ...node, settings: { ...compilerSettings(node), aiGenerated: true, text: brief } };
        }
        if (rules && (node.id === `${created.id}-design` || node.id === `${created.id}-copy`)) {
          const prompt = [node.prompt, rules].filter(Boolean).join('\n\n');
          return { ...node, prompt, settings: { ...compilerSettings(node), textNodeDraftPrompt: prompt } };
        }
        return node;
      }) };
      if (productKey && !application) {
        useCanvasStore.setState(state => ({ projects: state.projects.map(project => project.id === created.id && project.nativeCommerce
          ? { ...project, nativeCommerce: { ...project.nativeCommerce, productKey } }
          : project) }));
      }
      canvas.syncStudioScene(created.id, scene);
    }
  }
  if (preserveSettings) applyHydratedRouteView('canvas');
  else useAppStore.getState().setCurrentView('canvas');
}

function navigateWithSettingsGuard(navigate: () => void) {
  const event = new CustomEvent('app:before-navigate', { cancelable: true, detail: { navigate } });
  if (window.dispatchEvent(event)) navigate();
}

interface ShortcutHandlers {
  onOpenSettings?: () => void;
  onNavigateAssets?: () => void;
}

/**
 * 桌面原生级全局快捷键监听钩子
 * - Cmd/Ctrl + 1/2/3/4: 快速切换四大核心工作区 (首页/生成/电商图文/资产)
 * - Cmd/Ctrl + ,: 快速打开系统设置
 * - Cmd/Ctrl + Enter: 全局广播即刻生图/生成指令
 */
export function useDesktopShortcuts({ onOpenSettings, onNavigateAssets }: ShortcutHandlers = {}) {
  const setCurrentView = useAppStore((s) => s.setCurrentView);

  useEffect(() => {
    const handleKeyDown = (e: KeyboardEvent) => {
      const isMetaOrCtrl = e.metaKey || e.ctrlKey;
      if (!isMetaOrCtrl) return;

      // 1. 视图秒切：Cmd/Ctrl + 1 ~ 4
      if (e.key === '1') {
        e.preventDefault();
        navigateWithSettingsGuard(() => setCurrentView('home'));
        return;
      }
      if (e.key === '2') {
        e.preventDefault();
        navigateWithSettingsGuard(() => setCurrentView('generate'));
        return;
      }
      if (e.key === '3') {
        e.preventDefault();
        navigateWithSettingsGuard(requestEcommerceCanvas);
        return;
      }
      if (e.key === '4') {
        e.preventDefault();
        navigateWithSettingsGuard(() => (onNavigateAssets ? onNavigateAssets() : setCurrentView('assets')));
        return;
      }

      // 2. 系统设置：Cmd/Ctrl + ,
      if (e.key === ',' || e.key === '，') {
        e.preventDefault();
        onOpenSettings?.();
        return;
      }

      if (useAppStore.getState().currentView === 'settings') return;

      // 3. 即刻生成：Cmd/Ctrl + Enter
      if (e.key === 'Enter') {
        const modalOpen = Array.from(document.querySelectorAll('dialog:modal, [role="dialog"][aria-modal="true"]'))
          .some(dialog => dialog.getClientRects().length > 0 && !dialog.closest('[inert], [aria-hidden="true"]'));
        if (e.defaultPrevented || e.isComposing || modalOpen) return;
        window.dispatchEvent(new CustomEvent('app:trigger-generate'));
        return;
      }
    };

    window.addEventListener('keydown', handleKeyDown);
    return () => window.removeEventListener('keydown', handleKeyDown);
  }, [setCurrentView, onOpenSettings, onNavigateAssets]);
}
