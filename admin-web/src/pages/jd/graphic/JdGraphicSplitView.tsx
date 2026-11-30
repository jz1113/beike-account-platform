import {
  ArrowLeftOutlined,
  PictureOutlined,
  SearchOutlined,
} from '@ant-design/icons';
import { history } from '@umijs/max';
import {
  Button,
  Col,
  Flex,
  Image,
  Input,
  Row,
  Segmented,
  Space,
  Typography,
  theme,
} from 'antd';
import dayjs from 'dayjs';
import React, { useEffect, useMemo, useState } from 'react';
import { buildJdImageUrl } from '@/services/manage/jd';
import type { JdContentItem, JdSkuPoolItem } from '@/services/manage/types';

const { Text } = Typography;

const PLACEHOLDER_SLOTS = ['slot-1', 'slot-2', 'slot-3', 'slot-4'] as const;

interface FinishedImageItem {
  key: string;
  url: string;
}

export interface JdGraphicSplitViewProps {
  sku?: JdSkuPoolItem | null;
  /** 指定要展示的稿件（审核页传入当前待审稿件并隐藏多成品切换） */
  forcedPost?: JdContentItem | null;
  /** 当 sku 尚未建档时，用于左栏兜底展示商品名、SKU 与类目 */
  fallbackItem?: Partial<JdContentItem> | null;
  /** 顶栏右侧扩展操作区（与左侧返回列表按钮同行） */
  headerExtra?: React.ReactNode;
  /** 视口右下角固定操作区（如审核页面的通过/驳回按钮） */
  footerExtra?: React.ReactNode;
  onBack?: () => void;
}

/**
 * 合并采集到的 SKU 图片与商详主图：按 URL 去重，且 SKU 图优先排在最前。
 */
export function mergeCollectedImages(sku?: JdSkuPoolItem | null): string[] {
  if (!sku) return [];
  const result: string[] = [];
  const seen = new Set<string>();

  const pushUnique = (raw?: string) => {
    const trimmed = (raw || '').trim();
    if (!trimmed || seen.has(trimmed)) return;
    seen.add(trimmed);
    result.push(trimmed);
  };

  for (const url of sku.skuImages || []) {
    pushUnique(url);
  }
  for (const url of sku.mainImages || []) {
    pushUnique(url);
  }
  if (result.length === 0 && sku.coverUrl) {
    pushUnique(sku.coverUrl);
  }
  return result;
}

/**
 * 提取单篇成品的图片列表：保留 mediaFiles 原始图片顺序，无 mediaFiles 时回退 coverUrl。
 */
export function extractFinishedImages(
  post?: JdContentItem | null,
): FinishedImageItem[] {
  if (!post) return [];
  const imageMedia = (post.mediaFiles || []).filter(
    (mf) => mf.url && (!mf.mimeType || mf.mimeType.startsWith('image/')),
  );
  if (imageMedia.length > 0) {
    return imageMedia.map((mf, idx) => ({
      key: `${post.id}-${mf.storedName || mf.name || idx}-${idx}`,
      url: buildJdImageUrl(mf.url),
    }));
  }
  if (post.coverUrl) {
    return [
      {
        key: `${post.id}-cover`,
        url: buildJdImageUrl(post.coverUrl),
      },
    ];
  }
  return [];
}

/**
 * 京东图文极简左右分栏视图（详情查看与极简审核共用）。
 */
