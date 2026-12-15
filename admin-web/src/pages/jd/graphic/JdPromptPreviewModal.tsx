import {
  BgColorsOutlined,
  BulbOutlined,
  CameraOutlined,
  CopyOutlined,
  ExperimentOutlined,
  FileTextOutlined,
  PictureOutlined,
  ReloadOutlined,
  RobotOutlined,
  UserOutlined,
} from '@ant-design/icons';
import { useQuery } from '@tanstack/react-query';
import {
  Alert,
  App,
  Button,
  Card,
  Col,
  Empty,
  Flex,
  Image,
  Modal,
  Row,
  Segmented,
  Space,
  Spin,
  Switch,
  Tag,
  Typography,
  theme,
} from 'antd';
import React, { useEffect, useMemo, useState } from 'react';
import { buildJdImageUrl, jdApi } from '@/services/manage/jd';
import type { JdPreviewPromptResponse } from '@/services/manage/types';
import { JdPersonaMultiviewModal } from './JdPersonaMultiviewModal';
import {
  buildJdThumbImageUrl,
  JD_IMAGE_FALLBACK_DATA_URI,
} from './JdSafeImage';
import {
  extractMultimodalMeta,
  extractNormalizedColorSwatches,
  extractNormalizedShotsPlan,
  formatAgeGroupLabel,
  formatExpressionVibeLabel,
  formatGazeModeLabel,
  formatGenderLabel,
  formatLightingTagLabel,
  formatPoseFamilyLabel,
  formatPropTagLabel,
  getBodyZoneMeta,
  readStringField,
} from './jdVisualRecipeHelpers';

const { Text } = Typography;

interface JdPromptPreviewModalProps {
  open: boolean;
  skuId?: number;
  skuName?: string;
  multiviewUrl?: string;
  slotIndex?: number;
  mode?: 'single' | 'grid';
  onModeChange?: (mode: 'single' | 'grid') => void;
  envMode?: 'multi_angle' | 'single';
  onEnvModeChange?: (mode: 'multi_angle' | 'single') => void;
  promptSkillId?: number;
  onClose: () => void;
  onApplyPrompt?: (prompt: string) => void;
}

interface OrderedPromptRefItem {
  tag: string;
  title: string;
  role: string;
  aspectRatio: string;
  imageUrl?: string;
  badgeColor: string;
}

/** 将提示词文本中的 @图N 与 【模块标题】 渲染为易读的结构化段落，不改变复制的纯文本 */
function renderHighlightedPromptLines(
  promptText: string,
  primaryColor: string,
  primaryBg: string,
) {
  const normalized = (promptText || '')
    .replace(/<Picture\s*(\d+)>/gi, '@图$1')
    .trim();
  if (!normalized) {
    return (
      <Text type="secondary" style={{ fontSize: 12 }}>
        （当前暂无 Prompt 原文）
      </Text>
    );
  }
  const lines = normalized.split('\n');
  const seenLines = new Map<string, number>();
  return lines.map((line) => {
    const trimmed = line.trim();
    const count = (seenLines.get(trimmed) || 0) + 1;
    seenLines.set(trimmed, count);
    const lineKey = `${trimmed || 'empty'}-${count}`;
    if (!trimmed) {
      return <div key={`gap-${lineKey}`} style={{ height: 6 }} />;
    }
    const isSectionHeader = /^【[^】]+】/.test(trimmed);
    const parts = line.split(/(@图\d+)/g);
    const seenParts = new Map<string, number>();
    return (
      <div
        key={`line-${lineKey}`}
        style={{
          fontSize: 12.5,
          lineHeight: 1.65,
          fontWeight: isSectionHeader ? 600 : 400,
          marginTop: isSectionHeader ? 4 : 0,
        }}
      >
        {parts.map((part) => {
          const pCount = (seenParts.get(part) || 0) + 1;
          seenParts.set(part, pCount);
          const partKey = `${lineKey}-${part}-${pCount}`;
          if (/^@图\d+$/.test(part)) {
            return (
              <span
                key={`ref-${partKey}`}
                style={{
                  display: 'inline-block',
                  padding: '0 6px',
                  margin: '0 2px',
                  borderRadius: 4,
                  fontSize: 11.5,
                  fontWeight: 600,
                  color: primaryColor,
                  background: primaryBg,
                  border: `1px solid ${primaryColor}33`,
                }}
              >
                {part}
              </span>
            );
          }
          return <React.Fragment key={`txt-${partKey}`}>{part}</React.Fragment>;
        })}
      </div>
    );
  });
}

/**
 * 京东图文「Prompt 编排预演」弹窗：
 * 零费用实测当前 SKU + 槽位在系统线稿/空镜/人设/色卡/机位光影资产下的编排结果，
 * 清晰展示 `@图1..@图N` 定序参考图与分段生图 Prompt。
 */
