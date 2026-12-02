import {
  BorderOutlined,
  CheckCircleOutlined,
  ExpandOutlined,
  HeartOutlined,
  LeftOutlined,
  MessageOutlined,
  RightOutlined,
  ShareAltOutlined,
  StarOutlined,
  WarningOutlined,
} from '@ant-design/icons';
import {
  Avatar,
  Button,
  Empty,
  Flex,
  Image,
  Space,
  Switch,
  Tag,
  Tooltip,
  Typography,
} from 'antd';
import dayjs from 'dayjs';
import React, { useMemo, useState } from 'react';
import { buildJdImageUrl } from '@/services/manage/jd';
import type { JdContentItem, JdSkuPoolItem } from '@/services/manage/types';
import {
  hasSpaceUsedAsBreakInTitle,
  type SopWordHit,
  scanSopSensitiveWords,
} from './jdGraphicSopRules';
import { JD_IMAGE_FALLBACK_DATA_URI, JdThumb } from './JdSafeImage';

const { Text } = Typography;

interface JdMobilePostPreviewProps {
  item: JdContentItem;
  sku?: JdSkuPoolItem | null;
}

function renderHighlightedBody(
  text: string,
  hits: SopWordHit[],
): React.ReactNode {
  if (!text) return <Text type="secondary">暂无种草正文内容</Text>;
  if (hits.length === 0) {
    return text;
  }
  const escaped = hits
    .map((h) => h.word.replace(/[.*+?^${}()|[\]\\]/g, '\\$&'))
    .filter(Boolean);
  if (escaped.length === 0) return text;

  const regex = new RegExp(`(${escaped.join('|')})`, 'gi');
  const parts = text.split(regex);
  const hitMap = new Map<string, SopWordHit>();
  for (const h of hits) {
    hitMap.set(h.word.toLowerCase(), h);
  }

  let offset = 0;
  return parts.map((part) => {
    const segKey = `seg-${offset}-${part.length}`;
    offset += part.length;
    const matched = hitMap.get(part.toLowerCase());
    if (!matched) {
      return <React.Fragment key={segKey}>{part}</React.Fragment>;
    }
    const isErr = matched.severity === 'error';
    return (
      <Tooltip
        key={segKey}
        title={`${matched.category}「${matched.word}」：${matched.suggestion}`}
      >
        <mark
          style={{
            background: isErr ? '#fee2e2' : '#fef3c7',
            color: isErr ? '#b91c1c' : '#92400e',
            padding: '0 3px',
            borderRadius: 4,
            borderBottom: `2px solid ${isErr ? '#ef4444' : '#f59e0b'}`,
            cursor: 'help',
          }}
        >
          {part}
        </mark>
      </Tooltip>
    );
  });
}

