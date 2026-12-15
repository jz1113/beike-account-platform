import {
  BgColorsOutlined,
  BulbOutlined,
  CameraOutlined,
  ExperimentOutlined,
  EyeOutlined,
  FileTextOutlined,
  FolderOpenOutlined,
  PictureOutlined,
  ReloadOutlined,
  UserOutlined,
} from '@ant-design/icons';
import { useQuery } from '@tanstack/react-query';
import {
  Alert,
  Button,
  Flex,
  Image,
  Modal,
  Segmented,
  Skeleton,
  Space,
  Tag,
  Tooltip,
  Typography,
  theme,
} from 'antd';
import React, { useEffect, useMemo, useRef, useState } from 'react';
import { buildJdImageUrl, jdApi } from '@/services/manage/jd';
import type {
  JdContentRecipeResponse,
  JdPreviewPromptResponse,
} from '@/services/manage/types';
import { JdPersonaMultiviewModal } from './JdPersonaMultiviewModal';
import {
  buildJdThumbImageUrl,
  JD_IMAGE_FALLBACK_DATA_URI,
  JdGridPreviewImage,
  JdImagePreviewGroup,
} from './JdSafeImage';
import {
  cleanSceneDisplayTitle,
  extractMultimodalMeta,
  extractNormalizedColorSwatches,
  extractNormalizedShotsPlan,
  extractSceneGroupQuad,
  formatAgeGroupLabel,
  formatExpressionVibeLabel,
  formatGazeModeLabel,
  formatGenderLabel,
  formatLightingTagLabel,
  formatPoseFamilyLabel,
  formatPropTagLabel,
  formatSceneTypeLabel,
  readStringField,
} from './jdVisualRecipeHelpers';

const { Text } = Typography;

/**
 * 为取景器图片补充版式标记（移除对托管视觉资产追加动态 `?v=` 击穿浏览器强缓存的逻辑）。
 */
export function appendVisualAssetVersion(
  rawUrl?: string,
  _versionToken?: string | number,
): string {
  let url = (rawUrl || '').trim();
  if (
    url?.includes('_viewfinder_v2.') &&
    !/[?&](?:vf=3|layout=vf2)(?:&|$)/.test(url)
  ) {
    url = `${url}${url.includes('?') ? '&' : '?'}layout=vf2`;
  }
  return url;
}

function resolveCardUpdatedToken(
  card: unknown,
  fallbackVersion: string | number,
): string | number {
  if (card && typeof card === 'object') {
    const rec = card as Record<string, unknown>;
    const raw = rec.updatedAt ?? rec.updated_at;
    if (typeof raw === 'number' && raw > 0) return raw;
    if (typeof raw === 'string' && raw.trim()) return raw.trim();
  }
  return fallbackVersion;
}

export function getRouteBadgeMeta(routeMode?: string): {
  label: string;
  color: string;
} {
  const mode = (routeMode || '').toLowerCase();
  if (mode.includes('recipe-grid')) {
    return { label: '剧本四宫格（1参考图）', color: 'magenta' };
  }
  if (mode.includes('plan_a') || mode.includes('8ref')) {
    return { label: '8图弹性（3线稿+1微距）', color: 'cyan' };
  }
  if (mode.includes('plan_b') || mode.includes('7ref')) {
    return { label: '7图弹性（2线稿+1自由+1微距）', color: 'cyan' };
  }
  if (mode.includes('elastic')) {
    if (mode.includes('6ref')) return { label: '6图弹性', color: 'cyan' };
    return { label: '弹性混排', color: 'cyan' };
  }
  if (mode.includes('9ref')) {
    return { label: '九图精控', color: 'blue' };
  }
  if (mode.includes('5ref')) {
    return { label: '五图精控', color: 'geekblue' };
  }
  if (mode.includes('4ref')) {
    return { label: '四图精控', color: 'green' };
  }
  if (mode.includes('3ref')) {
    return { label: '三图融合', color: 'blue' };
  }
  if (mode.includes('object') && mode.includes('2ref')) {
    return { label: '器物双图', color: 'cyan' };
  }
  if (mode.includes('2ref')) {
    return { label: '双图参考', color: 'geekblue' };
  }
  return { label: '单图直出', color: 'default' };
}

const DETAIL_NO_POSE_SHOT_SCALES = new Set([
  'MACRO_DETAIL',
  'HAND_DETAIL',
  'OBJ_MACRO',
  'OBJ_HAND',
]);

export function getNoPosePlaceholderMeta(shotScale?: string): {
  title: string;
  subtitle: string;
  isDetail: boolean;
} {
  const normalized = (shotScale || '').trim().toUpperCase();
  if (DETAIL_NO_POSE_SHOT_SCALES.has(normalized)) {
    return {
      title: '细节微距',
      subtitle: '免线稿直拍',
      isDetail: true,
    };
  }
  return {
    title: '自由抓拍',
    subtitle: '无线稿发挥',
    isDetail: false,
  };
}

export interface JdSkuVisualRecipeCardProps {
  skuId: number;
  contentId?: number;
  catL3?: string;
  slotIndex: number;
  envMode?: 'multi_angle' | 'single';
  onEnvModeChange?: (mode: 'multi_angle' | 'single') => void;
  onSkipStateChange?: (skipped: boolean, reason?: string) => void;
  orchestrateTriggered?: boolean;
  onTriggerOrchestrate?: () => void;
  enabled?: boolean;
  embedded?: boolean;
  readonly?: boolean;
  /** 审核左栏极简紧凑模式：整合生成多视图与纯图片参考配方 4 宫格 */
  compactAudit?: boolean;
  /** 审核模式下整合进同一参考素材卡顶部的紧凑生成多视图 */
  auditMultiview?: {
    url?: string;
    hasBack?: boolean;
  };
  onOpenAssetLibrary: (kind?: string) => void;
}

/**
 * 详情页左栏「03 AI 视觉编排与配方」精简视觉参考卡：
 * - 支持按需触发 Prompt 编排（未触发且无已存配方时展示引导面板，不盲目发起预配请求）
 * - 纵向清晰分层展示：素人骨相档案 + 纯净场景空镜（一组 4 张）+ 分镜构图线稿（4 张）+ 部位自适应色卡 & 机位光影规则
 */
