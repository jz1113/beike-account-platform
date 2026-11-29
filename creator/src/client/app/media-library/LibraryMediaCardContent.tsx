import { useI18n, type TranslationKey, type Translator } from '@client/shared/i18n';
import { formatServiceError } from '@client/shared/i18n/serviceError';
import { memo, useRef, useState } from 'react';
import { ChevronLeft, ChevronRight, Clapperboard, FolderInput, Image as ImageIcon, MountainSnow, Music4, RefreshCw, Trash2, UserRound, Video } from 'lucide-react';
import InlineAudioPlayer from '@client/shared/media/widgets/InlineAudioPlayer';
import { mediaThumbnailUrl, proxyMediaUrl } from '@client/shared/api/apiClient';
import { invalidateGlobalAssetCache } from '@client/shared/api/assetLibraryCache';
import { deleteSalesMaterial, deleteSalesSound } from '@client/features/sales/api/salesMaterials';
import { deleteSalesScript } from '@client/features/sales/api/salesScripts';
import { confirmAction } from '@client/shared/utils/confirmAction';
import { deleteCustomAsset, readMediaFolders } from "@client/features/assets/application/customAssetStore";
import { buildScriptStoryboard, commonStoryboardNotes, rowStoryboardNotes, sectionCaption, storyboardSections } from '@client/features/sales/model/salesScriptStoryboard';
import { replaceLibraryMedia } from './mediaReplacement';
import { classifyActionScript, type LibraryMedia, type LibraryEntry, type MediaSource } from './mediaIndex';
import { canvasLibraryDragType as mediaDragType } from '@client/shared/workspace/canvasWorkspace';

type Rows = ReturnType<typeof buildScriptStoryboard>;

export function SalesStoryboardTable({rows, selected, onSelect}: {rows:Rows; selected?:number; onSelect?:(index:number)=>void}) {
  const { t } = useI18n();
  const common = commonStoryboardNotes(rows);
  const sections = storyboardSections(rows);
  const estimated = rows.filter(row=>row.estimated).length;
  const example = rows.find(row => row.number.endsWith('.2'));
  const timing = estimated === 0 ? '' : t(estimated === rows.length ? 'salesAssets.scriptDetail.allEstimated' : 'salesAssets.scriptDetail.someEstimated');
  return <div className="script-reading">
    {(example || timing) && <p className="script-timing-note">{example && t('salesAssets.scriptDetail.example', {
      number: example.number, shot: example.segments[0].address.shot + 1,
    })}{example && timing && ' '}{timing}</p>}
    {common.length > 0 && <dl className="script-common-notes">{common.map(note=><div key={note.label}>
      <dt>{t('salesAssets.scriptDetail.wholeNote', { label: t(`salesAssets.scriptDetail.notes.${note.label}`) })}</dt><dd>{note.text}</dd>
    </div>)}</dl>}
    <div className="script-table-scroll"><table aria-label={t(onSelect ? 'salesAssets.scriptDetail.table' : 'salesAssets.scriptDetail.staticTable')}>
      <colgroup><col className="script-id-col"/><col className="script-time-col"/><col/><col className="script-camera-col"/></colgroup>
      <thead><tr>{(['number', 'time', 'action', 'camera'] as const).map(id=><th scope="col" key={id}>{t(`salesAssets.scriptDetail.columns.${id}`)}</th>)}</tr></thead>
      {sections.map((section, sectionIndex)=><tbody key={section.rows[0].number}>
        {(section.label || sections.length > 1) && <tr className="script-section-row"><th scope="rowgroup" colSpan={4}>{sectionCaption(section, sectionIndex, t)}</th></tr>}
        {section.rows.map(row=>{
          const i = row.index - 1;
          const notes = rowStoryboardNotes(row,common);
          return <tr key={row.number} className={selected === i ? 'is-current' : undefined} onClick={onSelect && (()=>onSelect(i))}>
            <th scope="row">{onSelect ? <button aria-label={t('salesAssets.scriptDetail.seek', { number: row.number })} aria-pressed={selected === i}
              onClick={event=>{event.stopPropagation();onSelect(i);}}>{row.number}</button> : row.number}</th>
            <td className="script-time"><strong>{t('salesAssets.scriptDetail.seconds', { value: row.duration })}</strong><small>{estimated < rows.length && row.estimated ? '≈ ' : ''}{row.range}</small></td>
            <td><span>{row.action}</span>{notes.length > 0 && <dl className="script-row-notes">{notes.map(note=>
              <div key={note.label}><dt>{t(`salesAssets.scriptDetail.notes.${note.label}`)}</dt><dd>{note.text}</dd></div>)}</dl>}</td>
            <td>{row.camera}</td>
          </tr>;
        })}
      </tbody>)}
    </table></div>
  </div>;
}

