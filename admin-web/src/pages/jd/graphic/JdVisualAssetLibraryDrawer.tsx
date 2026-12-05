import {
  BgColorsOutlined,
  BulbOutlined,
  CameraOutlined,
  CheckCircleOutlined,
  DeleteOutlined,
  EditOutlined,
  EyeOutlined,
  FileTextOutlined,
  FolderOpenOutlined,
  PictureOutlined,
  ReloadOutlined,
  SearchOutlined,
  UploadOutlined,
  UserOutlined,
} from '@ant-design/icons';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import {
  Alert,
  App,
  Button,
  Card,
  Checkbox,
  Col,
  Drawer,
  Empty,
  Flex,
  Image,
  Input,
  Modal,
  Pagination,
  Popconfirm,
  Row,
  Select,
  Space,
  Spin,
  Switch,
  Tag,
  Tooltip,
  Typography,
  theme,
  Upload,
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
  JdVisualAssetItem,
  JdVisualAssetStats,
} from '@/services/manage/types';
import { JdPersonaMultiviewModal } from './JdPersonaMultiviewModal';
import {
  buildJdThumbImageUrl,
  JD_IMAGE_FALLBACK_DATA_URI,
  JdGridPreviewImage,
  JdImagePreviewGroup,
} from './JdSafeImage';
import {
  CAMERA_RULE_SUBKIND_OPTIONS,
  COLOR_BUCKET_LABEL_MAP,
  DEFAULT_VISUAL_ASSET_FILTERS,
  formatAgeGroupLabel,
  formatColorBucketLabel,
  formatEnvVariantLabel,
  formatExpressionVibeLabel,
  formatGazeModeLabel,
  formatGenderLabel,
  formatGreenFoliageRatioLabel,
  formatLightingTagLabel,
  formatPoseFamilyLabel,
  formatPropTagLabel,
  formatSceneGroupShortLabel,
  formatSceneTypeLabel,
  formatVibeKeywordsText,
  normalizeColorBucketKey,
  normalizeInitialVisualKind,
  PERSONA_AGE_GROUP_FILTER_OPTIONS,
  PERSONA_GENDER_FILTER_OPTIONS,
  POSE_BACK_FILTER_OPTIONS,
  readStringField,
  resolveColorBaseBucket,
  resolveColorFamilyLabel,
  resolveVisualAssetTitleAndCode,
  sanitizeVisualAssetFiltersForKind,
  type VisualAssetFilterState,
} from './jdVisualRecipeHelpers';

const { Text } = Typography;

const DEFAULT_LOCAL_ASSET_DIR = '/Volumes/H/运动户外_实拍资产库';

const KIND_LABEL_MAP: Record<string, { label: string; color: string }> = {
  pose_single: { label: '动作线稿', color: 'blue' },
  env_sheet: { label: '实景空镜组', color: 'green' },
  color_harmony: { label: '穿搭色卡', color: 'purple' },
  persona_card: { label: '素人骨相卡', color: 'cyan' },
  camera_card: { label: '机位规则', color: 'gold' },
  lighting_rule: { label: '光影规则', color: 'orange' },
};

const SLOT_SHORT_MAP: Record<string, string> = {
  FULL_BODY: '全身穿搭',
  HALF_BODY: '半身特写',
  DYNAMIC_SEATED: '动态/坐姿',
  DETAIL_POV: '局部/微距',
  ENV_CLEAN: '纯净空镜',
};

const POSE_POOL_LABEL_MAP: Record<string, { label: string; color: string }> = {
  WEAR_FULL: { label: '全身穿搭池', color: 'blue' },
  WEAR_UPPER: { label: '上装半身池', color: 'cyan' },
  WEAR_FOOT: { label: '穿戴看鞋池', color: 'geekblue' },
  STILL_PAIR: { label: '静物鞋履摆拍', color: 'purple' },
  STILL_ITEM: { label: '静物器物摆拍', color: 'gold' },
};

const POSE_POOL_OPTIONS = [
  { label: '全部动作池', value: 'ALL' },
  { label: '全身穿搭池', value: 'WEAR_FULL' },
  { label: '上装半身池', value: 'WEAR_UPPER' },
  { label: '穿戴看鞋池', value: 'WEAR_FOOT' },
  { label: '静物鞋履摆拍', value: 'STILL_PAIR' },
  { label: '静物器物摆拍', value: 'STILL_ITEM' },
];

const CLEAN_POSE_GENDER_OPTIONS = [
  { label: '全部性别', value: 'ALL' },
  { label: '男模特', value: 'male' },
  { label: '女模特', value: 'female' },
  { label: '静物无性别', value: 'none' },
];

const COLOR_MODE_OPTIONS = [
  { label: '全部形态', value: 'ALL' },
  { label: '穿戴穿搭', value: 'wearable' },
  { label: '静物器物', value: 'object' },
];

const SCENE_USAGE_OPTIONS = [
  { label: '全部用途', value: 'ALL' },
  { label: '人物实景', value: 'human' },
  { label: '静物微景', value: 'still' },
];

const SPACE_ENV_OPTIONS = [
  { label: '全部空间', value: 'ALL' },
  { label: '室外实景', value: 'outdoor' },
  { label: '室内实景', value: 'indoor' },
];

const SEASON_TAG_OPTIONS = [
  { label: '全部季节温感', value: 'ALL' },
  { label: '四季通用', value: 'all_season' },
  { label: '秋冬冷感', value: 'autumn_winter' },
  { label: '春夏绿意', value: 'spring_summer' },
];

type UnifiedAssetStatusValue = 'ALL' | 'enabled' | 'needs_adjust' | 'disabled';

const UNIFIED_STATUS_OPTIONS: Array<{
  label: string;
  value: UnifiedAssetStatusValue;
}> = [
  { label: '全部状态', value: 'ALL' },
  { label: '启用中', value: 'enabled' },
  { label: '待调整池', value: 'needs_adjust' },
  { label: '已停用', value: 'disabled' },
];

function stripCategoryTitlePrefix(title: string, catL3?: string): string {
  const cleanTitle = title.trim();
  const cat = (catL3 || '').trim();
  if (cat && cleanTitle.startsWith(cat)) {
    const rest = cleanTitle.slice(cat.length).replace(/^[\s·•\-—/｜|]+/, '').trim();
    if (rest) return rest;
  }
  const idx = cleanTitle.indexOf('·');
  if (idx > 0 && idx <= 8) {
    const rest = cleanTitle.slice(idx + 1).trim();
    if (rest) return rest;
  }
  return cleanTitle;
}

function formatSeasonTagLabel(seasonTag?: string): { label: string; color: string } {
  const s = (seasonTag || '').trim().toLowerCase();
  if (s === 'autumn_winter') return { label: '秋冬冷感', color: 'orange' };
  if (s === 'spring_summer') return { label: '春夏绿意', color: 'green' };
  return { label: '四季通用', color: 'geekblue' };
}

interface EnvSceneGroupEntry {
  entryType: 'env_group';
  key: string;
  sceneGroupId: string;
  views: JdVisualAssetItem[];
}

interface SingleVisualAssetEntry {
  entryType: 'single';
  key: string;
  item: JdVisualAssetItem;
}

type VisualAssetDisplayEntry = EnvSceneGroupEntry | SingleVisualAssetEntry;

function buildAssetVersionedUrl(item: JdVisualAssetItem): string {
  const raw = (item.fileUrl || '').trim();
  if (!raw) return '';
  return item.updatedAt
    ? `${raw}${raw.includes('?') ? '&' : '?'}v=${item.updatedAt}`
    : raw;
}

function stripEnvViewSuffix(title: string): string {
  return title
    .replace(/[·•\-—|/]*\s*[（(]?\s*(?:第\s*)?(?:视角|机位)\s*\d+(?:\s*\/\s*\d+)?\s*[）)]?\s*$/i, '')
    .replace(/[·•\-—|/]*\s*V\d+\s*$/i, '')
    .replace(/[·•\-—|/]+$/g, '')
    .trim();
}

function parseViewIndexNumber(item: JdVisualAssetItem, rawViewIdx: string): number {
  if (typeof item.viewIndex === 'number' && item.viewIndex > 0) {
    return item.viewIndex;
  }
  const m = rawViewIdx.match(/(\d+)/);
  return m ? Number(m[1]) : 1;
}

interface VisualAssetImportActionsOptions {
  onImportSuccess?: () => void;
  onRefresh?: () => Promise<unknown>;
  refreshLoading?: boolean;
}

/**
 * 复用资产包上传（.zip）、本机目录同步弹窗与顶部操作按钮组。
 */
