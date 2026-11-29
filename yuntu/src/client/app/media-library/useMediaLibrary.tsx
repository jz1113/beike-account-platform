import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { useViewVisibility } from '@client/shared/hooks/useSafeTimeout';
import { useModalDialog } from '@client/shared/hooks/useModalDialog';
import { useI18n, type TranslationKey, type Translator } from '@client/shared/i18n';
import { getGlobalAssetLibrary, subscribeAssetInvalidation, type GlobalAssetStore } from '@client/shared/api/assetLibraryCache';
import { uploadStudioFile } from '@client/shared/api/uploadStudioFile';
import { collectCustomMedia, readMediaFolders, mediaFolderKinds } from "@client/features/assets/application/customAssetStore";
import { loadCustomAssets } from '@client/shared/media/customAssetStorage';
import { fetchSalesStudioAssets, type SalesStudioAssetCatalog } from '@client/features/sales/api/salesMaterials';
import { classifyVoiceGroup } from "@client/features/sales/application/salesMaterialCatalog";
import { classifyPersonaGroup } from "@client/features/sales/application/salesActionViews";
import { listSalesScripts, type StoredSalesScript } from '@client/features/sales/api/salesScripts';
import { classifyActionScript, indexLibrary, mediaKind, type LibraryMedia, type LibraryEntry, type ScriptEntry } from './mediaIndex';
import { type FilterDropdownOption } from './LibraryMediaCard';
import { indexMediaFolders, personaFolder } from './mediaFolders';

export const WORKSPACE_CATEGORIES = [
  { id: '人物', labelKey: 'assets.categories.character', addKey: 'assets.categories.addCharacter', accept: 'image/*' },
  { id: '场景', labelKey: 'assets.libraryFolders.scene', addKey: 'assets.categories.addScene', accept: 'image/*' },
  { id: '道具', labelKey: 'assets.libraryFolders.prop', addKey: 'assets.categories.addProp', accept: 'image/*' },
  { id: '声音', labelKey: 'assets.libraryFolders.sound', addKey: 'assets.categories.addVoice', accept: 'audio/*' },
  { id: '动作', labelKey: 'assets.libraryFolders.action', addKey: 'assets.categories.addAction', accept: 'video/*,image/*' },
] as const satisfies readonly { id: string; labelKey: TranslationKey; addKey: TranslationKey; accept: string }[];

const BUILTIN_FOLDER_LABELS = new Map<string, TranslationKey>([
  ['场景', 'assets.libraryFolders.scene'], ['人物', 'assets.libraryFolders.person'],
  ['道具', 'assets.libraryFolders.prop'],
  ['声音', 'assets.libraryFolders.sound'], ['动作', 'assets.libraryFolders.action'],
  ['室内', 'assets.libraryFolders.indoor'], ['室外', 'assets.libraryFolders.outdoor'],
  ['人声', 'assets.libraryFolders.voice'], ['女', 'assets.libraryFolders.female'],
  ['男', 'assets.libraryFolders.male'], ['青年', 'assets.libraryFolders.young'],
  ['中年', 'assets.libraryFolders.middleAged'], ['老年', 'assets.libraryFolders.older'],
  ['儿童', 'assets.libraryFolders.child'], ['深度视频', 'assets.libraryFolders.depthVideo'],
  ['仅分镜', 'assets.libraryFolders.storyboard'], ['律动展示', 'assets.libraryFolders.movement'],
  ['口播讲解', 'assets.libraryFolders.narration'], ['细节特写', 'assets.libraryFolders.detail'],
]);

export function folderLabel(t: Translator, name: string) {
  const key = BUILTIN_FOLDER_LABELS.get(name);
  return key ? t(key) : name;
}

const BUILTIN_SUBFOLDERS = new Set([
  '场景/室内',
  '场景/室外',
  '声音/人声',
  '声音/BGM',
  '人物/女',
  '人物/男',
]);