const categoryNames = new Map<string, TranslationKey>([
  ['人物', 'assets.libraryFolders.person'], ['场景', 'assets.libraryFolders.scene'], ['声音', 'assets.libraryFolders.sound'],
  ['动作', 'assets.libraryFolders.action'], ['室内', 'assets.libraryFolders.indoor'], ['室外', 'assets.libraryFolders.outdoor'],
  ['深度视频', 'assets.libraryFolders.depthVideo'], ['仅分镜', 'assets.libraryFolders.storyboard'],
  ['细节特写', 'assets.libraryFolders.detail'], ['口播讲解', 'assets.libraryFolders.narration'], ['律动展示', 'assets.libraryFolders.movement'],
]);

export function categoryPathLabel(path: string, t: Translator) {
  const [root, ...folders] = path.split('/');
  const key = categoryNames.get(root);
  return [key ? t(key) : root, ...folders].join(' / ');
}

function MediaReplaceControl({ item, folder, onNotice }: { item: LibraryMedia; folder: string; onNotice: (notice: string) => void }) {
  const { t } = useI18n();
  const input = useRef<HTMLInputElement>(null);
  const selected = useRef<MediaSource | null>(null);
  const locked = useRef(false);
  const [busy, setBusy] = useState(false);
  const choices = (item.sources ?? []).filter(source => source.type !== 'script' && (!folder || source.folder === folder || source.folder.startsWith(folder + '/')));
  if (!choices.length) return null;
  function choose(source: MediaSource) {
    selected.current = source;
    input.current?.click();
  }
  async function replace(file: File) {
    const source = selected.current;
    if (!source || locked.current) return;
    locked.current = true;
    setBusy(true);
    try {
      await replaceLibraryMedia(source, item.kind, item.url, file);
      onNotice(t('assets.production.replaceDone', { name: source.name }));
    } catch (error) {
      onNotice(formatServiceError(error, t, 'assets.production.replaceFailed'));
    } finally {
      locked.current = false;
      setBusy(false);
    }
  }
  return <>
    <input ref={input} type="file" hidden accept={item.kind + '/*'} onChange={event => {
      const file = event.target.files?.[0];
      event.target.value = '';
      if (file) void replace(file);
    }}/>
    {choices.length === 1 ? <button type="button" className="bml-replace-btn" disabled={busy} title={t('assets.production.replaceHint')} aria-label={t('assets.production.replaceName', { name: item.name })}
      onClick={() => choose(choices[0])}><RefreshCw size={13}/><span>{busy ? t('assets.production.replacing') : t('assets.production.replace')}</span></button>
      : <select className="bml-remove-source" aria-label={t('assets.production.replaceSelect')} disabled={busy} value="" onChange={event => {
        const source = choices[Number(event.target.value)];
        if (source) choose(source);
      }}><option value="" disabled>{busy ? t('assets.production.replacing') : t('assets.production.replace')}</option>
        {choices.map((source, index) => <option key={source.type + source.id} value={index}>{source.folder} · {source.name}</option>)}
      </select>}
  </>;
}

