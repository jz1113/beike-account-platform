import { useRef, useCallback, useEffect, useState } from 'react';
import { isImageFile, isVideoFile, readImageFileAsDataUrl } from '@client/shared/api/mediaUpload';
import { extractVideoThumbnailFromFile } from '@client/shared/media/mediaHelper';
import { registerRefMedia, unregisterRefMedia } from '@client/shared/media/refMediaRegistry';
import { useFileDropZone } from '@client/shared/hooks/useFileDropZone';
import { SHORTCUT_REPEAT_GUARD_MS } from '@client/shared/hooks/useToast';
import { getCurrentLocale, t } from '@client/shared/i18n';
import { describeServiceError, type ServiceMessage } from '@client/shared/i18n/serviceError';
import {
  LEGACY_OFFICE_EXT_RE,
  SUPPORTED_DOC_FORMATS,
  isDocumentFile,
  extractAssistantDocument,
} from '@client/shared/api/assistantDocuments';
import {
  extractDroppedFolderImages,
  stageCanvasFolderBatch,
  stageCanvasSpreadsheetBatch,
} from '@client/shared/workspace/canvasBatchStaging';
import type { CanvasWorkflowKind } from '@shared/contracts/assistant';
import { useAppStore, type MediaAttachment } from '@client/store';

interface UseAssistantMediaUploadOptions {
  isAssistantOpen: boolean;
  sessionId: string;
  canvasProjectId?: string;
  workflowKind?: CanvasWorkflowKind;
  addAssistantAttachment: (attachment: MediaAttachment) => void;
  showToast: (msg: string) => void;
}

const XLSX_EXT_RE = /\.xlsx$/i;
const DELIMITED_EXT_RE = /\.(?:csv|tsv)$/i;

