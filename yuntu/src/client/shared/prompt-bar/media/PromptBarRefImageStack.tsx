import { useI18n } from '@client/shared/i18n';
import { Layers2, LoaderCircle, Plus, X } from 'lucide-react';
import type { RefMediaKind } from '@client/shared/api/mediaUpload';
import { RefMediaThumb } from './PromptBarRefMediaThumb';
import './promptBarRefImageStack.css';

export function PromptBarEmptyRefCard({ label, caption, reading = false, onUploadClick }: {
  label: string;
  caption?: string;
  reading?: boolean;
  onUploadClick: () => void;
}) {
  const { t } = useI18n();
  return (
    <div className="prompt-ref-deck">
      <button
        type="button"
        className="prompt-ref-card prompt-ref-empty relative"
        aria-label={label}
        title={t('promptBar.dropOrPaste', { label })}
        aria-busy={reading}
        disabled={reading}
        onClick={onUploadClick}
      >
        {reading
          ? <LoaderCircle size={18} className="motion-safe:animate-spin" aria-hidden="true" />
          : <Plus size={18} aria-hidden="true" />}
        {caption && <span className="prompt-ref-caption">{caption}</span>}
      </button>
    </div>
  );
}

export function PromptBarRefPreviewCard({
  url, file, mediaKind, animateVideo, caption, alt, previewLabel, previewTitle, removeLabel, onPreview, onRemove,
}: {
  url: string;
  file?: File;
  mediaKind?: RefMediaKind;
  animateVideo?: boolean;
  caption?: string;
  alt: string;
  previewLabel: string;
  previewTitle?: string;
  removeLabel: string;
  onPreview: () => void;
  onRemove: () => void;
}) {
  return (
    <div className="prompt-ref-tile relative">
      <button
        type="button"
        className="prompt-ref-card prompt-ref-preview relative"
        aria-label={previewLabel}
        title={previewTitle || previewLabel}
        onClick={onPreview}
      >
        <RefMediaThumb
          key={url}
          url={url}
          file={file}
          mediaKind={mediaKind}
          animateVideo={animateVideo}
          alt={alt}
          className="pointer-events-none h-full w-full object-cover"
        />
        {caption && <span className="prompt-ref-caption">{caption}</span>}
      </button>
      <button
        type="button"
        className="prompt-ref-action prompt-ref-remove"
        aria-label={removeLabel}
        title={removeLabel}
        onClick={onRemove}
      >
        <X size={12} aria-hidden="true" />
      </button>
    </div>
  );
}

export function PromptBarAddRefCard({ label, caption, onUploadClick }: {
  label: string;
  caption?: string;
  onUploadClick: () => void;
}) {
  return (
    <div className="prompt-ref-add-slot">
      <button
        type="button"
        className="prompt-ref-action prompt-ref-add"
        aria-label={label}
        title={label}
        onClick={onUploadClick}
      >
        <Plus size={16} aria-hidden="true" />
        {caption && <span className="prompt-ref-caption">{caption}</span>}
      </button>
    </div>
  );
}

interface Props {
  images: string[];
  setIsExpanded: (expanded: boolean) => void;
  onUploadClick: () => void;
  onRemove: (index: number) => void;
  resolveMediaFile?: (url: string) => File | undefined;
  resolveMediaKind?: (url: string) => RefMediaKind | undefined;
  animateVideo?: boolean;
  onPreviewImage: (index: number) => void;
}

export function PromptBarRefImageStack({
  images,
  setIsExpanded,
  onUploadClick,
  onRemove,
  resolveMediaFile,
  resolveMediaKind,
  animateVideo,
  onPreviewImage,
}: Props) {
  const { t } = useI18n();
  if (images.length === 0) return null;

  return (
    <div className="prompt-ref-deck" role="group" aria-label={t('promptBar.references')}>
      {images.slice(0, 2).map((url, index) => {
        const file = resolveMediaFile?.(url);
        return (
          <div key={url} className="prompt-ref-slot">
            <PromptBarRefPreviewCard
              url={url}
              file={file}
              mediaKind={resolveMediaKind?.(url)}
              animateVideo={animateVideo}
              alt={t('promptBar.numberedReference', { index: index + 1 })}
              previewLabel={t('promptBar.previewReferenceAt', { index: index + 1 })}
              previewTitle={file?.name || t('promptBar.openReference')}
              removeLabel={t('promptBar.removeReferenceAt', { index: index + 1 })}
              onPreview={() => onPreviewImage(index)}
              onRemove={() => onRemove(index)}
            />
          </div>
        );
      })}
      {images.length > 2 && (
        <button
          type="button"
          className="prompt-ref-action prompt-ref-gallery"
          onClick={() => setIsExpanded(true)}
          aria-label={t('promptBar.viewAllReferences')}
          title={t('promptBar.viewAllReferences')}
        >
          <Layers2 size={13} aria-hidden="true" />
        </button>
      )}
      <PromptBarAddRefCard label={t('promptBar.addReference')} onUploadClick={onUploadClick} />
    </div>
  );
}
