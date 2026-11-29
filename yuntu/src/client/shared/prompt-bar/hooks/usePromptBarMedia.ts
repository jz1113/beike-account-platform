import { t } from '@client/shared/i18n';
import { useState, useRef, useEffect, useCallback, useMemo, type RefObject } from 'react';
import { usePromptBarBindings } from '@client/shared/prompt-bar/PromptBarProvider';
import { useFileDropZone } from '@client/shared/hooks/useFileDropZone';
import {
  isImageFile,
  isImageOrVideoFile,
  isVideoFile,
  readFileAsDataUrl,
  type RefMediaKind,
} from '@client/shared/api/mediaUpload';
import { isAgentAttachmentFile, loadPromptBarUploads } from '../agentAttachments';
import { creationSkillAcceptsAttachment, creationSkillFlow, type CreationSkillFlow } from '@client/shared/skills/model/creationSkillFlows';
import { resolveSkillKind } from '@shared/domain/assistant/skills/types';
import {
  getRefMediaIdentity,
  registerRefMedia,
  resolveRefMediaFile,
  resolveRefMediaKind,
} from '@client/shared/media/refMediaRegistry';
import type { SubjectItem } from '@client/shared/prompt-bar/promptBarConstants';
import { buildPromptBarSubjects, removePromptReferences, serializeSubjectMention } from '@client/shared/prompt-bar/promptBarSubmit';
import { AUDIO_UPLOAD_ERROR, IMAGE_VIDEO_REFERENCE_ERROR_KEY } from '@client/shared/prompt-bar/promptBarValidation';
import type { RichPromptInputRef } from '@client/shared/prompt-bar/RichPromptInput';
import type { QuickGenMode } from '@shared/domain/media/depthVideo';

interface UsePromptBarMediaOptions {
  quickGenMode: QuickGenMode;
  isDepthMode: boolean;
  quickPrompt: string;
  setQuickPrompt: (prompt: string) => void;
  quickRefImages: string[];
  setQuickRefImages: (images: string[]) => void;
  addQuickRefImage: (image: string) => void;
  removeQuickRefImage: (index: number) => void;
  setQuickVideoFirstFrame: (frame: string | null) => void;
  setQuickVideoLastFrame: (frame: string | null) => void;
  setQuickVideoMultiFrames: (frames: string[]) => void;
  images?: Array<{ url: string; type?: string; prompt?: string; id?: string }>;
  showToast: (msg: string) => void;
  richInputRef: RefObject<RichPromptInputRef | null>;
  extraSubjects?: SubjectItem[];
}