export function useAssistantMediaUpload({
  isAssistantOpen,
  sessionId,
  canvasProjectId,
  workflowKind,
  addAssistantAttachment,
  showToast,
}: UseAssistantMediaUploadOptions) {
  const fileInputRef = useRef<HTMLInputElement>(null);
  const lastPasteTimestampRef = useRef(0);
  const mountedRef = useRef(true);
  const pendingCountsRef = useRef(new Map<string, number>());
  const controllersRef = useRef(new Set<AbortController>());
  const [isUploading, setIsUploading] = useState(false);

  useEffect(() => {
    mountedRef.current = true;
    const controllers = controllersRef.current;
    return () => {
      mountedRef.current = false;
      controllers.forEach(controller => controller.abort());
    };
  }, []);

  useEffect(() => {
    const controllers = controllersRef.current;
    setIsUploading((pendingCountsRef.current.get(sessionId) || 0) > 0);
    return () => controllers.forEach(controller => controller.abort());
  }, [sessionId]);

  const handleFolderFiles = useCallback(
    (files: FileList | File[], preferredName?: string) => {
      if (!canvasProjectId || workflowKind !== 'poster') return;
      try {
        const staged = stageCanvasFolderBatch(canvasProjectId, sessionId, preferredName || '', files);
        const count = staged.sourceKind === 'folder' ? staged.files.length : 0;
        showToast(t('assistant.workflowBar.stagedFolderToast', { name: staged.name, count }));
      } catch (error) {
        showToast(error instanceof Error ? error.message : t('assistant.messageUi.readAttachmentFailed'));
      }
    },
    [canvasProjectId, sessionId, showToast, workflowKind],
  );

  const handleSheetFiles = useCallback(
    async (files: FileList | File[]) => {
      const file = files[0];
      if (!file || !canvasProjectId || workflowKind !== 'poster') return;
      try {
        const staged = await stageCanvasSpreadsheetBatch(canvasProjectId, sessionId, file);
        const count = staged.sourceKind === 'spreadsheet' ? staged.rows.length : 0;
        showToast(t('assistant.workflowBar.stagedSheetToast', { name: staged.name, count }));
      } catch (error) {
        showToast(error instanceof Error ? error.message : t('assistant.messageUi.documentParseFailed'));
      }
    },
    [canvasProjectId, sessionId, showToast, workflowKind],
  );

  const handleFiles = useCallback(async (files: FileList | File[]) => {
    const controller = new AbortController();
    controllersRef.current.add(controller);
    const isCurrent = () => mountedRef.current && !controller.signal.aborted
      && useAppStore.getState().currentAssistantSessionId === sessionId;
    pendingCountsRef.current.set(sessionId, (pendingCountsRef.current.get(sessionId) || 0) + 1);
    setIsUploading(true);
    let processed = 0;
    let stagedCount = 0;
    const failures: Array<{ name?: string; message: ServiceMessage }> = [];
    let truncatedDocuments = 0;
    const isPosterWorkflow = Boolean(canvasProjectId && workflowKind === 'poster');
    try {
      for (const file of Array.from(files)) {
        if (!isCurrent()) break;
        try {
          if (isPosterWorkflow && canvasProjectId && XLSX_EXT_RE.test(file.name)) {
            const staged = await stageCanvasSpreadsheetBatch(canvasProjectId, sessionId, file);
            if (!isCurrent()) break;
            const count = staged.sourceKind === 'spreadsheet' ? staged.rows.length : 0;
            stagedCount += 1;
            showToast(t('assistant.workflowBar.stagedSheetToast', { name: staged.name, count }));
            continue;
          }
          if (isPosterWorkflow && canvasProjectId && DELIMITED_EXT_RE.test(file.name)) {
            try {
              const staged = await stageCanvasSpreadsheetBatch(canvasProjectId, sessionId, file);
              if (!isCurrent()) break;
              const count = staged.sourceKind === 'spreadsheet' ? staged.rows.length : 0;
              stagedCount += 1;
              showToast(t('assistant.workflowBar.stagedSheetToast', { name: staged.name, count }));
              continue;
            } catch {
              // 非封面批量清单格式的普通 CSV 回退至常规文档解析
            }
          }
          if (LEGACY_OFFICE_EXT_RE.test(file.name)) {
            failures.push({ name: file.name, message: { key: 'assistant.messageUi.oldDocument' } });
            continue;
          }
          let attachment: MediaAttachment;
          if (isImageFile(file)) {
            const url = await readImageFileAsDataUrl(file);
            attachment = { type: 'image', url, name: file.name, size: file.size, mime: file.type || undefined };
          } else if (isVideoFile(file)) {
            const thumbnailUrl = await extractVideoThumbnailFromFile(file);
            if (!isCurrent()) break;
            const url = URL.createObjectURL(file);
            registerRefMedia(url, file, file.name);
            attachment = { type: 'video', url, thumbnailUrl: thumbnailUrl || undefined,
              name: file.name, size: file.size, mime: file.type || undefined };
          } else if (isDocumentFile(file)) {
            const { text: extractedText, truncated } = await extractAssistantDocument(file, controller.signal);
            attachment = { type: 'document', url: '', name: file.name, size: file.size,
              mime: file.type || undefined, extractedText };
            if (truncated) truncatedDocuments++;
          } else {
            failures.push({ message: {
              key: 'assistant.messageUi.unsupportedFile',
              params: { name: file.name, formats: new Intl.ListFormat(getCurrentLocale()).format(SUPPORTED_DOC_FORMATS) },
            } });
            continue;
          }
          if (!isCurrent()) {
            if (attachment.url.startsWith('blob:')) unregisterRefMedia(attachment.url);
            break;
          }
          addAssistantAttachment(attachment);
          processed += 1;
        } catch (error) {
          if (isCurrent()) failures.push({ name: file.name, message: describeServiceError(error, 'assistant.messageUi.readAttachmentFailed') });
        }
      }
      if (isCurrent()) {
        const truncation = truncatedDocuments > 0 ? t('assistant.messageUi.truncated', { count: truncatedDocuments }) : '';
        if (failures.length) {
          const details = failures.slice(0, 3).map(({ name, message }) => [name, t(message.key, message.params)].filter(Boolean).join(' — '));
          if (failures.length > 3) details.push(t('assistant.messageUi.moreFailed', { count: failures.length - 3 }));
          if (truncation) details.push(truncation);
          showToast(t('assistant.messageUi.partialFiles', { added: processed + stagedCount, failed: failures.length, details: details.join(' · ') }));
        } else if (processed) {
          showToast([t('assistant.messageUi.filesAdded', { count: processed }), truncation].filter(Boolean).join(' · '));
        }
      }
      return processed + stagedCount;
    } finally {
      controllersRef.current.delete(controller);
      const pending = (pendingCountsRef.current.get(sessionId) || 1) - 1;
      if (pending > 0) pendingCountsRef.current.set(sessionId, pending);
      else pendingCountsRef.current.delete(sessionId);
      if (mountedRef.current) setIsUploading((pendingCountsRef.current.get(useAppStore.getState().currentAssistantSessionId) || 0) > 0);
    }
  }, [sessionId, canvasProjectId, workflowKind, addAssistantAttachment, showToast]);

  const handleDropTransfer = useCallback(
    async (dataTransfer: DataTransfer): Promise<boolean> => {
      if (!canvasProjectId || workflowKind !== 'poster') return false;
      try {
        const folder = await extractDroppedFolderImages(dataTransfer);
        if (!folder) return false;
        const staged = stageCanvasFolderBatch(canvasProjectId, sessionId, folder.name, folder.files);
        const count = staged.sourceKind === 'folder' ? staged.files.length : 0;
        showToast(t('assistant.workflowBar.stagedFolderToast', { name: staged.name, count }));
        return true;
      } catch (error) {
        showToast(error instanceof Error ? error.message : t('assistant.messageUi.readAttachmentFailed'));
        return true;
      }
    },
    [canvasProjectId, sessionId, showToast, workflowKind],
  );

  const { dropZoneProps, isDragging } = useFileDropZone({
    onFiles: files => { void handleFiles(files); },
    onDropTransfer: handleDropTransfer,
    disabled: !isAssistantOpen,
  });

  const handlePaste = async (e: React.ClipboardEvent) => {
    const files: File[] = [];
    for (const item of Array.from(e.clipboardData.items || [])) {
      if (item.kind !== 'file') continue;
      const file = item.getAsFile();
      if (file) files.push(file);
    }
    if (!files.length) files.push(...Array.from(e.clipboardData.files || []));
    if (!files.length) return;

    // Only debounce file pastes. A text paste immediately after a screenshot must remain usable.
    e.preventDefault();
    e.stopPropagation();
    const now = Date.now();
    if (now - lastPasteTimestampRef.current < SHORTCUT_REPEAT_GUARD_MS) return;
    lastPasteTimestampRef.current = now;
    await handleFiles(files);
  };

  return {
    fileInputRef,
    handleFiles,
    handleFolderFiles,
    handleSheetFiles,
    handlePaste,
    dropZoneProps,
    isUploading,
    isDragging,
  };
}
