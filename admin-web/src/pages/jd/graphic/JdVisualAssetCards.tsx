import {
  BulbOutlined,
  CameraOutlined,
  CheckCircleOutlined,
  DeleteOutlined,
  EditOutlined,
  EyeOutlined,
  FileTextOutlined,
  UserOutlined,
} from '@ant-design/icons';
import {
  Button,
  Card,
  Col,
  Flex,
  Popconfirm,
  Space,
  Switch,
  Tag,
  Tooltip,
  Typography,
  theme,
} from 'antd';
import React from 'react';
import type { JdVisualAssetItem } from '@/services/manage/types';
import { JdGridPreviewImage, JdImagePreviewGroup } from './JdSafeImage';
import { JdVisualAssetCardHeader } from './JdVisualAssetHeaderRenderers';
import {
  buildAssetVersionedUrl,
  type EditTagModalState,
  type EnvSceneGroupEntry,
  type PersonaModalData,
  POSE_CATEGORY_LABEL_MAP,
  parseViewIndexNumber,
  RECIPE_DOMAIN_LABEL_MAP,
  RECIPE_SENSOR_PRESET_LABEL_MAP,
  resolvePoseCategory,
  resolveRecipeSeasonMeta,
  resolveRecipeToneMeta,
  resolveSceneCarrierType,
  SCENE_CARRIER_LABEL_MAP,
  stripCategoryTitlePrefix,
  stripEnvViewSuffix,
} from './jdVisualAssetLibraryMeta';
import {
  formatAgeGroupLabel,
  formatColorBucketLabel,
  formatLightingTagLabel,
  formatSceneGroupShortLabel,
  formatSceneTypeLabel,
  formatVibeKeywordsText,
  readStringField,
  resolveColorBaseBucket,
  resolveColorFamilyLabel,
  resolveVisualAssetTitleAndCode,
} from './jdVisualRecipeHelpers';

const { Text } = Typography;

interface CompactTagDescriptor {
  key: string;
  label: string;
  color?: string;
  tooltip?: string;
}

interface CompactKeyValueRow {
  label: string;
  value: string;
}

/** 渲染单行最多 3 枚精简标签，避免多行换行拥挤 */
const CompactTagRow: React.FC<{ tags: CompactTagDescriptor[] }> = ({
  tags,
}) => {
  if (tags.length === 0) return null;
  return (
    <Flex
      gap={4}
      wrap={false}
      style={{ overflow: 'hidden', minHeight: 22, alignItems: 'center' }}
    >
      {tags.slice(0, 3).map((tag) => {
        const node = (
          <Tag
            key={tag.key}
            color={tag.color}
            style={{
              margin: 0,
              fontSize: 11,
              lineHeight: '18px',
              flexShrink: 0,
            }}
          >
            {tag.label}
          </Tag>
        );
        return tag.tooltip ? (
          <Tooltip key={tag.key} title={tag.tooltip}>
            {node}
          </Tooltip>
        ) : (
          node
        );
      })}
    </Flex>
  );
};

/** 渲染文本规格卡的紧凑对齐键值对 */
const CompactKeyValueList: React.FC<{ rows: CompactKeyValueRow[] }> = ({
  rows,
}) => {
  const { token } = theme.useToken();
  return (
    <Flex vertical gap={6} style={{ marginTop: 2 }}>
      {rows.map((row) => (
        <Flex key={row.label} align="baseline" gap={8}>
          <Text
            type="secondary"
            style={{
              width: 36,
              flexShrink: 0,
              fontSize: 11.5,
              lineHeight: 1.5,
            }}
          >
            {row.label}
          </Text>
          <Text
            ellipsis={{ tooltip: row.value }}
            style={{
              flex: 1,
              minWidth: 0,
              fontSize: 12,
              lineHeight: 1.5,
              color: token.colorText,
            }}
          >
            {row.value}
          </Text>
        </Flex>
      ))}
    </Flex>
  );
};

interface CardFooterBarProps {
  checked: boolean;
  disabled: boolean;
  loading: boolean;
  statusLabel: string;
  onToggle: (checked: boolean) => void;
  actions?: React.ReactNode;
}

/** 统一卡片底栏：左侧启用开关与紧凑状态，右侧弱化纯图标操作按钮 */
const CardFooterBar: React.FC<CardFooterBarProps> = ({
  checked,
  disabled,
  loading,
  statusLabel,
  onToggle,
  actions,
}) => {
  const { token } = theme.useToken();
  return (
    <Flex
      justify="space-between"
      align="center"
      style={{
        marginTop: 'auto',
        paddingTop: 6,
        borderTop: `1px solid ${token.colorBorderSecondary}`,
      }}
      onClick={(e) => e.stopPropagation()}
    >
      <Space size={6} align="center">
        <Switch
          size="small"
          checked={checked}
          disabled={disabled}
          loading={loading}
          onChange={onToggle}
        />
        <Text type="secondary" style={{ fontSize: 11.5 }}>
          {statusLabel}
        </Text>
      </Space>
      {actions ? <Space size={2}>{actions}</Space> : null}
    </Flex>
  );
};

