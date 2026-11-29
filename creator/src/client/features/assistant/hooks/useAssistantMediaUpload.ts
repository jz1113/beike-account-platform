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
import { useAppStore, type MediaAttachment } from '@client/store';

interface UseAssistantMediaUploadOptions {
  isAssistantOpen: boolean;
  sessionId: string;
  addAssistantAttachment: (attachment: MediaAttachment) => void;
  showToast: (msg: string) => void;
}


export function useAssistantMediaUpload({
  isAssistantOpen,
  sessionId,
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

  const handleFiles = useCallback(async (files: FileList | File[]) => {
    const controller = new AbortController();
    controllersRef.current.add(controller);
    const isCurrent = () => mountedRef.current && !controller.signal.aborted
      && useAppStore.getState().currentAssistantSessionId === sessionId;
    pendingCountsRef.current.set(sessionId, (pendingCountsRef.current.get(sessionId) || 0) + 1);
    setIsUploading(true);
    let processed = 0;
    const failures: Array<{ name?: string; message: ServiceMessage }> = [];
    let truncatedDocuments = 0;
    try {
      for (const file of Array.from(files)) {
        if (!isCurrent()) break;
        try {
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
          showToast(t('assistant.messageUi.partialFiles', { added: processed, failed: failures.length, details: details.join(' · ') }));
        } else if (processed) {
          showToast([t('assistant.messageUi.filesAdded', { count: processed }), truncation].filter(Boolean).join(' · '));
        }
      }
      return processed;
    } finally {
      controllersRef.current.delete(controller);
      const pending = (pendingCountsRef.current.get(sessionId) || 1) - 1;
      if (pending > 0) pendingCountsRef.current.set(sessionId, pending);
      else pendingCountsRef.current.delete(sessionId);
      if (mountedRef.current) setIsUploading((pendingCountsRef.current.get(useAppStore.getState().currentAssistantSessionId) || 0) > 0);
    }
  }, [sessionId, addAssistantAttachment, showToast]);

  const { dropZoneProps, isDragging } = useFileDropZone({
    onFiles: files => { void handleFiles(files); },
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
    handlePaste,
    dropZoneProps,
    isUploading,
    isDragging,
  };
}
