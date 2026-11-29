import { useEffect, type Dispatch, type RefObject, type SetStateAction } from 'react';
import {
  cleanOriginalMediaUrl,
  parseContextMediaDataset,
  shouldBlockContextMenuForInteractiveControl,
  shouldIgnoreDetectedMediaElement,
  type ContextMediaMetadata,
  type ContextMenuState,
} from './contextMenuActions';

export type { ContextMenuState };

interface UseGlobalContextMenuEventsOptions {
  visible: boolean;
  setMenu: Dispatch<SetStateAction<ContextMenuState>>;
  closeMenu: () => void;
  menuRef: RefObject<HTMLDivElement | null>;
}

/**
 * 从坐标点下的渲染层级中查找与目标区域关联的 `<img>` 或 `<video>` 元素，
 * 以便透传半透明蒙层、预览按键等覆盖层命中真实媒体节点。
 */
function findMediaElementAtPoint(
  target: Element,
  clientX: number,
  clientY: number,
  mediaTrigger: HTMLElement | null,
): { img: HTMLImageElement | null; video: HTMLVideoElement | null } {
  const directImg = target instanceof HTMLImageElement ? target : target.closest('img');
  const directVideo = target instanceof HTMLVideoElement ? target : target.closest('video');
  if (directImg || directVideo) {
    return { img: directImg, video: directVideo };
  }

  let img: HTMLImageElement | null = null;
  let video: HTMLVideoElement | null = null;
  const triggerCard = mediaTrigger?.parentElement ?? null;
  const elements = document.elementsFromPoint(clientX, clientY);

  for (const el of elements) {
    if (!(el instanceof HTMLImageElement || el instanceof HTMLVideoElement)) continue;
    // 若点击发生在显式卡片触发器内，确保只匹配同一卡片关联的媒体元素
    if (
      mediaTrigger &&
      !mediaTrigger.contains(el) &&
      !el.contains(mediaTrigger) &&
      !(triggerCard && triggerCard.contains(el))
    ) {
      continue;
    }
    if (el instanceof HTMLVideoElement && !video) video = el;
    if (el instanceof HTMLImageElement && !img) img = el;
    if (video && img) break;
  }

  // 兜底检查父容器内唯一多媒体标签（例如部分渐变层盖住父容器内的首张封面）
  if (!img && !video && !mediaTrigger) {
    const fallbackContainer = target.parentElement;
    if (fallbackContainer && fallbackContainer.clientWidth > 40 && fallbackContainer.clientHeight > 40) {
      video = fallbackContainer.querySelector('video');
      if (!video) img = fallbackContainer.querySelector('img');
    }
  }

  return { img, video };
}

/**
 * 全局右键菜单事件钩子：
 * 拦截页面图片、视频及媒体卡片上的右键，提取元数据并弹出统一设计的操作菜单；
 * 保留文本输入框、普通操作按钮及非媒体选区的原生/文本复制行为。
 */
