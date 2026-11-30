import {
  BulbOutlined,
  CheckCircleFilled,
  LeftOutlined,
  PlusOutlined,
  ReloadOutlined,
  RightOutlined,
  ShoppingCartOutlined,
} from '@ant-design/icons';
import { Button, Flex, Space, Tag, Tooltip, Typography } from 'antd';
import React, { useState } from 'react';
import { buildJdImageUrl } from '@/services/manage/jd';
import type {
  JdContentItem,
  JdDirectionSlot,
  JdSkuPoolItem,
} from '@/services/manage/types';
import { getChannelGalleryTitle, getJdQualityMeta } from './jdGraphicSopRules';

const { Text } = Typography;

interface JdBentoGalleryProps {
  sku: JdSkuPoolItem;
  collecting?: boolean;
  canUpload?: boolean;
  onSelectPost: (item: JdContentItem) => void;
  onCreateSlot: (slotIndex: number, suggestion?: JdDirectionSlot) => void;
  onAiDraftSlot?: (slotIndex: number, suggestion?: JdDirectionSlot) => void;
  onCollectSku?: () => void;
}

function getPostImages(item: JdContentItem): string[] {
  const imgs: string[] = [];
  if (item.coverUrl) {
    imgs.push(item.coverUrl);
  }
  for (const mf of item.mediaFiles || []) {
    if (mf.mimeType?.startsWith('image/') && mf.url && !imgs.includes(mf.url)) {
      imgs.push(mf.url);
    }
  }
  return imgs;
}

interface GalleryCardProps {
  slotIndex: number;
  post?: JdContentItem;
  direction?: JdDirectionSlot;
  aspectRatio?: string;
  featured?: boolean;
  canUpload?: boolean;
  onSelectPost: (item: JdContentItem) => void;
  onCreateSlot: (slotIndex: number, suggestion?: JdDirectionSlot) => void;
  onAiDraftSlot?: (slotIndex: number, suggestion?: JdDirectionSlot) => void;
}

