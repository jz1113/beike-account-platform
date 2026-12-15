import {
  PictureOutlined,
  SearchOutlined,
  UserAddOutlined,
} from '@ant-design/icons';
import { keepPreviousData, useQuery } from '@tanstack/react-query';
import { useAccess } from '@umijs/max';
import {
  App,
  Button,
  Card,
  Col,
  Drawer,
  Empty,
  Flex,
  Input,
  Pagination,
  Row,
  Select,
  Space,
  Spin,
  Tag,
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
  JdVisualAssetItem,
  JdVisualAssetStats,
} from '@/services/manage/types';
import { JdPersonaGenerateModal } from './JdPersonaGenerateModal';
import { JdPersonaMultiviewModal } from './JdPersonaMultiviewModal';
import {
  JdEnvSceneGroupCard,
  JdSingleVisualAssetCard,
} from './JdVisualAssetCards';
import {
  JdEnvGroupDetailModal,
  JdSceneRecipeDetailModal,
  JdVisualAssetEditTagModal,
} from './JdVisualAssetModals';
import {
  AESTHETIC_TIER_OPTIONS,
  CLEAN_POSE_GENDER_OPTIONS,
  COLOR_MODE_OPTIONS,
  type EditTagModalState,
  type EnvSceneGroupEntry,
  type PersonaModalData,
  POSE_CATEGORY_OPTIONS,
  parseViewIndexNumber,
  RECIPE_COLLAR_HOOD_OPTIONS,
  RECIPE_DOMAIN_OPTIONS,
  RECIPE_PRESENCE_MODE_OPTIONS,
  RECIPE_SCENE_CATEGORY_PRESETS,
  RECIPE_SEASON_OPTIONS,
  RECIPE_SENSOR_PRESET_OPTIONS,
  RECIPE_TONE_KEY_LABEL_MAP,
  RECIPE_TONE_KEY_OPTIONS,
  SCENE_CARRIER_OPTIONS,
  SCENE_USAGE_OPTIONS,
  SEASON_TAG_OPTIONS,
  SPACE_ENV_OPTIONS,
  UNIFIED_STATUS_OPTIONS,
  type UnifiedAssetStatusValue,
  USAGE_FILTER_OPTIONS,
  VISUAL_ASSET_SORT_OPTIONS,
  type VisualAssetDisplayEntry,
} from './jdVisualAssetLibraryMeta';
import {
  CAMERA_RULE_SUBKIND_OPTIONS,
  COLOR_BUCKET_LABEL_MAP,
  DEFAULT_VISUAL_ASSET_FILTERS,
  formatColorBucketLabel,
  normalizeColorBucketKey,
  normalizeInitialVisualKind,
  PERSONA_AGE_GROUP_FILTER_OPTIONS,
  PERSONA_GENDER_FILTER_OPTIONS,
  POSE_BACK_FILTER_OPTIONS,
  resolveVisualAssetTitleAndCode,
  sanitizeVisualAssetFiltersForKind,
  type VisualAssetFilterState,
} from './jdVisualRecipeHelpers';
import { useVisualAssetImportActions } from './useVisualAssetImportActions';

const { Text } = Typography;

export interface JdVisualAssetLibraryViewProps {
  /** 是否处于激活可见状态（控制查询启用） */
  active?: boolean;
  /** 外部指定的初始资产类型筛选（ALL / pose_single / env_sheet / color_harmony / persona_card / camera_lighting / camera_card / lighting_rule） */
  initialKind?: string;
  /** 外部指定的初始三级类目筛选 */
  initialCatL3?: string;
  /** 是否显示内嵌顶部操作栏（抽屉模式在 Drawer.extra 展示时可关闭） */
  showToolbar?: boolean;
  /** 当外层需要同步资产总数或弹窗控制时 */
  onStatsChange?: (total: number) => void;
}

export interface JdVisualAssetLibraryDrawerProps {
  open: boolean;
  initialKind?: string;
  initialCatL3?: string;
  onClose: () => void;
}

/**
 * 京东图文「多模态视觉资产库（线稿 · 场景 · 色卡 · 人设 · 光影）」核心管理视图：
 * 支持直接内嵌至工作台一级 Tab 或挂载在 Drawer 抽屉中复用。
 */
export const JdVisualAssetLibraryView: React.FC<
  JdVisualAssetLibraryViewProps
