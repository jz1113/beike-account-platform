import { getSignedInWorkspace } from '@client/shared/api/workspaceClient';
import React, { useState, useEffect, useLayoutEffect, useRef, useCallback } from 'react';
import { useI18n } from '@client/shared/i18n';
import { useAuthSession } from '@client/shared/hooks/useAuthSession';
import { openProjectDelivery } from '@client/shared/workspace/projectDeliveryBus';
import { CONTEXT_MENU_DISMISS_MODAL_EVENT, isMediaPublishedOnHome, unpublishMediaFromHome } from '@client/shared/home-publish/homePublish';
import { downloadMediaOrOpen } from '@client/shared/media/downloadMedia';
import { registerRefMediaKind } from '@client/shared/media/refMediaRegistry';
import { loadCustomAssets } from '@client/shared/media/customAssetStorage';
import {
  permanentDeleteGeneration,
  type PermanentDeleteInput,
} from '@client/shared/api/permanentDeleteGeneration';
import { confirmAction } from '@client/shared/utils/confirmAction';
import { useAppStore } from '@client/store';
import { useCanvasStore } from '@client/features/canvas/store/useCanvasStore';
import { collectProtectedAssetMedia } from '@client/features/assets/model/agentAssetFilter';
import {
  buildUseAsReferencePatch,
  clampContextMenuPosition,
  cleanOriginalMediaUrl,
  resolveDeleteStrategy,
  resolveHomeShowcaseState,
  resolveViewAfterUseAsReference,
} from './contextMenuActions';
import { useGlobalContextMenuEvents, type ContextMenuState } from './useGlobalContextMenuEvents';
import { copyImageToClipboard, toggleHomeShowcase } from "./contextMenuMediaActions";

export interface GlobalContextMenuProps {
  /** 当用户在首页创作模式右键点击「用作参考」时，允许停留在首页创作框而不跳转生成页 */
  canKeepHomeComposer?: boolean;
}