/** 渲染「已用 X 次 · 驳回 Y 次」独立统计行，便于快速筛选与剔除问题资产 */
const AssetUsageRejectRow: React.FC<{
  usageCount: number;
  recent7d: number;
  hotThreshold: number;
  lastUsedAt?: number;
  rejectCount: number;
  singleDeleteCount?: number;
  passCount?: number;
  excellentCount?: number;
  extraUsageTip?: string;
}> = ({
  usageCount,
  recent7d,
  hotThreshold,
  lastUsedAt,
  rejectCount,
  singleDeleteCount = 0,
  passCount = 0,
  excellentCount = 0,
  extraUsageTip,
}) => {
  const safeHot = Math.max(3, hotThreshold || 3);
  const lastText =
    lastUsedAt && lastUsedAt > 0
      ? `最近使用：${new Date(lastUsedAt * 1000).toLocaleDateString('zh-CN')}`
      : '尚未参与自动生图';
  const usageTip = [
    `累计调用 ${usageCount} 次 · 近7天 ${recent7d} 次`,
    lastText,
    extraUsageTip,
  ]
    .filter(Boolean)
    .join(' · ');
  const usageColor =
    usageCount <= 0 ? 'default' : usageCount >= safeHot ? 'volcano' : 'green';
  const rejectTotal = (rejectCount || 0) + (singleDeleteCount || 0);
  const rejectTip = [
    `整组驳回 ${rejectCount || 0} 次`,
    singleDeleteCount > 0 ? `单图删除 ${singleDeleteCount} 次` : undefined,
    passCount > 0
      ? `审核通过 ${passCount} 次（优质 ${excellentCount || 0} 次）`
      : undefined,
  ]
    .filter(Boolean)
    .join(' · ');

  return (
    <Flex gap={4} align="center" wrap={false}>
      <Tooltip title={usageTip}>
        <Tag
          color={usageColor}
          style={{ margin: 0, fontSize: 11, lineHeight: '18px' }}
        >
          已用 {usageCount} 次
        </Tag>
      </Tooltip>
      <Tooltip title={rejectTip}>
        <Tag
          color={rejectTotal > 0 ? 'error' : 'default'}
          style={{ margin: 0, fontSize: 11, lineHeight: '18px' }}
        >
          驳回 {rejectTotal} 次
        </Tag>
      </Tooltip>
    </Flex>
  );
};

export interface JdEnvSceneGroupCardProps {
  entry: EnvSceneGroupEntry;
  canAuditAssets: boolean;
  hotThreshold?: number;
  togglingGroupId: string | null;
  deletingGroupId: string | null;
  onToggleGroupEnabled: (sceneGroupId: string, checked: boolean) => void;
  onOpenEditModal: (state: EditTagModalState) => void;
  onQuickRestoreActive: (sceneGroupId: string) => void;
  onOpenGroupDetail: (sceneGroupId: string) => void;
  onDeleteGroup: (sceneGroupId: string) => void;
}