export const JdGraphicSplitView: React.FC<JdGraphicSplitViewProps> = ({
  sku,
  forcedPost,
  fallbackItem,
  headerExtra,
  footerExtra,
  onBack,
}) => {
  const { token } = theme.useToken();
  const [specSearch, setSpecSearch] = useState('');
  const [activePostIdx, setActivePostIdx] = useState(0);

  const skuKey = sku?.id || fallbackItem?.skuId || '';
  useEffect(() => {
    setSpecSearch('');
    setActivePostIdx(0);
  }, [skuKey]);

  const collectedImages = useMemo(() => mergeCollectedImages(sku), [sku]);

  const allPropEntries = useMemo(
    () => Object.entries(sku?.props || {}),
    [sku?.props],
  );

  const specRows = useMemo(() => {
    const kw = specSearch.trim().toLowerCase();
    return allPropEntries
      .filter(([k, v]) => {
        if (!kw) return true;
        return (
          k.toLowerCase().includes(kw) || String(v).toLowerCase().includes(kw)
        );
      })
      .map(([key, value]) => ({ key, value }));
  }, [allPropEntries, specSearch]);

  const sortedPosts = useMemo(() => {
    const items = [...(sku?.items || [])];
    items.sort((a, b) => (a.slotIndex || 99) - (b.slotIndex || 99));
    return items;
  }, [sku?.items]);

  const safePostIdx =
    sortedPosts.length > 0
      ? Math.min(activePostIdx, sortedPosts.length - 1)
      : 0;
  const activePost: JdContentItem | null =
    forcedPost !== undefined ? forcedPost : sortedPosts[safePostIdx] || null;

  const finishedImages = useMemo(
    () => extractFinishedImages(activePost),
    [activePost],
  );

  const displayTitle =
    sku?.collectedTitle ||
    sku?.skuName ||
    fallbackItem?.productName ||
    '未命名商品';
  const displaySkuId = sku?.skuId || fallbackItem?.skuId || '';
  const displayPrice = sku?.price || 0;
  const categoryText = [
    sku?.catL1 || fallbackItem?.catL1,
    sku?.catL2 || fallbackItem?.catL2,
    sku?.catL3 || fallbackItem?.catL3 || fallbackItem?.category,
  ]
    .filter(Boolean)
    .join(' / ');
  const postDateTs = activePost?.updatedAt || activePost?.createdAt || 0;

  return (
    <div style={{ padding: footerExtra ? '0 4px 88px' : '0 4px 36px' }}>
      {/* 顶部栏：左侧返回列表，右侧按场景透传精简操作（详情页为空，审核页为极简审核按钮） */}
      <Flex
        justify="space-between"
        align="center"
        wrap="wrap"
        gap={12}
        style={{ marginBottom: 16 }}
      >
        <Button
          type="text"
          icon={<ArrowLeftOutlined />}
          onClick={() => (onBack ? onBack() : history.push('/jd/graphic'))}
          style={{
            paddingInline: 8,
            color: token.colorTextSecondary,
            fontWeight: 500,
          }}
        >
          返回列表
        </Button>

        {headerExtra && <div>{headerExtra}</div>}
      </Flex>

      {/* 去框化左右分栏：大屏以极浅纵向分隔线自然隔开 */}
      <Row gutter={[32, 28]} align="top">
        {/* 左栏：商品名称、价格与 SKU、采集后 SKU 图片、商品参数 */}
        <Col xs={24} lg={9} xl={8}>
          <Flex vertical gap={20}>
            {/* 1. 商品名称 + 价格/SKU/类目 */}
            <div>
              <div
                style={{
                  fontSize: 17,
                  fontWeight: 600,
                  lineHeight: 1.5,
                  color: token.colorText,
                  wordBreak: 'break-word',
                }}
              >
                {displayTitle}
              </div>

              <Flex
                align="baseline"
                wrap="wrap"
                gap={14}
                style={{ marginTop: 10 }}
              >
                {displayPrice > 0 && (
                  <span
                    style={{
                      color: '#f2270c',
                      fontWeight: 700,
                      fontVariantNumeric: 'tabular-nums',
                      lineHeight: 1,
                    }}
                  >
                    <span style={{ fontSize: 13 }}>¥</span>
                    <span style={{ fontSize: 19 }}>
                      {displayPrice.toFixed(2)}
                    </span>
                  </span>
                )}
                {displaySkuId && (
                  <Space size={4} align="center">
                    <Text type="secondary" style={{ fontSize: 12.5 }}>
                      SKU:
                    </Text>
                    <Text
                      copyable={{ text: displaySkuId }}
                      style={{
                        fontSize: 13,
                        color: token.colorTextSecondary,
                        fontVariantNumeric: 'tabular-nums',
                      }}
                    >
                      {displaySkuId}
                    </Text>
                  </Space>
                )}
              </Flex>

              {(sku?.brand || categoryText) && (
                <div
                  style={{
                    marginTop: 6,
                    fontSize: 12.5,
                    color: token.colorTextTertiary,
                    lineHeight: 1.5,
                  }}
                >
                  {[sku?.brand, categoryText].filter(Boolean).join(' · ')}
                </div>
              )}
            </div>

            {/* 2. 采集后 SKU 图片（SKU 图优先 + 主图去重平铺） */}
            <div>
              <Flex
                justify="space-between"
                align="baseline"
                style={{ marginBottom: 10 }}
              >
                <Text strong style={{ fontSize: 13.5, color: token.colorText }}>
                  采集后 SKU 图片
                </Text>
                <Text style={{ fontSize: 12, color: token.colorTextTertiary }}>
                  {collectedImages.length} 张
                </Text>
              </Flex>

              {collectedImages.length > 0 ? (
                <Image.PreviewGroup>
                  <div
                    style={{
                      display: 'grid',
                      gridTemplateColumns:
                        'repeat(auto-fill, minmax(84px, 1fr))',
                      gap: 10,
                    }}
                  >
                    {collectedImages.map((url, idx) => (
                      <div
                        key={url}
                        style={{
                          aspectRatio: '1 / 1',
                          borderRadius: 8,
                          overflow: 'hidden',
                          border: `1px solid ${token.colorBorderSecondary}`,
                          background: token.colorFillQuaternary,
                        }}
                      >
                        <Image
                          src={buildJdImageUrl(url)}
                          alt={`${displayTitle} 参考图 ${idx + 1}`}
                          width="100%"
                          height="100%"
                          style={{
                            objectFit: 'cover',
                            display: 'block',
                          }}
                        />
                      </div>
                    ))}
                  </div>
                </Image.PreviewGroup>
              ) : (
                <Flex
                  align="center"
                  justify="center"
                  gap={8}
                  style={{
                    padding: '20px 12px',
                    borderRadius: 8,
                    background: token.colorFillQuaternary,
                    color: token.colorTextTertiary,
                    fontSize: 12.5,
                  }}
                >
                  <PictureOutlined />
                  <span>暂未采集到 SKU 图片</span>
                </Flex>
              )}
            </div>

            {/* 3. 商品参数（无外框极简键值分隔线列表） */}
            <div>
              <Flex
                justify="space-between"
                align="center"
                gap={8}
                style={{ marginBottom: 8 }}
              >
                <Space size={8} align="baseline">
                  <Text
                    strong
                    style={{ fontSize: 13.5, color: token.colorText }}
                  >
                    商品参数
                  </Text>
                  <Text
                    style={{ fontSize: 12, color: token.colorTextTertiary }}
                  >
                    {allPropEntries.length} 项
                  </Text>
                </Space>
                {allPropEntries.length > 8 && (
                  <Input
                    size="small"
                    variant="borderless"
                    allowClear
                    style={{
                      width: 144,
                      background: token.colorFillQuaternary,
                      borderRadius: 6,
                    }}
                    prefix={<SearchOutlined />}
                    placeholder="过滤参数"
                    value={specSearch}
                    onChange={(e) => setSpecSearch(e.target.value)}
                  />
                )}
              </Flex>

              {allPropEntries.length > 0 ? (
                <div
                  style={{
                    maxHeight: specRows.length > 8 ? 400 : undefined,
                    overflowY: specRows.length > 8 ? 'auto' : undefined,
                  }}
                >
                  {specRows.length > 0 ? (
                    specRows.map((row, idx) => (
                      <div
                        key={row.key}
                        style={{
                          display: 'flex',
                          gap: 12,
                          padding: '9px 0',
                          borderBottom:
                            idx < specRows.length - 1
                              ? `1px solid ${token.colorSplit}`
                              : 'none',
                          fontSize: 13,
                          lineHeight: 1.5,
                        }}
                      >
                        <div
                          style={{
                            width: 100,
                            flexShrink: 0,
                            color: token.colorTextTertiary,
                          }}
                        >
                          {row.key}
                        </div>
                        <div
                          style={{
                            flex: 1,
                            color: token.colorText,
                            wordBreak: 'break-word',
                          }}
                        >
                          {row.value}
                        </div>
                      </div>
                    ))
                  ) : (
                    <div
                      style={{
                        padding: '16px 0',
                        color: token.colorTextTertiary,
                        fontSize: 12.5,
                      }}
                    >
                      无匹配参数
                    </div>
                  )}
                </div>
              ) : (
                <div
                  style={{
                    padding: '16px 12px',
                    borderRadius: 8,
                    background: token.colorFillQuaternary,
                    textAlign: 'center',
                    color: token.colorTextTertiary,
                    fontSize: 12.5,
                  }}
                >
                  暂无商品参数
                </div>
              )}
            </div>
          </Flex>
        </Col>

        {/* 右栏：4 张 3:4 竖图横排 + 无框粗体标题与正文流 */}
        <Col
          xs={24}
          lg={15}
          xl={16}
          style={{
            borderLeft: `1px solid ${token.colorSplit}`,
          }}
        >
          <div style={{ maxWidth: 860 }}>
            {/* 多篇成品切换器：仅在详情页且该 SKU 存在多条成品时显示 */}
            {forcedPost === undefined && sortedPosts.length > 1 && (
              <Flex justify="flex-end" style={{ marginBottom: 12 }}>
                <Segmented
                  size="small"
                  value={safePostIdx}
                  onChange={(val) => setActivePostIdx(Number(val))}
                  options={sortedPosts.map((_p, idx) => ({
                    label: `成品 ${idx + 1}`,
                    value: idx,
                  }))}
                />
              </Flex>
            )}

            {/* 1. 固定 4 列网格平铺 3:4 竖版成品单图 */}
            {finishedImages.length > 0 ? (
              <Image.PreviewGroup>
                <div
                  style={{
                    display: 'grid',
                    gridTemplateColumns: 'repeat(4, minmax(0, 1fr))',
                    gap: 12,
                  }}
                >
                  {finishedImages.map((img, idx) => (
                    <div
                      key={img.key}
                      style={{
                        position: 'relative',
                        aspectRatio: '3 / 4',
                        borderRadius: 8,
                        overflow: 'hidden',
                        background: token.colorFillQuaternary,
                      }}
                    >
                      <Image
                        src={img.url}
                        alt={`${activePost?.title || displayTitle} 图 ${idx + 1}`}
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
                          top: 8,
                          right: 8,
                          padding: '2px 8px',
                          borderRadius: 999,
                          background: 'rgba(0, 0, 0, 0.52)',
                          color: '#ffffff',
                          fontSize: 11,
                          fontWeight: 500,
                          lineHeight: 1.4,
                          fontVariantNumeric: 'tabular-nums',
                          pointerEvents: 'none',
                        }}
                      >
                        {idx + 1}/{finishedImages.length}
                      </span>
                      {finishedImages.length > 1 && (
                        <div
                          style={{
                            position: 'absolute',
                            left: 8,
                            right: 8,
                            bottom: 8,
                            display: 'flex',
                            gap: 4,
                            pointerEvents: 'none',
                          }}
                        >
                          {finishedImages.map((dot, dotIdx) => (
                            <div
                              key={`${dot.key}-bar`}
                              style={{
                                flex: 1,
                                height: 2,
                                borderRadius: 999,
                                background:
                                  dotIdx === idx
                                    ? '#ffffff'
                                    : 'rgba(255, 255, 255, 0.42)',
                              }}
                            />
                          ))}
                        </div>
                      )}
                    </div>
                  ))}
                </div>
              </Image.PreviewGroup>
            ) : (
              <div
                style={{
                  display: 'grid',
                  gridTemplateColumns: 'repeat(4, minmax(0, 1fr))',
                  gap: 12,
                }}
              >
                {PLACEHOLDER_SLOTS.map((slotKey, idx) => (
                  <Flex
                    key={slotKey}
                    vertical
                    align="center"
                    justify="center"
                    gap={6}
                    style={{
                      position: 'relative',
                      aspectRatio: '3 / 4',
                      borderRadius: 8,
                      background: token.colorFillQuaternary,
                      color: token.colorTextTertiary,
                      padding: 12,
                      textAlign: 'center',
                    }}
                  >
                    <span
                      style={{
                        position: 'absolute',
                        top: 8,
                        right: 8,
                        padding: '2px 8px',
                        borderRadius: 999,
                        background: token.colorFillSecondary,
                        color: token.colorTextTertiary,
                        fontSize: 11,
                        fontVariantNumeric: 'tabular-nums',
                      }}
                    >
                      {idx + 1}/{PLACEHOLDER_SLOTS.length}
                    </span>
                    <PictureOutlined
                      style={{ fontSize: 22, color: token.colorTextQuaternary }}
                    />
                    <Text
                      style={{
                        fontSize: 12.5,
                        color: token.colorTextTertiary,
                      }}
                    >
                      待生成成品图
                    </Text>
                  </Flex>
                ))}
              </div>
            )}

            {/* 2. 无框粗体标题 + 自然段落正文流 */}
            <div style={{ marginTop: 22, maxWidth: 680 }}>
              {activePost?.title ? (
                <div
                  style={{
                    fontSize: 18.5,
                    fontWeight: 700,
                    lineHeight: 1.45,
                    color: token.colorText,
                  }}
                >
                  {activePost.title}
                </div>
              ) : (
                <div
                  style={{
                    fontSize: 18,
                    fontWeight: 600,
                    lineHeight: 1.45,
                    color: token.colorTextQuaternary,
                  }}
                >
                  待生成种草标题
                </div>
              )}

              <div
                style={{
                  marginTop: 12,
                  fontSize: 15,
                  lineHeight: 1.85,
                  color: activePost?.bodyText
                    ? token.colorTextSecondary
                    : token.colorTextQuaternary,
                  whiteSpace: 'pre-wrap',
                  wordBreak: 'break-word',
                }}
              >
                {activePost?.bodyText ||
                  '待四宫格生图裁剪与种草文案生成后，将在此直接展示成品正文内容。'}
              </div>

              {postDateTs > 0 && (
                <div
                  style={{
                    marginTop: 14,
                    fontSize: 12,
                    color: token.colorTextTertiary,
                  }}
                >
                  {dayjs(postDateTs).format('MM-DD')}
                </div>
              )}
            </div>
          </div>
        </Col>
      </Row>

      {footerExtra && (
        <div
          style={{
            position: 'fixed',
            right: 32,
            bottom: 24,
            zIndex: 50,
          }}
        >
          {footerExtra}
        </div>
      )}
    </div>
  );
};
