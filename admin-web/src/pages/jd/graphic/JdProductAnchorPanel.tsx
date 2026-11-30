import {
  CheckCircleOutlined,
  CopyOutlined,
  ExclamationCircleOutlined,
  LinkOutlined,
  ReloadOutlined,
  ShoppingOutlined,
} from '@ant-design/icons';
import {
  Alert,
  App,
  Button,
  Card,
  Descriptions,
  Empty,
  Flex,
  Image,
  Space,
  Tag,
  Tooltip,
  Typography,
} from 'antd';
import React from 'react';
import { buildJdImageUrl } from '@/services/manage/jd';
import type { JdContentItem, JdSkuPoolItem } from '@/services/manage/types';
import { detectSopSpecialHints, getJdQualityMeta } from './jdGraphicSopRules';

const { Text } = Typography;

interface JdProductAnchorPanelProps {
  sku?: JdSkuPoolItem | null;
  fallbackItem?: Pick<
    JdContentItem,
    | 'skuId'
    | 'productName'
    | 'productUrl'
    | 'category'
    | 'catL1'
    | 'catL2'
    | 'catL3'
  > | null;
  activePostId?: number;
  collecting?: boolean;
  onCollectSku?: () => void;
  onSwitchSiblingPost?: (post: JdContentItem) => void;
}

