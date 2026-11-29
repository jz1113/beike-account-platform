import { useI18n } from '@client/shared/i18n';
import { useId,useMemo,useRef,useState } from 'react';
import { ChevronDown } from 'lucide-react';
import { modelRouteLabel } from '@shared/domain/models/modelCatalog';
import { ModelIcon } from '@client/shared/ui/ModelIcons';
import { menuLabelForModel,PromptBarModelPickerModal } from '@client/shared/prompt-bar/controls/PromptBarModelPickerModal';

interface PickerModel { id: string; name: string; modelId?: string; upstreamId?: string; provider?: string }

export function CanvasModelPicker({ models, value, onChange, disabled = false, label, modality = 'image', placeholder, preferUp = true, fullWidth = false }: {
  models: PickerModel[]; value: string; onChange: (id: string) => void; disabled?: boolean; label?: string; modality?: 'image' | 'video' | 'chat'; placeholder?: string;
  preferUp?: boolean | 'below'; fullWidth?: boolean;
}) {
  const { t } = useI18n();
  const [open, setOpen] = useState(false);
  const trigger = useRef<HTMLButtonElement>(null);
  const id = useId();
  const modalityKind = modality;
  const pickerLabel = label || t(modalityKind === 'image' ? 'canvasNodes.drawing.imageModel' : modalityKind === 'video' ? 'canvasNodes.drawing.videoModel' : 'canvasFields.selectModel');
  const options = useMemo(() => models.map(model => ({
    ...model,
    upstreamId: model.modelId || model.upstreamId,
    desc: '',
  })), [models]);
  const current = models.find(model => model.id === value) ?? models.find(model => model.modelId === value || model.upstreamId === value)
    ?? (!placeholder ? models[0] : undefined);
  const upstream = current?.modelId || current?.upstreamId || current?.id || value;
  const triggerDisplayName = !current && placeholder ? placeholder
    : upstream ? menuLabelForModel(upstream, current?.name, modalityKind) : t('canvasFields.missingModel');

  return (
    <div data-model-select-area="true" className="relative min-w-0">
      <button
        ref={trigger}
        type="button"
        data-gen-dropdown-type="model"
        data-qiaodoumayi-gen-model="true"
        aria-label={pickerLabel}
        aria-haspopup="dialog"
        aria-expanded={open}
        aria-controls={open ? id : undefined}
        disabled={disabled}
        onClick={() => setOpen(!open)}
        className={`node-dropdown-button flex items-center gap-1.5 rounded-[8px] text-left text-[13px] font-medium text-zinc-900 transition-colors hover:bg-black/5 focus-visible:outline-2 focus-visible:outline-neutral-500 dark:focus-visible:outline-neutral-400 disabled:opacity-50 dark:text-white/95 dark:hover:bg-white/[0.08] cursor-pointer ${fullWidth
          ? 'min-h-11 w-full border border-zinc-200 bg-white px-3 dark:border-white/12 dark:bg-white/[0.04]'
          : 'max-w-[min(220px,100%)] px-2 py-1'}`}
      >
        <span aria-hidden="true" className="flex shrink-0 items-center justify-center">
          <ModelIcon modelId={current?.modelId || current?.upstreamId || value || (modalityKind === 'image' ? 'gpt-image-2' : 'doubao-seedance-2.0-mini')} monochrome className="h-3.5 w-3.5" />
        </span>
        <span className="min-w-0 flex-1 whitespace-normal leading-tight [overflow-wrap:anywhere]" title={[...new Set([triggerDisplayName, upstream, modelRouteLabel(upstream)].filter(Boolean))].join(' · ')}>
          {triggerDisplayName}
        </span>
        {fullWidth && <ChevronDown size={14} aria-hidden="true" className="shrink-0 text-zinc-500 dark:text-zinc-400" />}
      </button>
      <PromptBarModelPickerModal
        isOpen={open}
        onClose={() => setOpen(false)}
        triggerRef={trigger}
        isUp={preferUp}
        align={fullWidth ? 'start' : 'center'}
        dialogId={id}
        dialogLabel={modalityKind === 'chat' ? t('canvasFields.selectModel') : `选择${label}`}
        models={options}
        selectedModelId={current?.id || value}
        modalityKind={modalityKind}
        onSelectModel={onChange}
      />
    </div>
  );
}
