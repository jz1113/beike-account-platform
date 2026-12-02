import { getModelDisplayName } from '@client/shared/models/modelDisplayNames';
import { useEffect, useRef, useState } from 'react';
import { ChevronDown, ChevronLeft, ChevronRight } from 'lucide-react';
import { useI18n } from '@client/shared/i18n';
import { ModelIcon } from '@client/shared/ui/ModelIcons';
import { type PickerChannelModality } from '@client/shared/models/modalityPreferences';
import { textModelDisplayName } from '@shared/domain/models/modelParsing';
import { getApprovedModel, modelRouteLabel } from '@shared/domain/models/modelCatalog';
import { modelGenerationLabel, modelVariantLabel, type GenerationRowItem, type VariantItem } from '@shared/domain/models/modelGrouping';

export type PickerModality = PickerChannelModality;

export function preferredMediaModelName(modelId: string, configuredName = '', kind?: PickerModality) {
  if (kind !== 'image' && kind !== 'video') return '';
  const catalog = getApprovedModel(modelId);
  if (catalog?.capability === kind && (catalog.name !== catalog.id || (kind === 'image' && catalog.vendor === 'google'))) {
    return catalog.name;
  }
  const name = configuredName.split(' · ')[0].trim();
  if (!catalog && name && name !== modelId) return name;
  return name && !/\p{Script=Han}/u.test(name) && name.includes(' ') ? name : '';
}

