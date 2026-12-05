import {
  CheckOutlined,
  CloseOutlined,
  CopyOutlined,
  DeleteOutlined,
  DownOutlined,
  ExperimentOutlined,
  LinkOutlined,
  LoadingOutlined,
  PictureOutlined,
  PlusOutlined,
  ReloadOutlined,
  RobotOutlined,
  SearchOutlined,
  StarFilled,
  StarOutlined,
  ThunderboltOutlined,
  UpOutlined,
} from '@ant-design/icons';
import { useQueryClient } from '@tanstack/react-query';
import { history, useAccess } from '@umijs/max';
import {
  App,
  Button,
  Col,
  Flex,
  Image,
  Input,
  Modal,
  Popconfirm,
  Radio,
  Row,
  Segmented,
  Select,
  Space,
  Tag,
  Tooltip,
  Typography,
  theme,
} from 'antd';
import React, {
  useCallback,
  useEffect,
  useMemo,
  useRef,
  useState,
} from 'react';
import { buildJdImageUrl, jdApi } from '@/services/manage/jd';
import type {
  JdContentItem,
  JdFilteredImageEntry,
  JdMediaFile,
  JdSkuPoolItem,
  JdVisualAssetItem,
} from '@/services/manage/types';
import { JdGraphicPromptWorkspaceCard } from './JdGraphicPromptWorkspaceCard';
import {
  JdGraphicRejectModal,
  type JdGraphicRejectConfirmPayload,
} from './JdGraphicRejectModal';
import { JdOutfitSelectionGallery } from './JdOutfitSelectionGallery';
import { JdPromptPreviewModal } from './JdPromptPreviewModal';
import {
  buildJdThumbImageUrl,
  JD_IMAGE_FALLBACK_DATA_URI,
  JdGridPreviewImage,
  JdImagePreviewGroup,
} from './JdSafeImage';
import { JdSeedPostCopyCard } from './JdSeedPostCopyCard';
import { JdSkuVisualRecipeCard } from './JdSkuVisualRecipeCard';
import { JdVisualAssetLibraryDrawer } from './JdVisualAssetLibraryDrawer';
import { buildCleanJdSpecRows } from './jdSkuSpecCleaner';

const { Text } = Typography;

const PLACEHOLDER_SLOTS = ['slot-1', 'slot-2', 'slot-3', 'slot-4'] as const;

interface FinishedImageItem {
  key: string;
  url: string;
  mediaFile?: JdMediaFile;
}

export interface JdSalvageResolvedPayload {
  action: 'salvaged' | 'abandoned';
  skuId: number;
  keptCount?: number;
  item?: JdSkuPoolItem;
}

export interface JdGraphicSplitViewProps {
  sku?: JdSkuPoolItem | null;
  /** 指定要展示的稿件（审核页传入当前待审稿件并隐藏多成品切换） */
  forcedPost?: JdContentItem | null;
  /** 当 sku 尚未建档时，用于左栏兜底展示商品名、SKU 与类目 */
  fallbackItem?: Partial<JdContentItem> | null;
  /** 顶栏右侧扩展操作区（与左侧返回列表按钮同行） */
  headerExtra?: React.ReactNode;
  /** 视口右下角固定操作区（如审核页面的通过/驳回按钮） */
  footerExtra?: React.ReactNode;
  /** 允许在详情页左栏对采集图执行 AI 筛图、人工剔除/恢复与设主图（审核页不开启） */
  editableImages?: boolean;
  /** 外部切换下一条 SKU 过程中置为 true，防止重复点击提交 */
  transitioning?: boolean;
  onSkuChange?: (next?: JdSkuPoolItem) => void;
  onSelectPost?: (post: JdContentItem) => void;
  onSalvageResolved?: (
    payload: JdSalvageResolvedPayload,
  ) => void | Promise<void>;
  onBack?: () => void;
}

export interface JdPartitionedImages {
  kept: JdFilteredImageEntry[];
  rejected: JdFilteredImageEntry[];
  filterStatus: string;
  filterModel?: string;
  summary?: string;
}

/**
 * 拆分当前 SKU 的「保留图」与「已剔除图」（无 imageFilter 时保持 SKU 图优先 + 主图去重）。
 */
export function partitionCollectedImages(
  sku?: JdSkuPoolItem | null,
): JdPartitionedImages {
  if (!sku) {
    return { kept: [], rejected: [], filterStatus: 'none' };
  }
  const allEntries: JdFilteredImageEntry[] = [];
  const seen = new Set<string>();
  const pushRaw = (raw?: string, source?: 'sku' | 'main') => {
    const trimmed = (raw || '').trim();
    if (!trimmed || seen.has(trimmed)) return;
    seen.add(trimmed);
    allEntries.push({
      url: trimmed,
      status: 'kept',
      role: allEntries.length === 0 ? 'primary' : 'detail',
      source,
    });
  };
  for (const url of sku.skuImages || []) pushRaw(url, 'sku');
  for (const url of sku.mainImages || []) pushRaw(url, 'main');
  if (allEntries.length === 0 && sku.coverUrl) pushRaw(sku.coverUrl, 'main');

  const filter = sku.imageFilter;
  if (!filter?.entries || filter.entries.length === 0) {
    const coverTrimmed = (sku.coverUrl || '').trim();
    if (coverTrimmed && allEntries.length > 1) {
      const coverIdx = allEntries.findIndex((e) => e.url === coverTrimmed);
      if (coverIdx > 0) {
        const [picked] = allEntries.splice(coverIdx, 1);
        allEntries.unshift(picked);
      }
    }
    const normalized = allEntries.map((e, idx) => ({
      ...e,
      role: idx === 0 ? 'primary' : 'detail',
    }));
    return {
      kept: normalized,
      rejected: [],
      filterStatus: filter?.status || 'none',
      filterModel: filter?.model,
      summary: filter?.summary,
    };
  }

  const entryMap = new Map<string, JdFilteredImageEntry>();
  for (const e of filter.entries) {
    const u = (e.url || '').trim();
    if (u && !entryMap.has(u)) {
      entryMap.set(u, { ...e, url: u });
    }
  }

  const keptPrimary: JdFilteredImageEntry[] = [];
  const keptRest: JdFilteredImageEntry[] = [];
  const rejected: JdFilteredImageEntry[] = [];
  const handled = new Set<string>();

  for (const e of filter.entries) {
    const u = (e.url || '').trim();
    if (!u || handled.has(u)) continue;
    handled.add(u);
    if (e.status === 'rejected') {
      rejected.push({ ...e, url: u, status: 'rejected' });
    } else if (e.role === 'primary') {
      keptPrimary.push({ ...e, url: u, status: 'kept' });
    } else {
      keptRest.push({ ...e, url: u, status: 'kept' });
    }
  }

  // 兜底补入尚未进 filter.entries 的新图片
  for (const raw of allEntries) {
    if (!handled.has(raw.url)) {
      keptRest.push({ ...raw, status: 'kept', role: 'detail' });
    }
  }

  const kept = [...keptPrimary, ...keptRest];
  if (kept.length === 0 && allEntries.length > 0) {
    kept.push(allEntries[0]);
  }

  return {
    kept,
    rejected,
    filterStatus: filter.status || 'none',
    filterModel: filter.model,
    summary: filter.summary,
  };
}

export interface JdRecipeSkipState {
  key: string;
  skipped: boolean;
  reason?: string;
}

/**
 * 配方卡 SKIPPED 状态归约：当 key/skipped/reason 值完全一致时直接返回原对象引用，避免无效 state 更新。
 */
export function reduceRecipeSkipState(
  prev: JdRecipeSkipState | null,
  key: string,
  skipped: boolean,
  reason?: string,
): JdRecipeSkipState | null {
  if (!key) return prev;
  if (
    prev &&
    prev.key === key &&
    prev.skipped === skipped &&
    prev.reason === reason
  ) {
    return prev;
  }
  return { key, skipped, reason };
}

/**
 * 提取单篇成品的图片列表：保留 mediaFiles 原始图片顺序，无 mediaFiles 时回退 coverUrl。
 */
export function extractFinishedImages(
  post?: JdContentItem | null,
): FinishedImageItem[] {
  if (!post) return [];
  const imageMedia = (post.mediaFiles || []).filter(
    (mf) => mf.url && (!mf.mimeType || mf.mimeType.startsWith('image/')),
  );
  if (imageMedia.length > 0) {
    return imageMedia.map((mf, idx) => ({
      key: `${post.id}-${mf.storedName || mf.name || idx}-${idx}`,
      url: buildJdImageUrl(mf.url),
      mediaFile: mf,
    }));
  }
  if (post.coverUrl) {
    return [
      {
        key: `${post.id}-cover`,
        url: buildJdImageUrl(post.coverUrl),
      },
    ];
  }
  return [];
}

function cleanMultiviewSummary(summary?: string, title?: string): string {
  const s = (summary || '').trim();
  if (!s) return '';
  const stripLeadingPunct = (val: string) =>
    val.replace(/^[；;，,：:\s·\-—]+/, '').trim();
  const t = (title || '').trim();
  if (t && s.startsWith(t)) {
    const rest = stripLeadingPunct(s.slice(t.length));
    if (rest) return rest;
  }
  const colonIdx = s.search(/[：:]/);
  if (colonIdx > 12) {
    const rest = stripLeadingPunct(s.slice(colonIdx + 1));
    if (rest) return rest;
  }
  return stripLeadingPunct(s);
}

function cleanFilterSummaryText(summary?: string): string {
  const s = (summary || '').trim();
  if (!s) return '';
  return s
    .replace(
      /\s*[·•]\s*(glm|gpt|gemini|claude|qwen|doubao|deepseek|minimax)[\w.\-/:]*$/i,
      '',
    )
    .trim();
}

/**
 * 京东图文极简左右分栏视图（详情查看与极简审核共用）。
 */
