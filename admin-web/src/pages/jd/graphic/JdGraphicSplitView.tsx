import {
  CheckOutlined,
  CloseOutlined,
  DeleteOutlined,
  LoadingOutlined,
  PictureOutlined,
  PlusOutlined,
  ReloadOutlined,
  RobotOutlined,
  SearchOutlined,
  StarFilled,
  StarOutlined,
  ThunderboltOutlined,
} from '@ant-design/icons';
import { history } from '@umijs/max';
import {
  App,
  Button,
  Col,
  Flex,
  Image,
  Input,
  Row,
  Segmented,
  Select,
  Space,
  Tag,
  Tooltip,
  Typography,
  theme,
} from 'antd';
import dayjs from 'dayjs';
import React, { useEffect, useMemo, useRef, useState } from 'react';
import { buildJdImageUrl, jdApi } from '@/services/manage/jd';
import type {
  JdContentItem,
  JdFilteredImageEntry,
  JdSkuMultiview,
  JdSkuPoolItem,
} from '@/services/manage/types';
import {
  JD_IMAGE_FALLBACK_DATA_URI,
  JdGridPreviewImage,
  JdImagePreviewGroup,
} from './JdSafeImage';

const { Text } = Typography;

const PLACEHOLDER_SLOTS = ['slot-1', 'slot-2', 'slot-3', 'slot-4'] as const;

