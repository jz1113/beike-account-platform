import {
  CheckCircleOutlined,
  DeleteOutlined,
  EditOutlined,
  EyeOutlined,
  FileTextOutlined,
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
  formatSeasonTagLabel,
  KIND_LABEL_MAP,
  POSE_POOL_LABEL_MAP,
  type PersonaModalData,
  parseViewIndexNumber,
  SLOT_SHORT_MAP,
  stripCategoryTitlePrefix,
  stripEnvViewSuffix,
} from './jdVisualAssetLibraryMeta';
import {
  formatAgeGroupLabel,
  formatColorBucketLabel,
  formatEnvVariantLabel,
  formatExpressionVibeLabel,
  formatGazeModeLabel,
  formatGreenFoliageRatioLabel,
  formatLightingTagLabel,
  formatPoseFamilyLabel,
  formatPropTagLabel,
  formatSceneGroupShortLabel,
  formatSceneTypeLabel,
  formatVibeKeywordsText,
  readStringField,
  resolveColorBaseBucket,
  resolveColorFamilyLabel,
  resolveVisualAssetTitleAndCode,
} from './jdVisualRecipeHelpers';

const { Text } = Typography;

export interface JdEnvSceneGroupCardProps {
  entry: EnvSceneGroupEntry;
  canAuditAssets: boolean;
  togglingGroupId: string | null;
  deletingGroupId: string | null;
  onToggleGroupEnabled: (sceneGroupId: string, checked: boolean) => void;
  onOpenEditModal: (state: EditTagModalState) => void;
  onQuickRestoreActive: (sceneGroupId: string) => void;
  onOpenGroupDetail: (sceneGroupId: string) => void;
  onDeleteGroup: (sceneGroupId: string) => void;
}