> = ({ active = true, initialKind, showToolbar = true, onStatsChange }) => {
  const { token } = theme.useToken();
  const { message } = App.useApp();
  const access = useAccess();
  const canAuditAssets = Boolean(access.canAuditData);

  const [filters, setFilters] = useState<VisualAssetFilterState>(() => {
    const { kindFilter: initKind, ruleSubKindFilter: initSubKind } =
      normalizeInitialVisualKind(initialKind);
    return {
      ...DEFAULT_VISUAL_ASSET_FILTERS,
      kindFilter: initKind === 'ALL' ? 'scene_recipe' : initKind,
      ruleSubKindFilter: initSubKind,
      catL3Filter: 'ALL',
    };
  });
  const [keywordInput, setKeywordInput] = useState<string>('');
  const [appliedKeyword, setAppliedKeyword] = useState<string>('');
  const [currentPage, setCurrentPage] = useState<number>(1);
  const [pageSize, setPageSize] = useState<number>(24);
  const [togglingId, setTogglingId] = useState<number | null>(null);
  const [deletingId, setDeletingId] = useState<number | null>(null);
  const [togglingGroupId, setTogglingGroupId] = useState<string | null>(null);
  const [deletingGroupId, setDeletingGroupId] = useState<string | null>(null);
  const [activeGroupId, setActiveGroupId] = useState<string | null>(null);
  const [editTagModal, setEditTagModal] = useState<EditTagModalState | null>(
    null,
  );
  const [personaModalData, setPersonaModalData] =
    useState<PersonaModalData | null>(null);
  const [activeRecipeItem, setActiveRecipeItem] =
    useState<JdVisualAssetItem | null>(null);
  const [personaGenModalOpen, setPersonaGenModalOpen] =
    useState<boolean>(false);

  const {
    kindFilter,
    ruleSubKindFilter,
    catL1Filter,
    catL2Filter,
    genderFilter,
    ageGroupFilter,
    backPoseFilter,
    colorBucketFilter,
    productModeFilter,
    posePoolFilter,
    poseCategoryFilter,
    sceneUsageFilter,
    carrierTypeFilter,
    spaceEnvFilter,
    seasonTagFilter,
    aestheticTierFilter,
    categoryDomainFilter = 'ALL',
    presenceModeFilter = 'ALL',
    styleClusterFilter = 'ALL',
    sensorPresetFilter = 'ALL',
    toneKeyFilter = 'ALL',
    collarHoodFilter = 'ALL',
    sceneCategoryFilter = 'ALL',
    assetStatusFilter,
    enabledFilter,
    usageFilter,
    sortBy,
  } = filters;

  const unifiedStatusValue: UnifiedAssetStatusValue =
    assetStatusFilter === 'needs_adjust'
      ? 'needs_adjust'
      : enabledFilter === 'false'
        ? 'disabled'
        : enabledFilter === 'true'
          ? 'enabled'
          : 'ALL';

  const handleUnifiedStatusChange = (val: UnifiedAssetStatusValue) => {
    setFilters((prev) => {
      if (val === 'needs_adjust') {
        return {
          ...prev,
          assetStatusFilter: 'needs_adjust',
          enabledFilter: 'ALL',
        };
      }
      if (val === 'enabled') {
        return { ...prev, assetStatusFilter: 'active', enabledFilter: 'true' };
      }
      if (val === 'disabled') {
        return { ...prev, assetStatusFilter: 'ALL', enabledFilter: 'false' };
      }
      return { ...prev, assetStatusFilter: 'ALL', enabledFilter: 'ALL' };
    });
    setCurrentPage(1);
  };

  useEffect(() => {
    if (!active || !initialKind) return;
    const { kindFilter: nextKindRaw, ruleSubKindFilter: nextRuleSubKind } =
      normalizeInitialVisualKind(initialKind);
    const nextKind = nextKindRaw === 'ALL' ? 'scene_recipe' : nextKindRaw;
    setFilters((prev) =>
      sanitizeVisualAssetFiltersForKind(
        prev,
        nextKind,
        undefined,
        nextRuleSubKind,
      ),
    );
    setCurrentPage(1);
  }, [active, initialKind]);

  const queryParams = useMemo(() => {
    const requestKind =
      kindFilter === 'ALL'
        ? undefined
        : kindFilter === 'camera_lighting'
          ? ruleSubKindFilter !== 'ALL'
            ? ruleSubKindFilter
            : 'camera_lighting'
          : kindFilter;

    return {
      kind: requestKind,
      catL1:
        (kindFilter === 'pose_single' || kindFilter === 'env_sheet') &&
        catL1Filter !== 'ALL'
          ? catL1Filter
          : undefined,
      catL2:
        (kindFilter === 'pose_single' || kindFilter === 'env_sheet') &&
        catL2Filter !== 'ALL'
          ? catL2Filter
          : undefined,
      gender:
        (kindFilter === 'pose_single' ||
          kindFilter === 'persona_card' ||
          kindFilter === 'scene_recipe') &&
        genderFilter !== 'ALL'
          ? genderFilter
          : undefined,
      ageGroup:
        kindFilter === 'persona_card' && ageGroupFilter !== 'ALL'
          ? ageGroupFilter
          : undefined,
      hasBackPose:
        kindFilter === 'pose_single' && backPoseFilter !== 'ALL'
          ? backPoseFilter
          : undefined,
      colorBucket:
        kindFilter === 'color_harmony' && colorBucketFilter !== 'ALL'
          ? colorBucketFilter
          : undefined,
      productMode:
        (kindFilter === 'color_harmony' || kindFilter === 'env_sheet') &&
        productModeFilter !== 'ALL'
          ? productModeFilter
          : undefined,
      posePool:
        kindFilter === 'pose_single' && posePoolFilter !== 'ALL'
          ? posePoolFilter
          : undefined,
      poseCategory:
        kindFilter === 'pose_single' && poseCategoryFilter !== 'ALL'
          ? poseCategoryFilter
          : undefined,
      sceneUsage:
        kindFilter === 'env_sheet' && sceneUsageFilter !== 'ALL'
          ? sceneUsageFilter
          : undefined,
      carrierType:
        kindFilter === 'env_sheet' && carrierTypeFilter !== 'ALL'
          ? carrierTypeFilter
          : undefined,
      spaceEnv:
        kindFilter === 'env_sheet' && spaceEnvFilter !== 'ALL'
          ? spaceEnvFilter
          : undefined,
      seasonTag:
        (kindFilter === 'env_sheet' || kindFilter === 'scene_recipe') &&
        seasonTagFilter !== 'ALL'
          ? seasonTagFilter
          : undefined,
      aestheticTier:
        kindFilter === 'env_sheet' && aestheticTierFilter !== 'ALL'
          ? aestheticTierFilter
          : undefined,
      categoryDomain:
        kindFilter === 'scene_recipe' && categoryDomainFilter !== 'ALL'
          ? categoryDomainFilter
          : undefined,
      presenceMode:
        kindFilter === 'scene_recipe' && presenceModeFilter !== 'ALL'
          ? presenceModeFilter
          : undefined,
      styleCluster:
        kindFilter === 'scene_recipe' && styleClusterFilter !== 'ALL'
          ? styleClusterFilter
          : undefined,
      sensorPreset:
        kindFilter === 'scene_recipe' && sensorPresetFilter !== 'ALL'
          ? sensorPresetFilter
          : undefined,
      toneKey:
        kindFilter === 'scene_recipe' && toneKeyFilter !== 'ALL'
          ? toneKeyFilter
          : undefined,
      collarHoodRequired:
        kindFilter === 'scene_recipe' && collarHoodFilter !== 'ALL'
          ? collarHoodFilter
          : undefined,
      sceneCategory:
        kindFilter === 'scene_recipe' && sceneCategoryFilter !== 'ALL'
          ? sceneCategoryFilter
          : undefined,
      assetStatus: assetStatusFilter !== 'ALL' ? assetStatusFilter : undefined,
      enabled: enabledFilter !== 'ALL' ? enabledFilter : undefined,
      usageFilter:
        (kindFilter === 'pose_single' ||
          kindFilter === 'env_sheet' ||
          kindFilter === 'scene_recipe') &&
        usageFilter !== 'ALL'
          ? usageFilter
          : undefined,
      sortBy:
        (kindFilter === 'pose_single' ||
          kindFilter === 'env_sheet' ||
          kindFilter === 'scene_recipe') &&
        sortBy !== 'default'
          ? sortBy
          : undefined,
      keyword: appliedKeyword || undefined,
      page: currentPage,
      pageSize,
    };
  }, [
    kindFilter,
    ruleSubKindFilter,
    catL1Filter,
    catL2Filter,
    genderFilter,
    ageGroupFilter,
    backPoseFilter,
    colorBucketFilter,
    productModeFilter,
    posePoolFilter,
    poseCategoryFilter,
    sceneUsageFilter,
    carrierTypeFilter,
    spaceEnvFilter,
    seasonTagFilter,
    aestheticTierFilter,
    categoryDomainFilter,
    presenceModeFilter,
    styleClusterFilter,
    sensorPresetFilter,
    toneKeyFilter,
    collarHoodFilter,
    assetStatusFilter,
    enabledFilter,
    usageFilter,
    sortBy,
    appliedKeyword,
    currentPage,
    pageSize,
  ]);

  const { data, isLoading, isFetching, refetch } = useQuery({
    queryKey: ['jd-graphic-visual-assets', queryParams],
    queryFn: () => jdApi.listJdVisualAssets(queryParams),
    placeholderData: keepPreviousData,
    enabled: active,
  });

  const { invalidateAssets, actionButtons, localSyncModal } =
    useVisualAssetImportActions({
      onImportSuccess: () => {
        setCurrentPage(1);
      },
      onRefresh: () => refetch(),
      refreshLoading: isFetching,
    });

  const items: JdVisualAssetItem[] = data?.items || [];
  const stats: JdVisualAssetStats = data?.stats || {
    total: 0,
    enabledCount: 0,
    poseCount: 0,
    envCount: 0,
    sceneGroupCount: 0,
    cardCount: 0,
    colorCount: 0,
    personaCount: 0,
    cameraCount: 0,
    lightingCount: 0,
    categories: [],
    poseCategories: [],
    envCategories: [],
    sceneTypes: [],
    envLightingTags: [],
    ruleLightingTags: [],
    colorBuckets: [],
    cameraFocalLengths: [],
    cameraHasBodyZones: false,
    cameraHasShotScales: false,
  };

  const onStatsChangeRef = useRef(onStatsChange);
  onStatsChangeRef.current = onStatsChange;

  useEffect(() => {
    onStatsChangeRef.current?.(stats.total);
  }, [stats.total]);

  const displayEntries = useMemo<VisualAssetDisplayEntry[]>(() => {
    const entries: VisualAssetDisplayEntry[] = [];
    const envGroupMap = new Map<string, EnvSceneGroupEntry>();
    for (const item of items) {
      if (item.assetKind === 'env_sheet') {
        const resolved = resolveVisualAssetTitleAndCode(item);
        const sgid = resolved.sceneGroupId.trim();
        if (sgid) {
          let grp = envGroupMap.get(sgid);
          if (!grp) {
            grp = {
              entryType: 'env_group',
              key: `env-grp:${sgid}`,
              sceneGroupId: sgid,
              views: [],
            };
            envGroupMap.set(sgid, grp);
            entries.push(grp);
          }
          grp.views.push(item);
          continue;
        }
      }
      entries.push({
        entryType: 'single',
        key: `asset:${item.id}`,
        item,
      });
    }
    for (const grp of envGroupMap.values()) {
      grp.views.sort((a, b) => {
        const ra = resolveVisualAssetTitleAndCode(a);
        const rb = resolveVisualAssetTitleAndCode(b);
        const va = parseViewIndexNumber(a, ra.viewIndex);
        const vb = parseViewIndexNumber(b, rb.viewIndex);
        if (va !== vb) return va - vb;
        return a.id - b.id;
      });
    }
    if (sortBy !== 'default') {
      const entryMetrics = (entry: VisualAssetDisplayEntry) => {
        if (entry.entryType === 'env_group') {
          const usage = entry.views.reduce(
            (acc, v) => Math.max(acc, v.groupUsageCount ?? v.usageCount ?? 0),
            0,
          );
          const rej =
            entry.views.reduce(
              (acc, v) => Math.max(acc, v.rejectCount ?? 0),
              0,
            ) +
            entry.views.reduce((acc, v) => acc + (v.singleDeleteCount ?? 0), 0);
          return { usage, rej };
        }
        const usage = entry.item.usageCount ?? 0;
        const rej =
          (entry.item.rejectCount ?? 0) + (entry.item.singleDeleteCount ?? 0);
        return { usage, rej };
      };
      entries.sort((a, b) => {
        const ma = entryMetrics(a);
        const mb = entryMetrics(b);
        if (sortBy === 'reject_desc') {
          if (ma.rej !== mb.rej) return mb.rej - ma.rej;
          return mb.usage - ma.usage;
        }
        if (sortBy === 'usage_desc') {
          if (ma.usage !== mb.usage) return mb.usage - ma.usage;
          return mb.rej - ma.rej;
        }
        if (sortBy === 'usage_asc') {
          if (ma.usage !== mb.usage) return ma.usage - mb.usage;
          return mb.rej - ma.rej;
        }
        return 0;
      });
    }
    return entries;
  }, [items, sortBy]);

  const envGroupStats = useMemo(() => {
    let groupCount = 0;
    let viewCount = 0;
    for (const entry of displayEntries) {
      if (entry.entryType === 'env_group') {
        groupCount += 1;
        viewCount += entry.views.length;
      } else if (entry.item.assetKind === 'env_sheet') {
        viewCount += 1;
      }
    }
    return { groupCount, viewCount };
  }, [displayEntries]);

  const activeGroup = useMemo(() => {
    if (!activeGroupId) return null;
    for (const entry of displayEntries) {
      if (
        entry.entryType === 'env_group' &&
        entry.sceneGroupId === activeGroupId
      ) {
        return entry;
      }
    }
    return null;
  }, [displayEntries, activeGroupId]);

  useEffect(() => {
    if (activeGroupId && !activeGroup) {
      setActiveGroupId(null);
    }
  }, [activeGroupId, activeGroup]);

  const isServerPaged = typeof data?.totalMatched === 'number';
  const totalEntryCount = isServerPaged
    ? (data?.totalMatched ?? 0)
    : displayEntries.length;
  const totalEnvViewCount =
    typeof data?.totalViews === 'number'
      ? data.totalViews
      : envGroupStats.viewCount;

  useEffect(() => {
    if (
      currentPage > 1 &&
      !isFetching &&
      displayEntries.length === 0 &&
      totalEntryCount > 0
    ) {
      setCurrentPage(1);
    }
  }, [currentPage, isFetching, displayEntries.length, totalEntryCount]);

  const pagedEntries = useMemo(() => {
    if (isServerPaged) return displayEntries;
    const start = (currentPage - 1) * pageSize;
    return displayEntries.slice(start, start + pageSize);
  }, [isServerPaged, displayEntries, currentPage, pageSize]);

  const colorBucketOptions = useMemo(() => {
    const rawKeys = stats.colorBuckets?.length
      ? stats.colorBuckets
      : Object.keys(COLOR_BUCKET_LABEL_MAP);
    const seen = new Set<string>();
    const normalizedKeys: string[] = [];
    for (const k of rawKeys) {
      const norm = normalizeColorBucketKey(k);
      if (!norm || norm.startsWith('dyn_') || seen.has(norm)) continue;
      seen.add(norm);
      normalizedKeys.push(norm);
    }
    return [
      { label: '全部主品色系', value: 'ALL' },
      ...normalizedKeys.map((b) => ({
        label: formatColorBucketLabel(b),
        value: b,
      })),
    ];
  }, [stats.colorBuckets]);

  const hasFilter =
    ruleSubKindFilter !== 'ALL' ||
    genderFilter !== 'ALL' ||
    ageGroupFilter !== 'ALL' ||
    backPoseFilter !== 'ALL' ||
    colorBucketFilter !== 'ALL' ||
    productModeFilter !== 'ALL' ||
    posePoolFilter !== 'ALL' ||
    poseCategoryFilter !== 'ALL' ||
    sceneUsageFilter !== 'ALL' ||
    carrierTypeFilter !== 'ALL' ||
    spaceEnvFilter !== 'ALL' ||
    seasonTagFilter !== 'ALL' ||
    styleClusterFilter !== 'ALL' ||
    sensorPresetFilter !== 'ALL' ||
    toneKeyFilter !== 'ALL' ||
    collarHoodFilter !== 'ALL' ||
    categoryDomainFilter !== 'ALL' ||
    presenceModeFilter !== 'ALL' ||
    assetStatusFilter !== 'ALL' ||
    enabledFilter !== 'ALL' ||
    usageFilter !== 'ALL' ||
    sortBy !== 'default' ||
    Boolean(appliedKeyword);

  const updateFilter = useCallback(
    <K extends keyof VisualAssetFilterState>(
      key: K,
      value: VisualAssetFilterState[K],
    ) => {
      setFilters((prev) => ({ ...prev, [key]: value }));
      setCurrentPage(1);
    },
    [],
  );

  const resetFilters = () => {
    setFilters((prev) => ({
      ...DEFAULT_VISUAL_ASSET_FILTERS,
      kindFilter: prev.kindFilter === 'ALL' ? 'scene_recipe' : prev.kindFilter,
    }));
    setKeywordInput('');
    setAppliedKeyword('');
    setCurrentPage(1);
  };

  const handleSelectKind = (targetKind: string) => {
    const nextKind = targetKind === 'ALL' ? 'scene_recipe' : targetKind;
    setFilters((prev) =>
      sanitizeVisualAssetFiltersForKind(prev, nextKind, stats),
    );
    setCurrentPage(1);
  };

  const handleToggleEnabled = async (
    item: JdVisualAssetItem,
    checked: boolean,
  ) => {
    setTogglingId(item.id);
    try {
      await jdApi.setJdVisualAssetEnabled(item.id, checked);
      const { title } = resolveVisualAssetTitleAndCode(item);
      message.success(
        checked ? `已启用 ${title}` : `已停用 ${title}（编排将跳过该资产）`,
      );
      await invalidateAssets();
    } catch (e: unknown) {
      message.error(e instanceof Error ? e.message : '切换资产状态失败');
    } finally {
      setTogglingId(null);
    }
  };

  const handleDeleteAsset = async (item: JdVisualAssetItem) => {
    setDeletingId(item.id);
    try {
      await jdApi.deleteJdVisualAsset(item.id);
      const { title } = resolveVisualAssetTitleAndCode(item);
      message.success(`已删除资产 ${title}`);
      await invalidateAssets();
    } catch (e: unknown) {
      message.error(e instanceof Error ? e.message : '删除资产失败');
    } finally {
      setDeletingId(null);
    }
  };

  const handleToggleSceneGroupEnabled = async (
    sceneGroupId: string,
    checked: boolean,
  ) => {
    setTogglingGroupId(sceneGroupId);
    try {
      const res = await jdApi.setJdVisualSceneGroupEnabled(
        sceneGroupId,
        checked,
      );
      message.success(
        checked
          ? `已启用空镜组 ${sceneGroupId}（共 ${res.updated} 个视角）`
          : `已停用空镜组 ${sceneGroupId}（编排将跳过该组）`,
      );
      await invalidateAssets();
    } catch (e: unknown) {
      message.error(e instanceof Error ? e.message : '切换空镜组状态失败');
    } finally {
      setTogglingGroupId(null);
    }
  };

  const handleDeleteSceneGroup = async (sceneGroupId: string) => {
    setDeletingGroupId(sceneGroupId);
    try {
      const res = await jdApi.deleteJdVisualSceneGroup(sceneGroupId);
      message.success(
        `已整组删除 ${sceneGroupId}（共移除 ${res.deletedCount} 个视角）`,
      );
      if (activeGroupId === sceneGroupId) {
        setActiveGroupId(null);
      }
      await invalidateAssets();
    } catch (e: unknown) {
      message.error(e instanceof Error ? e.message : '删除空镜组失败');
    } finally {
      setDeletingGroupId(null);
    }
  };

  const handleSaveEditTags = async () => {
    if (!editTagModal || editTagModal.saving) return;
    setEditTagModal((prev) => (prev ? { ...prev, saving: true } : prev));
    try {
      if (editTagModal.mode === 'env_group' && editTagModal.sceneGroupId) {
        await jdApi.updateJdVisualSceneGroupTags(editTagModal.sceneGroupId, {
          carrierType: editTagModal.carrierType,
          sceneUsage:
            editTagModal.carrierType === 'human_space' ? 'human' : 'still',
          spaceEnv: editTagModal.spaceEnv,
          seasonTag:
            editTagModal.spaceEnv === 'indoor'
              ? 'all_season'
              : editTagModal.seasonTag,
          assetStatus: editTagModal.assetStatus,
          adjustNote: editTagModal.adjustNote,
        });
        message.success(`已更新空镜组 ${editTagModal.sceneGroupId} 标签`);
      } else if (editTagModal.mode === 'pose' && editTagModal.id) {
        await jdApi.updateJdVisualAssetTags(editTagModal.id, {
          poseCategory: editTagModal.poseCategory,
          assetStatus: editTagModal.assetStatus,
          adjustNote: editTagModal.adjustNote,
        });
        message.success(`已更新动作 ${editTagModal.title} 分类与状态`);
      }
      setEditTagModal(null);
      await invalidateAssets();
    } catch (e: unknown) {
      message.error(e instanceof Error ? e.message : '更新标签失败');
      setEditTagModal((prev) => (prev ? { ...prev, saving: false } : prev));
    }
  };

  const handleQuickRestoreActive = async (
    mode: 'pose' | 'env_group',
    idOrGroup: number | string,
  ) => {
    try {
      if (mode === 'env_group') {
        await jdApi.updateJdVisualSceneGroupTags(String(idOrGroup), {
          assetStatus: 'active',
          adjustNote: '',
        });
        message.success(`已将空镜组 ${idOrGroup} 恢复至正常启用池`);
      } else {
        await jdApi.updateJdVisualAssetTags(Number(idOrGroup), {
          assetStatus: 'active',
          adjustNote: '',
        });
        message.success('已将该动作恢复至正常启用池');
      }
      await invalidateAssets();
    } catch (e: unknown) {
      message.error(e instanceof Error ? e.message : '恢复启用失败');
    }
  };

  const summaryCards = [
    {
      key: 'scene_recipe',
      label: `摄影剧本库${stats.recipeCount ? ` (${stats.recipeCount})` : ''}`,
      activeCard: kindFilter === 'scene_recipe',
    },
    {
      key: 'pose_single',
      label: '动作线稿',
      activeCard: kindFilter === 'pose_single',
    },
    {
      key: 'env_sheet',
      label: '实景空镜组',
      activeCard: kindFilter === 'env_sheet',
    },
    {
      key: 'color_harmony',
      label: '穿搭色卡',
      activeCard: kindFilter === 'color_harmony',
    },
    {
      key: 'persona_card',
      label: '素人骨相卡',
      activeCard: kindFilter === 'persona_card',
    },
    {
      key: 'camera_lighting',
      label: '机位与光影规则',
      activeCard: kindFilter === 'camera_lighting',
    },
  ];

  const searchPlaceholder =
    kindFilter === 'scene_recipe'
      ? '搜索剧本标题 / 编号 / 风格簇 / 分镜描述'
      : kindFilter === 'pose_single'
        ? '搜索动作标题 / 类目 / 编号 / 提示词'
        : kindFilter === 'env_sheet'
          ? '搜索空镜标题 / 类目 / 场景组 / 提示词'
          : kindFilter === 'color_harmony'
            ? '搜索色卡名称 / 色值 / 场景描述'
            : kindFilter === 'persona_card'
              ? '搜索素人标题 / 年龄 / 骨相 / 肤质 / 微动作'
              : kindFilter === 'camera_lighting'
                ? '搜索规则标题 / 机型焦段 / 景深 / 光影'
                : '搜索中文标题 / 编号 / 提示词';

  const catL1SelectOptions = useMemo(() => {
    const rawL1 =
      kindFilter === 'pose_single'
        ? stats.poseCatL1Options || stats.catL1Options || []
        : kindFilter === 'env_sheet'
          ? stats.envCatL1Options || stats.catL1Options || []
          : [];
    return [
      { label: '全部一级类目', value: 'ALL' },
      ...rawL1.map((v) => ({ label: v, value: v })),
    ];
  }, [
    kindFilter,
    stats.catL1Options,
    stats.envCatL1Options,
    stats.poseCatL1Options,
  ]);

  const catL2SelectOptions = useMemo(() => {
    const l2Map =
      kindFilter === 'pose_single'
        ? stats.poseCatL2ByL1 || stats.catL2ByL1 || {}
        : kindFilter === 'env_sheet'
          ? stats.envCatL2ByL1 || stats.catL2ByL1 || {}
          : {};
    const list =
      catL1Filter !== 'ALL'
        ? l2Map[catL1Filter] || []
        : Array.from(new Set(Object.values(l2Map).flat())).sort();
    return [
      { label: '全部二级分类', value: 'ALL' },
      ...list.map((v) => ({ label: v, value: v })),
    ];
  }, [
    kindFilter,
    catL1Filter,
    stats.catL2ByL1,
    stats.envCatL2ByL1,
    stats.poseCatL2ByL1,
  ]);

  const activeFilterCount = useMemo(() => {
    let n = 0;
    if (catL1Filter !== 'ALL') n++;
    if (catL2Filter !== 'ALL') n++;
    if (genderFilter !== 'ALL') n++;
    if (ageGroupFilter !== 'ALL') n++;
    if (backPoseFilter !== 'ALL') n++;
    if (colorBucketFilter !== 'ALL') n++;
    if (productModeFilter !== 'ALL') n++;
    if (poseCategoryFilter !== 'ALL') n++;
    if (sceneUsageFilter !== 'ALL') n++;
    if (carrierTypeFilter !== 'ALL') n++;
    if (spaceEnvFilter !== 'ALL') n++;
    if (seasonTagFilter !== 'ALL') n++;
    if (aestheticTierFilter !== 'ALL') n++;
    if (categoryDomainFilter !== 'ALL') n++;
    if (presenceModeFilter !== 'ALL') n++;
    if (styleClusterFilter !== 'ALL') n++;
    if (sensorPresetFilter !== 'ALL') n++;
    if (toneKeyFilter !== 'ALL') n++;
    if (collarHoodFilter !== 'ALL') n++;
    if (sceneCategoryFilter !== 'ALL') n++;
    if (unifiedStatusValue !== 'ALL') n++;
    if (usageFilter !== 'ALL') n++;
    if (sortBy !== 'default') n++;
    if (appliedKeyword) n++;
    return n;
  }, [
    catL1Filter,
    catL2Filter,
    genderFilter,
    ageGroupFilter,
    backPoseFilter,
    colorBucketFilter,
    productModeFilter,
    poseCategoryFilter,
    sceneUsageFilter,
    carrierTypeFilter,
    spaceEnvFilter,
    seasonTagFilter,
    aestheticTierFilter,
    categoryDomainFilter,
    presenceModeFilter,
    styleClusterFilter,
    sensorPresetFilter,
    toneKeyFilter,
    collarHoodFilter,
    sceneCategoryFilter,
    unifiedStatusValue,
    usageFilter,
    sortBy,
    appliedKeyword,
  ]);

  const handleResetFilters = () => {
    setFilters((prev) => ({
      ...DEFAULT_VISUAL_ASSET_FILTERS,
      kindFilter: prev.kindFilter,
      ruleSubKindFilter: prev.ruleSubKindFilter,
    }));
    setKeywordInput('');
    setAppliedKeyword('');
    setCurrentPage(1);
  };

  const nonPersonaCardCount = Math.max(
    0,
    (stats.cardCount || 0) - (stats.personaCount || 0),
  );
  const hasLegacyAssets =
    (stats.poseCount || 0) + (stats.envCount || 0) + nonPersonaCardCount > 0;
  const recipeWithPersonCount = stats.recipePresenceCounts?.with_person ?? 0;
  const recipeNoPersonCount = stats.recipePresenceCounts?.no_person ?? 0;
  const personaMvCount = stats.personaMultiviewCount ?? stats.personaCount ?? 0;
  const personaMaleCount = stats.personaGenderCounts?.男 ?? 0;
  const personaFemaleCount = stats.personaGenderCounts?.女 ?? 0;
  const avgQaRatePct =
    stats.recipeAvgQaPassRate && stats.recipeAvgQaPassRate > 0
      ? `${Math.round(stats.recipeAvgQaPassRate * 100)}%`
      : '待首轮出图回流';

  return (
    <>
      <Flex vertical gap={12}>
        {hasLegacyAssets ? (
          <div
            style={{
              display: 'grid',
              gridTemplateColumns: 'repeat(6, minmax(0, 1fr))',
              gap: 10,
            }}
          >
            {summaryCards.map((card) => (
              <Card
                key={card.key}
                size="small"
                variant="outlined"
                hoverable
                onClick={() => handleSelectKind(card.key)}
                style={{
                  borderRadius: 10,
                  borderColor: card.activeCard
                    ? token.colorPrimary
                    : token.colorBorderSecondary,
                  background: card.activeCard
                    ? token.colorPrimaryBg
                    : token.colorBgContainer,
                }}
                styles={{
                  body: {
                    padding: '11px 14px',
                    display: 'flex',
                    alignItems: 'center',
                    justifyContent: 'center',
                    textAlign: 'center',
                  },
                }}
              >
                <Text
                  strong={card.activeCard}
                  style={{
                    fontSize: 13.5,
                    fontWeight: card.activeCard ? 600 : 500,
                    color: card.activeCard
                      ? token.colorPrimary
                      : token.colorText,
                    lineHeight: 1.4,
                  }}
                >
                  {card.label}
                </Text>
              </Card>
            ))}
          </div>
        ) : (
          <Row gutter={[10, 10]}>
            <Col xs={24} sm={12} md={6}>
              <Card
                size="small"
                variant="outlined"
                hoverable
                onClick={() => handleSelectKind('scene_recipe')}
                style={{
                  borderRadius: 10,
                  height: '100%',
                  borderColor:
                    kindFilter === 'scene_recipe'
                      ? token.colorPrimary
                      : token.colorBorderSecondary,
                  background:
                    kindFilter === 'scene_recipe'
                      ? token.colorPrimaryBg
                      : token.colorBgContainer,
                }}
                styles={{ body: { padding: '10px 14px' } }}
              >
                <Flex justify="space-between" align="center" gap={6}>
                  <Text strong={kindFilter === 'scene_recipe'} style={{ fontSize: 12.5 }}>
                    实拍空镜剧本
                  </Text>
                  <Tag color="green" style={{ margin: 0, fontSize: 11 }}>
                    空镜 {stats.recipeWithEmptySceneCount ?? 0} 套
                  </Tag>
                </Flex>
                <Flex align="baseline" gap={8} style={{ marginTop: 4 }}>
                  <Text strong style={{ fontSize: 22, lineHeight: 1.2 }}>
                    {stats.recipeCount ?? 0}
                  </Text>
                  <Text type="secondary" style={{ fontSize: 12 }}>
                    套 · 启用 {stats.recipeActiveCount ?? 0}
                  </Text>
                </Flex>
              </Card>
            </Col>
            <Col xs={24} sm={12} md={6}>
              <Card
                size="small"
                variant="outlined"
                hoverable
                onClick={() => handleSelectKind('persona_card')}
                style={{
                  borderRadius: 10,
                  height: '100%',
                  borderColor:
                    kindFilter === 'persona_card'
                      ? token.colorPrimary
                      : token.colorBorderSecondary,
                  background:
                    kindFilter === 'persona_card'
                      ? token.colorPrimaryBg
                      : token.colorBgContainer,
                }}
                styles={{ body: { padding: '10px 14px' } }}
              >
                <Flex justify="space-between" align="center" gap={6}>
                  <Text strong={kindFilter === 'persona_card'} style={{ fontSize: 12.5 }}>
                    虚拟人物资产池
                  </Text>
                  {canAuditAssets && (
                    <Button
                      size="small"
                      type="primary"
                      ghost
                      icon={<UserAddOutlined />}
                      style={{ fontSize: 11, height: 22, paddingInline: 6 }}
                      onClick={(e) => {
                        e.stopPropagation();
                        setPersonaGenModalOpen(true);
                      }}
                    >
                      新增人物
                    </Button>
                  )}
                </Flex>
                <Flex align="baseline" gap={8} style={{ marginTop: 4 }}>
                  <Text strong style={{ fontSize: 22, lineHeight: 1.2 }}>
                    {personaMvCount}
                  </Text>
                  <Text type="secondary" style={{ fontSize: 12 }}>
                    位 16:9 · 男 {personaMaleCount} / 女 {personaFemaleCount}
                  </Text>
                </Flex>
              </Card>
            </Col>
            <Col xs={24} sm={12} md={6}>
              <Card
                size="small"
                variant="outlined"
                style={{ borderRadius: 10, height: '100%' }}
                styles={{ body: { padding: '10px 14px' } }}
              >
                <Text
                  type="secondary"
                  style={{ fontSize: 12, display: 'block', marginBottom: 6 }}
                >
                  ColorDNA 五档影调分布
                </Text>
                <Space size={4} wrap>
                  {Object.entries(RECIPE_TONE_KEY_LABEL_MAP).map(
                    ([tk, meta]) => {
                      const cnt = stats.recipeToneCounts?.[tk] ?? 0;
                      const activeTone = toneKeyFilter === tk;
                      return (
                        <Tag
                          key={tk}
                          color={
                            activeTone
                              ? meta.color
                              : cnt > 0
                                ? meta.color
                                : 'default'
                          }
                          style={{
                            margin: 0,
                            fontSize: 11,
                            cursor: 'pointer',
                            opacity: cnt > 0 || activeTone ? 1 : 0.65,
                          }}
                          onClick={() =>
                            updateFilter(
                              'toneKeyFilter',
                              activeTone ? 'ALL' : tk,
                            )
                          }
                        >
                          {meta.label} {cnt}
                        </Tag>
                      );
                    },
                  )}
                </Space>
              </Card>
            </Col>
            <Col xs={24} sm={12} md={6}>
              <Card
                size="small"
                variant="outlined"
                style={{ borderRadius: 10, height: '100%' }}
                styles={{ body: { padding: '10px 14px' } }}
              >
                <Flex justify="space-between" align="center" gap={6}>
                  <Text type="secondary" style={{ fontSize: 12 }}>
                    QA 终检飞轮健康度
                  </Text>
                  <Tag color="green" style={{ margin: 0, fontSize: 11 }}>
                    单格补绘兜底
                  </Tag>
                </Flex>
                <Flex align="baseline" gap={8} style={{ marginTop: 4 }}>
                  <Text strong style={{ fontSize: 18, lineHeight: 1.3 }}>
                    {avgQaRatePct}
                  </Text>
                  <Text type="secondary" style={{ fontSize: 11.5 }}>
                    有人 {recipeWithPersonCount} / 无人 {recipeNoPersonCount}
                  </Text>
                </Flex>
              </Card>
            </Col>
          </Row>
        )}

        <Card
          size="small"
          variant="outlined"
          style={{ borderRadius: 10 }}
          styles={{ body: { padding: '10px 14px' } }}
        >
          <Flex justify="space-between" align="center" wrap="wrap" gap={8}>
            <Space wrap size={8}>
              {kindFilter === 'scene_recipe' && (
                <>
                  <Select
                    style={{ width: 136, height: 34 }}
                    value={categoryDomainFilter}
                    onChange={(v) => updateFilter('categoryDomainFilter', v)}
                    options={RECIPE_DOMAIN_OPTIONS}
                  />
                  <Select
                    style={{ width: 120, height: 34 }}
                    value={seasonTagFilter}
                    onChange={(v) => updateFilter('seasonTagFilter', v)}
                    options={RECIPE_SEASON_OPTIONS}
                  />
                  <Select
                    style={{ width: 132, height: 34 }}
                    value={sceneCategoryFilter}
                    onChange={(v) => updateFilter('sceneCategoryFilter', v)}
                    options={[
                      { label: '全部场景分类', value: 'ALL' },
                      ...Array.from(
                        new Set([
                          ...(stats.recipeSceneCategories || []),
                          ...RECIPE_SCENE_CATEGORY_PRESETS,
                        ]),
                      ).map((sc) => ({ label: sc, value: sc })),
                    ]}
                  />
                  <Select
                    style={{ width: 146, height: 34 }}
                    value={presenceModeFilter}
                    onChange={(v) => {
                      setFilters((prev) => ({
                        ...prev,
                        presenceModeFilter: v,
                        genderFilter:
                          v === 'no_person' ? 'ALL' : prev.genderFilter,
                      }));
                      setCurrentPage(1);
                    }}
                    options={RECIPE_PRESENCE_MODE_OPTIONS}
                  />
                  {presenceModeFilter !== 'no_person' && (
                    <Select
                      style={{ width: 120, height: 34 }}
                      value={genderFilter}
                      onChange={(v) => updateFilter('genderFilter', v)}
                      options={[
                        { label: '全部性别', value: 'ALL' },
                        { label: '女装/女性', value: 'female' },
                        { label: '男装/男性', value: 'male' },
                        { label: '中性通用', value: 'unisex' },
                      ]}
                    />
                  )}
                  <Select
                    style={{ width: 152, height: 34 }}
                    value={sensorPresetFilter}
                    onChange={(v) => updateFilter('sensorPresetFilter', v)}
                    options={RECIPE_SENSOR_PRESET_OPTIONS}
                  />
                  <Select
                    style={{ width: 136, height: 34 }}
                    value={toneKeyFilter}
                    onChange={(v) => updateFilter('toneKeyFilter', v)}
                    options={RECIPE_TONE_KEY_OPTIONS}
                  />
                  <Select
                    style={{ width: 132, height: 34 }}
                    value={collarHoodFilter}
                    onChange={(v) => updateFilter('collarHoodFilter', v)}
                    options={RECIPE_COLLAR_HOOD_OPTIONS}
                  />
                  {(stats.recipeStyleClusters?.length || 0) > 0 && (
                    <Select
                      style={{ width: 136, height: 34 }}
                      value={styleClusterFilter}
                      onChange={(v) => updateFilter('styleClusterFilter', v)}
                      options={[
                        { label: '全部风格簇', value: 'ALL' },
                        ...(stats.recipeStyleClusters || []).map((s) => ({
                          label: s,
                          value: s,
                        })),
                      ]}
                    />
                  )}
                </>
              )}

              {kindFilter === 'pose_single' && (
                <>
                  {catL1SelectOptions.length > 1 && (
                    <Select
                      style={{ width: 132, height: 34 }}
                      value={catL1Filter}
                      onChange={(v) => {
                        setFilters((prev) => ({
                          ...prev,
                          catL1Filter: v,
                          catL2Filter: 'ALL',
                        }));
                        setCurrentPage(1);
                      }}
                      options={catL1SelectOptions}
                    />
                  )}
                  {catL2SelectOptions.length > 1 && (
                    <Select
                      style={{ width: 132, height: 34 }}
                      value={catL2Filter}
                      onChange={(v) => updateFilter('catL2Filter', v)}
                      options={catL2SelectOptions}
                    />
                  )}
                  <Select
                    style={{ width: 146, height: 34 }}
                    value={poseCategoryFilter}
                    onChange={(v) => updateFilter('poseCategoryFilter', v)}
                    options={POSE_CATEGORY_OPTIONS}
                  />
                  <Select
                    style={{ width: 120, height: 34 }}
                    value={genderFilter}
                    onChange={(v) => updateFilter('genderFilter', v)}
                    options={CLEAN_POSE_GENDER_OPTIONS}
                  />
                  <Select
                    style={{ width: 120, height: 34 }}
                    value={backPoseFilter}
                    onChange={(v) => updateFilter('backPoseFilter', v)}
                    options={POSE_BACK_FILTER_OPTIONS}
                  />
                </>
              )}

              {kindFilter === 'env_sheet' && (
                <>
                  {catL1SelectOptions.length > 1 && (
                    <Select
                      style={{ width: 132, height: 34 }}
                      value={catL1Filter}
                      onChange={(v) => {
                        setFilters((prev) => ({
                          ...prev,
                          catL1Filter: v,
                          catL2Filter: 'ALL',
                        }));
                        setCurrentPage(1);
                      }}
                      options={catL1SelectOptions}
                    />
                  )}
                  {catL2SelectOptions.length > 1 && (
                    <Select
                      style={{ width: 132, height: 34 }}
                      value={catL2Filter}
                      onChange={(v) => updateFilter('catL2Filter', v)}
                      options={catL2SelectOptions}
                    />
                  )}
                  <Select
                    style={{ width: 118, height: 34 }}
                    value={sceneUsageFilter}
                    onChange={(v) => updateFilter('sceneUsageFilter', v)}
                    options={SCENE_USAGE_OPTIONS}
                  />
                  <Select
                    style={{ width: 120, height: 34 }}
                    value={spaceEnvFilter}
                    onChange={(v) => updateFilter('spaceEnvFilter', v)}
                    options={SPACE_ENV_OPTIONS}
                  />
                  <Select
                    style={{ width: 124, height: 34 }}
                    value={carrierTypeFilter}
                    onChange={(v) => updateFilter('carrierTypeFilter', v)}
                    options={SCENE_CARRIER_OPTIONS}
                  />
                  <Select
                    style={{ width: 136, height: 34 }}
                    value={seasonTagFilter}
                    onChange={(v) => updateFilter('seasonTagFilter', v)}
                    options={SEASON_TAG_OPTIONS}
                  />
                  {(stats.aestheticTiers?.length || 0) > 0 && (
                    <Select
                      style={{ width: 122, height: 34 }}
                      value={aestheticTierFilter}
                      onChange={(v) => updateFilter('aestheticTierFilter', v)}
                      options={AESTHETIC_TIER_OPTIONS}
                    />
                  )}
                </>
              )}

              {kindFilter === 'color_harmony' && (
                <>
                  <Select
                    style={{ width: 152, height: 34 }}
                    value={colorBucketFilter}
                    onChange={(v) => updateFilter('colorBucketFilter', v)}
                    options={colorBucketOptions}
                  />
                  <Select
                    style={{ width: 118, height: 34 }}
                    value={productModeFilter}
                    onChange={(v) => updateFilter('productModeFilter', v)}
                    options={COLOR_MODE_OPTIONS}
                  />
                </>
              )}

              {kindFilter === 'persona_card' && (
                <>
                  <Select
                    style={{ width: 124, height: 34 }}
                    value={genderFilter}
                    onChange={(v) => updateFilter('genderFilter', v)}
                    options={PERSONA_GENDER_FILTER_OPTIONS}
                  />
                  <Select
                    style={{ width: 156, height: 34 }}
                    value={ageGroupFilter}
                    onChange={(v) => updateFilter('ageGroupFilter', v)}
                    options={PERSONA_AGE_GROUP_FILTER_OPTIONS}
                  />
                </>
              )}

              {kindFilter === 'camera_lighting' && (
                <Select
                  style={{ width: 156, height: 34 }}
                  value={ruleSubKindFilter}
                  onChange={(v) => {
                    setFilters((prev) =>
                      sanitizeVisualAssetFiltersForKind(
                        prev,
                        'camera_lighting',
                        stats,
                        v,
                      ),
                    );
                    setCurrentPage(1);
                  }}
                  options={CAMERA_RULE_SUBKIND_OPTIONS}
                />
              )}

              <Select
                style={{ width: 116, height: 34 }}
                value={unifiedStatusValue}
                onChange={handleUnifiedStatusChange}
                options={UNIFIED_STATUS_OPTIONS}
              />
              {(kindFilter === 'pose_single' ||
                kindFilter === 'env_sheet' ||
                kindFilter === 'scene_recipe') && (
                <>
                  <Select
                    style={{ width: 142, height: 34 }}
                    value={usageFilter}
                    onChange={(v) => updateFilter('usageFilter', v)}
                    options={USAGE_FILTER_OPTIONS}
                  />
                  <Select
                    style={{ width: 150, height: 34 }}
                    value={sortBy}
                    onChange={(v) => updateFilter('sortBy', v)}
                    options={VISUAL_ASSET_SORT_OPTIONS}
                  />
                </>
              )}
              <Space.Compact>
                <Input
                  style={{ width: 204, height: 34 }}
                  allowClear
                  placeholder={searchPlaceholder}
                  prefix={
                    <SearchOutlined
                      style={{ color: token.colorTextSecondary }}
                    />
                  }
                  value={keywordInput}
                  onChange={(e) => {
                    const val = e.target.value;
                    setKeywordInput(val);
                    if (!val && appliedKeyword) {
                      setAppliedKeyword('');
                      setCurrentPage(1);
                    }
                  }}
                  onPressEnter={() => {
                    setAppliedKeyword(keywordInput.trim());
                    setCurrentPage(1);
                  }}
                />
                <Button
                  type="primary"
                  style={{ height: 34 }}
                  onClick={() => {
                    setAppliedKeyword(keywordInput.trim());
                    setCurrentPage(1);
                  }}
                >
                  查询
                </Button>
              </Space.Compact>
              {activeFilterCount > 0 && (
                <Button style={{ height: 34 }} onClick={handleResetFilters}>
                  重置 ({activeFilterCount})
                </Button>
              )}
              {hasFilter && (
                <Button style={{ height: 34 }} onClick={resetFilters}>
                  重置
                </Button>
              )}
            </Space>
            <Space size={10} align="center" wrap>
              {kindFilter === 'pose_single' &&
                (stats.poseUsedCount !== undefined ||
                  stats.poseUnusedCount !== undefined) && (
                  <Space size={4}>
                    <Tag color="blue" style={{ margin: 0 }}>
                      动作覆盖{' '}
                      {(stats.poseUsedCount ?? 0) +
                        (stats.poseUnusedCount ?? 0) >
                      0
                        ? Math.round(
                            ((stats.poseUsedCount ?? 0) * 100) /
                              ((stats.poseUsedCount ?? 0) +
                                (stats.poseUnusedCount ?? 0)),
                          )
                        : 0}
                      %（已用 {stats.poseUsedCount ?? 0}）
                    </Tag>
                    <Tag
                      color={usageFilter === 'unused' ? 'orange' : 'default'}
                      style={{ margin: 0, cursor: 'pointer' }}
                      onClick={() =>
                        updateFilter(
                          'usageFilter',
                          usageFilter === 'unused' ? 'ALL' : 'unused',
                        )
                      }
                    >
                      闲置 {stats.poseUnusedCount ?? 0}
                    </Tag>
                    <Tag
                      color={
                        usageFilter === 'rejected'
                          ? 'error'
                          : (stats.poseRejectedCount ?? 0) > 0
                            ? 'red'
                            : 'default'
                      }
                      style={{ margin: 0, cursor: 'pointer' }}
                      onClick={() => {
                        setFilters((prev) => {
                          const nextRejected = prev.usageFilter !== 'rejected';
                          return {
                            ...prev,
                            usageFilter: nextRejected ? 'rejected' : 'ALL',
                            sortBy: nextRejected ? 'reject_desc' : 'default',
                          };
                        });
                        setCurrentPage(1);
                      }}
                    >
                      有驳回 {stats.poseRejectedCount ?? 0}
                    </Tag>
                  </Space>
                )}
              {kindFilter === 'env_sheet' &&
                (stats.sceneGroupUsedCount !== undefined ||
                  stats.sceneGroupUnusedCount !== undefined) && (
                  <Space size={4}>
                    <Tag color="green" style={{ margin: 0 }}>
                      场景覆盖{' '}
                      {(stats.sceneGroupUsedCount ?? 0) +
                        (stats.sceneGroupUnusedCount ?? 0) >
                      0
                        ? Math.round(
                            ((stats.sceneGroupUsedCount ?? 0) * 100) /
                              ((stats.sceneGroupUsedCount ?? 0) +
                                (stats.sceneGroupUnusedCount ?? 0)),
                          )
                        : 0}
                      %（已用 {stats.sceneGroupUsedCount ?? 0} 组）
                    </Tag>
                    <Tag
                      color={usageFilter === 'unused' ? 'orange' : 'default'}
                      style={{ margin: 0, cursor: 'pointer' }}
                      onClick={() =>
                        updateFilter(
                          'usageFilter',
                          usageFilter === 'unused' ? 'ALL' : 'unused',
                        )
                      }
                    >
                      闲置 {stats.sceneGroupUnusedCount ?? 0} 组
                    </Tag>
                    <Tag
                      color={
                        usageFilter === 'rejected'
                          ? 'error'
                          : (stats.sceneGroupRejectedCount ?? 0) > 0
                            ? 'red'
                            : 'default'
                      }
                      style={{ margin: 0, cursor: 'pointer' }}
                      onClick={() => {
                        setFilters((prev) => {
                          const nextRejected = prev.usageFilter !== 'rejected';
                          return {
                            ...prev,
                            usageFilter: nextRejected ? 'rejected' : 'ALL',
                            sortBy: nextRejected ? 'reject_desc' : 'default',
                          };
                        });
                        setCurrentPage(1);
                      }}
                    >
                      有驳回 {stats.sceneGroupRejectedCount ?? 0} 组
                    </Tag>
                  </Space>
                )}
              <Text
                type="secondary"
                style={{ fontSize: 12.5, whiteSpace: 'nowrap' }}
              >
                {kindFilter === 'env_sheet' ? (
                  <>
                    命中 <Text strong>{totalEntryCount}</Text> 组（共{' '}
                    <Text strong>{totalEnvViewCount}</Text> 视角）
                  </>
                ) : (
                  <>
                    命中 <Text strong>{totalEntryCount}</Text> 项
                    {!isServerPaged &&
                      displayEntries.length !== items.length && (
                        <>（共 {items.length} 条记录）</>
                      )}
                  </>
                )}
              </Text>
              {showToolbar && actionButtons}
            </Space>
          </Flex>
        </Card>

        {isLoading ? (
          <Flex justify="center" align="center" style={{ padding: 64 }}>
            <Spin size="large" />
          </Flex>
        ) : displayEntries.length === 0 ? (
          <Card variant="outlined" style={{ borderRadius: 10 }}>
            <Empty
              description={
                hasFilter
                  ? '当前筛选条件下暂无匹配的摄影剧本'
                  : '剧本库暂无数据：完成原帖图片筛选后运行反推技能，再点击右上角「导入剧本」从 /Volumes/H/种草摄影剧本库 同步入库（0 原图）'
              }
            />
          </Card>
        ) : (
          <>
            <Row gutter={[12, 12]}>
              {pagedEntries.map((entry) =>
                entry.entryType === 'env_group' ? (
                  <JdEnvSceneGroupCard
                    key={entry.key}
                    entry={entry}
                    canAuditAssets={canAuditAssets}
                    hotThreshold={stats.hotThreshold}
                    togglingGroupId={togglingGroupId}
                    deletingGroupId={deletingGroupId}
                    onToggleGroupEnabled={(sgid, checked) =>
                      void handleToggleSceneGroupEnabled(sgid, checked)
                    }
                    onOpenEditModal={setEditTagModal}
                    onQuickRestoreActive={(sgid) =>
                      void handleQuickRestoreActive('env_group', sgid)
                    }
                    onOpenGroupDetail={setActiveGroupId}
                    onDeleteGroup={(sgid) => void handleDeleteSceneGroup(sgid)}
                  />
                ) : (
                  <JdSingleVisualAssetCard
                    key={entry.key}
                    item={entry.item}
                    canAuditAssets={canAuditAssets}
                    hotThreshold={stats.hotThreshold}
                    togglingId={togglingId}
                    deletingId={deletingId}
                    onToggleEnabled={(item, checked) =>
                      void handleToggleEnabled(item, checked)
                    }
                    onOpenEditModal={setEditTagModal}
                    onQuickRestoreActive={(id) =>
                      void handleQuickRestoreActive('pose', id)
                    }
                    onDeleteAsset={(item) => void handleDeleteAsset(item)}
                    onOpenPersonaModal={setPersonaModalData}
                    onOpenRecipeDetail={setActiveRecipeItem}
                  />
                ),
              )}
            </Row>

            {totalEntryCount > pageSize && (
              <Flex justify="flex-end" style={{ marginTop: 4 }}>
                <Pagination
                  size="small"
                  current={currentPage}
                  pageSize={pageSize}
                  total={totalEntryCount}
                  showSizeChanger
                  pageSizeOptions={[12, 24, 48]}
                  showTotal={(t) =>
                    kindFilter === 'env_sheet' ? `共 ${t} 组空镜` : `共 ${t} 项`
                  }
                  onChange={(p, ps) => {
                    setCurrentPage(p);
                    setPageSize(ps);
                  }}
                />
              </Flex>
            )}
          </>
        )}
      </Flex>

      {localSyncModal}

      <JdEnvGroupDetailModal
        activeGroup={activeGroup}
        canAuditAssets={canAuditAssets}
        togglingId={togglingId}
        deletingId={deletingId}
        deletingGroupId={deletingGroupId}
        onClose={() => setActiveGroupId(null)}
        onDeleteGroup={(sgid) => void handleDeleteSceneGroup(sgid)}
        onToggleAssetEnabled={(v, checked) =>
          void handleToggleEnabled(v, checked)
        }
        onDeleteAsset={(v) => void handleDeleteAsset(v)}
      />

      <JdPersonaMultiviewModal
        open={Boolean(personaModalData)}
        title={personaModalData?.title}
        genderLabel={personaModalData?.genderLabel}
        ageLabel={personaModalData?.ageLabel}
        hair={personaModalData?.hair}
        faceBone={personaModalData?.faceBone}
        skinTexture={personaModalData?.skinTexture}
        vibeKeywords={personaModalData?.vibeKeywords}
        promptOnly={personaModalData?.promptOnly}
        multiviewPromptCn={personaModalData?.multiviewPromptCn}
        multiviewPromptFile={personaModalData?.multiviewPromptFile}
        distilledAppearanceCn={personaModalData?.distilledAppearanceCn}
        expressionManagement={personaModalData?.expressionManagement}
        microActionRules={personaModalData?.microActionRules}
        onClose={() => setPersonaModalData(null)}
      />

      <JdVisualAssetEditTagModal
        editTagModal={editTagModal}
        setEditTagModal={setEditTagModal}
        onSave={() => void handleSaveEditTags()}
      />

      <JdSceneRecipeDetailModal
        item={activeRecipeItem}
        onClose={() => setActiveRecipeItem(null)}
      />

      <JdPersonaGenerateModal
        open={personaGenModalOpen}
        onClose={() => setPersonaGenModalOpen(false)}
        onSuccess={() => void invalidateAssets()}
      />
    </>
  );
};