export const LibraryMediaCard = memo(function LibraryMediaCard({ item, folder, onNotice, onPreview, onInsert, onDragChange, onMove }: {
  item: LibraryEntry;
  onMove?: () => void;
  folder: string;
  onNotice: (notice: string) => void;
  onPreview: (item: LibraryEntry) => void;
  onInsert?: (item: LibraryMedia) => void;
  onDragChange?: (dragging: boolean) => void;
}) {
  const { t } = useI18n();
  const [selectedUrl, setSelectedUrl] = useState('');
  const [brokenUrls, setBrokenUrls] = useState<Set<string>>(() => new Set());
  const [videoBroken, setVideoBroken] = useState(false);

  const rawViews = item.views ?? [];
  const validViews = rawViews.filter(angle => Boolean(angle.url) && !brokenUrls.has(angle.url));
  const index = Math.max(0, validViews.findIndex(angle => angle.url === selectedUrl));
  const view = validViews[index];
  const sceneFolder = item.folders.find(path => path.startsWith('场景/'));
  const personaFolder = item.folders.some(path => path === '人物' || path.startsWith('人物/')) || item.sources?.some(s => s.type === 'persona');
  const actionFolder = item.kind === 'script' || item.folders.some(path => path === '动作' || path.startsWith('动作/'));
  const multiView = validViews.length > 1;
  const start = Math.floor(index / 4) * 4;

  function step(direction: number) {
    if (!validViews.length) return;
    setSelectedUrl(validViews[(index + direction + validViews.length) % validViews.length].url);
  }

  function markBroken(url: string) {
    if (!url) return;
    setBrokenUrls(prev => {
      if (prev.has(url)) return prev;
      const next = new Set(prev);
      next.add(url);
      return next;
    });
  }

  const current = view && view.url !== item.url
    ? { ...item, url: view.url, name: item.name + ' · ' + t(view.labelKey, view.labelParams), cover: undefined } : item;
  const rawThumbnail = view?.url || item.cover || (item.kind === 'image' ? item.url : '');
  const thumbnail = rawThumbnail && !brokenUrls.has(rawThumbnail) ? rawThumbnail : '';
  const rawPreviewVideo = item.kind === 'script' ? item.record.depthVideoUrl : item.kind === 'video' ? item.url : '';
  const previewVideo = rawPreviewVideo && !videoBroken ? rawPreviewVideo : '';

  const FallbackIcon = personaFolder ? UserRound : sceneFolder ? MountainSnow : actionFolder ? Clapperboard : item.kind === 'audio' ? Music4 : item.kind === 'video' ? Video : ImageIcon;
  const actionMeta = item.kind === 'script' ? classifyActionScript(item.record) : null;
  const categoryTags = actionMeta
    ? [actionMeta.depth, actionMeta.style]
    : ['人物', '场景', '动作'].filter(tag =>
      item.folders.some(path => path === tag || path.startsWith(tag + '/')) ||
      item.sources?.some(source => ({ persona: '人物', scene: '场景', script: '动作', action: '动作', local: '', sound: '' }[source.type]) === tag)
    );
  const kindLabel = t(`assets.${item.kind}`);
  const labelCategory = (name: string) => {
    const key = categoryNames.get(name);
    return key ? t(key) : name;
  };
  const subtitle = actionMeta && item.kind === 'script'
    ? t('assets.production.durationAndShots', { seconds: Math.max(1, Math.round(item.record.script.durationSec)), count: item.record.script.shots.length })
    : sceneFolder === '场景/室外' ? t('assets.production.outdoorScene')
      : sceneFolder === '场景/室内' ? t('assets.production.indoorScene')
        : (item.folders[0]?.split('/').map(labelCategory).join(' / ') || kindLabel);

  return <article className={sceneFolder ? 'bml-scene' : undefined} draggable={!!onDragChange && current.kind !== 'script'} onDragStart={event => {
    if (current.kind === 'script') return;
    event.dataTransfer.effectAllowed = 'copy';
    event.dataTransfer.setData(mediaDragType, JSON.stringify({ name: current.name, kind: current.kind, url: current.url, cover: current.cover }));
    requestAnimationFrame(() => onDragChange?.(true));
  }} onDragEnd={() => onDragChange?.(false)}>
    <div className="bml-card-media">
      <div className="bml-hero">
        <div className="bml-card-actions">
          {onMove && <button type="button" className="bml-action-pill" title={t('assets.production.moveTarget')} aria-label={t('assets.production.moveName', { name: item.name })} onClick={onMove}>
            <FolderInput size={13}/><span>{t('assets.production.move')}</span>
          </button>}
          {current.kind !== 'script' && <MediaReplaceControl item={current} folder={item.classificationMoved ? '' : folder} onNotice={onNotice}/>}
          {item.sources && <MediaDeleteControl sources={item.sources} folder={item.classificationMoved ? '' : folder} onNotice={onNotice}/>}
        </div>
        {current.kind === 'audio' ? (
          <InlineAudioPlayer key={current.url} url={current.url} name={current.name} />
        ) : (
          <button type="button" className="bml-preview" aria-label={t('assets.production.previewName', { name: current.name })} onClick={() => onPreview(current)}>
            {thumbnail ? (
              <img src={mediaThumbnailUrl(thumbnail, 640)} draggable={false} loading="lazy" decoding="async" alt="" onError={() => markBroken(thumbnail)}/>
            ) : previewVideo ? (
              <video src={proxyMediaUrl(previewVideo, { asVideo: true })} preload="metadata" muted playsInline aria-hidden onError={() => setVideoBroken(true)}/>
            ) : (
              <span className="bml-fallback-cover" data-kind={personaFolder ? 'persona' : sceneFolder ? 'scene' : item.kind}>
                <span className="bml-fallback-icon"><FallbackIcon size={26} strokeWidth={1.6}/></span>
                <span className="bml-fallback-label">{categoryTags[0] ? labelCategory(categoryTags[0]) : kindLabel}</span>
              </span>
            )}
          </button>
        )}
        {multiView && <>
          <button type="button" className="bml-angle-step prev" aria-label={t('assets.production.previousView')} onClick={() => step(-1)}><ChevronLeft size={15}/></button>
          <button type="button" className="bml-angle-step next" aria-label={t('assets.production.nextView')} onClick={() => step(1)}><ChevronRight size={15}/></button>
        </>}
      </div>
      {multiView && <div className="bml-angles" role="group" aria-label={t('assets.production.views', { name: item.name })}>
        {validViews.slice(start, start + 4).map(angle => {
          const label = t(angle.labelKey, angle.labelParams);
          return <button type="button" key={angle.url} title={label} aria-label={label}
            aria-pressed={angle.url === view.url} onClick={() => setSelectedUrl(angle.url)}>
            <img src={mediaThumbnailUrl(angle.url, 160)} draggable={false} loading="lazy" decoding="async" alt="" onError={() => markBroken(angle.url)}/>
          </button>;
        })}
      </div>}
    </div>
    <div className="bml-caption">
      <div className="bml-caption-top">
        <strong title={item.name}>{item.name}</strong>
        {current.kind === 'script'
          ? <button type="button" className="bml-insert" onClick={() => onPreview(current)}>{t('assets.production.viewScript')}</button>
          : onInsert && <button type="button" className="bml-insert" onClick={() => onInsert(current)}>{t('assets.useMedia')}</button>}
      </div>
      <div className="bml-meta-row">
        {!!categoryTags.length && <div className="bml-tags">{categoryTags.map(tag => <span key={tag}>{labelCategory(tag)}</span>)}</div>}
        <small title={subtitle}>{subtitle}</small>
      </div>
    </div>
  </article>;
});