export const JdGraphicSplitView: React.FC<JdGraphicSplitViewProps> = ({
  sku,
  forcedPost,
  fallbackItem,
  headerExtra,
  footerExtra,
  editableImages,
  transitioning,
  onSkuChange,
  onSelectPost,
  onSalvageResolved,
  onBack,
}) => {
  const { token } = theme.useToken();
  const { message, modal } = App.useApp();
  const access = useAccess();
  const queryClient = useQueryClient();
  const [specSearch, setSpecSearch] = useState('');
  const [specExpanded, setSpecExpanded] = useState(false);
  const [activePostIdx, setActivePostIdx] = useState(0);
  const [rightViewMode, setRightViewMode] = useState<'single' | 'gallery'>(
    'single',
  );
  const [galleryAuditingId, setGalleryAuditingId] = useState<number | null>(
    null,
  );
  const [filtering, setFiltering] = useState(false);
  const [savingFilter, setSavingFilter] = useState(false);
  const [generatingMultiview, setGeneratingMultiview] = useState(false);
  const [generatingPost, setGeneratingPost] = useState(false);
  const [deletingMediaKey, setDeletingMediaKey] = useState('');
  const [deletePanelModal, setDeletePanelModal] = useState<{
    target: FinishedImageItem;
    panelIndex: number;
    loading: boolean;
    poseUid: string;
    poseAsset: JdVisualAssetItem | null;
    disposition: 'keep' | 'needs_adjust' | 'delete_asset';
    adjustNote: string;
  } | null>(null);
  const [auditingPost, setAuditingPost] = useState(false);
  const [rejectModalOpen, setRejectModalOpen] = useState(false);
  const [selectedSlot, setSelectedSlot] = useState<number>(1);
  const [postGenMode, setPostGenMode] = useState<'single' | 'grid'>(() => {
    try {
      if (
        typeof window !== 'undefined' &&
        window.localStorage?.getItem('jd_graphic_post_gen_mode_v2') === 'single'
      ) {
        return 'single';
      }
    } catch {
      // 忽略本地存储读取异常
    }
    return 'grid';
  });
  const handlePostGenModeChange = (nextMode: 'single' | 'grid') => {
    setPostGenMode(nextMode);
    try {
      if (typeof window !== 'undefined') {
        window.localStorage?.setItem('jd_graphic_post_gen_mode_v2', nextMode);
      }
    } catch {
      // 忽略本地存储写入异常
    }
  };
  const [envMode, setEnvMode] = useState<'multi_angle' | 'single'>(
    'multi_angle',
  );
  const [recipeSkipState, setRecipeSkipState] =
    useState<JdRecipeSkipState | null>(null);
  const [orchestratedKeys, setOrchestratedKeys] = useState<
    Record<string, boolean>
  >({});
  const [promptPreviewOpen, setPromptPreviewOpen] = useState(false);
  const [assetDrawerState, setAssetDrawerState] = useState<{
    open: boolean;
    kind?: string;
  }>({ open: false });
  const [salvageSelectedUrls, setSalvageSelectedUrls] = useState<string[]>([]);
  const [salvagePrimaryUrl, setSalvagePrimaryUrl] = useState<string>('');
  const [uploadingSalvage, setUploadingSalvage] = useState(false);
  const [deletingSalvageSku, setDeletingSalvageSku] = useState(false);
  const [salvageDragActive, setSalvageDragActive] = useState(false);
  const uploadInputRef = useRef<HTMLInputElement | null>(null);
  const pendingPostSwitchRef = useRef<{ id?: number; slot?: number } | null>(
    null,
  );

  const skuKey = sku?.id || fallbackItem?.skuId || '';
  const partitioned = useMemo(() => partitionCollectedImages(sku), [sku]);
  const isSalvageMode = Boolean(
    editableImages && sku?.id && partitioned.filterStatus === 'manual_salvage',
  );
  const salvageBusy =
    savingFilter ||
    uploadingSalvage ||
    deletingSalvageSku ||
    Boolean(transitioning);
  const hasDraggedFiles = (ev: React.DragEvent) =>
    Array.from(ev.dataTransfer?.types || []).includes('Files');

  useEffect(() => {
    setSpecSearch('');
    setSpecExpanded(false);
    setActivePostIdx(0);
    setRightViewMode('single');
  }, [skuKey]);

  useEffect(() => {
    setSalvageSelectedUrls([]);
    setSalvagePrimaryUrl('');
    setSalvageDragActive(false);
  }, [skuKey, partitioned.filterStatus]);

  const collectedImages = useMemo(
    () => partitioned.kept.map((e) => e.url),
    [partitioned.kept],
  );
  const totalRawImages = collectedImages.length;

  const handleRunAiFilter = async () => {
    if (!sku?.id) return;
    setFiltering(true);
    try {
      const res = await jdApi.filterJdSkuImages(sku.id, {
        mode: 'ai',
      });
      if (res.salvaged || res.status === 'manual_salvage') {
        message.warning(
          `AI 未找到符合当前 SKU 的图片，已保留全部原图转入人工回捞池（${res.model || '项目锁定模型'}）`,
        );
      } else {
        message.success(
          `AI 筛图完成（${res.model || '项目锁定模型'}）：保留 ${res.keptCount} 张，已从数据库删除 ${res.rejectedCount} 张不符图`,
        );
      }
      onSkuChange?.(res.item || res.detail?.item);
    } catch (e: unknown) {
      message.error(e instanceof Error ? e.message : 'AI 筛图失败');
    } finally {
      setFiltering(false);
    }
  };

  const commitEntries = async (
    nextEntries: JdFilteredImageEntry[],
    successMsg: string,
  ) => {
    if (!sku?.id) return;
    setSavingFilter(true);
    try {
      const detail = await jdApi.updateJdSkuImageFilter(sku.id, {
        entries: nextEntries,
      });
      message.success(successMsg);
      onSkuChange?.(detail?.item);
    } catch (e: unknown) {
      message.error(e instanceof Error ? e.message : '更新图片状态失败');
    } finally {
      setSavingFilter(false);
    }
  };

  const handleRejectImage = (targetUrl: string) => {
    if (partitioned.kept.length <= 1) {
      message.warning('至少需要保留 1 张商品图');
      return;
    }
    const nextKept = partitioned.kept
      .filter((e) => e.url !== targetUrl)
      .map((e, idx) => ({
        ...e,
        status: 'kept' as const,
        role:
          idx === 0 ? 'primary' : e.role === 'primary' ? 'primary' : 'detail',
      }));
    if (nextKept.length > 0 && !nextKept.some((e) => e.role === 'primary')) {
      nextKept[0].role = 'primary';
    }
    const targetEntry = partitioned.kept.find((e) => e.url === targetUrl);
    void commitEntries(
      [
        ...nextKept,
        {
          ...(targetEntry || { url: targetUrl }),
          url: targetUrl,
          status: 'rejected',
          role: '',
          reason: '人工手动删除',
        },
      ],
      '已从数据库删除该图片',
    );
  };

  const handleSetPrimaryImage = (targetUrl: string) => {
    const nextKept = partitioned.kept.map((e) => ({
      ...e,
      status: 'kept' as const,
      role: e.url === targetUrl ? 'primary' : 'detail',
    }));
    void commitEntries(nextKept, '已设为本 SKU 主图');
  };

  const toggleSalvageSelect = (url: string) => {
    setSalvageSelectedUrls((prev) => {
      if (prev.includes(url)) {
        const next = prev.filter((u) => u !== url);
        if (salvagePrimaryUrl === url) {
          setSalvagePrimaryUrl(next[0] || '');
        }
        return next;
      }
      const next = [...prev, url];
      if (!salvagePrimaryUrl) {
        setSalvagePrimaryUrl(url);
      }
      return next;
    });
  };

  const handleConfirmSalvage = async () => {
    if (!sku?.id) return;
    if (salvageSelectedUrls.length === 0) {
      message.warning('请先勾选至少 1 张属于当前 SKU 的图片（或上传实拍图）');
      return;
    }
    const selectedSet = new Set(salvageSelectedUrls);
    const effectivePrimary = selectedSet.has(salvagePrimaryUrl)
      ? salvagePrimaryUrl
      : salvageSelectedUrls[0];
    const entries: JdFilteredImageEntry[] = partitioned.kept.map((e) => {
      if (selectedSet.has(e.url)) {
        return {
          ...e,
          status: 'kept' as const,
          role: e.url === effectivePrimary ? 'primary' : 'detail',
        };
      }
      return {
        ...e,
        status: 'rejected' as const,
        role: '',
        reason: '人工回捞剔除',
      };
    });
    setSavingFilter(true);
    try {
      const detail = await jdApi.updateJdSkuImageFilter(sku.id, {
        entries,
      });
      if (onSalvageResolved) {
        await onSalvageResolved({
          action: 'salvaged',
          skuId: sku.id,
          keptCount: salvageSelectedUrls.length,
          item: detail?.item,
        });
      } else {
        message.success(
          `回捞成功：已保留 ${salvageSelectedUrls.length} 张可用图并移入制作池`,
        );
        onSkuChange?.(detail?.item);
      }
    } catch (e: unknown) {
      message.error(e instanceof Error ? e.message : '更新图片状态失败');
    } finally {
      setSavingFilter(false);
    }
  };

  const handleUploadSalvageRefImages = async (
    files: FileList | File[] | null,
  ) => {
    if (!files || files.length === 0 || !sku?.id) return;
    const rawFiles = Array.from(files);
    const validFiles = rawFiles.filter(
      (f) =>
        /\.(jpe?g|png|webp|gif)$/i.test(f.name) ||
        ['image/jpeg', 'image/png', 'image/webp', 'image/gif'].includes(
          (f.type || '').toLowerCase(),
        ),
    );
    if (validFiles.length === 0) {
      message.warning('仅支持上传 JPG / PNG / WEBP / GIF 格式图片');
      if (uploadInputRef.current) {
        uploadInputRef.current.value = '';
      }
      return;
    }
    setUploadingSalvage(true);
    try {
      const res = await jdApi.uploadJdSkuRefImages(sku.id, validFiles);
      if (res?.detail?.item) {
        onSkuChange?.(res.detail.item);
      }
      const uploaded = res?.uploaded || [];
      if (uploaded.length > 0) {
        setSalvageSelectedUrls((prev) =>
          Array.from(new Set([...prev, ...uploaded])),
        );
        setSalvagePrimaryUrl((prev) => prev || uploaded[0]);
        message.success(
          `已补充上传 ${uploaded.length} 张参考图并自动勾选，确认无误后点击右下角「确认回捞入制作池」`,
        );
      }
    } catch (e: unknown) {
      message.error(e instanceof Error ? e.message : '补充上传参考图失败');
    } finally {
      setUploadingSalvage(false);
      if (uploadInputRef.current) {
        uploadInputRef.current.value = '';
      }
    }
  };

  const handleAbandonSalvageSku = () => {
    if (!sku?.id) return;
    const targetSkuId = sku.id;
    modal.confirm({
      centered: true,
      title: '确认彻底放弃并删除该 SKU？',
      content: '确认现有图片均不符合当前 SKU 规格，删除后将从数据库永久移除。',
      okText: '确认放弃删除',
      okButtonProps: { danger: true },
      onOk: async () => {
        setDeletingSalvageSku(true);
        try {
          await jdApi.deleteJdSku(targetSkuId);
          if (onSalvageResolved) {
            await onSalvageResolved({
              action: 'abandoned',
              skuId: targetSkuId,
            });
          } else {
            message.success('已放弃并删除该 SKU');
            if (onBack) {
              onBack();
            } else {
              history.push('/jd/graphic?tab=salvage');
            }
          }
        } catch (e: unknown) {
          message.error(e instanceof Error ? e.message : '删除 SKU 失败');
        } finally {
          setDeletingSalvageSku(false);
        }
      },
    });
  };

  const cleanedSpecs = useMemo(
    () =>
      buildCleanJdSpecRows(sku?.props, {
        brand: sku?.brand,
        skuId: sku?.skuId || fallbackItem?.skuId,
        catL1: sku?.catL1 || fallbackItem?.catL1,
        catL2: sku?.catL2 || fallbackItem?.catL2,
        catL3: sku?.catL3 || fallbackItem?.catL3 || fallbackItem?.category,
      }),
    [
      sku?.props,
      sku?.brand,
      sku?.skuId,
      sku?.catL1,
      sku?.catL2,
      sku?.catL3,
      fallbackItem?.skuId,
      fallbackItem?.catL1,
      fallbackItem?.catL2,
      fallbackItem?.catL3,
      fallbackItem?.category,
    ],
  );

  const specRows = useMemo(() => {
    const kw = specSearch.trim().toLowerCase();
    if (!kw) return cleanedSpecs.rows;
    return cleanedSpecs.rows.filter(
      (item) =>
        item.key.toLowerCase().includes(kw) ||
        item.value.toLowerCase().includes(kw),
    );
  }, [cleanedSpecs.rows, specSearch]);

  const visibleSpecRows = useMemo(() => {
    if (specExpanded || specSearch.trim()) return specRows;
    return specRows.slice(0, 4);
  }, [specRows, specExpanded, specSearch]);

  const sortedPosts = useMemo(() => {
    const items = [...(sku?.items || [])];
    items.sort((a, b) => (a.slotIndex || 99) - (b.slotIndex || 99));
    return items;
  }, [sku?.items]);

  const maxSlots = Math.min(5, Math.max(1, sku?.maxCount || 1));
  const occupiedSlotMap = useMemo(() => {
    const map = new Map<number, JdContentItem>();
    for (const item of sortedPosts) {
      if (item.slotIndex && item.slotIndex >= 1 && item.slotIndex <= 5) {
        map.set(item.slotIndex, item);
      }
    }
    return map;
  }, [sortedPosts]);

  useEffect(() => {
    let nextSlot = 1;
    for (let s = 1; s <= maxSlots; s += 1) {
      if (!occupiedSlotMap.has(s)) {
        nextSlot = s;
        break;
      }
    }
    setSelectedSlot(nextSlot);
  }, [skuKey, maxSlots, occupiedSlotMap]);

  useEffect(() => {
    const pending = pendingPostSwitchRef.current;
    if (!pending) return;
    const idx = sortedPosts.findIndex(
      (p) =>
        (pending.id && p.id === pending.id) ||
        (pending.slot && p.slotIndex === pending.slot),
    );
    if (idx >= 0) {
      setActivePostIdx(idx);
      pendingPostSwitchRef.current = null;
    }
  }, [sortedPosts]);

  const safePostIdx =
    sortedPosts.length > 0
      ? Math.min(activePostIdx, sortedPosts.length - 1)
      : 0;
  const activePost: JdContentItem | null =
    forcedPost !== undefined ? forcedPost : sortedPosts[safePostIdx] || null;
  const activeRecipeSlot =
    activePost?.slotIndex || (forcedPost !== undefined ? 1 : selectedSlot);
  const activeRecipeKey = sku?.id ? `${sku.id}-${activeRecipeSlot}` : '';

  const isRecipeOrchestrated =
    Boolean(activePost?.id) ||
    Boolean(activeRecipeKey && orchestratedKeys[activeRecipeKey]);

  const handleTriggerOrchestrate = useCallback(() => {
    if (!activeRecipeKey) return;
    setOrchestratedKeys((prev) =>
      prev[activeRecipeKey] ? prev : { ...prev, [activeRecipeKey]: true },
    );
  }, [activeRecipeKey]);

  const handleGenerateMultiview = async () => {
    if (!sku?.id) return;
    setGeneratingMultiview(true);
    try {
      const res = await jdApi.generateJdSkuMultiview(sku.id, {
        labelMode: 'none',
        keepWearer: false,
        reuseIfReady: false,
        forceRegeneratePrompt: sku.multiview?.status === 'ready',
      });
      message.success('16:9 多视图档案板已生成');
      void queryClient.invalidateQueries({
        queryKey: ['jd-graphic-preview-prompt', sku.id],
      });
      onSkuChange?.(res.detail?.item);
    } catch (e: unknown) {
      message.error(e instanceof Error ? e.message : '生成 16:9 多视图失败');
    } finally {
      setGeneratingMultiview(false);
    }
  };

  const handleGenerateAutoPost = async () => {
    if (!sku?.id) return;
    handleTriggerOrchestrate();
    const targetKey = `${sku.id}-${selectedSlot}`;
    setOrchestratedKeys((prev) =>
      prev[targetKey] ? prev : { ...prev, [targetKey]: true },
    );
    setGeneratingPost(true);
    try {
      const res = await jdApi.generateJdAutoPost(sku.id, {
        slotIndex: selectedSlot,
        autoBuildMultiview: true,
        aspectRatio: '3:4',
        mode: postGenMode,
        envMode,
      });
      if (res.skipped) {
        message.warning(
          `槽位 ${selectedSlot} 已智能跳过：${res.skipReason || res.skip_reason || '缺匹配场景/资产'}`,
        );
        return;
      }
      const createdSlot = res.content?.slotIndex || selectedSlot;
      pendingPostSwitchRef.current = {
        id: res.content?.id,
        slot: createdSlot,
      };
      const modeTip =
        postGenMode === 'grid'
          ? '4K 2×2 四宫格生成裁切与种草文案'
          : '四镜头 3:4 单图直出与种草文案';
      if (res.lintReport && !res.lintReport.passed) {
        message.warning(
          `槽位 ${createdSlot} 图文已生成入待审，质检提示：${res.lintReport.errors?.[0] || res.lintReport.status}`,
        );
      } else {
        message.success(`槽位 ${createdSlot} ${modeTip}已生成并入待审队列`);
      }
      onSkuChange?.(res.detail?.item);
    } catch (e: unknown) {
      message.error(
        e instanceof Error
          ? e.message
          : postGenMode === 'grid'
            ? '4K 四宫格生成裁切图文失败'
            : '一键单图直出生成图文失败',
      );
    } finally {
      setGeneratingPost(false);
    }
  };

  const handleRegenerateOccupiedSlot = async (existingPost: JdContentItem) => {
    if (!sku?.id) return;
    handleTriggerOrchestrate();
    setGeneratingPost(true);
    try {
      await jdApi.deleteJdItem('graphic', existingPost.id);
      const res = await jdApi.generateJdAutoPost(sku.id, {
        slotIndex: selectedSlot,
        autoBuildMultiview: true,
        aspectRatio: '3:4',
        mode: postGenMode,
        envMode,
      });
      if (res.skipped) {
        message.warning(
          `槽位 ${selectedSlot} 已智能跳过：${res.skipReason || res.skip_reason || '缺匹配场景/资产'}`,
        );
        return;
      }
      const createdSlot = res.content?.slotIndex || selectedSlot;
      pendingPostSwitchRef.current = {
        id: res.content?.id,
        slot: createdSlot,
      };
      message.success(`槽位 ${createdSlot} 已重新生成并更新至待审队列`);
      onSkuChange?.(res.detail?.item);
    } catch (e: unknown) {
      message.error(e instanceof Error ? e.message : '重生成当前槽位失败');
    } finally {
      setGeneratingPost(false);
    }
  };

  const multiview = sku?.multiview;
  const mvReady = Boolean(multiview?.status === 'ready' && multiview?.url);
  const mvGenerating = Boolean(
    generatingMultiview || multiview?.status === 'generating',
  );
  const mvFailed = !mvGenerating && multiview?.status === 'failed';

  const handleRecipeSkipStateChange = useCallback(
    (skipped: boolean, reason?: string) => {
      if (!activeRecipeKey) return;
      setRecipeSkipState((prev) =>
        reduceRecipeSkipState(prev, activeRecipeKey, skipped, reason),
      );
    },
    [activeRecipeKey],
  );

  const finishedImages = useMemo(
    () => extractFinishedImages(activePost),
    [activePost],
  );
  const finishedImageUrls = useMemo(
    () => finishedImages.map((img) => img.url),
    [finishedImages],
  );

  const displayTitle =
    sku?.collectedTitle ||
    sku?.skuName ||
    fallbackItem?.productName ||
    '未命名商品';
  const displaySkuId = sku?.skuId || fallbackItem?.skuId || '';
  const displayPrice = sku?.price || 0;
  const categoryText = [
    sku?.catL1 || fallbackItem?.catL1,
    sku?.catL2 || fallbackItem?.catL2,
    sku?.catL3 || fallbackItem?.catL3 || fallbackItem?.category,
  ]
    .filter(Boolean)
    .join(' / ');
  const occupiedSelectedPost = occupiedSlotMap.get(selectedSlot);
  const cleanMvSummary = cleanMultiviewSummary(
    multiview?.summary,
    displayTitle,
  );
  const cleanFilterSummary = cleanFilterSummaryText(partitioned.summary);

  useEffect(() => {
    setRejectModalOpen(false);
  }, [activePost?.id]);

  const invalidateAuditRelated = async () => {
    await Promise.all([
      queryClient.invalidateQueries({ queryKey: ['jd-items', 'graphic'] }),
      queryClient.invalidateQueries({ queryKey: ['jd-summary', 'graphic'] }),
      queryClient.invalidateQueries({ queryKey: ['jd-graphic-skus'] }),
      queryClient.invalidateQueries({
        queryKey: ['jd-graphic-production-skus'],
      }),
      queryClient.invalidateQueries({ queryKey: ['jd-graphic-sku-detail'] }),
      queryClient.invalidateQueries({ queryKey: ['jd-graphic-audit-stats'] }),
      queryClient.invalidateQueries({ queryKey: ['jd-graphic-audit-feedback'] }),
      queryClient.invalidateQueries({ queryKey: ['jd-graphic-visual-assets'] }),
      queryClient.invalidateQueries({ queryKey: ['bizDashboard'] }),
    ]);
  };

  const resolvePanelIndex = (target: FinishedImageItem): number => {
    const fname = (
      target.mediaFile?.storedName ||
      target.mediaFile?.name ||
      target.mediaFile?.url ||
      target.url ||
      ''
    ).trim();
    const m = fname.match(/0?([1-4])\.(?:jpg|jpeg|png|webp)(?:$|\?)/i);
    if (m) {
      return Number(m[1]);
    }
    const idx = finishedImages.findIndex((x) => x.key === target.key);
    return idx >= 0 ? idx + 1 : 1;
  };

  const handleConfirmDeletePanel = async () => {
    if (!deletePanelModal || !activePost?.id || !deletePanelModal.target.mediaFile) {
      return;
    }
    if (finishedImages.length <= 3) {
      message.warning('京东图文最少需保留 3 张成品图');
      return;
    }
    const nextMediaFiles = (activePost.mediaFiles || []).filter(
      (mf) =>
        mf !== deletePanelModal.target.mediaFile &&
        mf.url !== deletePanelModal.target.mediaFile?.url,
    );
    if (nextMediaFiles.length < 3) {
      message.warning('京东图文最少需保留 3 张成品图');
      return;
    }
    setDeletingMediaKey(deletePanelModal.target.key);
    try {
      await jdApi.updateJdItemMedia(
        'graphic',
        activePost.id,
        nextMediaFiles,
        undefined,
        {
          deletedPanelIndex: deletePanelModal.panelIndex,
          poseUid: deletePanelModal.poseUid || undefined,
          poseDisposition: deletePanelModal.disposition,
          adjustNote: deletePanelModal.adjustNote.trim() || undefined,
        },
      );
      message.success(
        deletePanelModal.disposition === 'delete_asset'
          ? `已删图并永删绑定动作线稿（当前保留 ${nextMediaFiles.length} 张）`
          : deletePanelModal.disposition === 'needs_adjust'
            ? `已删图并将动作移入待调整池（当前保留 ${nextMediaFiles.length} 张）`
            : `已删除该张成品图（当前保留 ${nextMediaFiles.length} 张）`,
      );
      setDeletePanelModal(null);
      onSkuChange?.();
      void invalidateAuditRelated();
    } catch (e: unknown) {
      message.error(e instanceof Error ? e.message : '删除成品图失败');
    } finally {
      setDeletingMediaKey('');
    }
  };

  const confirmDeleteFinishedImage = (target: FinishedImageItem) => {
    if (deletingMediaKey || !activePost?.id) return;
    const panelIndex = resolvePanelIndex(target);
    setDeletePanelModal({
      target,
      panelIndex,
      loading: true,
      poseUid: '',
      poseAsset: null,
      disposition: 'keep',
      adjustNote: '',
    });
    jdApi
      .getJdItemRecipeAssets(activePost.id)
      .then((res) => {
        const hit =
          (res.panels || []).find((p) => p.panelIndex === panelIndex) ||
          (res.panels || [])[panelIndex - 1];
        setDeletePanelModal((prev) =>
          prev && prev.target.key === target.key
            ? {
                ...prev,
                loading: false,
                poseUid: hit?.poseUid || hit?.poseAsset?.assetUid || '',
                poseAsset: hit?.poseAsset || null,
              }
            : prev,
        );
      })
      .catch(() => {
        setDeletePanelModal((prev) =>
          prev && prev.target.key === target.key
            ? { ...prev, loading: false }
            : prev,
        );
      });
  };

  const handleInlineAudit = async (
    status: 'approved' | 'rejected',
    rejectPayload?: JdGraphicRejectConfirmPayload,
    qualityGrade: 'normal' | 'excellent' = 'normal',
  ) => {
    if (!activePost?.id || auditingPost) return;
    setAuditingPost(true);
    try {
      await jdApi.auditJdItem(
        'graphic',
        activePost.id,
        status,
        status === 'approved'
          ? qualityGrade === 'excellent'
            ? '优质通过'
            : '审核通过'
          : rejectPayload?.reason?.trim() || '审核驳回',
        status === 'approved' ? qualityGrade : 'rejected',
        status === 'rejected' && rejectPayload
          ? {
              reasons: rejectPayload.reasons,
              customNote: rejectPayload.customNote,
              assetDispositions: rejectPayload.assetDispositions,
            }
          : undefined,
      );
      if (status === 'approved') {
        message.success(
          qualityGrade === 'excellent' ? '已标为优质通过' : '已审核通过',
        );
      } else {
        setRejectModalOpen(false);
        if (rejectPayload?.regenerateNow) {
          const targetSkuPoolId = activePost.skuPoolId || sku?.id;
          if (targetSkuPoolId) {
            try {
              await jdApi.generateJdAutoPost(targetSkuPoolId, {
                slotIndex: activePost.slotIndex || 1,
                mode: 'grid',
                autoBuildMultiview: false,
                useVisualAssets: true,
              });
              message.success('已驳回并重新生成本组图文');
            } catch (regenErr) {
              message.warning(
                `已驳回（处置已生效），但重生成失败：${
                  regenErr instanceof Error ? regenErr.message : '未知错误'
                }`,
              );
            }
          } else {
            message.warning('已驳回该条成品（未关联商品池ID，请手动重生成）');
          }
        } else {
          message.warning('已驳回该条成品');
        }
      }
      onSkuChange?.();
      await invalidateAuditRelated();
    } catch (e: unknown) {
      message.error(e instanceof Error ? e.message : '提交审核结果失败');
    } finally {
      setAuditingPost(false);
    }
  };

  const inlineAuditFooter =
    !isSalvageMode && access.canAuditData && activePost?.id ? (
      <Space size={10}>
        <Button
          color="red"
          variant="solid"
          disabled={auditingPost || activePost.auditStatus === 'rejected'}
          style={{
            minWidth: 84,
            height: 36,
            borderRadius: 8,
            fontWeight: 500,
          }}
          onClick={() => setRejectModalOpen(true)}
        >
          {activePost.auditStatus === 'rejected' ? '已驳回' : '驳回'}
        </Button>

        <Button
          color="green"
          variant="solid"
          loading={auditingPost}
          disabled={
            activePost.auditStatus === 'approved' &&
            activePost.qualityGrade !== 'excellent'
          }
          style={{
            minWidth: 84,
            height: 36,
            borderRadius: 8,
            fontWeight: 500,
          }}
          onClick={() => void handleInlineAudit('approved', undefined, 'normal')}
        >
          {activePost.auditStatus === 'approved' ? '已通过' : '通过'}
        </Button>

        <Button
          type="primary"
          icon={<StarOutlined />}
          loading={auditingPost}
          disabled={
            activePost.auditStatus === 'approved' &&
            activePost.qualityGrade === 'excellent'
          }
          style={{
            minWidth: 108,
            height: 36,
            borderRadius: 8,
            fontWeight: 600,
            background: '#d97706',
            borderColor: '#d97706',
          }}
          onClick={() =>
            void handleInlineAudit('approved', undefined, 'excellent')
          }
        >
          {activePost.qualityGrade === 'excellent' ? '已优质通过' : '优质通过'}
        </Button>
      </Space>
    ) : null;

  const effectiveFooterExtra =
    footerExtra ??
    (isSalvageMode ? (
      <Space size={10}>
        <Button
          color="red"
          variant="solid"
          icon={<DeleteOutlined />}
          loading={deletingSalvageSku}
          disabled={savingFilter || uploadingSalvage || Boolean(transitioning)}
          onClick={handleAbandonSalvageSku}
          style={{
            minWidth: 104,
            height: 36,
            borderRadius: 8,
            fontWeight: 500,
          }}
        >
          放弃删除
        </Button>
        <Button
          type="primary"
          icon={<CheckOutlined />}
          loading={savingFilter}
          disabled={
            salvageSelectedUrls.length === 0 ||
            deletingSalvageSku ||
            uploadingSalvage ||
            Boolean(transitioning)
          }
          onClick={() => void handleConfirmSalvage()}
          style={{
            minWidth: 164,
            height: 36,
            paddingInline: 16,
            borderRadius: 8,
            fontWeight: 500,
          }}
        >
          确认回捞入制作池 ({salvageSelectedUrls.length})
        </Button>
      </Space>
    ) : (
      inlineAuditFooter
    ));

  return (
    <div
      style={{
        width: '100%',
        marginTop: -12,
        padding: effectiveFooterExtra ? '0 4px 88px' : '0 4px 36px',
      }}
    >
      {/* 左右分栏：左栏按「01 商品基础信息 / 02 采集素材源 / 03 AI 视觉编译与配方」三大分区整理，右栏成品预览与编修工作台 */}
      <Row gutter={[24, 24]}>
        {/* 左栏：三大功能分区 */}
        <Col
          xs={24}
          lg={9}
          xl={9}
          xxl={8}
          style={{ display: 'flex', flexDirection: 'column' }}
        >
          <Flex
            vertical
            gap={14}
            data-testid="left-split-column"
            style={{ flex: 1 }}
          >
            {headerExtra && <div>{headerExtra}</div>}

            {/* 分区 01 · 商品基础信息（身份锚点 + 核心商品参数合并一卡，便于对照下方实拍图） */}
            <div>
              <Flex
                justify="space-between"
                align="center"
                style={{ marginBottom: 6, paddingInline: 2 }}
              >
                <Text
                  style={{
                    fontSize: 11.5,
                    fontWeight: 600,
                    color: token.colorTextTertiary,
                    letterSpacing: 0.4,
                  }}
                >
                  01 商品基础信息
                </Text>
                {sku?.id && (
                  <Tooltip title="点击查看京东 App「穿搭精选」端侧画廊与多组风格对比">
                    <Button
                      size="small"
                      type={rightViewMode === 'gallery' ? 'primary' : 'text'}
                      ghost={rightViewMode === 'gallery'}
                      onClick={() =>
                        setRightViewMode((prev) =>
                          prev === 'gallery' ? 'single' : 'gallery',
                        )
                      }
                      style={{
                        height: 22,
                        paddingInline: 8,
                        fontSize: 11.5,
                        borderRadius: 999,
                        color:
                          rightViewMode === 'gallery'
                            ? token.colorPrimary
                            : sortedPosts.length > 1
                              ? token.colorPrimaryText
                              : token.colorTextTertiary,
                        background:
                          rightViewMode === 'gallery'
                            ? token.colorPrimaryBg
                            : sortedPosts.length > 1
                              ? token.colorPrimaryBg
                              : token.colorFillQuaternary,
                        fontVariantNumeric: 'tabular-nums',
                      }}
                    >
                      配额 {sortedPosts.length}/{maxSlots} 篇 · 穿搭画廊
                    </Button>
                  </Tooltip>
                )}
              </Flex>

              <div
                style={{
                  borderRadius: 10,
                  padding: '13px 14px',
                  border: `1px solid ${token.colorBorderSecondary}`,
                  background: token.colorBgContainer,
                }}
              >
                {/* 1. 商品标题（置顶完整展示） */}
                <div
                  style={{
                    fontSize: 15,
                    fontWeight: 600,
                    lineHeight: 1.5,
                    color: token.colorText,
                    wordBreak: 'break-word',
                  }}
                >
                  {displayTitle}
                </div>

                {/* 2. SKU 编号 + 品牌 + 京东商详原页 */}
                {(displaySkuId || sku?.brand) && (
                  <Flex
                    justify="space-between"
                    align="center"
                    wrap="wrap"
                    gap={8}
                    style={{ marginTop: 8 }}
                  >
                    <Space size={6} wrap align="center">
                      {displaySkuId && (
                        <Tooltip title="点击复制 SKU 编号">
                          <Tag
                            color="blue"
                            onClick={() => {
                              void navigator.clipboard.writeText(displaySkuId);
                              message.success(`已复制 SKU：${displaySkuId}`);
                            }}
                            style={{
                              margin: 0,
                              fontSize: 11.5,
                              cursor: 'pointer',
                              fontVariantNumeric: 'tabular-nums',
                              display: 'inline-flex',
                              alignItems: 'center',
                              gap: 4,
                            }}
                          >
                            <span>SKU {displaySkuId}</span>
                            <CopyOutlined style={{ fontSize: 10.5 }} />
                          </Tag>
                        </Tooltip>
                      )}
                      {sku?.brand && (
                        <Tag style={{ margin: 0, fontSize: 11.5 }}>
                          {sku.brand}
                        </Tag>
                      )}
                    </Space>

                    {displaySkuId && (
                      <Tooltip title="查看京东商详原页">
                        <Button
                          size="small"
                          type="link"
                          icon={<LinkOutlined />}
                          href={
                            sku?.productUrl ||
                            fallbackItem?.productUrl ||
                            `https://item.jd.com/${displaySkuId}.html`
                          }
                          target="_blank"
                          rel="noreferrer"
                          style={{
                            padding: 0,
                            height: 'auto',
                            fontSize: 11.5,
                            color: token.colorTextSecondary,
                          }}
                        >
                          商详
                        </Button>
                      </Tooltip>
                    )}
                  </Flex>
                )}

                {/* 3. 类目 + 价格 */}
                {(categoryText || displayPrice > 0) && (
                  <Flex
                    justify="space-between"
                    align="center"
                    gap={10}
                    style={{
                      marginTop: 8,
                      padding: '7px 10px',
                      borderRadius: 8,
                      background: token.colorFillQuaternary,
                    }}
                  >
                    <div
                      style={{
                        minWidth: 0,
                        flex: 1,
                        fontSize: 12,
                        lineHeight: 1.4,
                        color: token.colorTextSecondary,
                        wordBreak: 'break-word',
                      }}
                    >
                      <span
                        style={{
                          color: token.colorTextTertiary,
                          marginRight: 6,
                        }}
                      >
                        类目
                      </span>
                      <span>{categoryText || '未分类'}</span>
                    </div>

                    {displayPrice > 0 && (
                      <span
                        style={{
                          flexShrink: 0,
                          color: '#e11d48',
                          fontWeight: 700,
                          fontSize: 15.5,
                          fontVariantNumeric: 'tabular-nums',
                          lineHeight: 1,
                        }}
                      >
                        ¥{displayPrice.toFixed(2)}
                      </span>
                    )}
                  </Flex>
                )}

                {/* 4. 分割线下方紧接清洗后的「商品参数」 */}
                <div
                  style={{
                    marginTop: 12,
                    paddingTop: 10,
                    borderTop: `1px solid ${token.colorSplit}`,
                  }}
                >
                  <Flex
                    justify="space-between"
                    align="center"
                    gap={8}
                    style={{ marginBottom: 8 }}
                  >
                    <Space size={6} align="baseline">
                      <Text
                        strong
                        style={{ fontSize: 12.5, color: token.colorText }}
                      >
                        商品参数
                      </Text>
                      <Tooltip
                        title={
                          cleanedSpecs.filteredNoiseCount > 0
                            ? `已自动过滤 ${cleanedSpecs.filteredNoiseCount} 项内部数字分类、零值毛重及重复品牌字段`
                            : undefined
                        }
                      >
                        <Text
                          style={{
                            fontSize: 11.5,
                            color: token.colorTextTertiary,
                          }}
                        >
                          {cleanedSpecs.rows.length} 项
                        </Text>
                      </Tooltip>
                    </Space>

                    <Space size={6}>
                      {cleanedSpecs.rows.length > 4 && (
                        <>
                          <Input
                            size="small"
                            variant="borderless"
                            allowClear
                            style={{
                              width: 108,
                              background: token.colorFillQuaternary,
                              borderRadius: 6,
                            }}
                            prefix={<SearchOutlined />}
                            placeholder="过滤"
                            value={specSearch}
                            onChange={(e) => setSpecSearch(e.target.value)}
                          />
                          {!specSearch.trim() && (
                            <Button
                              size="small"
                              type="link"
                              icon={
                                specExpanded ? <UpOutlined /> : <DownOutlined />
                              }
                              onClick={() => setSpecExpanded((prev) => !prev)}
                              style={{
                                padding: 0,
                                height: 'auto',
                                fontSize: 11.5,
                              }}
                            >
                              {specExpanded
                                ? '收起'
                                : `展开(${specRows.length})`}
                            </Button>
                          )}
                        </>
                      )}
                    </Space>
                  </Flex>

                  {cleanedSpecs.rows.length > 0 ? (
                    visibleSpecRows.length > 0 ? (
                      <div
                        style={{
                          display: 'grid',
                          gridTemplateColumns: 'repeat(2, minmax(0, 1fr))',
                          gap: '6px 8px',
                        }}
                      >
                        {visibleSpecRows.map((row) => (
                          <div
                            key={row.key}
                            style={{
                              gridColumn:
                                row.fullSpan || row.value.length > 10
                                  ? '1 / -1'
                                  : undefined,
                              padding: '5px 8px',
                              borderRadius: 6,
                              background: token.colorFillQuaternary,
                              display: 'flex',
                              alignItems: 'baseline',
                              gap: 6,
                              fontSize: 12,
                              lineHeight: 1.4,
                              minWidth: 0,
                            }}
                          >
                            <span
                              style={{
                                color: token.colorTextTertiary,
                                flexShrink: 0,
                              }}
                            >
                              {row.key}
                            </span>
                            <span
                              style={{
                                color: token.colorText,
                                fontWeight: 500,
                                wordBreak: 'break-word',
                                minWidth: 0,
                              }}
                            >
                              {row.value}
                            </span>
                          </div>
                        ))}
                      </div>
                    ) : (
                      <div
                        style={{
                          padding: '10px 0',
                          color: token.colorTextTertiary,
                          fontSize: 12,
                        }}
                      >
                        无匹配参数
                      </div>
                    )
                  ) : (
                    <div
                      style={{
                        padding: '10px 12px',
                        borderRadius: 8,
                        background: token.colorFillQuaternary,
                        textAlign: 'center',
                        color: token.colorTextTertiary,
                        fontSize: 12,
                      }}
                    >
                      {cleanedSpecs.filteredNoiseCount > 0
                        ? '仅包含内部编码/零值字段，已自动精简'
                        : '暂无有效商品参数'}
                    </div>
                  )}
                </div>
              </div>
            </div>

            {/* 分区 02 · 采集素材源（原始实拍/商详图管理） */}
            <div>
              <Flex
                justify="space-between"
                align="center"
                style={{ marginBottom: 6, paddingInline: 2 }}
              >
                <Text
                  style={{
                    fontSize: 11.5,
                    fontWeight: 600,
                    color: token.colorTextTertiary,
                    letterSpacing: 0.4,
                  }}
                >
                  02 采集素材源
                </Text>
                {partitioned.filterModel && (
                  <Text
                    style={{
                      fontSize: 11,
                      color: token.colorTextQuaternary,
                    }}
                  >
                    筛选模型：{partitioned.filterModel}
                  </Text>
                )}
              </Flex>

              <div
                style={{
                  borderRadius: 10,
                  padding: '12px 14px',
                  border: `1px solid ${token.colorBorderSecondary}`,
                  background: token.colorBgContainer,
                }}
              >
                <Flex
                  justify="space-between"
                  align="center"
                  wrap="wrap"
                  gap={8}
                  style={{ marginBottom: 8 }}
                >
                  <Space size={8} align="baseline">
                    <Text
                      strong
                      style={{ fontSize: 13.5, color: token.colorText }}
                    >
                      {isSalvageMode
                        ? '全部采集原图（人工回捞待选）'
                        : '采集后 SKU 图片'}
                    </Text>
                    <Text
                      style={{ fontSize: 12, color: token.colorTextTertiary }}
                    >
                      {collectedImages.length} 张
                      {isSalvageMode
                        ? ` · 已勾选 ${salvageSelectedUrls.length} 张`
                        : ''}
                    </Text>
                  </Space>

                  {editableImages &&
                    sku?.id &&
                    !isSalvageMode &&
                    totalRawImages >= 1 && (
                      <Button
                        size="small"
                        type="primary"
                        ghost
                        icon={<RobotOutlined />}
                        loading={filtering}
                        disabled={savingFilter}
                        onClick={() => void handleRunAiFilter()}
                        style={{ borderRadius: 6, fontSize: 12 }}
                      >
                        AI 筛图
                      </Button>
                    )}
                </Flex>

                {isSalvageMode ? (
                  <>
                    <div
                      style={{
                        marginBottom: 10,
                        padding: '8px 10px',
                        borderRadius: 8,
                        background: token.gold1,
                        color: token.colorText,
                        fontSize: 12,
                        lineHeight: 1.5,
                      }}
                    >
                      <div style={{ fontWeight: 600, color: token.orange8 }}>
                        AI 未找到符合当前 SKU 规格的图片 · 已保留全部原图待回捞
                      </div>
                      {cleanFilterSummary && (
                        <div
                          style={{
                            marginTop: 2,
                            color: token.colorTextSecondary,
                          }}
                        >
                          {cleanFilterSummary}
                        </div>
                      )}
                    </div>
                    <input
                      ref={uploadInputRef}
                      type="file"
                      multiple
                      accept="image/jpeg,image/png,image/webp,image/gif,image/*"
                      style={{ display: 'none' }}
                      onChange={(ev) =>
                        void handleUploadSalvageRefImages(ev.target.files)
                      }
                    />
                  </>
                ) : (
                  cleanFilterSummary &&
                  partitioned.filterStatus !== 'none' && (
                    <Tooltip
                      title={`${partitioned.summary}${
                        partitioned.filterModel
                          ? `（筛选模型：${partitioned.filterModel}）`
                          : ''
                      }`}
                    >
                      <div
                        style={{
                          marginBottom: 8,
                          fontSize: 11.5,
                          color: token.colorTextSecondary,
                          overflow: 'hidden',
                          textOverflow: 'ellipsis',
                          whiteSpace: 'nowrap',
                        }}
                      >
                        {cleanFilterSummary}
                      </div>
                    </Tooltip>
                  )
                )}

                {collectedImages.length > 0 || isSalvageMode ? (
                  <JdImagePreviewGroup rawUrls={collectedImages}>
                    <div
                      onDragEnter={(ev) => {
                        if (!isSalvageMode || !hasDraggedFiles(ev)) return;
                        ev.preventDefault();
                        ev.stopPropagation();
                        if (!salvageBusy) setSalvageDragActive(true);
                      }}
                      onDragOver={(ev) => {
                        if (!isSalvageMode || !hasDraggedFiles(ev)) return;
                        ev.preventDefault();
                        ev.stopPropagation();
                        if (!salvageBusy) {
                          ev.dataTransfer.dropEffect = 'copy';
                          setSalvageDragActive(true);
                        }
                      }}
                      onDragLeave={(ev) => {
                        if (!isSalvageMode) return;
                        if (
                          !ev.currentTarget.contains(
                            ev.relatedTarget as Node | null,
                          )
                        ) {
                          setSalvageDragActive(false);
                        }
                      }}
                      onDrop={(ev) => {
                        if (!isSalvageMode || !hasDraggedFiles(ev)) return;
                        ev.preventDefault();
                        ev.stopPropagation();
                        setSalvageDragActive(false);
                        if (!salvageBusy) {
                          void handleUploadSalvageRefImages(
                            ev.dataTransfer?.files || null,
                          );
                        }
                      }}
                      style={{
                        display: 'grid',
                        gridTemplateColumns:
                          'repeat(auto-fill, minmax(68px, 1fr))',
                        gap: 8,
                      }}
                    >
                      {partitioned.kept.map((entry, idx) => {
                        const isSalvageSelected = isSalvageMode
                          ? salvageSelectedUrls.includes(entry.url)
                          : false;
                        const effectiveSalvagePrimary =
                          salvageSelectedUrls.includes(salvagePrimaryUrl)
                            ? salvagePrimaryUrl
                            : salvageSelectedUrls[0] || '';
                        const isPrimary = isSalvageMode
                          ? isSalvageSelected &&
                            entry.url === effectiveSalvagePrimary
                          : entry.role === 'primary' ||
                            (idx === 0 &&
                              !partitioned.kept.some(
                                (k) => k.role === 'primary',
                              ));
                        return (
                          <div
                            key={entry.url}
                            style={{
                              position: 'relative',
                              aspectRatio: '1 / 1',
                              borderRadius: 8,
                              overflow: 'hidden',
                              border: isSalvageMode
                                ? isSalvageSelected
                                  ? `2px solid ${token.colorPrimary}`
                                  : `1px solid ${token.colorBorderSecondary}`
                                : isPrimary
                                  ? `1.5px solid ${token.colorPrimary}`
                                  : `1px solid ${token.colorBorderSecondary}`,
                              background: token.colorFillQuaternary,
                            }}
                          >
                            <JdGridPreviewImage rawUrl={entry.url} />
                            {isSalvageMode ? (
                              <>
                                {isSalvageSelected && (
                                  <Tooltip
                                    title={
                                      isPrimary
                                        ? '当前回捞主图'
                                        : '设为回捞主图'
                                    }
                                  >
                                    <button
                                      type="button"
                                      disabled={savingFilter || isPrimary}
                                      onClick={(ev) => {
                                        ev.stopPropagation();
                                        setSalvagePrimaryUrl(entry.url);
                                      }}
                                      style={{
                                        position: 'absolute',
                                        top: 4,
                                        left: 4,
                                        height: 20,
                                        padding: '0 5px',
                                        borderRadius: 99,
                                        border: 'none',
                                        background: isPrimary
                                          ? token.colorPrimary
                                          : 'rgba(15, 23, 42, 0.56)',
                                        color: '#fff',
                                        fontSize: 10.5,
                                        lineHeight: '20px',
                                        cursor: isPrimary
                                          ? 'default'
                                          : 'pointer',
                                        display: 'inline-flex',
                                        alignItems: 'center',
                                        gap: 2,
                                      }}
                                    >
                                      {isPrimary ? (
                                        <>
                                          <StarFilled
                                            style={{ fontSize: 10 }}
                                          />
                                          <span>主图</span>
                                        </>
                                      ) : (
                                        <StarOutlined
                                          style={{ fontSize: 10 }}
                                        />
                                      )}
                                    </button>
                                  </Tooltip>
                                )}
                                <button
                                  type="button"
                                  disabled={savingFilter}
                                  onClick={(ev) => {
                                    ev.stopPropagation();
                                    toggleSalvageSelect(entry.url);
                                  }}
                                  style={{
                                    position: 'absolute',
                                    left: 0,
                                    right: 0,
                                    bottom: 0,
                                    height: 22,
                                    border: 'none',
                                    background: isSalvageSelected
                                      ? token.colorPrimary
                                      : 'rgba(15, 23, 42, 0.65)',
                                    color: '#fff',
                                    fontSize: 11,
                                    fontWeight: isSalvageSelected ? 600 : 400,
                                    cursor: 'pointer',
                                    display: 'flex',
                                    alignItems: 'center',
                                    justifyContent: 'center',
                                    gap: 3,
                                  }}
                                >
                                  {isSalvageSelected ? (
                                    <>
                                      <CheckOutlined style={{ fontSize: 10 }} />
                                      <span>已选回捞</span>
                                    </>
                                  ) : (
                                    <span>勾选回捞</span>
                                  )}
                                </button>
                              </>
                            ) : (
                              editableImages &&
                              sku?.id && (
                                <>
                                  <Tooltip
                                    title={
                                      isPrimary
                                        ? '当前主图'
                                        : '设为当前 SKU 主图'
                                    }
                                  >
                                    <button
                                      type="button"
                                      disabled={savingFilter || isPrimary}
                                      onClick={(ev) => {
                                        ev.stopPropagation();
                                        handleSetPrimaryImage(entry.url);
                                      }}
                                      style={{
                                        position: 'absolute',
                                        top: 4,
                                        left: 4,
                                        height: 20,
                                        padding: '0 5px',
                                        borderRadius: 99,
                                        border: 'none',
                                        background: isPrimary
                                          ? token.colorPrimary
                                          : 'rgba(15, 23, 42, 0.56)',
                                        color: '#fff',
                                        fontSize: 10.5,
                                        lineHeight: '20px',
                                        cursor: isPrimary
                                          ? 'default'
                                          : 'pointer',
                                        display: 'inline-flex',
                                        alignItems: 'center',
                                        gap: 2,
                                      }}
                                    >
                                      {isPrimary ? (
                                        <>
                                          <StarFilled
                                            style={{ fontSize: 10 }}
                                          />
                                          <span>主图</span>
                                        </>
                                      ) : (
                                        <StarOutlined
                                          style={{ fontSize: 10 }}
                                        />
                                      )}
                                    </button>
                                  </Tooltip>
                                  {collectedImages.length > 1 && (
                                    <Tooltip title="删除（不属于当前 SKU）">
                                      <button
                                        type="button"
                                        disabled={savingFilter}
                                        onClick={(ev) => {
                                          ev.stopPropagation();
                                          handleRejectImage(entry.url);
                                        }}
                                        style={{
                                          position: 'absolute',
                                          top: 4,
                                          right: 4,
                                          width: 20,
                                          height: 20,
                                          borderRadius: 99,
                                          border: 'none',
                                          background: 'rgba(15, 23, 42, 0.62)',
                                          color: '#fff',
                                          cursor: 'pointer',
                                          display: 'inline-flex',
                                          alignItems: 'center',
                                          justifyContent: 'center',
                                          padding: 0,
                                        }}
                                      >
                                        <CloseOutlined
                                          style={{ fontSize: 10 }}
                                        />
                                      </button>
                                    </Tooltip>
                                  )}
                                </>
                              )
                            )}
                          </div>
                        );
                      })}
                      {isSalvageMode && (
                        <Tooltip title="点击选择或直接拖拽实拍图到此网格">
                          <button
                            type="button"
                            data-testid="salvage-upload-tile"
                            disabled={salvageBusy}
                            onClick={() => uploadInputRef.current?.click()}
                            style={{
                              aspectRatio: '1 / 1',
                              width: '100%',
                              padding: 6,
                              borderRadius: 8,
                              border: salvageDragActive
                                ? `1.5px dashed ${token.colorPrimary}`
                                : `1.5px dashed ${token.colorBorder}`,
                              background: salvageDragActive
                                ? token.colorPrimaryBg
                                : token.colorFillQuaternary,
                              color: salvageDragActive
                                ? token.colorPrimary
                                : token.colorTextSecondary,
                              cursor: salvageBusy ? 'not-allowed' : 'pointer',
                              opacity:
                                salvageBusy && !uploadingSalvage ? 0.6 : 1,
                              display: 'flex',
                              flexDirection: 'column',
                              alignItems: 'center',
                              justifyContent: 'center',
                              gap: 4,
                              transition: 'all 0.15s ease',
                            }}
                          >
                            {uploadingSalvage ? (
                              <>
                                <LoadingOutlined
                                  style={{
                                    fontSize: 18,
                                    color: token.colorPrimary,
                                  }}
                                />
                                <span style={{ fontSize: 11, fontWeight: 500 }}>
                                  上传中...
                                </span>
                              </>
                            ) : (
                              <>
                                <PlusOutlined style={{ fontSize: 18 }} />
                                <span
                                  style={{
                                    fontSize: 11.5,
                                    fontWeight: 500,
                                    lineHeight: 1.25,
                                  }}
                                >
                                  补充实拍图
                                </span>
                                <span
                                  style={{
                                    fontSize: 10.5,
                                    color: salvageDragActive
                                      ? token.colorPrimary
                                      : token.colorTextTertiary,
                                    lineHeight: 1.2,
                                  }}
                                >
                                  {salvageDragActive
                                    ? '松开上传'
                                    : '点击或拖拽'}
                                </span>
                              </>
                            )}
                          </button>
                        </Tooltip>
                      )}
                    </div>
                  </JdImagePreviewGroup>
                ) : (
                  <Flex
                    align="center"
                    justify="center"
                    gap={8}
                    style={{
                      padding: '20px 12px',
                      borderRadius: 8,
                      background: token.colorFillQuaternary,
                      color: token.colorTextTertiary,
                      fontSize: 12.5,
                    }}
                  >
                    <PictureOutlined />
                    <span>暂未采集到 SKU 图片</span>
                  </Flex>
                )}
              </div>
            </div>

            {/* 分区 03 · AI 视觉编排与配方（将 16:9 锚点与参考资产聚拢在独立浅底色分组容器内） */}
            {sku?.id &&
              !isSalvageMode &&
              (editableImages || mvReady || sku.id > 0) && (
                <div
                  style={{
                    flex: 1,
                    display: 'flex',
                    flexDirection: 'column',
                  }}
                >
                  <Flex
                    justify="space-between"
                    align="center"
                    style={{ marginBottom: 6, paddingInline: 2 }}
                  >
                    <Text
                      style={{
                        fontSize: 11.5,
                        fontWeight: 600,
                        color: token.colorTextTertiary,
                        letterSpacing: 0.4,
                      }}
                    >
                      03 AI 视觉编排与配方
                    </Text>
                    {multiview?.model && (
                      <Text
                        style={{
                          fontSize: 11,
                          color: token.colorTextQuaternary,
                        }}
                      >
                        锚点引擎：{multiview.model}
                      </Text>
                    )}
                  </Flex>

                  <div
                    style={{
                      flex: 1,
                      borderRadius: 12,
                      padding: 10,
                      background: token.colorFillQuaternary,
                      border: `1px solid ${token.colorBorderSecondary}`,
                    }}
                  >
                    <Flex vertical gap={10}>
                      {(editableImages || mvReady) && (
                        <div
                          style={{
                            borderRadius: 8,
                            padding: '10px 12px',
                            border: `1px solid ${token.colorBorderSecondary}`,
                            background: token.colorBgContainer,
                          }}
                        >
                          <Flex
                            justify="space-between"
                            align="center"
                            wrap="wrap"
                            gap={8}
                            style={{ marginBottom: 8 }}
                          >
                            <Space size={8} align="center">
                              <Text
                                strong
                                style={{ fontSize: 13, color: token.colorText }}
                              >
                                ① 商品多视图（@图1 · 16:9 实物档案板）
                              </Text>
                              <Tag
                                color={
                                  mvReady
                                    ? 'green'
                                    : mvGenerating
                                      ? 'processing'
                                      : mvFailed
                                        ? 'red'
                                        : 'default'
                                }
                                style={{ margin: 0, fontSize: 11 }}
                              >
                                {mvReady
                                  ? '已就绪'
                                  : mvGenerating
                                    ? '生成中'
                                    : mvFailed
                                      ? '生成失败'
                                      : '待生成'}
                              </Tag>
                              {mvReady && multiview && (
                                <Tag
                                  color={multiview.hasBack ? 'blue' : 'gold'}
                                  style={{ margin: 0, fontSize: 11 }}
                                >
                                  {multiview.hasBack
                                    ? '正/背已实证'
                                    : '仅正面·禁背面'}
                                </Tag>
                              )}
                            </Space>

                            {editableImages && mvReady && (
                              <Button
                                size="small"
                                icon={<ReloadOutlined />}
                                loading={generatingMultiview}
                                disabled={
                                  filtering || savingFilter || generatingPost
                                }
                                onClick={() => void handleGenerateMultiview()}
                                style={{ borderRadius: 6, fontSize: 12 }}
                              >
                                重生成
                              </Button>
                            )}
                          </Flex>

                          {mvGenerating ? (
                            <Flex
                              vertical
                              align="center"
                              justify="center"
                              gap={8}
                              style={{
                                aspectRatio: '16 / 9',
                                borderRadius: 8,
                                border: `1px dashed ${token.colorPrimaryBorder}`,
                                background: token.colorPrimaryBg,
                                padding: 12,
                                textAlign: 'center',
                              }}
                            >
                              <LoadingOutlined
                                style={{
                                  fontSize: 20,
                                  color: token.colorPrimary,
                                }}
                              />
                              <Text
                                style={{
                                  fontSize: 12,
                                  color: token.colorPrimary,
                                }}
                              >
                                正在基于上方 SKU 净图编译 16:9 4K
                                多视图档案板...
                              </Text>
                            </Flex>
                          ) : mvReady && multiview?.url ? (
                            <Flex vertical gap={6}>
                              <div
                                style={{
                                  aspectRatio: '16 / 9',
                                  borderRadius: 8,
                                  overflow: 'hidden',
                                  border: `1px solid ${token.colorBorderSecondary}`,
                                  background: '#ffffff',
                                }}
                              >
                                <Image
                                  src={buildJdImageUrl(multiview.url)}
                                  alt=""
                                  fallback={JD_IMAGE_FALLBACK_DATA_URI}
                                  width="100%"
                                  height="100%"
                                  style={{
                                    objectFit: 'contain',
                                    display: 'block',
                                    background: '#ffffff',
                                  }}
                                />
                              </div>
                              {cleanMvSummary &&
                                multiview.summary?.includes('建议重生成') && (
                                  <Tooltip title={multiview.summary}>
                                    <div
                                      style={{
                                        fontSize: 11.5,
                                        lineHeight: 1.45,
                                        overflow: 'hidden',
                                        textOverflow: 'ellipsis',
                                        whiteSpace: 'nowrap',
                                        color: token.colorWarningText,
                                      }}
                                    >
                                      {cleanMvSummary}
                                    </div>
                                  </Tooltip>
                                )}
                            </Flex>
                          ) : (
                            <Flex
                              vertical
                              align="center"
                              justify="center"
                              gap={8}
                              style={{
                                aspectRatio: '16 / 9',
                                borderRadius: 8,
                                border: `1px dashed ${mvFailed ? token.colorErrorBorder : token.colorBorder}`,
                                background: token.colorFillQuaternary,
                                padding: 12,
                                textAlign: 'center',
                              }}
                            >
                              <PictureOutlined
                                style={{
                                  fontSize: 20,
                                  color: token.colorTextTertiary,
                                }}
                              />
                              <Text
                                type="secondary"
                                style={{
                                  fontSize: 11.5,
                                  lineHeight: 1.5,
                                  maxWidth: 300,
                                }}
                              >
                                提交上方保留的全部 SKU 图片生成唯一 16:9
                                多视图锚点（缺背不造背 · 无字防串字）
                              </Text>
                              {mvFailed && multiview?.error && (
                                <Text
                                  type="danger"
                                  style={{ fontSize: 11.5, maxWidth: 320 }}
                                >
                                  {multiview.error}
                                </Text>
                              )}
                              {editableImages && (
                                <Button
                                  type="primary"
                                  size="small"
                                  icon={<RobotOutlined />}
                                  loading={generatingMultiview}
                                  disabled={
                                    totalRawImages === 0 ||
                                    filtering ||
                                    savingFilter ||
                                    generatingPost
                                  }
                                  onClick={() => void handleGenerateMultiview()}
                                  style={{ borderRadius: 6 }}
                                >
                                  生成多视图
                                </Button>
                              )}
                            </Flex>
                          )}
                        </div>
                      )}

                      <JdSkuVisualRecipeCard
                        skuId={sku.id}
                        contentId={activePost?.id}
                        catL3={sku.catL3}
                        slotIndex={activeRecipeSlot}
                        envMode={envMode}
                        onEnvModeChange={setEnvMode}
                        onSkipStateChange={handleRecipeSkipStateChange}
                        orchestrateTriggered={isRecipeOrchestrated}
                        onTriggerOrchestrate={handleTriggerOrchestrate}
                        embedded
                        readonly={!editableImages}
                        onOpenAssetLibrary={(kind) =>
                          setAssetDrawerState({
                            open: true,
                            kind: kind || 'ALL',
                          })
                        }
                      />
                    </Flex>
                  </div>
                </div>
              )}
          </Flex>
        </Col>

        {/* 右栏：成片生成控制栏 + 4 张 3:4 竖图横排 + 结构化分段种草文案编修卡 */}
        <Col
          xs={24}
          lg={15}
          xl={15}
          xxl={16}
          style={{
            borderLeft: `1px solid ${token.colorSplit}`,
            display: 'flex',
            flexDirection: 'column',
            minWidth: 0,
          }}
        >
          <div
            style={{
              width: '100%',
              minWidth: 0,
              paddingLeft: 4,
              flex: 1,
              display: 'flex',
              flexDirection: 'column',
            }}
          >
            {/* 一键单图直出操作栏 + 多篇成品切换器 + 端侧穿搭精选画廊切换 */}
            {editableImages && sku?.id && !isSalvageMode && forcedPost === undefined ? (
                <Flex
                  vertical
                  gap={8}
                  style={{
                    marginBottom: 14,
                    padding: '10px 14px',
                    borderRadius: 10,
                    background: token.colorFillQuaternary,
                    border: `1px solid ${token.colorBorderSecondary}`,
                  }}
                >
                  <Flex
                    justify="space-between"
                    align="center"
                    wrap="wrap"
                    gap={10}
                  >
                    <Space size={8} wrap align="center">
                      <Text strong style={{ fontSize: 13 }}>
                        生图槽位
                      </Text>
                      <Select
                        size="small"
                        style={{ width: 150 }}
                        value={selectedSlot}
                        disabled={generatingPost}
                        onChange={(val) => setSelectedSlot(Number(val))}
                        options={Array.from({ length: maxSlots }, (_, idx) => {
                          const slotNo = idx + 1;
                          const existing = occupiedSlotMap.get(slotNo);
                          return {
                            value: slotNo,
                            label: existing
                              ? `槽位 ${slotNo}（已生成）`
                              : `槽位 ${slotNo}（空闲）`,
                          };
                        })}
                      />
                      <Tooltip title="切换「单图四镜直出」或「4K 2×2 四宫格去缝裁切」">
                        <Segmented
                          size="small"
                          value={postGenMode}
                          disabled={generatingPost}
                          onChange={(val) =>
                            handlePostGenModeChange(
                              val === 'grid' ? 'grid' : 'single',
                            )
                          }
                          options={[
                            { label: '单图直出', value: 'single' },
                            { label: '4K 四宫格', value: 'grid' },
                          ]}
                        />
                      </Tooltip>
                      <Tooltip title="编排 Prompt 预演">
                        <Button
                          size="small"
                          icon={<ExperimentOutlined />}
                          disabled={generatingPost}
                          onClick={() => {
                            handleTriggerOrchestrate();
                            setPromptPreviewOpen(true);
                          }}
                        />
                      </Tooltip>
                      {occupiedSelectedPost ? (
                        <Popconfirm
                          title={`重生成槽位 ${selectedSlot} 图文？`}
                          description={
                            postGenMode === 'grid'
                              ? '将删除该槽位现有稿件并重新生成 4K 2×2 四宫格母版，智能去缝裁切为 4 张 3:4 成图与种草文案。'
                              : '将删除该槽位现有稿件并重新并发直出 4 张 4K 成图与种草文案。'
                          }
                          okText="确认重生成"
                          cancelText="取消"
                          disabled={
                            generatingMultiview ||
                            savingFilter ||
                            filtering ||
                            generatingPost ||
                            Boolean(
                              recipeSkipState?.key ===
                                `${sku.id}-${selectedSlot}` &&
                                recipeSkipState.skipped,
                            )
                          }
                          onConfirm={() =>
                            void handleRegenerateOccupiedSlot(
                              occupiedSelectedPost,
                            )
                          }
                        >
                          <Tooltip
                            title={
                              recipeSkipState?.key ===
                                `${sku.id}-${selectedSlot}` &&
                              recipeSkipState.skipped
                                ? `已智能跳过：${recipeSkipState.reason || '缺匹配场景/资产'}`
                                : undefined
                            }
                          >
                            <Button
                              size="small"
                              icon={<ReloadOutlined />}
                              loading={generatingPost}
                              disabled={
                                generatingMultiview ||
                                savingFilter ||
                                filtering ||
                                Boolean(
                                  recipeSkipState?.key ===
                                    `${sku.id}-${selectedSlot}` &&
                                    recipeSkipState.skipped,
                                )
                              }
                            >
                              {generatingPost
                                ? postGenMode === 'grid'
                                  ? '4K 四宫格裁切中...'
                                  : '单图直出生成中...'
                                : recipeSkipState?.key ===
                                      `${sku.id}-${selectedSlot}` &&
                                    recipeSkipState.skipped
                                  ? '缺场景已跳过'
                                  : '重生成本槽位'}
                            </Button>
                          </Tooltip>
                        </Popconfirm>
                      ) : (
                        <Tooltip
                          title={
                            recipeSkipState?.key ===
                              `${sku.id}-${selectedSlot}` &&
                            recipeSkipState.skipped
                              ? `已智能跳过：${recipeSkipState.reason || '缺匹配场景/资产'}`
                              : undefined
                          }
                        >
                          <Button
                            type="primary"
                            size="small"
                            icon={<ThunderboltOutlined />}
                            loading={generatingPost}
                            disabled={
                              generatingMultiview ||
                              savingFilter ||
                              filtering ||
                              (!mvReady && totalRawImages === 0) ||
                              sortedPosts.length >= maxSlots ||
                              Boolean(
                                recipeSkipState?.key ===
                                  `${sku.id}-${selectedSlot}` &&
                                  recipeSkipState.skipped,
                              )
                            }
                            onClick={() => void handleGenerateAutoPost()}
                          >
                            {generatingPost
                              ? postGenMode === 'grid'
                                ? '4K 四宫格裁切中...'
                                : '单图直出生成中...'
                              : recipeSkipState?.key ===
                                    `${sku.id}-${selectedSlot}` &&
                                  recipeSkipState.skipped
                                ? '缺场景已跳过'
                                : postGenMode === 'grid'
                                  ? '一键 4K 四宫格直出'
                                  : '一键单图直出图文'}
                          </Button>
                        </Tooltip>
                      )}
                      <Text type="secondary" style={{ fontSize: 12 }}>
                        已产 {sortedPosts.length}/{maxSlots} 篇
                      </Text>
                    </Space>

                    {sortedPosts.length > 0 && (
                      <Space size={8} wrap>
                        {sortedPosts.length > 1 && rightViewMode === 'single' && (
                          <Segmented
                            size="small"
                            value={safePostIdx}
                            onChange={(val) => setActivePostIdx(Number(val))}
                            options={sortedPosts.map((_p, idx) => ({
                              label: `成品 ${idx + 1}`,
                              value: idx,
                            }))}
                          />
                        )}
                        <Segmented
                          size="small"
                          value={rightViewMode}
                          onChange={(val) =>
                            setRightViewMode(val as 'single' | 'gallery')
                          }
                          options={[
                            { label: '单篇精审', value: 'single' },
                            {
                              label: `穿搭精选画廊 (${sortedPosts.length}/${maxSlots})`,
                              value: 'gallery',
                            },
                          ]}
                        />
                      </Space>
                    )}
                  </Flex>
                  {generatingPost && (
                    <Text type="secondary" style={{ fontSize: 12 }}>
                      {postGenMode === 'grid'
                        ? '正在基于 16:9 多视图生成 4K 2×2 四宫格母版，执行无损去缝裁切 4 张 3:4 成图（1440×1920）并撰写质检文案...'
                        : '正在基于唯一 16:9 多视图并发直出 4 张 3:4 4K 实拍成图（1440×1920）并撰写质检文案...'}
                    </Text>
                  )}
                </Flex>
              ) : (
                sortedPosts.length > 0 && (
                  <Flex
                    justify="space-between"
                    align="center"
                    wrap="wrap"
                    gap={8}
                    style={{ marginBottom: 12 }}
                  >
                    {sortedPosts.length > 1 ? (
                      <Segmented
                        size="small"
                        value={
                          forcedPost
                            ? Math.max(
                                0,
                                sortedPosts.findIndex(
                                  (p) => p.id === forcedPost.id,
                                ),
                              )
                            : safePostIdx
                        }
                        onChange={(val) => {
                          const targetPost = sortedPosts[Number(val)];
                          if (forcedPost !== undefined) {
                            if (targetPost) onSelectPost?.(targetPost);
                          } else {
                            setActivePostIdx(Number(val));
                          }
                        }}
                        options={sortedPosts.map((p, idx) => ({
                          label: `槽位 ${p.slotIndex || idx + 1}`,
                          value: idx,
                        }))}
                      />
                    ) : (
                      <span />
                    )}
                    <Segmented
                      size="small"
                      value={rightViewMode}
                      onChange={(val) =>
                        setRightViewMode(val as 'single' | 'gallery')
                      }
                      options={[
                        { label: '单篇精审', value: 'single' },
                        {
                          label: `穿搭精选画廊 (${sortedPosts.length}/${maxSlots})`,
                          value: 'gallery',
                        },
                      ]}
                    />
                  </Flex>
                )
              )}

            {rightViewMode === 'gallery' && !isSalvageMode ? (
              <JdOutfitSelectionGallery
                sku={sku}
                posts={sortedPosts}
                activePostId={activePost?.id}
                maxSlots={maxSlots}
                canAudit={access.canAuditData}
                auditingPostId={galleryAuditingId}
                onSelectPost={(targetPost, switchToSingle) => {
                  const foundIdx = sortedPosts.findIndex(
                    (p) => p.id === targetPost.id,
                  );
                  if (forcedPost !== undefined) {
                    onSelectPost?.(targetPost);
                  } else if (foundIdx >= 0) {
                    setActivePostIdx(foundIdx);
                  }
                  if (switchToSingle) {
                    setRightViewMode('single');
                  }
                }}
                onAuditPost={async (targetPost, status) => {
                  if (!targetPost.id || galleryAuditingId) return;
                  setGalleryAuditingId(targetPost.id);
                  try {
                    await jdApi.auditJdItem(
                      'graphic',
                      targetPost.id,
                      status,
                      status === 'approved' ? '审核通过' : '穿搭画廊复核驳回',
                      status === 'approved' ? 'normal' : 'rejected',
                    );
                    message.success(
                      status === 'approved'
                        ? `槽位 #${targetPost.slotIndex || ''} 已通过`
                        : `槽位 #${targetPost.slotIndex || ''} 已驳回`,
                    );
                    onSkuChange?.();
                    await invalidateAuditRelated();
                  } catch (e: unknown) {
                    message.error(
                      e instanceof Error ? e.message : '提交审核结果失败',
                    );
                  } finally {
                    setGalleryAuditingId(null);
                  }
                }}
              />
            ) : (
              <>
                {/* 1. 固定 4 列网格平铺 3:4 竖版成品单图（纯净画面无序号/进度条，超过 3 张时允许单张删除） */}
            {finishedImages.length > 0 ? (
              <JdImagePreviewGroup rawUrls={finishedImageUrls}>
                <div
                  style={{
                    display: 'grid',
                    gridTemplateColumns: 'repeat(4, minmax(0, 1fr))',
                    gap: 14,
                  }}
                >
                  {finishedImages.map((img) => {
                    const canDeleteSingle =
                      !isSalvageMode &&
                      Boolean(activePost?.id && img.mediaFile) &&
                      finishedImages.length > 3;
                    return (
                      <div
                        key={img.key}
                        style={{
                          position: 'relative',
                          aspectRatio: '3 / 4',
                          borderRadius: 10,
                          overflow: 'hidden',
                          border: `1px solid ${token.colorBorderSecondary}`,
                          background: token.colorFillQuaternary,
                        }}
                      >
                        <JdGridPreviewImage rawUrl={img.url} />
                        {canDeleteSingle && (
                          <Tooltip title="删除此图（最少保留 3 张）">
                            <button
                              type="button"
                              aria-label="删除成品图"
                              disabled={Boolean(deletingMediaKey)}
                              onClick={(ev) => {
                                ev.stopPropagation();
                                confirmDeleteFinishedImage(img);
                              }}
                              style={{
                                position: 'absolute',
                                top: 8,
                                right: 8,
                                width: 24,
                                height: 24,
                                borderRadius: 999,
                                border: 'none',
                                background: 'rgba(15, 23, 42, 0.56)',
                                color: '#ffffff',
                                cursor: deletingMediaKey
                                  ? 'not-allowed'
                                  : 'pointer',
                                display: 'inline-flex',
                                alignItems: 'center',
                                justifyContent: 'center',
                                padding: 0,
                                zIndex: 2,
                              }}
                            >
                              {deletingMediaKey === img.key ? (
                                <LoadingOutlined style={{ fontSize: 12 }} />
                              ) : (
                                <CloseOutlined style={{ fontSize: 11 }} />
                              )}
                            </button>
                          </Tooltip>
                        )}
                      </div>
                    );
                  })}
                </div>
              </JdImagePreviewGroup>
            ) : (
              <div
                style={{
                  display: 'grid',
                  gridTemplateColumns: 'repeat(4, minmax(0, 1fr))',
                  gap: 14,
                }}
              >
                {PLACEHOLDER_SLOTS.map((slotKey) => (
                  <Flex
                    key={slotKey}
                    vertical
                    align="center"
                    justify="center"
                    gap={6}
                    style={{
                      position: 'relative',
                      aspectRatio: '3 / 4',
                      borderRadius: 10,
                      border: `1px dashed ${token.colorBorderSecondary}`,
                      background: token.colorFillQuaternary,
                      color: token.colorTextTertiary,
                      padding: 12,
                      textAlign: 'center',
                    }}
                  >
                    <PictureOutlined
                      style={{ fontSize: 22, color: token.colorTextQuaternary }}
                    />
                    <Text
                      style={{
                        fontSize: 12.5,
                        color: token.colorTextTertiary,
                      }}
                    >
                      待生成成品图
                    </Text>
                  </Flex>
                ))}
              </div>
            )}

            {/* 2. 结构化种草标题与分段正文编修卡 */}
            <JdSeedPostCopyCard
              post={activePost}
              sku={sku}
              isSalvageMode={isSalvageMode}
              editable={Boolean(editableImages && !isSalvageMode)}
              onPostSaved={() => onSkuChange?.()}
            />

            {/* 3. 右栏宽屏 AI 编排提示词工作台（承接左栏释放出的底层 Prompt 并填补右侧留白） */}
            {sku?.id && !isSalvageMode && (
              <JdGraphicPromptWorkspaceCard
                skuId={sku.id}
                contentId={activePost?.id}
                slotIndex={
                  activePost?.slotIndex ||
                  (forcedPost !== undefined ? 1 : selectedSlot)
                }
                postMode={postGenMode}
                envMode={envMode}
                orchestrateTriggered={isRecipeOrchestrated}
                onTriggerOrchestrate={handleTriggerOrchestrate}
                onOpenPromptPreview={() => {
                  handleTriggerOrchestrate();
                  setPromptPreviewOpen(true);
                }}
              />
            )}
              </>
            )}
          </div>
        </Col>
      </Row>

      {effectiveFooterExtra && (
        <div
          style={{
            position: 'fixed',
            right: 32,
            bottom: 24,
            zIndex: 50,
          }}
        >
          {effectiveFooterExtra}
        </div>
      )}

      <JdPromptPreviewModal
        open={promptPreviewOpen}
        skuId={sku?.id}
        skuName={displayTitle}
        multiviewUrl={sku?.multiview?.url}
        slotIndex={selectedSlot}
        mode={postGenMode}
        onModeChange={handlePostGenModeChange}
        envMode={envMode}
        onEnvModeChange={setEnvMode}
        onClose={() => setPromptPreviewOpen(false)}
      />

      <JdVisualAssetLibraryDrawer
        open={assetDrawerState.open}
        initialKind={assetDrawerState.kind}
        initialCatL3={sku?.catL3}
        onClose={() => setAssetDrawerState({ open: false })}
      />

      <JdGraphicRejectModal
        open={rejectModalOpen}
        item={activePost}
        loading={auditingPost}
        onCancel={() => setRejectModalOpen(false)}
        onConfirm={(payload) => handleInlineAudit('rejected', payload)}
      />

      <Modal
        centered
        destroyOnHidden
        width={540}
        open={Boolean(deletePanelModal)}
        title={`删除成品第 ${deletePanelModal?.panelIndex || ''} 格并处置绑定动作`}
        okText="确认删除并提交处置"
        cancelText="取消"
        confirmLoading={Boolean(deletingMediaKey)}
        okButtonProps={{ danger: true }}
        onCancel={() => {
          if (!deletingMediaKey) setDeletePanelModal(null);
        }}
        onOk={() => void handleConfirmDeletePanel()}
      >
        {deletePanelModal && (
          <Flex vertical gap={12}>
            <Flex gap={12} align="center">
              <div
                style={{
                  width: 84,
                  height: 112,
                  borderRadius: 8,
                  overflow: 'hidden',
                  border: `1px solid ${token.colorBorderSecondary}`,
                  flexShrink: 0,
                  background: token.colorFillQuaternary,
                }}
              >
                <img
                  src={deletePanelModal.target.url}
                  alt="待删成品图"
                  style={{ width: '100%', height: '100%', objectFit: 'cover' }}
                />
              </div>
              <div style={{ fontSize: 16, color: token.colorTextTertiary }}>
                →
              </div>
              {deletePanelModal.loading ? (
                <Text type="secondary" style={{ fontSize: 12.5 }}>
                  正在反查第 {deletePanelModal.panelIndex} 格绑定动作线稿...
                </Text>
              ) : deletePanelModal.poseAsset ? (
                <Flex
                  align="center"
                  gap={10}
                  style={{
                    flex: 1,
                    minWidth: 0,
                    padding: '8px 10px',
                    borderRadius: 8,
                    background: token.colorFillQuaternary,
                    border: `1px solid ${token.colorBorderSecondary}`,
                  }}
                >
                  {deletePanelModal.poseAsset.fileUrl && (
                    <img
                      src={buildJdThumbImageUrl(
                        deletePanelModal.poseAsset.fileUrl,
                      )}
                      alt={deletePanelModal.poseUid}
                      onError={(e) => {
                        e.currentTarget.src = JD_IMAGE_FALLBACK_DATA_URI;
                      }}
                      style={{
                        width: 60,
                        height: 80,
                        borderRadius: 6,
                        objectFit: 'contain',
                        background: '#ffffff',
                        flexShrink: 0,
                      }}
                    />
                  )}
                  <div style={{ minWidth: 0, flex: 1 }}>
                    <Text strong style={{ display: 'block', fontSize: 13 }}>
                      {deletePanelModal.poseAsset.title ||
                        deletePanelModal.poseUid}
                    </Text>
                    <Text type="secondary" style={{ fontSize: 11.5 }}>
                      编号：{deletePanelModal.poseUid}
                      {deletePanelModal.poseAsset.posePool
                        ? ` · 池位：${deletePanelModal.poseAsset.posePool}`
                        : ''}
                    </Text>
                  </div>
                </Flex>
              ) : (
                <Text type="secondary" style={{ fontSize: 12.5 }}>
                  删除后将保留其余成品图（最少需保留 3 张）；历史旧稿未记录动作配方或该动作已被删除。
                </Text>
              )}
            </Flex>

            <Text type="secondary" style={{ fontSize: 12 }}>
              确认删除后将从数据库、本地磁盘（含四宫格母版拼图）与云端存储彻底物理清除，不可恢复；删除结果将自动回传至审核日志以便后续优化排查。
            </Text>

            <Radio.Group
              value={deletePanelModal.disposition}
              onChange={(e) =>
                setDeletePanelModal((prev) =>
                  prev ? { ...prev, disposition: e.target.value } : prev,
                )
              }
              style={{ display: 'flex', flexDirection: 'column', gap: 8 }}
            >
              <Radio value="keep">
                仅删这张成图（动作线稿保留在库中，默认）
              </Radio>
              <Radio
                value="needs_adjust"
                disabled={!deletePanelModal.poseAsset}
              >
                删图并将该动作移入「待调整池」（暂停自动调度，后续优化）
              </Radio>
              <Radio
                value="delete_asset"
                disabled={!deletePanelModal.poseAsset}
              >
                删图并永久删除该动作线稿（彻底从库与磁盘淘汰）
              </Radio>
            </Radio.Group>

            <Input
              maxLength={120}
              placeholder="可选：补充删图原因，如动作别扭/腿部悬空/比例失真"
              value={deletePanelModal.adjustNote}
              onChange={(e) =>
                setDeletePanelModal((prev) =>
                  prev ? { ...prev, adjustNote: e.target.value } : prev,
                )
              }
            />
          </Flex>
        )}
      </Modal>
    </div>
  );
};