export const JdMobilePostPreview: React.FC<JdMobilePostPreviewProps> = ({
  item,
  sku,
}) => {
  const [activeIdx, setActiveIdx] = useState(0);
  const [showSafeFrame, setShowSafeFrame] = useState(false);
  const [containMode, setContainMode] = useState(false);
  const [lightboxOpen, setLightboxOpen] = useState(false);
  const [imgMetaMap, setImgMetaMap] = useState<
    Record<string, { w: number; h: number }>
  >({});

  const images = useMemo(() => {
    const urls: string[] = [];
    if (item.coverUrl) urls.push(item.coverUrl);
    for (const mf of item.mediaFiles || []) {
      if (
        mf.mimeType?.startsWith('image/') &&
        mf.url &&
        !urls.includes(mf.url)
      ) {
        urls.push(mf.url);
      }
    }
    return urls.map((u) => buildJdImageUrl(u)).filter(Boolean);
  }, [item.coverUrl, item.mediaFiles]);

  const safeIdx =
    images.length > 0 ? Math.min(activeIdx, images.length - 1) : 0;
  const activeUrl = images[safeIdx] || '';
  const activeDims = activeUrl ? imgMetaMap[activeUrl] : undefined;

  const ratioStatus = useMemo(() => {
    if (!activeDims?.w || !activeDims.h) return null;
    const ratio = activeDims.w / activeDims.h;
    const is34 = Math.abs(ratio - 0.75) <= 0.04;
    const is1080 = Math.min(activeDims.w, activeDims.h) >= 1080;
    return {
      w: activeDims.w,
      h: activeDims.h,
      is34,
      is1080,
    };
  }, [activeDims]);

  const titleHasSpace = hasSpaceUsedAsBreakInTitle(item.title);
  const wordHits = useMemo(
    () => scanSopSensitiveWords(`${item.title}\n${item.bodyText}`),
    [item.title, item.bodyText],
  );

  const productThumb = buildJdImageUrl(sku?.coverUrl || sku?.mainImages?.[0]);
  const productTitle =
    item.productName || sku?.collectedTitle || sku?.skuName || '关联京东商品';
  const productUrl =
    item.productUrl ||
    sku?.productUrl ||
    (item.skuId ? `https://item.jd.com/${item.skuId}.html` : '');

  return (
    <Flex vertical gap={10} align="center" style={{ width: '100%' }}>
      {/* 顶部质检辅助工具条 */}
      <Flex
        justify="space-between"
        align="center"
        wrap="wrap"
        gap={8}
        style={{
          width: '100%',
          maxWidth: 430,
          padding: '8px 12px',
          borderRadius: 10,
          background: 'var(--ant-color-fill-tertiary)',
          border: '1px solid var(--ant-color-border-secondary)',
        }}
      >
        <Space size={10} wrap>
          <Tooltip title="开启后在 3:4 画面四周叠出 8%（黄虚线）与 10%（红虚线）安全边距，快速查头顶/商品/花字是否切边">
            <Flex align="center" gap={6}>
              <BorderOutlined style={{ fontSize: 13, color: '#d97706' }} />
              <Text style={{ fontSize: 12 }}>8~10%安全边距</Text>
              <Switch
                size="small"
                checked={showSafeFrame}
                onChange={setShowSafeFrame}
              />
            </Flex>
          </Tooltip>
          <Flex align="center" gap={6}>
            <Text style={{ fontSize: 12 }}>完整看图</Text>
            <Switch
              size="small"
              checked={containMode}
              onChange={setContainMode}
            />
          </Flex>
        </Space>

        <Space size={6}>
          {ratioStatus && (
            <Tag
              color={
                ratioStatus.is34 && ratioStatus.is1080 ? 'success' : 'warning'
              }
              icon={
                ratioStatus.is34 && ratioStatus.is1080 ? (
                  <CheckCircleOutlined />
                ) : (
                  <WarningOutlined />
                )
              }
              style={{ margin: 0, fontSize: 11 }}
            >
              {ratioStatus.w}×{ratioStatus.h}{' '}
              {ratioStatus.is34 ? '3:4' : '非3:4'}
            </Tag>
          )}
          {images.length > 0 && (
            <Button
              size="small"
              icon={<ExpandOutlined />}
              onClick={() => setLightboxOpen(true)}
            >
              放大
            </Button>
          )}
        </Space>
      </Flex>

      {/* 参考图 5 & 图 6：仿真京东种草 App 上图 + 挂载商卡 + 下文阅读视图 */}
      <div
        style={{
          width: '100%',
          maxWidth: 430,
          borderRadius: 18,
          overflow: 'hidden',
          border: '1px solid #e2e8f0',
          background: '#ffffff',
          boxShadow: '0 10px 28px rgba(15, 23, 42, 0.08)',
        }}
      >
        {/* 1. App 顶栏 */}
        <Flex
          justify="space-between"
          align="center"
          style={{
            padding: '10px 14px',
            borderBottom: '1px solid #f1f5f9',
            background: '#ffffff',
          }}
        >
          <Flex align="center" gap={10}>
            <LeftOutlined style={{ fontSize: 14, color: '#334155' }} />
            <Avatar size={28} style={{ background: '#e11d48', fontSize: 12 }}>
              {(item.uploaderName || '达')[0]}
            </Avatar>
            <div>
              <div
                style={{
                  fontSize: 13.5,
                  fontWeight: 600,
                  color: '#0f172a',
                  lineHeight: 1.2,
                }}
              >
                {item.uploaderName || item.orgName || '种草创作者'}
              </div>
              {item.channel && (
                <div style={{ fontSize: 10.5, color: '#64748b' }}>
                  {item.channel}
                </div>
              )}
            </div>
          </Flex>
          <Space size={10}>
            <span
              style={{
                border: '1px solid #f43f5e',
                color: '#f43f5e',
                fontSize: 11.5,
                padding: '2px 12px',
                borderRadius: 999,
              }}
            >
              关注
            </span>
            <ShareAltOutlined style={{ fontSize: 16, color: '#334155' }} />
          </Space>
        </Flex>

        {/* 2. 上部：3:4 轮播大图 */}
        <div
          style={{
            position: 'relative',
            width: '100%',
            aspectRatio: '3 / 4',
            background: '#0f172a',
            overflow: 'hidden',
          }}
        >
          {activeUrl ? (
            <img
              src={activeUrl}
              alt=""
              onError={(e) => {
                e.currentTarget.onerror = null;
                e.currentTarget.src = JD_IMAGE_FALLBACK_DATA_URI;
              }}
              onLoad={(e) => {
                const target = e.currentTarget;
                if (target.naturalWidth && target.naturalHeight) {
                  setImgMetaMap((prev) => ({
                    ...prev,
                    [activeUrl]: {
                      w: target.naturalWidth,
                      h: target.naturalHeight,
                    },
                  }));
                }
              }}
              style={{
                width: '100%',
                height: '100%',
                objectFit: containMode ? 'contain' : 'cover',
                display: 'block',
              }}
            />
          ) : (
            <Flex
              align="center"
              justify="center"
              style={{ width: '100%', height: '100%', background: '#f8fafc' }}
            >
              <Empty
                image={Empty.PRESENTED_IMAGE_SIMPLE}
                description="尚未上传 3:4 实拍组图（SOP 要求 3～20 张）"
              />
            </Flex>
          )}

          {/* 8% ~ 10% 安全边距检测叠加层 */}
          {showSafeFrame && activeUrl && (
            <>
              <div
                style={{
                  position: 'absolute',
                  inset: '8%',
                  border: '1.5px dashed rgba(245, 158, 11, 0.95)',
                  pointerEvents: 'none',
                }}
              />
              <div
                style={{
                  position: 'absolute',
                  inset: '10%',
                  border: '1.5px dashed rgba(239, 68, 68, 0.95)',
                  pointerEvents: 'none',
                }}
              >
                <span
                  style={{
                    position: 'absolute',
                    top: 4,
                    left: 6,
                    background: 'rgba(220, 38, 38, 0.85)',
                    color: '#fff',
                    fontSize: 10,
                    padding: '1px 6px',
                    borderRadius: 4,
                  }}
                >
                  10% 安全区（花字/头顶/机身禁越界）
                </span>
              </div>
            </>
          )}

          {images.length > 0 && (
            <span
              style={{
                position: 'absolute',
                top: 10,
                right: 10,
                background: 'rgba(0,0,0,0.55)',
                color: '#fff',
                fontSize: 11.5,
                padding: '2px 8px',
                borderRadius: 999,
                fontVariantNumeric: 'tabular-nums',
              }}
            >
              {safeIdx + 1}/{images.length}
            </span>
          )}

          {images.length > 1 && (
            <>
              <button
                type="button"
                aria-label="上一张图"
                onClick={() =>
                  setActiveIdx((p) => (p - 1 + images.length) % images.length)
                }
                style={{
                  position: 'absolute',
                  left: 8,
                  top: '50%',
                  transform: 'translateY(-50%)',
                  width: 28,
                  height: 28,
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
                <LeftOutlined style={{ fontSize: 12 }} />
              </button>
              <button
                type="button"
                aria-label="下一张图"
                onClick={() => setActiveIdx((p) => (p + 1) % images.length)}
                style={{
                  position: 'absolute',
                  right: 8,
                  top: '50%',
                  transform: 'translateY(-50%)',
                  width: 28,
                  height: 28,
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
                <RightOutlined style={{ fontSize: 12 }} />
              </button>

              <div
                style={{
                  position: 'absolute',
                  left: 10,
                  right: 10,
                  bottom: 8,
                  display: 'flex',
                  gap: 4,
                }}
              >
                {images.map((u, idx) => (
                  <button
                    type="button"
                    key={`dot-${u}`}
                    aria-label={`切换到第${idx + 1}张`}
                    onClick={() => setActiveIdx(idx)}
                    style={{
                      flex: 1,
                      height: 3,
                      border: 'none',
                      padding: 0,
                      borderRadius: 999,
                      cursor: 'pointer',
                      background:
                        idx === safeIdx ? '#ffffff' : 'rgba(255,255,255,0.42)',
                    }}
                  />
                ))}
              </div>
            </>
          )}
        </div>

        {/* 缩略图胶片条（方便审稿秒切内页） */}
        {images.length > 1 && (
          <Flex
            gap={6}
            style={{
              padding: '8px 12px 2px',
              overflowX: 'auto',
              background: '#ffffff',
            }}
          >
            {images.map((u, idx) => (
              <button
                type="button"
                key={`thumb-${u}`}
                aria-label={`预览第${idx + 1}张`}
                onClick={() => setActiveIdx(idx)}
                style={{
                  width: 42,
                  height: 56,
                  padding: 0,
                  borderRadius: 6,
                  overflow: 'hidden',
                  border:
                    idx === safeIdx ? '2px solid #1677ff' : '1px solid #e2e8f0',
                  flexShrink: 0,
                  cursor: 'pointer',
                  background: '#f1f5f9',
                }}
              >
                <img
                  src={u}
                  alt=""
                  loading="lazy"
                  decoding="async"
                  onError={(e) => {
                    e.currentTarget.onerror = null;
                    e.currentTarget.src = JD_IMAGE_FALLBACK_DATA_URI;
                  }}
                  style={{ width: '100%', height: '100%', objectFit: 'cover' }}
                />
              </button>
            ))}
          </Flex>
        )}

        {/* 3. 中部：参考图 5 & 图 6 挂载京东商卡条 */}
        <div style={{ padding: '10px 14px 4px' }}>
          <Flex
            align="center"
            justify="space-between"
            gap={10}
            style={{
              padding: '8px 10px',
              borderRadius: 10,
              border: '1px solid #e2e8f0',
              background: '#fafafa',
            }}
          >
            <Flex align="center" gap={10} style={{ minWidth: 0, flex: 1 }}>
              <JdThumb
                src={productThumb}
                width={42}
                height={42}
                borderRadius={6}
                bordered={false}
                style={{ background: '#f1f5f9' }}
              />
              <div style={{ minWidth: 0, flex: 1 }}>
                <Flex align="center" gap={6}>
                  <span
                    style={{
                      background: '#e11d48',
                      color: '#fff',
                      fontSize: 10,
                      fontWeight: 600,
                      padding: '0 4px',
                      borderRadius: 3,
                      flexShrink: 0,
                    }}
                  >
                    自营
                  </span>
                  {productUrl ? (
                    <a
                      href={productUrl}
                      target="_blank"
                      rel="noreferrer"
                      style={{
                        fontSize: 12.5,
                        color: '#0f172a',
                        fontWeight: 500,
                        overflow: 'hidden',
                        textOverflow: 'ellipsis',
                        whiteSpace: 'nowrap',
                      }}
                    >
                      {productTitle}
                    </a>
                  ) : (
                    <Text ellipsis style={{ fontSize: 12.5, color: '#0f172a' }}>
                      {productTitle}
                    </Text>
                  )}
                </Flex>
                <div
                  style={{
                    fontSize: 13,
                    fontWeight: 700,
                    color: '#0f172a',
                    marginTop: 2,
                  }}
                >
                  {sku?.price
                    ? `¥${sku.price.toFixed(1)}`
                    : `SKU ${item.skuId || '-'}`}
                </div>
              </div>
            </Flex>
            <StarOutlined
              style={{ fontSize: 16, color: '#64748b', flexShrink: 0 }}
            />
          </Flex>
        </div>

        {/* 4. 下部：参考图 5 & 图 6 标题 + 种草正文流（带敏感词荧光高亮） */}
        <div style={{ padding: '10px 16px 14px', color: '#0f172a' }}>
          <div
            style={{
              fontSize: 16,
              fontWeight: 700,
              lineHeight: 1.45,
              marginBottom: 8,
              textDecoration: titleHasSpace
                ? 'underline wavy #ef4444'
                : undefined,
            }}
          >
            {item.title || '（无标题）'}
          </div>

          <div
            style={{
              fontSize: 13.5,
              lineHeight: 1.8,
              color: '#334155',
              whiteSpace: 'pre-wrap',
              wordBreak: 'break-word',
            }}
          >
            {renderHighlightedBody(item.bodyText || '', wordHits)}
          </div>

          <div style={{ marginTop: 12, fontSize: 11.5, color: '#94a3b8' }}>
            {dayjs(item.updatedAt || Date.now()).format('MM-DD')} · 槽位 #
            {item.slotIndex || 1}
            {item.directionTag ? ` · ${item.directionTag}` : ''}
          </div>
        </div>

        {/* 5. App 互动底栏 */}
        <Flex
          justify="space-between"
          align="center"
          style={{
            padding: '8px 14px',
            borderTop: '1px solid #f1f5f9',
            background: '#ffffff',
          }}
        >
          <div
            style={{
              flex: 1,
              marginRight: 16,
              padding: '5px 12px',
              borderRadius: 999,
              background: '#f1f5f9',
              color: '#94a3b8',
              fontSize: 12,
            }}
          >
            说点什么....
          </div>
          <Space size={16} style={{ color: '#475569', fontSize: 13 }}>
            <span>
              <MessageOutlined /> 0
            </span>
            <span>
              <HeartOutlined /> 0
            </span>
          </Space>
        </Flex>
      </div>

      {/* 高清灯箱组（支持多图放大检查细节与文字） */}
      {images.length > 0 && (
        <div style={{ display: 'none' }}>
          <Image.PreviewGroup
            preview={{
              open: lightboxOpen,
              current: safeIdx,
              onOpenChange: (vis) => setLightboxOpen(vis),
              onChange: (cur) => setActiveIdx(cur),
            }}
          >
            {images.map((u, idx) => (
              <Image key={`lb-${u}`} src={u} alt={`${item.title}-${idx + 1}`} />
            ))}
          </Image.PreviewGroup>
        </div>
      )}
    </Flex>
  );
};