const GallerySlotCard: React.FC<GalleryCardProps> = ({
  slotIndex,
  post,
  direction,
  aspectRatio = '3 / 4',
  featured = false,
  canUpload = true,
  onSelectPost,
  onCreateSlot,
  onAiDraftSlot,
}) => {
  const [imgIdx, setImgIdx] = useState(0);

  if (!post) {
    return (
      <div
        style={{
          position: 'relative',
          width: '100%',
          height: '100%',
          aspectRatio: featured ? undefined : aspectRatio,
          minHeight: featured ? 260 : 148,
          borderRadius: 10,
          border: '1.5px dashed rgba(148, 163, 184, 0.55)',
          background:
            'linear-gradient(180deg, rgba(248, 250, 252, 0.96) 0%, rgba(241, 245, 249, 0.88) 100%)',
          padding: featured ? 18 : 12,
          display: 'flex',
          flexDirection: 'column',
          justifyContent: 'space-between',
          overflow: 'hidden',
        }}
      >
        <Flex justify="space-between" align="center" gap={6}>
          <Tag
            color="default"
            style={{ margin: 0, borderRadius: 999, fontSize: 11 }}
          >
            槽位 #{slotIndex} · 待制作
          </Tag>
          {direction?.directionTag && (
            <Tag
              color="geekblue"
              style={{ margin: 0, borderRadius: 999, fontSize: 11 }}
            >
              {direction.directionTag}
            </Tag>
          )}
        </Flex>

        <div style={{ margin: '8px 0' }}>
          <div
            style={{
              fontWeight: 600,
              fontSize: featured ? 15 : 12.5,
              color: '#1e293b',
              lineHeight: 1.4,
              marginBottom: 4,
              display: '-webkit-box',
              WebkitLineClamp: featured ? 3 : 2,
              WebkitBoxOrient: 'vertical',
              overflow: 'hidden',
            }}
          >
            {direction?.titleSuggestion || `差异化种草方向 #${slotIndex}`}
          </div>
          {direction?.scenePlan && (
            <div
              style={{
                fontSize: featured ? 12.5 : 11,
                color: '#64748b',
                lineHeight: 1.45,
                display: '-webkit-box',
                WebkitLineClamp: featured ? 4 : 2,
                WebkitBoxOrient: 'vertical',
                overflow: 'hidden',
              }}
            >
              {direction.scenePlan}
            </div>
          )}
        </div>

        {canUpload && (
          <Flex gap={6} wrap="wrap">
            {onAiDraftSlot && (
              <Button
                size="small"
                type="primary"
                ghost
                icon={<BulbOutlined />}
                onClick={() => onAiDraftSlot(slotIndex, direction)}
                style={{ borderRadius: 999, fontSize: 11.5 }}
              >
                AI 起稿
              </Button>
            )}
            <Button
              size="small"
              icon={<PlusOutlined />}
              onClick={() => onCreateSlot(slotIndex, direction)}
              style={{ borderRadius: 999, fontSize: 11.5 }}
            >
              上传成片
            </Button>
          </Flex>
        )}
      </div>
    );
  }

  const images = getPostImages(post);
  const safeIdx = images.length > 0 ? Math.min(imgIdx, images.length - 1) : 0;
  const currentUrl = images[safeIdx] ? buildJdImageUrl(images[safeIdx]) : '';
  const qualityMeta = getJdQualityMeta(post);

  return (
    <div
      style={{
        position: 'relative',
        width: '100%',
        height: '100%',
        aspectRatio: featured ? undefined : aspectRatio,
        minHeight: featured ? 260 : 148,
        borderRadius: 10,
        overflow: 'hidden',
        background: '#111827',
        cursor: 'pointer',
        userSelect: 'none',
      }}
      onClick={() => onSelectPost(post)}
    >
      {currentUrl ? (
        <img
          src={currentUrl}
          alt={post.title}
          style={{
            width: '100%',
            height: '100%',
            objectFit: 'cover',
            display: 'block',
          }}
        />
      ) : (
        <Flex
          vertical
          align="center"
          justify="center"
          style={{
            width: '100%',
            height: '100%',
            color: 'rgba(255,255,255,0.65)',
            padding: 12,
          }}
        >
          <Text
            style={{
              color: 'rgba(255,255,255,0.75)',
              fontSize: 12,
              textAlign: 'center',
            }}
          >
            {post.title}
          </Text>
        </Flex>
      )}

      {/* 顶部渐变与槽位/状态角标 */}
      <div
        style={{
          position: 'absolute',
          inset: '0 0 auto 0',
          padding: featured ? '10px 10px 24px' : '7px 7px 18px',
          background:
            'linear-gradient(180deg, rgba(0,0,0,0.52) 0%, transparent 100%)',
          display: 'flex',
          justifyContent: 'space-between',
          alignItems: 'flex-start',
          gap: 4,
          pointerEvents: 'none',
        }}
      >
        <span
          style={{
            background: 'rgba(15, 23, 42, 0.72)',
            color: '#fff',
            fontSize: featured ? 11.5 : 10.5,
            fontWeight: 600,
            padding: featured ? '2px 8px' : '1px 6px',
            borderRadius: 999,
            maxWidth: '64%',
            overflow: 'hidden',
            textOverflow: 'ellipsis',
            whiteSpace: 'nowrap',
            backdropFilter: 'blur(4px)',
          }}
        >
          #{slotIndex}{' '}
          {post.directionTag || direction?.directionTag || '种草图文'}
        </span>

        <span
          style={{
            background: qualityMeta.badgeBg,
            color: '#fff',
            fontSize: featured ? 11 : 10,
            fontWeight: 600,
            padding: featured ? '2px 7px' : '1px 6px',
            borderRadius: 999,
          }}
        >
          {qualityMeta.shortLabel}
        </span>
      </div>

      {/* 图集左右切图按钮（参考图 3 大卡多图切换体验） */}
      {images.length > 1 && (
        <>
          <button
            type="button"
            aria-label="上一张组图"
            onClick={(e) => {
              e.stopPropagation();
              setImgIdx((prev) => (prev - 1 + images.length) % images.length);
            }}
            style={{
              position: 'absolute',
              left: 6,
              top: '50%',
              transform: 'translateY(-50%)',
              width: 24,
              height: 24,
              borderRadius: '50%',
              border: 'none',
              background: 'rgba(0,0,0,0.45)',
              color: '#fff',
              display: 'flex',
              alignItems: 'center',
              justifyContent: 'center',
              cursor: 'pointer',
            }}
          >
            <LeftOutlined style={{ fontSize: 11 }} />
          </button>
          <button
            type="button"
            aria-label="下一张组图"
            onClick={(e) => {
              e.stopPropagation();
              setImgIdx((prev) => (prev + 1) % images.length);
            }}
            style={{
              position: 'absolute',
              right: 6,
              top: '50%',
              transform: 'translateY(-50%)',
              width: 24,
              height: 24,
              borderRadius: '50%',
              border: 'none',
              background: 'rgba(0,0,0,0.45)',
              color: '#fff',
              display: 'flex',
              alignItems: 'center',
              justifyContent: 'center',
              cursor: 'pointer',
            }}
          >
            <RightOutlined style={{ fontSize: 11 }} />
          </button>
        </>
      )}

      {/* 底部渐变 + 标题 + 页码胶囊 + 分段进度条（还原图 3） */}
      <div
        style={{
          position: 'absolute',
          inset: 'auto 0 0 0',
          padding: featured ? '28px 10px 8px' : '20px 8px 6px',
          background:
            'linear-gradient(0deg, rgba(0,0,0,0.78) 0%, transparent 100%)',
          color: '#fff',
        }}
      >
        <Flex
          justify="space-between"
          align="flex-end"
          gap={6}
          style={{ marginBottom: images.length > 1 ? 6 : 0 }}
        >
          <div
            style={{
              fontSize: featured ? 13 : 11.5,
              fontWeight: 600,
              lineHeight: 1.35,
              flex: 1,
              minWidth: 0,
              overflow: 'hidden',
              textOverflow: 'ellipsis',
              whiteSpace: 'nowrap',
              textShadow: '0 1px 2px rgba(0,0,0,0.5)',
            }}
          >
            {post.title}
          </div>
          <span
            style={{
              background: 'rgba(0,0,0,0.58)',
              color: '#fff',
              fontSize: 11,
              fontWeight: 600,
              padding: '1px 7px',
              borderRadius: 999,
              flexShrink: 0,
              fontVariantNumeric: 'tabular-nums',
            }}
          >
            {images.length > 0 ? `${safeIdx + 1}/${images.length}` : '0图'}
          </span>
        </Flex>

        {images.length > 1 && (
          <div style={{ display: 'flex', gap: 4 }}>
            {images.slice(0, 10).map((url, idx) => (
              <div
                key={`bar-${post.id}-${url}`}
                style={{
                  flex: 1,
                  height: 2.5,
                  borderRadius: 999,
                  background:
                    idx === safeIdx ? '#ffffff' : 'rgba(255,255,255,0.36)',
                  transition: 'background 0.2s',
                }}
              />
            ))}
          </div>
        )}
      </div>
    </div>
  );
};

