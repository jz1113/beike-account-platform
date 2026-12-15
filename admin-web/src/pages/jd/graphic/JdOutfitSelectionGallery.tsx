import {
  CheckCircleFilled,
  CheckOutlined,
  CloseOutlined,
  ExclamationCircleFilled,
  EyeOutlined,
  LeftOutlined,
  PictureOutlined,
  RightOutlined,
  ShoppingCartOutlined,
  UserOutlined,
} from '@ant-design/icons';
import { useQueries } from '@tanstack/react-query';
import {
  Button,
  Flex,
  Image,
  Space,
  Tag,
  Tooltip,
  Typography,
  theme,
} from 'antd';
import React, { useEffect, useMemo, useState } from 'react';
import { buildJdImageUrl, jdApi } from '@/services/manage/jd';
import type {
  JdContentItem,
  JdContentRecipeResponse,
  JdSkuPoolItem,
} from '@/services/manage/types';
import {
  JD_IMAGE_FALLBACK_DATA_URI,
  JdGridPreviewImage,
  JdImagePreviewGroup,
} from './JdSafeImage';
import { formatJdSeedBodyText } from './jdGraphicSopRules';

const { Text } = Typography;

export interface JdOutfitSelectionGalleryProps {
  sku?: JdSkuPoolItem | null;
  posts: JdContentItem[];
  activePostId?: number;
  maxSlots: number;
  /** 纯净审核模式：切换为全宽双列对称对照画廊，移除手机端壳与单卡秒审按钮 */
  auditMode?: boolean;
  canAudit?: boolean;
  auditingPostId?: number | null;
  onSelectPost: (post: JdContentItem, switchToSingle?: boolean) => void;
  onAuditPost?: (post: JdContentItem, status: 'approved' | 'rejected') => void;
}

interface SlotRecipeSummary {
  slotNo: number;
  post: JdContentItem;
  isGridMode: boolean;
  sceneGroupId: string;
  spaceTypeLabel: string;
  lightingTitle: string;
  personaId: string;
  personaLabel: string;
  titlePrefix: string;
  hasTitlePrefixCollision: boolean;
  hasSceneCollision: boolean;
  hasPersonaCollision: boolean;
  images: string[];
}

const SPACE_TYPE_LABELS: Record<string, string> = {
  indoor_home: '室内居家',
  indoor_venue: '室内场馆',
  indoor_commercial: '室内商区',
  outdoor_nature: '山野自然',
  outdoor_waterfront: '海岸水岸',
  outdoor_street: '城市街景',
  park_trail: '公园步道',
  outdoor_camp: '户外露营',
  outdoor_track_court: '运动场域',
};

function cleanTitlePrefix5(title?: string): string {
  const norm = (title || '')
    .toLowerCase()
    .replace(/[^\u4e00-\u9fa5a-z0-9]/gi, '');
  return norm.slice(0, 5);
}

function collectPostImageUrls(post: JdContentItem): string[] {
  const urls: string[] = [];
  const seen = new Set<string>();
  for (const mf of post.mediaFiles || []) {
    const u = (mf.url || '').trim();
    if (u && !seen.has(u)) {
      seen.add(u);
      urls.push(u);
    }
  }
  const cover = (post.coverUrl || '').trim();
  if (cover && !seen.has(cover)) {
    urls.unshift(cover);
  }
  return urls;
}

function asRecord(val: unknown): Record<string, unknown> {
  return val && typeof val === 'object' ? (val as Record<string, unknown>) : {};
}

function parseSlotSummary(
  post: JdContentItem,
  idx: number,
  recipe?: JdContentRecipeResponse | null,
): Omit<
  SlotRecipeSummary,
  'hasTitlePrefixCollision' | 'hasSceneCollision' | 'hasPersonaCollision'
> {
  const rAny = asRecord(recipe);
  const selAssets = asRecord(rAny.selected_assets ?? rAny.selectedAssets);
  const envSheet = asRecord(selAssets.env_sheet);
  const personaCard = asRecord(rAny.selected_persona ?? selAssets.persona_card);
  const lightRule = asRecord(rAny.lighting_rule ?? selAssets.lighting_rule);

  const sceneGroupId = String(
    envSheet.scene_group_id ||
      envSheet.sceneGroupId ||
      envSheet.group_id ||
      envSheet.asset_uid ||
      selAssets.recipe_uid ||
      rAny.recipe_uid ||
      '',
  ).trim();
  const rawSpaceType = String(envSheet.space_type || '').trim();
  const spaceTypeLabel =
    SPACE_TYPE_LABELS[rawSpaceType] ||
    String(
      envSheet.scene_type ||
        envSheet.title ||
        selAssets.scene_category ||
        rAny.recipe_title ||
        post.directionTag ||
        '',
    )
      .replace(/·.*$/, '')
      .trim() ||
    `方案 #${post.slotIndex || idx + 1}`;

  const rawLight = String(lightRule.title || '').trim();
  const lightingTitle = rawLight.replace(/（.*?）|\(.*?\)/g, '').trim();

  const personaId = String(
    personaCard.asset_uid ||
      personaCard.assetUid ||
      personaCard.id ||
      rAny.persona_uid ||
      selAssets.persona_uid ||
      '',
  ).trim();
  const shortPersonaCode = personaId
    .replace(/^persona:/i, '')
    .replace(/^PERSONA-DYN-/i, '');
  const personaGender = String(personaCard.gender || '').trim();
  const personaLabel = shortPersonaCode
    ? `${personaGender ? `${personaGender} · ` : ''}${shortPersonaCode}`
    : personaGender || '虚拟素人';

  return {
    slotNo: post.slotIndex || idx + 1,
    post,
    isGridMode: String(rAny.mode || '').toLowerCase() === 'grid',
    sceneGroupId,
    spaceTypeLabel,
    lightingTitle,
    personaId,
    personaLabel,
    titlePrefix: cleanTitlePrefix5(post.title),
    images: collectPostImageUrls(post),
  };
}

