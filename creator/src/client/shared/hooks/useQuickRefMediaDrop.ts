import { useCallback, useState } from 'react';
import { useFileDropZone } from '@client/shared/hooks/useFileDropZone';
import { isImageOrVideoFile, processDroppedMediaFiles } from '@client/shared/api/mediaUpload';
import { registerRefMedia } from '@client/shared/media/refMediaRegistry';
import type { PromptDraftState } from '@client/shared/prompt-bar/promptDraftState';
import { useSafeTimeout } from '@client/shared/hooks/useSafeTimeout';

const REJECT_MSG = '无法识别拖入的文件，请使用 JPG/PNG/WebP 等图片或 MP4/MOV 视频';

/** 页面级拖拽上传参考素材（首页 / 生成工作区共用） */
export function useQuickRefMediaDrop(
  addQuickRefImage: PromptDraftState['addQuickRefImage'],
  readDraft: () => Pick<PromptDraftState, 'readPromptAttachments' | 'reportPromptAttachmentErrors'>,
) {
  const { setSafeTimeout } = useSafeTimeout();
  const [toastMsg, setToastMsg] = useState<string | null>(null);

  const showToast = useCallback((msg: string) => {
    setToastMsg(msg);
    setSafeTimeout(() => setToastMsg(null), 2500);
  }, [setSafeTimeout]);

  const rejectDrop = useCallback(() => {
    showToast(REJECT_MSG);
  }, [showToast]);

  const ingestPageMediaFiles = useCallback(
    (files: File[]) => {
      const draft = readDraft();
      void draft.readPromptAttachments((isCurrent) => processDroppedMediaFiles(
        files,
        (url, origName, file) => {
          if (!isCurrent()) {
            if (url.startsWith('blob:')) URL.revokeObjectURL(url);
            return;
          }
          registerRefMedia(url, file, origName);
          addQuickRefImage(url);
        },
        {
          onAllSkipped: () => { if (isCurrent()) rejectDrop(); },
          onError: (msg) => { if (isCurrent()) draft.reportPromptAttachmentErrors([msg]); },
        },
      )).catch(() => draft.reportPromptAttachmentErrors(['无法读取拖入的文件']));
    },
    [addQuickRefImage, readDraft, rejectDrop],
  );

  const { dropZoneProps } = useFileDropZone({
    onFiles: ingestPageMediaFiles,
    accept: isImageOrVideoFile,
    onReject: rejectDrop,
  });

  return { dropZoneProps, toastMsg };
}