export function useGlobalContextMenuActions({
  canKeepHomeComposer = false,
}: GlobalContextMenuProps) {
  const { t, locale } = useI18n();
  const { authenticated, user } = useAuthSession();
  const canDeliverToProject = Boolean(authenticated && user?.canAccessManage);
  const [menu, setMenu] = useState<ContextMenuState>({
    visible: false,
    x: 0,
    y: 0,
    type: null,
  });
  const [toastMsg, setToastMsg] = useState<string | null>(null);
  const toastTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);
  const menuRef = useRef<HTMLDivElement>(null);
  const showcaseUploads = useRef(new Map<string, string>());
  const showcaseBusy = useRef(false);
  const deleteBusy = useRef(false);

  const showToast = useCallback((msg: string) => {
    setToastMsg(msg);
    if (toastTimerRef.current) clearTimeout(toastTimerRef.current);
    toastTimerRef.current = setTimeout(() => {
      setToastMsg(null);
    }, 2400);
  }, []);

  useEffect(() => {
    return () => {
      if (toastTimerRef.current) clearTimeout(toastTimerRef.current);
    };
  }, []);

  const closeMenu = useCallback(() => {
    setMenu((prev) => (prev.visible ? { ...prev, visible: false } : prev));
  }, []);

  useGlobalContextMenuEvents({ visible: menu.visible, setMenu, closeMenu, menuRef });

  const initialPosition = menu.visible && typeof window !== 'undefined'
    ? clampContextMenuPosition({
        x: menu.x,
        y: menu.y,
        menuType: menu.type,
        viewportWidth: window.innerWidth,
        viewportHeight: window.innerHeight,
      })
    : { x: 0, y: 0 };

  // 基于菜单真实渲染宽高直接修改样式坐标，消除二次 React render 与额外重排
  useLayoutEffect(() => {
    const el = menuRef.current;
    if (!menu.visible || !el || typeof window === 'undefined') return;
    const rect = el.getBoundingClientRect();
    const padding = 12;
    let nextX = menu.x;
    let nextY = menu.y;
    if (rect.width > 0 && nextX + rect.width > window.innerWidth - padding) {
      nextX = Math.max(padding, window.innerWidth - rect.width - padding);
    } else {
      nextX = Math.max(padding, nextX);
    }
    if (rect.height > 0 && nextY + rect.height > window.innerHeight - padding) {
      nextY = Math.max(padding, window.innerHeight - rect.height - padding);
    } else {
      nextY = Math.max(padding, nextY);
    }
    el.style.left = `${nextX}px`;
    el.style.top = `${nextY}px`;
  }, [menu.visible, menu.x, menu.y, menu.type]);

  const handleMenuKeyDown = useCallback((e: React.KeyboardEvent<HTMLDivElement>) => {
    if (!menuRef.current) return;
    if (e.key !== 'ArrowDown' && e.key !== 'ArrowUp' && e.key !== 'Home' && e.key !== 'End') {
      return;
    }
    const items = Array.from(
      menuRef.current.querySelectorAll<HTMLButtonElement>('[role="menuitem"]:not(:disabled)'),
    );
    if (items.length === 0) return;
    e.preventDefault();
    const activeIndex = items.findIndex((el) => el === document.activeElement);
    if (e.key === 'Home') {
      items[0]?.focus();
      return;
    }
    if (e.key === 'End') {
      items[items.length - 1]?.focus();
      return;
    }
    const delta = e.key === 'ArrowDown' ? 1 : -1;
    const nextIndex = activeIndex < 0 ? 0 : (activeIndex + delta + items.length) % items.length;
    items[nextIndex]?.focus();
  }, []);

  const isMediaMenu = menu.visible && (menu.type === 'image' || menu.type === 'video');
  const showcaseUrl = isMediaMenu && menu.mediaUrl ? cleanOriginalMediaUrl(menu.mediaUrl) : '';
  const storedShowcaseUrl = showcaseUrl ? (showcaseUploads.current.get(showcaseUrl) ?? showcaseUrl) : '';
  const isPublishedInStore = Boolean(storedShowcaseUrl && isMediaPublishedOnHome(storedShowcaseUrl));
  const showcaseState = isMediaMenu
    ? resolveHomeShowcaseState(menu.meta, isPublishedInStore)
    : { mode: 'publish' as const, disabled: true };
  const deleteStrategy = isMediaMenu
    ? resolveDeleteStrategy(showcaseUrl, menu.meta, isPublishedInStore)
    : { kind: 'none' as const };

  // 1. 下载
  const handleDownloadMedia = async () => {
    if (!menu.mediaUrl) return;
    const fullUrl = cleanOriginalMediaUrl(menu.mediaUrl);
    const mediaType = menu.type === 'video' ? 'video' : 'image';
    closeMenu();
    showToast(t(mediaType === 'video' ? 'mediaPreview.downloadingVideo' : 'mediaPreview.downloadingImage'));
    try {
      const ext = mediaType === 'video' ? 'mp4' : 'png';
      const cleanName = (menu.mediaAlt || `beike-${mediaType}-${Date.now()}`).slice(0, 30);
      await downloadMediaOrOpen(fullUrl, `${cleanName}.${ext}`);
      showToast(t(mediaType === 'video' ? 'mediaPreview.videoDownloaded' : 'mediaPreview.imageDownloaded'));
    } catch (err) {
      console.error('[GlobalContextMenu] 下载异常:', err);
      showToast(t('mediaPreview.downloadFallback'));
    }
  };

  // 2. 复制（图片写原图，视频复制链接）
  const handleCopyMedia = async () => {
    if (!menu.mediaUrl) return;
    const fullUrl = cleanOriginalMediaUrl(menu.mediaUrl);
    const mediaType = menu.type === 'video' ? 'video' : 'image';
    closeMenu();

    if (mediaType === 'video') {
      try {
        await navigator.clipboard.writeText(fullUrl);
        showToast(t('mediaPreview.videoLinkCopied'));
      } catch {
        showToast(t('mediaPreview.linkCopyFailed'));
      }
      return;
    }

    showToast(t('mediaPreview.copyingImage'));
    const result = await copyImageToClipboard(fullUrl);
    if (result === 'image') {
      showToast(t('mediaPreview.imageCopied'));
    } else if (result === 'link') {
      showToast(t('mediaPreview.imageLinkCopied'));
    } else {
      showToast(t('mediaPreview.imageCopyFailed'));
    }
  };

  // 3. 设置为首页展示 / 取消首页展示
  const handleToggleShowcase = async () => {
    if (
      showcaseState.disabled ||
      showcaseBusy.current ||
      !menu.mediaUrl ||
      (menu.type !== 'image' && menu.type !== 'video')
    ) {
      return;
    }
    const kind = menu.type;
    showcaseBusy.current = true;
    closeMenu();
    try {
      const result = await toggleHomeShowcase(menu.mediaUrl, kind, showcaseUploads.current, {
        prompt: menu.meta?.prompt,
        title: menu.meta?.title || menu.mediaAlt,
      });
      showToast(
        t(
          result === 'removed'
            ? 'mediaPreview.removedFromHome'
            : kind === 'video'
            ? 'mediaPreview.featuredVideo'
            : 'mediaPreview.featuredImage',
        ),
      );
    } catch (error) {
      showToast(locale === 'zh-CN' && error instanceof Error ? error.message : t('mediaPreview.featureFailed'));
    } finally {
      showcaseBusy.current = false;
    }
  };

  // 4. 用作参考
  const handleUseAsReference = () => {
    if (!menu.mediaUrl || (menu.type !== 'image' && menu.type !== 'video')) return;
    const cleanUrl = cleanOriginalMediaUrl(menu.mediaUrl);
    const mediaType = menu.type;
    closeMenu();

    registerRefMediaKind(cleanUrl, mediaType);
    const store = useAppStore.getState();
    const patch = buildUseAsReferencePatch(store, cleanUrl, mediaType);
    store.invalidatePromptAttachments();
    store.setQuickGenMode(patch.quickGenMode);
    if (patch.quickVideoRefMode) {
      store.setQuickVideoRefMode(patch.quickVideoRefMode);
    }
    store.setQuickRefImages(patch.quickRefImages);

    if (store.previewTask) {
      store.setPreviewTask(null);
    }
    window.dispatchEvent(
      new CustomEvent(CONTEXT_MENU_DISMISS_MODAL_EVENT, {
        detail: { url: cleanUrl, action: 'reference' },
      }),
    );

    const nextView = resolveViewAfterUseAsReference(store.currentView, canKeepHomeComposer);
    if (nextView === 'generate') {
      store.setCurrentView('generate');
    } else if (store.currentView === 'home') {
      document.getElementById('home-mode-panel')?.scrollIntoView({ behavior: 'smooth', block: 'nearest' });
    }

    showToast(
      t(mediaType === 'video' ? 'mediaPreview.referenceVideoAdded' : 'mediaPreview.referenceImageAdded'),
    );
  };

  // 5. 删除
  const handleDeleteMedia = async () => {
    if (deleteBusy.current || deleteStrategy.kind === 'none') return;
    const workspace = getSignedInWorkspace();
    closeMenu();
    deleteBusy.current = true;
    try {
      if (deleteStrategy.kind === 'home-showcase') {
        const confirmed = await confirmAction({
          title: t('mediaPreview.confirmRemoveFromHomeTitle'),
          description: t('mediaPreview.confirmRemoveFromHomeDesc'),
          confirmText: t('mediaPreview.deleteMenu'),
          cancelText: t('common.cancel'),
          danger: true,
          deletion: true,
        });
        if (!confirmed) return;
        unpublishMediaFromHome(deleteStrategy.url);
        window.dispatchEvent(
          new CustomEvent(CONTEXT_MENU_DISMISS_MODAL_EVENT, {
            detail: { url: deleteStrategy.url, action: 'delete' },
          }),
        );
        showToast(t('mediaPreview.removedFromHomeSuccess'));
        return;
      }

      if (deleteStrategy.kind === 'canvas-node') {
        const confirmed = await confirmAction({
          title: t('mediaPreview.confirmDeleteMediaTitle'),
          description: t('mediaPreview.confirmDeleteCanvasDesc'),
          confirmText: t('mediaPreview.deleteMenu'),
          cancelText: t('common.cancel'),
          danger: true,
          deletion: true,
        });
        if (!confirmed) return;
        useCanvasStore.getState().deleteNode(deleteStrategy.projectId, deleteStrategy.nodeId);
        const store = useAppStore.getState();
        if (store.previewTask?.resultUrl && cleanOriginalMediaUrl(store.previewTask.resultUrl) === showcaseUrl) {
          store.setPreviewTask(null);
        }
        window.dispatchEvent(
          new CustomEvent(CONTEXT_MENU_DISMISS_MODAL_EVENT, {
            detail: { url: showcaseUrl, action: 'delete' },
          }),
        );
        showToast(t('mediaPreview.deletedSuccess'));
        return;
      }

      const inHistory = useAppStore.getState().currentView === 'assets';
      const confirmed = await confirmAction(inHistory ? {
        appearance: 'neutral',
        description: t('common.deletionIrreversible'),
        deletion: true,
      } : {
        title: t('mediaPreview.confirmDeleteMediaTitle'),
        description: t('mediaPreview.confirmDeleteMediaDesc'),
        confirmText: t('mediaPreview.deleteMenu'),
        cancelText: t('common.cancel'),
        danger: true,
        deletion: true,
      });
      if (!confirmed || getSignedInWorkspace() !== workspace) return;

      const store = useAppStore.getState();
      const canvasProjects = useCanvasStore.getState().projects;
      const protectUrls = collectProtectedAssetMedia(canvasProjects, loadCustomAssets(), window.location.origin);
      const matchingTasks = [...store.generationTasks, ...store.sessions.flatMap((s) => s.tasks)].filter(
        (item) =>
          deleteStrategy.ids.length
            ? deleteStrategy.ids.includes(item.dbId || item.id)
            : item.resultUrl && cleanOriginalMediaUrl(item.resultUrl) === showcaseUrl,
      );
      const recordId = menu.meta?.dbId;
      const inputs: PermanentDeleteInput[] = recordId
        ? [{ dbId: recordId, localRecordId: menu.meta?.localRecordId }, ...matchingTasks.map(task => ({ ...task, dbId: recordId }))]
        : matchingTasks.length ? matchingTasks : [{ id: menu.meta?.localId, resultUrl: showcaseUrl }];
      const result = await permanentDeleteGeneration(inputs, { protectUrls });
      if (!result.ok) {
        showToast(t('mediaPreview.deleteFailed'));
        return;
      }

      if (deleteStrategy.clearHomeShowcase) {
        unpublishMediaFromHome(showcaseUrl);
      }
      if (store.previewTask?.resultUrl && cleanOriginalMediaUrl(store.previewTask.resultUrl) === showcaseUrl) {
        store.setPreviewTask(null);
      }
      window.dispatchEvent(
        new CustomEvent(CONTEXT_MENU_DISMISS_MODAL_EVENT, {
          detail: { url: showcaseUrl, action: 'delete' },
        }),
      );
      showToast(t('mediaPreview.deletedSuccess'));
    } catch (error) {
      console.error('[GlobalContextMenu] 删除操作异常:', error);
      showToast(t('mediaPreview.deleteFailed'));
    } finally {
      deleteBusy.current = false;
    }
  };

  const handleDeliverToProject = () => {
    if (!menu.mediaUrl) return;
    const fullUrl = cleanOriginalMediaUrl(menu.mediaUrl);
    const isVid = menu.type === 'video';
    closeMenu();
    openProjectDelivery({
      mediaUrls: [fullUrl],
      defaultTitle: menu.meta?.title || menu.mediaAlt,
      defaultBodyText: menu.meta?.prompt,
      suggestedProject: isVid ? 'jd_video' : 'jd_graphic',
    });
  };

  return {
    menu, closeMenu, showToast, t, enterpriseMode: canDeliverToProject, showcaseState, menuRef, handleMenuKeyDown,
    initialPosition, isMediaMenu, handleDownloadMedia, handleCopyMedia, handleToggleShowcase, handleUseAsReference,
    handleDeliverToProject, deleteStrategy, handleDeleteMedia, toastMsg,
  };
}