export const JdBentoGallery: React.FC<JdBentoGalleryProps> = ({
  sku,
  collecting = false,
  canUpload = true,
  onSelectPost,
  onCreateSlot,
  onAiDraftSlot,
  onCollectSku,
}) => {
  const maxCount = Math.min(5, Math.max(1, sku.maxCount || 5));
  const galleryTitle = getChannelGalleryTitle(sku.catL1, sku.catL2);
  const coverUrl = buildJdImageUrl(sku.coverUrl || sku.mainImages?.[0]);

  // 将已产出稿件按 slotIndex 映射进 1..maxCount 槽位，无 slotIndex 的顺位补空位
  const slotPosts = new Array<JdContentItem | undefined>(maxCount);
  const unslotted: JdContentItem[] = [];
  for (const it of sku.items || []) {
    const sIdx = it.slotIndex || 0;
    if (sIdx >= 1 && sIdx <= maxCount && !slotPosts[sIdx - 1]) {
      slotPosts[sIdx - 1] = it;
    } else {
      unslotted.push(it);
    }
  }
  for (const it of unslotted) {
    const emptyIdx = slotPosts.findIndex((p) => !p);
    if (emptyIdx >= 0) {
      slotPosts[emptyIdx] = it;
    }
  }

  const getDirection = (idx: number): JdDirectionSlot | undefined =>
    (sku.directions || []).find((d) => d.slotIndex === idx) ||
    sku.directions?.[idx - 1];

  const renderGrid = () => {
    if (maxCount === 1) {
      return (
        <div style={{ maxWidth: 320, margin: '0 auto' }}>
          <GallerySlotCard
            slotIndex={1}
            post={slotPosts[0]}
            direction={getDirection(1)}
            featured
            aspectRatio="3 / 4"
            canUpload={canUpload}
            onSelectPost={onSelectPost}
            onCreateSlot={onCreateSlot}
            onAiDraftSlot={onAiDraftSlot}
          />
        </div>
      );
    }

    if (maxCount === 2) {
      return (
        <div
          style={{
            display: 'grid',
            gridTemplateColumns: 'repeat(2, minmax(0, 1fr))',
            gap: 8,
          }}
        >
          {[1, 2].map((slot) => (
            <GallerySlotCard
              key={slot}
              slotIndex={slot}
              post={slotPosts[slot - 1]}
              direction={getDirection(slot)}
              featured={slot === 1}
              aspectRatio="3 / 4"
              canUpload={canUpload}
              onSelectPost={onSelectPost}
              onCreateSlot={onCreateSlot}
              onAiDraftSlot={onAiDraftSlot}
            />
          ))}
        </div>
      );
    }

    // 3~5 条：顶部复刻参考图 3 的「左 2/3 主推大卡 + 右 1/3 上下两张 3:4 竖卡」非对称 Bento 画廊
    return (
      <Flex vertical gap={8}>
        <div
          style={{
            display: 'grid',
            gridTemplateColumns: '2fr 1fr',
            gridTemplateRows: 'auto auto',
            gap: 8,
          }}
        >
          <div style={{ gridRow: '1 / span 2', minHeight: 360 }}>
            <GallerySlotCard
              slotIndex={1}
              post={slotPosts[0]}
              direction={getDirection(1)}
              featured
              canUpload={canUpload}
              onSelectPost={onSelectPost}
              onCreateSlot={onCreateSlot}
              onAiDraftSlot={onAiDraftSlot}
            />
          </div>
          <div>
            <GallerySlotCard
              slotIndex={2}
              post={slotPosts[1]}
              direction={getDirection(2)}
              aspectRatio="3 / 4"
              canUpload={canUpload}
              onSelectPost={onSelectPost}
              onCreateSlot={onCreateSlot}
              onAiDraftSlot={onAiDraftSlot}
            />
          </div>
          <div>
            <GallerySlotCard
              slotIndex={3}
              post={slotPosts[2]}
              direction={getDirection(3)}
              aspectRatio="3 / 4"
              canUpload={canUpload}
              onSelectPost={onSelectPost}
              onCreateSlot={onCreateSlot}
              onAiDraftSlot={onAiDraftSlot}
            />
          </div>
        </div>

        {maxCount === 4 && (
          <div style={{ maxWidth: '50%' }}>
            <GallerySlotCard
              slotIndex={4}
              post={slotPosts[3]}
              direction={getDirection(4)}
              aspectRatio="3 / 4"
              canUpload={canUpload}
              onSelectPost={onSelectPost}
              onCreateSlot={onCreateSlot}
              onAiDraftSlot={onAiDraftSlot}
            />
          </div>
        )}

        {maxCount >= 5 && (
          <div
            style={{
              display: 'grid',
              gridTemplateColumns: 'repeat(2, minmax(0, 1fr))',
              gap: 8,
            }}
          >
            {[4, 5].map((slot) => (
              <GallerySlotCard
                key={slot}
                slotIndex={slot}
                post={slotPosts[slot - 1]}
                direction={getDirection(slot)}
                aspectRatio="3 / 4"
                canUpload={canUpload}
                onSelectPost={onSelectPost}
                onCreateSlot={onCreateSlot}
                onAiDraftSlot={onAiDraftSlot}
              />
            ))}
          </div>
        )}
      </Flex>
    );
  };

  return (
    <div
      style={{
        borderRadius: 16,
        overflow: 'hidden',
        border: '1px solid var(--ant-color-border-secondary)',
        background: '#ffffff',
        boxShadow: '0 8px 24px rgba(15, 23, 42, 0.06)',
      }}
    >
      {/* 1. 参考图 3 顶部模拟导航栏 */}
      <Flex
        justify="space-between"
        align="center"
        wrap="wrap"
        gap={8}
        style={{
          padding: '12px 16px',
          borderBottom: '1px solid #f1f5f9',
          background: '#ffffff',
        }}
      >
        <Flex align="center" gap={8}>
          <LeftOutlined style={{ fontSize: 13, color: '#334155' }} />
          <Text strong style={{ fontSize: 16, color: '#0f172a' }}>
            {galleryTitle}
          </Text>
          <span
            style={{
              background: '#dcfce7',
              color: '#15803d',
              fontSize: 11.5,
              fontWeight: 600,
              padding: '3px 10px',
              borderRadius: 999,
              display: 'inline-flex',
              alignItems: 'center',
              gap: 4,
            }}
          >
            <CheckCircleFilled style={{ fontSize: 11 }} /> 选好物 逛点评
          </span>
        </Flex>

        <Space size={6}>
          <Tag color="blue" style={{ margin: 0, borderRadius: 999 }}>
            画廊成片：{sku.producedCount} / {maxCount} 条（上限 5 条）
          </Tag>
          {sku.approvedCount > 0 && (
            <Tag color="success" style={{ margin: 0, borderRadius: 999 }}>
              已过审 {sku.approvedCount}
            </Tag>
          )}
        </Space>
      </Flex>

      {/* 2. 中部 1~5 条画廊展示网格 */}
      <div style={{ padding: 12, background: '#f8fafc' }}>{renderGrid()}</div>

      {/* 3. 参考图 3 底部深色悬浮京东商卡条 */}
      <Flex
        justify="space-between"
        align="center"
        wrap="wrap"
        gap={12}
        style={{
          padding: '10px 14px',
          background: '#16161a',
          color: '#ffffff',
        }}
      >
        <Flex align="center" gap={10} style={{ minWidth: 0, flex: 1 }}>
          <div
            style={{
              width: 44,
              height: 44,
              borderRadius: 8,
              overflow: 'hidden',
              background: '#27272a',
              flexShrink: 0,
              display: 'flex',
              alignItems: 'center',
              justifyContent: 'center',
            }}
          >
            {coverUrl ? (
              <img
                src={coverUrl}
                alt={sku.skuName}
                style={{ width: '100%', height: '100%', objectFit: 'cover' }}
              />
            ) : (
              <ShoppingCartOutlined
                style={{ color: '#a1a1aa', fontSize: 18 }}
              />
            )}
          </div>
          <div style={{ minWidth: 0, flex: 1 }}>
            <Flex align="baseline" gap={8} wrap="wrap">
              <span style={{ fontSize: 18, fontWeight: 700, color: '#ffffff' }}>
                {sku.price > 0 ? `¥${sku.price.toFixed(1)}` : '待采集报价'}
              </span>
              {sku.brand && (
                <span style={{ fontSize: 11.5, color: '#fb923c' }}>
                  {sku.brand}
                </span>
              )}
              <span style={{ fontSize: 11.5, color: '#a1a1aa' }}>
                SKU: {sku.skuId}
              </span>
            </Flex>
            <div
              style={{
                fontSize: 12,
                color: '#d4d4d8',
                overflow: 'hidden',
                textOverflow: 'ellipsis',
                whiteSpace: 'nowrap',
              }}
            >
              {sku.collectedTitle || sku.skuName}
            </div>
          </div>
        </Flex>

        <Space size={8}>
          {onCollectSku && (
            <Tooltip title="调用万邦采集接口补全/刷新商品主图、价格与规格参数锚点">
              <Button
                size="small"
                icon={<ReloadOutlined />}
                loading={collecting}
                onClick={onCollectSku}
                style={{
                  borderRadius: 999,
                  background: '#fef3c7',
                  borderColor: '#fde68a',
                  color: '#b45309',
                  fontWeight: 600,
                }}
              >
                {sku.collectStatus === 'success' ? '刷新商详' : '采集商详'}
              </Button>
            </Tooltip>
          )}
          {canUpload && sku.producedCount < maxCount && (
            <Button
              size="small"
              type="primary"
              danger
              icon={<PlusOutlined />}
              onClick={() => {
                const nextEmpty = slotPosts.findIndex((p) => !p);
                const slot = nextEmpty >= 0 ? nextEmpty + 1 : 1;
                onCreateSlot(slot, getDirection(slot));
              }}
              style={{ borderRadius: 999, fontWeight: 600 }}
            >
              新增成片 ({sku.producedCount}/{maxCount})
            </Button>
          )}
        </Space>
      </Flex>
    </div>
  );
};
