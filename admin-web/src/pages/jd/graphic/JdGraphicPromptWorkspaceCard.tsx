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
  Tooltip,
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
  buildJdThumbImageUrl,
  JD_IMAGE_FALLBACK_DATA_URI,
  JdGridPreviewImage,
  JdImagePreviewGroup,
} from './JdSafeImage';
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
  /** 上游传入的 16:9 商品多视图 URL（用于抽屉内 @图1 参考图展示） */
  multiviewUrl?: string;
  /** 极简抽屉视图（对标图 13：顶部序号参考图 + 内联图文胶囊 + 总字数） */
  cleanTraceMode?: boolean;
  orchestrateTriggered?: boolean;
  onTriggerOrchestrate?: () => void;
  onOpenPromptPreview?: () => void;
}

interface RefBadgeItem {
  tag: string;
  label: string;
  color: string;
}

interface CleanRefThumbItem {
  index: number;
  label: string;
  quadLabel?: string;
  isLineDraft?: boolean;
  urls: string[];
}

interface CleanRefGroupItem {
  key: string;
  title: string;
  layout: 'single' | 'quad_2x2';
  isLineDraft?: boolean;
  items: CleanRefThumbItem[];
}

const QUAD_ORDER_LABELS = ['左上', '右上', '左下', '右下'] as const;

/** 将旧版 3-ref 四宫格 Prompt（@图2 拼图线稿 + @图3 拼图空镜）幂等升级为 1～9 独立序号映射 */
function upgradeLegacyGridPromptTo9Ref(
  rawPrompt: string,
  has4Poses: boolean,
  hasEnvs: boolean,
  isObjectMode: boolean,
): string {
  const trimmed = (rawPrompt || '').trim();
  if (!trimmed || (!has4Poses && !hasEnvs)) {
    return rawPrompt;
  }
  if (/(?:<Picture\s*|@图)[4-9]>?/i.test(trimmed)) {
    return rawPrompt;
  }
  if (!/@图2|<Picture\s*2>/i.test(trimmed)) {
    return rawPrompt;
  }
  let out = trimmed.replace(/<Picture\s*(\d+)>/gi, '@图$1');
  if (has4Poses && hasEnvs) {
    const poseKindDesc = isObjectMode
      ? '静物构图与三分几何线稿'
      : '构图与动作线稿';
    out = out
      .replaceAll(
        '@图2 为 2×2 四象限动作骨骼与三分构图导引（四象限分别锁死对应格子的全身/半身画幅占比与四肢骨骼姿态，成片绝不保留黑线条或取景框）',
        `@图2、@图3、@图4、@图5 依次对应左上格、右上格、左下格、右下格的 4 张独立${poseKindDesc}（分别锁死对应格子的画幅占比与姿态构图，成片绝不保留黑线条或取景框）`,
      )
      .replaceAll(
        '@图3 为同一真实地点的 2×2 四视角纯净户外空镜（四象限分别对齐对应格子的实景地形透视、背景材质与自然光线方向，严禁出现白边文字）',
        '@图6、@图7、@图8、@图9 依次对应左上格、右上格、左下格、右下格的 4 张独立实景纯净空镜（分别对齐对应格子的实景地形透视、背景材质与自然光线方向，严禁出现白边文字）',
      )
      .replaceAll('严格对齐@图3（', '严格对齐 @图6～@图9（')
      .replaceAll(
        '四格分镜严格对应 @图2 与 @图3 的四个象限位置（100% 满幅铺满至格子最边缘）：',
        '四格分镜严格按【左上 → 右上 → 左下 → 右下】顺序逐格一对一锁定对应线稿（@图2～@图5）与实景空镜（@图6～@图9），100% 满幅铺满至格子最边缘：',
      );
    const headers = ['1. 左上格', '2. 右上格', '3. 左下格', '4. 右下格'];
    out = out
      .split('\n')
      .map((line) => {
        for (let qi = 0; qi < 4; qi += 1) {
          if (line.startsWith(headers[qi])) {
            return line
              .replaceAll(
                '@图2 对应象限骨架',
                `@图${2 + qi}（${QUAD_ORDER_LABELS[qi]}线稿）构图骨架`,
              )
              .replaceAll(
                '@图3 对应象限背景',
                `@图${6 + qi}（${QUAD_ORDER_LABELS[qi]}空镜）实景背景`,
              );
          }
        }
        return line;
      })
      .join('\n');
    return out;
  }
  if (has4Poses) {
    const poseKindDesc = isObjectMode
      ? '静物构图与三分几何线稿'
      : '构图与动作线稿';
    out = out
      .replaceAll(
        '@图2 为 2×2 四象限动作骨骼与三分构图导引（四象限分别锁死对应格子的全身/半身画幅占比与四肢骨骼姿态，成片绝不保留黑线条或取景框）',
        `@图2、@图3、@图4、@图5 依次对应左上格、右上格、左下格、右下格的 4 张独立${poseKindDesc}（分别锁死对应格子的画幅占比与姿态构图，成片绝不保留黑线条或取景框）`,
      )
      .replaceAll(
        '四格分镜严格对应 @图2 的四个象限位置（100% 满幅铺满至格子最边缘）：',
        '四格分镜严格按【左上 → 右上 → 左下 → 右下】顺序逐格一对一锁定对应线稿（@图2～@图5），100% 满幅铺满至格子最边缘：',
      );
    const headers = ['1. 左上格', '2. 右上格', '3. 左下格', '4. 右下格'];
    out = out
      .split('\n')
      .map((line) => {
        for (let qi = 0; qi < 4; qi += 1) {
          if (line.startsWith(headers[qi])) {
            return line.replaceAll(
              '@图2 对应象限骨架',
              `@图${2 + qi}（${QUAD_ORDER_LABELS[qi]}线稿）构图骨架`,
            );
          }
        }
        return line;
      })
      .join('\n');
    return out;
  }
  if (hasEnvs) {
    out = out
      .replaceAll(
        '@图2 为同一真实地点的 2×2 四视角纯净户外空镜（四象限分别对齐对应格子的实景地形透视、背景材质与自然光线方向，严禁出现白边文字）',
        '@图2、@图3、@图4、@图5 依次对应左上格、右上格、左下格、右下格的 4 张独立实景纯净空镜（分别对齐对应格子的实景地形透视、背景材质与自然光线方向，严禁出现白边文字）',
      )
      .replaceAll('严格对齐@图2（', '严格对齐 @图2～@图5（')
      .replaceAll(
        '四格分镜严格对应 @图2 的四个象限背景位置（100% 满幅铺满至格子最边缘）：',
        '四格分镜严格按【左上 → 右上 → 左下 → 右下】顺序逐格一对一锁定对应实景空镜（@图2～@图5），100% 满幅铺满至格子最边缘：',
      );
    const headers = ['1. 左上格', '2. 右上格', '3. 左下格', '4. 右下格'];
    out = out
      .split('\n')
      .map((line) => {
        for (let qi = 0; qi < 4; qi += 1) {
          if (line.startsWith(headers[qi])) {
            return line.replaceAll(
              '@图2 对应象限背景',
              `@图${2 + qi}（${QUAD_ORDER_LABELS[qi]}空镜）实景背景`,
            );
          }
        }
        return line;
      })
      .join('\n');
  }
  return out;
}