function variantSuffix(name: string, variant: VariantItem) {
  if (!name || variant.variantKey === 'default') return '';
  const variantName = variant.variantKey.replaceAll('-', ' ').toLowerCase();
  const lower = name.toLowerCase();
  const index = lower.lastIndexOf(` ${variantName}`);
  if (index >= 0 && /^(?:$| \()/.test(lower.slice(index + variantName.length + 1))) {
    return name.slice(index + 1);
  }
  return lower.endsWith(` ${variant.displayName.toLowerCase()}`) ? name.slice(-variant.displayName.length) : '';
}

export function mediaModelRowLabels(row: GenerationRowItem, names: ReadonlyMap<string, string>, kind: PickerModality) {
  if (kind !== 'image' && kind !== 'video') return undefined;
  const labels = row.variants.map(variant => preferredMediaModelName(variant.primaryModelId, names.get(variant.primaryModelId), kind));
  const first = labels[0];
  if (labels.length === 1 && first) {
    const suffix = kind === 'image' ? '' : variantSuffix(first, row.variants[0]);
    return {
      title: suffix ? first.slice(0, -suffix.length).trimEnd() : first,
      variants: new Map([[row.variants[0].variantKey, suffix]]),
    };
  }
  // Catalog spelling takes precedence when the variants share a series name.
  let title = first || '';
  while (title && labels.some(label => label !== title && !label.startsWith(`${title} `))) {
    title = title.slice(0, Math.max(0, title.lastIndexOf(' ')));
  }
  const variants = new Map<string, string>();
  row.variants.forEach((variant, index) => {
    const label = title ? labels[index].slice(title.length).trim() : variantSuffix(labels[index], variant);
    variants.set(variant.variantKey, variant.variantKey === 'default' ? modelVariantLabel(variant)
      : (label || modelVariantLabel(variant)).replace(/ \(Gateway\)$/i, ''));
  });
  return { title, variants };
}

export function agentTriggerModelName(modelId: string, syncedName = '') {
  if (!modelId) return syncedName || '未配置模型';
  return getModelDisplayName(modelId) ?? textModelDisplayName(modelId);
}

export function ModelRow({
  row,
  names,
  modalityKind,
  matchesSelection,
  expanded,
  onToggle,
  onSelect,
}: {
  row: GenerationRowItem;
  names: Map<string, string>;
  modalityKind: PickerModality;
  matchesSelection: (modelId: string) => boolean;
  expanded: boolean;
  onToggle: () => void;
  onSelect: (modelId: string) => void;
}) {
  const { t } = useI18n();
  const single = row.variants.length === 1;
  const selected = row.allModelIds.some((id) => matchesSelection(id));
  const picked = row.variants.find((variant) => variant.allModelIds.some((id) => matchesSelection(id))) || row.variants[0];
  const actualId = picked?.allModelIds.find(matchesSelection) || picked?.primaryModelId || row.allModelIds[0];
  const synced = names.get(actualId);
  const routeTooltip = [actualId, ...row.allModelIds.filter(id => id !== actualId)]
    .map(id => [id, modelRouteLabel(id)].filter(Boolean).join(' · ')).join('\n');
  const parsedSummary = picked && picked.variantKey !== 'default' ? picked.displayName : '';
  const broken = looksBroken(row.generationLabel) || looksBroken(parsedSummary);
  const labels = mediaModelRowLabels(row, names, modalityKind);
  const fullName = getModelDisplayName(actualId);
  const title = fullName ?? (modalityKind === 'chat'
    ? single ? agentTriggerModelName(actualId, synced) : modelGenerationLabel(row)
    : labels?.title || (!single ? modelGenerationLabel(row) : broken && synced ? synced : row.generationLabel));
  const variantSummary = (picked && labels?.variants.get(picked.variantKey)) ?? (broken ? '' : parsedSummary);
  const hideSummary = modalityKind === 'chat' || (modalityKind === 'video' && picked?.variantKey === 'default');
  const summary = fullName || hideSummary || variantSummary === title ? '' : variantSummary;

  return (
    <div className={`rounded-xl transition-all ${selected ? 'bg-slate-100 dark:bg-white/10' : expanded ? 'bg-slate-50 dark:bg-white/[0.08]' : 'hover:bg-slate-50 dark:hover:bg-white/5'}`}>
      <div
        role="button"
        tabIndex={0}
        aria-pressed={selected}
        onClick={() => onSelect(actualId)}
        onKeyDown={(event) => {
          if (event.key === 'Enter' || event.key === ' ') {
            event.preventDefault();
            onSelect(actualId);
          }
        }}
        className="flex min-h-9 cursor-pointer items-center justify-between gap-2 px-2.5 py-1"
        title={`${title}\n${routeTooltip}`}
      >
        <div className="flex min-w-0 flex-1 items-center gap-2.5">
          <ModelIcon
            modelId={picked?.primaryModelId || row.allModelIds[0] || (row.vendorId === 'unknown' ? row.familyId : row.vendorId)}
            monochrome
            className="h-4 w-4 shrink-0 object-contain"
          />
          <span className={`min-w-0 text-sm [overflow-wrap:anywhere] ${selected ? 'font-semibold' : 'font-medium'}`}>{title}</span>
        </div>
        <div className="flex max-w-[40%] shrink-0 items-center gap-1.5">
          {single ? (
            summary ? <span className="min-w-0 text-right text-[13px] text-slate-400 [overflow-wrap:anywhere]">{summary}</span> : null
          ) : (
            <button
              type="button"
              aria-expanded={expanded}
              title={t(expanded ? 'promptBar.collapseVariants' : 'promptBar.expandVariants')}
              onClick={(event) => {
                event.stopPropagation();
                onToggle();
              }}
              onKeyDown={(event) => {
                if (event.key === 'Enter' || event.key === ' ') event.stopPropagation();
              }}
              className="flex h-7 shrink-0 cursor-pointer items-center gap-1 rounded-md px-1.5 text-[13px] text-slate-400 hover:bg-slate-200/70 hover:text-slate-700 dark:hover:bg-white/10 dark:hover:text-slate-200"
            >
              <ChevronDown className={`h-3.5 w-3.5 transition-transform ${expanded ? 'rotate-180' : ''}`} />
            </button>
          )}
        </div>
      </div>
      {expanded && !single && (
        <PromptBarModelVariantStrip
          row={row}
          seriesTitle={labels?.title || modelGenerationLabel(row)}
          variants={row.variants}
          wrap={modalityKind !== 'audio'}
          names={names}
          labels={labels?.variants}
          selected={selected}
          matchesSelection={matchesSelection}
          onSelect={onSelect}
        />
      )}
    </div>
  );
}

function compactVariantLabel(
  row: GenerationRowItem,
  seriesTitle: string,
  variant: VariantItem,
  fallbackLabel: string,
  isDateChip: boolean,
): string {
  if (isDateChip) return fallbackLabel;
  const catalogName = getModelDisplayName(variant.primaryModelId);
  const source = (catalogName || fallbackLabel).trim();
  const prefixes = Array.from(new Set(
    [seriesTitle, modelGenerationLabel(row), row.generationLabel]
      .map(item => item.trim())
      .filter(Boolean),
  )).sort((a, b) => b.length - a.length);

  const lowerSource = source.toLowerCase();
  for (const prefix of prefixes) {
    const lowerPrefix = prefix.toLowerCase();
    if (lowerSource.startsWith(`${lowerPrefix} `) || lowerSource.startsWith(`${lowerPrefix}-`)) {
      const stripped = source.slice(prefix.length + 1).trim();
      if (stripped) return stripped;
    }
    if (lowerSource === lowerPrefix) {
      const familyPrefix = row.familyName?.trim();
      if (familyPrefix && lowerSource.startsWith(familyPrefix.toLowerCase())) {
        const versionOnly = source.slice(familyPrefix.length).replace(/^[\s-]+/, '').trim();
        if (versionOnly) return versionOnly;
      }
      const genericStripped = source.replace(/^[A-Za-z\u4e00-\u9fa5]+[\s-]+/, '').trim();
      if (genericStripped) return genericStripped;
      return fallbackLabel || source;
    }
  }
  return fallbackLabel || source;
}

export function looksBroken(label: string) {
  return /\d{6,}/.test(label) || /\d\s+0\s+\d/.test(label);
}

/** Horizontal variant chips with arrows only while that side can still scroll. */
function PromptBarModelVariantStrip({
  row,
  seriesTitle,
  variants,
  wrap,
  names,
  labels,
  selected,
  matchesSelection,
  onSelect,
}: {
  row: GenerationRowItem;
  seriesTitle: string;
  variants: VariantItem[];
  wrap: boolean;
  names: Map<string, string>;
  labels?: ReadonlyMap<string, string>;
  selected: boolean;
  matchesSelection: (modelId: string) => boolean;
  onSelect: (modelId: string) => void;
}) {
  const { t } = useI18n();
  const scrollerRef = useRef<HTMLDivElement>(null);
  const [edges, setEdges] = useState({ left: false, right: false });
  const fade = selected ? 'from-slate-100 dark:from-[#2c2d31]' : 'from-slate-50 dark:from-[#292a2e]';
  const variantLabels = variants.map(variant => {
    const synced = names.get(variant.primaryModelId);
    return labels?.get(variant.variantKey) || (variant.variantKey !== 'default' && synced && looksBroken(variant.displayName)
      ? synced : modelVariantLabel(variant));
  });
  const datedLabels = variantLabels.map(label => label.match(/^(.*?)\s+(\d{4}|\d{6}|\d{8}|\d{4}-\d{2}-\d{2})$/));

  const measure = () => {
    const node = scrollerRef.current;
    if (!node) return;
    const max = node.scrollWidth - node.clientWidth;
    setEdges({ left: node.scrollLeft > 1, right: max - node.scrollLeft > 1 });
  };

  useEffect(() => {
    const node = scrollerRef.current;
    if (!node) return;
    const picked = node.querySelector<HTMLElement>('[data-picked="true"]');
    if (picked) {
      node.scrollLeft = 0;
      const nodeBox = node.getBoundingClientRect();
      const chipBox = picked.getBoundingClientRect();
      node.scrollLeft = Math.max(0, chipBox.left - nodeBox.left - (node.clientWidth - chipBox.width) / 2);
    }
    measure();
    const observer = new ResizeObserver(measure);
    observer.observe(node);
    return () => observer.disconnect();
  }, [variants]);

  const scrollByDirection = (direction: -1 | 1) => {
    const node = scrollerRef.current;
    if (!node) return;
    node.scrollBy({ left: direction * node.clientWidth * 0.7, behavior: 'smooth' });
  };

  return (
    <div className="relative w-0 min-w-full">
      {edges.left && (
        <button
          type="button"
          aria-label={t('promptBar.previousVariants')}
          onClick={() => scrollByDirection(-1)}
          className={`absolute inset-y-1 left-0 z-10 flex w-7 cursor-pointer items-center justify-start bg-gradient-to-r ${fade} to-transparent pl-0.5 text-slate-500 hover:text-slate-800 dark:text-slate-300 dark:hover:text-white`}
        >
          <ChevronLeft className="h-3.5 w-3.5" />
        </button>
      )}
      <div
        ref={scrollerRef}
        onScroll={measure}
        className={`flex w-full ${wrap ? 'flex-wrap' : 'flex-nowrap'} items-center gap-1 overflow-x-auto px-2.5 pb-2.5 pt-0.5 [scrollbar-width:none] [&::-webkit-scrollbar]:hidden`}
      >
        {variants.map((variant, index) => {
          const fullLabel = variantLabels[index];
          const dated = datedLabels[index];
          const showDateOnly = Boolean(dated && variantLabels.includes(dated[1])
            && datedLabels.filter(item => item?.[2] === dated[2]).length === 1
            && !variantLabels.includes(dated[2]));
          const chipLabel = compactVariantLabel(
            row,
            seriesTitle,
            variant,
            showDateOnly && dated ? dated[2] : fullLabel,
            showDateOnly,
          );
          return <VariantButton key={variant.variantKey} variant={variant} label={chipLabel} wrap={wrap} matchesSelection={matchesSelection} onSelect={onSelect} />;
        })}
      </div>
      {edges.right && (
        <button
          type="button"
          aria-label={t('promptBar.nextVariants')}
          onClick={() => scrollByDirection(1)}
          className={`absolute inset-y-1 right-0 z-10 flex w-7 cursor-pointer items-center justify-end bg-gradient-to-l ${fade} to-transparent pr-0.5 text-slate-500 hover:text-slate-800 dark:text-slate-300 dark:hover:text-white`}
        >
          <ChevronRight className="h-3.5 w-3.5" />
        </button>
      )}
    </div>
  );
}

function VariantButton({
  variant,
  label,
  wrap,
  matchesSelection,
  onSelect,
}: {
  variant: VariantItem;
  label: string;
  wrap: boolean;
  matchesSelection: (modelId: string) => boolean;
  onSelect: (modelId: string) => void;
}) {
  const activeId = variant.allModelIds.find(matchesSelection);
  const picked = Boolean(activeId);
  const actualId = activeId || variant.primaryModelId;
  const routeLabel = modelRouteLabel(actualId);
  return (
    <button
      type="button"
      aria-pressed={picked}
      data-picked={picked ? 'true' : undefined}
      onClick={(event) => {
        event.stopPropagation();
        onSelect(actualId);
      }}
      className={`flex shrink-0 cursor-pointer items-center rounded-lg border px-2.5 py-1 text-[13px] font-medium ${wrap ? 'max-w-full whitespace-normal [overflow-wrap:anywhere]' : 'whitespace-nowrap'} ${
        picked
          ? 'border-slate-300 bg-white font-semibold text-slate-950 dark:border-white/25 dark:bg-white/20 dark:text-white'
          : 'border-transparent bg-slate-100 text-slate-600 hover:bg-slate-200 dark:bg-white/5 dark:text-slate-300 dark:hover:bg-white/10 dark:hover:text-white'
      }`}
      title={[actualId, routeLabel].filter(Boolean).join(' · ')}
    >
      <span>{label}</span>
    </button>
  );
}