export const JdProductAnchorPanel: React.FC<JdProductAnchorPanelProps> = ({
  sku,
  fallbackItem,
  activePostId,
  collecting = false,
  onCollectSku,
  onSwitchSiblingPost,
}) => {
  const { message } = App.useApp();

  const skuId = sku?.skuId || fallbackItem?.skuId || '';
  const skuName =
    sku?.skuName || fallbackItem?.productName || '未匹配到 SKU 名称';
  const productUrl =
    sku?.productUrl ||
    fallbackItem?.productUrl ||
    (skuId ? `https://item.jd.com/${skuId}.html` : '');
  const catBreadcrumb = [
    sku?.catL1 || fallbackItem?.catL1,
    sku?.catL2 || fallbackItem?.catL2,
    sku?.catL3 || fallbackItem?.catL3 || fallbackItem?.category,
  ]
    .filter(Boolean)
    .join(' / ');

  const specialHints = detectSopSpecialHints(
    sku?.catL1 || fallbackItem?.catL1 || '',
    sku?.catL2 || fallbackItem?.catL2 || '',
    sku?.catL3 || fallbackItem?.catL3 || fallbackItem?.category || '',
    sku?.collectedTitle || skuName,
  );
  if (sku?.forbiddenRisk && !specialHints.includes(sku.forbiddenRisk)) {
    specialHints.unshift(sku.forbiddenRisk);
  }

  const refImages = [
    ...(sku?.mainImages || []),
    ...(sku?.skuImages || []),
  ].slice(0, 8);
  const propEntries = Object.entries(sku?.props || {}).slice(0, 14);

  return (
    <Flex vertical gap={12}>
      {/* 1. 商品身份与三级分类卡 */}
      <Card
        size="small"
        variant="outlined"
        style={{ borderRadius: 12 }}
        styles={{ body: { padding: 14 } }}
      >
        <Flex
          justify="space-between"
          align="flex-start"
          gap={8}
          style={{ marginBottom: 8 }}
        >
          <Space size={6} wrap>
            <ShoppingOutlined style={{ color: '#e11d48' }} />
            <Text strong style={{ fontSize: 14 }}>
              商品事实锚点卡
            </Text>
            {catBreadcrumb && (
              <Tag color="geekblue" style={{ margin: 0 }}>
                {catBreadcrumb}
              </Tag>
            )}
          </Space>
          {sku && (
            <Tag
              color={sku.collectStatus === 'success' ? 'success' : 'default'}
              icon={
                sku.collectStatus === 'success' ? (
                  <CheckCircleOutlined />
                ) : undefined
              }
              style={{ margin: 0 }}
            >
              {sku.collectStatus === 'success' ? '已采集商详' : '待采集商详'}
            </Tag>
          )}
        </Flex>

        <Text
          strong
          style={{
            fontSize: 13.5,
            display: 'block',
            marginBottom: 8,
            lineHeight: 1.45,
          }}
        >
          {sku?.collectedTitle || skuName}
        </Text>

        <Flex align="center" wrap="wrap" gap={8} style={{ marginBottom: 10 }}>
          {skuId && (
            <Tag
              color="blue"
              style={{ margin: 0, cursor: 'pointer' }}
              onClick={() => {
                void navigator.clipboard.writeText(skuId);
                message.success(`已复制 SKU：${skuId}`);
              }}
            >
              SKU: {skuId} <CopyOutlined style={{ marginLeft: 4 }} />
            </Tag>
          )}
          {sku?.price ? (
            <Tag color="volcano" style={{ margin: 0, fontWeight: 600 }}>
              ¥{sku.price.toFixed(2)}
            </Tag>
          ) : null}
          {sku?.brand && <Tag style={{ margin: 0 }}>{sku.brand}</Tag>}
          {productUrl && (
            <Tooltip title="SOP 1.1：建议在同一商详页直接替换 URL 中的 SKU 编号核验，降低账号跳转风控">
              <Button
                size="small"
                type="link"
                icon={<LinkOutlined />}
                href={productUrl}
                target="_blank"
                rel="noreferrer"
                style={{ padding: 0, height: 'auto', fontSize: 12 }}
              >
                京东商详原页
              </Button>
            </Tooltip>
          )}
        </Flex>

        {onCollectSku && (
          <Button
            block
            size="small"
            icon={<ReloadOutlined />}
            loading={collecting}
            onClick={onCollectSku}
          >
            {sku?.collectStatus === 'success'
              ? '刷新万邦商详主图与参数锚点'
              : '立即调用万邦采集商详事实锚点'}
          </Button>
        )}
      </Card>

      {/* 2. 类目 / 品牌专条警示 */}
      {specialHints.length > 0 && (
        <Alert
          type={
            specialHints.some((h) => h.includes('⛔')) ? 'error' : 'warning'
          }
          showIcon
          icon={<ExclamationCircleOutlined />}
          title="SOP 类目与品牌专项红线"
          description={
            <Flex vertical gap={4}>
              {specialHints.map((h) => (
                <div key={h} style={{ fontSize: 12 }}>
                  {h}
                </div>
              ))}
            </Flex>
          }
        />
      )}

      {/* 3. 同 SKU 产能进度与防雷同对照 */}
      {sku && (
        <Card
          size="small"
          variant="outlined"
          title={`同 SKU 方向防雷同对照（${sku.producedCount} / ${sku.maxCount} 篇）`}
          style={{ borderRadius: 12 }}
          styles={{ body: { padding: '10px 12px' } }}
        >
          {sku.items.length === 0 ? (
            <Text type="secondary" style={{ fontSize: 12 }}>
              当前 SKU 暂无其他已提交图文稿件
            </Text>
          ) : (
            <Flex vertical gap={6}>
              {sku.items.map((sib) => {
                const isCur = sib.id === activePostId;
                const qMeta = getJdQualityMeta(sib);
                const thumb = buildJdImageUrl(
                  sib.coverUrl || sib.mediaFiles?.[0]?.url,
                );
                return (
                  <Flex
                    key={sib.id}
                    align="center"
                    justify="space-between"
                    gap={8}
                    onClick={() => onSwitchSiblingPost?.(sib)}
                    style={{
                      padding: '6px 8px',
                      borderRadius: 8,
                      cursor: onSwitchSiblingPost ? 'pointer' : 'default',
                      background: isCur
                        ? 'var(--ant-color-primary-bg)'
                        : 'var(--ant-color-fill-tertiary)',
                      border: isCur
                        ? '1px solid var(--ant-color-primary-border)'
                        : '1px solid transparent',
                    }}
                  >
                    <Flex
                      align="center"
                      gap={8}
                      style={{ minWidth: 0, flex: 1 }}
                    >
                      <div
                        style={{
                          width: 32,
                          height: 42,
                          borderRadius: 4,
                          overflow: 'hidden',
                          background: '#e2e8f0',
                          flexShrink: 0,
                        }}
                      >
                        {thumb && (
                          <img
                            src={thumb}
                            alt={sib.title}
                            style={{
                              width: '100%',
                              height: '100%',
                              objectFit: 'cover',
                            }}
                          />
                        )}
                      </div>
                      <div style={{ minWidth: 0, flex: 1 }}>
                        <div
                          style={{
                            fontSize: 12,
                            fontWeight: isCur ? 600 : 500,
                            overflow: 'hidden',
                            textOverflow: 'ellipsis',
                            whiteSpace: 'nowrap',
                          }}
                        >
                          #{sib.slotIndex || '-'} {sib.title}
                        </div>
                        <Text type="secondary" style={{ fontSize: 11 }}>
                          {sib.directionTag || '未标方向'} · {sib.mediaCount} 图
                        </Text>
                      </div>
                    </Flex>
                    <Tag
                      color={qMeta.color}
                      style={{ margin: 0, fontSize: 11 }}
                    >
                      {qMeta.shortLabel}
                    </Tag>
                  </Flex>
                );
              })}
            </Flex>
          )}
        </Card>
      )}

      {/* 4. 商详原图对照（防直接盗用/抠图） */}
      <Card
        size="small"
        variant="outlined"
        title="商详原图对照（严禁直接搬运/抠改）"
        style={{ borderRadius: 12 }}
        styles={{ body: { padding: 12 } }}
      >
        {refImages.length === 0 ? (
          <Empty
            image={Empty.PRESENTED_IMAGE_SIMPLE}
            description="暂无商详采集图，点击上方按钮从万邦接口采集"
          />
        ) : (
          <Image.PreviewGroup>
            <div
              style={{
                display: 'grid',
                gridTemplateColumns: 'repeat(4, minmax(0, 1fr))',
                gap: 6,
              }}
            >
              {refImages.map((rawUrl, idx) => (
                <Image
                  key={rawUrl}
                  src={buildJdImageUrl(rawUrl)}
                  alt={`商详参考图${idx + 1}`}
                  style={{
                    width: '100%',
                    aspectRatio: '1 / 1',
                    objectFit: 'cover',
                    borderRadius: 6,
                  }}
                />
              ))}
            </div>
          </Image.PreviewGroup>
        )}
      </Card>

      {/* 5. 采集规格参数锚点表 */}
      <Card
        size="small"
        variant="outlined"
        title="商详规格参数（正文核对基准）"
        style={{ borderRadius: 12 }}
        styles={{ body: { padding: 10 } }}
      >
        {propEntries.length === 0 ? (
          <Text type="secondary" style={{ fontSize: 12 }}>
            采集后将在此自动展开型号、材质、接口、尺寸等真实参数供核对。
          </Text>
        ) : (
          <Descriptions column={1} size="small" bordered>
            {propEntries.map(([k, v]) => (
              <Descriptions.Item key={k} label={k}>
                <Text style={{ fontSize: 12 }}>{v}</Text>
              </Descriptions.Item>
            ))}
          </Descriptions>
        )}
      </Card>
    </Flex>
  );
};