function renderFormattedPromptContent(
  rawText: string,
  primaryColor: string,
  primaryBg: string,
  cleanRefMap?: Map<number, CleanRefThumbItem>,
  fillBg?: string,
  borderColor?: string,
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
    const parts = line.split(/(@图\d+|【[^】]+】|\*\*[^*]+\*\*)/g);
    const seenParts = new Map<string, number>();
    return (
      <div
        key={`line-${lineKey}`}
        style={{
          fontSize: 12.5,
          lineHeight: cleanRefMap ? 1.78 : 1.68,
          fontWeight: cleanRefMap ? 400 : isSectionHeader ? 600 : 400,
          marginTop: isSectionHeader ? 6 : 0,
        }}
      >
        {parts.map((part) => {
          const pCount = (seenParts.get(part) || 0) + 1;
          seenParts.set(part, pCount);
          const partKey = `${lineKey}-${part}-${pCount}`;
          if (cleanRefMap && /^(【[^】]+】|\*\*[^*]+\*\*)$/.test(part)) {
            return (
              <strong key={`hdr-${partKey}`} style={{ fontWeight: 600 }}>
                {part.replace(/^\*\*|\*\*$/g, '')}
              </strong>
            );
          }
          const refMatch = part.match(/^@图(\d+)$/);
          if (refMatch) {
            const refNo = Number(refMatch[1]);
            const refMeta = cleanRefMap?.get(refNo);
            if (cleanRefMap) {
              const firstThumb = refMeta?.urls?.[0];
              return (
                <Tooltip
                  key={`ref-${partKey}`}
                  title={
                    refMeta
                      ? `图片 ${refNo} · ${refMeta.label}`
                      : `图片 ${refNo}`
                  }
                >
                  <span
                    style={{
                      display: 'inline-flex',
                      alignItems: 'center',
                      gap: 5,
                      padding: firstThumb ? '1px 8px 1px 4px' : '1px 7px',
                      margin: '0 3px',
                      borderRadius: 6,
                      verticalAlign: 'middle',
                      fontSize: 12,
                      fontWeight: 500,
                      color: 'inherit',
                      background: fillBg || 'rgba(15, 23, 42, 0.06)',
                      border: `1px solid ${borderColor || 'rgba(15, 23, 42, 0.12)'}`,
                    }}
                  >
                    {firstThumb && (
                      <img
                        src={buildJdThumbImageUrl(firstThumb)}
                        alt=""
                        style={{
                          width: 16,
                          height: 16,
                          borderRadius: 3,
                          objectFit: refMeta?.isLineDraft ? 'contain' : 'cover',
                          background: refMeta?.isLineDraft
                            ? '#ffffff'
                            : undefined,
                          filter: refMeta?.isLineDraft
                            ? 'contrast(1.35)'
                            : undefined,
                          display: 'block',
                          flexShrink: 0,
                        }}
                      />
                    )}
                    <span>
                      图片 {refNo}
                      {refMeta?.quadLabel ? `·${refMeta.quadLabel}` : ''}
                    </span>
                  </span>
                </Tooltip>
              );
            }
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

interface CleanPromptTheme {
  textColor: string;
  secondaryTextColor: string;
  tagBg: string;
  blockBg: string;
  cardBg: string;
  borderColor: string;
  primaryBorderColor: string;
}

const PROMPT_READER_FONT_FAMILY =
  '-apple-system, BlinkMacSystemFont, "PingFang SC", "Hiragino Sans GB", "Microsoft YaHei", system-ui, sans-serif';

function renderInlineWithRefs(
  text: string,
  keyPrefix: string,
  cleanRefMap: Map<number, CleanRefThumbItem>,
  themePalette: CleanPromptTheme,
): React.ReactNode {
  const parts = text.split(/(@图\d+)/g);
  const seenParts = new Map<string, number>();
  return parts.map((part) => {
    const pCount = (seenParts.get(part) || 0) + 1;
    seenParts.set(part, pCount);
    const partKey = `${keyPrefix}-${part}-${pCount}`;
    const refMatch = part.match(/^@图(\d+)$/);
    if (refMatch) {
      const refNo = Number(refMatch[1]);
      const refMeta = cleanRefMap.get(refNo);
      const firstThumb = refMeta?.urls?.[0];
      return (
        <Tooltip
          key={`ref-${partKey}`}
          title={refMeta ? `图片 ${refNo} · ${refMeta.label}` : `图片 ${refNo}`}
        >
          <span
            style={{
              display: 'inline-flex',
              alignItems: 'center',
              gap: 5,
              padding: firstThumb ? '1px 8px 1px 4px' : '1px 7px',
              margin: '0 3px',
              borderRadius: 6,
              verticalAlign: 'middle',
              fontSize: 12.5,
              lineHeight: '20px',
              fontWeight: 500,
              color: themePalette.textColor,
              background: themePalette.cardBg,
              border: `1px solid ${themePalette.borderColor}`,
              boxShadow: '0 1px 2px rgba(15, 23, 42, 0.04)',
            }}
          >
            {firstThumb && (
              <img
                src={buildJdThumbImageUrl(firstThumb)}
                alt=""
                style={{
                  width: 16,
                  height: 16,
                  borderRadius: 4,
                  objectFit: refMeta?.isLineDraft ? 'contain' : 'cover',
                  background: refMeta?.isLineDraft ? '#ffffff' : undefined,
                  filter: refMeta?.isLineDraft ? 'contrast(1.35)' : undefined,
                  display: 'block',
                  flexShrink: 0,
                }}
              />
            )}
            <span>
              图片 {refNo}
              {refMeta?.quadLabel ? `·${refMeta.quadLabel}` : ''}
            </span>
          </span>
        </Tooltip>
      );
    }
    return <React.Fragment key={`txt-${partKey}`}>{part}</React.Fragment>;
  });
}

function renderCleanPromptDocument(
  rawText: string,
  cleanRefMap: Map<number, CleanRefThumbItem>,
  themePalette: CleanPromptTheme,
) {
  const normalized = (rawText || '')
    .replace(/<Picture\s*(\d+)>/gi, '@图$1')
    .trim();
  if (!normalized) {
    return (
      <Text type="secondary" style={{ fontSize: 13 }}>
        （暂无可展示的 Prompt
        原文，可点击右上角「预演调试」实时生成或重新生成本槽位）
      </Text>
    );
  }

  const rawLines = normalized.split('\n');
  const segments: string[] = [];
  for (const line of rawLines) {
    const trimmed = line.trim();
    if (!trimmed) continue;
    const subParagraphs = trimmed
      .replace(/([；;。])\s*(?=【[^】]{2,28}】[：:])/g, '$1\n')
      .replace(
        /([。；;])\s*(?=(?:机位焦段规则|光影色温规则)[^：:\n]{0,24}[：:])/g,
        '$1\n',
      )
      .split('\n')
      .map((s) => s.trim())
      .filter(Boolean);
    for (const sub of subParagraphs) {
      segments.push(sub);
    }
  }

  const seenSegments = new Map<string, number>();

  return (
    <div
      style={{
        display: 'flex',
        flexDirection: 'column',
        gap: 10,
        fontFamily: PROMPT_READER_FONT_FAMILY,
        fontSize: 13.5,
        lineHeight: 1.85,
        letterSpacing: '0.012em',
        fontWeight: 400,
        color: themePalette.secondaryTextColor,
        wordBreak: 'break-word',
      }}
    >
      {segments.map((seg) => {
        const count = (seenSegments.get(seg) || 0) + 1;
        seenSegments.set(seg, count);
        const segKey = `${seg.slice(0, 24)}-${count}`;

        const pureHeaderMatch = seg.match(/^【([^】]+)】$/);
        if (pureHeaderMatch) {
          return (
            <div
              key={`hdr-only-${segKey}`}
              style={{
                marginTop: 4,
                fontSize: 13.5,
                fontWeight: 600,
                color: themePalette.textColor,
              }}
            >
              {pureHeaderMatch[1]}
            </div>
          );
        }

        const moduleMatch = seg.match(/^【([^】]{2,28})】[：:]\s*(.+)$/);
        if (moduleMatch) {
          const [, headerTitle, restBody] = moduleMatch;
          return (
            <div key={`mod-${segKey}`}>
              <span
                style={{
                  display: 'inline-block',
                  padding: '1px 8px',
                  marginRight: 8,
                  borderRadius: 6,
                  background: themePalette.tagBg,
                  color: themePalette.textColor,
                  fontSize: 12.5,
                  fontWeight: 600,
                  lineHeight: '21px',
                  verticalAlign: 'baseline',
                }}
              >
                {headerTitle}
              </span>
              {renderInlineWithRefs(
                restBody,
                segKey,
                cleanRefMap,
                themePalette,
              )}
            </div>
          );
        }

        const shotMatch = seg.match(
          /^([1-4][.、]\s*[^：:\n]{2,120}[：:])\s*(.+)$/,
        );
        if (shotMatch) {
          const [, shotHeader, shotBody] = shotMatch;
          return (
            <div
              key={`shot-${segKey}`}
              style={{
                padding: '9px 12px',
                borderRadius: 8,
                background: themePalette.blockBg,
                borderLeft: `3px solid ${themePalette.primaryBorderColor}`,
              }}
            >
              <strong
                style={{
                  fontWeight: 600,
                  color: themePalette.textColor,
                  marginRight: 4,
                }}
              >
                {shotHeader}
              </strong>
              {renderInlineWithRefs(
                shotBody,
                segKey,
                cleanRefMap,
                themePalette,
              )}
            </div>
          );
        }

        const leadRuleMatch = seg.match(
          /^((?:机位焦段规则|光影色温规则|最终成片要求)[^：:\n]{0,28}[：:])\s*(.+)$/,
        );
        if (leadRuleMatch) {
          const [, lead, rest] = leadRuleMatch;
          return (
            <div key={`rule-${segKey}`}>
              <strong
                style={{
                  fontWeight: 600,
                  color: themePalette.textColor,
                  marginRight: 4,
                }}
              >
                {lead}
              </strong>
              {renderInlineWithRefs(rest, segKey, cleanRefMap, themePalette)}
            </div>
          );
        }

        if (/^四格分镜严格对应.+[：:]$/.test(seg)) {
          return (
            <div
              key={`shot-lead-${segKey}`}
              style={{
                fontWeight: 600,
                color: themePalette.textColor,
                marginTop: 4,
              }}
            >
              {renderInlineWithRefs(seg, segKey, cleanRefMap, themePalette)}
            </div>
          );
        }

        return (
          <div key={`p-${segKey}`}>
            {renderInlineWithRefs(seg, segKey, cleanRefMap, themePalette)}
          </div>
        );
      })}
    </div>
  );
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
  multiviewUrl,
  cleanTraceMode = false,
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

  const rawRouteMode = (
    data?.routeMode ||
    data?.route_mode ||
    data?.fusion_mode ||
    data?.fusionMode ||
    ''
  ).trim();
  const dataRec = (data || {}) as Record<string, unknown>;
  const recipeUidText = readStringField(dataRec, 'recipe_uid', 'recipeUid');
  const recipeTitleText = readStringField(
    dataRec,
    'recipe_title',
    'recipeTitle',
  );
  const recipeToneKey = readStringField(dataRec, 'tone_key', 'toneKey');
  const recipeSensorPreset = readStringField(
    dataRec,
    'sensor_preset',
    'sensorPreset',
  );
  const isRecipeGridMode =
    rawRouteMode.toLowerCase().includes('recipe-grid') ||
    Boolean(recipeUidText);

  const effectiveTab =
    (!hasSingleShots && activeTab.startsWith('shot_')) ||
    (activeTab === 'master' && !gridMasterUrl)
      ? 'grid'
      : activeTab;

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
      const hasPoses = shotsPlan.some((s) => Boolean(s.poseUrl));
      if (hasPoses) {
        list.push({
          tag: `@图${nextIdx}～@图${nextIdx + 3}`,
          label: isObjectMode
            ? '构图线稿 (左上/右上/左下/右下)'
            : '动作线稿 (左上/右上/左下/右下)',
          color: 'purple',
        });
        nextIdx += 4;
      }
      if (
        envUrl ||
        shotsPlan.some((s) => Boolean(s.zoomedEnvUrl || s.envUrl))
      ) {
        list.push({
          tag: `@图${nextIdx}～@图${nextIdx + 3}`,
          label: `${envTitle} (左上/右上/左下/右下)`,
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
      const has4Poses =
        shotsPlan
          .slice(0, 4)
          .filter((s) => Boolean(s.recomposedPoseUrl || s.poseUrl)).length ===
        4;
      const hasEnvs =
        Boolean(envUrl) ||
        shotsPlan.some((s) => Boolean(s.zoomedEnvUrl || s.envUrl));
      return upgradeLegacyGridPromptTo9Ref(
        gridPrompt,
        has4Poses,
        hasEnvs,
        isObjectMode,
      );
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

  const resolvedMultiviewUrl = (
    multiviewUrl ||
    data?.multiviewUrl ||
    data?.multiview_url ||
    ''
  ).trim();

  const cleanRefGroups = useMemo<CleanRefGroupItem[]>(() => {
    const groups: CleanRefGroupItem[] = [
      {
        key: 'multiview',
        title: isRecipeGridMode
          ? '1 · 商品多视图（0原图唯一真值锚点）'
          : '1 · 商品多视图',
        layout: 'single',
        items: [
          {
            index: 1,
            label: isRecipeGridMode ? '商品多视图(唯一参考)' : '商品多视图',
            urls: resolvedMultiviewUrl ? [resolvedMultiviewUrl] : [],
          },
        ],
      },
    ];
    if (isRecipeGridMode) {
      return groups;
    }
    let nextIdx = 2;
    if (effectiveTab === 'grid') {
      const poseUrls = shotsPlan
        .slice(0, 4)
        .map((s) => (s.recomposedPoseUrl || s.poseUrl || '').trim())
        .filter(Boolean);
      const poseLabel = isObjectMode ? '构图线稿' : '动作线稿';
      if (poseUrls.length >= 4) {
        const startIdx = nextIdx;
        groups.push({
          key: 'pose_quad',
          title: `${startIdx}～${startIdx + 3} · ${poseLabel}（2×2 左上→右下）`,
          layout: 'quad_2x2',
          isLineDraft: true,
          items: poseUrls.slice(0, 4).map((url, qIdx) => ({
            index: startIdx + qIdx,
            label: `${poseLabel}·${QUAD_ORDER_LABELS[qIdx]}`,
            quadLabel: QUAD_ORDER_LABELS[qIdx],
            isLineDraft: true,
            urls: [url],
          })),
        });
        nextIdx += 4;
      } else if (poseUrls.length > 0) {
        groups.push({
          key: 'pose_single',
          title: `${nextIdx} · ${poseLabel}`,
          layout: 'single',
          isLineDraft: true,
          items: [
            {
              index: nextIdx,
              label: poseLabel,
              isLineDraft: true,
              urls: poseUrls,
            },
          ],
        });
        nextIdx += 1;
      }

      const rawZoomed = shotsPlan
        .slice(0, 4)
        .map((s) => (s.zoomedEnvUrl || s.envUrl || envUrl || '').trim());
      const nonEmptyEnvs = rawZoomed.filter(Boolean);
      if (nonEmptyEnvs.length > 0) {
        const envFour =
          rawZoomed.length >= 4 && nonEmptyEnvs.length >= 4
            ? rawZoomed.slice(0, 4)
            : [0, 1, 2, 3].map(
                (qIdx) =>
                  rawZoomed[qIdx] || nonEmptyEnvs[qIdx % nonEmptyEnvs.length],
              );
        const envStart = nextIdx;
        groups.push({
          key: 'env_quad',
          title: `${envStart}～${envStart + 3} · ${envTitle}（2×2 左上→右下）`,
          layout: 'quad_2x2',
          items: envFour.map((url, qIdx) => ({
            index: envStart + qIdx,
            label: `${envTitle}·${QUAD_ORDER_LABELS[qIdx]}`,
            quadLabel: QUAD_ORDER_LABELS[qIdx],
            urls: [url],
          })),
        });
      }
      return groups;
    }

    const refSrc = (activeShot?.personaRefSource || '').trim();
    const isStageAOrigin = refSrc === 'stage_a_live_origin';
    if (
      !isObjectMode &&
      activeShot?.includePersonaRef &&
      !isStageAOrigin &&
      effectivePersonaAnchorUrl
    ) {
      groups.push({
        key: 'persona_anchor',
        title: `${nextIdx} · 素人头肩锁脸`,
        layout: 'single',
        items: [
          {
            index: nextIdx,
            label: '素人头肩锁脸',
            urls: [effectivePersonaAnchorUrl],
          },
        ],
      });
      nextIdx += 1;
    }
    const shotPoseUrl = (
      activeShot?.recomposedPoseUrl ||
      activeShot?.poseUrl ||
      ''
    ).trim();
    if (shotPoseUrl) {
      const shotPoseLabel = isObjectMode ? '静物构图稿' : '动作线稿';
      groups.push({
        key: 'shot_pose',
        title: `${nextIdx} · ${shotPoseLabel}`,
        layout: 'single',
        isLineDraft: true,
        items: [
          {
            index: nextIdx,
            label: shotPoseLabel,
            isLineDraft: true,
            urls: [shotPoseUrl],
          },
        ],
      });
      nextIdx += 1;
    }
    const shotEnvUrl = (
      activeShot?.zoomedEnvUrl ||
      activeShot?.envUrl ||
      envUrl
    ).trim();
    if (shotEnvUrl) {
      groups.push({
        key: 'shot_env',
        title: `${nextIdx} · ${envTitle}`,
        layout: 'single',
        items: [
          {
            index: nextIdx,
            label: envTitle,
            urls: [shotEnvUrl],
          },
        ],
      });
    }
    return groups;
  }, [
    isRecipeGridMode,
    resolvedMultiviewUrl,
    effectiveTab,
    shotsPlan,
    isObjectMode,
    envUrl,
    envTitle,
    activeShot,
    effectivePersonaAnchorUrl,
  ]);

  const cleanRefThumbs = useMemo<CleanRefThumbItem[]>(() => {
    const out: CleanRefThumbItem[] = [];
    for (const grp of cleanRefGroups) {
      for (const item of grp.items) {
        out.push(item);
      }
    }
    return out;
  }, [cleanRefGroups]);

  const cleanRefMap = useMemo(() => {
    const map = new Map<number, CleanRefThumbItem>();
    for (const item of cleanRefThumbs) {
      map.set(item.index, item);
    }
    return map;
  }, [cleanRefThumbs]);

  const cleanPreviewUrls = useMemo(() => {
    const urls: string[] = [];
    for (const item of cleanRefThumbs) {
      for (const u of item.urls) {
        if (u && !urls.includes(u)) urls.push(u);
      }
    }
    return urls;
  }, [cleanRefThumbs]);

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

  if (cleanTraceMode) {
    const visibleRefGroups =
      effectiveTab === 'copy' || effectiveTab === 'master'
        ? []
        : cleanRefGroups;
    const contentCharCount = activeContent.replace(/\s+/g, '').length;
    const cleanTabOptions = hasSingleShots
      ? [
          { label: '镜头 1', value: 'shot_1' },
          { label: '镜头 2', value: 'shot_2' },
          { label: '镜头 3', value: 'shot_3' },
          { label: '镜头 4', value: 'shot_4' },
          { label: '文案提示词', value: 'copy' },
        ]
      : [
          { label: '四宫格提示词', value: 'grid' },
          { label: '文案提示词', value: 'copy' },
        ];
    if (gridMasterUrl) {
      cleanTabOptions.push({ label: '4K 生成母版', value: 'master' });
    }

    return (
      <div
        data-testid="right-prompt-workspace-card"
        style={{ display: 'flex', flexDirection: 'column', gap: 12 }}
      >
        <Flex justify="space-between" align="center" wrap="wrap" gap={10}>
          {effectiveTab === 'master' ? (
            <Space size={6} align="center">
              <Text strong style={{ fontSize: 13, color: token.colorText }}>
                切图前 2×2 四宫格生成母版
              </Text>
              {gridMasterSize && (
                <Tag color="blue" style={{ margin: 0, fontSize: 11 }}>
                  {gridMasterSize}
                </Tag>
              )}
            </Space>
          ) : effectiveTab === 'copy' ? (
            <Text strong style={{ fontSize: 13, color: token.colorText }}>
              种草图文文案生成提示词
            </Text>
          ) : (
            <Text strong style={{ fontSize: 13, color: token.colorText }}>
              {effectiveTab === 'grid'
                ? '四宫格生图提示词与输入参考素材'
                : '单镜生图提示词与输入参考素材'}
            </Text>
          )}

          <Space size={6} wrap>
            {!isAwaitingOrchestrate && !mmMeta.skipped && (
              <Segmented
                size="small"
                value={effectiveTab}
                onChange={(val) => setActiveTab(String(val))}
                options={cleanTabOptions}
              />
            )}
            {effectiveTab !== 'master' && !isAwaitingOrchestrate && (
              <Button
                size="small"
                icon={<CopyOutlined />}
                disabled={!activeContent}
                onClick={() => void handleCopyCurrent()}
              >
                复制
              </Button>
            )}
          </Space>
        </Flex>

        {visibleRefGroups.length > 0 &&
          (() => {
            const hasAnyQuadGroup = visibleRefGroups.some(
              (g) => g.layout === 'quad_2x2' && g.items.length === 4,
            );
            const groupTargetH = hasAnyQuadGroup ? 132 : 80;
            const multiviewW = Math.round((groupTargetH * 16) / 9);
            const singleW = Math.round((groupTargetH * 3) / 4);
            return (
              <JdImagePreviewGroup rawUrls={cleanPreviewUrls}>
                <Flex gap={12} wrap="wrap" align="center">
                  {visibleRefGroups.map((group) => {
                    const isLineDraft = Boolean(group.isLineDraft);
                    const isQuadGroup =
                      group.layout === 'quad_2x2' && group.items.length === 4;
                    if (isQuadGroup) {
                      return (
                        <div
                          key={group.key}
                          title={group.title}
                          style={{
                            display: 'grid',
                            gridTemplateColumns: 'repeat(2, 48px)',
                            gap: 4,
                            flexShrink: 0,
                          }}
                        >
                          {group.items.map((item) => {
                            const thumbUrl = item.urls[0] || '';
                            return (
                              <div
                                key={`clean-ref-quad-${item.index}`}
                                style={{
                                  position: 'relative',
                                  width: 48,
                                  height: 64,
                                  borderRadius: 6,
                                  overflow: 'hidden',
                                  background: thumbUrl
                                    ? '#ffffff'
                                    : token.colorFillQuaternary,
                                }}
                              >
                                {thumbUrl ? (
                                  <JdGridPreviewImage
                                    rawUrl={thumbUrl}
                                    priority="low"
                                    alt={item.label}
                                    width="100%"
                                    height="100%"
                                    style={{
                                      objectFit: isLineDraft
                                        ? 'contain'
                                        : 'cover',
                                      background: '#ffffff',
                                      filter: isLineDraft
                                        ? 'contrast(1.35)'
                                        : undefined,
                                    }}
                                  />
                                ) : (
                                  <Flex
                                    align="center"
                                    justify="center"
                                    style={{
                                      width: '100%',
                                      height: '100%',
                                      fontSize: 11,
                                      color: token.colorTextTertiary,
                                    }}
                                  >
                                    图{item.index}
                                  </Flex>
                                )}
                                <span
                                  style={{
                                    position: 'absolute',
                                    top: 3,
                                    left: 3,
                                    width: 15,
                                    height: 15,
                                    borderRadius: 999,
                                    background: 'rgba(15, 23, 42, 0.72)',
                                    color: '#ffffff',
                                    fontSize: 9.5,
                                    fontWeight: 600,
                                    display: 'inline-flex',
                                    alignItems: 'center',
                                    justifyContent: 'center',
                                    pointerEvents: 'none',
                                  }}
                                >
                                  {item.index}
                                </span>
                              </div>
                            );
                          })}
                        </div>
                      );
                    }
                    return (
                      <Flex
                        key={group.key}
                        title={group.title}
                        gap={8}
                        align="center"
                      >
                        {group.items.map((item) => {
                          const thumbUrl = item.urls[0] || '';
                          const isMultiview = item.index === 1;
                          return (
                            <div
                              key={`clean-ref-single-${item.index}`}
                              style={{
                                position: 'relative',
                                width: isMultiview ? multiviewW : singleW,
                                height: groupTargetH,
                                borderRadius: 6,
                                overflow: 'hidden',
                                background: thumbUrl
                                  ? '#ffffff'
                                  : token.colorFillQuaternary,
                                flexShrink: 0,
                              }}
                            >
                              {thumbUrl ? (
                                <JdGridPreviewImage
                                  rawUrl={thumbUrl}
                                  priority="low"
                                  alt={item.label}
                                  width="100%"
                                  height="100%"
                                  style={{
                                    objectFit:
                                      isMultiview || isLineDraft
                                        ? 'contain'
                                        : 'cover',
                                    background: '#ffffff',
                                    filter: isLineDraft
                                      ? 'contrast(1.35)'
                                      : undefined,
                                  }}
                                />
                              ) : (
                                <Flex
                                  align="center"
                                  justify="center"
                                  style={{
                                    width: '100%',
                                    height: '100%',
                                    fontSize: 11,
                                    color: token.colorTextTertiary,
                                  }}
                                >
                                  图{item.index}
                                </Flex>
                              )}
                              <span
                                style={{
                                  position: 'absolute',
                                  top: 4,
                                  left: 4,
                                  width: 16,
                                  height: 16,
                                  borderRadius: 999,
                                  background: 'rgba(15, 23, 42, 0.72)',
                                  color: '#ffffff',
                                  fontSize: 10,
                                  fontWeight: 600,
                                  display: 'inline-flex',
                                  alignItems: 'center',
                                  justifyContent: 'center',
                                  pointerEvents: 'none',
                                }}
                              >
                                {item.index}
                              </span>
                            </div>
                          );
                        })}
                      </Flex>
                    );
                  })}
                </Flex>
              </JdImagePreviewGroup>
            );
          })()}

        {isLoading ? (
          <Skeleton active paragraph={{ rows: 6 }} title={false} />
        ) : effectiveTab === 'master' && gridMasterUrl ? (
          <div
            data-testid="right-prompt-master-box"
            style={{
              padding: 16,
              borderRadius: 12,
              border: `1px solid ${token.colorBorderSecondary}`,
              background: token.colorFillQuaternary,
              display: 'flex',
              flexDirection: 'column',
              alignItems: 'center',
              gap: 10,
            }}
          >
            <Image
              src={buildJdImageUrl(gridMasterUrl)}
              fallback={JD_IMAGE_FALLBACK_DATA_URI}
              alt="4K 四宫格生成母版"
              style={{
                maxHeight: 'calc(100vh - 220px)',
                maxWidth: '100%',
                width: 'auto',
                borderRadius: 10,
                objectFit: 'contain',
                display: 'block',
                boxShadow: '0 4px 20px rgba(15, 23, 42, 0.08)',
              }}
            />
            <Text type="secondary" style={{ fontSize: 12 }}>
              点击母版图片可全屏 1:1 放大检视画面接缝与细节
            </Text>
          </div>
        ) : (
          <div
            data-testid="right-prompt-content-box"
            style={{
              padding: '18px 20px',
              borderRadius: 12,
              border: `1px solid ${token.colorBorderSecondary}`,
              background: token.colorBgContainer,
              color: token.colorText,
            }}
          >
            {renderCleanPromptDocument(activeContent, cleanRefMap, {
              textColor: token.colorText,
              secondaryTextColor: token.colorTextSecondary,
              tagBg: token.colorFillTertiary,
              blockBg: token.colorFillQuaternary,
              cardBg: token.colorBgContainer,
              borderColor: token.colorBorderSecondary,
              primaryBorderColor: token.colorPrimaryBorder,
            })}
            <Flex justify="flex-end" style={{ marginTop: 14 }}>
              <Text
                type="secondary"
                style={{ fontSize: 11.5, fontVariantNumeric: 'tabular-nums' }}
              >
                总字数 {contentCharCount}
              </Text>
            </Flex>
          </div>
        )}
      </div>
    );
  }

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
                color={
                  isRecipeGridMode
                    ? 'magenta'
                    : runMode === 'grid'
                      ? 'purple'
                      : 'cyan'
                }
                style={{ margin: 0, fontSize: 11 }}
              >
                {isRecipeGridMode
                  ? '剧本四宫格 · 1参考图0原图'
                  : runMode === 'grid'
                    ? '4K 四宫格净切'
                    : '4镜单图直出'}
              </Tag>
              {(recipeTitleText || recipeUidText) && (
                <Tag color="purple" style={{ margin: 0, fontSize: 11 }}>
                  {recipeTitleText || recipeUidText}
                </Tag>
              )}
              {recipeToneKey && (
                <Tag color="geekblue" style={{ margin: 0, fontSize: 11 }}>
                  影调:{recipeToneKey}
                </Tag>
              )}
              {recipeSensorPreset && (
                <Tag color="cyan" style={{ margin: 0, fontSize: 11 }}>
                  {recipeSensorPreset}
                </Tag>
              )}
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
          {!isObjectMode && !isRecipeGridMode && personaCard && (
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
            打开商品页不再自动盲配提示词；确认左侧商品主图与类目后，可点击下方按钮按商品多视图与摄影剧本库执行
            0 原图精准编排。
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
            mmMeta.skipReason?.includes('资产库为空') ||
            mmMeta.skipReason?.includes('剧本库为空')
              ? '摄影剧本库为空（已拦截盲目生图）'
              : '已智能跳过：缺匹配摄影剧本（已拦截盲目生图）'
          }
          description={
            <Flex vertical gap={4}>
              <span>
                {mmMeta.skipReason ||
                  '当前商品与摄影剧本库暂未匹配，已自动跳过以防无效生图。'}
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