export function usePromptBarMedia({
  quickGenMode,
  isDepthMode,
  quickPrompt,
  setQuickPrompt,
  quickRefImages,
  setQuickRefImages,
  addQuickRefImage,
  removeQuickRefImage,
  setQuickVideoFirstFrame,
  setQuickVideoLastFrame,
  setQuickVideoMultiFrames,
  images,
  showToast,
  richInputRef,
  extraSubjects,
}: UsePromptBarMediaOptions) {
  const promptBar = usePromptBarBindings();
  const [cursorPosition, setCursorPosition] = useState<number | null>(null);
  const [isExpandedRefImages, setIsExpandedRefImages] = useState(false);
  const [showAtMenu, setShowAtMenu] = useState(false);
  const [atMenuTrigger, setAtMenuTrigger] = useState<'input' | 'button' | null>(null);
  const [atMenuQuery, setAtMenuQuery] = useState('');
  const [activeSubjects, setActiveSubjects] = useState<SubjectItem[]>([]);
  const [customSubjects, setCustomSubjects] = useState<SubjectItem[]>([]);
  const [refImageNames, setRefImageNames] = useState<Record<string, string>>({});
  const [refMediaVersion, setRefMediaVersion] = useState(0);
  const [skillUploadIssue, setSkillUploadIssue] = useState<{ skillId: string; message: string } | null>(null);

  const bumpRefMediaVersion = useCallback(() => setRefMediaVersion((v) => v + 1), []);

  const fileInputRef = useRef<HTMLInputElement>(null);
  const createSubjectInputRef = useRef<HTMLInputElement>(null);
  const refImagesContainerRef = useRef<HTMLDivElement>(null);
  const atMenuRef = useRef<HTMLDivElement>(null);
  const atMenuButtonRef = useRef<HTMLDivElement>(null);
  const hoverRefImagesTimeout = useRef<ReturnType<typeof setTimeout> | null>(null);

  // 清理悬停定时器
  useEffect(() => {
    return () => {
      if (hoverRefImagesTimeout.current) clearTimeout(hoverRefImagesTimeout.current);
    };
  }, []);

  // 点击外部或按 ESC 键时关闭 @ 菜单
  useEffect(() => {
    if (!showAtMenu) return;

    const handleClickOutside = (e: MouseEvent) => {
      if (!atMenuRef.current?.contains(e.target as Node) && !atMenuButtonRef.current?.contains(e.target as Node)) {
        setShowAtMenu(false);
        setAtMenuTrigger(null);
      }
    };

    const handleKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        setShowAtMenu(false);
        setAtMenuTrigger(null);
      }
    };

    document.addEventListener('mousedown', handleClickOutside);
    document.addEventListener('keydown', handleKeyDown);

    return () => {
      document.removeEventListener('mousedown', handleClickOutside);
      document.removeEventListener('keydown', handleKeyDown);
    };
  }, [showAtMenu]);

  const handleMouseEnterRefImages = useCallback(() => {
    if (hoverRefImagesTimeout.current) {
      clearTimeout(hoverRefImagesTimeout.current);
      hoverRefImagesTimeout.current = null;
    }
  }, []);

  const handleMouseLeaveRefImages = useCallback(() => {
    if (hoverRefImagesTimeout.current) {
      clearTimeout(hoverRefImagesTimeout.current);
      hoverRefImagesTimeout.current = null;
    }
  }, []);

  // 聚合所有可用主体（优先保留导入文件原名，原名不可用时按序号命名，融合画板等额外主体）
  const allSubjects = useMemo(() => {
    const base = buildPromptBarSubjects({
      customSubjects,
      quickRefImages,
      refImageNames,
      images,
    });
    if (!extraSubjects || extraSubjects.length === 0) return base;
    const map = new Map<string, SubjectItem>();
    // 画板主体优先保留
    extraSubjects.forEach((s) => map.set(s.url, s));
    base.forEach((s) => {
      if (!map.has(s.url)) {
        map.set(s.url, s);
      }
    });
    return Array.from(map.values());
  }, [customSubjects, quickRefImages, refImageNames, images, extraSubjects]);

  const clearComposerMedia = useCallback(() => {
    promptBar.readState().invalidatePromptAttachments();
    bumpRefMediaVersion();
    setQuickPrompt('');
    setQuickRefImages([]);
    promptBar.readState().setQuickVideoAudioRefs([]);
    setRefImageNames({});
    setActiveSubjects([]);
    setCustomSubjects([]);
    setQuickVideoFirstFrame(null);
    setQuickVideoLastFrame(null);
    setQuickVideoMultiFrames([]);
    setIsExpandedRefImages(false);
  }, [
    promptBar,
    bumpRefMediaVersion,
    setQuickPrompt,
    setQuickRefImages,
    setQuickVideoFirstFrame,
    setQuickVideoLastFrame,
    setQuickVideoMultiFrames,
  ]);

  const addMultipleRefMedia = useCallback(
    (items: Array<{ previewUrl: string; origName: string; file: File }>) => {
      if (items.length === 0) return;

      if (isDepthMode) {
        const first = items[0];
        registerRefMedia(first.previewUrl, first.file, first.origName);
        bumpRefMediaVersion();
        setRefImageNames({ [first.previewUrl]: first.origName });
        setQuickRefImages([first.previewUrl]);
        return;
      }

      const newNamesMap: Record<string, string> = {};
      const newMentionNames: string[] = [];

      let currentTotal = promptBar.readState().quickRefImages.filter((url) => !url.startsWith('agent-file:')).length;
      items.forEach((item) => {
        registerRefMedia(item.previewUrl, item.file, item.origName);
        newNamesMap[item.previewUrl] = item.origName;

        currentTotal += 1;
        const cleanName = item.origName.replace(/\.[^/.]+$/, '').trim();
        // 优先使用导入文件原名；若原名不可用则使用序号
        const subjectName = cleanName || `${currentTotal}`;
        newMentionNames.push(subjectName);
      });

      bumpRefMediaVersion();
      setRefImageNames((prev) => ({ ...prev, ...newNamesMap }));
      // 逐个追加至 quickRefImages
      items.forEach((item) => addQuickRefImage(item.previewUrl));

      const { quickVideoRefMode } = promptBar.readState();
      const usesFrameSlots = quickGenMode === 'video' && ['first_last_frame', 'multi_frame'].includes(quickVideoRefMode);
      if (quickGenMode !== 'agent' && !usesFrameSlots) {
        const mentionTokens = items.map((item, idx) => {
          const sub: SubjectItem = {
            id: getRefMediaIdentity(item.previewUrl),
            name: newMentionNames[idx] || `${currentTotal - items.length + idx + 1}`,
            url: item.previewUrl,
          };
          return serializeSubjectMention(sub);
        });
        if (mentionTokens.length > 0) {
          const mentionStr = mentionTokens.join(' ') + ' ';
          const trimmed = promptBar.readState().quickPrompt.trim();
          setQuickPrompt(trimmed ? `${trimmed} ${mentionStr}` : mentionStr);
        }
      }
    },
    [isDepthMode, quickGenMode, bumpRefMediaVersion, setQuickRefImages, addQuickRefImage, setQuickPrompt, promptBar],
  );

  const resolveMediaFile = useCallback(
    (url: string) => resolveRefMediaFile(url),
    [refMediaVersion], // eslint-disable-line react-hooks/exhaustive-deps
  );

  const resolveMediaKind = useCallback(
    (url: string): RefMediaKind | undefined => resolveRefMediaKind(url),
    [refMediaVersion], // eslint-disable-line react-hooks/exhaustive-deps
  );

  const refMediaFile = quickRefImages[0] ? resolveRefMediaFile(quickRefImages[0]) ?? null : null;

  // 创建新主体
  const handleCreateSubject = (e: React.ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0];
    if (!file) return;
    e.target.value = '';
    if (quickGenMode === 'audio') {
      showToast(AUDIO_UPLOAD_ERROR);
      return;
    }
    if (!isImageFile(file) || isVideoFile(file)) {
      showToast('创建主体时请选择图片文件');
      return;
    }
    const draft = promptBar.readState();
    const origName = file.name.replace(/\.[^/.]+$/, '').trim() || file.name;
    void draft.readPromptAttachments(async (isCurrent) => {
      const url = await readFileAsDataUrl(file);
      if (!isCurrent()) return;
      registerRefMedia(url, file, origName);
      bumpRefMediaVersion();
      const newSub: SubjectItem = { id: `custom-${Date.now()}`, name: origName, url };
      setRefImageNames(prev => ({ ...prev, [url]: origName }));
      setCustomSubjects(prev => [newSub, ...prev]);
      const canUseOriginalCursor = Boolean(richInputRef.current) && promptBar.readState().quickPrompt === draft.quickPrompt;
      selectSubject(newSub, canUseOriginalCursor);
    }).catch(() => draft.reportPromptAttachmentErrors([`${file.name}：无法读取主体图片，请重新选择文件`]));
  };

  // 选中某个主体并在光标所在精确位置插入 @主体名
  const selectSubject = (subject: SubjectItem, useCursor = true) => {
    const draft = promptBar.readState();
    setActiveSubjects((prev) => {
      if (prev.some((s) => s.id === subject.id || s.url === subject.url)) {
        return prev;
      }
      return [...prev, subject];
    });

    if (!draft.quickRefImages.includes(subject.url)) {
      addQuickRefImage(subject.url);
      const skill = quickGenMode === 'agent' ? promptBar.readState().getActiveAssistantSkill() : null;
      if (!skill || resolveSkillKind(skill) !== 'creation') setIsExpandedRefImages(true);
    }

    if (useCursor && richInputRef.current) {
      richInputRef.current.insertMention(subject);
    } else {
      const insertTag = `${serializeSubjectMention(subject)} `;
      const curr = draft.quickPrompt;
      if (!useCursor) {
        const separator = curr && !/\s$/.test(curr) ? ' ' : '';
        setQuickPrompt(curr + separator + insertTag);
      } else if (cursorPosition !== null && cursorPosition >= 0 && cursorPosition <= curr.length) {
        const prefix = curr.slice(0, cursorPosition);
        const suffix = curr.slice(cursorPosition);
        const updated = prefix.replace(/@[a-zA-Z0-9_\u4e00-\u9fa5.-]*$/, '') + insertTag + suffix;
        setQuickPrompt(updated);
      } else {
        const updated = /@[a-zA-Z0-9_\u4e00-\u9fa5.-]*$/.test(curr)
          ? curr.replace(/@[a-zA-Z0-9_\u4e00-\u9fa5.-]*$/, '') + insertTag
          : curr
            ? curr + ' ' + insertTag
            : insertTag;
        setQuickPrompt(updated);
      }
    }
    setCursorPosition(null);
    setShowAtMenu(false);
    setAtMenuTrigger(null);
  };

  const handleSelectSubject = (subject: SubjectItem) => {
    if (promptBar.readState().quickGenMode === 'audio') return;
    selectSubject(subject);
  };

  // 拖拽上传支持
  const rejectDrop = useCallback(() => {
    if (quickGenMode === 'image') {
      showToast(t(IMAGE_VIDEO_REFERENCE_ERROR_KEY));
      return;
    }
    if (quickGenMode === 'depth-image') {
      showToast('请上传 JPG/PNG/WebP 图片');
      return;
    }
    if (quickGenMode === 'depth-video') {
      showToast('请上传 MP4/MOV/WebM 视频');
      return;
    }
    showToast('无法识别拖入的文件，请使用 JPG/PNG/WebP 等图片或 MP4/MOV 视频');
  }, [quickGenMode, showToast]);

  const acceptFile = useCallback(
    (file: File) => {
      if (quickGenMode === 'image') return isImageFile(file) && !isVideoFile(file);
      if (quickGenMode === 'depth-image') return isImageFile(file);
      if (quickGenMode === 'depth-video') return isVideoFile(file);
      if (quickGenMode === 'agent' && isAgentAttachmentFile(file)) return true;
      return isImageOrVideoFile(file);
    },
    [quickGenMode],
  );

  const ingestMediaFiles = useCallback(
    (files: File[]) => {
      if (quickGenMode === 'audio') {
        showToast(AUDIO_UPLOAD_ERROR);
        return;
      }
      const state = promptBar.readState();
      const activeSkill = quickGenMode === 'agent' ? state.getActiveAssistantSkill() : null;
      const skillId = activeSkill && resolveSkillKind(activeSkill) === 'creation' ? activeSkill.id : undefined;
      const flow = creationSkillFlow(skillId);
      const reportIssue = (message: string) => {
        if (skillId && promptBar.readState().activeAssistantSkillId === skillId) {
          setSkillUploadIssue({ skillId, message });
        } else if (!skillId) {
          showToast(message);
        }
      };
      setSkillUploadIssue(null);
      const filtered = files.filter(file => flow ? acceptsSkillFile(file, flow) : acceptFile(file));
      if (filtered.length === 0) {
        if (flow) reportIssue(`此技能支持${flow.inputFormats}，请重新选择素材。`);
        else rejectDrop();
        return;
      }
      if (quickGenMode === 'image' && files.some(isVideoFile)) reportIssue(t(IMAGE_VIDEO_REFERENCE_ERROR_KEY));
      const selected = isDepthMode ? [filtered[0]] : filtered;
      void state.readPromptAttachments(async (isCurrent, signal) => {
        const { media, agentUrls, errors } = await loadPromptBarUploads(selected, quickGenMode === 'agent', signal);
        if (!isCurrent()) return;
        if (media.length) addMultipleRefMedia(media);
        agentUrls.forEach(addQuickRefImage);
        state.reportPromptAttachmentErrors(errors);
        if (flow && filtered.length < files.length) {
          reportIssue(`已跳过 ${files.length - filtered.length} 个不支持的文件。此技能支持${flow.inputFormats}。`);
        }
      }).catch(error => state.reportPromptAttachmentErrors([error instanceof Error ? error.message : '无法读取参考素材，请重新选择文件']));
    },
    [acceptFile, addMultipleRefMedia, addQuickRefImage, isDepthMode, quickGenMode, rejectDrop, showToast, promptBar],
  );

  const handleFileUpload = (event: React.ChangeEvent<HTMLInputElement>) => {
    const files = Array.from(event.target.files ?? []);
    event.target.value = '';
    if (files.length) ingestMediaFiles(files);
  };

  const { dropZoneProps, isDragging } = useFileDropZone({ onFiles: ingestMediaFiles });

  const handlePasteFiles = (files: File[]) => {
    ingestMediaFiles(files);
  };

  const handleRemoveRefImage = useCallback(
    (index: number) => {
      const url = quickRefImages[index];
      if (!url) return;
      const nextPrompt = removePromptReferences(quickPrompt, quickRefImages, new Set([url]), allSubjects);
      // Files and URLs are shared with historical and queued tasks; registry cleanup owns their lifetime.
      removeQuickRefImage(index);
      setQuickPrompt(nextPrompt);
      setActiveSubjects(prev => prev.filter(subject => subject.url !== url));
      setRefImageNames(prev => { const next = { ...prev }; delete next[url]; return next; });

      if (quickRefImages.length <= 1) {
        setIsExpandedRefImages(false);
      }
    },
    [allSubjects, quickPrompt, quickRefImages, removeQuickRefImage, setQuickPrompt],
  );

  const clearReferenceImages = useCallback((removedUrls: string[], removedAudioCount = 0) => {
    promptBar.readState().invalidatePromptAttachments();
    setQuickPrompt(removePromptReferences(quickPrompt, quickRefImages, new Set(removedUrls), allSubjects, removedAudioCount));

    setQuickRefImages([]);
    setRefImageNames({});
    setActiveSubjects([]);
    bumpRefMediaVersion();
    setIsExpandedRefImages(false);
  }, [allSubjects, bumpRefMediaVersion, quickPrompt, quickRefImages, setQuickPrompt, setQuickRefImages, promptBar]);
  const handleClearAllRefImages = useCallback(() => clearReferenceImages(quickRefImages), [clearReferenceImages, quickRefImages]);
  const clearAudioReferences = () => {
    const state = promptBar.readState();
    clearReferenceImages([...quickRefImages, ...allSubjects.map(subject => subject.url)], state.quickVideoAudioRefs.length);
    promptBar.patchDraft({ quickVideoAudioRefs: [], quickVideoFirstFrame: null, quickVideoLastFrame: null, quickVideoMultiFrames: [] });
  };

  return {
    cursorPosition,
    setCursorPosition,
    isExpandedRefImages,
    setIsExpandedRefImages,
    showAtMenu,
    setShowAtMenu,
    atMenuTrigger,
    setAtMenuTrigger,
    atMenuQuery,
    setAtMenuQuery,
    activeSubjects,
    setActiveSubjects,
    customSubjects,
    allSubjects,
    refMediaFile,
    resolveMediaFile,
    resolveMediaKind,
    fileInputRef,
    createSubjectInputRef,
    refImagesContainerRef,
    atMenuRef,
    atMenuButtonRef,
    handleMouseEnterRefImages,
    handleMouseLeaveRefImages,
    handleFileUpload,
    handleCreateSubject,
    handleSelectSubject,
    handleRemoveRefImage,
    handleClearAllRefImages,
    clearAudioReferences,
    addRefImage: addQuickRefImage,
    addQuickRefImage,
    clearComposerMedia,
    dropZoneProps,
    isDragging,
    skillUploadIssue,
    clearSkillUploadIssue: () => setSkillUploadIssue(null),
    handlePasteFiles,
  };
}

function acceptsSkillFile(file: File, flow: CreationSkillFlow): boolean {
  if (isVideoFile(file)) return creationSkillAcceptsAttachment(flow, 'video');
  if (isImageFile(file)) return creationSkillAcceptsAttachment(flow, 'image');
  return isAgentAttachmentFile(file) && creationSkillAcceptsAttachment(flow, 'document', file.name);
}