export function useGlobalContextMenuEvents({
  visible,
  setMenu,
  closeMenu,
  menuRef,
}: UseGlobalContextMenuEventsOptions) {
  useEffect(() => {
    const handleContextMenu = (e: MouseEvent) => {
      if (e.defaultPrevented) return;
      const target = e.target;
      if (!(target instanceof Element)) return;

      const mediaTrigger = target.closest<HTMLElement>('[data-context-media-trigger]');
      const interactiveEl = target.closest<HTMLElement>(
        'button, a, select, input, textarea, [contenteditable="true"], [role="textbox"]',
      );

      // 输入域及非媒体交互控件一律保留原生右键，卡片内子操作按钮也不得误触媒体菜单
      if (
        shouldBlockContextMenuForInteractiveControl({
          hasMediaTrigger: Boolean(mediaTrigger),
          isInteractiveControl: Boolean(interactiveEl),
          interactiveIsTriggerItself: Boolean(mediaTrigger && interactiveEl === mediaTrigger),
        })
      ) {
        return;
      }

      if (target.closest('[data-no-context-menu]')) {
        return;
      }

      const triggerMeta = mediaTrigger ? parseContextMediaDataset(mediaTrigger.dataset) : undefined;
      const { img, video } = findMediaElementAtPoint(target, e.clientX, e.clientY, mediaTrigger);

      const mediaElMeta =
        video instanceof HTMLElement
          ? parseContextMediaDataset(video.dataset)
          : img instanceof HTMLElement
          ? parseContextMediaDataset(img.dataset)
          : undefined;

      // 合并卡片触发器与媒体元素本身上的上下文属性
      const merged: Partial<ContextMediaMetadata> = {
        ...mediaElMeta,
        ...triggerMeta,
        url: triggerMeta?.url || mediaElMeta?.url,
        mediaType: triggerMeta?.mediaType || mediaElMeta?.mediaType,
        alt: triggerMeta?.alt || mediaElMeta?.alt,
        builtIn: triggerMeta?.builtIn ?? mediaElMeta?.builtIn ?? false,
        homePublished: triggerMeta?.homePublished ?? mediaElMeta?.homePublished ?? false,
      };

      const hasExplicitTrigger = Boolean(mediaTrigger);
      const preferredType: 'image' | 'video' | null =
        merged.mediaType ?? (video ? 'video' : img ? 'image' : null);

      let resolvedRawUrl = merged.url;
      if (!resolvedRawUrl) {
        if (preferredType === 'video' && video) {
          resolvedRawUrl =
            video.currentSrc || video.src || video.querySelector('source')?.src || undefined;
        } else if (preferredType === 'image' && img) {
          resolvedRawUrl = img.currentSrc || img.src || undefined;
        }
      }

      if (preferredType && resolvedRawUrl) {
        const cleanUrl = cleanOriginalMediaUrl(resolvedRawUrl);
        const primaryEl = preferredType === 'video' ? video || img : img || video;
        const rect = primaryEl?.getBoundingClientRect();
        const ariaHidden = primaryEl?.getAttribute('aria-hidden') === 'true';
        const hasNoContextMenuAncestor = Boolean(
          primaryEl?.closest('[data-no-context-menu]') || target.closest('[data-no-context-menu]'),
        );

        const ignore = shouldIgnoreDetectedMediaElement({
          url: cleanUrl,
          hasNoContextMenuAncestor,
          hasExplicitTrigger,
          ariaHidden,
          width: rect?.width,
          height: rect?.height,
        });

        if (!ignore && cleanUrl) {
          const alt =
            merged.alt ||
            merged.title ||
            (img ? img.alt : undefined) ||
            (video ? video.getAttribute('aria-label') || undefined : undefined);

          const meta: ContextMediaMetadata = {
            ...merged,
            url: cleanUrl,
            mediaType: preferredType,
            alt,
            source: merged.source ?? 'dom',
          };

          e.preventDefault();
          setMenu({
            visible: true,
            x: e.clientX,
            y: e.clientY,
            type: preferredType,
            mediaUrl: cleanUrl,
            mediaAlt: alt,
            meta,
          });
          return;
        }
      }

      // 未命中可操作媒体时：若有文本选区，提供精简拷贝选项
      const selectionText = window.getSelection()?.toString().trim() || '';
      if (selectionText && !interactiveEl) {
        e.preventDefault();
        setMenu({
          visible: true,
          x: e.clientX,
          y: e.clientY,
          type: 'selection',
          selectedText: selectionText,
        });
      }
    };

    window.addEventListener('contextmenu', handleContextMenu);
    return () => {
      window.removeEventListener('contextmenu', handleContextMenu);
    };
  }, [setMenu]);

  // 仅在菜单真正打开时才挂载关闭所需的全局监听器，避免平时页面滚动或点击平白拦截捕获事件
  useEffect(() => {
    if (!visible) return;
    const handlePointerDown = (e: MouseEvent | PointerEvent) => {
      if (menuRef.current && e.target instanceof Node && !menuRef.current.contains(e.target)) {
        closeMenu();
      }
    };

    const handleKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        closeMenu();
      }
    };

    const handleScroll = (e: Event) => {
      if (menuRef.current && e.target instanceof Node && menuRef.current.contains(e.target)) {
        return;
      }
      closeMenu();
    };

    const handleWindowDismiss = () => {
      closeMenu();
    };

    window.addEventListener('pointerdown', handlePointerDown);
    window.addEventListener('keydown', handleKeyDown);
    window.addEventListener('scroll', handleScroll, true);
    window.addEventListener('resize', handleWindowDismiss);
    window.addEventListener('blur', handleWindowDismiss);

    return () => {
      window.removeEventListener('pointerdown', handlePointerDown);
      window.removeEventListener('keydown', handleKeyDown);
      window.removeEventListener('scroll', handleScroll, true);
      window.removeEventListener('resize', handleWindowDismiss);
      window.removeEventListener('blur', handleWindowDismiss);
    };
  }, [visible, closeMenu, menuRef]);
}
