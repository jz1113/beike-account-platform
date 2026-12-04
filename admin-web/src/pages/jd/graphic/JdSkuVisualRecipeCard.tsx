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
} from './JdSafeImage';
import {
  cleanSceneDisplayTitle,
  extractMultimodalMeta,
  extractNormalizedColorSwatches,
  extractNormalizedShotsPlan,
  extractSceneGroupQuad,
  formatAgeGroupLabel,
  formatGenderLabel,
  formatLightingTagLabel,
  formatSceneTypeLabel,
  readStringField,
} from './jdVisualRecipeHelpers';

const { Text } = Typography;

/**
 * 为托管视觉资产图片地址追加版本参数 `?v=`，击穿历史 `max-age=86400` 浏览器磁盘缓存。
 */
export function appendVisualAssetVersion(
  rawUrl?: string,
  versionToken?: string | number,
): string {
  const url = (rawUrl || '').trim();
  if (!url?.startsWith('/api/jd/graphic/visual-assets/')) {
    return url;
  }
  const tokenStr =
    versionToken !== undefined && versionToken !== null
      ? String(versionToken).trim()
      : '';
  if (!tokenStr || /[?&]v=/.test(url)) {
    return url;
  }
  return `${url}${url.includes('?') ? '&' : '?'}v=${encodeURIComponent(tokenStr)}`;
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
  onOpenAssetLibrary: (kind?: string) => void;
}

