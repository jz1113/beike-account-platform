import { useEffect, useMemo, useRef, useState } from 'react';
import { createPortal } from 'react-dom';
import { FolderPlus, Upload, X } from 'lucide-react';
import { collectCustomMedia } from '@client/features/assets/application/customAssetStore';
import { proxyMediaUrl } from '@client/shared/api/apiClient';
import { uploadStudioFile } from '@client/shared/api/uploadStudioFile';
import { useModalDialog } from '@client/shared/hooks/useModalDialog';
import { useI18n } from '@client/shared/i18n';
import GlideSelect from '@client/shared/ui/GlideSelect';
import { releaseCanvasPlayer } from '@client/features/canvas/components/stage/releaseCanvasMedia';
import { mediaKind } from './mediaIndex';
import { categoryAllowedKinds, useCategoryTypeChoices, cleanFileBaseName, NAME_MAX_LENGTH, DropzoneIllustration, HistoryAssetPickerModal } from "./HistoryAssetPickerModal";
import type { WorkspaceAssetModalProps, SelectedMediaSource } from "./HistoryAssetPickerModal";


const DESCRIPTION_MAX_LENGTH = 200;

export function WorkspaceAssetModal({
  open,
  rootCategory,
  categoryLabel,
  initialFolder,
  accept,
  onClose,
  onSaved,
}: WorkspaceAssetModalProps) {
  const { t } = useI18n();
  const allowedKinds = useMemo(() => categoryAllowedKinds(rootCategory), [rootCategory]);
  const typeChoices = useCategoryTypeChoices(rootCategory);
  const dialogRef = useModalDialog(open, () => {
    if (!saving) onClose();
  });

  const fileInputRef = useRef<HTMLInputElement>(null);
  const [name, setName] = useState('');
  const [selectedFolder, setSelectedFolder] = useState(typeChoices[0]?.folder ?? rootCategory);
  const [description, setDescription] = useState('');
  const [media, setMedia] = useState<SelectedMediaSource | null>(null);
  const [dragActive, setDragActive] = useState(false);
  const [historyOpen, setHistoryOpen] = useState(false);
  const [error, setError] = useState('');
  const [saving, setSaving] = useState(false);
  const saveLock = useRef(false);

  useEffect(() => {
    if (!open) return;
    const matched = typeChoices.find(choice => choice.folder === initialFolder || choice.folder.startsWith(`${initialFolder}/`))
      ?? typeChoices[0];
    setName('');
    setSelectedFolder(matched?.folder ?? rootCategory);
    setDescription('');
    setMedia(prev => {
      if (prev?.source === 'local') URL.revokeObjectURL(prev.previewUrl);
      return null;
    });
    setDragActive(false);
    setHistoryOpen(false);
    setError('');
    setSaving(false);
    saveLock.current = false;
  }, [open, rootCategory, initialFolder, typeChoices]);

  useEffect(() => () => {
    if (media?.source === 'local') URL.revokeObjectURL(media.previewUrl);
  }, [media]);

  if (!open || typeof document === 'undefined') return null;

  const selectedType = typeChoices.find(choice => choice.folder === selectedFolder) ?? typeChoices[0];
  const modalTitle = t('assets.creator.modalTitle', { category: categoryLabel });

  const applyLocalFile = (file: File | undefined) => {
    if (!file) return;
    const kind = mediaKind(file.type) || mediaKind(file.name);
    if (!kind || !allowedKinds.includes(kind)) {
      setError(t('assets.creator.unsupportedFile'));
      return;
    }
    setError('');
    const defaultName = cleanFileBaseName(file.name);
    const previewUrl = URL.createObjectURL(file);
    setMedia({ source: 'local', file, previewUrl, kind, defaultName });
    if (!name.trim() && defaultName) setName(defaultName);
  };

  const clearMedia = () => {
    setMedia(null);
    setError('');
  };

  const handleSave = async () => {
    if (saveLock.current || !media) return;
    const finalName = name.trim() || media.defaultName || categoryLabel;
    saveLock.current = true;
    setSaving(true);
    setError('');
    try {
      const savedUrl = media.source === 'local'
        ? await uploadStudioFile(media.file, 'canvas-library')
        : media.url;
      await collectCustomMedia(
        finalName,
        savedUrl,
        media.kind,
        selectedType.folder,
        false,
        selectedType.tags,
        description.trim() || undefined,
      );
      onSaved(selectedType.folder, t('assets.creator.saved', { name: finalName }));
    } catch (cause) {
      setError(cause instanceof Error && cause.message ? cause.message : t('assets.creator.uploadFailed'));
    } finally {
      saveLock.current = false;
      setSaving(false);
    }
  };

  const canSave = Boolean(media && name.trim() && !saving);

  return (
    <>
      {createPortal(
        <div
          className="fixed inset-0 z-[110] grid place-items-center bg-black/60 p-4 backdrop-blur-[2px]"
          onMouseDown={(event) => {
            if (!saving && event.target === event.currentTarget) onClose();
          }}
        >
          <div
            ref={dialogRef}
            role="dialog"
            aria-modal="true"
            aria-label={modalTitle}
            tabIndex={-1}
            className="w-[min(548px,94vw)] max-h-[90dvh] overflow-y-auto rounded-2xl border border-slate-200/80 bg-white p-6 text-slate-900 shadow-2xl outline-none dark:border-white/[0.08] dark:bg-[#1a1a1d] dark:text-[#EDEDED]"
          >
            <input
              ref={fileInputRef}
              hidden
              type="file"
              accept={accept}
              onChange={(event) => {
                applyLocalFile(event.currentTarget.files?.[0]);
                event.currentTarget.value = '';
              }}
            />

            <div className="flex items-center justify-between gap-3">
              <h2 className="text-[16px] font-semibold leading-6 text-slate-950 dark:text-white">{modalTitle}</h2>
              <button
                type="button"
                disabled={saving}
                onClick={onClose}
                aria-label={t('common.close')}
                className="flex h-8 w-8 items-center justify-center rounded-lg text-slate-400 hover:bg-black/5 hover:text-slate-900 disabled:opacity-40 dark:text-white/55 dark:hover:bg-white/10 dark:hover:text-white cursor-pointer"
              >
                <X className="h-4 w-4" />
              </button>
            </div>

            <div className="mt-5 space-y-5">
              {/* 第一行：名称 + 类型 */}
              <div className="grid grid-cols-1 gap-4 sm:grid-cols-[1fr_180px]">
                <label className="grid gap-2">
                  <span className="text-[13px] font-medium text-slate-800 dark:text-[#EDEDED]">
                    {t('assets.creator.nameLabel')} <span className="text-rose-500">*</span>
                  </span>
                  <div className="flex h-10 items-center rounded-lg border border-transparent bg-slate-100 px-3 focus-within:border-sky-500/60 dark:bg-[#26262a]">
                    <input
                      type="text"
                      value={name}
                      maxLength={NAME_MAX_LENGTH}
                      disabled={saving}
                      placeholder={t('assets.creator.namePlaceholder')}
                      onChange={e => setName(e.target.value)}
                      className="min-w-0 flex-1 bg-transparent text-[13px] text-slate-900 placeholder:text-slate-400 outline-none dark:text-white dark:placeholder:text-white/35"
                    />
                    <span className="ml-2 shrink-0 text-xs tabular-nums text-slate-400 dark:text-white/35">
                      {name.length}/{NAME_MAX_LENGTH}
                    </span>
                  </div>
                </label>

                <div className="grid gap-2">
                  <span className="text-[13px] font-medium text-slate-800 dark:text-[#EDEDED]">
                    {t('assets.creator.typeLabel')}
                  </span>
                  {typeChoices.length > 1 ? (
                    <GlideSelect
                      ariaLabel={t('assets.creator.typeLabel')}
                      align="right"
                      size="md"
                      value={selectedFolder}
                      options={typeChoices.map(choice => ({ value: choice.folder, label: choice.label }))}
                      onChange={setSelectedFolder}
                      className="w-full [&>button]:!h-10 [&>button]:w-full [&>button]:justify-between [&>button]:!rounded-lg [&>button]:!border-transparent [&>button]:!bg-slate-100 dark:[&>button]:!bg-[#26262a]"
                    />
                  ) : (
                    <div className="flex h-10 items-center rounded-lg bg-slate-100 px-3 text-[13px] text-slate-600 dark:bg-[#26262a] dark:text-white/75">
                      {selectedType?.label}
                    </div>
                  )}
                </div>
              </div>

              {/* 第二行：参考素材上传区（支持本地上传与从生成历史选择） */}
              <div className="grid gap-2">
                <span className="text-[13px] font-medium text-slate-800 dark:text-[#EDEDED]">
                  {t('assets.creator.mediaLabel')} <span className="text-rose-500">*</span>
                </span>
                <div
                  onDragOver={(event) => {
                    event.preventDefault();
                    setDragActive(true);
                  }}
                  onDragLeave={() => setDragActive(false)}
                  onDrop={(event) => {
                    event.preventDefault();
                    setDragActive(false);
                    applyLocalFile(event.dataTransfer.files?.[0]);
                  }}
                  className={`flex min-h-[236px] flex-col items-center justify-center rounded-xl border p-5 transition-colors ${
                    dragActive
                      ? 'border-sky-500 bg-sky-50/70 dark:border-sky-400/70 dark:bg-sky-950/20'
                      : 'border-transparent bg-slate-100/90 dark:bg-[#242428]'
                  }`}
                >
                  {!media ? (
                    <>
                      <DropzoneIllustration />
                      <div className="mt-4 flex flex-wrap items-center justify-center gap-2">
                        <button
                          type="button"
                          disabled={saving}
                          onClick={() => fileInputRef.current?.click()}
                          className="inline-flex h-9 items-center gap-1.5 rounded-lg bg-slate-200/90 px-4 text-[13px] font-medium text-slate-800 transition-colors hover:bg-slate-300/80 dark:bg-[#38383d] dark:text-white dark:hover:bg-[#45454b] cursor-pointer"
                        >
                          <Upload className="h-4 w-4" />
                          {t('assets.creator.addFromLocal')}
                        </button>
                        <button
                          type="button"
                          disabled={saving}
                          onClick={() => setHistoryOpen(true)}
                          className="inline-flex h-9 items-center gap-1.5 rounded-lg bg-slate-200/90 px-4 text-[13px] font-medium text-slate-800 transition-colors hover:bg-slate-300/80 dark:bg-[#38383d] dark:text-white dark:hover:bg-[#45454b] cursor-pointer"
                        >
                          <FolderPlus className="h-4 w-4" />
                          {t('assets.creator.addFromHistory')}
                        </button>
                      </div>
                      <p className="mt-2.5 text-center text-xs text-slate-500 dark:text-white/45">
                        {t(rootCategory === '声音' ? 'assets.creator.dropHintAudio' : 'assets.creator.dropHint')}
                      </p>
                    </>
                  ) : (
                    <div className="flex w-full flex-col items-center gap-3">
                      {media.kind === 'image' ? (
                        <img
                          src={media.source === 'local' ? media.previewUrl : proxyMediaUrl(media.url, { thumb: true, width: 640 })}
                          alt={name || media.defaultName}
                          className="max-h-40 max-w-full rounded-lg object-contain shadow-sm"
                        />
                      ) : media.kind === 'video' ? (
                        <video
                          ref={releaseCanvasPlayer}
                          src={media.source === 'local' ? media.previewUrl : proxyMediaUrl(media.url, { asVideo: true })}
                          controls
                          playsInline
                          className="max-h-40 max-w-full rounded-lg bg-black"
                        />
                      ) : (
                        <audio
                          ref={releaseCanvasPlayer}
                          src={media.source === 'local' ? media.previewUrl : proxyMediaUrl(media.url, { asAudio: true })}
                          controls
                          className="w-full max-w-sm"
                        />
                      )}
                      <div className="flex flex-wrap items-center justify-center gap-2">
                        <button
                          type="button"
                          disabled={saving}
                          onClick={() => fileInputRef.current?.click()}
                          className="inline-flex h-8 items-center gap-1 rounded-md bg-slate-200/80 px-3 text-xs font-medium text-slate-700 hover:bg-slate-300/80 dark:bg-white/10 dark:text-white/85 dark:hover:bg-white/15 cursor-pointer"
                        >
                          <Upload className="h-3.5 w-3.5" />
                          {t('assets.creator.replaceLocal')}
                        </button>
                        <button
                          type="button"
                          disabled={saving}
                          onClick={() => setHistoryOpen(true)}
                          className="inline-flex h-8 items-center gap-1 rounded-md bg-slate-200/80 px-3 text-xs font-medium text-slate-700 hover:bg-slate-300/80 dark:bg-white/10 dark:text-white/85 dark:hover:bg-white/15 cursor-pointer"
                        >
                          <FolderPlus className="h-3.5 w-3.5" />
                          {t('assets.creator.reselectHistory')}
                        </button>
                        <button
                          type="button"
                          disabled={saving}
                          onClick={clearMedia}
                          className="inline-flex h-8 items-center gap-1 rounded-md px-2.5 text-xs font-medium text-rose-600 hover:bg-rose-500/10 dark:text-rose-400 cursor-pointer"
                        >
                          {t('assets.creator.removeMedia')}
                        </button>
                      </div>
                    </div>
                  )}
                </div>
              </div>

              {/* 第三行：描述 */}
              <label className="grid gap-2">
                <span className="text-[13px] font-medium text-slate-800 dark:text-[#EDEDED]">
                  {t('assets.creator.descriptionLabel')}
                </span>
                <textarea
                  rows={3}
                  maxLength={DESCRIPTION_MAX_LENGTH}
                  value={description}
                  disabled={saving}
                  onChange={e => setDescription(e.target.value)}
                  placeholder={t('assets.creator.descriptionPlaceholder')}
                  className="w-full resize-none rounded-lg border border-transparent bg-slate-100 p-3 text-[13px] text-slate-900 placeholder:text-slate-400 focus:border-sky-500/60 focus:outline-none dark:bg-[#26262a] dark:text-white dark:placeholder:text-white/35"
                />
              </label>
            </div>

            {error && (
              <p role="alert" className="mt-3 text-xs text-rose-600 dark:text-rose-400">
                {error}
              </p>
            )}

            <div className="mt-5 flex justify-end">
              <button
                type="button"
                disabled={!canSave}
                onClick={() => void handleSave()}
                className="h-9 min-w-[84px] rounded-lg bg-slate-900 px-5 text-[13px] font-medium text-white transition-opacity hover:bg-slate-800 disabled:cursor-not-allowed disabled:opacity-35 dark:bg-white dark:text-slate-950 dark:hover:bg-white/90 cursor-pointer"
              >
                {saving ? t('assets.creator.saving') : t('assets.creator.save')}
              </button>
            </div>
          </div>
        </div>,
        document.body,
      )}

      <HistoryAssetPickerModal
        open={historyOpen}
        allowedKinds={allowedKinds}
        onClose={() => setHistoryOpen(false)}
        onConfirm={(picked) => {
          setError('');
          setMedia({
            source: 'history',
            url: picked.url,
            kind: picked.kind,
            defaultName: picked.defaultName,
          });
          if (!name.trim() && picked.defaultName) setName(picked.defaultName);
          setHistoryOpen(false);
        }}
      />
    </>
  );
}