export const JdPromptPreviewModal: React.FC<JdPromptPreviewModalProps> = ({
  open,
  skuId,
  skuName,
  multiviewUrl: propMultiviewUrl,
  slotIndex = 1,
  mode: propMode = 'single',
  onModeChange,
  envMode: propEnvMode = 'multi_angle',
  onEnvModeChange,
  promptSkillId,
  onClose,
  onApplyPrompt,
}) => {
  const { token } = theme.useToken();
  const { message } = App.useApp();
  const [useVisualAssets, setUseVisualAssets] = useState<boolean>(true);
  const [activeSlot, setActiveSlot] = useState<number>(slotIndex);
  const [runMode, setRunMode] = useState<'single' | 'grid'>(propMode);
  const [activeEnvMode, setActiveEnvMode] = useState<'multi_angle' | 'single'>(
    propEnvMode,
  );
  const [activeShotTab, setActiveShotTab] = useState<number>(1);
  const [personaModalOpen, setPersonaModalOpen] = useState(false);

  useEffect(() => {
    if (open) {
      setActiveSlot(slotIndex || 1);
      setRunMode(propMode);
      setActiveEnvMode(propEnvMode);
      setActiveShotTab(1);
    }
  }, [open, slotIndex, propMode, propEnvMode]);

  const { data, isLoading, isFetching, error, refetch } =
    useQuery<JdPreviewPromptResponse>({
      queryKey: [
        'jd-graphic-preview-prompt',
        skuId,
        activeSlot,
        useVisualAssets,
        runMode,
        activeEnvMode,
        promptSkillId,
      ],
      queryFn: () =>
        jdApi.previewJdSkuPrompt(Number(skuId), {
          slotIndex: activeSlot,
          useVisualAssets,
          promptSkillId,
          mode: runMode,
          envMode: activeEnvMode,
        }),
      enabled: open && Boolean(skuId),
    });

  const selectedAssets = data?.selected_assets || data?.selectedAssets;
  const envSheet = selectedAssets?.env_sheet || null;
  const personaCard = selectedAssets?.persona_card || null;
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
  const bodyZoneMeta = getBodyZoneMeta(
    bodyZone || (isObjectMode ? 'object' : ''),
  );
  const dataRec = (data || {}) as Record<string, unknown>;
  const rawRouteMode = (
    data?.routeMode ||
    data?.route_mode ||
    data?.fusion_mode ||
    data?.fusionMode ||
    ''
  ).trim();
  const recipeTitleText = readStringField(
    dataRec,
    'recipe_title',
    'recipeTitle',
  );
  const recipeUidText = readStringField(dataRec, 'recipe_uid', 'recipeUid');
  const recipeToneKey = readStringField(dataRec, 'tone_key', 'toneKey');
  const recipeSensorPreset = readStringField(
    dataRec,
    'sensor_preset',
    'sensorPreset',
  );
  const isRecipeGridMode =
    rawRouteMode.toLowerCase().includes('recipe-grid') ||
    Boolean(recipeUidText);

  const effectiveMultiviewUrl = (
    data?.multiviewUrl ||
    data?.multiview_url ||
    propMultiviewUrl ||
    ''
  ).trim();

  const shotsPlan = useMemo(() => extractNormalizedShotsPlan(data), [data]);
  const mmMeta = useMemo(() => extractMultimodalMeta(data), [data]);
  const hasStilllifePose =
    isObjectMode && shotsPlan.some((s) => Boolean(s.poseUrl));
  const colorSwatches = useMemo(
    () => extractNormalizedColorSwatches(colorRule, bodyZone, isObjectMode),
    [colorRule, bodyZone, isObjectMode],
  );

  const personaUrl = readStringField(
    personaCard as Record<string, unknown> | null,
    'fileUrl',
    'file_url',
  );
  const effectivePersonaAnchorUrl = (
    data?.persona_anchor_url ||
    data?.personaAnchorUrl ||
    personaUrl ||
    ''
  ).trim();
  const personaTitle =
    readStringField(
      personaCard as Record<string, unknown> | null,
      'title',
      'id',
    ) || '虚拟素人';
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
      !personaUrl,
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
  const envUrl = (envSheet?.fileUrl || envSheet?.file_url || '').trim();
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
    readStringField(cameraCard as Record<string, unknown> | null, 'dof'),
  ]
    .filter(Boolean)
    .join(' · ');
  const cameraLight =
    [
      readStringField(lightingRule as Record<string, unknown> | null, 'title'),
      readStringField(
        lightingRule as Record<string, unknown> | null,
        'light',
        'rule_text',
      ),
      formatLightingTagLabel(
        readStringField(
          lightingRule as Record<string, unknown> | null,
          'lighting_tag',
          'lightingTag',
        ),
      ),
    ]
      .filter(Boolean)
      .join(' · ') ||
    readStringField(cameraCard as Record<string, unknown> | null, 'light');

  const gridPromptText =
    data?.grid_prompt || data?.gridPrompt || data?.prompt || '';
  const selectedShot =
    shotsPlan.find((s) => s.shotIndex === activeShotTab) || shotsPlan[0];
  const activeDisplayPrompt =
    runMode === 'single'
      ? selectedShot?.prompt || gridPromptText
      : gridPromptText;
  const activeCameraSummary =
    (runMode === 'single' ? selectedShot?.cameraRuleText : '') || cameraDevice;
  const activeLightingSummary =
    (runMode === 'single' ? selectedShot?.lightingRuleText : '') || cameraLight;

  /** 构建严格 1-based 连续编号的 `@图1..@图N` 定序参考图清单，与后端真实传给模型的 `Refs` 数组 100% 一致 */
  const orderedRefs = useMemo<OrderedPromptRefItem[]>(() => {
    const mvMeta = (data?.multiview_meta ||
      data?.multiviewMeta ||
      {}) as Record<string, unknown>;
    const hasBack = Boolean(mvMeta.has_back);
    const items: OrderedPromptRefItem[] = [
      {
        tag: '@图1',
        title: isRecipeGridMode
          ? '16:9 商品多视图（0原图唯一真值锚点）'
          : '16:9 商品多视图锚点',
        role: hasBack ? '正/侧/背唯一实物真值' : '正/侧唯一实物真值（禁背面）',
        aspectRatio: '16 / 9',
        imageUrl: effectiveMultiviewUrl,
        badgeColor: 'blue',
      },
    ];
    if (isRecipeGridMode) {
      return items;
    }
    let nextIdx = 2;
    if (runMode === 'single') {
      const refSrc = (selectedShot?.personaRefSource || '').trim();
      const isStageAOrigin = refSrc === 'stage_a_live_origin';
      const anchorMatch = refSrc.match(/^shot_(\d+)_live_anchor$/);
      const anchorShotNo = anchorMatch?.[1]
        ? Number(anchorMatch[1])
        : data?.stage_a_anchor_shot || data?.stageAAnchorShot || 0;
      if (
        useVisualAssets &&
        !isObjectMode &&
        selectedShot?.includePersonaRef &&
        !isStageAOrigin &&
        effectivePersonaAnchorUrl
      ) {
        items.push({
          tag: `@图${nextIdx}`,
          title: `素人头肩锁脸 · ${[personaGender, personaAge].filter(Boolean).join('·') || personaTitle}`,
          role:
            anchorShotNo > 0
              ? `Stage B 裁取第${anchorShotNo}镜高清头肩特写跨镜锁脸`
              : 'Stage B 高清头肩特写跨镜锁脸',
          aspectRatio: '3 / 4',
          imageUrl: effectivePersonaAnchorUrl,
          badgeColor: 'cyan',
        });
        nextIdx += 1;
      }
      if (useVisualAssets && selectedShot?.poseUrl) {
        items.push({
          tag: `@图${nextIdx}`,
          title: isObjectMode
            ? `静物构图稿 · ${selectedShot.shotLabel}`
            : `动作线稿 · ${selectedShot.shotLabel}`,
          role: isObjectMode
            ? '仅锁摆放角度/比例与手持关系，禁抄体块外形'
            : '仅参考人体比例与姿势',
          aspectRatio: '3 / 4',
          imageUrl: selectedShot.poseUrl,
          badgeColor: isObjectMode ? 'gold' : 'purple',
        });
        nextIdx += 1;
      }
      const shotEnvUrl = (selectedShot?.envUrl || envUrl).trim();
      if (useVisualAssets && shotEnvUrl) {
        const viewSuffix = selectedShot?.viewIndex
          ? ` · 视角${selectedShot.viewIndex}`
          : '';
        items.push({
          tag: `@图${nextIdx}`,
          title: `纯净空镜 · ${envSheet?.title || envSheet?.catL3 || '场景'}${viewSuffix}`,
          role: selectedShot?.sceneGroupId
            ? `场景组 ${selectedShot.sceneGroupId} · 统一空间光影`
            : '统一空间透视与环境光',
          aspectRatio: '3 / 4',
          imageUrl: shotEnvUrl,
          badgeColor: 'green',
        });
      }
      return items;
    }

    // Grid 模式（按 @图1 多视图 + @图2～@图5 独立动作/构图线稿(左上→右下) + @图6～@图9 独立空镜(左上→右下) 直传）
    if (useVisualAssets && shotsPlan.some((s) => Boolean(s.poseUrl))) {
      items.push({
        tag: `@图${nextIdx}～@图${nextIdx + 3}`,
        title: isObjectMode
          ? '构图线稿 4 图（左上→右下）'
          : '动作线稿 4 图（左上→右下）',
        role: `对应左上(@图${nextIdx})、右上(@图${nextIdx + 1})、左下(@图${nextIdx + 2})、右下(@图${nextIdx + 3})`,
        aspectRatio: '3 / 4',
        imageUrl: shotsPlan[0]?.recomposedPoseUrl || shotsPlan[0]?.poseUrl,
        badgeColor: 'purple',
      });
      nextIdx += 4;
    }
    if (useVisualAssets && envUrl) {
      items.push({
        tag: `@图${nextIdx}～@图${nextIdx + 3}`,
        title: `场景空镜 4 图 · ${envSheet?.title || envSheet?.catL3 || '场景'}`,
        role: `对应左上(@图${nextIdx})、右上(@图${nextIdx + 1})、左下(@图${nextIdx + 2})、右下(@图${nextIdx + 3})`,
        aspectRatio: '3 / 4',
        imageUrl: shotsPlan[0]?.zoomedEnvUrl || envUrl,
        badgeColor: 'green',
      });
    }
    return items;
  }, [
    data?.multiview_meta,
    data?.multiviewMeta,
    isRecipeGridMode,
    effectiveMultiviewUrl,
    runMode,
    useVisualAssets,
    isObjectMode,
    selectedShot,
    effectivePersonaAnchorUrl,
    data?.stage_a_anchor_shot,
    data?.stageAAnchorShot,
    personaGender,
    personaAge,
    personaTitle,
    envUrl,
    envSheet?.title,
    envSheet?.catL3,
    shotsPlan,
  ]);

  const handleCopyPrompt = async (text: string, tip = 'Prompt 已复制') => {
    if (!text) return;
    try {
      await navigator.clipboard.writeText(text);
      message.success(tip);
    } catch {
      message.warning('复制失败，请手动选中文本复制');
    }
  };

  const handleCopyAllSinglePrompts = async () => {
    if (shotsPlan.length === 0) return;
    const combined = shotsPlan
      .map(
        (s) =>
          `=== 镜头 ${s.shotIndex}｜${s.shotLabel} (${s.shotScale}) ===\n${s.prompt || ''}`,
      )
      .join('\n\n');
    await handleCopyPrompt(combined, '4 镜头完整独立 Prompt 已复制到剪贴板');
  };

  return (
    <Modal
      centered
      width={980}
      open={open}
      onCancel={onClose}
      title={
        <Space size={8} wrap>
          <ExperimentOutlined style={{ color: token.colorPrimary }} />
          <span>图文 Prompt 编排联动预览（零费用预演）</span>
          {skuName && (
            <Text type="secondary" style={{ fontSize: 12.5, fontWeight: 400 }}>
              {skuName}
            </Text>
          )}
        </Space>
      }
      footer={
        <Flex justify="space-between" align="center" wrap="wrap" gap={8}>
          <Space size={12} wrap>
            <Segmented
              size="small"
              value={runMode}
              onChange={(v) => {
                const next = v === 'grid' ? 'grid' : 'single';
                setRunMode(next);
                onModeChange?.(next);
              }}
              options={[
                { label: '单图四镜 (Single)', value: 'single' },
                { label: '4K 四宫格 (Grid)', value: 'grid' },
              ]}
            />
            <Segmented
              size="small"
              value={activeEnvMode}
              onChange={(v) => {
                const next = v === 'single' ? 'single' : 'multi_angle';
                setActiveEnvMode(next);
                onEnvModeChange?.(next);
              }}
              options={[
                { label: '同景多视角轮换', value: 'multi_angle' },
                { label: '单张固定空镜', value: 'single' },
              ]}
            />
            <Space size={6}>
              <Text type="secondary" style={{ fontSize: 12.5 }}>
                {isRecipeGridMode ? '联动摄影剧本库' : '联动视觉资产库'}
              </Text>
              <Switch
                size="small"
                checked={useVisualAssets}
                onChange={setUseVisualAssets}
              />
            </Space>
            <Space size={4}>
              {[1, 2, 3, 4, 5].map((s) => (
                <Button
                  key={s}
                  size="small"
                  type={activeSlot === s ? 'primary' : 'default'}
                  onClick={() => setActiveSlot(s)}
                >
                  槽位 #{s}
                </Button>
              ))}
            </Space>
          </Space>
          <Space>
            {!mmMeta.skipped && activeDisplayPrompt && onApplyPrompt && (
              <Button
                onClick={() => {
                  onApplyPrompt(activeDisplayPrompt);
                  onClose();
                }}
              >
                填入当前提示词
              </Button>
            )}
            <Button type="primary" onClick={onClose}>
              关闭
            </Button>
          </Space>
        </Flex>
      }
    >
      {!skuId ? (
        <Empty description="当前草稿未绑定 SKU 记录，暂无法预览编排" />
      ) : isLoading ? (
        <Flex justify="center" align="center" style={{ padding: 48 }}>
          <Spin size="large" />
        </Flex>
      ) : error ? (
        <Alert
          type="error"
          showIcon
          title="获取 Prompt 编排预览失败"
          description={
            error instanceof Error ? error.message : '请确认后端服务已就绪'
          }
        />
      ) : !data ? (
        <Empty description="暂无编排数据" />
      ) : (
        <Flex vertical gap={12}>
          {/* 路由、部位域与 LoRA 概览 */}
          <Flex justify="space-between" align="center" wrap="wrap" gap={8}>
            <Space size={6} wrap>
              {bodyZoneMeta && (
                <Tag color={bodyZoneMeta.color} style={{ margin: 0 }}>
                  部位：{bodyZoneMeta.label}
                </Tag>
              )}
              {(data.fusion_mode ||
                data.fusionMode ||
                data.routeMode ||
                data.route_mode) && (
                <Tag
                  color={
                    isRecipeGridMode
                      ? 'magenta'
                      : hasStilllifePose
                        ? 'gold'
                        : 'blue'
                  }
                  style={{ margin: 0 }}
                >
                  {isRecipeGridMode
                    ? '剧本四宫格（1参考图 · 0原图）'
                    : hasStilllifePose
                      ? '三图融合 · 静物构图稿'
                      : `路由：${data.fusion_mode || data.fusionMode || data.routeMode || data.route_mode}`}
                </Tag>
              )}
              {(recipeTitleText || recipeUidText) && (
                <Tag color="purple" style={{ margin: 0 }}>
                  剧本：{recipeTitleText || recipeUidText}
                </Tag>
              )}
              {recipeToneKey && (
                <Tag color="geekblue" style={{ margin: 0 }}>
                  影调：{recipeToneKey}
                </Tag>
              )}
              {recipeSensorPreset && (
                <Tag color="cyan" style={{ margin: 0 }}>
                  微柔化：{recipeSensorPreset}
                </Tag>
              )}
              {isRecipeGridMode && (
                <Tag color="green" style={{ margin: 0 }}>
                  主力容灾：gpt-image-2 → seedream-v5.5 → v5-flash
                </Tag>
              )}
              <Tag
                color={
                  data.usedOrchestrator || data.used_orchestrator
                    ? 'green'
                    : 'default'
                }
                style={{ margin: 0 }}
              >
                {data.usedOrchestrator || data.used_orchestrator
                  ? `Skill 图文Prompt编排 ${data.version || 'v5.0.0'}`
                  : '兜底编排规则'}
              </Tag>
              {mmMeta.multimodalUsed && (
                <Tag
                  color="purple"
                  icon={<RobotOutlined />}
                  style={{ margin: 0 }}
                >
                  多模态看图重整合 · {mmMeta.promptGenModel || 'VLM'}
                </Tag>
              )}
              {data.orthogonal_direction?.name && (
                <Tag color="geekblue" style={{ margin: 0 }}>
                  {data.orthogonal_direction.code || `Slot ${activeSlot}`} ·{' '}
                  {data.orthogonal_direction.name}
                </Tag>
              )}
              {sampledColor?.hex && (
                <Tag style={{ margin: 0 }}>
                  <Space size={4}>
                    <span
                      style={{
                        display: 'inline-block',
                        width: 10,
                        height: 10,
                        borderRadius: 2,
                        background: sampledColor.hex,
                        border: '1px solid rgba(0,0,0,0.15)',
                      }}
                    />
                    <span>
                      主品采样 {sampledColor.hex} ({sampledColor.bucket || '-'})
                    </span>
                  </Space>
                </Tag>
              )}
              {lora?.role && (
                <Tag color="purple" style={{ margin: 0 }}>
                  LoRA：{lora.role}
                  {lora.recommended_scale !== undefined
                    ? ` (scale ${lora.recommended_scale})`
                    : ''}
                </Tag>
              )}
            </Space>
            <Button
              size="small"
              icon={<ReloadOutlined />}
              loading={isFetching}
              onClick={() => void refetch()}
            >
              重新编排
            </Button>
          </Flex>

          {mmMeta.skipped && (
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
                <Flex vertical gap={4}>
                  <span>
                    {mmMeta.skipReason ||
                      '当前商品与摄影剧本库暂未匹配，已自动跳过以防穿帮。'}
                  </span>
                  {mmMeta.productVisualFacts && (
                    <Text type="secondary" style={{ fontSize: 12 }}>
                      商品实看：{mmMeta.productVisualFacts}
                    </Text>
                  )}
                  {mmMeta.envVisualFacts && (
                    <Text type="secondary" style={{ fontSize: 12 }}>
                      场景核验：{mmMeta.envVisualFacts}
                    </Text>
                  )}
                </Flex>
              }
            />
          )}

          {!mmMeta.skipped &&
            (mmMeta.productVisualFacts || mmMeta.envVisualFacts) && (
              <Alert
                type="info"
                showIcon
                icon={<RobotOutlined />}
                title={`多模态看图实况${mmMeta.promptGenModel ? `（${mmMeta.promptGenModel}）` : ''}`}
                description={
                  <Flex vertical gap={3} style={{ fontSize: 12 }}>
                    {mmMeta.productVisualFacts && (
                      <div>
                        <strong>商品实看结构：</strong>
                        {mmMeta.productVisualFacts}
                      </div>
                    )}
                    {mmMeta.envVisualFacts && (
                      <div>
                        <strong>空镜实景事实：</strong>
                        {mmMeta.envVisualFacts}
                      </div>
                    )}
                  </Flex>
                }
              />
            )}

          {data.fallbackReason && (
            <Alert
              type="warning"
              showIcon
              title={`已触发降级逻辑：${data.fallbackReason}`}
            />
          )}

          {/* 定序参考图槽位栏：@图1..@图N 一目了然 */}
          <Card
            size="small"
            variant="outlined"
            style={{ borderRadius: 8 }}
            title={
              <Flex justify="space-between" align="center" wrap="wrap" gap={8}>
                <Space size={6}>
                  <PictureOutlined style={{ color: token.colorPrimary }} />
                  <span style={{ fontSize: 12.5 }}>
                    实际送入模型参考图定序（Prompt 内直接使用 @图1～@图
                    {orderedRefs.length} 数字引用）
                  </span>
                </Space>
                {!isObjectMode && !isRecipeGridMode && (
                  <Space size={8} wrap>
                    {personaExprRule && (
                      <Text
                        type="secondary"
                        style={{ fontSize: 11.5, fontWeight: 400 }}
                      >
                        表情规范：{personaExprRule}
                      </Text>
                    )}
                    <Button
                      size="small"
                      type="link"
                      icon={<FileTextOutlined />}
                      style={{ padding: 0, height: 'auto', fontSize: 11.5 }}
                      onClick={() => setPersonaModalOpen(true)}
                    >
                      素人骨相档案
                    </Button>
                  </Space>
                )}
              </Flex>
            }
            styles={{ body: { padding: 10 } }}
          >
            <Image.PreviewGroup>
              <Row gutter={[10, 10]}>
                {orderedRefs.map((refItem) => (
                  <Col
                    key={refItem.tag}
                    xs={12}
                    sm={Math.max(
                      6,
                      Math.floor(24 / Math.min(4, orderedRefs.length)),
                    )}
                  >
                    <div
                      style={{
                        borderRadius: 6,
                        border: `1px solid ${token.colorBorderSecondary}`,
                        background: token.colorFillQuaternary,
                        padding: 8,
                        height: '100%',
                      }}
                    >
                      <Flex
                        justify="space-between"
                        align="center"
                        style={{ marginBottom: 6 }}
                      >
                        <Tag
                          color={refItem.badgeColor}
                          style={{ margin: 0, fontWeight: 700, fontSize: 12 }}
                        >
                          {refItem.tag}
                        </Tag>
                        <Text
                          ellipsis
                          style={{
                            fontSize: 11.5,
                            fontWeight: 600,
                            maxWidth: '68%',
                          }}
                          title={refItem.title}
                        >
                          {refItem.title}
                        </Text>
                      </Flex>
                      <div
                        style={{
                          height: 116,
                          borderRadius: 4,
                          overflow: 'hidden',
                          background: '#ffffff',
                          border: `1px solid ${token.colorBorderSecondary}`,
                          display: 'flex',
                          alignItems: 'center',
                          justifyContent: 'center',
                        }}
                      >
                        {refItem.imageUrl ? (
                          <Image
                            src={buildJdThumbImageUrl(refItem.imageUrl)}
                            preview={{ src: buildJdImageUrl(refItem.imageUrl) }}
                            fallback={JD_IMAGE_FALLBACK_DATA_URI}
                            alt={refItem.title}
                            width="100%"
                            height="100%"
                            style={{ objectFit: 'contain', display: 'block' }}
                          />
                        ) : (
                          <Flex
                            vertical
                            align="center"
                            justify="center"
                            gap={4}
                            style={{
                              color: token.colorTextTertiary,
                              fontSize: 11,
                            }}
                          >
                            {refItem.tag === '@图2' && !isObjectMode ? (
                              <UserOutlined style={{ fontSize: 18 }} />
                            ) : (
                              <PictureOutlined style={{ fontSize: 18 }} />
                            )}
                            <span>{refItem.title}</span>
                          </Flex>
                        )}
                      </div>
                      <Text
                        type="secondary"
                        ellipsis
                        style={{
                          display: 'block',
                          fontSize: 11,
                          marginTop: 5,
                        }}
                        title={refItem.role}
                      >
                        {refItem.role}
                      </Text>
                    </div>
                  </Col>
                ))}
              </Row>
            </Image.PreviewGroup>

            {/* Single 模式 4 镜头切换器 */}
            {runMode === 'single' && shotsPlan.length > 0 && (
              <div
                style={{
                  marginTop: 10,
                  paddingTop: 10,
                  borderTop: `1px dashed ${token.colorBorderSecondary}`,
                }}
              >
                <Flex
                  justify="space-between"
                  align="center"
                  style={{ marginBottom: 6 }}
                >
                  <Text type="secondary" style={{ fontSize: 11.5 }}>
                    点击下方镜头查看对应 @图1～@图N 映射与独立 Prompt：
                  </Text>
                </Flex>
                <Row gutter={8}>
                  {shotsPlan.map((s) => {
                    const isSelected = activeShotTab === s.shotIndex;
                    return (
                      <Col span={6} key={`shot-sel-${s.shotIndex}`}>
                        <div
                          onClick={() => setActiveShotTab(s.shotIndex)}
                          style={{
                            borderRadius: 6,
                            padding: '6px 8px',
                            border: isSelected
                              ? `1.5px solid ${token.colorPrimary}`
                              : `1px solid ${token.colorBorderSecondary}`,
                            background: isSelected
                              ? token.colorPrimaryBg
                              : '#ffffff',
                            cursor: 'pointer',
                            transition: 'all 0.15s ease',
                          }}
                        >
                          <Flex justify="space-between" align="center" gap={4}>
                            <Text
                              strong={isSelected}
                              ellipsis
                              style={{ fontSize: 11.5 }}
                            >
                              {s.shotIndex}. {s.shotLabel}
                            </Text>
                            <Space size={3}>
                              {s.viewIndex && (
                                <Tag
                                  color="cyan"
                                  style={{
                                    margin: 0,
                                    fontSize: 10,
                                    lineHeight: '16px',
                                  }}
                                >
                                  {s.viewIndex}
                                </Tag>
                              )}
                              <Tag
                                color={
                                  isObjectMode
                                    ? 'gold'
                                    : s.includePersonaRef
                                      ? 'cyan'
                                      : 'default'
                                }
                                style={{
                                  margin: 0,
                                  fontSize: 10,
                                  lineHeight: '16px',
                                }}
                              >
                                {isObjectMode
                                  ? s.poseUrl
                                    ? '三图静物'
                                    : '器物'
                                  : s.includePersonaRef
                                    ? '锁脸'
                                    : '局部'}
                              </Tag>
                            </Space>
                          </Flex>
                          {(s.gazeMode ||
                            s.expressionVibe ||
                            formatPropTagLabel(s.propTag)) && (
                            <Flex gap={3} wrap="wrap" style={{ marginTop: 4 }}>
                              {s.gazeMode && (
                                <Tag
                                  color="purple"
                                  style={{
                                    margin: 0,
                                    fontSize: 10,
                                    lineHeight: '15px',
                                    paddingInline: 4,
                                  }}
                                >
                                  {formatGazeModeLabel(s.gazeMode)}
                                </Tag>
                              )}
                              {s.expressionVibe && (
                                <Tag
                                  color="magenta"
                                  style={{
                                    margin: 0,
                                    fontSize: 10,
                                    lineHeight: '15px',
                                    paddingInline: 4,
                                  }}
                                >
                                  {formatExpressionVibeLabel(s.expressionVibe)}
                                </Tag>
                              )}
                              {formatPropTagLabel(s.propTag) && (
                                <Tag
                                  color="gold"
                                  style={{
                                    margin: 0,
                                    fontSize: 10,
                                    lineHeight: '15px',
                                    paddingInline: 4,
                                  }}
                                >
                                  {formatPropTagLabel(s.propTag)}
                                </Tag>
                              )}
                            </Flex>
                          )}
                          {s.headAndGaze && (
                            <Text
                              type="secondary"
                              ellipsis={{
                                tooltip: `转头/视线：${s.headAndGaze}`,
                              }}
                              style={{
                                display: 'block',
                                fontSize: 10.5,
                                marginTop: 4,
                              }}
                            >
                              {s.headAndGaze}
                            </Text>
                          )}
                        </div>
                      </Col>
                    );
                  })}
                </Row>
              </div>
            )}
          </Card>

          {/* 部位自适应色卡 & 拆分的纯文本机位与光影规则 */}
          {(colorSwatches.length > 0 ||
            activeCameraSummary ||
            activeLightingSummary) && (
            <Card
              size="small"
              variant="outlined"
              style={{ borderRadius: 8 }}
              styles={{ body: { padding: '8px 12px' } }}
            >
              <Flex vertical gap={6}>
                {colorSwatches.length > 0 && (
                  <Flex align="center" gap={8} wrap="wrap">
                    <Space size={4}>
                      <BgColorsOutlined style={{ color: token.colorPrimary }} />
                      <Text strong style={{ fontSize: 12.5 }}>
                        {isObjectMode
                          ? '器物环境配色'
                          : colorRule?.title ||
                            colorRule?.label ||
                            '部位自适应配色'}
                        ：
                      </Text>
                    </Space>
                    {colorSwatches.map((c) => (
                      <Tag key={c.key} style={{ margin: 0, fontSize: 11.5 }}>
                        <Space size={4}>
                          <span
                            style={{
                              display: 'inline-block',
                              width: 10,
                              height: 10,
                              borderRadius: 2,
                              background: c.hex,
                              border: '1px solid rgba(0,0,0,0.15)',
                            }}
                          />
                          <span>
                            {c.label} {c.hex} {c.desc}
                          </span>
                        </Space>
                      </Tag>
                    ))}
                  </Flex>
                )}
                {(activeCameraSummary || activeLightingSummary) && (
                  <Flex wrap="wrap" gap={12} style={{ fontSize: 11.5 }}>
                    {activeCameraSummary && (
                      <Space
                        size={4}
                        style={{ color: token.colorTextSecondary }}
                      >
                        <CameraOutlined style={{ color: token.colorWarning }} />
                        <span>
                          <strong>机位规则：</strong>
                          {activeCameraSummary}
                        </span>
                      </Space>
                    )}
                    {activeLightingSummary && (
                      <Space
                        size={4}
                        style={{ color: token.colorTextSecondary }}
                      >
                        <BulbOutlined style={{ color: '#ea580c' }} />
                        <span>
                          <strong>光影规则：</strong>
                          {activeLightingSummary}
                        </span>
                      </Space>
                    )}
                  </Flex>
                )}
              </Flex>
            </Card>
          )}

          {/* 编排后生图 Prompt 原文（高亮 @图N） */}
          <Card
            size="small"
            variant="outlined"
            style={{ borderRadius: 8 }}
            styles={{ body: { padding: 12 } }}
          >
            <Flex
              justify="space-between"
              align="center"
              wrap="wrap"
              gap={8}
              style={{ marginBottom: 8 }}
            >
              <Space size={8} wrap>
                <Text strong style={{ fontSize: 13 }}>
                  {runMode === 'single'
                    ? `镜头 ${activeShotTab} 生图 Prompt 原文`
                    : '四宫格兼容生图 Prompt 原文'}
                </Text>
                {selectedShot?.poseFamily && runMode === 'single' && (
                  <Tag color="geekblue" style={{ margin: 0, fontSize: 11 }}>
                    动作族：{formatPoseFamilyLabel(selectedShot.poseFamily)}
                  </Tag>
                )}
                {selectedShot?.gazeMode && runMode === 'single' && (
                  <Tag color="purple" style={{ margin: 0, fontSize: 11 }}>
                    视线模式：{formatGazeModeLabel(selectedShot.gazeMode)}
                  </Tag>
                )}
                {selectedShot?.expressionVibe && runMode === 'single' && (
                  <Tag color="magenta" style={{ margin: 0, fontSize: 11 }}>
                    神态：
                    {formatExpressionVibeLabel(selectedShot.expressionVibe)}
                  </Tag>
                )}
                {formatPropTagLabel(selectedShot?.propTag) &&
                  runMode === 'single' && (
                    <Tag color="gold" style={{ margin: 0, fontSize: 11 }}>
                      道具：{formatPropTagLabel(selectedShot?.propTag)}
                    </Tag>
                  )}
                {selectedShot?.headAndGaze && runMode === 'single' && (
                  <Tag color="purple" style={{ margin: 0, fontSize: 11 }}>
                    视线：{selectedShot.headAndGaze}
                  </Tag>
                )}
                {selectedShot?.actionAndHands && runMode === 'single' && (
                  <Tag color="cyan" style={{ margin: 0, fontSize: 11 }}>
                    动作：{selectedShot.actionAndHands}
                  </Tag>
                )}
                {orderedRefs.map((m) => (
                  <Tag
                    key={`prompt-badge-${m.tag}`}
                    color={m.badgeColor}
                    style={{ margin: 0, fontSize: 11 }}
                  >
                    <strong>{m.tag}</strong> {m.title.replace(/^[^·]+·\s*/, '')}
                  </Tag>
                ))}
              </Space>
              <Space size={6}>
                {runMode === 'single' ? (
                  <>
                    <Button
                      size="small"
                      icon={<CopyOutlined />}
                      disabled={!selectedShot?.prompt}
                      onClick={() =>
                        void handleCopyPrompt(
                          selectedShot?.prompt || '',
                          `镜头 ${activeShotTab} Prompt 已复制`,
                        )
                      }
                    >
                      复制本镜头
                    </Button>
                    <Button
                      size="small"
                      icon={<CopyOutlined />}
                      disabled={shotsPlan.length === 0}
                      onClick={() => void handleCopyAllSinglePrompts()}
                    >
                      复制全部 4 镜
                    </Button>
                  </>
                ) : (
                  <Button
                    size="small"
                    icon={<CopyOutlined />}
                    disabled={!gridPromptText}
                    onClick={() => void handleCopyPrompt(gridPromptText)}
                  >
                    复制 Prompt
                  </Button>
                )}
              </Space>
            </Flex>
            <div
              data-testid="prompt-preview-content"
              style={{
                maxHeight: 240,
                overflowY: 'auto',
                padding: '10px 12px',
                borderRadius: 6,
                border: `1px solid ${token.colorBorderSecondary}`,
                background: token.colorFillQuaternary,
                color: token.colorText,
              }}
            >
              {renderHighlightedPromptLines(
                activeDisplayPrompt,
                token.colorPrimary,
                token.colorPrimaryBg,
              )}
            </div>
          </Card>
        </Flex>
      )}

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
    </Modal>
  );
};
