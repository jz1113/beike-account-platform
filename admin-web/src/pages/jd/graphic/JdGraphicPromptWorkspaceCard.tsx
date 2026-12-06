import {
  CodeOutlined,
  CopyOutlined,
  ExperimentOutlined,
  FileTextOutlined,
  ReloadOutlined,
  RobotOutlined,
  ThunderboltOutlined,
} from '@ant-design/icons';
import { useQuery } from '@tanstack/react-query';
import {
  Alert,
  App,
  Button,
  Flex,
  Image,
  Segmented,
  Skeleton,
  Space,
  Tag,
  Typography,
  theme,
} from 'antd';
import React, { useMemo, useState } from 'react';
import { buildJdImageUrl, jdApi } from '@/services/manage/jd';
import type {
  JdContentRecipeResponse,
  JdPreviewPromptResponse,
} from '@/services/manage/types';
import { JdPersonaMultiviewModal } from './JdPersonaMultiviewModal';
import {
  extractMultimodalMeta,
  extractNormalizedShotsPlan,
  formatAgeGroupLabel,
  formatExpressionVibeLabel,
  formatGazeModeLabel,
  formatGenderLabel,
  formatPoseFamilyLabel,
  formatPropTagLabel,
  getBodyZoneMeta,
  readStringField,
} from './jdVisualRecipeHelpers';

const { Text } = Typography;

export interface JdGraphicPromptWorkspaceCardProps {
  skuId?: number;
  contentId?: number;
  slotIndex: number;
  postMode?: 'single' | 'grid';
  envMode?: 'multi_angle' | 'single';
  orchestrateTriggered?: boolean;
  onTriggerOrchestrate?: () => void;
  onOpenPromptPreview?: () => void;
}

interface RefBadgeItem {
  tag: string;
  label: string;
  color: string;
}