/**
 * 详情页左栏「03 AI 视觉编排与配方」精简视觉参考卡：
 * - 支持按需触发 Prompt 编排（未触发且无已存配方时展示引导面板，不盲目发起预配请求）
 * - 纵向清晰分层展示：人物三视图 + 纯净场景空镜（一组 4 张）+ 分镜构图线稿（4 张）+ 部位自适应色卡 & 机位光影规则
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
  onOpenAssetLibrary,
}) => {
  const { token } = theme.useToken();
  const [cardModalKind, setCardModalKind] = useState<'color' | 'camera' | null>(
    null,
  );
  const [personaModalOpen, setPersonaModalOpen] = useState(false);
  const [poseViewMode, setPoseViewMode] = useState<
    'viewfinder' | 'recomposed' | 'original'
  >('viewfinder');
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
      'single',
      effectiveEnvMode,
      undefined,
    ],
    queryFn: () =>
      jdApi.previewJdSkuPrompt(skuId, {
        slotIndex,
        useVisualAssets: true,
        mode: 'single',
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
    ) || '人设模特基准';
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

  const scenePreviewUrls = useMemo(
    () =>
      sceneQuad
        .map((item) =>
          item.envUrl
            ? buildJdImageUrl(
                appendVisualAssetVersion(item.envUrl, recipeAssetVersion),
              )
            : '',
        )
        .filter(Boolean),
    [sceneQuad, recipeAssetVersion],
  );

  const hasPhotographerAssets = useMemo(
    () =>
      shotsPlan.some((s) => Boolean(s.viewfinderUrl || s.recomposedPoseUrl)),
    [shotsPlan],
  );

  const effectivePoseViewMode: 'viewfinder' | 'recomposed' | 'original' =
    hasPhotographerAssets ? poseViewMode : 'original';

  const posePreviewUrls = useMemo(
    () =>
      shotsPlan
        .map((s) => {
          const targetUrl =
            effectivePoseViewMode === 'viewfinder'
              ? s.viewfinderUrl || s.recomposedPoseUrl || s.poseUrl
              : effectivePoseViewMode === 'recomposed'
                ? s.recomposedPoseUrl || s.poseUrl
                : s.poseUrl;
          return targetUrl
            ? buildJdImageUrl(
                appendVisualAssetVersion(targetUrl, recipeAssetVersion),
              )
            : '';
        })
        .filter(Boolean),
    [shotsPlan, recipeAssetVersion, effectivePoseViewMode],
  );

  return (
    <>
      <div
        style={{
          borderRadius: embedded ? 8 : 10,
          padding: embedded ? '10px 12px' : '12px 14px',
          border: `1px solid ${token.colorBorderSecondary}`,
          background: token.colorBgContainer,
        }}
      >
        {/* 顶栏 */}
        <Flex
          justify="space-between"
          align="center"
          wrap="wrap"
          gap={6}
          style={{ marginBottom: 10 }}
        >
          <Text
            strong
            style={{
              fontSize: embedded ? 13 : 13.5,
              color: token.colorText,
            }}
          >
            生成参考资产配方
          </Text>

          <Space size={6} wrap>
            {!readonly && !isSavedRecipe && (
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
                重新匹配
              </Button>
            )}
            {!readonly && (
              <Button
                size="small"
                type="text"
                icon={<FolderOpenOutlined />}
                onClick={() => onOpenAssetLibrary('ALL')}
                style={{
                  paddingInline: 6,
                  fontSize: 12,
                  color: token.colorTextSecondary,
                }}
              >
                资产库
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
              style={{ fontSize: 12, lineHeight: 1.6, maxWidth: 420 }}
            >
              配方资料将在 Prompt
              编排时根据商品类目、穿戴/器物形态与多视图自动区分并查找匹配（人物三视图
              · 一组 4 张场景 · 4 张构图线稿）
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
              mmMeta.skipReason?.includes('资产库为空')
                ? '视觉资产库为空（已拦截盲目生图）'
                : '已智能跳过：缺匹配场景/资产（已拦截盲目生图）'
            }
            description={
              <Flex vertical gap={6} style={{ marginTop: 4 }}>
                <Text style={{ fontSize: 12 }}>
                  {mmMeta.skipReason ||
                    '当前商品使用环境与现有视觉资产库场景不匹配，已自动跳过以防穿帮与无效消耗。'}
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
                      onClick={() =>
                        onOpenAssetLibrary(
                          mmMeta.skipReason?.includes('资产库为空')
                            ? 'ALL'
                            : 'env_sheet',
                        )
                      }
                    >
                      {mmMeta.skipReason?.includes('资产库为空')
                        ? '打开视觉资产库导入资产包'
                        : '去资产库补充对应实景空镜'}
                    </Button>
                  </div>
                )}
              </Flex>
            }
          />
        ) : (
          <Flex vertical gap={10}>
            {/* 第 1 块：人物三视图 */}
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
                      style={{ fontSize: 12, color: token.colorTextTertiary }}
                    />
                    <Text strong style={{ fontSize: 12 }}>
                      人物三视图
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
                <Flex justify="space-between" align="center" gap={6}>
                  <Space size={4}>
                    <UserOutlined
                      style={{ fontSize: 12, color: token.colorPrimary }}
                    />
                    <Text strong style={{ fontSize: 12 }}>
                      人物三视图
                    </Text>
                  </Space>
                  <Button
                    size="small"
                    type="link"
                    icon={<FileTextOutlined />}
                    style={{ padding: 0, height: 'auto', fontSize: 11 }}
                    onClick={() => setPersonaModalOpen(true)}
                  >
                    人物三视图提示词
                  </Button>
                </Flex>

                <Flex gap={10} align="center" style={{ minWidth: 0 }}>
                  {personaUrl && (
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
                    <Tooltip title={personaTitle}>
                      <Text
                        strong
                        ellipsis
                        style={{ fontSize: 12, color: token.colorText }}
                      >
                        {personaTitle}
                      </Text>
                    </Tooltip>
                    <Space size={4} wrap>
                      {personaGender && (
                        <Tag color="blue" style={{ margin: 0, fontSize: 10.5 }}>
                          {personaGender}
                        </Tag>
                      )}
                      {personaAge && (
                        <Tag color="cyan" style={{ margin: 0, fontSize: 10.5 }}>
                          {personaAge}
                        </Tag>
                      )}
                    </Space>
                    {personaExprRule ? (
                      <Tooltip
                        title={
                          <div>
                            <div>表情管理：{personaExprRule}</div>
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
                          {personaExprRule}
                        </div>
                      </Tooltip>
                    ) : (
                      <Text type="secondary" style={{ fontSize: 11 }}>
                        自然素人光影锚点
                      </Text>
                    )}
                  </Flex>
                </Flex>
              </div>
            )}

            {/* 第 2 块：纯净场景空镜（一组 4 张） */}
            <div>
              <Flex
                justify="space-between"
                align="center"
                style={{ marginBottom: 6 }}
              >
                <Space size={4}>
                  <PictureOutlined
                    style={{ fontSize: 12, color: token.colorSuccess }}
                  />
                  <Text
                    strong
                    style={{ fontSize: 11.5, color: token.colorTextSecondary }}
                  >
                    纯净场景空镜（一组 4 张）
                  </Text>
                </Space>
                {envDisplayTitle && (
                  <Tooltip title={envDisplayTitle}>
                    <Text
                      type="secondary"
                      ellipsis
                      style={{ fontSize: 11, maxWidth: '55%' }}
                    >
                      {envDisplayTitle}
                    </Text>
                  </Tooltip>
                )}
              </Flex>

              {sceneQuad.length > 0 ? (
                <Image.PreviewGroup items={scenePreviewUrls}>
                  <div
                    style={{
                      display: 'grid',
                      gridTemplateColumns: 'repeat(4, minmax(0, 1fr))',
                      gap: 8,
                    }}
                  >
                    {sceneQuad.map((sceneItem) => {
                      const versionedSceneUrl = appendVisualAssetVersion(
                        sceneItem.envUrl,
                        recipeAssetVersion,
                      );
                      return (
                        <div
                          key={`scene-${sceneItem.shotIndex}-${sceneItem.envUid || sceneItem.envUrl}`}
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
                            <Text
                              strong
                              ellipsis
                              style={{ fontSize: 11, color: token.colorText }}
                            >
                              {sceneItem.label}
                            </Text>
                            {sceneItem.zoomFactor && (
                              <Tag
                                color="gold"
                                style={{
                                  margin: 0,
                                  paddingInline: 4,
                                  fontSize: 10,
                                  lineHeight: '16px',
                                  flexShrink: 0,
                                }}
                              >
                                {sceneItem.zoomFactor}
                              </Tag>
                            )}
                          </Flex>
                          <div
                            style={{
                              aspectRatio: '3 / 4',
                              borderRadius: 6,
                              overflow: 'hidden',
                              border: `1px solid ${token.colorBorderSecondary}`,
                              background: '#ffffff',
                            }}
                          >
                            <Image
                              src={buildJdThumbImageUrl(versionedSceneUrl)}
                              preview={{
                                src: buildJdImageUrl(versionedSceneUrl),
                              }}
                              fallback={JD_IMAGE_FALLBACK_DATA_URI}
                              alt={`${envDisplayTitle || '纯净场景空镜'}-视角${sceneItem.shotIndex}`}
                              width="100%"
                              height="100%"
                              style={{
                                objectFit: 'cover',
                                display: 'block',
                                background: '#ffffff',
                              }}
                            />
                          </div>
                        </div>
                      );
                    })}
                  </div>
                </Image.PreviewGroup>
              ) : readonly ? (
                <div
                  style={{
                    width: '100%',
                    padding: '12px 10px',
                    borderRadius: 7,
                    border: `1px dashed ${token.colorBorderSecondary}`,
                    background: token.colorFillQuaternary,
                    color: token.colorTextTertiary,
                    fontSize: 11.5,
                    textAlign: 'center',
                  }}
                >
                  未挂载场景空镜图
                </div>
              ) : (
                <button
                  type="button"
                  onClick={() => onOpenAssetLibrary('env_sheet')}
                  style={{
                    width: '100%',
                    padding: '14px 10px',
                    borderRadius: 7,
                    border: `1px dashed ${token.colorBorder}`,
                    background: token.colorFillQuaternary,
                    color: token.colorTextSecondary,
                    fontSize: 12,
                    cursor: 'pointer',
                    display: 'flex',
                    alignItems: 'center',
                    justifyContent: 'center',
                    gap: 6,
                  }}
                >
                  <PictureOutlined />
                  <span>暂无匹配场景 · 点击入库</span>
                </button>
              )}
            </div>

            {/* 第 3 块：分镜构图线稿（4 张） */}
            <div>
              <Flex
                justify="space-between"
                align="center"
                wrap="wrap"
                gap={6}
                style={{ marginBottom: 6 }}
              >
                <Text
                  strong
                  style={{ fontSize: 11.5, color: token.colorTextSecondary }}
                >
                  分镜构图线稿（4 张）
                </Text>
                {hasPhotographerAssets && (
                  <Segmented
                    size="small"
                    value={effectivePoseViewMode}
                    onChange={(v) =>
                      setPoseViewMode(
                        v as 'viewfinder' | 'recomposed' | 'original',
                      )
                    }
                    options={[
                      { label: '取景预览', value: 'viewfinder' },
                      { label: '重排线稿', value: 'recomposed' },
                      { label: '原线稿', value: 'original' },
                    ]}
                  />
                )}
              </Flex>

              {shotsPlan.length > 0 ? (
                <Image.PreviewGroup items={posePreviewUrls}>
                  <div
                    style={{
                      display: 'grid',
                      gridTemplateColumns: 'repeat(4, minmax(0, 1fr))',
                      gap: 8,
                    }}
                  >
                    {shotsPlan.slice(0, 4).map((shot) => {
                      const rawCardPoseUrl =
                        effectivePoseViewMode === 'viewfinder'
                          ? shot.viewfinderUrl ||
                            shot.recomposedPoseUrl ||
                            shot.poseUrl
                          : effectivePoseViewMode === 'recomposed'
                            ? shot.recomposedPoseUrl || shot.poseUrl
                            : shot.poseUrl;
                      return (
                        <div
                          key={`shot-${shot.shotIndex}-${shot.poseUid || 'empty'}`}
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
                                style={{ fontSize: 11, color: token.colorText }}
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
                                  <div style={{ fontSize: 11, opacity: 0.9 }}>
                                    构图：{shot.compositionRule}
                                  </div>
                                )}
                                {shot.cameraPitchLabel && (
                                  <div style={{ fontSize: 11, opacity: 0.85 }}>
                                    俯仰：{shot.cameraPitchLabel}
                                  </div>
                                )}
                                {shot.envTitle && (
                                  <div style={{ fontSize: 11, opacity: 0.85 }}>
                                    场景：{shot.envTitle}
                                  </div>
                                )}
                                {shot.cameraRuleText && (
                                  <div style={{ fontSize: 11, opacity: 0.85 }}>
                                    机位：{shot.cameraRuleText}
                                  </div>
                                )}
                                {shot.headAndGaze && (
                                  <div style={{ fontSize: 11, opacity: 0.85 }}>
                                    转头/视线：{shot.headAndGaze}
                                  </div>
                                )}
                                {shot.actionAndHands && (
                                  <div style={{ fontSize: 11, opacity: 0.85 }}>
                                    手部/动作：{shot.actionAndHands}
                                  </div>
                                )}
                                {shot.antiDefectGuards.length > 0 && (
                                  <div style={{ fontSize: 11, opacity: 0.85 }}>
                                    反穿帮：{shot.antiDefectGuards.join(' / ')}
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
                                aspectRatio: '3 / 4',
                                borderRadius: 6,
                                overflow: 'hidden',
                                border: `1px solid ${token.colorBorderSecondary}`,
                                background: '#ffffff',
                                display: 'flex',
                                alignItems: 'center',
                                justifyContent: 'center',
                              }}
                            >
                              {rawCardPoseUrl ? (
                                <Image
                                  src={buildJdThumbImageUrl(
                                    appendVisualAssetVersion(
                                      rawCardPoseUrl,
                                      recipeAssetVersion,
                                    ),
                                  )}
                                  preview={{
                                    src: buildJdImageUrl(
                                      appendVisualAssetVersion(
                                        rawCardPoseUrl,
                                        recipeAssetVersion,
                                      ),
                                    ),
                                  }}
                                  fallback={JD_IMAGE_FALLBACK_DATA_URI}
                                  alt={`镜头${shot.shotIndex}-${shot.shotLabel}`}
                                  width="100%"
                                  height="100%"
                                  style={{
                                    objectFit:
                                      effectivePoseViewMode === 'viewfinder' &&
                                      shot.viewfinderUrl
                                        ? 'cover'
                                        : 'contain',
                                    display: 'block',
                                    background: '#ffffff',
                                  }}
                                />
                              ) : (
                                <Flex
                                  vertical
                                  align="center"
                                  justify="center"
                                  gap={3}
                                  style={{
                                    padding: 6,
                                    textAlign: 'center',
                                    color: token.colorTextTertiary,
                                  }}
                                >
                                  <PictureOutlined style={{ fontSize: 15 }} />
                                  <span style={{ fontSize: 10.5 }}>
                                    {isObjectMode ? '器物静物' : '无线稿'}
                                  </span>
                                </Flex>
                              )}
                            </div>
                          </Tooltip>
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
                </Image.PreviewGroup>
              ) : readonly ? (
                <div
                  style={{
                    width: '100%',
                    padding: '12px 10px',
                    borderRadius: 7,
                    border: `1px dashed ${token.colorBorderSecondary}`,
                    background: token.colorFillQuaternary,
                    color: token.colorTextTertiary,
                    fontSize: 11.5,
                    textAlign: 'center',
                  }}
                >
                  未挂载动作线稿参考图
                </div>
              ) : (
                <button
                  type="button"
                  onClick={() => onOpenAssetLibrary('pose_single')}
                  style={{
                    width: '100%',
                    padding: '14px 10px',
                    borderRadius: 7,
                    border: `1px dashed ${token.colorBorder}`,
                    background: token.colorFillQuaternary,
                    color: token.colorTextSecondary,
                    fontSize: 12,
                    cursor: 'pointer',
                    display: 'flex',
                    alignItems: 'center',
                    justifyContent: 'center',
                    gap: 6,
                  }}
                >
                  <PictureOutlined />
                  <span>暂无匹配分镜线稿 · 点击前往资产库入库</span>
                </button>
              )}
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
                            style={{ fontSize: 10.5, fontFamily: 'monospace' }}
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
                      <Flex align="baseline" justify="space-between" gap={6}>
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