/** 实景空镜组聚合卡片：2x2 视角预览 + 精简标题与单行标签 + 图标底栏 */
export const JdEnvSceneGroupCard: React.FC<JdEnvSceneGroupCardProps> = ({
  entry,
  canAuditAssets,
  hotThreshold = 3,
  togglingGroupId,
  deletingGroupId,
  onToggleGroupEnabled,
  onOpenEditModal,
  onQuickRestoreActive,
  onOpenGroupDetail,
  onDeleteGroup,
}) => {
  const { token } = theme.useToken();
  const views = entry.views;
  const first = views[0];
  const firstResolved = resolveVisualAssetTitleAndCode(first);
  const cleanGroupTitle =
    stripEnvViewSuffix(firstResolved.title) || entry.sceneGroupId;
  const groupRawUrls = views
    .map((v) => buildAssetVersionedUrl(v))
    .filter(Boolean);
  const enabledCount = views.filter((v) => v.enabled).length;
  const allEnabled = enabledCount === views.length;
  const anyEnabled = enabledCount > 0;
  const lightingLabel = formatLightingTagLabel(firstResolved.lightingTag);
  const spaceTypeLabel = formatSceneTypeLabel(
    readStringField(firstResolved.meta, 'space_type', 'spaceType'),
  );
  const isIndoor = Boolean(firstResolved.meta?.is_indoor);
  const envCarrier = resolveSceneCarrierType(first);
  const envCarrierMeta =
    SCENE_CARRIER_LABEL_MAP[envCarrier] || SCENE_CARRIER_LABEL_MAP.human_space;
  const envUsage = (
    first.sceneUsage ||
    readStringField(firstResolved.meta, 'scene_usage', 'sceneUsage') ||
    (envCarrier === 'human_space' ? 'human' : 'still')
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
  const groupNeedsAdjust = views.some(
    (v) =>
      (v.assetStatus ||
        readStringField(
          resolveVisualAssetTitleAndCode(v).meta,
          'asset_status',
          'assetStatus',
        ) ||
        'active') === 'needs_adjust',
  );
  const groupAdjustNote =
    views
      .map(
        (v) =>
          v.adjustNote ||
          readStringField(
            resolveVisualAssetTitleAndCode(v).meta,
            'adjust_note',
            'adjustNote',
          ),
      )
      .find(Boolean) || '';
  const cleanPrompt = (first.promptText?.trim() || '同景多视角纯净实景空镜组')
    .replace(/（第\s*\d+\/\d+\s*视角）/g, '')
    .trim();
  const previewViews = views.slice(0, 4);

  const titleTooltip = [
    `${cleanGroupTitle}（${entry.sceneGroupId}）`,
    spaceTypeLabel || undefined,
    lightingLabel || undefined,
    cleanPrompt,
  ]
    .filter(Boolean)
    .join(' · ');

  const groupUsageCount =
    first.groupUsageCount ??
    views.reduce((acc, v) => Math.max(acc, v.groupUsageCount ?? 0), 0);
  const groupRecent7d =
    first.recent7dUsageCount ??
    views.reduce((acc, v) => Math.max(acc, v.recent7dUsageCount ?? 0), 0);
  const groupLastUsedAt = views.reduce(
    (acc, v) => Math.max(acc, v.lastUsedAt ?? 0),
    0,
  );
  const viewUsageDist = views
    .map((v) => {
      const vr = resolveVisualAssetTitleAndCode(v);
      const vn = parseViewIndexNumber(v, vr.viewIndex);
      return `V${vn}:${v.usageCount ?? 0}`;
    })
    .join(' ');

  const groupRejectCount = views.reduce(
    (acc, v) => Math.max(acc, v.rejectCount ?? 0),
    0,
  );
  const groupSingleDeleteCount = views.reduce(
    (acc, v) => acc + (v.singleDeleteCount ?? 0),
    0,
  );
  const groupPassCount = views.reduce(
    (acc, v) => Math.max(acc, v.passCount ?? 0),
    0,
  );
  const groupExcellentCount = views.reduce(
    (acc, v) => Math.max(acc, v.excellentCount ?? 0),
    0,
  );

  const envCatL2 =
    first.catL2 || readStringField(firstResolved.meta, 'cat_l2', 'catL2') || '';
  const envCatL1 =
    first.catL1 || readStringField(firstResolved.meta, 'cat_l1', 'catL1') || '';
  const envAestheticTier = (
    first.aestheticTier ||
    readStringField(firstResolved.meta, 'aesthetic_tier', 'aestheticTier') ||
    ''
  ).toUpperCase();

  const compactTags: CompactTagDescriptor[] = [];
  if (groupNeedsAdjust) {
    compactTags.push({
      key: 'needs_adjust',
      label: '待调整',
      color: 'warning',
      tooltip: groupAdjustNote || '已移入待调整池并暂停自动调度',
    });
  }
  if (envCatL2 || envCatL1) {
    compactTags.push({
      key: 'cat_l12',
      label: envCatL2 || envCatL1,
      color: 'geekblue',
      tooltip: [envCatL1, envCatL2].filter(Boolean).join(' / '),
    });
  }
  if (envAestheticTier && ['S', 'A', 'B'].includes(envAestheticTier)) {
    compactTags.push({
      key: 'aesthetic_tier',
      label: `${envAestheticTier}级`,
      color:
        envAestheticTier === 'S'
          ? 'gold'
          : envAestheticTier === 'A'
            ? 'green'
            : 'default',
    });
  }
  compactTags.push({
    key: 'carrier',
    label: envCarrierMeta.label,
    color: envCarrierMeta.color,
  });
  if (!groupNeedsAdjust) {
    compactTags.push({
      key: 'space_views',
      label: `${envSpace === 'indoor' ? '室内' : '室外'}·${views.length}视角`,
      color: envSpace === 'indoor' ? 'geekblue' : 'lime',
    });
  }

  const statusLabel = allEnabled
    ? '已启用'
    : anyEnabled
      ? `${enabledCount}/${views.length} 启用`
      : '已停用';

  return (
    <Col xs={24} sm={12} md={8} lg={6}>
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
            gap: 8,
            height: '100%',
          },
        }}
      >
        <JdImagePreviewGroup rawUrls={groupRawUrls}>
          <div
            style={{
              height: 192,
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
              const showMoreBadge = idx === 3 && views.length > 4;
              return (
                <div
                  key={v.id}
                  style={{
                    position: 'relative',
                    borderRadius: 5,
                    overflow: 'hidden',
                    background: token.colorFillTertiary,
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
                      left: 4,
                      top: 4,
                      padding: '1px 5px',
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
                        padding: '1px 5px',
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

        <Tooltip title={titleTooltip}>
          <Text strong ellipsis style={{ fontSize: 13.5, lineHeight: 1.4 }}>
            {cleanGroupTitle}
          </Text>
        </Tooltip>

        <CompactTagRow tags={compactTags} />

        <AssetUsageRejectRow
          usageCount={groupUsageCount}
          recent7d={groupRecent7d}
          hotThreshold={hotThreshold}
          lastUsedAt={groupLastUsedAt}
          rejectCount={groupRejectCount}
          singleDeleteCount={groupSingleDeleteCount}
          passCount={groupPassCount}
          excellentCount={groupExcellentCount}
          extraUsageTip={
            viewUsageDist ? `各视角调用：${viewUsageDist}` : undefined
          }
        />

        <CardFooterBar
          checked={allEnabled}
          disabled={!canAuditAssets}
          loading={togglingGroupId === entry.sceneGroupId}
          statusLabel={statusLabel}
          onToggle={(checked) =>
            onToggleGroupEnabled(entry.sceneGroupId, checked)
          }
          actions={
            <>
              <Tooltip title={`查看视角明细 (${views.length})`}>
                <Button
                  size="small"
                  type="text"
                  icon={<EyeOutlined />}
                  aria-label="查看视角明细"
                  style={{ color: token.colorTextTertiary, paddingInline: 5 }}
                  onClick={() => onOpenGroupDetail(entry.sceneGroupId)}
                />
              </Tooltip>
              {canAuditAssets && (
                <Tooltip title="编辑标签与状态">
                  <Button
                    size="small"
                    type="text"
                    icon={<EditOutlined />}
                    aria-label="编辑标签与状态"
                    style={{
                      color: token.colorTextTertiary,
                      paddingInline: 5,
                    }}
                    onClick={() =>
                      onOpenEditModal({
                        mode: 'env_group',
                        sceneGroupId: entry.sceneGroupId,
                        title: cleanGroupTitle,
                        posePool: 'WEAR_FULL',
                        poseCategory: 'human_full',
                        sceneUsage: envUsage,
                        carrierType: envCarrier,
                        spaceEnv: envSpace,
                        seasonTag: envSeason,
                        assetStatus: groupNeedsAdjust
                          ? 'needs_adjust'
                          : 'active',
                        adjustNote: groupAdjustNote,
                        saving: false,
                      })
                    }
                  />
                </Tooltip>
              )}
              {canAuditAssets && groupNeedsAdjust && (
                <Tooltip title="恢复启用">
                  <Button
                    size="small"
                    type="text"
                    icon={<CheckCircleOutlined />}
                    aria-label="恢复启用"
                    style={{ color: token.colorSuccess, paddingInline: 5 }}
                    onClick={() => onQuickRestoreActive(entry.sceneGroupId)}
                  />
                </Tooltip>
              )}
              {canAuditAssets && (
                <Popconfirm
                  title={`确认删除整组 ${entry.sceneGroupId}？`}
                  description={`将永久删除该组全部 ${views.length} 张视角图片并刷新索引快照。`}
                  okText="删整组"
                  cancelText="取消"
                  okButtonProps={{ danger: true }}
                  onConfirm={() => onDeleteGroup(entry.sceneGroupId)}
                >
                  <Tooltip title="删除整组">
                    <Button
                      size="small"
                      type="text"
                      loading={deletingGroupId === entry.sceneGroupId}
                      icon={<DeleteOutlined />}
                      aria-label="删除整组"
                      style={{
                        color: token.colorTextTertiary,
                        paddingInline: 5,
                      }}
                    />
                  </Tooltip>
                </Popconfirm>
              )}
            </>
          }
        />
      </Card>
    </Col>
  );
};

export interface JdSingleVisualAssetCardProps {
  item: JdVisualAssetItem;
  canAuditAssets: boolean;
  hotThreshold?: number;
  togglingId: number | null;
  deletingId: number | null;
  onToggleEnabled: (item: JdVisualAssetItem, checked: boolean) => void;
  onOpenEditModal: (state: EditTagModalState) => void;
  onQuickRestoreActive: (id: number) => void;
  onDeleteAsset: (item: JdVisualAssetItem) => void;
  onOpenPersonaModal: (data: PersonaModalData) => void;
  onOpenRecipeDetail?: (item: JdVisualAssetItem) => void;
}

/** 单条视觉资产卡片：区分图片卡（动作/色卡/单张空镜）与一体化文本卡（素人骨相/机位/光影） */
export const JdSingleVisualAssetCard: React.FC<
  JdSingleVisualAssetCardProps
> = ({
  item,
  canAuditAssets,
  hotThreshold = 3,
  togglingId,
  deletingId,
  onToggleEnabled,
  onOpenEditModal,
  onQuickRestoreActive,
  onDeleteAsset,
  onOpenPersonaModal,
  onOpenRecipeDetail,
}) => {
  const { token } = theme.useToken();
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
  const isSceneRecipe = item.assetKind === 'scene_recipe';

  const displayCardTitle = isColor
    ? stripCategoryTitlePrefix(resolved.title, item.catL3)
    : resolved.title;
  const colorIsObject =
    isColor &&
    (item.productMode === 'object' || resolved.bodyZone === 'object');
  const itemPosePool = (
    item.posePool || readStringField(resolved.meta, 'pose_pool', 'posePool')
  ).toUpperCase();
  const itemPoseCategory = resolvePoseCategory(item);
  const poseCategoryMeta = POSE_CATEGORY_LABEL_MAP[itemPoseCategory];
  const envCarrier = isEnv ? resolveSceneCarrierType(item) : 'human_space';
  const envCarrierMeta = SCENE_CARRIER_LABEL_MAP[envCarrier];
  const itemStatus = (
    item.assetStatus ||
    readStringField(resolved.meta, 'asset_status', 'assetStatus') ||
    'active'
  ).toLowerCase();
  const itemAdjustNote =
    item.adjustNote ||
    readStringField(resolved.meta, 'adjust_note', 'adjustNote');

  const colorBucketLabel = isColor
    ? formatColorBucketLabel(resolveColorBaseBucket(resolved.meta, item.slot))
    : '';
  const colorFamilyLabel = isColor
    ? resolveColorFamilyLabel(resolved.meta)
    : '';
  const sceneViewTag = isEnv
    ? formatSceneGroupShortLabel(resolved.sceneGroupId, resolved.viewIndex)
    : '';
  const isIndoor = Boolean(resolved.meta?.is_indoor);
  const envSpace = (
    item.spaceEnv ||
    readStringField(resolved.meta, 'space_env', 'spaceEnv') ||
    (isIndoor ? 'indoor' : 'outdoor')
  ).toLowerCase();
  const lightingTagLabel = formatLightingTagLabel(resolved.lightingTag);
  const promptOnly =
    item.promptOnly ?? item.prompt_only ?? Boolean(resolved.meta?.prompt_only);

  const personaHair = isPersona ? readStringField(resolved.meta, 'hair') : '';
  const personaFaceBone = isPersona
    ? readStringField(resolved.meta, 'face_bone', 'faceBone')
    : '';
  const personaSkinTexture = isPersona
    ? readStringField(resolved.meta, 'skin_texture', 'skinTexture')
    : '';
  const personaVibeKeywords = isPersona
    ? (resolved.meta?.vibe_keywords ?? resolved.meta?.vibeKeywords)
    : undefined;
  const personaVibeText = isPersona
    ? formatVibeKeywordsText(personaVibeKeywords)
    : '';
  const multiviewPromptCn = isPersona
    ? readStringField(resolved.meta, 'multiview_prompt_cn', 'multiviewPromptCn')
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

  const openPersonaDetailModal = () => {
    onOpenPersonaModal({
      title: resolved.title,
      genderLabel: resolved.genderLabel,
      ageLabel: ageText,
      hair: personaHair,
      faceBone: personaFaceBone,
      skinTexture: personaSkinTexture,
      vibeKeywords: personaVibeKeywords as string | string[] | undefined,
      promptOnly: Boolean(promptOnly || !item.fileUrl),
      multiviewPromptCn,
      multiviewPromptFile,
      distilledAppearanceCn,
      expressionManagement: exprRule,
      microActionRules: microRule,
    });
  };

  if (isSceneRecipe) {
    const domainKey = (
      item.categoryDomain ||
      readStringField(resolved.meta, 'category_domain') ||
      'apparel_outerwear'
    ).toLowerCase();
    const domainLabel = RECIPE_DOMAIN_LABEL_MAP[domainKey] || domainKey;
    const sensorKey = (
      item.sensorPreset ||
      readStringField(resolved.meta, 'sensor_preset') ||
      'iphone_overcast'
    ).toLowerCase();
    const sensorMeta = RECIPE_SENSOR_PRESET_LABEL_MAP[sensorKey] || {
      label: sensorKey,
      color: 'blue',
    };
    const colorDnaObj = (resolved.meta?.color_dna ||
      item.colorDna ||
      {}) as Record<string, unknown>;
    const toneKey = (
      item.toneKey ||
      readStringField(resolved.meta, 'tone_key') ||
      readStringField(colorDnaObj, 'tone_key') ||
      'soft_overcast'
    ).toLowerCase();
    const toneMeta = resolveRecipeToneMeta(toneKey);
    const seasonMeta = resolveRecipeSeasonMeta(
      item.seasonTag || readStringField(resolved.meta, 'season_tag'),
    );
    const sceneCategoryLabel =
      item.sceneCategory || readStringField(resolved.meta, 'scene_category') || '';
    const styleCluster =
      item.styleCluster ||
      readStringField(resolved.meta, 'style_cluster') ||
      '-';
    const collarReq =
      item.collarHoodRequired ||
      readStringField(resolved.meta, 'collar_hood_required') ||
      'none';
    const qaPassRatePct = Math.round((item.qaPassRate ?? 0.8) * 100);
    const recipeBody = (resolved.meta?.recipe || {}) as Record<string, unknown>;
    const rawShots = Array.isArray(recipeBody.shots)
      ? (recipeBody.shots as Array<Record<string, unknown>>)
      : [];
    const shotPills = rawShots.slice(0, 4).map((s, idx) => ({
      index: idx + 1,
      scale: String(s.shot_scale || `格${idx + 1}`),
    }));
    const presenceKey = (
      item.presenceMode ||
      readStringField(resolved.meta, 'presence_mode') ||
      'with_person'
    ).toLowerCase();
    const presenceLabel =
      presenceKey === 'no_person'
        ? '无人静物'
        : `有人·${resolved.genderLabel || '中性'}`;
    const envProse =
      readStringField(
        recipeBody,
        'environment_world',
        'scene_environment_prose',
      ) ||
      item.promptText?.trim() ||
      '反商业化自然语言摄影剧本（0原图直出）';

    return (
      <Col xs={24} sm={12} md={12} lg={8}>
        <Card
          size="small"
          variant="outlined"
          hoverable={Boolean(onOpenRecipeDetail)}
          onClick={() => onOpenRecipeDetail?.(item)}
          style={{
            borderRadius: 10,
            height: '100%',
            opacity: item.enabled ? 1 : 0.68,
            cursor: onOpenRecipeDetail ? 'pointer' : 'default',
            borderColor:
              itemStatus === 'needs_adjust'
                ? token.colorWarningBorder
                : undefined,
          }}
          styles={{
            body: {
              padding: 12,
              display: 'flex',
              flexDirection: 'column',
              gap: 9,
              height: '100%',
            },
          }}
        >
          <Flex justify="space-between" align="center" gap={8}>
            <Flex align="center" gap={6} style={{ minWidth: 0, flex: 1 }}>
              <FileTextOutlined
                style={{ color: token.colorPrimary, flexShrink: 0 }}
              />
              <Tooltip title={displayCardTitle}>
                <Text
                  strong
                  ellipsis
                  style={{ fontSize: 13.5, lineHeight: 1.4 }}
                >
                  {displayCardTitle}
                </Text>
              </Tooltip>
            </Flex>
            <Space size={4} style={{ flexShrink: 0 }}>
              {item.hasEmptyScene && item.fileUrl ? (
                <Tag color="green" style={{ margin: 0, fontSize: 11 }}>
                  实拍空镜
                </Tag>
              ) : (
                <Tag color="default" style={{ margin: 0, fontSize: 11 }}>
                  纯文本
                </Tag>
              )}
              <Tag color={toneMeta.color} style={{ margin: 0, fontSize: 11 }}>
                {toneMeta.label}
              </Tag>
              <Tag color={sensorMeta.color} style={{ margin: 0, fontSize: 11 }}>
                {sensorMeta.label}
              </Tag>
              {itemStatus === 'needs_adjust' && (
                <Tag color="warning" style={{ margin: 0, fontSize: 11 }}>
                  已熔断
                </Tag>
              )}
            </Space>
          </Flex>

          {item.hasEmptyScene && item.fileUrl && (
            <div
              onClick={(e) => e.stopPropagation()}
              style={{
                borderRadius: 8,
                overflow: 'hidden',
                height: 156,
                border: `1px solid ${token.colorBorderSecondary}`,
                background: token.colorFillQuaternary,
              }}
            >
              <JdGridPreviewImage
                rawUrl={buildAssetVersionedUrl(item)}
                alt={displayCardTitle}
                style={{ width: '100%', height: '100%', objectFit: 'cover' }}
              />
            </div>
          )}

          <Flex gap={4} wrap="wrap" align="center">
            <Tag color="blue" style={{ margin: 0, fontSize: 11 }}>
              {domainLabel}
            </Tag>
            <Tag color={seasonMeta.color} style={{ margin: 0, fontSize: 11 }}>
              {seasonMeta.label}
              {sceneCategoryLabel ? ` · ${sceneCategoryLabel}` : ''}
            </Tag>
            <Tag
              color={presenceKey === 'no_person' ? 'gold' : 'cyan'}
              style={{ margin: 0, fontSize: 11 }}
            >
              {presenceLabel}
            </Tag>
            <Tag style={{ margin: 0, fontSize: 11 }}>{styleCluster}</Tag>
            {collarReq !== 'none' && collarReq !== 'any' && (
              <Tag color="orange" style={{ margin: 0, fontSize: 11 }}>
                领帽:{collarReq}
              </Tag>
            )}
            {item.hasBackPose && (
              <Tag color="purple" style={{ margin: 0, fontSize: 11 }}>
                含背影(缺背替正)
              </Tag>
            )}
          </Flex>

          {shotPills.length > 0 && (
            <div
              style={{
                display: 'grid',
                gridTemplateColumns: 'repeat(4, minmax(0, 1fr))',
                gap: 4,
              }}
            >
              {shotPills.map((sp) => (
                <Tooltip
                  key={`sp-${sp.index}`}
                  title={`格${sp.index}：${sp.scale}`}
                >
                  <div
                    style={{
                      padding: '3px 6px',
                      borderRadius: 6,
                      background: token.colorFillQuaternary,
                      border: `1px solid ${token.colorBorderSecondary}`,
                      fontSize: 11,
                      textAlign: 'center',
                      overflow: 'hidden',
                      textOverflow: 'ellipsis',
                      whiteSpace: 'nowrap',
                      color: token.colorTextSecondary,
                    }}
                  >
                    {sp.index}.{sp.scale}
                  </div>
                </Tooltip>
              ))}
            </div>
          )}

          <div
            style={{
              fontSize: 12,
              lineHeight: 1.5,
              color: token.colorTextSecondary,
              display: '-webkit-box',
              WebkitLineClamp: 2,
              WebkitBoxOrient: 'vertical',
              overflow: 'hidden',
            }}
          >
            {envProse}
          </div>

          <Flex justify="space-between" align="center" gap={6} wrap="wrap">
            <Space size={4}>
              <Tag
                color={qaPassRatePct >= 80 ? 'success' : 'warning'}
                style={{ margin: 0, fontSize: 11 }}
              >
                QA {qaPassRatePct}% ({item.qaPassCount ?? 0}/
                {item.qaWarnCount ?? 0}/{item.qaFailCount ?? 0})
              </Tag>
              <Tag style={{ margin: 0, fontSize: 11 }}>
                美学 {item.aestheticScore ?? 9}分
              </Tag>
            </Space>
            <Text type="secondary" style={{ fontSize: 11 }}>
              复用 {item.usageCount ?? 0} 次
            </Text>
          </Flex>

          <CardFooterBar
            checked={item.enabled}
            disabled={!canAuditAssets}
            loading={togglingId === item.id}
            statusLabel={
              itemStatus === 'needs_adjust'
                ? '熔断待调整'
                : item.enabled
                  ? '已启用'
                  : '已停用'
            }
            onToggle={(checked) => onToggleEnabled(item, checked)}
            actions={
              <>
                {onOpenRecipeDetail && (
                  <Tooltip title="查看 10 维摄影剧本与 4 格分镜">
                    <Button
                      size="small"
                      type="text"
                      icon={<EyeOutlined />}
                      aria-label="查看剧本详情"
                      style={{
                        color: token.colorTextTertiary,
                        paddingInline: 5,
                      }}
                      onClick={() => onOpenRecipeDetail(item)}
                    />
                  </Tooltip>
                )}
                {itemStatus === 'needs_adjust' && canAuditAssets && (
                  <Tooltip title="恢复剧本至正常调度池">
                    <Button
                      size="small"
                      type="text"
                      icon={<CheckCircleOutlined />}
                      onClick={() => onQuickRestoreActive(item.id)}
                    />
                  </Tooltip>
                )}
                {canAuditAssets && (
                  <Popconfirm
                    title="确认删除该摄影剧本？"
                    description="删除后进入墓碑清单，增量推库不会复活该剧本。"
                    okText="删除"
                    cancelText="取消"
                    okButtonProps={{ danger: true }}
                    onConfirm={() => onDeleteAsset(item)}
                  >
                    <Tooltip title="删除剧本">
                      <Button
                        size="small"
                        type="text"
                        loading={deletingId === item.id}
                        icon={<DeleteOutlined />}
                        style={{
                          color: token.colorTextTertiary,
                          paddingInline: 5,
                        }}
                      />
                    </Tooltip>
                  </Popconfirm>
                )}
              </>
            }
          />
        </Card>
      </Col>
    );
  }

  if (isPersona || isCamera || isLighting) {
    const headerIcon = isPersona ? (
      <UserOutlined style={{ color: token.colorInfo, flexShrink: 0 }} />
    ) : isLighting ? (
      <BulbOutlined style={{ color: '#ea580c', flexShrink: 0 }} />
    ) : (
      <CameraOutlined style={{ color: token.colorWarning, flexShrink: 0 }} />
    );

    const badgeTag = isPersona
      ? [
          resolved.genderLabel,
          readStringField(resolved.meta, 'age')
            ? `${readStringField(resolved.meta, 'age')}岁`
            : ageText,
        ]
          .filter(Boolean)
          .join(' · ') || '素人'
      : isLighting
        ? '光影'
        : '机位';

    const isMultiviewPersona =
      isPersona &&
      !item.promptOnly &&
      Boolean(item.fileUrl) &&
      (item.personaMode === 'multiview_16x9' ||
        readStringField(resolved.meta, 'persona_mode') === 'multiview_16x9' ||
        Boolean(item.fileUrl));

    const kvRows: CompactKeyValueRow[] = isPersona
      ? isMultiviewPersona
        ? [
            {
              label: '打底',
              value:
                item.baseOutfitCn ||
                readStringField(resolved.meta, 'base_outfit_cn') ||
                '纯素净面基础打底穿搭',
            },
            {
              label: '适配',
              value:
                (Array.isArray(item.seasonTags) && item.seasonTags.length > 0
                  ? item.seasonTags
                  : Array.isArray(resolved.meta?.season_tags)
                    ? (resolved.meta.season_tags as string[])
                    : ['all_season']
                ).join(' / '),
            },
            {
              label: '复用',
              value: `累计调用 ${item.usageCount ?? 0} 次 · 16:9 1×4 母版9`,
            },
          ]
        : [
            {
              label: '骨相',
              value:
                distilledAppearanceCn ||
                personaFaceBone ||
                item.promptText?.trim() ||
                '自然素人骨相档案',
            },
            {
              label: '肤质',
              value: personaSkinTexture || personaHair || '原生真实肌理',
            },
            {
              label: '神态',
              value:
                [exprRule, microRule].filter(Boolean).join(' · ') ||
                personaVibeText ||
                '自然松弛日常态',
            },
          ]
      : isCamera
        ? [
            {
              label: '焦段',
              value:
                [
                  readStringField(resolved.meta, 'device'),
                  readStringField(resolved.meta, 'focal_length'),
                ]
                  .filter(Boolean)
                  .join(' · ') || '全画幅标准定焦',
            },
            {
              label: '景深',
              value:
                [
                  readStringField(resolved.meta, 'aperture'),
                  readStringField(resolved.meta, 'dof'),
                ]
                  .filter(Boolean)
                  .join(' · ') || '自然景深虚化',
            },
            {
              label: '构图',
              value:
                readStringField(
                  resolved.meta,
                  'rule_text',
                  'composition',
                  'color_rule',
                ) ||
                item.promptText?.trim() ||
                '平视日常种草构图',
            },
          ]
        : [
            {
              label: '光源',
              value:
                readStringField(resolved.meta, 'light', 'source') ||
                lightingTagLabel ||
                '自然环境日光',
            },
            {
              label: '色温',
              value:
                [
                  readStringField(resolved.meta, 'color_temp', 'colorTemp'),
                  readStringField(resolved.meta, 'mood'),
                ]
                  .filter(Boolean)
                  .join(' · ') || '自然还原色调',
            },
            {
              label: '光控',
              value:
                readStringField(
                  resolved.meta,
                  'rule_text',
                  'shadow_rule',
                  'highlight_rule',
                ) ||
                item.promptText?.trim() ||
                '高光不过曝、暗部保留细节',
            },
          ];

    return (
      <Col xs={24} sm={12} md={8} lg={6}>
        <Card
          size="small"
          variant="outlined"
          hoverable={isPersona && hasPersonaArchiveContent}
          onClick={
            isPersona && hasPersonaArchiveContent
              ? openPersonaDetailModal
              : undefined
          }
          style={{
            borderRadius: 10,
            height: '100%',
            opacity: item.enabled ? 1 : 0.68,
            cursor:
              isPersona && hasPersonaArchiveContent ? 'pointer' : 'default',
          }}
          styles={{
            body: {
              padding: 12,
              display: 'flex',
              flexDirection: 'column',
              gap: 10,
              height: '100%',
            },
          }}
        >
          <Flex justify="space-between" align="center" gap={8}>
            <Flex align="center" gap={6} style={{ minWidth: 0, flex: 1 }}>
              {headerIcon}
              <Tooltip title={displayCardTitle}>
                <Text
                  strong
                  ellipsis
                  style={{ fontSize: 13.5, lineHeight: 1.4 }}
                >
                  {displayCardTitle}
                </Text>
              </Tooltip>
            </Flex>
            <Tag
              color={
                isMultiviewPersona
                  ? 'green'
                  : isPersona
                    ? 'cyan'
                    : isLighting
                      ? 'orange'
                      : 'gold'
              }
              style={{ margin: 0, fontSize: 11, flexShrink: 0 }}
            >
              {isMultiviewPersona ? `${resolved.genderLabel || '通用'} · 16:9多视图` : badgeTag}
            </Tag>
          </Flex>

          {isMultiviewPersona && item.fileUrl && (
            <div
              onClick={(e) => e.stopPropagation()}
              style={{
                borderRadius: 8,
                overflow: 'hidden',
                height: 118,
                border: `1px solid ${token.colorBorderSecondary}`,
                background: '#ffffff',
              }}
            >
              <JdGridPreviewImage
                rawUrl={buildAssetVersionedUrl(item)}
                alt={displayCardTitle}
                style={{ width: '100%', height: '100%', objectFit: 'contain' }}
              />
            </div>
          )}

          <CompactKeyValueList rows={kvRows} />

          <CardFooterBar
            checked={item.enabled}
            disabled={!canAuditAssets}
            loading={togglingId === item.id}
            statusLabel={item.enabled ? '已启用' : '已停用'}
            onToggle={(checked) => onToggleEnabled(item, checked)}
            actions={
              <>
                {isPersona && hasPersonaArchiveContent && (
                  <Tooltip title="查看完整素人骨相档案">
                    <Button
                      size="small"
                      type="text"
                      icon={<FileTextOutlined />}
                      aria-label="查看完整素人骨相档案"
                      style={{
                        color: token.colorTextTertiary,
                        paddingInline: 5,
                      }}
                      onClick={openPersonaDetailModal}
                    />
                  </Tooltip>
                )}
                {canAuditAssets && (
                  <Popconfirm
                    title="确认删除该资产？"
                    description="删除后无法自动恢复，生图编排将不再调用该条资产。"
                    okText="删除"
                    cancelText="取消"
                    okButtonProps={{ danger: true }}
                    onConfirm={() => onDeleteAsset(item)}
                  >
                    <Tooltip title="删除资产">
                      <Button
                        size="small"
                        type="text"
                        loading={deletingId === item.id}
                        icon={<DeleteOutlined />}
                        aria-label="删除资产"
                        style={{
                          color: token.colorTextTertiary,
                          paddingInline: 5,
                        }}
                      />
                    </Tooltip>
                  </Popconfirm>
                )}
              </>
            }
          />
        </Card>
      </Col>
    );
  }

  const imagePromptTooltip = [
    displayCardTitle,
    item.promptText?.trim() || undefined,
  ]
    .filter(Boolean)
    .join(' · ');

  const itemCatL1 =
    item.catL1 || readStringField(resolved.meta, 'cat_l1', 'catL1') || '';
  const itemCatL2 =
    item.catL2 || readStringField(resolved.meta, 'cat_l2', 'catL2') || '';

  const compactTags: CompactTagDescriptor[] = [];
  if (isPose) {
    if (itemStatus === 'needs_adjust') {
      compactTags.push({
        key: 'needs_adjust',
        label: '待调整',
        color: 'warning',
        tooltip: itemAdjustNote || '已移入待调整池并暂停自动调度',
      });
    }
    if (itemCatL2 || itemCatL1) {
      compactTags.push({
        key: 'cat_l12',
        label: itemCatL2 || itemCatL1,
        color: 'blue',
        tooltip: [itemCatL1, itemCatL2].filter(Boolean).join(' / '),
      });
    }
    if (poseCategoryMeta) {
      compactTags.push({
        key: 'pose_category',
        label: poseCategoryMeta.label,
        color: poseCategoryMeta.color,
      });
    }
    if (resolved.genderLabel) {
      compactTags.push({
        key: 'gender',
        label: resolved.genderLabel,
        color: 'cyan',
      });
    }
  } else if (isColor) {
    compactTags.push({
      key: 'color_mode',
      label: colorIsObject ? '静物器物' : '穿戴穿搭',
      color: colorIsObject ? 'gold' : 'blue',
    });
    if (colorBucketLabel) {
      compactTags.push({
        key: 'color_bucket',
        label: colorBucketLabel,
        color: 'purple',
      });
    }
    if (colorFamilyLabel && colorFamilyLabel !== colorBucketLabel) {
      compactTags.push({
        key: 'color_family',
        label: colorFamilyLabel,
        color: 'magenta',
      });
    }
  } else if (isEnv) {
    if (envCarrierMeta) {
      compactTags.push({
        key: 'carrier',
        label: envCarrierMeta.label,
        color: envCarrierMeta.color,
      });
    }
    if (sceneViewTag) {
      compactTags.push({
        key: 'scene_view',
        label: sceneViewTag,
        color: 'cyan',
      });
    }
    compactTags.push({
      key: 'env_space',
      label: envSpace === 'indoor' ? '室内' : '室外',
      color: envSpace === 'indoor' ? 'geekblue' : 'lime',
    });
    if (lightingTagLabel) {
      compactTags.push({
        key: 'lighting',
        label: lightingTagLabel,
        color: 'orange',
      });
    }
  }

  return (
    <Col xs={24} sm={12} md={8} lg={6}>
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
            gap: 8,
            height: '100%',
          },
        }}
      >
        <JdVisualAssetCardHeader
          item={item}
          title={displayCardTitle}
          meta={resolved.meta}
        />

        <Tooltip title={imagePromptTooltip}>
          <Text strong ellipsis style={{ fontSize: 13.5, lineHeight: 1.4 }}>
            {displayCardTitle}
          </Text>
        </Tooltip>

        <CompactTagRow tags={compactTags} />

        {(isPose || isEnv) && (
          <AssetUsageRejectRow
            usageCount={item.usageCount ?? 0}
            recent7d={item.recent7dUsageCount ?? 0}
            hotThreshold={hotThreshold}
            lastUsedAt={item.lastUsedAt}
            rejectCount={item.rejectCount ?? 0}
            singleDeleteCount={item.singleDeleteCount ?? 0}
            passCount={item.passCount ?? 0}
            excellentCount={item.excellentCount ?? 0}
            extraUsageTip={
              isPose
                ? item.hasBackPose
                  ? '含背影动作'
                  : '仅正侧动作'
                : undefined
            }
          />
        )}

        <CardFooterBar
          checked={item.enabled}
          disabled={!canAuditAssets}
          loading={togglingId === item.id}
          statusLabel={item.enabled ? '已启用' : '已停用'}
          onToggle={(checked) => onToggleEnabled(item, checked)}
          actions={
            <>
              {canAuditAssets && isPose && (
                <Tooltip title="编辑分类与状态">
                  <Button
                    size="small"
                    type="text"
                    icon={<EditOutlined />}
                    aria-label="编辑分类与状态"
                    style={{
                      color: token.colorTextTertiary,
                      paddingInline: 5,
                    }}
                    onClick={() =>
                      onOpenEditModal({
                        mode: 'pose',
                        id: item.id,
                        title: resolved.title,
                        posePool: itemPosePool || 'WEAR_FULL',
                        poseCategory: itemPoseCategory,
                        sceneUsage: 'human',
                        carrierType: 'human_space',
                        spaceEnv: 'outdoor',
                        seasonTag: 'all_season',
                        assetStatus: itemStatus,
                        adjustNote: itemAdjustNote,
                        saving: false,
                      })
                    }
                  />
                </Tooltip>
              )}
              {canAuditAssets && isPose && itemStatus === 'needs_adjust' && (
                <Tooltip title="恢复启用">
                  <Button
                    size="small"
                    type="text"
                    icon={<CheckCircleOutlined />}
                    aria-label="恢复启用"
                    style={{ color: token.colorSuccess, paddingInline: 5 }}
                    onClick={() => onQuickRestoreActive(item.id)}
                  />
                </Tooltip>
              )}
              {canAuditAssets && (
                <Popconfirm
                  title="确认删除该资产？"
                  description="删除后无法自动恢复，生图编排将不再调用该条资产。"
                  okText="删除"
                  cancelText="取消"
                  okButtonProps={{ danger: true }}
                  onConfirm={() => onDeleteAsset(item)}
                >
                  <Tooltip title="删除资产">
                    <Button
                      size="small"
                      type="text"
                      loading={deletingId === item.id}
                      icon={<DeleteOutlined />}
                      aria-label="删除资产"
                      style={{
                        color: token.colorTextTertiary,
                        paddingInline: 5,
                      }}
                    />
                  </Tooltip>
                </Popconfirm>
              )}
            </>
          }
        />
      </Card>
    </Col>
  );
};
