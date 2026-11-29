import { useState, useEffect, useCallback } from 'react';
import { apiFetch } from '@client/shared/api/apiClient';
import { compressImageToDataUrl } from '@client/shared/media/image-utils';
import { formatServiceError } from '@client/shared/i18n/serviceError';
import { t, useI18n, type TranslationKey } from '@client/shared/i18n';
import { DEFAULT_CATEGORIES, CategoryItem } from '@shared/domain/prompts/vision';
import { getMergedCategories } from '@client/shared/models/categoryPreferences';
import { getEnabledMultimodalModelsFromSettings } from '@client/shared/models/modelPreferences';
import { normalizeImageSource } from '@shared/domain/media/drawing';
import { useFileDropZone } from '@client/shared/hooks/useFileDropZone';
import { useSafeTimeout } from '@client/shared/hooks/useSafeTimeout';
import type { ExtractedRecipeData } from './RecipeEditorPanel';
import { useStyleExtractSession, extractStyleRecipe } from "./styleExtractInputs";
import type { UseStyleExtractWorkflowOptions } from "./styleExtractInputs";

export function useStyleExtractWorkflow({
  isOpen,
  onClose,
  onRecipeCreated,
  initialImages,
  baseSkill,
}: UseStyleExtractWorkflowOptions) {
  const { t: renderMessage } = useI18n();
  const { setSafeTimeout, clearSafeTimeout } = useSafeTimeout();
  const initialImageKey = JSON.stringify(initialImages);
  const sessionKey = JSON.stringify([isOpen, initialImageKey, baseSkill?.id]);
  const { active, capture, begin, isCurrent, finish } = useStyleExtractSession(sessionKey, isOpen);

  // 图源选择 Tab
  const [sourceType, setSourceType] = useState<'upload' | 'url'>('upload');

  // URL 直传输入
  const [urlInput, setUrlInput] = useState('');

  // 选中的最终参考图列表
  const [selectedImages, setSelectedImages] = useState<string[]>([]);

  // AI 逆向状态
  const [extractModel, setExtractModel] = useState<string>('gemini-3.1-pro-preview');
  const [multimodalModels, setMultimodalModels] = useState<Array<{ id: string; name: string }>>([
    { id: 'gemini-3.1-pro-preview', name: 'Gemini 3.1 Pro Preview' },
    { id: 'grok-4.6', name: 'Grok 4.6' },
    { id: 'claude-sonnet-5', name: 'Claude Sonnet 5' },
    { id: 'claude-opus-5', name: 'Claude Opus 5' },
    { id: 'gpt-5.4-mini', name: 'GPT 5.4 Mini' },
    { id: 'gemini-3.7-flash', name: 'Gemini 3.7 Flash' },
  ]);
  const [userHint, setUserHint] = useState('');
  const [extractStepText, setExtractStepText] = useState<TranslationKey>('skills.studio.style.stagePrepare');
  const [toastMsg, setToastMsg] = useState<string | null>(null);
  const [isExtracting, setIsExtracting] = useState(false);
  const [extractedRecipe, setExtractedRecipe] = useState<ExtractedRecipeData | null>(null);

  // 归属品类列表与新建品类状态
  const [categories, setCategories] = useState<CategoryItem[]>(DEFAULT_CATEGORIES);
  const [isCreatingCategory, setIsCreatingCategory] = useState(false);
  const [isCategoryManagerOpen, setIsCategoryManagerOpen] = useState(false);
  const [newCategoryName, setNewCategoryName] = useState('');
  const [isSaving, setIsSaving] = useState(false);

  // The collector hands over exactly the selected sources whenever this dialog opens.
  useEffect(() => {
    setIsCategoryManagerOpen(false);
    setIsCreatingCategory(false);
    setIsExtracting(false);
    setIsSaving(false);
    setToastMsg(null);
    if (!isOpen || initialImageKey === undefined) return;
    const images = [...new Set((JSON.parse(initialImageKey) as string[]).map(normalizeImageSource).filter(Boolean))];
    setSourceType('upload');
    setSelectedImages(images);
    setExtractedRecipe(null);
    setUserHint('');
  }, [isOpen, initialImageKey]);

  const showToast = useCallback((msg: string) => {
    const token = capture();
    if (!token) return;
    setToastMsg(msg);
    setSafeTimeout(() => { if (active(token)) setToastMsg(null); }, 2500);
  }, [active, capture, setSafeTimeout]);

  // 高性能轻量化本地图片压缩工具 (限制最大边长 1024px)
  const compressImageFile = useCallback((file: File): Promise<string> => {
    return compressImageToDataUrl(file, 1024, 0.85).catch(() => '');
  }, []);

  // 模型配置加载
  useEffect(() => {
    if (typeof window !== 'undefined' && isOpen) {
      const list = getEnabledMultimodalModelsFromSettings().filter(model => model.channel !== 'openai')
        .map(model => ({ id: model.id, name: model.name || model.id }));
      setMultimodalModels(list);
      const defaultM = localStorage.getItem('ai_multimodal_model') || localStorage.getItem('ai_vision_model');
      if (defaultM && list.some(model => model.id === defaultM)) {
        setExtractModel(defaultM);
      } else if (list.length > 0) {
        setExtractModel(list[0].id);
      }
    }
  }, [isOpen]);

  // 剪贴板 Ctrl+V / Command+V 图片直接粘贴支持
  useEffect(() => {
    if (!isOpen) return;
    setCategories(getMergedCategories());

    const handlePaste = (e: ClipboardEvent) => {
      const items = e.clipboardData?.items;
      if (!items) return;

      for (const item of Array.from(items)) {
        if (item.type.startsWith('image/')) {
          const file = item.getAsFile();
          if (file) {
            const token = capture();
            compressImageFile(file).then((url) => {
              if (url && active(token)) {
                setSelectedImages((prev) => Array.from(new Set([...prev, url])));
                showToast(t('skills.studio.style.paste'));
              }
            });
          }
        }
      }
    };

    window.addEventListener('paste', handlePaste);
    return () => window.removeEventListener('paste', handlePaste);
  }, [active, capture, isOpen, compressImageFile, showToast]);

  const handleCreateNewCategory = useCallback(() => {
    if (!newCategoryName.trim()) {
      showToast(t('skills.studio.style.enterCategory'));
      return;
    }
    const name = newCategoryName.trim();
    const id = `cat_${Date.now()}`;
    const newCat: CategoryItem = {
      id,
      name:
        name.startsWith('🏷️') ||
        name.startsWith('📦') ||
        name.startsWith('⛺') ||
        name.startsWith('🚗') ||
        name.startsWith('🎮')
          ? name
          : `🏷️ ${name}`,
      isCustom: true,
    };
    const updated = [...categories, newCat];
    setCategories(updated);
    localStorage.setItem('custom_categories', JSON.stringify(updated));
    if (extractedRecipe) {
      setExtractedRecipe((prev) => (prev ? { ...prev, category: id } : null));
    }
    setIsCreatingCategory(false);
    setNewCategoryName('');
    showToast(t('skills.studio.style.addedCategory', { name: newCat.name }));
  }, [categories, extractedRecipe, newCategoryName, showToast]);

  // 本地图片批量上传与压缩入库
  const ingestStyleImages = useCallback(
    async (files: File[]) => {
      const token = capture();
      if (!token) return;
      const validFiles = files.filter(
        (f) => f.type.startsWith('image/') || /\.(jpe?g|png|webp|bmp|gif)$/i.test(f.name),
      );
      if (validFiles.length === 0) {
        showToast(t('skills.studio.style.invalidImage'));
        return;
      }

      showToast(t('skills.studio.style.compressing', { count: validFiles.length }));
      const compressedResults = await Promise.all(validFiles.map((file) => compressImageFile(file)));
      if (!active(token)) return;
      const validUrls = compressedResults.filter(Boolean);
      if (validUrls.length > 0) {
        setSelectedImages((prev) => Array.from(new Set([...prev, ...validUrls])));
        showToast(t('skills.studio.style.added', { count: validUrls.length }));
      }
    },
    [active, capture, compressImageFile, showToast],
  );

  const handleFileUpload = useCallback(
    async (e: React.ChangeEvent<HTMLInputElement>) => {
      const files = e.target.files;
      if (!files || files.length === 0) return;
      await ingestStyleImages(Array.from(files));
    },
    [ingestStyleImages],
  );

  const { dropZoneProps: styleUploadDropProps } = useFileDropZone({
    onFiles: (files) => {
      void ingestStyleImages(files);
    },
    accept: (file) => file.type.startsWith('image/') || /\.(jpe?g|png|webp|bmp|gif)$/i.test(file.name),
  });

  // 网络 URL 直传
  const handleAddUrls = useCallback(() => {
    if (!urlInput.trim()) return;
    const urls = urlInput
      .split('\n')
      .map((u) => u.trim())
      .filter((u) => u.startsWith('http://') || u.startsWith('https://'));
    if (urls.length === 0) {
      showToast(t('skills.studio.style.invalidUrl'));
      return;
    }
    setSelectedImages((prev) => Array.from(new Set([...prev, ...urls])));
    setUrlInput('');
    showToast(t('skills.studio.style.added', { count: urls.length }));
  }, [showToast, urlInput]);

  // 启动 AI 视觉逆向解构
  const handleStartExtract = useCallback(async () => {
    if (selectedImages.length === 0) {
      showToast(t('skills.studio.style.needImage'));
      return;
    }

    const operation = begin();
    if (!operation) return;
    setIsExtracting(true);
    setExtractStepText('skills.studio.style.stagePrepare');
    const t1 = setSafeTimeout(() => { if (isCurrent(operation)) setExtractStepText('skills.studio.style.stageAnalyze'); }, 1200);
    const t2 = setSafeTimeout(() => { if (isCurrent(operation)) setExtractStepText('skills.studio.style.stageDraft'); }, 2800);

    try {
      if (!isCurrent(operation)) return;
      const recipe = await extractStyleRecipe({ images: selectedImages, userHint, baseSkill, model: extractModel,
        modelIds: multimodalModels.map((model) => model.id).filter(Boolean) }, operation.controller.signal, () => isCurrent(operation));
      if (!isCurrent(operation)) return;
      setExtractedRecipe(baseSkill ? { ...recipe, name: t('skills.studio.workshop.newVersion', { name: baseSkill.name }), category: baseSkill.category } : recipe);
      showToast(t('skills.studio.style.ready'));
    } catch (e: unknown) {
      if (isCurrent(operation)) showToast(formatServiceError(e, t, 'skills.studio.style.extractFailed'));
    } finally {
      clearSafeTimeout(t1);
      clearSafeTimeout(t2);
      if (finish(operation)) setIsExtracting(false);
    }
  }, [
    clearSafeTimeout,
    begin,
    finish,
    isCurrent,
    extractModel,
    multimodalModels,
    selectedImages,
    setSafeTimeout,
    showToast,
    userHint,
    baseSkill,
  ]);

  // 保存至品类配方库
  const handleSaveRecipe = useCallback(async () => {
    const token = capture();
    if (!token) return;
    if (!extractedRecipe || !extractedRecipe.name || !extractedRecipe.promptSnippet) {
      showToast(t('skills.studio.workshop.required'));
      return;
    }

    setIsSaving(true);
    try {
      const res = await apiFetch('/api/catalog/styles', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          name: extractedRecipe.name,
          category: extractedRecipe.category,
          tag: extractedRecipe.tag,
          desc: extractedRecipe.desc,
          has_human: extractedRecipe.has_human,
          subject_type: extractedRecipe.subject_type,
          model_persona: extractedRecipe.model_persona,
          promptSnippet: extractedRecipe.promptSnippet,
          coverUrl: selectedImages[0] || '',
          sampleImages: selectedImages.slice(0, 10),
          sourceUrl: baseSkill ? `skill:${baseSkill.id}` : '',
        }),
      });
      const data = await res.json();

      if (!res.ok || !data.success) {
        throw new Error(data.error || '保存失败');
      }

      if (active(token)) showToast(t('skills.studio.workshop.saved'));
      if (onRecipeCreated) {
        onRecipeCreated(data.recipe);
      }
      setSafeTimeout(() => {
        if (active(token)) onClose();
      }, 600);
    } catch (e: unknown) {
      if (active(token)) showToast(formatServiceError(e, t, 'skills.studio.saveFailed'));
    } finally {
      if (active(token)) setIsSaving(false);
    }
  }, [
    extractedRecipe,
    baseSkill,
    active,
    capture,
    onClose,
    onRecipeCreated,
    selectedImages,
    setSafeTimeout,
    showToast,
  ]);

  return {
    sourceType, setSourceType,
    urlInput, setUrlInput,
    selectedImages, setSelectedImages,
    extractModel, setExtractModel,
    multimodalModels,
    userHint, setUserHint,
    extractStepText: renderMessage(extractStepText),
    toastMsg,
    isExtracting,
    extractedRecipe, setExtractedRecipe,
    categories,
    isCreatingCategory, setIsCreatingCategory,
    isCategoryManagerOpen, setIsCategoryManagerOpen,
    newCategoryName, setNewCategoryName,
    isSaving,
    showToast,
    handleCreateNewCategory,
    handleFileUpload,
    styleUploadDropProps,
    handleAddUrls,
    handleStartExtract,
    handleSaveRecipe,
  };
}