function renderFormattedPromptContent(
  rawText: string,
  primaryColor: string,
  primaryBg: string,
) {
  const normalized = (rawText || '')
    .replace(/<Picture\s*(\d+)>/gi, '@图$1')
    .trim();
  if (!normalized) {
    return (
      <Text type="secondary" style={{ fontSize: 12.5 }}>
        （暂无可展示的 Prompt
        原文，可点击右上角「预演调试」实时生成或重新生成本槽位）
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
          lineHeight: 1.68,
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
 * 右栏宽屏「AI 编排提示词」工作台卡片：
 * 承接原本拥挤在左栏底部的 Prompt 检视区，置于右侧正文下方填补视觉留白，
 * 与上方 4 张 3:4 成图及左栏参考资产形成“上成图/文案 + 下底层 Prompt”对照布局。
 */
export const JdGraphicPromptWorkspaceCard: React.FC<
  JdGraphicPromptWorkspaceCardProps
> = ({
  skuId = 0,
  contentId,
  slotIndex,
  postMode = 'grid',
  envMode = 'multi_angle',
  orchestrateTriggered = true,
  onTriggerOrchestrate,
  onOpenPromptPreview,
}) => {
  const { token } = theme.useToken();
  const { message } = App.useApp();
  const [activeTab, setActiveTab] = useState<string>('shot_1');
  const [personaModalOpen, setPersonaModalOpen] = useState<boolean>(false);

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
    enabled: Boolean(contentId && contentId > 0),
    staleTime: 60_000,
    retry: false,
  });

  const shouldLoadPreview =
    skuId > 0 &&
    (!contentId || (recipeQuery.isFetched && !recipeQuery.data)) &&
    orchestrateTriggered;

  const previewQuery = useQuery<JdPreviewPromptResponse>({
    queryKey: [
      'jd-graphic-preview-prompt',
      skuId,
      slotIndex,
      true,
      postMode,
      envMode,
      undefined,
    ],
    queryFn: () =>
      jdApi.previewJdSkuPrompt(skuId, {
        slotIndex,
        useVisualAssets: true,
        mode: postMode,
        envMode,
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
  const isAwaitingOrchestrate =
    !isLoading && !isSavedRecipe && !previewQuery.data && !orchestrateTriggered;
  const mmMeta = useMemo(() => extractMultimodalMeta(data), [data]);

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

  const productMode = (data?.productMode || data?.product_mode || '').trim();
  const bodyZone = (data?.body_zone || data?.bodyZone || '').trim();
  const isObjectMode = productMode === 'object' || bodyZone === 'object';
  const bodyZoneMeta = getBodyZoneMeta(
    bodyZone || (isObjectMode ? 'object' : ''),
  );

  const shotsPlan = useMemo(() => extractNormalizedShotsPlan(data), [data]);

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
  const envTitle =
    (
      envSheet?.title ||
      envSheet?.catL3 ||
      envSheet?.cate3 ||
      envSheet?.scene_type ||
      ''
    ).trim() || '纯净场景空镜';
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
    ]
      .filter(Boolean)
      .join(' · ') ||
    readStringField(cameraCard as Record<string, unknown> | null, 'light');

  const copywritingPrompt = (
    data?.copywriting_prompt ||
    data?.copywritingPrompt ||
    ''
  ).trim();
  const copywritingInput = data?.copywriting_input || data?.copywritingInput;
  const gridPrompt = (
    data?.grid_prompt ||
    data?.gridPrompt ||
    data?.prompt ||
    ''
  ).trim();
  const runMode = (data?.mode || postMode || 'grid').toLowerCase();
  const hasSingleShots =
    runMode !== 'grid' && shotsPlan.some((s) => Boolean(s.prompt));
  const gridMasterUrl = (
    data?.grid_master_url ||
    data?.gridMasterUrl ||
    ''
  ).trim();
  const gridMasterSize = (
    data?.grid_master_size ||
    data?.gridMasterSize ||
    ''
  ).trim();

  const effectiveTab =
    !hasSingleShots && activeTab.startsWith('shot_') ? 'grid' : activeTab;

  const activeShot = useMemo(() => {
    const match = effectiveTab.match(/^shot_(\d)$/);
    if (!match) return null;
    const idx = Number(match[1]);
    return (
      shotsPlan.find((s) => s.shotIndex === idx) || shotsPlan[idx - 1] || null
    );
  }, [effectiveTab, shotsPlan]);

  /** 按实际传入该镜头的参考图（含人设图是否存在、线稿/空镜是否存在）计算连续 @图1..@图N 标签 */
  const activeRefBadges = useMemo<RefBadgeItem[]>(() => {
    if (effectiveTab === 'copy') return [];
    const list: RefBadgeItem[] = [
      { tag: '@图1', label: '16:9 商品多视图', color: 'blue' },
    ];
    let nextIdx = 2;
    if (effectiveTab === 'grid') {
      if (shotsPlan.some((s) => Boolean(s.poseUrl))) {
        list.push({
          tag: `@图${nextIdx}`,
          label: isObjectMode ? '2×2 构图线稿' : '2×2 动作线稿',
          color: 'purple',
        });
        nextIdx += 1;
      }
      if (envUrl) {
        list.push({
          tag: `@图${nextIdx}`,
          label: `2×2 ${envTitle}`,
          color: 'green',
        });
      }
      return list;
    }
    const refSrc = (activeShot?.personaRefSource || '').trim();
    const isStageAOrigin = refSrc === 'stage_a_live_origin';
    const anchorMatch = refSrc.match(/^shot_(\d+)_live_anchor$/);
    const anchorShotNo = anchorMatch?.[1]
      ? Number(anchorMatch[1])
      : data?.stage_a_anchor_shot || data?.stageAAnchorShot || 0;
    if (
      !isObjectMode &&
      activeShot?.includePersonaRef &&
      !isStageAOrigin &&
      effectivePersonaAnchorUrl
    ) {
      list.push({
        tag: `@图${nextIdx}`,
        label:
          anchorShotNo > 0
            ? `第${anchorShotNo}镜高清头肩锁脸 (${[personaGender, personaAge].filter(Boolean).join('·') || personaTitle})`
            : `素人头肩锁脸 (${[personaGender, personaAge].filter(Boolean).join('·') || personaTitle})`,
        color: 'cyan',
      });
      nextIdx += 1;
    }
    if (activeShot?.poseUrl) {
      list.push({
        tag: `@图${nextIdx}`,
        label: isObjectMode
          ? `静物构图稿 · ${activeShot.shotLabel}`
          : `线稿 · ${activeShot.shotLabel}`,
        color: isObjectMode ? 'gold' : 'purple',
      });
      nextIdx += 1;
    }
    const shotEnvUrl = (activeShot?.envUrl || envUrl).trim();
    if (shotEnvUrl) {
      const viewLabel = activeShot?.viewIndex
        ? ` · 视角${activeShot.viewIndex}`
        : '';
      list.push({
        tag: `@图${nextIdx}`,
        label: `${envTitle}${viewLabel}`,
        color: 'green',
      });
    }
    return list;
  }, [
    effectiveTab,
    isObjectMode,
    shotsPlan,
    envUrl,
    envTitle,
    activeShot,
    effectivePersonaAnchorUrl,
    data?.stage_a_anchor_shot,
    data?.stageAAnchorShot,
    personaGender,
    personaAge,
    personaTitle,
  ]);

  const activeContent = useMemo(() => {
    if (effectiveTab === 'copy') {
      const refLines = [
        `【执行模式】${runMode === 'single' ? 'Single 单图 4×4K 并发直出' : 'Grid 四宫格 2×2'} · 槽位 #${slotIndex}`,
        `【商品形态与部位】${isObjectMode ? 'object 户外器物' : 'wearable 穿戴'} · ${bodyZoneMeta?.label || bodyZone || '-'}`,
        cameraDevice ? `【机位规则】${cameraDevice}` : '',
        cameraLight ? `【光影规则】${cameraLight}` : '',
      ]
        .filter(Boolean)
        .join('\n');

      if (copywritingPrompt) {
        return `${refLines}\n\n【成篇文案提示词 / Copywriting Prompt】\n${copywritingPrompt}`;
      }
      if (copywritingInput) {
        return `${refLines}\n\n【文案输入契约 (copywriting_input)】\n${JSON.stringify(copywritingInput, null, 2)}`;
      }
      return `${refLines}\n\n（当前历史/手工稿件未记录完整文案生成 Prompt，点击「重生成本槽位」可按最新 Skill 规范重新落盘记录。）`;
    }
    if (effectiveTab === 'grid') {
      return gridPrompt;
    }
    return activeShot?.prompt || gridPrompt;
  }, [
    effectiveTab,
    runMode,
    slotIndex,
    isObjectMode,
    bodyZoneMeta?.label,
    bodyZone,
    cameraDevice,
    cameraLight,
    copywritingPrompt,
    copywritingInput,
    gridPrompt,
    activeShot,
  ]);

  const handleCopyCurrent = async () => {
    if (!activeContent) return;
    try {
      await navigator.clipboard.writeText(activeContent);
      message.success('已复制当前提示词内容');
    } catch {
      message.warning('复制失败，请手动选中文本复制');
    }
  };

  const handleCopyAllShots = async () => {
    if (shotsPlan.length === 0) return;
    const combined = shotsPlan
      .map(
        (s) =>
          `=== 镜头 ${s.shotIndex}｜${s.shotLabel}${s.shotScale ? ` (${s.shotScale})` : ''} ===\n${s.prompt || ''}`,
      )
      .join('\n\n');
    try {
      await navigator.clipboard.writeText(combined);
      message.success('4 镜头完整独立 Prompt 已复制到剪贴板');
    } catch {
      message.warning('复制失败，请手动选中复制');
    }
  };

  if (!skuId && !contentId) {
    return null;
  }

  const tabOptions = hasSingleShots
    ? [
        { label: '镜头 1', value: 'shot_1' },
        { label: '镜头 2', value: 'shot_2' },
        { label: '镜头 3', value: 'shot_3' },
        { label: '镜头 4', value: 'shot_4' },
        { label: '文案提示词', value: 'copy' },
      ]
    : [
        { label: '4K 四宫格提示词', value: 'grid' },
        { label: '文案提示词', value: 'copy' },
      ];

  return (
    <div
      data-testid="right-prompt-workspace-card"
      style={{
        marginTop: 18,
        paddingTop: 16,
        borderTop: `1px solid ${token.colorSplit}`,
        flex: 1,
        display: 'flex',
        flexDirection: 'column',
      }}
    >
      {/* 顶栏：标题 + Tab 切换 + 操作按钮 */}
      <Flex
        justify="space-between"
        align="center"
        wrap="wrap"
        gap={8}
        style={{ marginBottom: 10 }}
      >
        <Space size={8} wrap align="center">
          <Space size={5}>
            <CodeOutlined style={{ color: token.colorPrimary, fontSize: 13 }} />
            <Text strong style={{ fontSize: 13.5, color: token.colorText }}>
              AI 编排提示词
            </Text>
          </Space>
          {data ? (
            <>
              <Tag
                color={isSavedRecipe ? 'success' : 'processing'}
                style={{ margin: 0, fontSize: 11 }}
              >
                {isSavedRecipe ? '落盘配方' : '实时预演'}
              </Tag>
              <Tag
                color={runMode === 'grid' ? 'purple' : 'cyan'}
                style={{ margin: 0, fontSize: 11 }}
              >
                {runMode === 'grid' ? '4K 四宫格净切' : '4镜单图直出'}
              </Tag>
            </>
          ) : isAwaitingOrchestrate ? (
            <Tag color="default" style={{ margin: 0, fontSize: 11 }}>
              待执行编排
            </Tag>
          ) : null}
          {mmMeta.multimodalUsed && (
            <Tag
              color="purple"
              icon={<RobotOutlined />}
              style={{ margin: 0, fontSize: 11 }}
            >
              多模态看图重整合 · {mmMeta.promptGenModel || 'VLM'}
            </Tag>
          )}
          {!isAwaitingOrchestrate && !mmMeta.skipped && (
            <Segmented
              size="small"
              value={effectiveTab}
              onChange={(val) => setActiveTab(String(val))}
              options={tabOptions}
            />
          )}
        </Space>

        <Space size={4} wrap>
          {gridMasterUrl && (
            <div
              style={{
                display: 'inline-flex',
                alignItems: 'center',
                gap: 4,
                padding: '2px 8px',
                borderRadius: 6,
                border: `1px solid ${token.colorBorderSecondary}`,
                background: token.colorFillQuaternary,
              }}
            >
              <Image
                src={buildJdImageUrl(gridMasterUrl, { thumb: true })}
                alt="4K 四宫格母版"
                width={20}
                height={26}
                preview={{ src: buildJdImageUrl(gridMasterUrl) }}
                style={{
                  objectFit: 'cover',
                  borderRadius: 3,
                  cursor: 'pointer',
                  display: 'block',
                }}
              />
              <Text style={{ fontSize: 11, color: token.colorTextSecondary }}>
                4K 母版 ({gridMasterSize || '2×2'})
              </Text>
            </div>
          )}
          {!isSavedRecipe && Boolean(previewQuery.data) && (
            <Button
              size="small"
              type="text"
              icon={<ReloadOutlined spin={previewQuery.isFetching} />}
              disabled={previewQuery.isFetching}
              onClick={() => void previewQuery.refetch()}
            >
              重新编排
            </Button>
          )}
          {!isAwaitingOrchestrate && (
            <>
              <Button
                size="small"
                type="text"
                icon={<CopyOutlined />}
                disabled={!activeContent}
                onClick={() => void handleCopyCurrent()}
              >
                复制
              </Button>
              {hasSingleShots && effectiveTab !== 'copy' && (
                <Button
                  size="small"
                  type="text"
                  icon={<CopyOutlined />}
                  onClick={() => void handleCopyAllShots()}
                >
                  全部 4 镜
                </Button>
              )}
            </>
          )}
          {!isObjectMode && personaCard && (
            <Button
              size="small"
              type="link"
              icon={<FileTextOutlined />}
              onClick={() => setPersonaModalOpen(true)}
              style={{ paddingInline: 4 }}
            >
              素人骨相档案
            </Button>
          )}
          {onOpenPromptPreview && skuId > 0 && (
            <Button
              size="small"
              type="link"
              icon={<ExperimentOutlined />}
              onClick={onOpenPromptPreview}
              style={{ paddingInline: 4 }}
            >
              预演
            </Button>
          )}
        </Space>
      </Flex>

      {isLoading ? (
        <Skeleton active paragraph={{ rows: 4 }} title={false} />
      ) : isAwaitingOrchestrate ? (
        <Flex
          vertical
          align="center"
          justify="center"
          gap={10}
          data-testid="prompt-workspace-awaiting-orchestrate"
          style={{
            flex: 1,
            minHeight: 160,
            padding: '24px 16px',
            borderRadius: 10,
            border: `1px dashed ${token.colorBorder}`,
            background: token.colorFillQuaternary,
            textAlign: 'center',
          }}
        >
          <Text strong style={{ fontSize: 13.5, color: token.colorText }}>
            待执行 Prompt 编排
          </Text>
          <Text
            type="secondary"
            style={{ fontSize: 12.5, maxWidth: 460, lineHeight: 1.6 }}
          >
            打开商品页不再自动盲配提示词；确认左侧商品主图与类目后，可点击下方按钮按当前商品形态与视觉资产库执行精准编排。
          </Text>
          {onTriggerOrchestrate && (
            <Button
              type="primary"
              size="small"
              icon={<ThunderboltOutlined />}
              onClick={onTriggerOrchestrate}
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
            <Flex vertical gap={4}>
              <span>
                {mmMeta.skipReason ||
                  '当前商品使用环境与视觉资产库空镜不匹配，已自动跳过以防无效生图。'}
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
      ) : (
        <Flex vertical gap={8} style={{ flex: 1 }}>
          {(mmMeta.productVisualFacts || mmMeta.envVisualFacts) && (
            <div
              style={{
                padding: '7px 10px',
                borderRadius: 7,
                background: token.colorPrimaryBg,
                border: `1px solid ${token.colorPrimaryBorder}`,
                fontSize: 11.5,
                lineHeight: 1.5,
              }}
            >
              {mmMeta.productVisualFacts && (
                <div>
                  <Text strong style={{ fontSize: 11.5 }}>
                    商品外观实看：
                  </Text>
                  <Text style={{ fontSize: 11.5 }}>
                    {mmMeta.productVisualFacts}
                  </Text>
                </div>
              )}
              {mmMeta.envVisualFacts && (
                <div>
                  <Text strong style={{ fontSize: 11.5 }}>
                    空镜实景事实：
                  </Text>
                  <Text style={{ fontSize: 11.5 }}>
                    {mmMeta.envVisualFacts}
                  </Text>
                </div>
              )}
            </div>
          )}
          {activeRefBadges.length > 0 && (
            <Flex wrap="wrap" align="center" gap={6}>
              {activeShot && (
                <Tag color="geekblue" style={{ margin: 0, fontSize: 11.5 }}>
                  {activeShot.shotIndex}. {activeShot.shotLabel}
                  {!isObjectMode && (
                    <span>
                      {' '}
                      · {activeShot.includePersonaRef ? '锁脸出镜' : '无脸局部'}
                    </span>
                  )}
                </Tag>
              )}
              {activeShot?.zoomFactor && (
                <Tag color="gold" style={{ margin: 0, fontSize: 11 }}>
                  焦段：{activeShot.zoomFactor}
                  {activeShot.focalEquiv ? ` (${activeShot.focalEquiv})` : ''}
                </Tag>
              )}
              {activeShot?.compositionRule && (
                <Tag color="blue" style={{ margin: 0, fontSize: 11 }}>
                  构图：{activeShot.compositionRule}
                </Tag>
              )}
              {activeShot?.poseFamily && (
                <Tag color="geekblue" style={{ margin: 0, fontSize: 11 }}>
                  动作族：{formatPoseFamilyLabel(activeShot.poseFamily)}
                </Tag>
              )}
              {activeShot?.gazeMode && (
                <Tag color="purple" style={{ margin: 0, fontSize: 11 }}>
                  视线模式：{formatGazeModeLabel(activeShot.gazeMode)}
                </Tag>
              )}
              {activeShot?.expressionVibe && (
                <Tag color="magenta" style={{ margin: 0, fontSize: 11 }}>
                  神态：{formatExpressionVibeLabel(activeShot.expressionVibe)}
                </Tag>
              )}
              {formatPropTagLabel(activeShot?.propTag) && (
                <Tag color="gold" style={{ margin: 0, fontSize: 11 }}>
                  道具：{formatPropTagLabel(activeShot?.propTag)}
                </Tag>
              )}
              {activeShot?.headAndGaze && (
                <Tag color="purple" style={{ margin: 0, fontSize: 11 }}>
                  视线：{activeShot.headAndGaze}
                </Tag>
              )}
              {activeShot?.actionAndHands && (
                <Tag color="cyan" style={{ margin: 0, fontSize: 11 }}>
                  动作：{activeShot.actionAndHands}
                </Tag>
              )}
              {activeRefBadges.map((b) => (
                <Tag
                  key={`${b.tag}-${b.label}`}
                  color={b.color}
                  style={{ margin: 0, fontSize: 11 }}
                >
                  <strong>{b.tag}</strong> {b.label}
                </Tag>
              ))}
              {(activeShot?.cameraRuleText || cameraDevice) && (
                <Tag color="gold" style={{ margin: 0, fontSize: 11 }}>
                  机位：{activeShot?.cameraRuleText || cameraDevice}
                </Tag>
              )}
              {(activeShot?.lightingRuleText || cameraLight) && (
                <Tag color="orange" style={{ margin: 0, fontSize: 11 }}>
                  光影：{activeShot?.lightingRuleText || cameraLight}
                </Tag>
              )}
            </Flex>
          )}

          <div
            data-testid="right-prompt-content-box"
            style={{
              flex: 1,
              padding: '14px 16px',
              borderRadius: 10,
              border: `1px solid ${token.colorBorderSecondary}`,
              background: token.colorFillQuaternary,
              color: token.colorText,
              ...(effectiveTab === 'copy'
                ? { maxHeight: 560, overflowY: 'auto' as const }
                : {}),
            }}
          >
            {renderFormattedPromptContent(
              activeContent,
              token.colorPrimary,
              token.colorPrimaryBg,
            )}
          </div>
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
    </div>
  );
};