export interface FilterDropdownOption {
  value: string;
  label: string;
  count: number;
}

export function MediaDeleteControl({sources, folder, onNotice, onDeleted}: {
  sources:MediaSource[];
  onDeleted?:()=>void;
  folder:string;
  onNotice:(notice:string)=>void;
}) {
  const { t } = useI18n();
  const [busy,setBusy] = useState(false);
  const choices = sources.filter(source => !folder || source.folder === folder || source.folder.startsWith(folder+'/'));
  async function remove(source:MediaSource) {
    if (busy) return;
    setBusy(true);
    try {
      const collection = source.type === 'local' && readMediaFolders().includes(source.folder);
      const description = collection ? t('assets.production.removeFromFolder') :
        source.type === 'local' ? t('assets.production.deleteLocal') :
        source.type === 'scene' ? t('assets.production.deleteScene') : t('assets.production.deleteWorkspace');
      if (!await confirmAction({
        title: t('assets.production.deleteTitle', { name: source.name }),
        description: `${source.folder}\n${description}`,
        deletion: true,
      })) return;
      if (source.type === 'local') {
        if (!deleteCustomAsset(source.id)) throw new Error('本机素材删除失败');
      } else if (source.type === 'script') {
        await deleteSalesScript(source.id);
        invalidateGlobalAssetCache();
      } else if (source.type === 'sound') {
        await deleteSalesSound(source.id);
        invalidateGlobalAssetCache();
      } else {
        await deleteSalesMaterial(source.type,source.id);
      }
      onDeleted?.();
      onNotice(t('assets.production.deleteDone', { name: source.name, folder: source.folder }));
    } catch (error) {
      onNotice(formatServiceError(error, t, 'assets.production.deleteFailed'));
    } finally {
      setBusy(false);
    }
  }
  if (!choices.length) return null;
  if (choices.length === 1) {
    const source = choices[0];
    return <button type="button" className="bml-remove" disabled={busy} title={t('assets.production.deleteName', { name: source.name })} aria-label={t('assets.production.deleteName', { name: source.name })}
      onClick={()=>void remove(source)}><Trash2 size={13}/><span>{t('common.delete')}</span></button>;
  }
  return <select className="bml-remove-source" aria-label={t('assets.production.deleteSelect')} disabled={busy} value=""
    onChange={event=>{const source=choices[Number(event.target.value)]; if(source) void remove(source);}}>
    <option value="" disabled>{t('common.delete')}</option>
    {choices.map((source,index)=><option key={source.type+source.id} value={index}>{source.folder} · {source.name}</option>)}
  </select>;
}