export const JdSkuVisualRecipeCard: React.FC<JdSkuVisualRecipeCardProps> = ({
  skuId,
  contentId,
  slotIndex,
  envMode: controlledEnvMode,
  onEnvModeChange,
  onSkipStateChange,
  orchestrateTriggered = true,
  onTriggerOrchestrate,
  enabled = true,
  embedded = false,
  readonly = false,
  compactAudit = false,
  auditMultiview,
  onOpenAssetLibrary,
}) => {
  const { token } = theme.useToken();
  const [cardModalKind, setCardModalKind] = useState<'color' | 'camera' | null>(
    null,
  );
  const [personaModalOpen, setPersonaModalOpen] = useState(false);
  const [poseViewMode, setPoseViewMode] = useState<
    'viewfinder' | 'recomposed' | 'zoomed_env'
  >(compactAudit ? 'zoomed_env' : 'viewfinder');
  const [localEnvMode, setLocalEnvMode] = useState<'multi_angle' | 'single'>(
    'multi_angle',
  );
  const effectiveEnvMode = controlledEnvMode ?? localEnvMode;
  const setEnvMode = (next: 'multi_angle' | 'single') => {
    setLocalEnvMode(next);
    onEnvModeChange?.(next);
  };

  const recipeQuery = useQuery<JdContentRecipeResponse | null>({
    queryKey: ['jd-graphic-content-recipe', contentId],
    queryFn: async () => {
      if (!contentId || contentId <= 0) return null;
      try {
        return await jdApi.getJdContentRecipe(contentId);
      } catch {
        return null;
      }
    },
    enabled: enabled && Boolean(contentId && contentId > 0),
    staleTime: 60_000,
    retry: false,
  });

  const shouldLoadPreview =
    enabled &&
    skuId > 0 &&
    orchestrateTriggered &&
    (!contentId || (recipeQuery.isFetched && !recipeQuery.data));

  const previewQuery = useQuery<JdPreviewPromptResponse>({
    queryKey: [
      'jd-graphic-preview-prompt',
      skuId,
      slotIndex,
      true,
      'grid',
      effectiveEnvMode,
      undefined,
    ],
    queryFn: () =>
      jdApi.previewJdSkuPrompt(skuId, {
        slotIndex,
        useVisualAssets: true,
        mode: 'grid',
        envMode: effectiveEnvMode,
      }),
    enabled: shouldLoadPreview,
    staleTime: 60_000,
  });

  const data: JdPreviewPromptResponse | undefined =
    recipeQuery.data || previewQuery.data;
  const isSavedRecipe = Boolean(recipeQuery.data);
  const isLoading =
    (Boolean(contentId) && recipeQuery.isLoading) ||
    (shouldLoadPreview && previewQuery.isLoading);
  const showPendingOrchestrate =
    !isLoading &&
    !data &&
    !orchestrateTriggered &&
    (!contentId || (recipeQuery.isFetched && !recipeQuery.data));

  const mmMeta = useMemo(() => extractMultimodalMeta(data), [data]);

  const onSkipStateChangeRef = useRef(onSkipStateChange);
  onSkipStateChangeRef.current = onSkipStateChange;

  useEffect(() => {
    onSkipStateChangeRef.current?.(mmMeta.skipped, mmMeta.skipReason);
  }, [skuId, slotIndex, mmMeta.skipped, mmMeta.skipReason]);

  const selectedAssets = data?.selected_assets || data?.selectedAssets;
  const envSheet = selectedAssets?.env_sheet || null;
  const personaCard = selectedAssets?.persona_card || null;
  const colorCard = selectedAssets?.color_card || null;
  const cameraCard =
    data?.camera_rule ||
    data?.cameraRule ||
    selectedAssets?.camera_rule ||
    selectedAssets?.camera_card ||
    null;
  const lightingRule =
    data?.lighting_rule ||
    data?.lightingRule ||
    selectedAssets?.lighting_rule ||
    null;
  const colorRule = data?.color_rule || data?.colorRule;
  const sampledColor = data?.sampled_color || data?.sampledColor;
  const lora = data?.recommended_lora || data?.recommendedLora;
  const productMode = (data?.productMode || data?.product_mode || '').trim();
  const bodyZone = (data?.body_zone || data?.bodyZone || '').trim();
  const isObjectMode = productMode === 'object' || bodyZone === 'object';
  const rawRouteMode = (
    data?.routeMode ||
    data?.route_mode ||
    data?.fusion_mode ||
    data?.fusionMode ||
    ''
  ).trim();
  const dataRec = (data || {}) as Record<string, unknown>;
  const recipeUidText =
    readStringField(dataRec, 'recipe_uid', 'recipeUid') ||
    readStringField(
      selectedAssets as Record<string, unknown> | null,
      'recipe_uid',
    );
  const recipeTitleText =
    readStringField(dataRec, 'recipe_title', 'recipeTitle') ||
    readStringField(
      selectedAssets as Record<string, unknown> | null,
      'recipe_title',
    );
  const recipeSensorPreset =
    readStringField(dataRec, 'sensor_preset', 'sensorPreset') ||
    readStringField(
      selectedAssets as Record<string, unknown> | null,
      'sensor_preset',
    );
  const recipeStyleCluster =
    readStringField(dataRec, 'style_cluster', 'styleCluster') ||
    readStringField(
      selectedAssets as Record<string, unknown> | null,
      'style_cluster',
    );
  const recipeToneKey =
    readStringField(dataRec, 'tone_key', 'toneKey') ||
    readStringField(
      selectedAssets as Record<string, unknown> | null,
      'tone_key',
    );
  const failoverFromModel = readStringField(
    dataRec,
    'failover_from_model',
    'failoverFromModel',
  );
  const actualImageModel = readStringField(dataRec, 'actual_image_model');
  const TONE_KEY_LABEL_MAP: Record<string, string> = {
    high_key_bright: '高调通透',
    punchy_flash: '夜景直闪',
    warm_earthy: '暖调实色',
    warm_vivid: '暖调实色',
    cool_crisp: '清冷高反差',
    cool_clean: '清冷高反差',
    neutral_daily: '自然中性',
    soft_overcast: '自然柔和',
  };
  const recipeToneLabel = TONE_KEY_LABEL_MAP[recipeToneKey] || recipeToneKey;
  const isRecipeGridMode =
    rawRouteMode.toLowerCase().includes('recipe-grid') ||
    Boolean(recipeUidText);
  const qaReportObj = (dataRec.qa_report || dataRec.qaReport) as
    | {
        verdict?: string;
        overall_score?: number;
        retried?: boolean;
        issues?: string[];
      }
    | undefined;
  const costBreakdownObj = (dataRec.cost_breakdown || dataRec.costBreakdown) as
    | {
        image_model?: string;
        total_cost_rmb?: number;
        cost_route_reason?: string;
      }
    | undefined;
  const routeBadgeMeta =
    !isLoading && !showPendingOrchestrate && !mmMeta.skipped && rawRouteMode
      ? getRouteBadgeMeta(rawRouteMode)
      : null;

  const shotsPlan = useMemo(() => extractNormalizedShotsPlan(data), [data]);
  const sceneQuad = useMemo(
    () => extractSceneGroupQuad(data, shotsPlan),
    [data, shotsPlan],
  );

  const colorSwatches = useMemo(
    () => extractNormalizedColorSwatches(colorRule, bodyZone, isObjectMode),
    [colorRule, bodyZone, isObjectMode],
  );

  const recipeAssetVersion: string | number =
    data?.snapshotUpdatedAt ||
    data?.snapshot_updated_at ||
    data?.created_at ||
    data?.createdAt ||
    'v2';

  const rawPersonaUrl = readStringField(
    personaCard as Record<string, unknown> | null,
    'fileUrl',
    'file_url',
  );
  const personaUrl = appendVisualAssetVersion(
    rawPersonaUrl,
    resolveCardUpdatedToken(personaCard, recipeAssetVersion),
  );
  const personaTitle =
    readStringField(
      personaCard as Record<string, unknown> | null,
      'title',
      'id',
    ) || '虚拟素人骨相';
  const personaGender = formatGenderLabel(
    readStringField(personaCard as Record<string, unknown> | null, 'gender'),
  );
  const personaAge = formatAgeGroupLabel(
    readStringField(
      personaCard as Record<string, unknown> | null,
      'age_group',
      'ageGroup',
    ) ||
      data?.target_age_group ||
      data?.targetAgeGroup,
    readStringField(personaCard as Record<string, unknown> | null, 'age'),
  );
  const personaHair = readStringField(
    personaCard as Record<string, unknown> | null,
    'hair',
  );
  const personaFaceBone = readStringField(
    personaCard as Record<string, unknown> | null,
    'face_bone',
    'faceBone',
  );
  const personaSkinTexture = readStringField(
    personaCard as Record<string, unknown> | null,
    'skin_texture',
    'skinTexture',
  );
  const personaVibeKeywords =
    (personaCard as Record<string, unknown> | null)?.vibe_keywords ??
    (personaCard as Record<string, unknown> | null)?.vibeKeywords;
  const personaPromptOnly = Boolean(
    (personaCard as Record<string, unknown> | null)?.prompt_only ??
      (personaCard as Record<string, unknown> | null)?.promptOnly ??
      !rawPersonaUrl,
  );
  const personaExprRule = readStringField(
    personaCard as Record<string, unknown> | null,
    'expression_management',
    'expression',
  );
  const personaMicroAction = readStringField(
    personaCard as Record<string, unknown> | null,
    'micro_action_rules',
  );
  const personaMultiviewPromptCn = readStringField(
    personaCard as Record<string, unknown> | null,
    'multiview_prompt_cn',
    'multiviewPromptCn',
  );
  const personaMultiviewPromptFile = readStringField(
    personaCard as Record<string, unknown> | null,
    'multiview_prompt_file',
    'multiviewPromptFile',
  );
  const personaDistilledAppearance = readStringField(
    personaCard as Record<string, unknown> | null,
    'distilled_appearance_cn',
    'distilledAppearanceCn',
  );

  const envDisplayTitle =
    cleanSceneDisplayTitle(envSheet?.title) ||
    cleanSceneDisplayTitle(sceneQuad[0]?.envTitle) ||
    formatSceneTypeLabel(envSheet?.scene_type) ||
    cleanSceneDisplayTitle(envSheet?.catL3 || envSheet?.cate3 || '') ||
    '';

  const rawColorCardUrl = readStringField(
    colorCard as Record<string, unknown> | null,
    'fileUrl',
    'file_url',
  );
  const colorCardUrl = appendVisualAssetVersion(
    rawColorCardUrl,
    resolveCardUpdatedToken(colorCard, recipeAssetVersion),
  );
  const colorCardTitle =
    readStringField(
      colorCard as Record<string, unknown> | null,
      'title',
      'label',
    ) ||
    colorRule?.title ||
    colorRule?.label ||
    '部位自适应配色卡';

  const cameraDevice = [
    readStringField(
      cameraCard as Record<string, unknown> | null,
      'device',
      'title',
    ),
    readStringField(
      cameraCard as Record<string, unknown> | null,
      'focal_length',
    ),
  ]
    .filter(Boolean)
    .join(' · ');
  const cameraDof = [
    readStringField(cameraCard as Record<string, unknown> | null, 'aperture'),
    readStringField(cameraCard as Record<string, unknown> | null, 'dof'),
  ]
    .filter(Boolean)
    .join(' · ');
  const cameraRuleText = readStringField(
    cameraCard as Record<string, unknown> | null,
    'rule_text',
    'color_rule',
  );
  const lightingTitle =
    readStringField(lightingRule as Record<string, unknown> | null, 'title') ||
    formatLightingTagLabel(
      readStringField(
        lightingRule as Record<string, unknown> | null,
        'lighting_tag',
        'lightingTag',
      ),
    );
  const lightingDetail =
    [
      readStringField(
        lightingRule as Record<string, unknown> | null,
        'light',
        'rule_text',
      ),
      readStringField(
        lightingRule as Record<string, unknown> | null,
        'color_temp',
        'colorTemp',
      ),
      readStringField(lightingRule as Record<string, unknown> | null, 'mood'),
    ]
      .filter(Boolean)
      .join(' · ') ||
    readStringField(cameraCard as Record<string, unknown> | null, 'light');

  const rawScenePreviewUrls = useMemo(
    () =>
      sceneQuad
        .map((item) => {
          const url = item.rawEnvUrl || item.envUrl;
          return url
            ? buildJdImageUrl(appendVisualAssetVersion(url, recipeAssetVersion))
            : '';
        })
        .filter(Boolean),
    [sceneQuad, recipeAssetVersion],
  );

  const rawPosePreviewUrls = useMemo(
    () =>
      shotsPlan
        .slice(0, 4)
        .map((s) =>
          s.poseUrl
            ? buildJdImageUrl(
                appendVisualAssetVersion(s.poseUrl, recipeAssetVersion),
              )
            : '',
        )
        .filter(Boolean),
    [shotsPlan, recipeAssetVersion],
  );

  const hasViewfinderAssets = useMemo(
    () => shotsPlan.some((s) => Boolean(s.viewfinderUrl)),
    [shotsPlan],
  );
  const hasRecomposedOrZoomedAssets = shotsPlan.some((s) =>
    Boolean(s.recomposedPoseUrl || s.zoomedEnvUrl),
  );

  const hasZoomedOrEnvAssets = shotsPlan.some((s) =>
    Boolean(s.zoomedEnvUrl || s.envUrl),
  );

  const effectivePoseViewMode: 'viewfinder' | 'recomposed' | 'zoomed_env' =
    !hasViewfinderAssets && poseViewMode === 'viewfinder'
      ? 'recomposed'
      : !hasZoomedOrEnvAssets && poseViewMode === 'zoomed_env'
        ? 'recomposed'
        : poseViewMode;

  const rawPersonaAnchorUrl = (
    data?.persona_anchor_url ||
    data?.personaAnchorUrl ||
    ''
  ).trim();
  const compactPersonaImageUrl = isObjectMode
    ? ''
    : rawPersonaAnchorUrl
      ? appendVisualAssetVersion(rawPersonaAnchorUrl, recipeAssetVersion)
      : personaUrl &&
          !personaPromptOnly &&
          !readStringField(
            personaCard as Record<string, unknown> | null,
            'id',
            'asset_uid',
          ).includes('PERSONA-DYN-')
        ? personaUrl
        : '';

  const cameraPlanRawUrls = useMemo(
    () =>
      shotsPlan
        .slice(0, 4)
        .map((s) => {
          const targetUrl =
            effectivePoseViewMode === 'viewfinder'
              ? s.viewfinderUrl || s.recomposedPoseUrl || s.poseUrl
              : effectivePoseViewMode === 'recomposed'
                ? s.recomposedPoseUrl || s.poseUrl
                : s.zoomedEnvUrl || s.envUrl;
          return targetUrl
            ? appendVisualAssetVersion(targetUrl, recipeAssetVersion)
            : '';
        })
        .filter(Boolean),
    [shotsPlan, recipeAssetVersion, effectivePoseViewMode],
  );

  const showCompactMultiviewSection = Boolean(
    auditMultiview?.url || compactPersonaImageUrl,
  );

  const renderNoPosePlaceholder = (shotScale: string, compact: boolean) => {
    const meta = getNoPosePlaceholderMeta(shotScale);
    return (
      <Flex
        vertical
        align="center"
        justify="center"
        gap={compact ? 3 : 5}
        style={{
          width: '100%',
          height: '100%',
          padding: compact ? '6px 4px' : '10px 6px',
          textAlign: 'center',
          boxSizing: 'border-box',
          background: meta.isDetail
            ? 'linear-gradient(180deg, rgba(240, 249, 255, 0.72) 0%, rgba(248, 250, 252, 0.92) 100%)'
            : 'linear-gradient(180deg, rgba(248, 250, 252, 0.96) 0%, rgba(241, 245, 249, 0.78) 100%)',
        }}
      >
        <div
          style={{
            width: compact ? 22 : 26,
            height: compact ? 22 : 26,
            borderRadius: 999,
            border: `1px dashed ${token.colorBorder}`,
            background: token.colorBgContainer,
            color: token.colorTextSecondary,
            display: 'inline-flex',
            alignItems: 'center',
            justifyContent: 'center',
            fontSize: compact ? 11 : 13,
            flexShrink: 0,
          }}
        >
          <CameraOutlined />
        </div>
        <span
          style={{
            fontSize: compact ? 11 : 12,
            fontWeight: 600,
            lineHeight: 1.25,
            color: token.colorText,
          }}
        >
          {meta.title}
        </span>
        <span
          style={{
            fontSize: compact ? 10 : 10.5,
            lineHeight: 1.25,
            color: token.colorTextTertiary,
          }}
        >
          {meta.subtitle}
        </span>
      </Flex>
    );
  };

  return (
    <>
      <div
        style={{
          borderRadius: 10,
          padding: compactAudit
            ? '10px 12px'
            : embedded
              ? '10px 12px'
              : '12px 14px',
          border: `1px solid ${token.colorBorderSecondary}`,
          background: token.colorBgContainer,
        }}
      >
        {compactAudit ? (
          <Flex vertical gap={10}>
            {showCompactMultiviewSection && (
              <div
                style={{
                  paddingBottom: 10,
                  borderBottom: `1px solid ${token.colorSplit}`,
                }}
              >
                <Flex
                  justify="space-between"
                  align="center"
                  wrap="wrap"
                  gap={6}
                  style={{ marginBottom: 8 }}
                >
                  <Space size={6} align="center">
                    <Text
                      strong
                      style={{ fontSize: 13, color: token.colorText }}
                    >
                      生成多视图
                    </Text>
                    {auditMultiview?.url && (
                      <Tag
                        color={auditMultiview.hasBack ? 'blue' : 'gold'}
                        style={{ margin: 0, fontSize: 11 }}
                      >
                        {auditMultiview.hasBack
                          ? '正/背已实证'
                          : '仅正面·禁背面'}
                      </Tag>
                    )}
                  </Space>
                  {!isObjectMode && !showPendingOrchestrate && (
                    <Button
                      size="small"
                      type="link"
                      icon={<UserOutlined />}
                      style={{ padding: 0, height: 'auto', fontSize: 11.5 }}
                      onClick={() => setPersonaModalOpen(true)}
                    >
                      {personaGender || '素人档案'}
                    </Button>
                  )}
                </Flex>

                <div
                  style={{
                    display: 'grid',
                    gridTemplateColumns: 'repeat(2, minmax(0, 1fr))',
                    gap: 8,
                  }}
                >
                  {auditMultiview?.url && (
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
                        src={buildJdThumbImageUrl(auditMultiview.url)}
                        preview={{ src: buildJdImageUrl(auditMultiview.url) }}
                        alt="生成多视图"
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
                  )}
                  {compactPersonaImageUrl && (
                    <div
                      style={{
                        position: 'relative',
                        aspectRatio: '16 / 9',
                        borderRadius: 8,
                        overflow: 'hidden',
                        border: `1px solid ${token.colorBorderSecondary}`,
                        background: '#ffffff',
                      }}
                    >
                      <Image
                        src={buildJdThumbImageUrl(compactPersonaImageUrl)}
                        preview={{
                          src: buildJdImageUrl(compactPersonaImageUrl),
                        }}
                        alt="素人锁脸参考"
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
                          top: 4,
                          left: 4,
                          padding: '1px 5px',
                          borderRadius: 4,
                          background: 'rgba(15, 23, 42, 0.68)',
                          color: '#ffffff',
                          fontSize: 10,
                          lineHeight: '14px',
                          pointerEvents: 'none',
                        }}
                      >
                        人设
                      </span>
                    </div>
                  )}
                </div>
              </div>
            )}

            <div>
              <Flex
                justify="space-between"
                align="center"
                wrap="wrap"
                gap={6}
                style={{ marginBottom: 8 }}
              >
                <Space size={6} align="center" wrap>
                  <Text strong style={{ fontSize: 13, color: token.colorText }}>
                    生成参考配方
                  </Text>
                  {routeBadgeMeta && (
                    <Tag
                      color={routeBadgeMeta.color}
                      style={{ margin: 0, fontSize: 11, lineHeight: '18px' }}
                    >
                      {routeBadgeMeta.label}
                    </Tag>
                  )}
                  {recipeUidText && (
                    <Tooltip
                      title={[
                        recipeTitleText && `剧本：${recipeTitleText}`,
                        `编号：${recipeUidText}`,
                        recipeStyleCluster && `风格：${recipeStyleCluster}`,
                        recipeSensorPreset && `传感器：${recipeSensorPreset}`,
                      ]
                        .filter(Boolean)
                        .join(' · ')}
                    >
                      <Tag
                        color="purple"
                        style={{ margin: 0, fontSize: 11, lineHeight: '18px' }}
                      >
                        剧本 {recipeTitleText || recipeUidText}
                      </Tag>
                    </Tooltip>
                  )}
                  {recipeSensorPreset && (
                    <Tag
                      color="cyan"
                      style={{ margin: 0, fontSize: 11, lineHeight: '18px' }}
                    >
                      微柔化:{recipeSensorPreset}
                    </Tag>
                  )}
                  {recipeToneLabel && (
                    <Tag
                      color="geekblue"
                      style={{ margin: 0, fontSize: 11, lineHeight: '18px' }}
                    >
                      影调:{recipeToneLabel}
                    </Tag>
                  )}
                  {failoverFromModel && (
                    <Tooltip
                      title={`主力模型 ${failoverFromModel} 上游异常，已自动三级容灾切换至 ${actualImageModel || costBreakdownObj?.image_model || '备选模型'}`}
                    >
                      <Tag
                        color="gold"
                        style={{ margin: 0, fontSize: 11, lineHeight: '18px' }}
                      >
                        容灾切流:
                        {actualImageModel ||
                          costBreakdownObj?.image_model ||
                          '备选'}
                      </Tag>
                    </Tooltip>
                  )}
                  {qaReportObj?.verdict &&
                    qaReportObj.verdict !== 'SKIPPED' && (
                      <Tooltip
                        title={
                          qaReportObj.issues?.length
                            ? `问题：${qaReportObj.issues.join('；')}`
                            : `甲方7项综合分：${qaReportObj.overall_score ?? '-'}`
                        }
                      >
                        <Tag
                          color={
                            qaReportObj.verdict === 'PASS'
                              ? 'success'
                              : qaReportObj.verdict === 'WARN'
                                ? 'warning'
                                : 'error'
                          }
                          style={{
                            margin: 0,
                            fontSize: 11,
                            lineHeight: '18px',
                          }}
                        >
                          终检 {qaReportObj.verdict}
                          {qaReportObj.overall_score
                            ? ` ${qaReportObj.overall_score}分`
                            : ''}
                          {qaReportObj.retried ? ' (已重抽)' : ''}
                        </Tag>
                      </Tooltip>
                    )}
                  {typeof costBreakdownObj?.total_cost_rmb === 'number' &&
                    costBreakdownObj.total_cost_rmb > 0 && (
                      <Tooltip
                        title={
                          costBreakdownObj.cost_route_reason ||
                          `模型：${costBreakdownObj.image_model || '-'}`
                        }
                      >
                        <Tag
                          color="green"
                          style={{
                            margin: 0,
                            fontSize: 11,
                            lineHeight: '18px',
                          }}
                        >
                          ¥{costBreakdownObj.total_cost_rmb.toFixed(2)}/篇
                        </Tag>
                      </Tooltip>
                    )}
                  {!showCompactMultiviewSection &&
                    !isObjectMode &&
                    !showPendingOrchestrate && (
                      <Button
                        size="small"
                        type="link"
                        icon={<UserOutlined />}
                        style={{ padding: 0, height: 'auto', fontSize: 11.5 }}
                        onClick={() => setPersonaModalOpen(true)}
                      >
                        {personaGender || '素人档案'}
                      </Button>
                    )}
                </Space>

                {!isLoading &&
                  !showPendingOrchestrate &&
                  !mmMeta.skipped &&
                  !isRecipeGridMode &&
                  (hasViewfinderAssets ||
                    hasRecomposedOrZoomedAssets ||
                    rawPosePreviewUrls.length > 0 ||
                    rawScenePreviewUrls.length > 0) && (
                    <Segmented
                      size="small"
                      value={effectivePoseViewMode}
                      onChange={(v) =>
                        setPoseViewMode(
                          v as 'viewfinder' | 'recomposed' | 'zoomed_env',
                        )
                      }
                      options={
                        hasViewfinderAssets
                          ? [
                              { label: '场景空镜', value: 'zoomed_env' },
                              { label: '动作线稿', value: 'recomposed' },
                              { label: '相机取景', value: 'viewfinder' },
                            ]
                          : [
                              { label: '场景空镜', value: 'zoomed_env' },
                              { label: '动作线稿', value: 'recomposed' },
                            ]
                      }
                    />
                  )}
              </Flex>

              {isLoading ? (
                <Skeleton active paragraph={{ rows: 2 }} title={false} />
              ) : showPendingOrchestrate ? (
                <div
                  style={{
                    padding: '12px 10px',
                    borderRadius: 8,
                    border: `1px dashed ${token.colorBorder}`,
                    background: token.colorFillQuaternary,
                    textAlign: 'center',
                    fontSize: 12,
                    color: token.colorTextTertiary,
                  }}
                >
                  待执行 Prompt 编排
                </div>
              ) : mmMeta.skipped ? (
                <Alert
                  type="warning"
                  showIcon
                  title="已跳过（缺匹配摄影剧本）"
                  description={
                    <Text style={{ fontSize: 11.5 }}>
                      {mmMeta.skipReason || '当前商品场景未匹配摄影剧本'}
                    </Text>
                  }
                />
              ) : isRecipeGridMode && shotsPlan.length > 0 ? (
                <div
                  style={{
                    display: 'grid',
                    gridTemplateColumns: 'repeat(2, minmax(0, 1fr))',
                    gap: 6,
                  }}
                >
                  {shotsPlan.slice(0, 4).map((shot) => {
                    const summary =
                      shot.actionAndHands ||
                      shot.compositionRule ||
                      shot.headAndGaze ||
                      shot.prompt?.slice(0, 42) ||
                      '自然实拍分镜';
                    return (
                      <Tooltip
                        key={`recipe-shot-${shot.shotIndex}`}
                        title={shot.prompt || summary}
                      >
                        <div
                          style={{
                            padding: '6px 8px',
                            borderRadius: 8,
                            border: `1px solid ${token.colorBorderSecondary}`,
                            background: token.colorFillQuaternary,
                            display: 'flex',
                            flexDirection: 'column',
                            gap: 3,
                          }}
                        >
                          <Flex justify="space-between" align="center" gap={4}>
                            <Tag
                              color="magenta"
                              style={{ margin: 0, fontSize: 10.5 }}
                            >
                              格{shot.shotIndex} ·{' '}
                              {shot.shotLabel || shot.shotScaleLabel || '分镜'}
                            </Tag>
                            {shot.zoomFactor && (
                              <Text type="secondary" style={{ fontSize: 10.5 }}>
                                {shot.zoomFactor}
                              </Text>
                            )}
                          </Flex>
                          <Text
                            type="secondary"
                            ellipsis
                            style={{ fontSize: 11 }}
                          >
                            {summary}
                          </Text>
                        </div>
                      </Tooltip>
                    );
                  })}
                </div>
              ) : shotsPlan.length > 0 ? (
                <JdImagePreviewGroup rawUrls={cameraPlanRawUrls}>
                  <div
                    style={{
                      display: 'grid',
                      gridTemplateColumns: 'repeat(4, minmax(0, 1fr))',
                      gap: 6,
                    }}
                  >
                    {shotsPlan.slice(0, 4).map((shot) => {
                      const rawCardPlanUrl =
                        effectivePoseViewMode === 'viewfinder'
                          ? shot.viewfinderUrl ||
                            shot.recomposedPoseUrl ||
                            shot.poseUrl
                          : effectivePoseViewMode === 'recomposed'
                            ? shot.recomposedPoseUrl || shot.poseUrl
                            : shot.zoomedEnvUrl || shot.envUrl;
                      return (
                        <div
                          key={`shot-plan-${shot.shotIndex}-${shot.poseUid || 'empty'}`}
                          style={{
                            position: 'relative',
                            aspectRatio: '768 / 1336',
                            borderRadius: 8,
                            overflow: 'hidden',
                            border: `1px solid ${token.colorBorderSecondary}`,
                            display: 'flex',
                            flexDirection: 'column',
                            background:
                              effectivePoseViewMode === 'viewfinder'
                                ? '#000000'
                                : token.colorFillQuaternary,
                          }}
                        >
                          {effectivePoseViewMode === 'viewfinder' ? (
                            rawCardPlanUrl ? (
                              <JdGridPreviewImage
                                rawUrl={appendVisualAssetVersion(
                                  rawCardPlanUrl,
                                  recipeAssetVersion,
                                )}
                                priority="low"
                                alt={`参考图-${shot.shotIndex}`}
                                width="100%"
                                height="100%"
                                style={{
                                  objectFit: 'cover',
                                  objectPosition: 'center 63.41%',
                                  background: '#000000',
                                }}
                              />
                            ) : (
                              <Flex
                                align="center"
                                justify="center"
                                style={{
                                  width: '100%',
                                  height: '100%',
                                  color: token.colorTextTertiary,
                                  fontSize: 14,
                                }}
                              >
                                <PictureOutlined />
                              </Flex>
                            )
                          ) : (
                            <>
                              <div
                                style={{
                                  width: '100%',
                                  aspectRatio: '3 / 4',
                                  flexShrink: 0,
                                  overflow: 'hidden',
                                  background:
                                    effectivePoseViewMode === 'recomposed' &&
                                    !rawCardPlanUrl
                                      ? token.colorFillQuaternary
                                      : '#ffffff',
                                }}
                              >
                                {rawCardPlanUrl ? (
                                  <JdGridPreviewImage
                                    rawUrl={appendVisualAssetVersion(
                                      rawCardPlanUrl,
                                      recipeAssetVersion,
                                    )}
                                    priority="low"
                                    alt={`参考图-${shot.shotIndex}`}
                                    width="100%"
                                    height="100%"
                                    style={{
                                      objectFit:
                                        effectivePoseViewMode === 'zoomed_env'
                                          ? 'cover'
                                          : 'contain',
                                      background: '#ffffff',
                                      filter:
                                        effectivePoseViewMode === 'recomposed'
                                          ? 'contrast(1.25)'
                                          : undefined,
                                    }}
                                  />
                                ) : effectivePoseViewMode === 'recomposed' ? (
                                  renderNoPosePlaceholder(shot.shotScale, true)
                                ) : (
                                  <Flex
                                    align="center"
                                    justify="center"
                                    style={{
                                      width: '100%',
                                      height: '100%',
                                      color: token.colorTextTertiary,
                                      fontSize: 14,
                                    }}
                                  >
                                    <PictureOutlined />
                                  </Flex>
                                )}
                              </div>
                              <div
                                style={{
                                  flex: 1,
                                  minHeight: 0,
                                  padding: '0 4px',
                                  display: 'flex',
                                  alignItems: 'center',
                                  justifyContent: 'center',
                                  background: token.colorFillQuaternary,
                                  borderTop: `1px solid ${token.colorBorderSecondary}`,
                                }}
                              >
                                <span
                                  style={{
                                    fontSize: 10.5,
                                    fontWeight: 500,
                                    color: token.colorTextSecondary,
                                    whiteSpace: 'nowrap',
                                    overflow: 'hidden',
                                    textOverflow: 'ellipsis',
                                    maxWidth: '100%',
                                  }}
                                >
                                  {[
                                    shot.zoomFactor,
                                    shot.shotScaleLabel ||
                                      shot.focalEquiv?.split(' ')[0],
                                  ]
                                    .filter(Boolean)
                                    .join(' · ') || `镜头 ${shot.shotIndex}`}
                                </span>
                              </div>
                            </>
                          )}
                          <span
                            style={{
                              position: 'absolute',
                              top: 4,
                              left: 4,
                              width: 18,
                              height: 18,
                              borderRadius: 999,
                              background: 'rgba(15, 23, 42, 0.68)',
                              color: '#ffffff',
                              fontSize: 11,
                              fontWeight: 600,
                              display: 'inline-flex',
                              alignItems: 'center',
                              justifyContent: 'center',
                              pointerEvents: 'none',
                            }}
                          >
                            {shot.shotIndex}
                          </span>
                        </div>
                      );
                    })}
                  </div>
                </JdImagePreviewGroup>
              ) : null}
            </div>
          </Flex>
        ) : (
          <>
            {/* 顶栏 */}
            <Flex
              justify="space-between"
              align="center"
              wrap="wrap"
              gap={6}
              style={{ marginBottom: 10 }}
            >
              <Space size={6} wrap align="center">
                <Text
                  strong
                  style={{
                    fontSize: embedded ? 13 : 13.5,
                    color: token.colorText,
                  }}
                >
                  生成参考资产配方
                </Text>
                {routeBadgeMeta && (
                  <Tag
                    color={routeBadgeMeta.color}
                    style={{ margin: 0, fontSize: 11, lineHeight: '18px' }}
                  >
                    {routeBadgeMeta.label}
                  </Tag>
                )}
              </Space>

              <Space size={6} wrap>
                {!readonly && !isSavedRecipe && !isRecipeGridMode && (
                  <Segmented
                    size="small"
                    value={effectiveEnvMode}
                    onChange={(v) =>
                      setEnvMode(v === 'single' ? 'single' : 'multi_angle')
                    }
                    options={[
                      { label: '多视角轮换', value: 'multi_angle' },
                      { label: '单张固定', value: 'single' },
                    ]}
                  />
                )}
                {!readonly && !isSavedRecipe && orchestrateTriggered && (
                  <Button
                    size="small"
                    type="text"
                    icon={<ReloadOutlined />}
                    loading={Boolean(previewQuery.isFetching)}
                    onClick={() => void previewQuery.refetch?.()}
                    style={{
                      paddingInline: 6,
                      fontSize: 12,
                      color: token.colorTextSecondary,
                    }}
                  >
                    {isRecipeGridMode ? '重抽剧本' : '重新匹配'}
                  </Button>
                )}
                {!readonly && (
                  <Button
                    size="small"
                    type="text"
                    icon={<FolderOpenOutlined />}
                    onClick={() =>
                      onOpenAssetLibrary(
                        isRecipeGridMode ? 'scene_recipe' : 'ALL',
                      )
                    }
                    style={{
                      paddingInline: 6,
                      fontSize: 12,
                      color: token.colorTextSecondary,
                    }}
                  >
                    {isRecipeGridMode ? '剧本库' : '资产库'}
                  </Button>
                )}
              </Space>
            </Flex>

            {isLoading ? (
              <Skeleton active paragraph={{ rows: 4 }} title={false} />
            ) : showPendingOrchestrate ? (
              <Flex
                vertical
                align="center"
                justify="center"
                gap={10}
                style={{
                  padding: '20px 16px',
                  borderRadius: 8,
                  border: `1px dashed ${token.colorBorder}`,
                  background: token.colorFillQuaternary,
                  textAlign: 'center',
                }}
              >
                <Text strong style={{ fontSize: 13, color: token.colorText }}>
                  待执行 Prompt 编排
                </Text>
                <Text
                  type="secondary"
                  style={{ fontSize: 12, lineHeight: 1.6, maxWidth: 440 }}
                >
                  编排时将根据商品类目、版型与多视图特征自动匹配反商业化摄影剧本（scene_recipe），锁定唯一
                  16:9 商品多视图锚点 + 原片 ColorDNA 影调 + 2×2 四宫格连贯分镜
                </Text>
                {!readonly && (
                  <Button
                    type="primary"
                    size="small"
                    icon={<ExperimentOutlined />}
                    onClick={() => onTriggerOrchestrate?.()}
                  >
                    按商品执行 Prompt 编排
                  </Button>
                )}
              </Flex>
            ) : mmMeta.skipped ? (
              <Alert
                type="warning"
                showIcon
                title={
                  mmMeta.skipReason?.includes('资产库为空') ||
                  mmMeta.skipReason?.includes('剧本库为空')
                    ? '摄影剧本库为空（已拦截盲目生图）'
                    : '已智能跳过：缺匹配摄影剧本（已拦截盲目生图）'
                }
                description={
                  <Flex vertical gap={6} style={{ marginTop: 4 }}>
                    <Text style={{ fontSize: 12 }}>
                      {mmMeta.skipReason ||
                        '当前商品与现有摄影剧本库标签/环境不匹配，已自动跳过以防穿帮与无效消耗。'}
                    </Text>
                    {mmMeta.productVisualFacts && (
                      <Text type="secondary" style={{ fontSize: 11.5 }}>
                        商品实看：{mmMeta.productVisualFacts}
                      </Text>
                    )}
                    {mmMeta.envVisualFacts && (
                      <Text type="secondary" style={{ fontSize: 11.5 }}>
                        场景核验：{mmMeta.envVisualFacts}
                      </Text>
                    )}
                    {!readonly && (
                      <div>
                        <Button
                          size="small"
                          type="primary"
                          ghost
                          icon={<FolderOpenOutlined />}
                          onClick={() => onOpenAssetLibrary('scene_recipe')}
                        >
                          打开摄影剧本库同步剧本
                        </Button>
                      </div>
                    )}
                  </Flex>
                }
              />
            ) : isRecipeGridMode ? (
              <Flex vertical gap={10}>
                <div
                  style={{
                    borderRadius: 8,
                    padding: '9px 11px',
                    border: `1px solid ${token.colorBorderSecondary}`,
                    background: token.colorFillQuaternary,
                    display: 'flex',
                    flexDirection: 'column',
                    gap: 6,
                  }}
                >
                  <Flex
                    justify="space-between"
                    align="center"
                    wrap="wrap"
                    gap={6}
                  >
                    <Space size={6} wrap>
                      <FileTextOutlined style={{ color: token.colorPrimary }} />
                      <Text strong style={{ fontSize: 12.5 }}>
                        {recipeTitleText ||
                          recipeUidText ||
                          '摄影剧本四宫格直出'}
                      </Text>
                      {recipeStyleCluster && (
                        <Tag color="purple" style={{ margin: 0, fontSize: 11 }}>
                          {recipeStyleCluster}
                        </Tag>
                      )}
                      {recipeToneLabel && (
                        <Tag
                          color="geekblue"
                          style={{ margin: 0, fontSize: 11 }}
                        >
                          影调:{recipeToneLabel}
                        </Tag>
                      )}
                      {recipeSensorPreset && (
                        <Tag color="cyan" style={{ margin: 0, fontSize: 11 }}>
                          微柔化:{recipeSensorPreset}
                        </Tag>
                      )}
                    </Space>
                    <Tag color="green" style={{ margin: 0, fontSize: 11 }}>
                      严格仅传 @图1 商品多视图（0原图）
                    </Tag>
                  </Flex>
                  {mmMeta.productVisualFacts && (
                    <Text type="secondary" style={{ fontSize: 11.5 }}>
                      商品多视图锚点：{mmMeta.productVisualFacts}
                    </Text>
                  )}
                </div>

                {shotsPlan.length > 0 && (
                  <div
                    style={{
                      display: 'grid',
                      gridTemplateColumns: 'repeat(2, minmax(0, 1fr))',
                      gap: 8,
                    }}
                  >
                    {shotsPlan.slice(0, 4).map((shot) => {
                      const summary =
                        shot.actionAndHands ||
                        shot.compositionRule ||
                        shot.headAndGaze ||
                        shot.prompt?.slice(0, 68) ||
                        '自然语言实拍分镜动作描述';
                      return (
                        <Tooltip
                          key={`rg-shot-${shot.shotIndex}`}
                          title={shot.prompt || summary}
                        >
                          <div
                            style={{
                              borderRadius: 8,
                              padding: '8px 10px',
                              border: `1px solid ${token.colorBorderSecondary}`,
                              background: token.colorBgContainer,
                              display: 'flex',
                              flexDirection: 'column',
                              gap: 4,
                            }}
                          >
                            <Flex
                              justify="space-between"
                              align="center"
                              gap={6}
                            >
                              <Space size={5}>
                                <Tag
                                  color="magenta"
                                  style={{ margin: 0, fontSize: 11 }}
                                >
                                  格 {shot.shotIndex}
                                </Tag>
                                <Text strong style={{ fontSize: 12 }}>
                                  {shot.shotLabel ||
                                    shot.shotScaleLabel ||
                                    '分镜'}
                                </Text>
                              </Space>
                              {shot.zoomFactor && (
                                <Tag style={{ margin: 0, fontSize: 10.5 }}>
                                  {shot.zoomFactor}
                                </Tag>
                              )}
                            </Flex>
                            <Text
                              type="secondary"
                              style={{
                                fontSize: 11.5,
                                lineHeight: 1.5,
                                display: '-webkit-box',
                                WebkitLineClamp: 2,
                                WebkitBoxOrient: 'vertical',
                                overflow: 'hidden',
                              }}
                            >
                              {summary}
                            </Text>
                          </div>
                        </Tooltip>
                      );
                    })}
                  </div>
                )}
              </Flex>
            ) : (
              <Flex vertical gap={10}>
                {/* ② 出镜素人骨相与神态档案 */}
                {isObjectMode ? (
                  <div
                    style={{
                      borderRadius: 8,
                      padding: '7px 10px',
                      border: `1px solid ${token.colorBorderSecondary}`,
                      background: token.colorFillQuaternary,
                    }}
                  >
                    <Flex justify="space-between" align="center" gap={8}>
                      <Space size={5}>
                        <UserOutlined
                          style={{
                            fontSize: 12,
                            color: token.colorTextTertiary,
                          }}
                        />
                        <Text strong style={{ fontSize: 12 }}>
                          ② 出镜素人骨相与神态档案
                        </Text>
                      </Space>
                      <Text type="secondary" style={{ fontSize: 11.5 }}>
                        器物模式 · 免人物出镜
                      </Text>
                    </Flex>
                  </div>
                ) : (
                  <div
                    style={{
                      borderRadius: 8,
                      padding: 8,
                      border: `1px solid ${token.colorBorderSecondary}`,
                      background: token.colorFillQuaternary,
                      display: 'flex',
                      flexDirection: 'column',
                      gap: 6,
                      minWidth: 0,
                    }}
                  >
                    <Flex
                      justify="space-between"
                      align="center"
                      gap={6}
                      wrap="wrap"
                    >
                      <Space size={6}>
                        <UserOutlined
                          style={{ fontSize: 12, color: token.colorPrimary }}
                        />
                        <Text strong style={{ fontSize: 12 }}>
                          ② 出镜素人骨相与神态档案
                        </Text>
                      </Space>
                      <Button
                        size="small"
                        type="link"
                        icon={<FileTextOutlined />}
                        style={{ padding: 0, height: 'auto', fontSize: 11 }}
                        onClick={() => setPersonaModalOpen(true)}
                      >
                        素人骨相档案
                      </Button>
                    </Flex>

                    <Flex gap={10} align="center" style={{ minWidth: 0 }}>
                      {personaUrl &&
                        !(personaCard as Record<string, unknown> | null)
                          ?.prompt_only &&
                        !readStringField(
                          personaCard as Record<string, unknown> | null,
                          'id',
                          'asset_uid',
                        ).includes('PERSONA-DYN-') && (
                          <div
                            style={{
                              width: 148,
                              flexShrink: 0,
                              aspectRatio: '16 / 9',
                              borderRadius: 6,
                              overflow: 'hidden',
                              border: `1px solid ${token.colorBorderSecondary}`,
                              background: '#ffffff',
                            }}
                          >
                            <Image
                              src={buildJdThumbImageUrl(personaUrl)}
                              preview={{ src: buildJdImageUrl(personaUrl) }}
                              fallback={JD_IMAGE_FALLBACK_DATA_URI}
                              alt={personaTitle}
                              width="100%"
                              height="100%"
                              style={{
                                objectFit: 'contain',
                                display: 'block',
                                background: '#ffffff',
                              }}
                            />
                          </div>
                        )}
                      <Flex vertical gap={4} style={{ minWidth: 0, flex: 1 }}>
                        <Flex align="center" gap={6} wrap="wrap">
                          <Tooltip title={personaTitle}>
                            <Text
                              strong
                              ellipsis
                              style={{ fontSize: 12, color: token.colorText }}
                            >
                              {personaTitle}
                            </Text>
                          </Tooltip>
                          <Tag
                            color="green"
                            style={{ margin: 0, fontSize: 10.5 }}
                          >
                            半身高清定妆 → 跨镜锁同人同光
                          </Tag>
                        </Flex>
                        <Space size={4} wrap>
                          {personaGender && (
                            <Tag
                              color="blue"
                              style={{ margin: 0, fontSize: 10.5 }}
                            >
                              {personaGender}
                            </Tag>
                          )}
                          {personaAge && (
                            <Tag
                              color="cyan"
                              style={{ margin: 0, fontSize: 10.5 }}
                            >
                              {personaAge}
                            </Tag>
                          )}
                        </Space>
                        {personaDistilledAppearance || personaExprRule ? (
                          <Tooltip
                            title={
                              <div>
                                {personaDistilledAppearance && (
                                  <div>骨相：{personaDistilledAppearance}</div>
                                )}
                                {personaExprRule && (
                                  <div style={{ marginTop: 4 }}>
                                    表情管理：{personaExprRule}
                                  </div>
                                )}
                                {personaMicroAction && (
                                  <div style={{ marginTop: 4 }}>
                                    微动作规范：{personaMicroAction}
                                  </div>
                                )}
                              </div>
                            }
                          >
                            <div
                              style={{
                                fontSize: 11,
                                lineHeight: 1.45,
                                color: token.colorTextSecondary,
                                display: '-webkit-box',
                                WebkitLineClamp: 2,
                                WebkitBoxOrient: 'vertical',
                                overflow: 'hidden',
                              }}
                            >
                              {personaDistilledAppearance || personaExprRule}
                            </div>
                          </Tooltip>
                        ) : (
                          <Text type="secondary" style={{ fontSize: 11 }}>
                            自然素人骨相 · 半身实景定妆后锁紧致人脸锚点跨镜复用
                          </Text>
                        )}
                      </Flex>
                    </Flex>
                  </div>
                )}

                {/* ③ 苹果相机取景与四镜参考配方（精简合并视图：相机取景 | 动作线稿 | 场景空镜） */}
                <div>
                  <Flex
                    justify="space-between"
                    align="center"
                    wrap="wrap"
                    gap={6}
                    style={{ marginBottom: 6 }}
                  >
                    <Space size={6} wrap>
                      <CameraOutlined
                        style={{ fontSize: 12, color: token.colorPrimary }}
                      />
                      <Text
                        strong
                        style={{
                          fontSize: 11.5,
                          color: token.colorTextSecondary,
                        }}
                      >
                        ③ 苹果相机取景与四镜参考配方
                      </Text>
                      {envDisplayTitle && (
                        <Tooltip title={envDisplayTitle}>
                          <Text
                            type="secondary"
                            ellipsis
                            style={{ fontSize: 11, maxWidth: 200 }}
                          >
                            · {envDisplayTitle}
                          </Text>
                        </Tooltip>
                      )}
                    </Space>
                    {(hasViewfinderAssets ||
                      hasRecomposedOrZoomedAssets ||
                      rawPosePreviewUrls.length > 0 ||
                      rawScenePreviewUrls.length > 0) && (
                      <Segmented
                        size="small"
                        value={effectivePoseViewMode}
                        onChange={(v) =>
                          setPoseViewMode(
                            v as 'viewfinder' | 'recomposed' | 'zoomed_env',
                          )
                        }
                        options={
                          hasViewfinderAssets
                            ? [
                                { label: '相机取景', value: 'viewfinder' },
                                { label: '动作线稿', value: 'recomposed' },
                                { label: '场景空镜', value: 'zoomed_env' },
                              ]
                            : [
                                { label: '动作线稿', value: 'recomposed' },
                                { label: '场景空镜', value: 'zoomed_env' },
                              ]
                        }
                      />
                    )}
                  </Flex>

                  {shotsPlan.length > 0 ? (
                    <JdImagePreviewGroup rawUrls={cameraPlanRawUrls}>
                      <div
                        style={{
                          display: 'grid',
                          gridTemplateColumns: 'repeat(4, minmax(0, 1fr))',
                          gap: 8,
                        }}
                      >
                        {shotsPlan.slice(0, 4).map((shot) => {
                          const rawCardPlanUrl =
                            effectivePoseViewMode === 'viewfinder'
                              ? shot.viewfinderUrl ||
                                shot.recomposedPoseUrl ||
                                shot.poseUrl
                              : effectivePoseViewMode === 'recomposed'
                                ? shot.recomposedPoseUrl || shot.poseUrl
                                : shot.zoomedEnvUrl || shot.envUrl;
                          return (
                            <div
                              key={`shot-plan-${shot.shotIndex}-${shot.poseUid || 'empty'}`}
                              style={{
                                borderRadius: 7,
                                padding: 5,
                                border: `1px solid ${token.colorBorderSecondary}`,
                                background: token.colorFillQuaternary,
                                display: 'flex',
                                flexDirection: 'column',
                                gap: 4,
                                minWidth: 0,
                              }}
                            >
                              <Flex
                                justify="space-between"
                                align="center"
                                gap={4}
                                style={{ minWidth: 0 }}
                              >
                                <Tooltip
                                  title={`镜头 ${shot.shotIndex} · ${shot.shotLabel}`}
                                >
                                  <Text
                                    strong
                                    ellipsis
                                    style={{
                                      fontSize: 11,
                                      color: token.colorText,
                                    }}
                                  >
                                    {shot.shotIndex}. {shot.shotLabel}
                                  </Text>
                                </Tooltip>
                                {shot.zoomFactor && (
                                  <Tag
                                    color="blue"
                                    style={{
                                      margin: 0,
                                      paddingInline: 4,
                                      fontSize: 10,
                                      lineHeight: '16px',
                                      flexShrink: 0,
                                    }}
                                  >
                                    {shot.zoomFactor}
                                  </Tag>
                                )}
                              </Flex>

                              <Tooltip
                                title={
                                  <div>
                                    <div style={{ fontWeight: 600 }}>
                                      镜头 {shot.shotIndex} · {shot.shotLabel}
                                      {shot.zoomFactor
                                        ? ` (${shot.zoomFactor} · ${shot.focalEquiv})`
                                        : ''}
                                    </div>
                                    {shot.compositionRule && (
                                      <div
                                        style={{ fontSize: 11, opacity: 0.9 }}
                                      >
                                        构图：{shot.compositionRule}
                                      </div>
                                    )}
                                    {shot.cameraPitchLabel && (
                                      <div
                                        style={{ fontSize: 11, opacity: 0.85 }}
                                      >
                                        俯仰：{shot.cameraPitchLabel}
                                      </div>
                                    )}
                                    {shot.envTitle && (
                                      <div
                                        style={{ fontSize: 11, opacity: 0.85 }}
                                      >
                                        场景：{shot.envTitle}
                                      </div>
                                    )}
                                    {shot.cameraRuleText && (
                                      <div
                                        style={{ fontSize: 11, opacity: 0.85 }}
                                      >
                                        机位：{shot.cameraRuleText}
                                      </div>
                                    )}
                                    {shot.poseFamily && (
                                      <div
                                        style={{ fontSize: 11, opacity: 0.85 }}
                                      >
                                        动作族：
                                        {formatPoseFamilyLabel(shot.poseFamily)}
                                      </div>
                                    )}
                                    {shot.gazeMode && (
                                      <div
                                        style={{ fontSize: 11, opacity: 0.85 }}
                                      >
                                        视线模式：
                                        {formatGazeModeLabel(shot.gazeMode)}
                                      </div>
                                    )}
                                    {shot.expressionVibe && (
                                      <div
                                        style={{ fontSize: 11, opacity: 0.85 }}
                                      >
                                        神态：
                                        {formatExpressionVibeLabel(
                                          shot.expressionVibe,
                                        )}
                                      </div>
                                    )}
                                    {formatPropTagLabel(shot.propTag) && (
                                      <div
                                        style={{ fontSize: 11, opacity: 0.85 }}
                                      >
                                        随身道具：
                                        {formatPropTagLabel(shot.propTag)}
                                      </div>
                                    )}
                                    {shot.headAndGaze && (
                                      <div
                                        style={{ fontSize: 11, opacity: 0.85 }}
                                      >
                                        转头/视线：{shot.headAndGaze}
                                      </div>
                                    )}
                                    {shot.actionAndHands && (
                                      <div
                                        style={{ fontSize: 11, opacity: 0.85 }}
                                      >
                                        手部/动作：{shot.actionAndHands}
                                      </div>
                                    )}
                                    {shot.antiDefectGuards.length > 0 && (
                                      <div
                                        style={{ fontSize: 11, opacity: 0.85 }}
                                      >
                                        反穿帮：
                                        {shot.antiDefectGuards.join(' / ')}
                                      </div>
                                    )}
                                    {shot.actionCue && (
                                      <div style={{ marginTop: 3 }}>
                                        {shot.actionCue}
                                      </div>
                                    )}
                                  </div>
                                }
                              >
                                <div
                                  style={{
                                    aspectRatio: '768 / 1336',
                                    borderRadius: 10,
                                    overflow: 'hidden',
                                    border: `1px solid ${token.colorBorderSecondary}`,
                                    background:
                                      effectivePoseViewMode === 'viewfinder'
                                        ? '#000000'
                                        : token.colorFillQuaternary,
                                    display: 'flex',
                                    flexDirection: 'column',
                                  }}
                                >
                                  {effectivePoseViewMode === 'viewfinder' ? (
                                    rawCardPlanUrl ? (
                                      <JdGridPreviewImage
                                        rawUrl={appendVisualAssetVersion(
                                          rawCardPlanUrl,
                                          recipeAssetVersion,
                                        )}
                                        priority="low"
                                        alt={`相机构图-${shot.shotIndex}-${shot.shotLabel}`}
                                        width="100%"
                                        height="100%"
                                        style={{
                                          objectFit: 'cover',
                                          objectPosition: 'center 63.41%',
                                          background: '#000000',
                                        }}
                                      />
                                    ) : (
                                      <Flex
                                        vertical
                                        align="center"
                                        justify="center"
                                        gap={3}
                                        style={{
                                          width: '100%',
                                          height: '100%',
                                          padding: 6,
                                          textAlign: 'center',
                                          color: token.colorTextTertiary,
                                        }}
                                      >
                                        <PictureOutlined
                                          style={{ fontSize: 15 }}
                                        />
                                        <span style={{ fontSize: 10.5 }}>
                                          待生成重排
                                        </span>
                                      </Flex>
                                    )
                                  ) : (
                                    <>
                                      <div
                                        style={{
                                          width: '100%',
                                          aspectRatio: '3 / 4',
                                          flexShrink: 0,
                                          overflow: 'hidden',
                                          background:
                                            effectivePoseViewMode ===
                                              'recomposed' && !rawCardPlanUrl
                                              ? token.colorFillQuaternary
                                              : '#ffffff',
                                        }}
                                      >
                                        {rawCardPlanUrl ? (
                                          <JdGridPreviewImage
                                            rawUrl={appendVisualAssetVersion(
                                              rawCardPlanUrl,
                                              recipeAssetVersion,
                                            )}
                                            priority="low"
                                            alt={`相机构图-${shot.shotIndex}-${shot.shotLabel}`}
                                            width="100%"
                                            height="100%"
                                            style={{
                                              objectFit:
                                                effectivePoseViewMode ===
                                                'zoomed_env'
                                                  ? 'cover'
                                                  : 'contain',
                                              background: '#ffffff',
                                              filter:
                                                effectivePoseViewMode ===
                                                'recomposed'
                                                  ? 'contrast(1.25)'
                                                  : undefined,
                                            }}
                                          />
                                        ) : effectivePoseViewMode ===
                                          'recomposed' ? (
                                          renderNoPosePlaceholder(
                                            shot.shotScale,
                                            false,
                                          )
                                        ) : (
                                          <Flex
                                            vertical
                                            align="center"
                                            justify="center"
                                            gap={3}
                                            style={{
                                              width: '100%',
                                              height: '100%',
                                              padding: 6,
                                              textAlign: 'center',
                                              color: token.colorTextTertiary,
                                            }}
                                          >
                                            <PictureOutlined
                                              style={{ fontSize: 15 }}
                                            />
                                            <span style={{ fontSize: 10.5 }}>
                                              待生成重排
                                            </span>
                                          </Flex>
                                        )}
                                      </div>
                                      <div
                                        style={{
                                          flex: 1,
                                          minHeight: 0,
                                          padding: '0 6px',
                                          display: 'flex',
                                          alignItems: 'center',
                                          justifyContent: 'center',
                                          background: token.colorFillQuaternary,
                                          borderTop: `1px solid ${token.colorBorderSecondary}`,
                                        }}
                                      >
                                        <span
                                          style={{
                                            fontSize: 10.5,
                                            fontWeight: 500,
                                            color: token.colorTextSecondary,
                                            whiteSpace: 'nowrap',
                                            overflow: 'hidden',
                                            textOverflow: 'ellipsis',
                                            maxWidth: '100%',
                                          }}
                                        >
                                          {[
                                            shot.zoomFactor,
                                            shot.shotScaleLabel,
                                          ]
                                            .filter(Boolean)
                                            .join(' · ') ||
                                            `镜头 ${shot.shotIndex}`}
                                        </span>
                                      </div>
                                    </>
                                  )}
                                </div>
                              </Tooltip>
                              {shot.focalEquiv && (
                                <Text
                                  ellipsis
                                  style={{
                                    fontSize: 10.5,
                                    color: token.colorText,
                                    fontWeight: 500,
                                  }}
                                >
                                  {shot.focalEquiv}
                                </Text>
                              )}
                              {shot.compositionRule && (
                                <Text
                                  type="secondary"
                                  ellipsis
                                  style={{ fontSize: 10.5 }}
                                >
                                  {shot.compositionRule}
                                </Text>
                              )}
                            </div>
                          );
                        })}
                      </div>
                    </JdImagePreviewGroup>
                  ) : null}
                </div>

                {/* 第 3 层：部位自适应色卡 & 拆分纯文本「机位规则 + 光影规则」 */}
                {(sampledColor?.hex ||
                  colorSwatches.length > 0 ||
                  cameraDevice ||
                  cameraRuleText ||
                  lightingDetail ||
                  lora?.role) && (
                  <div
                    style={{
                      borderRadius: 8,
                      padding: '8px 10px',
                      background: token.colorFillQuaternary,
                      border: `1px solid ${token.colorBorderSecondary}`,
                      display: 'flex',
                      flexDirection: 'column',
                      gap: 6,
                    }}
                  >
                    <Flex
                      justify="space-between"
                      align="center"
                      wrap="wrap"
                      gap={6}
                    >
                      <Space size={6} wrap>
                        <BgColorsOutlined
                          style={{ color: token.colorPrimary, fontSize: 12 }}
                        />
                        <Text strong style={{ fontSize: 11.5 }}>
                          {colorCardTitle}
                        </Text>
                        {sampledColor?.hex && (
                          <Tooltip
                            title={`主品实测固有色 ${sampledColor.hex}（色桶：${sampledColor.bucket || '-'}）`}
                          >
                            <Tag style={{ margin: 0, fontSize: 11 }}>
                              <Space size={4}>
                                <span
                                  style={{
                                    width: 9,
                                    height: 9,
                                    borderRadius: '50%',
                                    background: sampledColor.hex,
                                    border: '1px solid rgba(0,0,0,0.18)',
                                    display: 'inline-block',
                                  }}
                                />
                                <span>主品 {sampledColor.hex}</span>
                              </Space>
                            </Tag>
                          </Tooltip>
                        )}
                      </Space>

                      <Space size={6}>
                        {colorCardUrl && (
                          <Button
                            size="small"
                            type="link"
                            icon={<EyeOutlined />}
                            style={{ padding: 0, height: 'auto', fontSize: 11 }}
                            onClick={() => setCardModalKind('color')}
                          >
                            色卡样张
                          </Button>
                        )}
                        {(cameraDevice || cameraRuleText || lightingDetail) && (
                          <Button
                            size="small"
                            type="link"
                            icon={<CameraOutlined />}
                            style={{ padding: 0, height: 'auto', fontSize: 11 }}
                            onClick={() => setCardModalKind('camera')}
                          >
                            机位/光影规则
                          </Button>
                        )}
                      </Space>
                    </Flex>

                    {colorSwatches.length > 0 && (
                      <Flex wrap="wrap" gap={6}>
                        {colorSwatches.map((sw) => (
                          <Tooltip
                            key={sw.key}
                            title={`${sw.label} ${sw.hex}${sw.desc ? ` · ${sw.desc}` : ''}`}
                          >
                            <span
                              style={{
                                display: 'inline-flex',
                                alignItems: 'center',
                                gap: 5,
                                padding: '2px 7px',
                                borderRadius: 99,
                                background: token.colorBgContainer,
                                border: `1px solid ${token.colorBorderSecondary}`,
                                fontSize: 11,
                              }}
                            >
                              <span
                                style={{
                                  width: 10,
                                  height: 10,
                                  borderRadius: '50%',
                                  background: sw.hex,
                                  border: '1px solid rgba(0,0,0,0.15)',
                                  flexShrink: 0,
                                }}
                              />
                              <Text style={{ fontSize: 11 }}>{sw.label}</Text>
                              <Text
                                type="secondary"
                                style={{
                                  fontSize: 10.5,
                                  fontFamily: 'monospace',
                                }}
                              >
                                {sw.hex}
                              </Text>
                            </span>
                          </Tooltip>
                        ))}
                      </Flex>
                    )}

                    {(cameraDevice ||
                      cameraRuleText ||
                      lightingDetail ||
                      lora?.role) && (
                      <Flex
                        vertical
                        gap={4}
                        style={{
                          paddingTop: 5,
                          borderTop: `1px dashed ${token.colorSplit}`,
                          fontSize: 11,
                          color: token.colorTextSecondary,
                        }}
                      >
                        {(cameraDevice || cameraRuleText) && (
                          <Flex
                            align="baseline"
                            justify="space-between"
                            gap={6}
                          >
                            <Tooltip
                              title={[cameraDevice, cameraDof, cameraRuleText]
                                .filter(Boolean)
                                .join(' · ')}
                            >
                              <span
                                style={{
                                  display: 'inline-flex',
                                  alignItems: 'center',
                                  gap: 4,
                                  minWidth: 0,
                                }}
                              >
                                <CameraOutlined
                                  style={{
                                    color: token.colorWarning,
                                    flexShrink: 0,
                                  }}
                                />
                                <Text ellipsis style={{ fontSize: 11 }}>
                                  <strong>机位：</strong>
                                  {[cameraDevice, cameraDof]
                                    .filter(Boolean)
                                    .join(' · ') || cameraRuleText}
                                </Text>
                              </span>
                            </Tooltip>
                            {lora?.role && (
                              <Tag
                                color="purple"
                                style={{
                                  margin: 0,
                                  fontSize: 10.5,
                                  lineHeight: '16px',
                                  flexShrink: 0,
                                }}
                              >
                                LoRA {lora.role}
                                {lora.recommended_scale !== undefined
                                  ? ` · ${lora.recommended_scale}`
                                  : ''}
                              </Tag>
                            )}
                          </Flex>
                        )}
                        {lightingDetail && (
                          <Tooltip
                            title={[lightingTitle, lightingDetail]
                              .filter(Boolean)
                              .join(' · ')}
                          >
                            <span
                              style={{
                                display: 'inline-flex',
                                alignItems: 'center',
                                gap: 4,
                                minWidth: 0,
                              }}
                            >
                              <BulbOutlined
                                style={{ color: '#ea580c', flexShrink: 0 }}
                              />
                              <Text ellipsis style={{ fontSize: 11 }}>
                                <strong>光影：</strong>
                                {lightingTitle
                                  ? `${lightingTitle} · ${lightingDetail}`
                                  : lightingDetail}
                              </Text>
                            </span>
                          </Tooltip>
                        )}
                        {!cameraDevice && !cameraRuleText && lora?.role && (
                          <Tag
                            color="purple"
                            style={{
                              margin: 0,
                              fontSize: 10.5,
                              lineHeight: '16px',
                              width: 'fit-content',
                            }}
                          >
                            LoRA {lora.role}
                            {lora.recommended_scale !== undefined
                              ? ` · ${lora.recommended_scale}`
                              : ''}
                          </Tag>
                        )}
                      </Flex>
                    )}
                  </div>
                )}
              </Flex>
            )}
          </>
        )}
      </div>

      {/* 独立色卡样张 / 纯文本机位与光影规则 预览弹窗 */}
      <Modal
        centered
        width={680}
        open={Boolean(cardModalKind)}
        onCancel={() => setCardModalKind(null)}
        title={
          cardModalKind === 'color'
            ? `部位自适应穿搭色卡 · ${colorCardTitle}`
            : `机位规则与自然光影规则（纯文本入词）`
        }
        footer={
          <Flex justify="space-between" align="center">
            <Button
              icon={<FolderOpenOutlined />}
              onClick={() => {
                const kind =
                  cardModalKind === 'color'
                    ? 'color_harmony'
                    : 'camera_lighting';
                setCardModalKind(null);
                onOpenAssetLibrary(kind);
              }}
            >
              在资产库中查看全部
            </Button>
            <Button type="primary" onClick={() => setCardModalKind(null)}>
              关闭
            </Button>
          </Flex>
        }
      >
        {cardModalKind === 'color' ? (
          <Flex vertical gap={12}>
            {colorCardUrl ? (
              <div
                style={{
                  borderRadius: 8,
                  overflow: 'hidden',
                  border: `1px solid ${token.colorBorderSecondary}`,
                  background: '#ffffff',
                  textAlign: 'center',
                }}
              >
                <Image
                  src={buildJdImageUrl(colorCardUrl)}
                  fallback={JD_IMAGE_FALLBACK_DATA_URI}
                  alt={colorCardTitle}
                  style={{ maxHeight: 380, objectFit: 'contain' }}
                />
              </div>
            ) : (
              <Tag color="default">
                当前色卡未附带独立 PNG 样张（以规则色板为准）
              </Tag>
            )}
            <Flex wrap="wrap" gap={8}>
              {colorSwatches.map((sw) => (
                <div
                  key={sw.key}
                  style={{
                    display: 'inline-flex',
                    alignItems: 'center',
                    gap: 8,
                    padding: '6px 10px',
                    borderRadius: 8,
                    border: `1px solid ${token.colorBorderSecondary}`,
                    background: token.colorFillQuaternary,
                  }}
                >
                  <span
                    style={{
                      width: 18,
                      height: 18,
                      borderRadius: 4,
                      background: sw.hex,
                      border: '1px solid rgba(0,0,0,0.15)',
                    }}
                  />
                  <div>
                    <div style={{ fontSize: 12, fontWeight: 600 }}>
                      {sw.label} · {sw.hex}
                    </div>
                    {sw.desc && (
                      <div
                        style={{
                          fontSize: 11.5,
                          color: token.colorTextSecondary,
                        }}
                      >
                        {sw.desc}
                      </div>
                    )}
                  </div>
                </div>
              ))}
            </Flex>
          </Flex>
        ) : (
          <Flex vertical gap={12}>
            <div
              style={{
                padding: 12,
                borderRadius: 8,
                background: token.colorFillQuaternary,
                border: `1px solid ${token.colorBorderSecondary}`,
              }}
            >
              <Space size={6} style={{ marginBottom: 6 }}>
                <CameraOutlined style={{ color: token.colorWarning }} />
                <Text strong>机位与焦段规则</Text>
              </Space>
              <Flex vertical gap={4} style={{ fontSize: 12.5 }}>
                <div>
                  <Text type="secondary">机型焦段：</Text>
                  <Text strong>{cameraDevice || '-'}</Text>
                </div>
                <div>
                  <Text type="secondary">光圈景深：</Text>
                  <Text>{cameraDof || '-'}</Text>
                </div>
                {cameraRuleText && (
                  <div>
                    <Text type="secondary">构图指令：</Text>
                    <Text>{cameraRuleText}</Text>
                  </div>
                )}
              </Flex>
            </div>
            <div
              style={{
                padding: 12,
                borderRadius: 8,
                background: token.colorFillQuaternary,
                border: `1px solid ${token.colorBorderSecondary}`,
              }}
            >
              <Space size={6} style={{ marginBottom: 6 }}>
                <BulbOutlined style={{ color: '#ea580c' }} />
                <Text strong>
                  光影与色温规则{lightingTitle ? ` · ${lightingTitle}` : ''}
                </Text>
              </Space>
              <div style={{ fontSize: 12.5 }}>
                {lightingDetail || '随实景空镜自然日光匹配'}
              </div>
            </div>
            <Tag color="gold" style={{ margin: 0, width: 'fit-content' }}>
              prompt_only：仅按文本注入 Prompt，不占用参考图槽位
            </Tag>
          </Flex>
        )}
      </Modal>

      <JdPersonaMultiviewModal
        open={personaModalOpen}
        title={personaTitle}
        genderLabel={personaGender}
        ageLabel={personaAge}
        hair={personaHair}
        faceBone={personaFaceBone}
        skinTexture={personaSkinTexture}
        vibeKeywords={personaVibeKeywords as string | string[] | undefined}
        promptOnly={personaPromptOnly}
        multiviewPromptCn={personaMultiviewPromptCn}
        multiviewPromptFile={personaMultiviewPromptFile}
        distilledAppearanceCn={personaDistilledAppearance}
        expressionManagement={personaExprRule}
        microActionRules={personaMicroAction}
        onClose={() => setPersonaModalOpen(false)}
      />
    </>
  );
};