function matchesLibraryFolder(paths: readonly string[], folder: string) {
  if (!folder) return true;
  if (paths.some(path => path === folder || path.startsWith(folder + '/'))) return true;
  if (folder === '人物') return paths.some(path => path === '角色' || path.startsWith('角色/') || path === '本机资产/角色');
  if (folder === '道具') return paths.some(path => path === '本机资产/商品' || path === '本机资产/文件');
  if (folder === '声音') return paths.some(path => path === '本机资产/音色');
  return false;
}

export type MediaLibraryProps = {
  title?: string;
  onUseReference?: (item: LibraryMedia) => void;
  onInsert?: (item: LibraryMedia) => void;
  onClose?: () => void;
  onDragChange?: (dragging: boolean) => void;
};

export function useMediaLibrary() {
  const { t, locale } = useI18n();
  const assetNameOrder = useMemo(() => new Intl.Collator(locale, { numeric: true, sensitivity: 'base' }), [locale]);
  const active = useViewVisibility();
  const resumed = useRef(false);
  const [local, setLocal] = useState(loadCustomAssets);
  const [savedFolders, setSavedFolders] = useState<string[]>([]);
  const previousSaved = useRef<string[]>([]);
  const [catalog, setCatalog] = useState<SalesStudioAssetCatalog | null>(null);
  const [shared, setShared] = useState<GlobalAssetStore | null>(null);
  const [version, setVersion] = useState(0);
  const [loading, setLoading] = useState(true);
  const [loadErrors, setLoadErrors] = useState<TranslationKey[]>([]);
  const [folderLoadFailed, setFolderLoadFailed] = useState(false);
  const [query, setQuery] = useState('');
  const searchInput = useRef<HTMLInputElement>(null);
  const [folder, setFolder] = useState<string>(WORKSPACE_CATEGORIES[0].id);
  const [scripts, setScripts] = useState<StoredSalesScript[]>([]);
  const [preview, setPreview] = useState<LibraryEntry | null>(null);
  const [previewError, setPreviewError] = useState('');
  const previewRef = useModalDialog(active && Boolean(preview && preview.kind !== 'script'), () => setPreview(null));
  const [notice, setNotice] = useState('');
  const [creatorOpen, setCreatorOpen] = useState(false);
  const [busy, setBusy] = useState(false);
  const [failedImports, setFailedImports] = useState<File[]>([]);
  const importLock = useRef(false);
  const uploadedImports = useRef(new Map<File, string>());
  const files = useRef<HTMLInputElement>(null);
  const directory = useRef<HTMLInputElement>(null);
  useEffect(() => {
    const update = () => {
      setLocal(loadCustomAssets());
      try {
        const saved = readMediaFolders();
        setSavedFolders(saved);
        setFolderLoadFailed(false);
        const previous = previousSaved.current;
        previousSaved.current = saved;
        setFolder(current => (previous.includes(current) && !saved.includes(current)) ? WORKSPACE_CATEGORIES[0].id : current);
      } catch {
        setFolderLoadFailed(true);
      }
    };
    update();
    const storage = (e: StorageEvent) => {
      if (!e.key || e.key === 'beike.custom_assets' || e.key === 'beike.media_folders.v1') update();
    };
    window.addEventListener('beike:custom_assets_updated', update);
    window.addEventListener('storage', storage);
    return () => {
      window.removeEventListener('beike:custom_assets_updated', update);
      window.removeEventListener('storage', storage);
    };
  }, []);
  useEffect(() => {
    if (!active) {
      resumed.current = true;
      return;
    }
    const abort = new AbortController();
    setLoading(true);
    setLoadErrors([]);
    Promise.allSettled([fetchSalesStudioAssets(abort.signal), getGlobalAssetLibrary(version > 0 || resumed.current), listSalesScripts(abort.signal)]).then(([sales, assets, references]) => {
      if (abort.signal.aborted) return;
      if (sales.status === 'fulfilled') setCatalog(sales.value);
      if (assets.status === 'fulfilled') setShared({ ...assets.value });
      if (references.status === 'fulfilled') setScripts(references.value);
      const missing: TranslationKey[] = [];
      if (references.status === 'rejected') missing.push('assets.production.failedActionScripts');
      if (sales.status === 'rejected') missing.push('assets.production.failedWorkspaceAssets');
      if (assets.status === 'rejected' || !assets.value.isLoaded) missing.push('assets.production.failedLibrary');
      setLoadErrors(missing);
      setLoading(false);
    });
    resumed.current = false;
    return () => abort.abort();
  }, [active, version]);
  useEffect(() => subscribeAssetInvalidation(() => setVersion(n => n + 1)), []);
  const items = useMemo(() => indexLibrary(local, catalog, shared, scripts), [local, catalog, shared, scripts]);
  const folders = useMemo(() => indexMediaFolders(items, savedFolders), [items, savedFolders]);
  const root = folder.split('/')[0];
  const activeWorkspaceCategory = WORKSPACE_CATEGORIES.find(cat => cat.id === root);
  const [personaAge, setPersonaAge] = useState('');
  const [voiceGender, setVoiceGender] = useState('');
  const [voiceAge, setVoiceAge] = useState('');
  const [actionDepth, setActionDepth] = useState('');
  const [actionStyle, setActionStyle] = useState('');
  const voiceDemographics = useMemo(() => {
    const byId = new Map<string, { gender: string; age: string }>();
    const byUrl = new Map<string, { gender: string; age: string }>();
    for (const v of catalog?.voices ?? []) {
      const [, gender = '女', age = '青年'] = personaFolder(classifyVoiceGroup(v)).split('/');
      byId.set(v.id, { gender, age });
      if (v.sampleAudioUrl) byUrl.set(v.sampleAudioUrl, { gender, age });
    }
    return (item: LibraryEntry) => {
      for (const source of item.sources ?? []) {
        if (source.type === 'sound' && byId.has(source.id)) return byId.get(source.id)!;
      }
      if (byUrl.has(item.url)) return byUrl.get(item.url)!;
      const explicitGender = item.keywords.includes('男') ? '男' : item.keywords.includes('女') ? '女' : '';
      const explicitAge = ['青年', '中年', '老年', '儿童'].find(a => item.keywords.includes(a)) ?? '';
      if (explicitGender && explicitAge) return { gender: explicitGender, age: explicitAge };
      const [, gender = '女', age = '青年'] = personaFolder(
        classifyPersonaGroup({ name: item.name, description: item.keywords.join(' '), tags: item.keywords.join(',') }),
      ).split('/');
      return { gender: explicitGender || gender, age: explicitAge || age };
    };
  }, [catalog]);
  const selectedKind = mediaFolderKinds[root] || 'all';
  const term = query.trim().toLocaleLowerCase();
  const visible = useMemo(() => items.filter(item => (selectedKind === 'all' || selectedKind === item.kind)
    && matchesLibraryFolder(item.folders, folder)
    && (root !== '人物' || !personaAge || item.folders.some(path => path.startsWith('人物/') && path.split('/')[2] === personaAge))
    && (folder !== '声音/人声' || !voiceGender || voiceDemographics(item).gender === voiceGender)
    && (folder !== '声音/人声' || !voiceAge || voiceDemographics(item).age === voiceAge)
    && (root !== '动作' || !actionDepth || (item.kind === 'script' && classifyActionScript(item.record).depth === actionDepth))
    && (root !== '动作' || !actionStyle || (item.kind === 'script' && classifyActionScript(item.record).style === actionStyle))
    && (!term || [item.name, ...item.keywords, ...item.folders].join(' ').toLocaleLowerCase().includes(term))
  ).sort((a, b) => assetNameOrder.compare(a.name, b.name)), [items, selectedKind, folder, root, personaAge, voiceGender, voiceAge, actionDepth, actionStyle, voiceDemographics, term, assetNameOrder]);
  const filterOptions = useMemo((): FilterDropdownOption[] => {
    if (!root || root === '动作') return [];
    if (root === '人物') {
      const genderFolders = ['人物/女', '人物/男'];
      return genderFolders.map(path => {
        const node = folders.find(item => item.path === path);
        return { value: path, label: folderLabel(t, path.slice('人物/'.length)), count: node?.count ?? 0 };
      });
    }
    const children = folders.filter(
      node => node.path.startsWith(root + '/') && (node.count > 0 || node.path === folder || BUILTIN_SUBFOLDERS.has(node.path)),
    );
    if (!children.length) return [];
    return children.map(node => {
      const subName = node.path.slice(root.length + 1).replaceAll('/', ' / ');
      return { value: node.path, label: BUILTIN_SUBFOLDERS.has(node.path) ? folderLabel(t, subName) : subName, count: node.count };
    });
  }, [folders, root, folder, t]);
  const personaAgeOptions = useMemo((): FilterDropdownOption[] => {
    if (root !== '人物') return [];
    const genderPrefix = folder === '人物/女' || folder === '人物/男' ? folder + '/' : '人物/';
    const baseItems = items.filter(item => item.folders.some(path => path === folder || path.startsWith(genderPrefix)));
    const ageCounts = new Map<string, number>();
    for (const age of ['青年', '中年', '老年', '儿童']) ageCounts.set(age, 0);
    for (const item of baseItems) {
      const matchedAges = new Set<string>();
      for (const path of item.folders) {
        if (path.startsWith(genderPrefix)) {
          const parts = path.split('/');
          if (parts[2]) matchedAges.add(parts[2]);
        }
      }
      for (const age of matchedAges) ageCounts.set(age, (ageCounts.get(age) ?? 0) + 1);
    }
    return [...ageCounts.entries()].map(([age, count]) => ({ value: age, label: age, count }));
  }, [root, folder, items]);
  const voiceGenderOptions = useMemo((): FilterDropdownOption[] => {
    if (folder !== '声音/人声') return [];
    const voiceItems = items.filter(item => item.folders.includes('声音/人声'));
    const counts = { 女: 0, 男: 0 };
    for (const item of voiceItems) {
      const { gender } = voiceDemographics(item);
      if (gender === '女' || gender === '男') counts[gender] += 1;
    }
    return [
      { value: '女', label: '女', count: counts.女 },
      { value: '男', label: '男', count: counts.男 },
    ];
  }, [folder, items, voiceDemographics]);
  const voiceAgeOptions = useMemo((): FilterDropdownOption[] => {
    if (folder !== '声音/人声') return [];
    const voiceItems = items.filter(
      item => item.folders.includes('声音/人声') && (!voiceGender || voiceDemographics(item).gender === voiceGender),
    );
    const ageCounts = new Map<string, number>();
    for (const age of ['青年', '中年', '老年', '儿童']) ageCounts.set(age, 0);
    for (const item of voiceItems) {
      const { age } = voiceDemographics(item);
      if (ageCounts.has(age)) ageCounts.set(age, (ageCounts.get(age) ?? 0) + 1);
    }
    return [...ageCounts.entries()].map(([age, count]) => ({ value: age, label: age, count }));
  }, [folder, items, voiceGender, voiceDemographics]);
  const actionDepthOptions = useMemo((): FilterDropdownOption[] => {
    if (root !== '动作') return [];
    const actionItems = items.filter(
      (item): item is ScriptEntry =>
        item.kind === 'script' &&
        item.folders.some(p => p === '动作' || p.startsWith('动作/')) &&
        (!actionStyle || classifyActionScript(item.record).style === actionStyle),
    );
    const counts = { 深度视频: 0, 仅分镜: 0 };
    for (const item of actionItems) {
      const { depth } = classifyActionScript(item.record);
      counts[depth] += 1;
    }
    return [
      { value: '深度视频', label: '深度视频', count: counts.深度视频 },
      { value: '仅分镜', label: '仅分镜', count: counts.仅分镜 },
    ];
  }, [root, items, actionStyle]);
  const actionStyleOptions = useMemo((): FilterDropdownOption[] => {
    if (root !== '动作') return [];
    const actionItems = items.filter(
      (item): item is ScriptEntry =>
        item.kind === 'script' &&
        item.folders.some(p => p === '动作' || p.startsWith('动作/')) &&
        (!actionDepth || classifyActionScript(item.record).depth === actionDepth),
    );
    const counts = { 律动展示: 0, 口播讲解: 0, 细节特写: 0 };
    for (const item of actionItems) {
      const { style } = classifyActionScript(item.record);
      counts[style] += 1;
    }
    return [
      { value: '律动展示', label: '律动展示', count: counts.律动展示 },
      { value: '口播讲解', label: '口播讲解', count: counts.口播讲解 },
      { value: '细节特写', label: '细节特写', count: counts.细节特写 },
    ];
  }, [root, items, actionDepth]);
  async function importFiles(list: File[]) {
    if (importLock.current || !list.length) return;
    importLock.current = true;
    setBusy(true);
    let added = 0, skipped = 0, skippedVideos = 0;
    let lastTargetFolder = folder;
    const failed: File[] = [], errors: string[] = [];
    const paths = new Set(list.map(file => file.webkitRelativePath || file.name));
    failedImports.forEach(file => {
      if (!list.includes(file) && paths.has(file.webkitRelativePath || file.name)) uploadedImports.current.delete(file);
    });
    for (const file of list) {
      const type = mediaKind(file.type) || mediaKind(file.name);
      if (type === 'video' && root !== '动作') { skippedVideos++; continue; }
      if (!type) { skipped++; continue; }
      try {
        const url = uploadedImports.current.get(file) || await uploadStudioFile(file, 'canvas-library');
        uploadedImports.current.set(file, url);
        let targetFolder = '场景/室内';
        let tags: string[] | undefined;
        if (root === '动作') {
          targetFolder = '动作';
        } else if (root === '道具') {
          targetFolder = '道具';
        } else if (type === 'audio' || root === '声音') {
          targetFolder = folder === '声音/BGM' ? '声音/BGM' : '声音/人声';
          tags = targetFolder === '声音/BGM' ? ['BGM'] : [voiceGender || '女', voiceAge || '青年'];
        } else if (root === '人物') {
          const g = folder.split('/')[1] === '男' ? '男' : '女';
          const a = personaAge || '青年';
          targetFolder = `人物/${g}/${a}`;
          tags = [g, a];
        } else {
          targetFolder = folder === '场景/室外' ? '场景/室外' : '场景/室内';
        }
        await collectCustomMedia(file.name, url, type, targetFolder, false, tags);
        lastTargetFolder = targetFolder.startsWith('人物/') ? targetFolder.split('/').slice(0, 2).join('/') : targetFolder;
        uploadedImports.current.delete(file);
        added++;
      } catch (error) {
        failed.push(file);
        errors.push(file.name + '：' + (error instanceof Error ? error.message : '上传或保存失败'));
      }
    }
    setFailedImports(previous => [...previous.filter(file => !paths.has(file.webkitRelativePath || file.name)), ...failed]);
    setNotice([
      added ? `已导入 ${added} 项素材` : '',
      skippedVideos ? '当前分类仅支持导入图片或音频素材' : '',
      skipped ? `已跳过 ${skipped} 个非媒体文件` : '',
      failed.length ? `${failed.length} 项上传或保存失败。${errors.slice(0, 3).join('；')}` : '',
    ].filter(Boolean).join('。'));
    if (added) { setFolder(lastTargetFolder); setQuery(''); }
    importLock.current = false;
    setBusy(false);
  }
  const openPreview = useCallback((item: LibraryEntry) => {
    setPreviewError('');
    setPreview(item);
  }, []);

  return {
    preview, scripts, setPreview, folder, savedFolders, setFolder,
    setQuery, setNotice, searchInput, t, query, setPersonaAge,
    setVoiceGender, setVoiceAge, setActionDepth, setActionStyle, filterOptions, root,
    personaAgeOptions, personaAge, voiceGenderOptions, voiceGender, voiceAgeOptions, voiceAge, actionDepthOptions,
    actionDepth, actionStyleOptions, actionStyle, term, busy, setCreatorOpen, activeWorkspaceCategory,
    files, importFiles, directory, loading,
    refresh: () => { setLocal(loadCustomAssets()); setVersion(n => n + 1); }, folders,
    visible, notice, loadErrors, folderLoadFailed, failedImports, items,
    selectedKind, openPreview, previewRef, setPreviewError, previewError,
    creatorOpen,
  };
}
