import { useCallback, useEffect, useRef, useState, type DragEvent } from 'react';

/** HTML5 文件拖放 zone。 */
export interface UseFileDropZoneOptions {
  onFiles: (files: File[]) => void;
  accept?: (file: File) => boolean;
  disabled?: boolean;
  /** 优先拦截 DataTransfer（如通过 webkitGetAsEntry 识别拖入的图片文件夹）；返回 true 表示已消费 */
  onDropTransfer?: (dataTransfer: DataTransfer) => boolean | Promise<boolean>;
  /** 拖放未包含匹配文件时回调（如 URL 文本拖入） */
  onDropWithoutFiles?: (e: DragEvent) => void;
  /** 有文件但全部被 accept 过滤时回调 */
  onReject?: (files: File[]) => void;
}

/** 判断原生拖拽 DataTransfer 是否包含文件或文件夹 */
export function hasFilesTransfer(dataTransfer: DataTransfer | null | undefined): boolean {
  if (!dataTransfer) return false;
  if (Array.from(dataTransfer.types ?? []).includes('Files')) return true;
  return Array.from(dataTransfer.items ?? []).some((item) => item.kind === 'file')
    || (dataTransfer.files?.length ?? 0) > 0;
}

export function useFileDropZone({
  onFiles,
  accept,
  disabled = false,
  onDropTransfer,
  onDropWithoutFiles,
  onReject,
}: UseFileDropZoneOptions) {
  const [isDragging, setIsDragging] = useState(false);
  const dragDepthRef = useRef(0);

  const filterFiles = useCallback(
    (files: FileList | File[]) => {
      const arr = Array.from(files);
      if (!accept) return arr;
      return arr.filter(accept);
    },
    [accept],
  );

  const acceptsTransfer = useCallback(
    (dataTransfer: DataTransfer | null | undefined) =>
      Boolean(onDropWithoutFiles) || hasFilesTransfer(dataTransfer),
    [onDropWithoutFiles],
  );

  const resetDrag = useCallback(() => {
    dragDepthRef.current = 0;
    setIsDragging(false);
  }, []);

  useEffect(() => {
    if (disabled) resetDrag();
  }, [disabled, resetDrag]);

  // 防止拖拽在抽屉外结束、被浏览器取消或切出窗口时遮罩卡死
  useEffect(() => {
    if (!isDragging) return;
    window.addEventListener('dragend', resetDrag);
    window.addEventListener('drop', resetDrag);
    window.addEventListener('blur', resetDrag);
    return () => {
      window.removeEventListener('dragend', resetDrag);
      window.removeEventListener('drop', resetDrag);
      window.removeEventListener('blur', resetDrag);
    };
  }, [isDragging, resetDrag]);

  const handleDragEnter = useCallback(
    (e: DragEvent) => {
      if (!acceptsTransfer(e.dataTransfer)) return;
      e.preventDefault();
      e.stopPropagation();
      if (disabled) return;
      dragDepthRef.current += 1;
      setIsDragging(true);
    },
    [acceptsTransfer, disabled],
  );

  const handleDragOver = useCallback(
    (e: DragEvent) => {
      if (!acceptsTransfer(e.dataTransfer)) return;
      e.preventDefault();
      e.stopPropagation();
      if (disabled) return;
      if (e.dataTransfer) {
        e.dataTransfer.dropEffect = 'copy';
      }
      setIsDragging(true);
    },
    [acceptsTransfer, disabled],
  );

  const handleDragLeave = useCallback(
    (e: DragEvent) => {
      if (dragDepthRef.current <= 0) return;
      e.preventDefault();
      e.stopPropagation();
      if (disabled) return;
      const related = e.relatedTarget as Node | null;
      if (related && e.currentTarget.contains(related)) return;
      dragDepthRef.current -= 1;
      if (dragDepthRef.current <= 0) resetDrag();
    },
    [disabled, resetDrag],
  );

  const handleDrop = useCallback(
    (e: DragEvent) => {
      if (!acceptsTransfer(e.dataTransfer)) {
        resetDrag();
        return;
      }
      e.preventDefault();
      // Ignore drops from React portals outside this zone's DOM subtree.
      if (!(e.target instanceof Node) || !e.currentTarget.contains(e.target)) {
        resetDrag();
        return;
      }
      e.stopPropagation();
      resetDrag();
      if (disabled) return;
      // 浏览器在异步让出执行权后会清空 DataTransfer.files，必须在同步栈内先快照文件列表
      const snapshotFiles = e.dataTransfer?.files ? Array.from(e.dataTransfer.files) : [];
      const fallback = () => {
        if (snapshotFiles.length) {
          const filtered = filterFiles(snapshotFiles);
          if (filtered.length) {
            onFiles(filtered);
            return;
          }
          onReject?.(snapshotFiles);
          return;
        }
        onDropWithoutFiles?.(e);
      };
      if (onDropTransfer && e.dataTransfer) {
        const result = onDropTransfer(e.dataTransfer);
        if (result instanceof Promise) {
          void result.then((handled) => {
            if (!handled) fallback();
          });
          return;
        }
        if (result) return;
      }
      fallback();
    },
    [acceptsTransfer, disabled, filterFiles, onDropTransfer, onFiles, onDropWithoutFiles, onReject, resetDrag],
  );

  return {
    isDragging,
    dropZoneProps: {
      onDragEnter: handleDragEnter,
      onDragOver: handleDragOver,
      onDragLeave: handleDragLeave,
      onDrop: handleDrop,
    },
  };
}

/**
 * 防止浏览器在 dragover 时打开文件；不在 window drop 拦截，避免吞掉子 zone。
 * 桌面端还需 `dragDropEnabled: false`（见文件顶部注释）。
 */
export function usePreventBrowserFileOpen() {
  useEffect(() => {
    const onDragOver = (e: Event) => {
      e.preventDefault();
    };
    window.addEventListener('dragover', onDragOver);
    return () => window.removeEventListener('dragover', onDragOver);
  }, []);
}