export const JdEnvSceneGroupCard: React.FC<JdEnvSceneGroupCardProps> = ({
  entry,
  canAuditAssets,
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
  const greenRatios = views
    .map((v) => {
      const vm = resolveVisualAssetTitleAndCode(v).meta;
      const raw = vm?.green_foliage_ratio ?? vm?.greenFoliageRatio;
      const hasStat = vm?.has_green_foliage_stat ?? vm?.hasGreenFoliageStat;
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
      ? greenRatios.reduce((a, b) => a + b, 0) / greenRatios.length
      : undefined;
  const greenFoliageLabel = formatGreenFoliageRatioLabel(
    avgGreenRatio,
    greenRatios.length > 0,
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
        readStringField(resolveVisualAssetTitleAndCode(v).meta, 'asset_status')) ===
      'needs_adjust',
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
  const cleanPrompt = (first.promptText?.trim() || '同景多视角纯净实景空镜组')
    .replace(/（第\s*\d+\/\d+\s*视角）/g, '')
    .trim();
  const previewViews = views.slice(0, 4);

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
              const showMoreBadge = idx === 3 && views.length > 4;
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
          <Tag color={seasonMeta.color} style={{ margin: 0, fontSize: 11 }}>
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
            <Tag style={{ margin: 0, fontSize: 11 }}>{spaceTypeLabel}</Tag>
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
              disabled={!canAuditAssets}
              loading={togglingGroupId === entry.sceneGroupId}
              onChange={(checked) =>
                onToggleGroupEnabled(entry.sceneGroupId, checked)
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
            {canAuditAssets && (
              <Button
                size="small"
                type="link"
                icon={<EditOutlined />}
                style={{ paddingInline: 4, fontSize: 11.5 }}
                onClick={() =>
                  onOpenEditModal({
                    mode: 'env_group',
                    sceneGroupId: entry.sceneGroupId,
                    title: cleanGroupTitle,
                    posePool: 'WEAR_FULL',
                    sceneUsage: envUsage,
                    spaceEnv: envSpace,
                    seasonTag: envSeason,
                    assetStatus: groupNeedsAdjust ? 'needs_adjust' : 'active',
                    adjustNote: groupAdjustNote,
                    saving: false,
                  })
                }
              >
                改标签
              </Button>
            )}
            {canAuditAssets && groupNeedsAdjust && (
              <Button
                size="small"
                type="link"
                icon={<CheckCircleOutlined />}
                style={{
                  paddingInline: 4,
                  fontSize: 11.5,
                  color: token.colorSuccess,
                }}
                onClick={() => onQuickRestoreActive(entry.sceneGroupId)}
              >
                恢复
              </Button>
            )}
            <Button
              size="small"
              type="link"
              icon={<EyeOutlined />}
              style={{ paddingInline: 4, fontSize: 11.5 }}
              onClick={() => onOpenGroupDetail(entry.sceneGroupId)}
            >
              明细({views.length})
            </Button>
            {canAuditAssets && (
              <Popconfirm
                title={`确认删除整组 ${entry.sceneGroupId}？`}
                description={`将永久删除该组全部 ${views.length} 张视角图片并刷新索引快照。`}
                okText="删整组"
                cancelText="取消"
                okButtonProps={{ danger: true }}
                onConfirm={() => onDeleteGroup(entry.sceneGroupId)}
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
            )}
          </Space>
        </Flex>
      </Card>
    </Col>
  );
};

export interface JdSingleVisualAssetCardProps {
  item: JdVisualAssetItem;
  canAuditAssets: boolean;
  togglingId: number | null;
  deletingId: number | null;
  onToggleEnabled: (item: JdVisualAssetItem, checked: boolean) => void;
  onOpenEditModal: (state: EditTagModalState) => void;
  onQuickRestoreActive: (id: number) => void;
  onDeleteAsset: (item: JdVisualAssetItem) => void;
  onOpenPersonaModal: (data: PersonaModalData) => void;
}

export const JdSingleVisualAssetCard: React.FC<
  JdSingleVisualAssetCardProps
> = ({
  item,
  canAuditAssets,
  togglingId,
  deletingId,
  onToggleEnabled,
  onOpenEditModal,
  onQuickRestoreActive,
  onDeleteAsset,
  onOpenPersonaModal,
}) => {
  const { token } = theme.useToken();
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
    (item.productMode === 'object' || resolved.bodyZone === 'object');
  const itemPosePool = (
    item.posePool || readStringField(resolved.meta, 'pose_pool', 'posePool')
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
    ? formatColorBucketLabel(resolveColorBaseBucket(resolved.meta, item.slot))
    : '';
  const colorFamilyLabel = isColor ? resolveColorFamilyLabel(resolved.meta) : '';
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
        resolved.meta?.green_foliage_ratio ?? resolved.meta?.greenFoliageRatio,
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
    ? formatGazeModeLabel(readStringField(resolved.meta, 'gaze_mode', 'gazeMode'))
    : '';
  const expressionVibeLabel = isPose
    ? formatExpressionVibeLabel(
        readStringField(resolved.meta, 'expression_vibe', 'expressionVibe'),
      )
    : '';
  const propTagLabel = isPose
    ? formatPropTagLabel(readStringField(resolved.meta, 'prop_tag', 'propTag'))
    : '';
  const sceneViewTag = isEnv
    ? formatSceneGroupShortLabel(resolved.sceneGroupId, resolved.viewIndex)
    : '';
  const lightingTagLabel = formatLightingTagLabel(resolved.lightingTag);
  const promptOnly =
    item.promptOnly ?? item.prompt_only ?? Boolean(resolved.meta?.prompt_only);
  const envVariantLabel = isEnv
    ? formatEnvVariantLabel(resolved.envVariant)
    : '';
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
          readStringField(resolved.meta, 'device', 'focal_length'),
          readStringField(resolved.meta, 'dof', 'aperture'),
          readStringField(resolved.meta, 'rule_text', 'color_rule'),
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
            gap: 7,
            height: '100%',
          },
        }}
      >
        <JdVisualAssetCardHeader
          item={item}
          title={resolved.title}
          meta={resolved.meta}
        />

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
            <Tooltip title={itemAdjustNote || '已移入待调整池并暂停自动调度'}>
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
                : [resolved.genderLabel, ageText].filter(Boolean).join(' · ')}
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
            <Tag color="geekblue" style={{ margin: 0, fontSize: 11 }}>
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
              color={resolved.envVariant === 'multi_angle' ? 'blue' : 'default'}
              style={{ margin: 0, fontSize: 11 }}
            >
              {envVariantLabel}
            </Tag>
          )}
          {isEnv && spaceTypeLabel && (
            <Tag color="green" style={{ margin: 0, fontSize: 11 }}>
              {spaceTypeLabel}
            </Tag>
          )}
          {isEnv && sceneTypeLabel && sceneTypeLabel !== spaceTypeLabel && (
            <Tag color="green" style={{ margin: 0, fontSize: 11 }}>
              {sceneTypeLabel}
            </Tag>
          )}
          {isEnv && greenFoliageLabel && (
            <Tag color="lime" style={{ margin: 0, fontSize: 11 }}>
              {greenFoliageLabel}
            </Tag>
          )}
          {(isEnv || isLighting) && lightingTagLabel && (
            <Tag color="orange" style={{ margin: 0, fontSize: 11 }}>
              {lightingTagLabel}
            </Tag>
          )}
          {isPose && poseFamilyLabel && (
            <Tag color="blue" style={{ margin: 0, fontSize: 11 }}>
              {poseFamilyLabel}
            </Tag>
          )}
          {isPose && gazeModeLabel && (
            <Tag color="purple" style={{ margin: 0, fontSize: 11 }}>
              {gazeModeLabel}
            </Tag>
          )}
          {isPose && expressionVibeLabel && (
            <Tag color="magenta" style={{ margin: 0, fontSize: 11 }}>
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
            <Tag color="purple" style={{ margin: 0, fontSize: 11 }}>
              {colorBucketLabel}
            </Tag>
          )}
          {isColor &&
            colorFamilyLabel &&
            colorFamilyLabel !== colorBucketLabel && (
              <Tag color="magenta" style={{ margin: 0, fontSize: 11 }}>
                {colorFamilyLabel}
              </Tag>
            )}
          {(isCamera || isLighting) && promptOnly && (
            <Tooltip title="生图编排时按文本注入 Prompt，不占用参考图槽位">
              <Tag color="gold" style={{ margin: 0, fontSize: 11 }}>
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
              onOpenPersonaModal({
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
              disabled={!canAuditAssets}
              loading={togglingId === item.id}
              onChange={(checked) => onToggleEnabled(item, checked)}
            />
            <Text type="secondary" style={{ fontSize: 11.5 }}>
              {item.enabled ? '已启用' : '已停用'}
            </Text>
          </Space>

          <Space size={2}>
            {canAuditAssets && isPose && (
              <Button
                size="small"
                type="link"
                icon={<EditOutlined />}
                style={{ paddingInline: 4, fontSize: 11.5 }}
                onClick={() =>
                  onOpenEditModal({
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
            {canAuditAssets && isPose && itemStatus === 'needs_adjust' && (
              <Button
                size="small"
                type="link"
                icon={<CheckCircleOutlined />}
                style={{
                  paddingInline: 4,
                  fontSize: 11.5,
                  color: token.colorSuccess,
                }}
                onClick={() => onQuickRestoreActive(item.id)}
              >
                恢复
              </Button>
            )}
            {canAuditAssets && (
              <Popconfirm
                title="确认删除该资产？"
                description="将同步移除托管图片并刷新后端索引快照。"
                okText="删除"
                cancelText="取消"
                okButtonProps={{ danger: true }}
                onConfirm={() => onDeleteAsset(item)}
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
            )}
          </Space>
        </Flex>
      </Card>
    </Col>
  );
};