const GALLERY_SLOT_COUNT = 5;

interface DisplaySlotItem {
  slotNo: number;
  summary: SlotRecipeSummary | null;
  withinQuota: boolean;
}

/**
 * 京东商详「穿搭精选」1:1 端侧仿真画廊 + 同品 5 组风格差异体检面板。
 */
export const JdOutfitSelectionGallery: React.FC<
  JdOutfitSelectionGalleryProps
> = ({
  sku,
  posts,
  activePostId,
  maxSlots,
  auditMode = false,
  canAudit,
  auditingPostId,
  onSelectPost,
  onAuditPost,
}) => {
  const { token } = theme.useToken();

  const sortedPosts = useMemo(() => {
    const arr = [...posts];
    arr.sort((a, b) => (a.slotIndex || 99) - (b.slotIndex || 99));
    return arr;
  }, [posts]);

  const recipeQueries = useQueries({
    queries: sortedPosts.map((p) => ({
      queryKey: ['jd-graphic-content-recipe', p.id],
      queryFn: async () => {
        try {
          return await jdApi.getJdContentRecipe(p.id);
        } catch {
          return null;
        }
      },
      enabled: p.id > 0,
      staleTime: 60_000,
      retry: false,
    })),
  });

  const [focusedPostId, setFocusedPostId] = useState<number>(
    activePostId || sortedPosts[0]?.id || 0,
  );
  const [heroSlideIdx, setHeroSlideIdx] = useState(0);

  useEffect(() => {
    if (
      activePostId &&
      sortedPosts.some((p) => p.id === activePostId) &&
      activePostId !== focusedPostId
    ) {
      setFocusedPostId(activePostId);
      setHeroSlideIdx(0);
    } else if (
      sortedPosts.length > 0 &&
      !sortedPosts.some((p) => p.id === focusedPostId)
    ) {
      setFocusedPostId(sortedPosts[0].id);
      setHeroSlideIdx(0);
    }
  }, [activePostId, focusedPostId, sortedPosts]);

  const summaries: SlotRecipeSummary[] = useMemo(() => {
    const base = sortedPosts.map((post, idx) =>
      parseSlotSummary(post, idx, recipeQueries[idx]?.data),
    );
    const sceneCounts = new Map<string, number>();
    const personaCounts = new Map<string, number>();
    const prefixCounts = new Map<string, number>();

    for (const s of base) {
      if (s.sceneGroupId) {
        sceneCounts.set(
          s.sceneGroupId,
          (sceneCounts.get(s.sceneGroupId) || 0) + 1,
        );
      }
      if (s.personaId) {
        personaCounts.set(
          s.personaId,
          (personaCounts.get(s.personaId) || 0) + 1,
        );
      }
      if (s.titlePrefix.length >= 5) {
        prefixCounts.set(
          s.titlePrefix,
          (prefixCounts.get(s.titlePrefix) || 0) + 1,
        );
      }
    }

    return base.map((s) => ({
      ...s,
      hasSceneCollision: Boolean(
        s.sceneGroupId && (sceneCounts.get(s.sceneGroupId) || 0) > 1,
      ),
      hasPersonaCollision: Boolean(
        s.personaId && (personaCounts.get(s.personaId) || 0) > 1,
      ),
      hasTitlePrefixCollision: Boolean(
        s.titlePrefix.length >= 5 && (prefixCounts.get(s.titlePrefix) || 0) > 1,
      ),
    }));
  }, [sortedPosts, recipeQueries]);

  const stats = useMemo(() => {
    const total = summaries.length;
    const withScene = summaries.filter((s) => Boolean(s.sceneGroupId));
    const uniqueScenes = new Set(withScene.map((s) => s.sceneGroupId)).size;
    const withPersona = summaries.filter((s) => Boolean(s.personaId));
    const uniquePersonas = new Set(withPersona.map((s) => s.personaId)).size;
    const titleCollisions = summaries.filter(
      (s) => s.hasTitlePrefixCollision,
    ).length;

    return {
      total,
      sceneChecked: withScene.length,
      uniqueScenes,
      personaChecked: withPersona.length,
      uniquePersonas,
      titleCollisions,
    };
  }, [summaries]);

  const effectiveMaxSlots = Math.min(
    GALLERY_SLOT_COUNT,
    Math.max(1, maxSlots || 1),
  );

  // 将已有稿件稳健映射到 1~5 号固定席位（1 席 = 1 组图文，绝不拆出单张子图凑数）
  const displaySlots: DisplaySlotItem[] = useMemo(() => {
    const allocated = new Array<SlotRecipeSummary | null>(
      GALLERY_SLOT_COUNT,
    ).fill(null);
    const overflow: SlotRecipeSummary[] = [];

    for (const s of summaries) {
      const targetIdx = s.slotNo - 1;
      if (
        targetIdx >= 0 &&
        targetIdx < GALLERY_SLOT_COUNT &&
        !allocated[targetIdx]
      ) {
        allocated[targetIdx] = s;
      } else {
        overflow.push(s);
      }
    }

    for (const extra of overflow) {
      const emptyIdx = allocated.indexOf(null);
      if (emptyIdx === -1) break;
      allocated[emptyIdx] = extra;
    }

    const quotaFloor = Math.max(effectiveMaxSlots, summaries.length);
    return allocated.map((summary, idx) => ({
      slotNo: summary ? summary.slotNo : idx + 1,
      summary,
      withinQuota: idx + 1 <= quotaFloor,
    }));
  }, [summaries, effectiveMaxSlots]);

  const focusedSummary =
    summaries.find((s) => s.post.id === focusedPostId) || summaries[0] || null;
  const heroImages = focusedSummary?.images || [];
  const safeSlideIdx =
    heroImages.length > 0 ? heroSlideIdx % heroImages.length : 0;
  const heroCurrentUrl = heroImages[safeSlideIdx] || '';

  const focusedSlot = useMemo(() => {
    if (focusedSummary) {
      return (
        displaySlots.find(
          (item) => item.summary?.post.id === focusedSummary.post.id,
        ) || displaySlots[0]
      );
    }
    return (
      displaySlots.find((item) => Boolean(item.summary)) || displaySlots[0]
    );
  }, [displaySlots, focusedSummary]);

  // 其余 4 个席位（右列 2 格 + 底行 2 等分格 = 严格 1 主推 + 4 副席位 = 5 席）
  const siblingSlots = useMemo(
    () => displaySlots.filter((item) => item !== focusedSlot).slice(0, 4),
    [displaySlots, focusedSlot],
  );
  const rightTwoSlots = siblingSlots.slice(0, 2);
  const bottomTwoSlots = siblingSlots.slice(2, 4);

  const previewAllUrls = useMemo(() => {
    const urls: string[] = [];
    const seen = new Set<string>();
    for (const s of summaries) {
      for (const u of s.images) {
        if (!seen.has(u)) {
          seen.add(u);
          urls.push(u);
        }
      }
    }
    return urls;
  }, [summaries]);

  const skuThumbRaw =
    sku?.skuImages?.[0] || sku?.coverUrl || summaries[0]?.images[0] || '';
  const displayPrice =
    sku?.price && sku.price > 0 ? sku.price.toFixed(1) : '238.0';

  if (sortedPosts.length === 0) {
    return (
      <Flex
        vertical
        align="center"
        justify="center"
        gap={10}
        style={{
          padding: '64px 20px',
          borderRadius: 12,
          border: `1px dashed ${token.colorBorder}`,
          background: token.colorFillQuaternary,
        }}
      >
        <PictureOutlined
          style={{ fontSize: 28, color: token.colorTextTertiary }}
        />
        <Text type="secondary" style={{ fontSize: 13 }}>
          当前 SKU
          尚未生成成片，点击上方「一键单图直出图文」后即可在此预览京东端侧穿搭精选墙。
        </Text>
      </Flex>
    );
  }

  const renderSiblingSlotTile = (
    slotItem: DisplaySlotItem,
    aspectRatio: '3 / 4' | '4 / 5',
  ) => {
    const s = slotItem.summary;
    if (!s?.images[0]) {
      return (
        <div
          key={`placeholder-slot-${slotItem.slotNo}`}
          data-testid={`gallery-slot-placeholder-${slotItem.slotNo}`}
          style={{
            position: 'relative',
            aspectRatio,
            background: 'linear-gradient(180deg, #f8fafc 0%, #f1f5f9 100%)',
            display: 'flex',
            flexDirection: 'column',
            alignItems: 'center',
            justifyContent: 'center',
            padding: 8,
            textAlign: 'center',
          }}
        >
          <div
            style={{
              width: '100%',
              height: '100%',
              borderRadius: 8,
              border: '1px dashed #cbd5e1',
              display: 'flex',
              flexDirection: 'column',
              alignItems: 'center',
              justifyContent: 'center',
              gap: 3,
              padding: 6,
            }}
          >
            <PictureOutlined style={{ fontSize: 15, color: '#94a3b8' }} />
            <span style={{ fontSize: 11, fontWeight: 600, color: '#64748b' }}>
              #{slotItem.slotNo}
            </span>
            <span style={{ fontSize: 10.5, color: '#64748b', lineHeight: 1.2 }}>
              {slotItem.withinQuota ? '待生成新组' : '槽位未开启'}
            </span>
            <span style={{ fontSize: 9.5, color: '#94a3b8', lineHeight: 1.2 }}>
              {slotItem.withinQuota ? '独立场景·素人' : '配额上限外'}
            </span>
          </div>
        </div>
      );
    }

    const isSelected = s.post.id === focusedPostId;
    return (
      <div
        key={`slot-tile-${s.post.id}`}
        data-testid={`gallery-slot-tile-${slotItem.slotNo}`}
        onClick={() => {
          setFocusedPostId(s.post.id);
          setHeroSlideIdx(0);
          onSelectPost(s.post, false);
        }}
        onDoubleClick={() => onSelectPost(s.post, true)}
        title="单击切换至主推轮播，双击进入该篇精审"
        style={{
          position: 'relative',
          aspectRatio,
          overflow: 'hidden',
          cursor: 'pointer',
          background: '#f1f5f9',
          outline: isSelected ? `2px solid ${token.colorPrimary}` : undefined,
          outlineOffset: -2,
        }}
      >
        <img
          src={buildJdImageUrl(s.images[0], { thumb: true })}
          alt=""
          style={{
            width: '100%',
            height: '100%',
            objectFit: 'cover',
            objectPosition: 'center 20%',
            display: 'block',
          }}
        />
        <div
          style={{
            position: 'absolute',
            top: 5,
            right: 5,
            padding: '1px 6px',
            borderRadius: 999,
            background: 'rgba(15, 23, 42, 0.52)',
            color: '#ffffff',
            fontSize: 9.5,
            fontVariantNumeric: 'tabular-nums',
          }}
        >
          {s.images.length}图
        </div>
        <div
          style={{
            position: 'absolute',
            left: 5,
            bottom: 5,
            maxWidth: 'calc(100% - 10px)',
            overflow: 'hidden',
            textOverflow: 'ellipsis',
            whiteSpace: 'nowrap',
            padding: '1px 6px',
            borderRadius: 6,
            background: 'rgba(15, 23, 42, 0.56)',
            color: '#ffffff',
            fontSize: 10,
          }}
        >
          #{slotItem.slotNo} · {s.spaceTypeLabel}
        </div>
      </div>
    );
  };

  if (auditMode) {
    const hasRealPersona =
      stats.personaChecked > 0 &&
      summaries.some(
        (s) => Boolean(s.personaId) && !s.personaLabel.includes('免人'),
      );
    const activeAuditSlots = displaySlots.filter((item) =>
      Boolean(item.summary),
    );

    return (
      <JdImagePreviewGroup rawUrls={previewAllUrls}>
        <Flex
          vertical
          gap={12}
          data-testid="jd-outfit-selection-gallery"
          style={{ width: '100%' }}
        >
          {/* 顶部紧凑同品去重摘要条 */}
          <Flex
            justify="space-between"
            align="center"
            wrap="wrap"
            gap={8}
            style={{
              padding: '9px 12px',
              borderRadius: 10,
              border: `1px solid ${token.colorBorderSecondary}`,
              background: token.colorBgContainer,
            }}
          >
            <Space size={8} align="center">
              <Text strong style={{ fontSize: 13 }}>
                同品多篇对照（共 {summaries.length} 篇）
              </Text>
              <Text type="secondary" style={{ fontSize: 11.5 }}>
                点击卡片切换当前审核对象 · 双击进单篇精审
              </Text>
            </Space>

            <Space size={6} wrap>
              <Tag
                icon={
                  stats.uniqueScenes === stats.sceneChecked &&
                  stats.sceneChecked > 0 ? (
                    <CheckCircleFilled />
                  ) : (
                    <ExclamationCircleFilled />
                  )
                }
                color={
                  stats.sceneChecked === 0
                    ? 'default'
                    : stats.uniqueScenes === stats.sceneChecked
                      ? 'success'
                      : 'warning'
                }
                style={{ margin: 0, fontSize: 12 }}
              >
                场景多样：{stats.uniqueScenes}/
                {stats.sceneChecked || stats.total} 不重样
              </Tag>
              {hasRealPersona && (
                <Tag
                  icon={
                    stats.uniquePersonas === stats.personaChecked ? (
                      <CheckCircleFilled />
                    ) : (
                      <ExclamationCircleFilled />
                    )
                  }
                  color={
                    stats.uniquePersonas === stats.personaChecked
                      ? 'success'
                      : 'warning'
                  }
                  style={{ margin: 0, fontSize: 12 }}
                >
                  模特区分：{stats.uniquePersonas}/{stats.personaChecked}{' '}
                  不同素人
                </Tag>
              )}
              <Tag
                icon={
                  stats.titleCollisions === 0 ? (
                    <CheckCircleFilled />
                  ) : (
                    <ExclamationCircleFilled />
                  )
                }
                color={stats.titleCollisions === 0 ? 'success' : 'error'}
                style={{ margin: 0, fontSize: 12 }}
              >
                {stats.titleCollisions === 0
                  ? '标题句式：0 撞前缀'
                  : `标题撞前缀：${stats.titleCollisions} 篇需重润`}
              </Tag>
            </Space>
          </Flex>

          {/* 对称双列对比画廊 */}
          <div
            style={{
              display: 'grid',
              gridTemplateColumns:
                activeAuditSlots.length <= 1
                  ? 'minmax(0, 1fr)'
                  : 'repeat(2, minmax(0, 1fr))',
              gap: 12,
              alignItems: 'stretch',
            }}
          >
            {activeAuditSlots.map(({ slotNo, summary: s }) => {
              if (!s) return null;
              const isFocused = s.post.id === focusedPostId;
              const auditColor =
                s.post.auditStatus === 'approved'
                  ? 'green'
                  : s.post.auditStatus === 'rejected'
                    ? 'red'
                    : 'gold';
              const auditLabel =
                s.post.auditStatus === 'approved'
                  ? '已通过'
                  : s.post.auditStatus === 'rejected'
                    ? '已驳回'
                    : '待审';
              const formattedBody = formatJdSeedBodyText(s.post.bodyText || '');
              return (
                <div
                  key={s.post.id}
                  onClick={() => {
                    setFocusedPostId(s.post.id);
                    setHeroSlideIdx(0);
                    onSelectPost(s.post, false);
                  }}
                  onDoubleClick={() => onSelectPost(s.post, true)}
                  style={{
                    padding: '12px 14px',
                    borderRadius: 10,
                    border: isFocused
                      ? `1.5px solid ${token.colorPrimary}`
                      : `1px solid ${token.colorBorderSecondary}`,
                    background: isFocused
                      ? token.colorPrimaryBg
                      : token.colorBgContainer,
                    cursor: 'pointer',
                    display: 'flex',
                    flexDirection: 'column',
                    gap: 8,
                    minWidth: 0,
                    transition: 'all 0.15s ease',
                  }}
                >
                  <Flex
                    justify="space-between"
                    align="center"
                    gap={6}
                    style={{ minWidth: 0 }}
                  >
                    <Space size={6} wrap style={{ minWidth: 0 }}>
                      <Tag color="blue" style={{ margin: 0, fontWeight: 600 }}>
                        槽位 #{slotNo}
                      </Tag>
                      <Tag
                        color={s.hasSceneCollision ? 'warning' : 'cyan'}
                        style={{ margin: 0 }}
                      >
                        {s.spaceTypeLabel}
                      </Tag>
                      {s.hasPersonaCollision && (
                        <Tag
                          icon={<UserOutlined />}
                          color="warning"
                          style={{ margin: 0 }}
                        >
                          {s.personaLabel}
                        </Tag>
                      )}
                      {s.hasTitlePrefixCollision && (
                        <Tag color="error" style={{ margin: 0 }}>
                          标题前5字雷同
                        </Tag>
                      )}
                      <Tag color={auditColor} style={{ margin: 0 }}>
                        {auditLabel}
                      </Tag>
                    </Space>

                    <Button
                      size="small"
                      icon={<EyeOutlined />}
                      onClick={(ev) => {
                        ev.stopPropagation();
                        onSelectPost(s.post, true);
                      }}
                      style={{ flexShrink: 0 }}
                    >
                      单篇精审
                    </Button>
                  </Flex>

                  <div
                    style={{
                      display: 'grid',
                      gridTemplateColumns: 'repeat(4, minmax(0, 1fr))',
                      gap: 6,
                    }}
                    onClick={(ev) => ev.stopPropagation()}
                  >
                    {s.images.slice(0, 4).map((url) => (
                      <div
                        key={`${s.post.id}-thumb-${url}`}
                        style={{
                          aspectRatio: '3 / 4',
                          borderRadius: 8,
                          overflow: 'hidden',
                          border: `1px solid ${token.colorBorderSecondary}`,
                          background: token.colorFillQuaternary,
                        }}
                      >
                        <JdGridPreviewImage rawUrl={url} />
                      </div>
                    ))}
                  </div>

                  <div
                    style={{
                      fontSize: 13.5,
                      fontWeight: 600,
                      color: token.colorText,
                      overflow: 'hidden',
                      textOverflow: 'ellipsis',
                      whiteSpace: 'nowrap',
                    }}
                    title={s.post.title || '未命名标题'}
                  >
                    {s.post.title || '未命名标题'}
                  </div>

                  <div
                    style={{
                      fontSize: 12,
                      lineHeight: 1.6,
                      color: token.colorTextSecondary,
                      display: '-webkit-box',
                      WebkitLineClamp: 3,
                      WebkitBoxOrient: 'vertical',
                      overflow: 'hidden',
                      minHeight: 57,
                    }}
                  >
                    {formattedBody || '（暂无正文内容）'}
                  </div>
                </div>
              );
            })}
          </div>
        </Flex>
      </JdImagePreviewGroup>
    );
  }

  return (
    <JdImagePreviewGroup rawUrls={previewAllUrls}>
      <Flex
        gap={18}
        wrap="wrap"
        align="flex-start"
        data-testid="jd-outfit-selection-gallery"
      >
        {/* 左侧：1:1 复刻京东 App「穿搭精选」端侧 5 席手机仿真墙（吸顶对齐右侧长列表） */}
        <div
          style={{
            width: '100%',
            maxWidth: 404,
            flexShrink: 0,
            position: 'sticky',
            top: 12,
            borderRadius: 20,
            overflow: 'hidden',
            border: `1px solid ${token.colorBorderSecondary}`,
            background: '#ffffff',
            boxShadow: '0 10px 28px rgba(15, 23, 42, 0.08)',
          }}
        >
          {/* 1. App 导航顶栏：< 穿搭精选 + 右侧 选好物 逛点评 绿囊 */}
          <Flex
            justify="space-between"
            align="center"
            style={{
              padding: '11px 14px 10px',
              background: '#ffffff',
              borderBottom: '1px solid #f1f5f9',
            }}
          >
            <Space size={6} align="center">
              <LeftOutlined style={{ fontSize: 14, color: '#111827' }} />
              <span
                style={{
                  fontSize: 16,
                  fontWeight: 600,
                  color: '#111827',
                  letterSpacing: 0.2,
                }}
              >
                穿搭精选
              </span>
            </Space>

            <span
              style={{
                display: 'inline-flex',
                alignItems: 'center',
                gap: 4,
                padding: '3px 10px',
                borderRadius: 999,
                background: 'linear-gradient(90deg, #dcfce7 0%, #e0f2fe 100%)',
                color: '#15803d',
                fontSize: 11.5,
                fontWeight: 600,
              }}
            >
              选好物 逛点评
            </span>
          </Flex>

          {/* 2. 上半区 3×2：左 2×2 主推轮播焦点 + 右侧上下 2 个席位 */}
          <div
            style={{
              display: 'grid',
              gridTemplateColumns: 'repeat(3, minmax(0, 1fr))',
              gap: 3,
              background: '#ffffff',
            }}
          >
            {/* 左上 2×2 大格（点击左右切换当前聚焦组的 4 张成图，双击进入精审） */}
            <div
              data-testid="gallery-hero-slot"
              onDoubleClick={() =>
                focusedSummary && onSelectPost(focusedSummary.post, true)
              }
              style={{
                gridColumn: 'span 2',
                gridRow: 'span 2',
                position: 'relative',
                aspectRatio: '3 / 4',
                overflow: 'hidden',
                background: '#f1f5f9',
                cursor: focusedSummary ? 'pointer' : 'default',
              }}
            >
              {heroCurrentUrl && (
                <img
                  src={buildJdImageUrl(heroCurrentUrl)}
                  alt=""
                  style={{
                    width: '100%',
                    height: '100%',
                    objectFit: 'cover',
                    display: 'block',
                  }}
                />
              )}

              {/* 左上角轻量槽位 & 场景胶囊 */}
              {focusedSummary && (
                <div
                  style={{
                    position: 'absolute',
                    top: 8,
                    left: 8,
                    padding: '2px 8px',
                    borderRadius: 999,
                    background: 'rgba(15, 23, 42, 0.56)',
                    color: '#ffffff',
                    fontSize: 11,
                    fontWeight: 500,
                    backdropFilter: 'blur(4px)',
                  }}
                >
                  #{focusedSummary.slotNo} · {focusedSummary.spaceTypeLabel}
                </div>
              )}

              {/* 左右轻点轮播区与右下角 1/4 计数角标 */}
              {heroImages.length > 1 && (
                <>
                  <button
                    type="button"
                    aria-label="上一张实拍"
                    onClick={() =>
                      setHeroSlideIdx(
                        (prev) =>
                          (prev - 1 + heroImages.length) % heroImages.length,
                      )
                    }
                    style={{
                      position: 'absolute',
                      left: 6,
                      top: '50%',
                      transform: 'translateY(-50%)',
                      width: 24,
                      height: 24,
                      borderRadius: 999,
                      border: 'none',
                      background: 'rgba(15, 23, 42, 0.42)',
                      color: '#ffffff',
                      cursor: 'pointer',
                      display: 'inline-flex',
                      alignItems: 'center',
                      justifyContent: 'center',
                    }}
                  >
                    <LeftOutlined style={{ fontSize: 10 }} />
                  </button>
                  <button
                    type="button"
                    aria-label="下一张实拍"
                    onClick={() =>
                      setHeroSlideIdx((prev) => (prev + 1) % heroImages.length)
                    }
                    style={{
                      position: 'absolute',
                      right: 6,
                      top: '50%',
                      transform: 'translateY(-50%)',
                      width: 24,
                      height: 24,
                      borderRadius: 999,
                      border: 'none',
                      background: 'rgba(15, 23, 42, 0.42)',
                      color: '#ffffff',
                      cursor: 'pointer',
                      display: 'inline-flex',
                      alignItems: 'center',
                      justifyContent: 'center',
                    }}
                  >
                    <RightOutlined style={{ fontSize: 10 }} />
                  </button>

                  <div
                    style={{
                      position: 'absolute',
                      right: 8,
                      bottom: 14,
                      padding: '2px 7px',
                      borderRadius: 999,
                      background: 'rgba(15, 23, 42, 0.62)',
                      color: '#ffffff',
                      fontSize: 11,
                      fontVariantNumeric: 'tabular-nums',
                    }}
                  >
                    {safeSlideIdx + 1}/{heroImages.length}
                  </div>

                  {/* 京东同款底部分段横线进度指示条 */}
                  <Flex
                    gap={4}
                    style={{
                      position: 'absolute',
                      left: 10,
                      right: 10,
                      bottom: 6,
                    }}
                  >
                    {heroImages.map((imgUrl, i) => (
                      <div
                        key={imgUrl}
                        onClick={() => setHeroSlideIdx(i)}
                        style={{
                          flex: 1,
                          height: 2.5,
                          borderRadius: 2,
                          cursor: 'pointer',
                          background:
                            i === safeSlideIdx
                              ? '#ffffff'
                              : 'rgba(255, 255, 255, 0.42)',
                        }}
                      />
                    ))}
                  </Flex>
                </>
              )}
            </div>

            {/* 右侧上下 2 个独立席位 */}
            {rightTwoSlots.map((slotItem) =>
              renderSiblingSlotTile(slotItem, '3 / 4'),
            )}
          </div>

          {/* 下半区：2 等分双列横排（剩余 2 个席位，与上方 1 + 2 精确构成 5 席，零孤立空格） */}
          <div
            style={{
              display: 'grid',
              gridTemplateColumns: 'repeat(2, minmax(0, 1fr))',
              gap: 3,
              marginTop: 3,
              background: '#ffffff',
            }}
          >
            {bottomTwoSlots.map((slotItem) =>
              renderSiblingSlotTile(slotItem, '4 / 5'),
            )}
          </div>

          {/* 3. 京东商详购买底栏仿真 */}
          <Flex
            justify="space-between"
            align="center"
            gap={10}
            style={{
              padding: '9px 12px',
              background: '#ffffff',
              borderTop: '1px solid #f1f5f9',
            }}
          >
            <Flex align="center" gap={8} style={{ minWidth: 0, flex: 1 }}>
              <div
                style={{
                  width: 36,
                  height: 36,
                  borderRadius: 6,
                  overflow: 'hidden',
                  border: '1px solid #e2e8f0',
                  flexShrink: 0,
                }}
              >
                <Image
                  src={
                    skuThumbRaw
                      ? buildJdImageUrl(skuThumbRaw, { thumb: true })
                      : ''
                  }
                  alt=""
                  fallback={JD_IMAGE_FALLBACK_DATA_URI}
                  width={36}
                  height={36}
                  preview={false}
                  style={{ objectFit: 'cover', display: 'block' }}
                />
              </div>
              <div style={{ minWidth: 0 }}>
                <div
                  style={{
                    color: '#e1251b',
                    fontWeight: 700,
                    fontSize: 15,
                    lineHeight: 1.1,
                    fontVariantNumeric: 'tabular-nums',
                  }}
                >
                  ¥{displayPrice}
                </div>
                <div
                  style={{
                    fontSize: 10.5,
                    color: '#64748b',
                    marginTop: 2,
                    whiteSpace: 'nowrap',
                    overflow: 'hidden',
                    textOverflow: 'ellipsis',
                  }}
                >
                  端侧 5 席精选预览 · 已产 {sortedPosts.length}/
                  {effectiveMaxSlots} 组
                </div>
              </div>
            </Flex>

            <Space size={6} style={{ flexShrink: 0 }}>
              <span
                style={{
                  display: 'inline-flex',
                  alignItems: 'center',
                  justifyContent: 'center',
                  width: 36,
                  height: 30,
                  borderRadius: 999,
                  background: '#fef3c7',
                  color: '#b45309',
                  fontSize: 14,
                }}
              >
                <ShoppingCartOutlined />
              </span>
              <span
                style={{
                  display: 'inline-flex',
                  alignItems: 'center',
                  justifyContent: 'center',
                  padding: '0 14px',
                  height: 30,
                  borderRadius: 999,
                  background:
                    'linear-gradient(90deg, #ff4142 0%, #e1251b 100%)',
                  color: '#ffffff',
                  fontSize: 12.5,
                  fontWeight: 600,
                }}
              >
                立即购买
              </span>
            </Space>
          </Flex>
        </div>

        {/* 右侧：同品多组风格差异自动体检 & 逐组快览对比列 */}
        <Flex vertical gap={12} style={{ flex: 1, minWidth: 300 }}>
          {/* 多样性体检总览条 */}
          <div
            style={{
              padding: '10px 12px',
              borderRadius: 10,
              border: `1px solid ${token.colorBorderSecondary}`,
              background: token.colorBgContainer,
            }}
          >
            <Flex
              justify="space-between"
              align="center"
              wrap="wrap"
              gap={8}
              style={{ marginBottom: 8 }}
            >
              <Text strong style={{ fontSize: 13 }}>
                同品 5 组风格与去重体检
              </Text>
              <Text type="secondary" style={{ fontSize: 11.5 }}>
                1 格 = 1 组图文（组内 4 图在主框轮播） · 双击可进单篇精审
              </Text>
            </Flex>
            <Space size={8} wrap>
              <Tag
                icon={
                  stats.uniqueScenes === stats.sceneChecked &&
                  stats.sceneChecked > 0 ? (
                    <CheckCircleFilled />
                  ) : (
                    <ExclamationCircleFilled />
                  )
                }
                color={
                  stats.sceneChecked === 0
                    ? 'default'
                    : stats.uniqueScenes === stats.sceneChecked
                      ? 'success'
                      : 'warning'
                }
                style={{ margin: 0, fontSize: 12 }}
              >
                场景多样：{stats.uniqueScenes}/
                {stats.sceneChecked || stats.total} 不重样
              </Tag>
              <Tag
                icon={
                  stats.uniquePersonas === stats.personaChecked &&
                  stats.personaChecked > 0 ? (
                    <CheckCircleFilled />
                  ) : (
                    <ExclamationCircleFilled />
                  )
                }
                color={
                  stats.personaChecked === 0
                    ? 'default'
                    : stats.uniquePersonas === stats.personaChecked
                      ? 'success'
                      : 'warning'
                }
                style={{ margin: 0, fontSize: 12 }}
              >
                模特区分：{stats.uniquePersonas}/
                {stats.personaChecked || stats.total} 不同素人
              </Tag>
              <Tag
                icon={
                  stats.titleCollisions === 0 ? (
                    <CheckCircleFilled />
                  ) : (
                    <ExclamationCircleFilled />
                  )
                }
                color={stats.titleCollisions === 0 ? 'success' : 'error'}
                style={{ margin: 0, fontSize: 12 }}
              >
                {stats.titleCollisions === 0
                  ? '标题句式：0 撞前缀'
                  : `标题撞前缀：${stats.titleCollisions} 篇需重润`}
              </Tag>
            </Space>
          </div>

          {/* 固定 5 席槽位（#1 ~ #5）卡片列表，与左侧手机 5 格一一对应 */}
          {displaySlots.map(({ slotNo, summary: s, withinQuota }) => {
            if (!s) {
              return (
                <div
                  key={`empty-slot-${slotNo}`}
                  style={{
                    padding: '10px 12px',
                    borderRadius: 10,
                    border: `1px dashed ${token.colorBorder}`,
                    background: token.colorFillQuaternary,
                    color: token.colorTextTertiary,
                    fontSize: 12,
                    display: 'flex',
                    alignItems: 'center',
                    justifyContent: 'space-between',
                    gap: 8,
                  }}
                >
                  <span>
                    槽位 #{slotNo}（{withinQuota ? '待生成' : '未开启配额'}）
                  </span>
                  <span>
                    {withinQuota
                      ? '支持自动轮转新地貌场景 + 新素人模特'
                      : `当前 SKU 配额 ${effectiveMaxSlots} 篇，可在制作池调至 5 篇补齐精选墙`}
                  </span>
                </div>
              );
            }
            const isFocused = s.post.id === focusedPostId;
            const auditColor =
              s.post.auditStatus === 'approved'
                ? 'green'
                : s.post.auditStatus === 'rejected'
                  ? 'red'
                  : 'gold';
            const auditLabel =
              s.post.auditStatus === 'approved'
                ? '已通过'
                : s.post.auditStatus === 'rejected'
                  ? '已驳回'
                  : '待审';
            return (
              <div
                key={s.post.id}
                onClick={() => {
                  setFocusedPostId(s.post.id);
                  setHeroSlideIdx(0);
                }}
                style={{
                  padding: '10px 12px',
                  borderRadius: 10,
                  border: isFocused
                    ? `1.5px solid ${token.colorPrimary}`
                    : `1px solid ${token.colorBorderSecondary}`,
                  background: isFocused
                    ? token.colorPrimaryBg
                    : token.colorBgContainer,
                  cursor: 'pointer',
                  transition: 'all 0.15s ease',
                }}
              >
                <Flex
                  justify="space-between"
                  align="center"
                  wrap="wrap"
                  gap={6}
                  style={{ marginBottom: 6 }}
                >
                  <Space size={6} wrap>
                    <Tag color="blue" style={{ margin: 0, fontWeight: 600 }}>
                      槽位 #{slotNo}
                    </Tag>
                    {s.isGridMode && (
                      <Tag color="purple" style={{ margin: 0 }}>
                        4K四宫格
                      </Tag>
                    )}
                    <Tag
                      color={s.hasSceneCollision ? 'warning' : 'cyan'}
                      style={{ margin: 0 }}
                    >
                      {s.spaceTypeLabel}
                      {s.lightingTitle ? ` · ${s.lightingTitle}` : ''}
                    </Tag>
                    <Tag
                      icon={<UserOutlined />}
                      color={s.hasPersonaCollision ? 'warning' : 'default'}
                      style={{ margin: 0 }}
                    >
                      {s.personaLabel}
                    </Tag>
                    {s.hasTitlePrefixCollision && (
                      <Tag color="error" style={{ margin: 0 }}>
                        标题前5字雷同
                      </Tag>
                    )}
                    <Tag color={auditColor} style={{ margin: 0 }}>
                      {auditLabel}
                    </Tag>
                  </Space>

                  <Space
                    size={6}
                    onClick={(ev) => ev.stopPropagation()}
                    style={{ flexShrink: 0 }}
                  >
                    {canAudit &&
                      onAuditPost &&
                      s.post.auditStatus === 'pending' && (
                        <>
                          <Tooltip title="通过本条">
                            <Button
                              size="small"
                              type="primary"
                              icon={<CheckOutlined />}
                              loading={auditingPostId === s.post.id}
                              onClick={() => onAuditPost(s.post, 'approved')}
                            />
                          </Tooltip>
                          <Tooltip title="驳回本条">
                            <Button
                              size="small"
                              danger
                              icon={<CloseOutlined />}
                              loading={auditingPostId === s.post.id}
                              onClick={() => onAuditPost(s.post, 'rejected')}
                            />
                          </Tooltip>
                        </>
                      )}
                    <Button
                      size="small"
                      icon={<EyeOutlined />}
                      onClick={() => onSelectPost(s.post, true)}
                    >
                      精审
                    </Button>
                  </Space>
                </Flex>

                <div
                  style={{
                    fontSize: 13,
                    fontWeight: 600,
                    color: token.colorText,
                    marginBottom: 8,
                  }}
                >
                  {s.post.title || '未命名标题'}
                </div>

                {/* 4 张成图紧凑横排，一眼对比 4 镜景别、脸型和动作节奏 */}
                <div
                  style={{
                    display: 'grid',
                    gridTemplateColumns: 'repeat(4, minmax(0, 1fr))',
                    gap: 6,
                  }}
                  onClick={(ev) => ev.stopPropagation()}
                >
                  {s.images.slice(0, 4).map((url) => (
                    <div
                      key={`${s.post.id}-thumb-${url}`}
                      style={{
                        aspectRatio: '3 / 4',
                        borderRadius: 6,
                        overflow: 'hidden',
                        border: `1px solid ${token.colorBorderSecondary}`,
                        background: token.colorFillQuaternary,
                      }}
                    >
                      <JdGridPreviewImage rawUrl={url} />
                    </div>
                  ))}
                </div>

                {/* 聚焦卡片补充正文直览，减少单配额切换盲区并平衡左右栏视觉高度 */}
                {isFocused && s.post.bodyText?.trim() && (
                  <div
                    style={{
                      marginTop: 8,
                      padding: '8px 10px',
                      borderRadius: 8,
                      background: 'rgba(255, 255, 255, 0.85)',
                      border: `1px solid ${token.colorBorderSecondary}`,
                      fontSize: 12,
                      lineHeight: 1.65,
                      color: token.colorTextSecondary,
                      whiteSpace: 'pre-wrap',
                    }}
                  >
                    {formatJdSeedBodyText(s.post.bodyText)}
                  </div>
                )}
              </div>
            );
          })}
        </Flex>
      </Flex>
    </JdImagePreviewGroup>
  );
};
