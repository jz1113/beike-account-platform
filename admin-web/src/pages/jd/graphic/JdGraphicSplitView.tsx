import {
  ArrowLeftOutlined,
  CheckOutlined,
  CodeOutlined,
  DeleteOutlined,
  FileTextOutlined,
} from '@ant-design/icons';
import { useQueryClient } from '@tanstack/react-query';
import { history, useAccess } from '@umijs/max';
import {
  App,
  Button,
  Drawer,
  Flex,
  Grid,
  Row,
  Segmented,
  Space,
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
import { jdApi } from '@/services/manage/jd';
import type {
  JdContentItem,
  JdFilteredImageEntry,
  JdSkuPoolItem,
} from '@/services/manage/types';
import { JdAuditFeedbackLogDrawer } from './JdAuditFeedbackLogDrawer';
import { JdGraphicDeletePanelModal } from './JdGraphicDeletePanelModal';
import { JdGraphicLeftPane } from './JdGraphicLeftPane';
import { JdGraphicPromptWorkspaceCard } from './JdGraphicPromptWorkspaceCard';
import {
  type JdGraphicRejectConfirmPayload,
  JdGraphicRejectModal,
} from './JdGraphicRejectModal';
import { JdGraphicRightPane } from './JdGraphicRightPane';
import { JdPromptPreviewModal } from './JdPromptPreviewModal';
import { JdVisualAssetLibraryDrawer } from './JdVisualAssetLibraryDrawer';
import {
  cleanFilterSummaryText,
  cleanMultiviewSummary,
  type DeletePanelModalState,
  extractFinishedImages,
  type FinishedImageItem,
  type JdPartitionedImages,
  type JdRecipeSkipState,
  partitionCollectedImages,
  reduceRecipeSkipState,
  resolvePanelIndex,
  shouldIgnoreAuditHotkey,
} from './jdGraphicSplitHelpers';
import { buildCleanJdSpecRows } from './jdSkuSpecCleaner';

const { Text } = Typography;

export {
  extractFinishedImages,
  type FinishedImageItem,
  type JdPartitionedImages,
  type JdRecipeSkipState,
  partitionCollectedImages,
  reduceRecipeSkipState,
};

export interface JdSalvageResolvedPayload {
  action: 'salvaged' | 'abandoned' | 'multiview_accepted';
  skuId: number;
  keptCount?: number;
  item?: JdSkuPoolItem;
}

export interface JdGraphicSplitViewProps {
  /** 纯净审核模式：一屏双栏独立滚动、顶部全局工具栏、右栏内嵌吸底审核栏、生成溯源抽屉 */
  auditMode?: boolean;
  /** 允许审核态页内微调文案 */
  editableCopy?: boolean;
  /** 纯净审核模式全局顶栏左侧区（返回 + 待审翻页 + 质检指标） */
  auditToolbarLeft?: React.ReactNode;
  /** 纯净审核模式全局顶栏右侧扩展 */
  auditToolbarExtra?: React.ReactNode;
  /** 纯净审核模式右栏内嵌吸底审核操作栏 */
  auditDecisionBar?: React.ReactNode;
  /** 纯净审核模式打开审核日志抽屉（不传时使用内置抽屉） */
  onOpenAuditLog?: () => void;
  /** 审核日志角标数量 */
  auditLogCount?: number;
  /** 左栏底部辅助工具栏扩展按钮 */
  auditLeftBottomExtra?: React.ReactNode;
  /** 受控「生成溯源」抽屉打开状态 */
  traceDrawerOpen?: boolean;
  onTraceDrawerOpenChange?: (open: boolean) => void;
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

/**
 * 京东图文极简左右分栏视图（详情查看与极简审核共用）。
 */
export const JdGraphicSplitView: React.FC<JdGraphicSplitViewProps> = ({
  auditMode = false,
  editableCopy = false,
  auditToolbarLeft,
  auditToolbarExtra,
  auditDecisionBar,
  onOpenAuditLog,
  auditLogCount,
  auditLeftBottomExtra,
  traceDrawerOpen,
  onTraceDrawerOpenChange,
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
  const screens = Grid.useBreakpoint();
  const isDesktopSplit = Boolean(screens.lg);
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
  const [acceptingMultiview, setAcceptingMultiview] = useState(false);
  const [generatingPost, setGeneratingPost] = useState(false);
  const [deletingMediaKey, setDeletingMediaKey] = useState('');
  const [deletePanelModal, setDeletePanelModal] =
    useState<DeletePanelModalState | null>(null);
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
  const [feedbackLogOpen, setFeedbackLogOpen] = useState(false);
  const [internalTraceOpen, setInternalTraceOpen] = useState(false);
  const effectiveTraceOpen = traceDrawerOpen ?? internalTraceOpen;
  const setTraceOpen = (next: boolean) => {
    setInternalTraceOpen(next);
    onTraceDrawerOpenChange?.(next);
  };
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
      const res = await jdApi.filterJdSkuImages(sku.id, { mode: 'ai' });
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
    const entries: JdFilteredImageEntry[] = partitioned.kept.map((e) =>
      selectedSet.has(e.url)
        ? {
            ...e,
            status: 'kept' as const,
            role: e.url === effectivePrimary ? 'primary' : 'detail',
          }
        : {
            ...e,
            status: 'rejected' as const,
            role: '',
            reason: '人工回捞剔除',
          },
    );
    setSavingFilter(true);
    try {
      const detail = await jdApi.updateJdSkuImageFilter(sku.id, { entries });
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
      if (uploadInputRef.current) uploadInputRef.current.value = '';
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
      if (uploadInputRef.current) uploadInputRef.current.value = '';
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
            if (onBack) onBack();
            else history.push('/jd/graphic?tab=salvage');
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

  const handleAcceptMultiview = async () => {
    if (!sku?.id || acceptingMultiview) return;
    setAcceptingMultiview(true);
    try {
      const res = await jdApi.acceptJdSkuMultiview(sku.id);
      void Promise.all([
        queryClient.invalidateQueries({
          queryKey: ['jd-graphic-preview-prompt', sku.id],
        }),
        queryClient.invalidateQueries({ queryKey: ['jd-graphic-skus'] }),
        queryClient.invalidateQueries({
          queryKey: ['jd-graphic-salvage-skus'],
        }),
        queryClient.invalidateQueries({
          queryKey: ['jd-graphic-production-skus'],
        }),
        queryClient.invalidateQueries({ queryKey: ['jd-summary', 'graphic'] }),
      ]);
      if (onSalvageResolved) {
        await onSalvageResolved({
          action: 'multiview_accepted',
          skuId: sku.id,
          item: res.detail?.item,
        });
      } else {
        message.success('已采用该多视图并放行返回制作池');
        onSkuChange?.(res.detail?.item);
      }
    } catch (e: unknown) {
      message.error(
        e instanceof Error ? e.message : '采用多视图返回制作池失败',
      );
    } finally {
      setAcceptingMultiview(false);
    }
  };

  const handleGenerateAutoPost = async () => {
    if (!sku?.id) return;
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

  const handleRegenerateOccupiedSlot = async () => {
    if (!sku?.id) return;
    setGeneratingPost(true);
    try {
      const res = await jdApi.generateJdAutoPost(sku.id, {
        slotIndex: selectedSlot,
        autoBuildMultiview: true,
        aspectRatio: '3:4',
        mode: postGenMode,
        envMode,
        forceRegenerate: true,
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
      queryClient.invalidateQueries({
        queryKey: ['jd-graphic-audit-feedback'],
      }),
      queryClient.invalidateQueries({ queryKey: ['jd-graphic-visual-assets'] }),
      queryClient.invalidateQueries({ queryKey: ['bizDashboard'] }),
    ]);
  };

  const handleConfirmDeletePanel = async () => {
    if (
      !deletePanelModal ||
      !activePost?.id ||
      !deletePanelModal.target.mediaFile
    ) {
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
    const panelIndex = resolvePanelIndex(target, finishedImages);
    setDeletePanelModal({
      target,
      panelIndex,
      loading: false,
      poseUid: '',
      poseAsset: null,
      disposition: 'keep',
      adjustNote: '',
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
                forceRegenerate: true,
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
          icon={<FileTextOutlined />}
          style={{ height: 36, borderRadius: 8, fontWeight: 500 }}
          onClick={() => setFeedbackLogOpen(true)}
        >
          审核与删图日志
        </Button>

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
          disabled={activePost.auditStatus === 'approved'}
          style={{
            minWidth: 84,
            height: 36,
            borderRadius: 8,
            fontWeight: 500,
          }}
          onClick={() =>
            void handleInlineAudit('approved', undefined, 'normal')
          }
        >
          {activePost.auditStatus === 'approved' ? '已通过' : '通过'}
        </Button>
      </Space>
    ) : null;

  const effectiveFooterExtra =
    footerExtra ??
    (isSalvageMode ? (
      <Space size={10}>
        {access.canDeleteData && (
          <Button
            color="red"
            variant="solid"
            icon={<DeleteOutlined />}
            loading={deletingSalvageSku}
            disabled={
              savingFilter || uploadingSalvage || Boolean(transitioning)
            }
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
        )}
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
    ) : editableImages && sku?.id && mvFailed ? (
      <Space size={10}>
        {access.canDeleteData && (
          <Button
            color="red"
            variant="solid"
            icon={<DeleteOutlined />}
            loading={deletingSalvageSku}
            disabled={
              generatingMultiview ||
              acceptingMultiview ||
              Boolean(transitioning)
            }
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
        )}
        {multiview?.url ? (
          <Button
            color="green"
            variant="solid"
            icon={<CheckOutlined />}
            loading={acceptingMultiview}
            disabled={
              deletingSalvageSku ||
              generatingMultiview ||
              Boolean(transitioning)
            }
            onClick={() => void handleAcceptMultiview()}
            style={{
              minWidth: 172,
              height: 36,
              borderRadius: 8,
              fontWeight: 500,
            }}
          >
            能用 · 采用返回制作池
          </Button>
        ) : (
          <Button
            type="primary"
            loading={generatingMultiview}
            disabled={
              totalRawImages === 0 ||
              deletingSalvageSku ||
              Boolean(transitioning)
            }
            onClick={() => void handleGenerateMultiview()}
            style={{
              minWidth: 148,
              height: 36,
              borderRadius: 8,
              fontWeight: 500,
            }}
          >
            重新生成多视图
          </Button>
        )}
      </Space>
    ) : (
      inlineAuditFooter
    ));

  const resolvedAuditActivePostIdx = forcedPost
    ? Math.max(
        0,
        sortedPosts.findIndex((p) => p.id === forcedPost.id),
      )
    : safePostIdx;

  const handleInlineAuditRef = useRef(handleInlineAudit);
  handleInlineAuditRef.current = handleInlineAudit;

  useEffect(() => {
    if (
      typeof window === 'undefined' ||
      !auditMode ||
      auditDecisionBar ||
      isSalvageMode ||
      !access.canAuditData ||
      !activePost?.id
    ) {
      return undefined;
    }
    const handleKeyDown = (ev: KeyboardEvent) => {
      const target = ev.target as HTMLElement | null;
      const hasDomOverlay = Boolean(
        document.querySelector(
          '.ant-modal-wrap:not([style*="display: none"]), .ant-image-preview-operations, .ant-image-preview-body',
        ),
      );
      if (
        shouldIgnoreAuditHotkey({
          metaKey: ev.metaKey,
          ctrlKey: ev.ctrlKey,
          altKey: ev.altKey,
          targetTagName: target?.tagName,
          isContentEditable: Boolean(target?.isContentEditable),
          isInsideInputLike: Boolean(
            target?.closest?.(
              'input, textarea, select, [contenteditable="true"]',
            ),
          ),
          modalOrDrawerOpen:
            rejectModalOpen ||
            feedbackLogOpen ||
            effectiveTraceOpen ||
            promptPreviewOpen ||
            assetDrawerState.open ||
            Boolean(deletePanelModal),
          hasDomOverlay,
          submitting: auditingPost,
        })
      ) {
        return;
      }
      const lower = ev.key.toLowerCase();
      if (lower === 'r') {
        if (activePost.auditStatus !== 'rejected') {
          ev.preventDefault();
          setRejectModalOpen(true);
        }
      } else if (lower === 'a') {
        if (activePost.auditStatus !== 'approved') {
          ev.preventDefault();
          void handleInlineAuditRef.current('approved', undefined, 'normal');
        }
      }
    };
    window.addEventListener('keydown', handleKeyDown);
    return () => window.removeEventListener('keydown', handleKeyDown);
  }, [
    auditMode,
    auditDecisionBar,
    isSalvageMode,
    access.canAuditData,
    activePost?.id,
    activePost?.auditStatus,
    auditingPost,
    rejectModalOpen,
    feedbackLogOpen,
    effectiveTraceOpen,
    promptPreviewOpen,
    assetDrawerState.open,
    deletePanelModal,
  ]);

  const resolvedAuditToolbarLeft =
    auditToolbarLeft ??
    (auditMode && onBack ? (
      <Button
        size="small"
        type="text"
        icon={<ArrowLeftOutlined />}
        style={{ paddingInline: 4, fontSize: 12.5 }}
        onClick={onBack}
      >
        制作池
      </Button>
    ) : undefined);

  const resolvedAuditDecisionBar =
    auditDecisionBar ??
    (auditMode && !isSalvageMode && access.canAuditData && activePost?.id ? (
      <Flex justify="space-between" align="center" wrap="wrap" gap={10}>
        <Text type="secondary" style={{ fontSize: 11.5 }}>
          快捷键：R 驳回 · A 通过
        </Text>

        <Space size={10}>
          <Button
            color="red"
            variant="solid"
            disabled={auditingPost || activePost.auditStatus === 'rejected'}
            style={{
              minWidth: 86,
              height: 34,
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
            disabled={activePost.auditStatus === 'approved'}
            style={{
              minWidth: 86,
              height: 34,
              borderRadius: 8,
              fontWeight: 500,
            }}
            onClick={() =>
              void handleInlineAudit('approved', undefined, 'normal')
            }
          >
            {activePost.auditStatus === 'approved' ? '已通过' : '通过'}
          </Button>
        </Space>
      </Flex>
    ) : undefined);

  const auditModeBottomBar =
    auditMode && resolvedAuditDecisionBar ? (
      <div
        style={{
          flexShrink: 0,
          marginTop: isDesktopSplit ? 10 : 14,
          padding: '10px 14px',
          borderRadius: 10,
          border: `1px solid ${token.colorBorderSecondary}`,
          background: token.colorBgContainer,
          boxShadow: isDesktopSplit
            ? '0 -4px 14px rgba(15, 23, 42, 0.04)'
            : '0 6px 20px rgba(15, 23, 42, 0.08)',
          ...(isDesktopSplit
            ? {}
            : { position: 'sticky', bottom: 8, zIndex: 20 }),
        }}
      >
        {resolvedAuditDecisionBar}
      </div>
    ) : undefined;

  const resolvedOpenAuditLog =
    onOpenAuditLog ?? (() => setFeedbackLogOpen(true));

  const auditModeLeftBottomBar = auditMode ? (
    <div
      style={{
        flexShrink: 0,
        marginTop: isDesktopSplit ? 10 : 12,
        padding: '10px 12px',
        borderRadius: 10,
        border: `1px solid ${token.colorBorderSecondary}`,
        background: token.colorBgContainer,
        boxShadow: isDesktopSplit
          ? '0 -4px 14px rgba(15, 23, 42, 0.04)'
          : undefined,
      }}
    >
      <Flex align="center" gap={8}>
        {sku?.id && (
          <Button
            icon={<CodeOutlined />}
            style={{
              flex: 1,
              height: 34,
              borderRadius: 8,
              fontSize: 12.5,
              fontWeight: 500,
            }}
            onClick={() => {
              handleTriggerOrchestrate();
              setTraceOpen(true);
            }}
          >
            提示词与母版
          </Button>
        )}
        <Button
          icon={<FileTextOutlined />}
          style={{
            flex: 1,
            height: 34,
            borderRadius: 8,
            fontSize: 12.5,
            fontWeight: 500,
          }}
          onClick={resolvedOpenAuditLog}
        >
          审核日志
          {(auditLogCount ?? 0) > 0 ? ` (${auditLogCount})` : ''}
        </Button>
        {auditLeftBottomExtra}
      </Flex>
    </div>
  ) : undefined;

  return (
    <div
      style={
        auditMode
          ? isDesktopSplit
            ? {
                width: '100%',
                height: 'calc(100vh - 104px)',
                minHeight: 560,
                display: 'flex',
                flexDirection: 'column',
                gap: 10,
                padding: '0 2px',
              }
            : {
                width: '100%',
                display: 'flex',
                flexDirection: 'column',
                gap: 10,
                padding: '0 2px 16px',
              }
          : {
              width: '100%',
              marginTop: -12,
              padding: effectiveFooterExtra ? '0 4px 88px' : '0 4px 36px',
            }
      }
    >
      {auditMode && (
        <Flex
          justify="space-between"
          align="center"
          wrap="wrap"
          gap={8}
          style={{
            flexShrink: 0,
            padding: '7px 12px',
            borderRadius: 10,
            border: `1px solid ${token.colorBorderSecondary}`,
            background: token.colorBgContainer,
          }}
        >
          <Flex align="center" gap={8} wrap="wrap">
            {resolvedAuditToolbarLeft}
          </Flex>

          <Flex align="center" gap={8} wrap="wrap">
            {sortedPosts.length > 1 && (
              <Segmented
                size="small"
                value={resolvedAuditActivePostIdx}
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
            )}
            {sortedPosts.length > 0 && (
              <Segmented
                size="small"
                value={rightViewMode}
                onChange={(val) =>
                  setRightViewMode(val as 'single' | 'gallery')
                }
                options={[
                  { label: '单篇精审', value: 'single' },
                  {
                    label: `穿搭画廊 (${sortedPosts.length}/${maxSlots})`,
                    value: 'gallery',
                  },
                ]}
              />
            )}
            {auditToolbarExtra}
          </Flex>
        </Flex>
      )}

      <Row
        gutter={[20, 16]}
        style={
          auditMode && isDesktopSplit
            ? { flex: 1, minHeight: 0, overflow: 'hidden' }
            : undefined
        }
      >
        <JdGraphicLeftPane
          auditMode={auditMode}
          leftColStyle={
            auditMode && isDesktopSplit
              ? { height: '100%', minHeight: 0 }
              : undefined
          }
          leftScrollStyle={
            auditMode && isDesktopSplit
              ? {
                  minHeight: 0,
                  overflowY: 'auto',
                  overflowX: 'hidden',
                  paddingRight: 2,
                }
              : undefined
          }
          leftBottomBar={auditModeLeftBottomBar}
          sku={sku}
          fallbackItem={fallbackItem}
          headerExtra={headerExtra}
          displayTitle={displayTitle}
          displaySkuId={displaySkuId}
          displayPrice={displayPrice}
          categoryText={categoryText}
          rightViewMode={rightViewMode}
          onToggleRightViewMode={() =>
            setRightViewMode((prev) =>
              prev === 'gallery' ? 'single' : 'gallery',
            )
          }
          sortedPostsCount={sortedPosts.length}
          maxSlots={maxSlots}
          cleanedSpecs={cleanedSpecs}
          specRows={specRows}
          visibleSpecRows={visibleSpecRows}
          specSearch={specSearch}
          onSpecSearchChange={setSpecSearch}
          specExpanded={specExpanded}
          onToggleSpecExpanded={() => setSpecExpanded((prev) => !prev)}
          partitioned={partitioned}
          isSalvageMode={isSalvageMode}
          salvageBusy={salvageBusy}
          salvageSelectedUrls={salvageSelectedUrls}
          salvagePrimaryUrl={salvagePrimaryUrl}
          onSetSalvagePrimaryUrl={setSalvagePrimaryUrl}
          onToggleSalvageSelect={toggleSalvageSelect}
          salvageDragActive={salvageDragActive}
          setSalvageDragActive={setSalvageDragActive}
          uploadingSalvage={uploadingSalvage}
          uploadInputRef={uploadInputRef}
          onUploadSalvageRefImages={(files) =>
            void handleUploadSalvageRefImages(files)
          }
          collectedImages={collectedImages}
          totalRawImages={totalRawImages}
          cleanFilterSummary={cleanFilterSummary}
          editableImages={editableImages}
          filtering={filtering}
          savingFilter={savingFilter}
          onRunAiFilter={() => void handleRunAiFilter()}
          onSetPrimaryImage={handleSetPrimaryImage}
          onRejectImage={handleRejectImage}
          mvReady={mvReady}
          mvGenerating={mvGenerating}
          mvFailed={mvFailed}
          generatingMultiview={generatingMultiview}
          acceptingMultiview={acceptingMultiview}
          generatingPost={generatingPost}
          cleanMvSummary={cleanMvSummary}
          onGenerateMultiview={() => void handleGenerateMultiview()}
          onAcceptMultiview={() => void handleAcceptMultiview()}
          activePostId={activePost?.id}
          activeRecipeSlot={activeRecipeSlot}
          envMode={envMode}
          onEnvModeChange={setEnvMode}
          onRecipeSkipStateChange={handleRecipeSkipStateChange}
          isRecipeOrchestrated={isRecipeOrchestrated}
          onTriggerOrchestrate={handleTriggerOrchestrate}
          onOpenAssetLibrary={(kind) =>
            setAssetDrawerState({
              open: true,
              kind: kind || 'ALL',
            })
          }
        />

        <JdGraphicRightPane
          auditMode={auditMode}
          editableCopy={editableCopy}
          rightColStyle={
            auditMode && isDesktopSplit
              ? { height: '100%', minHeight: 0 }
              : undefined
          }
          rightScrollStyle={
            auditMode && isDesktopSplit
              ? { overflowY: 'auto', minHeight: 0, paddingRight: 4 }
              : undefined
          }
          rightBottomBar={auditModeBottomBar}
          sku={sku}
          forcedPost={forcedPost}
          activePost={activePost}
          sortedPosts={sortedPosts}
          safePostIdx={safePostIdx}
          onChangeActivePostIdx={setActivePostIdx}
          onSelectPost={onSelectPost}
          editableImages={editableImages}
          isSalvageMode={isSalvageMode}
          rightViewMode={rightViewMode}
          onChangeRightViewMode={setRightViewMode}
          maxSlots={maxSlots}
          selectedSlot={selectedSlot}
          onChangeSelectedSlot={setSelectedSlot}
          occupiedSlotMap={occupiedSlotMap}
          postGenMode={postGenMode}
          onChangePostGenMode={handlePostGenModeChange}
          envMode={envMode}
          generatingPost={generatingPost}
          generatingMultiview={generatingMultiview}
          savingFilter={savingFilter}
          filtering={filtering}
          mvReady={mvReady}
          totalRawImages={totalRawImages}
          recipeSkipState={recipeSkipState}
          isRecipeOrchestrated={isRecipeOrchestrated}
          onTriggerOrchestrate={handleTriggerOrchestrate}
          onOpenPromptPreview={() => setPromptPreviewOpen(true)}
          onGenerateAutoPost={() => void handleGenerateAutoPost()}
          onRegenerateOccupiedSlot={() => void handleRegenerateOccupiedSlot()}
          canAuditData={access.canAuditData}
          galleryAuditingId={galleryAuditingId}
          onGalleryAuditPost={async (targetPost, status) => {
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
          finishedImages={finishedImages}
          finishedImageUrls={finishedImageUrls}
          deletingMediaKey={deletingMediaKey}
          onConfirmDeleteFinishedImage={confirmDeleteFinishedImage}
          onSkuChange={onSkuChange}
        />
      </Row>

      {!auditMode && effectiveFooterExtra && (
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

      {auditMode && sku?.id && (
        <Drawer
          open={effectiveTraceOpen}
          onClose={() => setTraceOpen(false)}
          size={760}
          destroyOnHidden
          title="提示词与母版"
        >
          {effectiveTraceOpen && (
            <JdGraphicPromptWorkspaceCard
              skuId={sku.id}
              contentId={activePost?.id}
              slotIndex={
                activePost?.slotIndex ||
                (forcedPost !== undefined ? 1 : selectedSlot)
              }
              postMode={postGenMode}
              envMode={envMode}
              multiviewUrl={mvReady ? sku.multiview?.url : undefined}
              cleanTraceMode
              orchestrateTriggered={isRecipeOrchestrated}
              onTriggerOrchestrate={handleTriggerOrchestrate}
            />
          )}
        </Drawer>
      )}

      <JdPromptPreviewModal
        open={promptPreviewOpen}
        skuId={sku?.id}
        skuName={displayTitle}
        multiviewUrl={mvReady ? sku?.multiview?.url : undefined}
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

      <JdAuditFeedbackLogDrawer
        open={feedbackLogOpen}
        onClose={() => setFeedbackLogOpen(false)}
      />

      <JdGraphicRejectModal
        open={rejectModalOpen}
        item={activePost}
        loading={auditingPost}
        onCancel={() => setRejectModalOpen(false)}
        onConfirm={(payload) => handleInlineAudit('rejected', payload)}
      />

      <JdGraphicDeletePanelModal
        deletePanelModal={deletePanelModal}
        setDeletePanelModal={setDeletePanelModal}
        deletingMediaKey={deletingMediaKey}
        canAuditData={access.canAuditData}
        onConfirm={() => void handleConfirmDeletePanel()}
      />
    </div>
  );
};