/**
 * 京东图文「多模态视觉资产库（线稿 · 纯净空镜 · 色卡 · 人设 · 光影）」抽屉入口：
 * 支持传入 initialKind / initialCatL3 从详情页或制作池按分类一键直达。
 */
export const JdVisualAssetLibraryDrawer: React.FC<
  JdVisualAssetLibraryDrawerProps
> = ({ open, initialKind, initialCatL3, onClose }) => {
  const { token } = theme.useToken();
  const [totalCount, setTotalCount] = useState<number>(0);

  const { actionButtons, localSyncModal } = useVisualAssetImportActions();

  return (
    <>
      <Drawer
        title={
          <Space size={10}>
            <PictureOutlined style={{ color: token.colorPrimary }} />
            <span>实拍空镜剧本与虚拟人物资产库（四宫格直出 · 单格 QA 兜底）</span>
            <Tag color="magenta" style={{ margin: 0 }}>
              共 {totalCount} 项资产
            </Tag>
          </Space>
        }
        size={1080}
        open={open}
        onClose={onClose}
        destroyOnHidden
        extra={actionButtons}
      >
        <JdVisualAssetLibraryView
          active={open}
          initialKind={initialKind}
          initialCatL3={initialCatL3}
          showToolbar={false}
          onStatsChange={setTotalCount}
        />
      </Drawer>

      {localSyncModal}
    </>
  );
};