interface FinishedImageItem {
  key: string;
  url: string;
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

/**
 * 合并采集到的有效 SKU 图片（自动过滤已剔除图，主图置顶，SKU 图优先）。
 */
export function mergeCollectedImages(sku?: JdSkuPoolItem | null): string[] {
  return partitionCollectedImages(sku).kept.map((e) => e.url);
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

function describeMultiviewViews(mv?: JdSkuMultiview | null): string {
  if (!mv) return '待生成';
  const views = mv.verifiedViews || [];
  const hasSide = Boolean(
    mv.hasSide || views.includes('side') || views.includes('angle_45'),
  );
  const hasBack = Boolean(mv.hasBack || views.includes('back'));
  if (hasBack && hasSide) {
    return '正/侧/背三视图';
  }
  if (hasBack) {
    return '正面 + 背面视图';
  }
  if (hasSide) {
    return '正面 + 侧面 · 无背面未造背';
  }
  return '仅正面主视图 · 无背面未造背';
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
  onSalvageResolved,
  onBack,
}) => {
  const { token } = theme.useToken();
  const { message, modal } = App.useApp();
  const [specSearch, setSpecSearch] = useState('');
  const [activePostIdx, setActivePostIdx] = useState(0);
  const [filtering, setFiltering] = useState(false);
  const [savingFilter, setSavingFilter] = useState(false);
  const [generatingMultiview, setGeneratingMultiview] = useState(false);
  const [generatingPost, setGeneratingPost] = useState(false);
  const [selectedSlot, setSelectedSlot] = useState<number>(1);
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
    setActivePostIdx(0);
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

  const allPropEntries = useMemo(
    () => Object.entries(sku?.props || {}),
    [sku?.props],
  );

  const specRows = useMemo(() => {
    const kw = specSearch.trim().toLowerCase();
    return allPropEntries
      .filter(([k, v]) => {
        if (!kw) return true;
        return (
          k.toLowerCase().includes(kw) || String(v).toLowerCase().includes(kw)
        );
      })
      .map(([key, value]) => ({ key, value }));
  }, [allPropEntries, specSearch]);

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

  const handleGenerateMultiview = async () => {
    if (!sku?.id) return;
    setGeneratingMultiview(true);
    try {
      const res = await jdApi.generateJdSkuMultiview(sku.id, {
        labelMode: 'none',
        keepWearer: false,
        reuseIfReady: false,
      });
      message.success('16:9 多视图档案板已生成');
      onSkuChange?.(res.detail?.item);
    } catch (e: unknown) {
      message.error(e instanceof Error ? e.message : '生成 16:9 多视图失败');
    } finally {
      setGeneratingMultiview(false);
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
      });
      const createdSlot = res.content?.slotIndex || selectedSlot;
      pendingPostSwitchRef.current = {
        id: res.content?.id,
        slot: createdSlot,
      };
      if (res.lintReport && !res.lintReport.passed) {
        message.warning(
          `槽位 ${createdSlot} 图文已生成入待审，质检提示：${res.lintReport.errors?.[0] || res.lintReport.status}`,
        );
      } else {
        message.success(
          `槽位 ${createdSlot} 四宫格 3:4 组图与种草文案已生成并入待审队列`,
        );
      }
      onSkuChange?.(res.detail?.item);
    } catch (e: unknown) {
      message.error(e instanceof Error ? e.message : '一键四宫格生成图文失败');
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

  const safePostIdx =
    sortedPosts.length > 0
      ? Math.min(activePostIdx, sortedPosts.length - 1)
      : 0;
  const activePost: JdContentItem | null =
    forcedPost !== undefined ? forcedPost : sortedPosts[safePostIdx] || null;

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
  const postDateTs = activePost?.updatedAt || activePost?.createdAt || 0;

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
    ) : null);

  return (
    <div
      style={{
        marginTop: -12,
        padding: effectiveFooterExtra ? '0 4px 88px' : '0 4px 36px',
      }}
    >
      {/* 去框化左右分栏：大屏以极浅纵向分隔线自然隔开 */}
      <Row gutter={[32, 28]} align="top">
        {/* 左栏：商品名称、价格与 SKU、采集后 SKU 图片、商品参数 */}
        <Col xs={24} lg={9} xl={8}>
          <Flex vertical gap={20}>
            {/* 1. 商品名称 + 价格/SKU/类目 */}
            <div>
              {headerExtra && (
                <div style={{ marginBottom: 8 }}>{headerExtra}</div>
              )}
              <div
                style={{
                  fontSize: 17,
                  fontWeight: 600,
                  lineHeight: 1.5,
                  color: token.colorText,
                  wordBreak: 'break-word',
                }}
              >
                {displayTitle}
              </div>

              <Flex
                align="baseline"
                wrap="wrap"
                gap={14}
                style={{ marginTop: 10 }}
              >
                {displayPrice > 0 && (
                  <span
                    style={{
                      color: '#f2270c',
                      fontWeight: 700,
                      fontVariantNumeric: 'tabular-nums',
                      lineHeight: 1,
                    }}
                  >
                    <span style={{ fontSize: 13 }}>¥</span>
                    <span style={{ fontSize: 19 }}>
                      {displayPrice.toFixed(2)}
                    </span>
                  </span>
                )}
                {displaySkuId && (
                  <Space size={4} align="center">
                    <Text type="secondary" style={{ fontSize: 12.5 }}>
                      SKU:
                    </Text>
                    <Text
                      copyable={{ text: displaySkuId }}
                      style={{
                        fontSize: 13,
                        color: token.colorTextSecondary,
                        fontVariantNumeric: 'tabular-nums',
                      }}
                    >
                      {displaySkuId}
                    </Text>
                  </Space>
                )}
              </Flex>

              {(sku?.brand || categoryText) && (
                <div
                  style={{
                    marginTop: 6,
                    fontSize: 12.5,
                    color: token.colorTextTertiary,
                    lineHeight: 1.5,
                  }}
                >
                  {[sku?.brand, categoryText].filter(Boolean).join(' · ')}
                </div>
              )}
            </div>

            {/* 2. 采集后 SKU 图片（支持 AI 剔除异色/异款/重复图及人工无损微调） */}
            <div>
              <Flex
                justify="space-between"
                align="center"
                wrap="wrap"
                gap={8}
                style={{ marginBottom: 10 }}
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
                      marginBottom: 12,
                      padding: '10px 12px',
                      borderRadius: 8,
                      background: token.gold1,
                      color: token.colorText,
                      fontSize: 12,
                      lineHeight: 1.55,
                    }}
                  >
                    <div style={{ fontWeight: 600, color: token.orange8 }}>
                      AI 未找到符合当前 SKU 规格的图片 · 已保留全部原图待回捞
                    </div>
                    {partitioned.summary && (
                      <div
                        style={{
                          marginTop: 2,
                          color: token.colorTextSecondary,
                        }}
                      >
                        {partitioned.summary}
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
                partitioned.summary &&
                partitioned.filterStatus !== 'none' && (
                  <div
                    style={{
                      marginBottom: 10,
                      fontSize: 12,
                      color: token.colorTextSecondary,
                      lineHeight: 1.5,
                    }}
                  >
                    {partitioned.summary}
                    {partitioned.filterModel
                      ? ` · ${partitioned.filterModel}`
                      : ''}
                  </div>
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
                        'repeat(auto-fill, minmax(84px, 1fr))',
                      gap: 10,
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
                                    isPrimary ? '当前回捞主图' : '设为回捞主图'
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
                                      cursor: isPrimary ? 'default' : 'pointer',
                                      display: 'inline-flex',
                                      alignItems: 'center',
                                      gap: 2,
                                    }}
                                  >
                                    {isPrimary ? (
                                      <>
                                        <StarFilled style={{ fontSize: 10 }} />
                                        <span>主图</span>
                                      </>
                                    ) : (
                                      <StarOutlined style={{ fontSize: 10 }} />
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
                                    isPrimary ? '当前主图' : '设为当前 SKU 主图'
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
                                      cursor: isPrimary ? 'default' : 'pointer',
                                      display: 'inline-flex',
                                      alignItems: 'center',
                                      gap: 2,
                                    }}
                                  >
                                    {isPrimary ? (
                                      <>
                                        <StarFilled style={{ fontSize: 10 }} />
                                        <span>主图</span>
                                      </>
                                    ) : (
                                      <StarOutlined style={{ fontSize: 10 }} />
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
                                      <CloseOutlined style={{ fontSize: 10 }} />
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
                            opacity: salvageBusy && !uploadingSalvage ? 0.6 : 1,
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
                                {salvageDragActive ? '松开上传' : '点击或拖拽'}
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

            {/* 2.5 商品 16:9 多视图档案板 */}
            {sku?.id && !isSalvageMode && (editableImages || mvReady) && (
              <div>
                <Flex
                  justify="space-between"
                  align="center"
                  wrap="wrap"
                  gap={8}
                  style={{ marginBottom: 10 }}
                >
                  <Space size={8} align="center">
                    <Text
                      strong
                      style={{ fontSize: 13.5, color: token.colorText }}
                    >
                      商品 16:9 多视图档案板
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
                      style={{ margin: 0 }}
                    >
                      {mvReady
                        ? '已就绪'
                        : mvGenerating
                          ? '生成中'
                          : mvFailed
                            ? '生成失败'
                            : '待生成'}
                    </Tag>
                  </Space>

                  {editableImages && mvReady && (
                    <Button
                      size="small"
                      icon={<ReloadOutlined />}
                      loading={generatingMultiview}
                      disabled={filtering || savingFilter || generatingPost}
                      onClick={() => void handleGenerateMultiview()}
                      style={{ borderRadius: 6, fontSize: 12 }}
                    >
                      重生成多视图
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
                      borderRadius: 10,
                      border: `1px dashed ${token.colorPrimaryBorder}`,
                      background: token.colorPrimaryBg,
                      padding: 16,
                      textAlign: 'center',
                    }}
                  >
                    <LoadingOutlined
                      style={{ fontSize: 22, color: token.colorPrimary }}
                    />
                    <Text style={{ fontSize: 12.5, color: token.colorPrimary }}>
                      正在基于上方 SKU 净图编译 16:9 4K 多视图档案板...
                    </Text>
                  </Flex>
                ) : mvReady && multiview?.url ? (
                  <Flex vertical gap={8}>
                    <div
                      style={{
                        aspectRatio: '16 / 9',
                        borderRadius: 10,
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
                    <Flex wrap="wrap" gap={6}>
                      <Tag color="blue" style={{ margin: 0 }}>
                        {describeMultiviewViews(multiview)}
                      </Tag>
                      <Tag
                        color={
                          multiview.labelMode === 'zh' ? 'purple' : 'default'
                        }
                        style={{ margin: 0 }}
                      >
                        {multiview.labelMode === 'zh'
                          ? '细宋体短标'
                          : '无字净板'}
                      </Tag>
                      {multiview.model && (
                        <Tag style={{ margin: 0 }}>{multiview.model}</Tag>
                      )}
                    </Flex>
                    {multiview.summary && (
                      <div
                        style={{
                          fontSize: 12,
                          lineHeight: 1.5,
                          color: multiview.summary.includes('建议重生成')
                            ? token.colorWarningText
                            : token.colorTextSecondary,
                        }}
                      >
                        {multiview.summary}
                      </div>
                    )}
                  </Flex>
                ) : (
                  <Flex
                    vertical
                    align="center"
                    justify="center"
                    gap={10}
                    style={{
                      aspectRatio: '16 / 9',
                      borderRadius: 10,
                      border: `1px dashed ${mvFailed ? token.colorErrorBorder : token.colorBorder}`,
                      background: token.colorFillQuaternary,
                      padding: 16,
                      textAlign: 'center',
                    }}
                  >
                    <PictureOutlined
                      style={{ fontSize: 22, color: token.colorTextTertiary }}
                    />
                    <Text
                      type="secondary"
                      style={{ fontSize: 12, lineHeight: 1.55, maxWidth: 320 }}
                    >
                      提交上方保留的全部 SKU 图片生成唯一 16:9
                      多视图锚点（缺背不造背 · 无字防串字）
                    </Text>
                    {mvFailed && multiview?.error && (
                      <Text
                        type="danger"
                        style={{ fontSize: 11.5, maxWidth: 340 }}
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

            {/* 3. 商品参数（无外框极简键值分隔线列表） */}
            <div>
              <Flex
                justify="space-between"
                align="center"
                gap={8}
                style={{ marginBottom: 8 }}
              >
                <Space size={8} align="baseline">
                  <Text
                    strong
                    style={{ fontSize: 13.5, color: token.colorText }}
                  >
                    商品参数
                  </Text>
                  <Text
                    style={{ fontSize: 12, color: token.colorTextTertiary }}
                  >
                    {allPropEntries.length} 项
                  </Text>
                </Space>
                {allPropEntries.length > 8 && (
                  <Input
                    size="small"
                    variant="borderless"
                    allowClear
                    style={{
                      width: 144,
                      background: token.colorFillQuaternary,
                      borderRadius: 6,
                    }}
                    prefix={<SearchOutlined />}
                    placeholder="过滤参数"
                    value={specSearch}
                    onChange={(e) => setSpecSearch(e.target.value)}
                  />
                )}
              </Flex>

              {allPropEntries.length > 0 ? (
                <div
                  style={{
                    maxHeight: specRows.length > 8 ? 400 : undefined,
                    overflowY: specRows.length > 8 ? 'auto' : undefined,
                  }}
                >
                  {specRows.length > 0 ? (
                    specRows.map((row, idx) => (
                      <div
                        key={row.key}
                        style={{
                          display: 'flex',
                          gap: 12,
                          padding: '9px 0',
                          borderBottom:
                            idx < specRows.length - 1
                              ? `1px solid ${token.colorSplit}`
                              : 'none',
                          fontSize: 13,
                          lineHeight: 1.5,
                        }}
                      >
                        <div
                          style={{
                            width: 100,
                            flexShrink: 0,
                            color: token.colorTextTertiary,
                          }}
                        >
                          {row.key}
                        </div>
                        <div
                          style={{
                            flex: 1,
                            color: token.colorText,
                            wordBreak: 'break-word',
                          }}
                        >
                          {row.value}
                        </div>
                      </div>
                    ))
                  ) : (
                    <div
                      style={{
                        padding: '16px 0',
                        color: token.colorTextTertiary,
                        fontSize: 12.5,
                      }}
                    >
                      无匹配参数
                    </div>
                  )}
                </div>
              ) : (
                <div
                  style={{
                    padding: '16px 12px',
                    borderRadius: 8,
                    background: token.colorFillQuaternary,
                    textAlign: 'center',
                    color: token.colorTextTertiary,
                    fontSize: 12.5,
                  }}
                >
                  暂无商品参数
                </div>
              )}
            </div>
          </Flex>
        </Col>

        {/* 右栏：4 张 3:4 竖图横排 + 无框粗体标题与正文流 */}
        <Col
          xs={24}
          lg={15}
          xl={16}
          style={{
            borderLeft: `1px solid ${token.colorSplit}`,
          }}
        >
          <div style={{ maxWidth: 860 }}>
            {/* 一键四宫格生图出稿操作栏 + 多篇成品切换器 */}
            {forcedPost === undefined &&
              (editableImages && sku?.id && !isSalvageMode ? (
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
                        四宫格出图槽位
                      </Text>
                      <Select
                        size="small"
                        style={{ width: 164 }}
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
                          sortedPosts.length >= maxSlots
                        }
                        onClick={() => void handleGenerateAutoPost()}
                      >
                        {generatingPost
                          ? '四宫格生成中...'
                          : '一键四宫格生成图文'}
                      </Button>
                      <Text type="secondary" style={{ fontSize: 12 }}>
                        已产 {sortedPosts.length}/{maxSlots} 篇
                      </Text>
                    </Space>

                    {sortedPosts.length > 1 && (
                      <Segmented
                        size="small"
                        value={safePostIdx}
                        onChange={(val) => setActivePostIdx(Number(val))}
                        options={sortedPosts.map((p, idx) => ({
                          label: p.slotIndex
                            ? `槽位 ${p.slotIndex}`
                            : `成品 ${idx + 1}`,
                          value: idx,
                        }))}
                      />
                    )}
                  </Flex>
                  {generatingPost && (
                    <Text type="secondary" style={{ fontSize: 12 }}>
                      正在基于唯一 16:9 多视图生成 3:4 四宫格组图、去线裁切 4×1440×1920
                      并撰写质检文案...
                    </Text>
                  )}
                </Flex>
              ) : (
                sortedPosts.length > 1 && (
                  <Flex justify="flex-end" style={{ marginBottom: 12 }}>
                    <Segmented
                      size="small"
                      value={safePostIdx}
                      onChange={(val) => setActivePostIdx(Number(val))}
                      options={sortedPosts.map((_p, idx) => ({
                        label: `成品 ${idx + 1}`,
                        value: idx,
                      }))}
                    />
                  </Flex>
                )
              ))}

            {/* 1. 固定 4 列网格平铺 3:4 竖版成品单图 */}
            {finishedImages.length > 0 ? (
              <JdImagePreviewGroup rawUrls={finishedImageUrls}>
                <div
                  style={{
                    display: 'grid',
                    gridTemplateColumns: 'repeat(4, minmax(0, 1fr))',
                    gap: 12,
                  }}
                >
                  {finishedImages.map((img, idx) => (
                    <div
                      key={img.key}
                      style={{
                        position: 'relative',
                        aspectRatio: '3 / 4',
                        borderRadius: 8,
                        overflow: 'hidden',
                        background: token.colorFillQuaternary,
                      }}
                    >
                      <Image
                        src={img.url}
                        alt=""
                        fallback={JD_IMAGE_FALLBACK_DATA_URI}
                        width="100%"
                        height="100%"
                        style={{
                          objectFit: 'cover',
                          display: 'block',
                        }}
                      />
                      <span
                        style={{
                          position: 'absolute',
                          top: 8,
                          right: 8,
                          padding: '2px 8px',
                          borderRadius: 999,
                          background: 'rgba(0, 0, 0, 0.52)',
                          color: '#ffffff',
                          fontSize: 11,
                          fontWeight: 500,
                          lineHeight: 1.4,
                          fontVariantNumeric: 'tabular-nums',
                          pointerEvents: 'none',
                        }}
                      >
                        {idx + 1}/{finishedImages.length}
                      </span>
                      {finishedImages.length > 1 && (
                        <div
                          style={{
                            position: 'absolute',
                            left: 8,
                            right: 8,
                            bottom: 8,
                            display: 'flex',
                            gap: 4,
                            pointerEvents: 'none',
                          }}
                        >
                          {finishedImages.map((dot, dotIdx) => (
                            <div
                              key={`${dot.key}-bar`}
                              style={{
                                flex: 1,
                                height: 2,
                                borderRadius: 999,
                                background:
                                  dotIdx === idx
                                    ? '#ffffff'
                                    : 'rgba(255, 255, 255, 0.42)',
                              }}
                            />
                          ))}
                        </div>
                      )}
                    </div>
                  ))}
                </div>
              </JdImagePreviewGroup>
            ) : (
              <div
                style={{
                  display: 'grid',
                  gridTemplateColumns: 'repeat(4, minmax(0, 1fr))',
                  gap: 12,
                }}
              >
                {PLACEHOLDER_SLOTS.map((slotKey, idx) => (
                  <Flex
                    key={slotKey}
                    vertical
                    align="center"
                    justify="center"
                    gap={6}
                    style={{
                      position: 'relative',
                      aspectRatio: '3 / 4',
                      borderRadius: 8,
                      background: token.colorFillQuaternary,
                      color: token.colorTextTertiary,
                      padding: 12,
                      textAlign: 'center',
                    }}
                  >
                    <span
                      style={{
                        position: 'absolute',
                        top: 8,
                        right: 8,
                        padding: '2px 8px',
                        borderRadius: 999,
                        background: token.colorFillSecondary,
                        color: token.colorTextTertiary,
                        fontSize: 11,
                        fontVariantNumeric: 'tabular-nums',
                      }}
                    >
                      {idx + 1}/{PLACEHOLDER_SLOTS.length}
                    </span>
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

            {/* 2. 无框粗体标题 + 自然段落正文流 */}
            <div style={{ marginTop: 22, maxWidth: 680 }}>
              {activePost?.title ? (
                <div
                  style={{
                    fontSize: 18.5,
                    fontWeight: 700,
                    lineHeight: 1.45,
                    color: token.colorText,
                  }}
                >
                  {activePost.title}
                </div>
              ) : (
                <div
                  style={{
                    fontSize: 18,
                    fontWeight: 600,
                    lineHeight: 1.45,
                    color: token.colorTextQuaternary,
                  }}
                >
                  待生成种草标题
                </div>
              )}

              <div
                style={{
                  marginTop: 12,
                  fontSize: 15,
                  lineHeight: 1.85,
                  color: activePost?.bodyText
                    ? token.colorTextSecondary
                    : token.colorTextQuaternary,
                  whiteSpace: 'pre-wrap',
                  wordBreak: 'break-word',
                }}
              >
                {activePost?.bodyText ||
                  (isSalvageMode
                    ? '当前商品处于人工回捞池，请在左侧勾选属于本 SKU 的可用图片（支持在图片末尾点击或拖拽补充实拍图），点击右下角「确认回捞入制作池」后将自动切换下一条待回捞商品。'
                    : '待四宫格生图裁剪与种草文案生成后，将在此直接展示成品正文内容。')}
              </div>

              {postDateTs > 0 && (
                <div
                  style={{
                    marginTop: 14,
                    fontSize: 12,
                    color: token.colorTextTertiary,
                  }}
                >
                  {dayjs(postDateTs).format('MM-DD')}
                </div>
              )}
            </div>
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
    </div>
  );
};