function useVisualAssetImportActions({
  onImportSuccess,
  onRefresh,
  refreshLoading = false,
}: VisualAssetImportActionsOptions = {}) {
  const { message } = App.useApp();
  const queryClient = useQueryClient();

  const [localModalOpen, setLocalModalOpen] = useState<boolean>(false);
  const [localDirInput, setLocalDirInput] = useState<string>(
    DEFAULT_LOCAL_ASSET_DIR,
  );
  const [replaceAllOnSync, setReplaceAllOnSync] = useState<boolean>(false);
  const [importingZip, setImportingZip] = useState<boolean>(false);
  const [importingLocal, setImportingLocal] = useState<boolean>(false);
  const [purgingAll, setPurgingAll] = useState<boolean>(false);

  const invalidateAssets = useCallback(async () => {
    await queryClient.invalidateQueries({
      queryKey: ['jd-graphic-visual-assets'],
    });
    await queryClient.invalidateQueries({
      queryKey: ['jd-graphic-preview-prompt'],
    });
    await queryClient.invalidateQueries({
      queryKey: ['jd-graphic-content-recipe'],
    });
  }, [queryClient]);

  const handlePurgeAll = async () => {
    setPurgingAll(true);
    try {
      const res = await jdApi.purgeAllJdVisualAssets();
      message.success(`已彻底清空视觉资产库（共删除 ${res.purged} 项）`);
      onImportSuccess?.();
      await invalidateAssets();
    } catch (e: unknown) {
      message.error(e instanceof Error ? e.message : '清空视觉资产库失败');
    } finally {
      setPurgingAll(false);
    }
  };

  const handleUploadZip = async (file: File) => {
    setImportingZip(true);
    try {
      const res = await jdApi.importJdVisualAssetsZip(file);
      message.success(
        `资产包导入完成：新增 ${res.imported} · 更新 ${res.updated} · 共 ${res.total} 条`,
      );
      onImportSuccess?.();
      await invalidateAssets();
    } catch (e: unknown) {
      message.error(e instanceof Error ? e.message : '资产包导入失败');
    } finally {
      setImportingZip(false);
    }
    return false;
  };

  const handleImportLocalDir = async () => {
    const trimmed = localDirInput.trim();
    if (!trimmed) {
      message.warning('请输入本机资产库目录路径');
      return;
    }
    setImportingLocal(true);
    try {
      const res = await jdApi.importJdVisualAssetsLocalDir(trimmed, {
        replaceAll: replaceAllOnSync,
      });
      message.success(
        `目录同步完成：新增 ${res.imported} · 更新 ${res.updated} · 共 ${res.total} 条`,
      );
      setLocalModalOpen(false);
      onImportSuccess?.();
      await invalidateAssets();
    } catch (e: unknown) {
      message.error(e instanceof Error ? e.message : '本机目录同步失败');
    } finally {
      setImportingLocal(false);
    }
  };

  const actionButtons = (
    <Space size={8} wrap>
      <Upload
        accept=".zip"
        showUploadList={false}
        disabled={importingZip}
        beforeUpload={(file) => void handleUploadZip(file)}
      >
        <Button icon={<UploadOutlined />} loading={importingZip}>
          上传资产包 (.zip)
        </Button>
      </Upload>
      <Button
        type="primary"
        icon={<FolderOpenOutlined />}
        onClick={() => setLocalModalOpen(true)}
      >
        从本机目录同步入库
      </Button>
      <Popconfirm
        title="确认彻底清空视觉资产库？"
        description="将永久删除当前库内全部动作线稿、空镜、色卡、人设与规则及托管图片（不影响任务池与成片），清空后可重新同步提交。"
        okText="确认清空"
        cancelText="取消"
        okButtonProps={{ danger: true, loading: purgingAll }}
        onConfirm={() => void handlePurgeAll()}
      >
        <Button danger icon={<DeleteOutlined />} loading={purgingAll}>
          清空资产库
        </Button>
      </Popconfirm>
      <Tooltip title="刷新资产列表">
        <Button
          icon={<ReloadOutlined />}
          loading={refreshLoading}
          onClick={() => void (onRefresh ? onRefresh() : invalidateAssets())}
        />
      </Tooltip>
    </Space>
  );

  const localSyncModal = (
    <Modal
      centered
      width={520}
      open={localModalOpen}
      title="从本机目录同步实拍资产库"
      okText="立即同步入库"
      cancelText="取消"
      confirmLoading={importingLocal}
      onCancel={() => setLocalModalOpen(false)}
      onOk={() => void handleImportLocalDir()}
    >
      <Flex vertical gap={12}>
        <Alert
          type="info"
          showIcon
          title="将直接扫描服务端本机资产库目录（优先读取 system_assets_pack/，兼容根级旧目录），入库并刷新索引快照。"
        />
        <div>
          <Text strong style={{ display: 'block', marginBottom: 6 }}>
            本机资产库目录路径
          </Text>
          <Input
            value={localDirInput}
            onChange={(e) => setLocalDirInput(e.target.value)}
            placeholder={DEFAULT_LOCAL_ASSET_DIR}
            allowClear
          />
        </div>
        <Checkbox
          checked={replaceAllOnSync}
          onChange={(e) => setReplaceAllOnSync(e.target.checked)}
        >
          同步前清空旧版视觉资产（切换全量新资产包时建议勾选）
        </Checkbox>
      </Flex>
    </Modal>
  );

  return {
    invalidateAssets,
    actionButtons,
    localSyncModal,
  };
}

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
> = ({
  active = true,
  initialKind,
  showToolbar = true,
  onStatsChange,
}) => {
  const { token } = theme.useToken();
  const { message } = App.useApp();

  const [filters, setFilters] = useState<VisualAssetFilterState>(() => {
    const { kindFilter: initKind, ruleSubKindFilter: initSubKind } =
      normalizeInitialVisualKind(initialKind);
    return {
      ...DEFAULT_VISUAL_ASSET_FILTERS,
      kindFilter: initKind === 'ALL' ? 'pose_single' : initKind,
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
  const [editTagModal, setEditTagModal] = useState<{
    mode: 'pose' | 'env_group';
    id?: number;
    sceneGroupId?: string;
    title: string;
    posePool: string;
    sceneUsage: string;
    spaceEnv: string;
    seasonTag: string;
    assetStatus: string;
    adjustNote: string;
    saving: boolean;
  } | null>(null);
  const [personaModalData, setPersonaModalData] = useState<{
    title: string;
    genderLabel?: string;
    ageLabel?: string;
    hair?: string;
    faceBone?: string;
    skinTexture?: string;
    vibeKeywords?: string | string[];
    promptOnly?: boolean;
    multiviewPromptCn?: string;
    multiviewPromptFile?: string;
    distilledAppearanceCn?: string;
    expressionManagement?: string;
    microActionRules?: string;
  } | null>(null);
  const {
    kindFilter,
    ruleSubKindFilter,
    genderFilter,
    ageGroupFilter,
    backPoseFilter,
    colorBucketFilter,
    productModeFilter,
    posePoolFilter,
    sceneUsageFilter,
    spaceEnvFilter,
    seasonTagFilter,
    assetStatusFilter,
    enabledFilter,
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
        return { ...prev, assetStatusFilter: 'needs_adjust', enabledFilter: 'ALL' };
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
    const nextKind = nextKindRaw === 'ALL' ? 'pose_single' : nextKindRaw;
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
      gender:
        (kindFilter === 'pose_single' || kindFilter === 'persona_card') &&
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
      sceneUsage:
        kindFilter === 'env_sheet' && sceneUsageFilter !== 'ALL'
          ? sceneUsageFilter
          : undefined,
      spaceEnv:
        kindFilter === 'env_sheet' && spaceEnvFilter !== 'ALL'
          ? spaceEnvFilter
          : undefined,
      seasonTag:
        kindFilter === 'env_sheet' && seasonTagFilter !== 'ALL'
          ? seasonTagFilter
          : undefined,
      assetStatus:
        assetStatusFilter !== 'ALL' ? assetStatusFilter : undefined,
      enabled: enabledFilter !== 'ALL' ? enabledFilter : undefined,
      keyword: appliedKeyword || undefined,
    };
  }, [
    kindFilter,
    ruleSubKindFilter,
    genderFilter,
    ageGroupFilter,
    backPoseFilter,
    colorBucketFilter,
    productModeFilter,
    posePoolFilter,
    sceneUsageFilter,
    spaceEnvFilter,
    seasonTagFilter,
    assetStatusFilter,
    enabledFilter,
    appliedKeyword,
  ]);

  const { data, isLoading, isFetching, refetch } = useQuery({
    queryKey: ['jd-graphic-visual-assets', queryParams],
    queryFn: () => jdApi.listJdVisualAssets(queryParams),
    enabled: active,
  });

  const { invalidateAssets, actionButtons, localSyncModal } =
    useVisualAssetImportActions({
      onImportSuccess: () => setCurrentPage(1),
      onRefresh: refetch,
      refreshLoading: isFetching,
    });

  const rawItems = data?.items || [];
  // 兼容客户端过滤兜底（若后端部分参数尚未完全展开筛选）
  const items = useMemo(() => {
    return rawItems.filter((it) => {
      if (kindFilter === 'camera_lighting') {
        if (ruleSubKindFilter !== 'ALL') {
          if (it.assetKind !== ruleSubKindFilter) return false;
        } else if (
          it.assetKind !== 'camera_card' &&
          it.assetKind !== 'lighting_rule'
        ) {
          return false;
        }
      } else if (kindFilter !== 'ALL' && it.assetKind !== kindFilter) {
        return false;
      }

      const resolved = resolveVisualAssetTitleAndCode(it);

      if (
        genderFilter !== 'ALL' &&
        (kindFilter === 'pose_single' || kindFilter === 'persona_card')
      ) {
        const g = (it.gender || readStringField(resolved.meta, 'gender') || '')
          .trim()
          .toLowerCase();
        const target = genderFilter.toLowerCase();
        const matched =
          (target === 'male' && (g === 'male' || g === 'm' || g === '男')) ||
          (target === 'female' &&
            (g === 'female' || g === 'f' || g === '女')) ||
          (target === 'unisex' &&
            (g === 'unisex' ||
              g === 'u' ||
              g === '通用' ||
              g === '男女通用')) ||
          (target === 'none' &&
            (g === 'none' ||
              g === '静物无性别' ||
              (!g && it.productMode === 'object')));
        if (!matched) return false;
      }

      if (ageGroupFilter !== 'ALL' && kindFilter === 'persona_card') {
        const ag = resolved.ageGroup.toLowerCase();
        const targetAg = ageGroupFilter.toLowerCase();
        if (targetAg === 'universal') {
          if (ag !== 'all' && ag !== 'universal') return false;
        } else if (ag !== targetAg) {
          return false;
        }
      }

      if (kindFilter === 'pose_single' && backPoseFilter !== 'ALL') {
        const wantBack = backPoseFilter === 'true';
        if (Boolean(it.hasBackPose) !== wantBack) {
          return false;
        }
      }

      if (kindFilter === 'color_harmony' && colorBucketFilter !== 'ALL') {
        const targetBucket = normalizeColorBucketKey(colorBucketFilter);
        const itemBucket = normalizeColorBucketKey(
          readStringField(resolved.meta, 'bucket') || it.slot || '',
        );
        const itemBaseBucket = resolveColorBaseBucket(resolved.meta, it.slot);
        if (itemBucket !== targetBucket && itemBaseBucket !== targetBucket) {
          return false;
        }
      }

      if (kindFilter === 'color_harmony' && productModeFilter !== 'ALL') {
        const itemMode = (
          it.productMode ||
          (resolved.bodyZone === 'object' ? 'object' : 'wearable')
        ).toLowerCase();
        if (itemMode !== productModeFilter.toLowerCase()) {
          return false;
        }
      }

      if (kindFilter === 'pose_single' && posePoolFilter !== 'ALL') {
        const pp = (
          it.posePool ||
          readStringField(resolved.meta, 'pose_pool', 'posePool')
        ).toUpperCase();
        if (pp !== posePoolFilter.toUpperCase()) {
          return false;
        }
      }

      if (kindFilter === 'env_sheet' && sceneUsageFilter !== 'ALL') {
        const su = (
          it.sceneUsage ||
          readStringField(resolved.meta, 'scene_usage', 'sceneUsage') ||
          (it.productMode === 'object' ? 'still' : 'human')
        ).toLowerCase();
        if (su !== sceneUsageFilter.toLowerCase()) {
          return false;
        }
      }

      if (kindFilter === 'env_sheet' && spaceEnvFilter !== 'ALL') {
        const se = (
          it.spaceEnv ||
          readStringField(resolved.meta, 'space_env', 'spaceEnv') ||
          (resolved.meta?.is_indoor ? 'indoor' : 'outdoor')
        ).toLowerCase();
        if (se !== spaceEnvFilter.toLowerCase()) {
          return false;
        }
      }

      if (kindFilter === 'env_sheet' && seasonTagFilter !== 'ALL') {
        const st = (
          it.seasonTag ||
          readStringField(resolved.meta, 'season_tag', 'seasonTag') ||
          'all_season'
        ).toLowerCase();
        if (st !== seasonTagFilter.toLowerCase()) {
          return false;
        }
      }

      if (assetStatusFilter !== 'ALL') {
        const ast = (
          it.assetStatus ||
          readStringField(resolved.meta, 'asset_status', 'assetStatus') ||
          'active'
        ).toLowerCase();
        if (ast !== assetStatusFilter.toLowerCase()) {
          return false;
        }
      }

      return true;
    });
  }, [
    rawItems,
    kindFilter,
    ruleSubKindFilter,
    genderFilter,
    ageGroupFilter,
    backPoseFilter,
    colorBucketFilter,
    productModeFilter,
    posePoolFilter,
    sceneUsageFilter,
    spaceEnvFilter,
    seasonTagFilter,
    assetStatusFilter,
  ]);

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

  const colorCount = stats.colorCount ?? 0;
  const personaCount = stats.personaCount ?? 0;
  const cameraCount = stats.cameraCount ?? 0;
  const lightingCount = stats.lightingCount ?? 0;
  const enabledCount = stats.enabledCount ?? stats.total;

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
    return entries;
  }, [items]);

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

  const pagedEntries = useMemo(() => {
    const start = (currentPage - 1) * pageSize;
    return displayEntries.slice(start, start + pageSize);
  }, [displayEntries, currentPage, pageSize]);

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
    sceneUsageFilter !== 'ALL' ||
    spaceEnvFilter !== 'ALL' ||
    seasonTagFilter !== 'ALL' ||
    assetStatusFilter !== 'ALL' ||
    enabledFilter !== 'ALL' ||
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
      kindFilter: prev.kindFilter === 'ALL' ? 'pose_single' : prev.kindFilter,
    }));
    setKeywordInput('');
    setAppliedKeyword('');
    setCurrentPage(1);
  };

  const handleSelectKind = (targetKind: string) => {
    const nextKind =
      targetKind === 'ALL' ? 'pose_single' : targetKind;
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
          sceneUsage: editTagModal.sceneUsage,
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
          posePool: editTagModal.posePool,
          assetStatus: editTagModal.assetStatus,
          adjustNote: editTagModal.adjustNote,
        });
        message.success(`已更新动作 ${editTagModal.title} 池位与状态`);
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

  const renderAssetVisualHeader = (
    item: JdVisualAssetItem,
    title: string,
    meta: Record<string, unknown> | null,
  ) => {
    // 机位规则与光影规则为纯文本结构化规则，不展示多余占位图
    if (
      item.assetKind === 'camera_card' ||
      item.assetKind === 'lighting_rule'
    ) {
      const isLight = item.assetKind === 'lighting_rule';
      const rows = isLight
        ? [
            {
              k: '光影标签',
              v: formatLightingTagLabel(
                readStringField(meta, 'lighting_tag', 'lightingTag'),
              ),
            },
            { k: '自然光源', v: readStringField(meta, 'light', 'source') },
            {
              k: '色温氛围',
              v: [
                readStringField(meta, 'color_temp', 'colorTemp'),
                readStringField(meta, 'mood'),
              ]
                .filter(Boolean)
                .join(' · '),
            },
            {
              k: '明暗控制',
              v: readStringField(
                meta,
                'rule_text',
                'shadow_rule',
                'highlight_rule',
              ),
            },
          ].filter((r) => r.v)
        : [
            {
              k: '机型焦段',
              v: [
                readStringField(meta, 'device'),
                readStringField(meta, 'focal_length'),
              ]
                .filter(Boolean)
                .join(' · '),
            },
            {
              k: '光圈景深',
              v: [
                readStringField(meta, 'aperture'),
                readStringField(meta, 'dof'),
              ]
                .filter(Boolean)
                .join(' · '),
            },
            {
              k: '构图规则',
              v: readStringField(
                meta,
                'rule_text',
                'composition',
                'color_rule',
              ),
            },
          ].filter((r) => r.v);

      return (
        <div
          style={{
            height: 184,
            borderRadius: 8,
            padding: 12,
            background: token.colorFillQuaternary,
            border: `1px solid ${token.colorBorderSecondary}`,
            display: 'flex',
            flexDirection: 'column',
            justifyContent: 'space-between',
            overflow: 'hidden',
          }}
        >
          <Flex justify="space-between" align="center" gap={6}>
            <Space size={6}>
              {isLight ? (
                <BulbOutlined style={{ color: '#ea580c' }} />
              ) : (
                <CameraOutlined style={{ color: token.colorWarning }} />
              )}
              <Text strong ellipsis style={{ fontSize: 12.5 }}>
                {isLight ? '光学光影规则' : '相机机位规则'}
              </Text>
            </Space>
            <Tag color="gold" style={{ margin: 0, fontSize: 10.5 }}>
              纯文本入词
            </Tag>
          </Flex>
          <Flex vertical gap={5} style={{ fontSize: 11.5, marginTop: 6 }}>
            {rows.length > 0 ? (
              rows.slice(0, 3).map((r) => (
                <div
                  key={r.k}
                  style={{
                    display: 'flex',
                    gap: 6,
                    lineHeight: 1.4,
                    color: token.colorTextSecondary,
                  }}
                >
                  <Text
                    type="secondary"
                    style={{ fontSize: 11, flexShrink: 0 }}
                  >
                    {r.k}：
                  </Text>
                  <Text
                    ellipsis={{ tooltip: r.v }}
                    style={{ fontSize: 11.5, color: token.colorText }}
                  >
                    {r.v}
                  </Text>
                </div>
              ))
            ) : (
              <Text type="secondary" style={{ fontSize: 11.5 }}>
                {item.promptText || title}
              </Text>
            )}
          </Flex>
        </div>
      );
    }

    if (item.assetKind === 'color_harmony') {
      const ruleMeta =
        meta &&
        typeof meta.rule === 'object' &&
        meta.rule !== null &&
        !Array.isArray(meta.rule)
          ? (meta.rule as Record<string, unknown>)
          : meta;
      const primaryHex =
        readStringField(meta, 'primary_hex', 'main_hex', 'dominant_hex') ||
        readStringField(ruleMeta, 'primary_hex', 'main_hex', 'dominant_hex');
      const swatches = [
        {
          label: '内搭',
          hex: readStringField(ruleMeta, 'inner_layer_hex'),
        },
        {
          label: '下装',
          hex: readStringField(ruleMeta, 'secondary_garment_hex'),
        },
        {
          label: '鞋履',
          hex: readStringField(ruleMeta, 'footwear_hex'),
        },
        {
          label: '背景',
          hex: readStringField(ruleMeta, 'background_hex'),
        },
      ].filter((s) => s.hex);

      return (
        <div
          style={{
            height: 184,
            borderRadius: 8,
            padding: 10,
            background: token.colorFillQuaternary,
            border: `1px solid ${token.colorBorderSecondary}`,
            display: 'flex',
            flexDirection: 'column',
            justifyContent: 'space-between',
            gap: 8,
          }}
        >
          <Flex
            align="center"
            justify="space-between"
            gap={8}
            style={{
              padding: '7px 10px',
              borderRadius: 6,
              background: token.colorBgContainer,
              border: `1px solid ${token.colorBorderSecondary}`,
            }}
          >
            <Flex align="center" gap={8}>
              <span
                style={{
                  width: 22,
                  height: 22,
                  borderRadius: 5,
                  background: primaryHex || swatches[0]?.hex || '#cbd5e1',
                  border: '1px solid rgba(0,0,0,0.12)',
                  flexShrink: 0,
                }}
              />
              <div>
                <div style={{ fontSize: 11, color: token.colorTextSecondary }}>
                  主品基调
                </div>
                <div
                  style={{
                    fontSize: 12,
                    fontWeight: 600,
                    fontFamily: 'monospace',
                    color: token.colorText,
                  }}
                >
                  {primaryHex || '自适应主色'}
                </div>
              </div>
            </Flex>
            <BgColorsOutlined
              style={{ color: token.colorPrimary, fontSize: 15 }}
            />
          </Flex>
          <Row gutter={[6, 6]}>
            {swatches.map((sw) => (
              <Col span={12} key={sw.label}>
                <Flex
                  align="center"
                  gap={6}
                  style={{
                    padding: '6px 8px',
                    borderRadius: 6,
                    background: token.colorBgContainer,
                    border: `1px solid ${token.colorBorderSecondary}`,
                  }}
                >
                  <span
                    style={{
                      width: 16,
                      height: 16,
                      borderRadius: 4,
                      background: sw.hex,
                      border: '1px solid rgba(0,0,0,0.12)',
                      flexShrink: 0,
                    }}
                  />
                  <div style={{ minWidth: 0 }}>
                    <div
                      style={{ fontSize: 11, color: token.colorTextSecondary }}
                    >
                      {sw.label}
                    </div>
                    <div
                      style={{
                        fontSize: 11,
                        fontFamily: 'monospace',
                        color: token.colorText,
                      }}
                    >
                      {sw.hex}
                    </div>
                  </div>
                </Flex>
              </Col>
            ))}
          </Row>
        </div>
      );
    }

    const isPersona = item.assetKind === 'persona_card';
    const isPersonaPromptOnly =
      isPersona &&
      (Boolean(
        item.promptOnly ?? item.prompt_only ?? meta?.prompt_only,
      ) ||
        !item.fileUrl);

    if (item.fileUrl && !isPersonaPromptOnly) {
      const versionedFileUrl = item.updatedAt
        ? `${item.fileUrl}${item.fileUrl.includes('?') ? '&' : '?'}v=${item.updatedAt}`
        : item.fileUrl;
      return (
        <div
          style={{
            height: 184,
            borderRadius: 8,
            overflow: 'hidden',
            background: '#ffffff',
            border: `1px solid ${token.colorBorderSecondary}`,
            display: 'flex',
            alignItems: 'center',
            justifyContent: 'center',
          }}
        >
          <Image
            src={buildJdThumbImageUrl(versionedFileUrl)}
            preview={{ src: buildJdImageUrl(versionedFileUrl) }}
            fallback={JD_IMAGE_FALLBACK_DATA_URI}
            alt={title}
            width="100%"
            height={184}
            style={{
              objectFit: 'contain',
              display: 'block',
              background: '#ffffff',
            }}
          />
        </div>
      );
    }

    if (isPersona) {
      const genderText =
        formatGenderLabel(readStringField(meta, 'gender') || item.gender) ||
        '-';
      const ageLabelText =
        formatAgeGroupLabel(
          readStringField(meta, 'age_group', 'ageGroup') || item.ageGroup,
          readStringField(meta, 'age'),
        ) || '-';
      const hairText =
        readStringField(meta, 'hair') || '自然日常发式 · 无真人底照';

      return (
        <div
          style={{
            height: 76,
            borderRadius: 8,
            padding: '10px 12px',
            background: `linear-gradient(135deg, ${token.colorInfoBg} 0%, ${token.colorFillQuaternary} 100%)`,
            border: `1px solid ${token.colorInfoBorder || token.colorBorderSecondary}`,
            display: 'flex',
            flexDirection: 'column',
            justifyContent: 'space-between',
            overflow: 'hidden',
          }}
        >
          <Flex justify="space-between" align="center" gap={6}>
            <Space size={6}>
              <UserOutlined style={{ color: token.colorInfo, flexShrink: 0 }} />
              <Text strong style={{ fontSize: 12.5 }}>
                {genderText} · {ageLabelText}
              </Text>
            </Space>
            <Tag color="cyan" style={{ margin: 0, fontSize: 10.5, flexShrink: 0 }}>
              纯文本 · 零真人照
            </Tag>
          </Flex>
          <Text type="secondary" ellipsis style={{ fontSize: 11.5 }}>
            发型：{hairText}
          </Text>
        </div>
      );
    }

    return (
      <div
        style={{
          height: 184,
          borderRadius: 8,
          padding: 12,
          background: token.colorFillQuaternary,
          border: `1px solid ${token.colorBorderSecondary}`,
          display: 'flex',
          flexDirection: 'column',
          justifyContent: 'space-between',
        }}
      >
        <Space size={6}>
          <CameraOutlined style={{ color: token.colorWarning }} />
          <Text strong style={{ fontSize: 13 }}>
            {title}
          </Text>
        </Space>
        <Flex
          vertical
          gap={4}
          style={{ fontSize: 12, color: token.colorTextSecondary }}
        >
          <div>机型：{readStringField(meta, 'device') || '-'}</div>
          <div
            style={{
              overflow: 'hidden',
              textOverflow: 'ellipsis',
              whiteSpace: 'nowrap',
            }}
          >
            景深：{readStringField(meta, 'dof') || '-'}
          </div>
          <div
            style={{
              overflow: 'hidden',
              textOverflow: 'ellipsis',
              whiteSpace: 'nowrap',
            }}
          >
            光线：{readStringField(meta, 'light') || '-'}
          </div>
        </Flex>
      </div>
    );
  };

  const summaryCards = [
    {
      key: 'pose_single',
      label: '动作线稿',
      value: stats.poseCount,
      color: token.colorPrimary,
      hint: '点击筛选男女/分龄动作线稿',
      activeCard: kindFilter === 'pose_single',
    },
    {
      key: 'env_sheet',
      label: '实景空镜组',
      value: stats.sceneGroupCount
        ? `${stats.sceneGroupCount}组`
        : stats.envCount,
      subText: stats.sceneGroupCount ? `共 ${stats.envCount} 视角` : undefined,
      color: token.colorSuccess,
      hint: '点击筛选多视角实景空镜',
      activeCard: kindFilter === 'env_sheet',
    },
    {
      key: 'color_harmony',
      label: '穿搭色卡',
      value: colorCount,
      color: '#722ed1',
      hint: '点击筛选部位自适应色卡',
      activeCard: kindFilter === 'color_harmony',
    },
    {
      key: 'persona_card',
      label: '素人骨相卡',
      value: personaCount,
      color: '#0891b2',
      hint: '点击筛选分年龄段纯文本素人骨相档案',
      activeCard: kindFilter === 'persona_card',
    },
    {
      key: 'camera_lighting',
      label: '机位与光影规则',
      value: cameraCount + lightingCount,
      subText: `机位 ${cameraCount} · 光影 ${lightingCount}`,
      color: '#d97706',
      hint: '点击筛选机位规则与自然光影规则',
      activeCard: kindFilter === 'camera_lighting',
    },
  ];

  const searchPlaceholder =
    kindFilter === 'pose_single'
      ? '搜索动作标题 / 编号 / 提示词'
      : kindFilter === 'env_sheet'
        ? '搜索空镜标题 / 场景组 / 提示词'
        : kindFilter === 'color_harmony'
          ? '搜索色卡名称 / 色值 / 场景描述'
          : kindFilter === 'persona_card'
            ? '搜索素人标题 / 年龄 / 骨相 / 肤质 / 微动作'
            : kindFilter === 'camera_lighting'
              ? '搜索规则标题 / 机型焦段 / 景深 / 光影'
              : '搜索中文标题 / 编号 / 提示词';

  return (
    <>
      <Flex vertical gap={12}>
        {showToolbar && (
          <Flex justify="space-between" align="center" wrap="wrap" gap={10}>
            <Space size={8} wrap>
              <PictureOutlined style={{ color: token.colorPrimary }} />
              <Text strong style={{ fontSize: 15 }}>
                多模态视觉资产库（线稿 · 实景空镜组 · 色卡 · 人设 · 机位光影）
              </Text>
              <Tag color="blue" style={{ margin: 0 }}>
                已启用 {enabledCount} / 共 {stats.total} 项
              </Tag>
            </Space>
            {actionButtons}
          </Flex>
        )}

        {(stats.needsAdjustCount || 0) > 0 && (
          <Alert
            type="warning"
            showIcon
            title={`当前有 ${stats.needsAdjustCount} 项视觉资产处于「待调整」池（已自动暂停生图调度，等待优化或恢复）`}
            action={
              <Space size={6}>
                <Button
                  size="small"
                  type="primary"
                  ghost
                  onClick={() => {
                    setFilters((prev) => ({
                      ...DEFAULT_VISUAL_ASSET_FILTERS,
                      kindFilter:
                        prev.kindFilter === 'ALL' ? 'pose_single' : prev.kindFilter,
                      assetStatusFilter: 'needs_adjust',
                      enabledFilter: 'ALL',
                    }));
                    setCurrentPage(1);
                  }}
                >
                  查看待调整池
                </Button>
                {assetStatusFilter === 'needs_adjust' && (
                  <Button
                    size="small"
                    onClick={() => handleUnifiedStatusChange('ALL')}
                  >
                    返回全部
                  </Button>
                )}
              </Space>
            }
          />
        )}

        {/* 顶部 5 类资产概览统计卡（点击切换板块 Tab） */}
        <div
          style={{
            display: 'grid',
            gridTemplateColumns: 'repeat(5, minmax(0, 1fr))',
            gap: 10,
          }}
        >
          {summaryCards.map((card) => (
            <Tooltip
              key={card.key}
              title={card.activeCard ? '当前正在浏览该板块' : card.hint}
            >
              <Card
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
                styles={{ body: { padding: '10px 14px' } }}
              >
                <Text type="secondary" style={{ fontSize: 12 }}>
                  {card.label}
                </Text>
                <Flex align="baseline" justify="space-between" gap={6}>
                  <div
                    style={{
                      fontSize: 20,
                      fontWeight: 600,
                      color: card.color,
                      fontVariantNumeric: 'tabular-nums',
                      lineHeight: 1.35,
                    }}
                  >
                    {card.value}
                  </div>
                  {card.subText && (
                    <Text type="secondary" style={{ fontSize: 11 }}>
                      {card.subText}
                    </Text>
                  )}
                </Flex>
              </Card>
            </Tooltip>
          ))}
        </div>

        {/* 分类型动态定制筛选栏 */}
        <Card
          size="small"
          variant="outlined"
          style={{ borderRadius: 10 }}
          styles={{ body: { padding: '10px 14px' } }}
        >
          <Flex justify="space-between" align="center" wrap="wrap" gap={8}>
            <Space wrap size={8}>
              {kindFilter === 'pose_single' && (
                <>
                  <Select
                    style={{ width: 146, height: 34 }}
                    value={posePoolFilter}
                    onChange={(v) => updateFilter('posePoolFilter', v)}
                    options={POSE_POOL_OPTIONS}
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
                  <Select
                    style={{ width: 126, height: 34 }}
                    value={sceneUsageFilter}
                    onChange={(v) => updateFilter('sceneUsageFilter', v)}
                    options={SCENE_USAGE_OPTIONS}
                  />
                  <Select
                    style={{ width: 126, height: 34 }}
                    value={spaceEnvFilter}
                    onChange={(v) => updateFilter('spaceEnvFilter', v)}
                    options={SPACE_ENV_OPTIONS}
                  />
                  <Select
                    style={{ width: 140, height: 34 }}
                    value={seasonTagFilter}
                    onChange={(v) => updateFilter('seasonTagFilter', v)}
                    options={SEASON_TAG_OPTIONS}
                  />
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
              {hasFilter && (
                <Button style={{ height: 34 }} onClick={resetFilters}>
                  重置
                </Button>
              )}
            </Space>
            <Text
              type="secondary"
              style={{ fontSize: 12.5, whiteSpace: 'nowrap' }}
            >
              {kindFilter === 'env_sheet' ? (
                <>
                  命中 <Text strong>{envGroupStats.groupCount}</Text> 组（共{' '}
                  <Text strong>{envGroupStats.viewCount}</Text> 视角）
                </>
              ) : (
                <>
                  命中 <Text strong>{displayEntries.length}</Text> 项
                  {displayEntries.length !== items.length && (
                    <>（共 {items.length} 条记录）</>
                  )}
                </>
              )}
            </Text>
          </Flex>
        </Card>

        {/* 资产卡片网格 */}
        {isLoading ? (
          <Flex justify="center" align="center" style={{ padding: 64 }}>
            <Spin size="large" />
          </Flex>
        ) : displayEntries.length === 0 ? (
          <Card variant="outlined" style={{ borderRadius: 10 }}>
            <Empty
              description={
                hasFilter
                  ? '当前筛选条件下暂无匹配的视觉资产'
                  : '资产库暂无数据，可点击「从本机目录同步入库」或上传 .zip 资产包'
              }
            />
          </Card>
        ) : (
          <>
            <Row gutter={[12, 12]}>
              {pagedEntries.map((entry) => {
                if (entry.entryType === 'env_group') {
                  const views = entry.views;
                  const first = views[0];
                  const firstResolved = resolveVisualAssetTitleAndCode(first);
                  const cleanGroupTitle =
                    stripEnvViewSuffix(firstResolved.title) ||
                    entry.sceneGroupId;
                  const groupRawUrls = views
                    .map((v) => buildAssetVersionedUrl(v))
                    .filter(Boolean);
                  const enabledCount = views.filter((v) => v.enabled).length;
                  const allEnabled = enabledCount === views.length;
                  const anyEnabled = enabledCount > 0;
                  const lightingLabel = formatLightingTagLabel(
                    firstResolved.lightingTag,
                  );
                  const sceneTypeLabel = formatSceneTypeLabel(
                    readStringField(firstResolved.meta, 'scene_type', 'sceneType'),
                  );
                  const spaceTypeLabel = formatSceneTypeLabel(
                    readStringField(firstResolved.meta, 'space_type', 'spaceType'),
                  );
                  const greenRatios = views
                    .map((v) => {
                      const vm = resolveVisualAssetTitleAndCode(v).meta;
                      const raw =
                        vm?.green_foliage_ratio ?? vm?.greenFoliageRatio;
                      const hasStat =
                        vm?.has_green_foliage_stat ?? vm?.hasGreenFoliageStat;
                      if (
                        raw === undefined ||
                        raw === null ||
                        raw === '' ||
                        (hasStat === false && Number(raw) === 0)
                      ) {
                        return null;
                      }
                      const n = Number(raw);
                      return Number.isFinite(n) ? n : null;
                    })
                    .filter((n): n is number => n !== null);
                  const avgGreenRatio =
                    greenRatios.length > 0
                      ? greenRatios.reduce((a, b) => a + b, 0) /
                        greenRatios.length
                      : undefined;
                  const greenFoliageLabel = formatGreenFoliageRatioLabel(
                    avgGreenRatio,
                    greenRatios.length > 0,
                  );
                  const envVariantLabel = formatEnvVariantLabel(
                    firstResolved.envVariant,
                  );
                  const isIndoor = Boolean(firstResolved.meta?.is_indoor);
                  const envUsage = (
                    first.sceneUsage ||
                    readStringField(firstResolved.meta, 'scene_usage', 'sceneUsage') ||
                    (first.productMode === 'object' ? 'still' : 'human')
                  ).toLowerCase();
                  const envSpace = (
                    first.spaceEnv ||
                    readStringField(firstResolved.meta, 'space_env', 'spaceEnv') ||
                    (isIndoor ? 'indoor' : 'outdoor')
                  ).toLowerCase();
                  const envSeason = (
                    first.seasonTag ||
                    readStringField(firstResolved.meta, 'season_tag', 'seasonTag') ||
                    'all_season'
                  ).toLowerCase();
                  const seasonMeta = formatSeasonTagLabel(envSeason);
                  const groupNeedsAdjust = views.some(
                    (v) =>
                      (v.assetStatus ||
                        readStringField(
                          resolveVisualAssetTitleAndCode(v).meta,
                          'asset_status',
                        )) === 'needs_adjust',
                  );
                  const groupAdjustNote =
                    views
                      .map(
                        (v) =>
                          v.adjustNote ||
                          readStringField(
                            resolveVisualAssetTitleAndCode(v).meta,
                            'adjust_note',
                          ),
                      )
                      .find(Boolean) || '';
                  const gPass = first.passCount || 0;
                  const gExc = first.excellentCount || 0;
                  const gRej = first.rejectCount || 0;
                  const gHasHealth = gPass + gExc + gRej > 0;
                  const cleanPrompt =
                    (first.promptText?.trim() || '同景多视角纯净实景空镜组')
                      .replace(/（第\s*\d+\/\d+\s*视角）/g, '')
                      .trim();
                  const previewViews = views.slice(0, 4);

                  return (
                    <Col key={entry.key} xs={24} sm={12} md={8} lg={6}>
                      <Card
                        size="small"
                        variant="outlined"
                        style={{
                          borderRadius: 10,
                          height: '100%',
                          opacity: anyEnabled ? 1 : 0.68,
                        }}
                        styles={{
                          body: {
                            padding: 10,
                            display: 'flex',
                            flexDirection: 'column',
                            gap: 7,
                            height: '100%',
                          },
                        }}
                      >
                        <JdImagePreviewGroup rawUrls={groupRawUrls}>
                          <div
                            style={{
                              height: 184,
                              borderRadius: 8,
                              padding: 4,
                              background: token.colorFillQuaternary,
                              border: `1px solid ${token.colorBorderSecondary}`,
                              display: 'grid',
                              gridTemplateColumns: 'repeat(2, minmax(0, 1fr))',
                              gridTemplateRows: 'repeat(2, minmax(0, 1fr))',
                              gap: 4,
                              overflow: 'hidden',
                            }}
                          >
                            {previewViews.map((v, idx) => {
                              const vr = resolveVisualAssetTitleAndCode(v);
                              const vNum = parseViewIndexNumber(v, vr.viewIndex);
                              const vUrl = buildAssetVersionedUrl(v);
                              const showMoreBadge =
                                idx === 3 && views.length > 4;
                              return (
                                <div
                                  key={v.id}
                                  style={{
                                    position: 'relative',
                                    borderRadius: 5,
                                    overflow: 'hidden',
                                    background: '#ffffff',
                                    border: `1px solid ${token.colorBorderSecondary}`,
                                    opacity: v.enabled ? 1 : 0.5,
                                  }}
                                >
                                  <JdGridPreviewImage
                                    rawUrl={vUrl}
                                    alt={`${cleanGroupTitle}-视角${vNum}`}
                                    style={{ objectFit: 'cover' }}
                                  />
                                  <span
                                    style={{
                                      position: 'absolute',
                                      top: 3,
                                      left: 3,
                                      padding: '0 4px',
                                      borderRadius: 4,
                                      fontSize: 10,
                                      lineHeight: '15px',
                                      fontWeight: 600,
                                      color: '#ffffff',
                                      background: 'rgba(15, 23, 42, 0.72)',
                                      pointerEvents: 'none',
                                    }}
                                  >
                                    V{vNum}
                                  </span>
                                  {showMoreBadge && (
                                    <span
                                      style={{
                                        position: 'absolute',
                                        right: 3,
                                        bottom: 3,
                                        padding: '0 5px',
                                        borderRadius: 4,
                                        fontSize: 10,
                                        lineHeight: '16px',
                                        fontWeight: 600,
                                        color: '#ffffff',
                                        background: 'rgba(15, 23, 42, 0.78)',
                                        pointerEvents: 'none',
                                      }}
                                    >
                                      +{views.length - 4} 视角
                                    </span>
                                  )}
                                </div>
                              );
                            })}
                          </div>
                        </JdImagePreviewGroup>

                        <Flex
                          justify="space-between"
                          align="flex-start"
                          gap={6}
                          wrap="nowrap"
                        >
                          <div style={{ minWidth: 0, flex: 1 }}>
                            <Tooltip title={cleanGroupTitle}>
                              <Text
                                strong
                                ellipsis
                                style={{
                                  display: 'block',
                                  fontSize: 13,
                                  lineHeight: 1.35,
                                }}
                              >
                                {cleanGroupTitle}
                              </Text>
                            </Tooltip>
                            <Text
                              type="secondary"
                              ellipsis
                              style={{
                                display: 'block',
                                fontSize: 10.5,
                                fontFamily: 'monospace',
                                marginTop: 1,
                              }}
                            >
                              {entry.sceneGroupId} · 共 {views.length} 视角
                            </Text>
                          </div>
                          <Tag
                            color="green"
                            style={{ margin: 0, fontSize: 11, flexShrink: 0 }}
                          >
                            实景空镜组
                          </Tag>
                        </Flex>

                        <Flex gap={4} wrap="wrap">
                          <Tag
                            color={envUsage === 'still' ? 'purple' : 'cyan'}
                            style={{ margin: 0, fontSize: 11, fontWeight: 500 }}
                          >
                            {envUsage === 'still' ? '静物微景' : '人物实景'}
                          </Tag>
                          <Tag
                            color={envSpace === 'indoor' ? 'geekblue' : 'lime'}
                            style={{ margin: 0, fontSize: 11 }}
                          >
                            {envSpace === 'indoor' ? '室内' : '室外'}
                          </Tag>
                          <Tag
                            color={seasonMeta.color}
                            style={{ margin: 0, fontSize: 11 }}
                          >
                            {seasonMeta.label}
                          </Tag>
                          {groupNeedsAdjust && (
                            <Tooltip
                              title={groupAdjustNote || '该空镜组已被标为待调整，已暂停调度'}
                            >
                              <Tag
                                color="warning"
                                style={{ margin: 0, fontSize: 11, fontWeight: 600 }}
                              >
                                待调整
                              </Tag>
                            </Tooltip>
                          )}
                          {gHasHealth && (
                            <Tag style={{ margin: 0, fontSize: 11 }}>
                              过{gPass} · 优{gExc} · 驳{gRej}
                            </Tag>
                          )}
                          {greenFoliageLabel && (
                            <Tag color="lime" style={{ margin: 0, fontSize: 11 }}>
                              {greenFoliageLabel}
                            </Tag>
                          )}
                          {lightingLabel && (
                            <Tag color="orange" style={{ margin: 0, fontSize: 11 }}>
                              {lightingLabel}
                            </Tag>
                          )}
                          {spaceTypeLabel && (
                            <Tag style={{ margin: 0, fontSize: 11 }}>
                              {spaceTypeLabel}
                            </Tag>
                          )}
                          {firstResolved.envVariant === 'multi_angle' &&
                            anyEnabled &&
                            enabledCount < 4 && (
                              <Tag color="warning" style={{ margin: 0, fontSize: 11 }}>
                                启用仅 {enabledCount}/4 张（暂停入池）
                              </Tag>
                            )}
                        </Flex>

                        <Tooltip title={cleanPrompt}>
                          <div
                            style={{
                              fontSize: 11.5,
                              lineHeight: 1.45,
                              color: token.colorTextSecondary,
                              display: '-webkit-box',
                              WebkitLineClamp: 2,
                              WebkitBoxOrient: 'vertical',
                              overflow: 'hidden',
                              flex: 1,
                              minHeight: 34,
                            }}
                          >
                            {cleanPrompt}
                          </div>
                        </Tooltip>

                        <Flex
                          justify="space-between"
                          align="center"
                          gap={4}
                          style={{
                            paddingTop: 6,
                            borderTop: `1px solid ${token.colorSplit}`,
                          }}
                        >
                          <Space size={5}>
                            <Switch
                              size="small"
                              checked={anyEnabled}
                              loading={togglingGroupId === entry.sceneGroupId}
                              onChange={(checked) =>
                                void handleToggleSceneGroupEnabled(
                                  entry.sceneGroupId,
                                  checked,
                                )
                              }
                            />
                            <Text type="secondary" style={{ fontSize: 11 }}>
                              {allEnabled
                                ? '已启用'
                                : anyEnabled
                                  ? `启用 ${enabledCount}/${views.length}`
                                  : '已停用'}
                            </Text>
                          </Space>

                          <Space size={2}>
                            <Button
                              size="small"
                              type="link"
                              icon={<EditOutlined />}
                              style={{ paddingInline: 4, fontSize: 11.5 }}
                              onClick={() =>
                                setEditTagModal({
                                  mode: 'env_group',
                                  sceneGroupId: entry.sceneGroupId,
                                  title: cleanGroupTitle,
                                  posePool: 'WEAR_FULL',
                                  sceneUsage: envUsage,
                                  spaceEnv: envSpace,
                                  seasonTag: envSeason,
                                  assetStatus: groupNeedsAdjust
                                    ? 'needs_adjust'
                                    : 'active',
                                  adjustNote: groupAdjustNote,
                                  saving: false,
                                })
                              }
                            >
                              改标签
                            </Button>
                            {groupNeedsAdjust && (
                              <Button
                                size="small"
                                type="link"
                                icon={<CheckCircleOutlined />}
                                style={{
                                  paddingInline: 4,
                                  fontSize: 11.5,
                                  color: token.colorSuccess,
                                }}
                                onClick={() =>
                                  void handleQuickRestoreActive(
                                    'env_group',
                                    entry.sceneGroupId,
                                  )
                                }
                              >
                                恢复
                              </Button>
                            )}
                            <Button
                              size="small"
                              type="link"
                              icon={<EyeOutlined />}
                              style={{ paddingInline: 4, fontSize: 11.5 }}
                              onClick={() =>
                                setActiveGroupId(entry.sceneGroupId)
                              }
                            >
                              明细({views.length})
                            </Button>
                            <Popconfirm
                              title={`确认删除整组 ${entry.sceneGroupId}？`}
                              description={`将永久删除该组全部 ${views.length} 张视角图片并刷新索引快照。`}
                              okText="删整组"
                              cancelText="取消"
                              okButtonProps={{ danger: true }}
                              onConfirm={() =>
                                void handleDeleteSceneGroup(entry.sceneGroupId)
                              }
                            >
                              <Button
                                size="small"
                                type="text"
                                danger
                                loading={deletingGroupId === entry.sceneGroupId}
                                icon={<DeleteOutlined />}
                                style={{ paddingInline: 4, fontSize: 11.5 }}
                              >
                                删除
                              </Button>
                            </Popconfirm>
                          </Space>
                        </Flex>
                      </Card>
                    </Col>
                  );
                }

                const item = entry.item;
                const kindMeta = KIND_LABEL_MAP[item.assetKind] || {
                  label: item.assetKind,
                  color: 'default',
                };
                const resolved = resolveVisualAssetTitleAndCode(item);
                const ageText = formatAgeGroupLabel(
                  resolved.ageGroup,
                  readStringField(resolved.meta, 'age'),
                );
                const isPose = item.assetKind === 'pose_single';
                const isEnv = item.assetKind === 'env_sheet';
                const isColor = item.assetKind === 'color_harmony';
                const isPersona = item.assetKind === 'persona_card';
                const isCamera = item.assetKind === 'camera_card';
                const isLighting = item.assetKind === 'lighting_rule';
                const displayCardTitle = isColor
                  ? stripCategoryTitlePrefix(resolved.title, item.catL3)
                  : resolved.title;
                const colorIsObject =
                  isColor &&
                  (item.productMode === 'object' ||
                    resolved.bodyZone === 'object');
                const itemPosePool = (
                  item.posePool ||
                  readStringField(resolved.meta, 'pose_pool', 'posePool')
                ).toUpperCase();
                const posePoolMeta = itemPosePool
                  ? POSE_POOL_LABEL_MAP[itemPosePool]
                  : undefined;
                const itemStatus = (
                  item.assetStatus ||
                  readStringField(resolved.meta, 'asset_status', 'assetStatus') ||
                  'active'
                ).toLowerCase();
                const itemAdjustNote =
                  item.adjustNote ||
                  readStringField(resolved.meta, 'adjust_note', 'adjustNote');
                const iPass = item.passCount || 0;
                const iExc = item.excellentCount || 0;
                const iRej = item.rejectCount || 0;
                const iDel = item.singleDeleteCount || 0;
                const iHasHealth = iPass + iExc + iRej + iDel > 0;
                const colorBucketLabel = isColor
                  ? formatColorBucketLabel(
                      resolveColorBaseBucket(resolved.meta, item.slot),
                    )
                  : '';
                const colorFamilyLabel = isColor
                  ? resolveColorFamilyLabel(resolved.meta)
                  : '';
                const sceneTypeLabel = isEnv
                  ? formatSceneTypeLabel(
                      readStringField(resolved.meta, 'scene_type', 'sceneType'),
                    )
                  : '';
                const spaceTypeLabel = isEnv
                  ? formatSceneTypeLabel(
                      readStringField(resolved.meta, 'space_type', 'spaceType'),
                    )
                  : '';
                const greenFoliageLabel = isEnv
                  ? formatGreenFoliageRatioLabel(
                      resolved.meta?.green_foliage_ratio ??
                        resolved.meta?.greenFoliageRatio,
                      resolved.meta?.has_green_foliage_stat ??
                        resolved.meta?.hasGreenFoliageStat,
                    )
                  : '';
                const poseFamilyLabel = isPose
                  ? formatPoseFamilyLabel(
                      readStringField(resolved.meta, 'pose_family', 'poseFamily'),
                    )
                  : '';
                const gazeModeLabel = isPose
                  ? formatGazeModeLabel(
                      readStringField(resolved.meta, 'gaze_mode', 'gazeMode'),
                    )
                  : '';
                const expressionVibeLabel = isPose
                  ? formatExpressionVibeLabel(
                      readStringField(
                        resolved.meta,
                        'expression_vibe',
                        'expressionVibe',
                      ),
                    )
                  : '';
                const propTagLabel = isPose
                  ? formatPropTagLabel(
                      readStringField(resolved.meta, 'prop_tag', 'propTag'),
                    )
                  : '';
                const sceneViewTag = isEnv
                  ? formatSceneGroupShortLabel(
                      resolved.sceneGroupId,
                      resolved.viewIndex,
                    )
                  : '';
                const lightingTagLabel = formatLightingTagLabel(
                  resolved.lightingTag,
                );
                const promptOnly =
                  item.promptOnly ??
                  item.prompt_only ??
                  Boolean(resolved.meta?.prompt_only);
                const envVariantLabel = isEnv
                  ? formatEnvVariantLabel(resolved.envVariant)
                  : '';
                const personaHair = isPersona
                  ? readStringField(resolved.meta, 'hair')
                  : '';
                const personaFaceBone = isPersona
                  ? readStringField(resolved.meta, 'face_bone', 'faceBone')
                  : '';
                const personaSkinTexture = isPersona
                  ? readStringField(
                      resolved.meta,
                      'skin_texture',
                      'skinTexture',
                    )
                  : '';
                const personaVibeKeywords = isPersona
                  ? (resolved.meta?.vibe_keywords ??
                    resolved.meta?.vibeKeywords)
                  : undefined;
                const personaVibeText = isPersona
                  ? formatVibeKeywordsText(personaVibeKeywords)
                  : '';
                const multiviewPromptCn = isPersona
                  ? readStringField(
                      resolved.meta,
                      'multiview_prompt_cn',
                      'multiviewPromptCn',
                    )
                  : '';
                const multiviewPromptFile = isPersona
                  ? readStringField(
                      resolved.meta,
                      'multiview_prompt_file',
                      'multiviewPromptFile',
                    )
                  : '';
                const distilledAppearanceCn = isPersona
                  ? readStringField(
                      resolved.meta,
                      'distilled_appearance_cn',
                      'distilledAppearanceCn',
                    )
                  : '';
                const exprRule = readStringField(
                  resolved.meta,
                  'expression_management',
                  'expression_cue',
                  'expression',
                );
                const microRule = readStringField(
                  resolved.meta,
                  'micro_action_rules',
                  'micro_action_cue',
                );
                const hasPersonaArchiveContent = Boolean(
                  distilledAppearanceCn ||
                    personaFaceBone ||
                    personaSkinTexture ||
                    personaHair ||
                    personaVibeText ||
                    exprRule ||
                    microRule ||
                    multiviewPromptCn ||
                    promptOnly,
                );
                const promptSummary = isPersona
                  ? [
                      distilledAppearanceCn
                        ? `骨相：${distilledAppearanceCn}`
                        : personaFaceBone
                          ? `骨相：${personaFaceBone}`
                          : '',
                      personaSkinTexture ? `肤质：${personaSkinTexture}` : '',
                      exprRule ? `表情：${exprRule}` : '',
                      microRule ? `微动作：${microRule}` : '',
                    ]
                      .filter(Boolean)
                      .join(' ｜ ') ||
                    item.promptText?.trim() ||
                    '自然素人骨相档案'
                  : isCamera
                    ? [
                        readStringField(
                          resolved.meta,
                          'device',
                          'focal_length',
                        ),
                        readStringField(resolved.meta, 'dof', 'aperture'),
                        readStringField(
                          resolved.meta,
                          'rule_text',
                          'color_rule',
                        ),
                      ]
                        .filter(Boolean)
                        .join(' · ') ||
                      item.promptText?.trim() ||
                      '光学机位构图规则'
                    : isLighting
                      ? [
                          lightingTagLabel,
                          readStringField(resolved.meta, 'light'),
                          readStringField(resolved.meta, 'color_temp', 'mood'),
                          readStringField(resolved.meta, 'rule_text'),
                        ]
                          .filter(Boolean)
                          .join(' · ') ||
                        item.promptText?.trim() ||
                        '场景自然光影规则'
                      : item.promptText?.trim() || '暂无中文提示词描述';

                return (
                  <Col key={item.id} xs={24} sm={12} md={8} lg={6}>
                    <Card
                      size="small"
                      variant="outlined"
                      style={{
                        borderRadius: 10,
                        height: '100%',
                        opacity: item.enabled ? 1 : 0.68,
                      }}
                      styles={{
                        body: {
                          padding: 10,
                          display: 'flex',
                          flexDirection: 'column',
                          gap: 7,
                          height: '100%',
                        },
                      }}
                    >
                      {renderAssetVisualHeader(
                        item,
                        resolved.title,
                        resolved.meta,
                      )}

                      {/* 主标题 + 类型徽标 */}
                      <Flex
                        justify="space-between"
                        align="flex-start"
                        gap={6}
                        wrap="nowrap"
                      >
                        <div style={{ minWidth: 0, flex: 1 }}>
                          <Tooltip
                            title={
                              resolved.code
                                ? `${resolved.title}（${item.assetUid}）`
                                : resolved.title
                            }
                          >
                            <Text
                              strong
                              ellipsis
                              style={{
                                display: 'block',
                                fontSize: 13,
                                lineHeight: 1.35,
                              }}
                            >
                              {displayCardTitle}
                            </Text>
                          </Tooltip>
                        </div>
                        <Tag
                          color={kindMeta.color}
                          style={{ margin: 0, fontSize: 11, flexShrink: 0 }}
                        >
                          {kindMeta.label}
                        </Tag>
                      </Flex>

                      {/* 适用部位 + 动作池 + 性别 + 健康度标签 */}
                      <Flex gap={4} wrap="wrap">
                        {isPose && posePoolMeta && (
                          <Tag
                            color={posePoolMeta.color}
                            style={{ margin: 0, fontSize: 11, fontWeight: 600 }}
                          >
                            {posePoolMeta.label}
                          </Tag>
                        )}
                        {itemStatus === 'needs_adjust' && (
                          <Tooltip
                            title={itemAdjustNote || '已移入待调整池并暂停自动调度'}
                          >
                            <Tag
                              color="warning"
                              style={{ margin: 0, fontSize: 11, fontWeight: 600 }}
                            >
                              待调整
                            </Tag>
                          </Tooltip>
                        )}
                        {iHasHealth && (
                          <Tag style={{ margin: 0, fontSize: 11 }}>
                            过{iPass} · 优{iExc} · 驳{iRej}
                            {iDel > 0 ? ` · 删${iDel}` : ''}
                          </Tag>
                        )}
                        {(resolved.genderLabel || ageText) && (
                          <Tag color="cyan" style={{ margin: 0, fontSize: 11 }}>
                            {isPose
                              ? resolved.genderLabel || ageText
                              : [resolved.genderLabel, ageText]
                                  .filter(Boolean)
                                  .join(' · ')}
                          </Tag>
                        )}
                        {isColor && (
                          <Tag
                            color={colorIsObject ? 'gold' : 'blue'}
                            style={{ margin: 0, fontSize: 11 }}
                          >
                            {colorIsObject ? '静物器物' : '穿戴穿搭'}
                          </Tag>
                        )}
                        {isPose && !resolved.shotScale && item.slot && (
                          <Tag
                            color="geekblue"
                            style={{ margin: 0, fontSize: 11 }}
                          >
                            {SLOT_SHORT_MAP[item.slot] || item.slot}
                          </Tag>
                        )}
                        {isEnv && sceneViewTag && (
                          <Tag
                            color="cyan"
                            style={{ margin: 0, fontSize: 11, fontWeight: 500 }}
                          >
                            {sceneViewTag}
                          </Tag>
                        )}
                        {isEnv && envVariantLabel && (
                          <Tag
                            color={
                              resolved.envVariant === 'multi_angle'
                                ? 'blue'
                                : 'default'
                            }
                            style={{ margin: 0, fontSize: 11 }}
                          >
                            {envVariantLabel}
                          </Tag>
                        )}
                        {isEnv && spaceTypeLabel && (
                          <Tag
                            color="green"
                            style={{ margin: 0, fontSize: 11 }}
                          >
                            {spaceTypeLabel}
                          </Tag>
                        )}
                        {isEnv &&
                          sceneTypeLabel &&
                          sceneTypeLabel !== spaceTypeLabel && (
                            <Tag
                              color="green"
                              style={{ margin: 0, fontSize: 11 }}
                            >
                              {sceneTypeLabel}
                            </Tag>
                          )}
                        {isEnv && greenFoliageLabel && (
                          <Tag color="lime" style={{ margin: 0, fontSize: 11 }}>
                            {greenFoliageLabel}
                          </Tag>
                        )}
                        {(isEnv || isLighting) && lightingTagLabel && (
                          <Tag
                            color="orange"
                            style={{ margin: 0, fontSize: 11 }}
                          >
                            {lightingTagLabel}
                          </Tag>
                        )}
                        {isPose && poseFamilyLabel && (
                          <Tag color="blue" style={{ margin: 0, fontSize: 11 }}>
                            {poseFamilyLabel}
                          </Tag>
                        )}
                        {isPose && gazeModeLabel && (
                          <Tag
                            color="purple"
                            style={{ margin: 0, fontSize: 11 }}
                          >
                            {gazeModeLabel}
                          </Tag>
                        )}
                        {isPose && expressionVibeLabel && (
                          <Tag
                            color="magenta"
                            style={{ margin: 0, fontSize: 11 }}
                          >
                            {expressionVibeLabel}
                          </Tag>
                        )}
                        {isPose && propTagLabel && (
                          <Tag color="gold" style={{ margin: 0, fontSize: 11 }}>
                            {propTagLabel}
                          </Tag>
                        )}
                        {isPersona && promptOnly && (
                          <Tag color="cyan" style={{ margin: 0, fontSize: 11 }}>
                            纯文本入词
                          </Tag>
                        )}
                        {isColor && colorBucketLabel && (
                          <Tag
                            color="purple"
                            style={{ margin: 0, fontSize: 11 }}
                          >
                            {colorBucketLabel}
                          </Tag>
                        )}
                        {isColor &&
                          colorFamilyLabel &&
                          colorFamilyLabel !== colorBucketLabel && (
                            <Tag
                              color="magenta"
                              style={{ margin: 0, fontSize: 11 }}
                            >
                              {colorFamilyLabel}
                            </Tag>
                          )}
                        {(isCamera || isLighting) && promptOnly && (
                          <Tooltip title="生图编排时按文本注入 Prompt，不占用参考图槽位">
                            <Tag
                              color="gold"
                              style={{ margin: 0, fontSize: 11 }}
                            >
                              光学参数入词
                            </Tag>
                          </Tooltip>
                        )}
                        {isPose && (
                          <Tag
                            color={item.hasBackPose ? 'volcano' : 'default'}
                            style={{ margin: 0, fontSize: 11 }}
                          >
                            {item.hasBackPose ? '含背影动作' : '仅正侧'}
                          </Tag>
                        )}
                      </Flex>

                      {!(isCamera || isLighting || isColor) && (
                        <Tooltip title={promptSummary}>
                          <div
                            style={{
                              fontSize: 11.5,
                              lineHeight: 1.45,
                              color: token.colorTextSecondary,
                              display: '-webkit-box',
                              WebkitLineClamp: isPersona ? 4 : 3,
                              WebkitBoxOrient: 'vertical',
                              overflow: 'hidden',
                              flex: 1,
                              minHeight: 48,
                            }}
                          >
                            {promptSummary}
                          </div>
                        </Tooltip>
                      )}

                      {isPersona && hasPersonaArchiveContent && (
                        <Button
                          size="small"
                          block
                          icon={<FileTextOutlined />}
                          onClick={() =>
                            setPersonaModalData({
                              title: resolved.title,
                              genderLabel: resolved.genderLabel,
                              ageLabel: ageText,
                              hair: personaHair,
                              faceBone: personaFaceBone,
                              skinTexture: personaSkinTexture,
                              vibeKeywords: personaVibeKeywords as
                                | string
                                | string[]
                                | undefined,
                              promptOnly: Boolean(promptOnly || !item.fileUrl),
                              multiviewPromptCn,
                              multiviewPromptFile,
                              distilledAppearanceCn,
                              expressionManagement: exprRule,
                              microActionRules: microRule,
                            })
                          }
                        >
                          素人骨相档案
                        </Button>
                      )}

                      <Flex
                        justify="space-between"
                        align="center"
                        style={{
                          paddingTop: 6,
                          borderTop: `1px solid ${token.colorSplit}`,
                        }}
                      >
                        <Space size={6}>
                          <Switch
                            size="small"
                            checked={item.enabled}
                            loading={togglingId === item.id}
                            onChange={(checked) =>
                              void handleToggleEnabled(item, checked)
                            }
                          />
                          <Text type="secondary" style={{ fontSize: 11.5 }}>
                            {item.enabled ? '已启用' : '已停用'}
                          </Text>
                        </Space>

                        <Space size={2}>
                          {isPose && (
                            <Button
                              size="small"
                              type="link"
                              icon={<EditOutlined />}
                              style={{ paddingInline: 4, fontSize: 11.5 }}
                              onClick={() =>
                                setEditTagModal({
                                  mode: 'pose',
                                  id: item.id,
                                  title: resolved.title,
                                  posePool: itemPosePool || 'WEAR_FULL',
                                  sceneUsage: 'human',
                                  spaceEnv: 'outdoor',
                                  seasonTag: 'all_season',
                                  assetStatus: itemStatus,
                                  adjustNote: itemAdjustNote,
                                  saving: false,
                                })
                              }
                            >
                              改池
                            </Button>
                          )}
                          {isPose && itemStatus === 'needs_adjust' && (
                            <Button
                              size="small"
                              type="link"
                              icon={<CheckCircleOutlined />}
                              style={{
                                paddingInline: 4,
                                fontSize: 11.5,
                                color: token.colorSuccess,
                              }}
                              onClick={() =>
                                void handleQuickRestoreActive('pose', item.id)
                              }
                            >
                              恢复
                            </Button>
                          )}
                          <Popconfirm
                            title="确认删除该资产？"
                            description="将同步移除托管图片并刷新后端索引快照。"
                            okText="删除"
                            cancelText="取消"
                            okButtonProps={{ danger: true }}
                            onConfirm={() => void handleDeleteAsset(item)}
                          >
                            <Button
                              size="small"
                              type="text"
                              danger
                              loading={deletingId === item.id}
                              icon={<DeleteOutlined />}
                            >
                              删除
                            </Button>
                          </Popconfirm>
                        </Space>
                      </Flex>
                    </Card>
                  </Col>
                );
              })}
            </Row>

            {displayEntries.length > pageSize && (
              <Flex justify="flex-end" style={{ marginTop: 4 }}>
                <Pagination
                  size="small"
                  current={currentPage}
                  pageSize={pageSize}
                  total={displayEntries.length}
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

      <Modal
        centered
        width={920}
        open={Boolean(activeGroup)}
        title={
          activeGroup ? (
            <Space size={8} wrap>
              <PictureOutlined style={{ color: token.colorSuccess }} />
              <span>
                {stripEnvViewSuffix(
                  resolveVisualAssetTitleAndCode(activeGroup.views[0]).title,
                ) || activeGroup.sceneGroupId}
              </span>
              <Tag color="cyan" style={{ margin: 0 }}>
                {formatSceneGroupShortLabel(activeGroup.sceneGroupId) ||
                  activeGroup.sceneGroupId}
              </Tag>
              <Tag color="green" style={{ margin: 0 }}>
                共 {activeGroup.views.length} 视角（已启用{' '}
                {activeGroup.views.filter((v) => v.enabled).length} 张）
              </Tag>
            </Space>
          ) : (
            '实景空镜组视角明细'
          )
        }
        footer={
          activeGroup ? (
            <Flex justify="space-between" align="center" wrap="wrap" gap={8}>
              <Text type="secondary" style={{ fontSize: 12 }}>
                同组同质空镜每次生图无放回抽取 4 张不重复视角；组内启用不足 4 张时暂停入多视角池。
              </Text>
              <Space>
                <Popconfirm
                  title={`确认删除整组 ${activeGroup.sceneGroupId}？`}
                  description={`将同步删除该组全部 ${activeGroup.views.length} 张视角及组目录。`}
                  okText="删整组"
                  cancelText="取消"
                  okButtonProps={{ danger: true }}
                  onConfirm={() =>
                    void handleDeleteSceneGroup(activeGroup.sceneGroupId)
                  }
                >
                  <Button
                    danger
                    loading={deletingGroupId === activeGroup.sceneGroupId}
                    icon={<DeleteOutlined />}
                  >
                    删除整组
                  </Button>
                </Popconfirm>
                <Button onClick={() => setActiveGroupId(null)}>关闭</Button>
              </Space>
            </Flex>
          ) : null
        }
        onCancel={() => setActiveGroupId(null)}
      >
        {activeGroup && (
          <JdImagePreviewGroup
            rawUrls={activeGroup.views
              .map((v) => buildAssetVersionedUrl(v))
              .filter(Boolean)}
          >
            <Row gutter={[10, 10]} style={{ maxHeight: '62vh', overflowY: 'auto', paddingBlock: 4 }}>
              {activeGroup.views.map((v) => {
                const vr = resolveVisualAssetTitleAndCode(v);
                const vNum = parseViewIndexNumber(v, vr.viewIndex);
                const vUrl = buildAssetVersionedUrl(v);
                return (
                  <Col key={v.id} xs={12} sm={8} md={6}>
                    <Card
                      size="small"
                      variant="outlined"
                      style={{
                        borderRadius: 8,
                        opacity: v.enabled ? 1 : 0.62,
                      }}
                      styles={{ body: { padding: 8, display: 'flex', flexDirection: 'column', gap: 6 } }}
                    >
                      <div
                        style={{
                          aspectRatio: '3 / 4',
                          borderRadius: 6,
                          overflow: 'hidden',
                          background: '#ffffff',
                          border: `1px solid ${token.colorBorderSecondary}`,
                          position: 'relative',
                        }}
                      >
                        <JdGridPreviewImage
                          rawUrl={vUrl}
                          alt={`${activeGroup.sceneGroupId}-V${vNum}`}
                          style={{ objectFit: 'cover' }}
                        />
                        <Tag
                          color="blue"
                          style={{
                            position: 'absolute',
                            top: 4,
                            left: 4,
                            margin: 0,
                            fontSize: 10.5,
                            pointerEvents: 'none',
                          }}
                        >
                          视角 {vNum}
                        </Tag>
                      </div>
                      <Text
                        ellipsis={{ tooltip: v.assetUid }}
                        style={{ fontSize: 11, fontFamily: 'monospace' }}
                      >
                        {v.assetUid}
                      </Text>
                      <Flex justify="space-between" align="center">
                        <Space size={4}>
                          <Switch
                            size="small"
                            checked={v.enabled}
                            loading={togglingId === v.id}
                            onChange={(checked) =>
                              void handleToggleEnabled(v, checked)
                            }
                          />
                          <Text type="secondary" style={{ fontSize: 11 }}>
                            {v.enabled ? '启用' : '停用'}
                          </Text>
                        </Space>
                        <Popconfirm
                          title="确认剔除该视角？"
                          description="若组内剩余启用视角少于 4 张将暂停入多视角池。"
                          okText="剔除"
                          cancelText="取消"
                          okButtonProps={{ danger: true }}
                          onConfirm={() => void handleDeleteAsset(v)}
                        >
                          <Button
                            size="small"
                            type="text"
                            danger
                            loading={deletingId === v.id}
                            icon={<DeleteOutlined />}
                          >
                            剔除
                          </Button>
                        </Popconfirm>
                      </Flex>
                    </Card>
                  </Col>
                );
              })}
            </Row>
          </JdImagePreviewGroup>
        )}
      </Modal>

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

      <Modal
        centered
        destroyOnHidden
        width={480}
        open={Boolean(editTagModal)}
        title={
          editTagModal?.mode === 'env_group'
            ? `修改空镜组 3 维标签与状态（${editTagModal?.sceneGroupId || ''}）`
            : `调整动作池与健康状态（${editTagModal?.title || ''}）`
        }
        okText="保存并刷新快照"
        cancelText="取消"
        confirmLoading={Boolean(editTagModal?.saving)}
        onCancel={() => {
          if (!editTagModal?.saving) setEditTagModal(null);
        }}
        onOk={() => void handleSaveEditTags()}
      >
        {editTagModal && (
          <Flex vertical gap={12}>
            {editTagModal.mode === 'env_group' ? (
              <>
                <div>
                  <Text strong style={{ display: 'block', marginBottom: 6 }}>
                    场景用途（人物 / 静物）
                  </Text>
                  <Select
                    style={{ width: '100%' }}
                    value={editTagModal.sceneUsage}
                    onChange={(v) =>
                      setEditTagModal((prev) =>
                        prev ? { ...prev, sceneUsage: v } : prev,
                      )
                    }
                    options={SCENE_USAGE_OPTIONS.filter((o) => o.value !== 'ALL')}
                  />
                </div>
                <div>
                  <Text strong style={{ display: 'block', marginBottom: 6 }}>
                    室内外空间
                  </Text>
                  <Select
                    style={{ width: '100%' }}
                    value={editTagModal.spaceEnv}
                    onChange={(v) =>
                      setEditTagModal((prev) =>
                        prev
                          ? {
                              ...prev,
                              spaceEnv: v,
                              seasonTag:
                                v === 'indoor' ? 'all_season' : prev.seasonTag,
                            }
                          : prev,
                      )
                    }
                    options={SPACE_ENV_OPTIONS.filter((o) => o.value !== 'ALL')}
                  />
                </div>
                <div>
                  <Text strong style={{ display: 'block', marginBottom: 6 }}>
                    季节温感（室内自动锁死四季通用）
                  </Text>
                  <Select
                    style={{ width: '100%' }}
                    disabled={editTagModal.spaceEnv === 'indoor'}
                    value={
                      editTagModal.spaceEnv === 'indoor'
                        ? 'all_season'
                        : editTagModal.seasonTag
                    }
                    onChange={(v) =>
                      setEditTagModal((prev) =>
                        prev ? { ...prev, seasonTag: v } : prev,
                      )
                    }
                    options={SEASON_TAG_OPTIONS.filter((o) => o.value !== 'ALL')}
                  />
                </div>
              </>
            ) : (
              <div>
                <Text strong style={{ display: 'block', marginBottom: 6 }}>
                  所属极简动作池（5 选 1）
                </Text>
                <Select
                  style={{ width: '100%' }}
                  value={editTagModal.posePool}
                  onChange={(v) =>
                    setEditTagModal((prev) =>
                      prev ? { ...prev, posePool: v } : prev,
                    )
                  }
                  options={POSE_POOL_OPTIONS.filter((o) => o.value !== 'ALL')}
                />
              </div>
            )}

            <div>
              <Text strong style={{ display: 'block', marginBottom: 6 }}>
                资产健康状态
              </Text>
              <Select
                style={{ width: '100%' }}
                value={editTagModal.assetStatus}
                onChange={(v) =>
                  setEditTagModal((prev) =>
                    prev ? { ...prev, assetStatus: v } : prev,
                  )
                }
                options={[
                  { label: '正常启用（参与自动生图调度）', value: 'active' },
                  { label: '待调整池（自动停用，待人工处理）', value: 'needs_adjust' },
                ]}
              />
            </div>

            <div>
              <Text strong style={{ display: 'block', marginBottom: 6 }}>
                调整/问题备注（可选）
              </Text>
              <Input
                maxLength={120}
                value={editTagModal.adjustNote}
                placeholder="例如：绿叶较多已改为春夏池 / 动作偶发悬空"
                onChange={(e) =>
                  setEditTagModal((prev) =>
                    prev ? { ...prev, adjustNote: e.target.value } : prev,
                  )
                }
              />
            </div>
          </Flex>
        )}
      </Modal>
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
            <span>
              多模态视觉资产库（线稿 · 纯净空镜 · 色卡 · 人设 · 光影）
            </span>
            <Tag color="blue" style={{ margin: 0 }}>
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
