import {
  CheckCircleOutlined,
  ExclamationCircleOutlined,
} from '@ant-design/icons';
import { App, Flex, Input, Modal, Space, Tag, Typography, theme } from 'antd';
import React, { useEffect, useMemo, useState } from 'react';
import type { JdContentItem } from '@/services/manage/types';
import {
  buildJdThumbImageUrl,
  JD_IMAGE_FALLBACK_DATA_URI,
} from './JdSafeImage';

const { Text } = Typography;

/** 京东图文审核高频快捷驳回意见预设（覆盖图像真值、防盗图、AI 缺陷与文案合规） */
export const JD_GRAPHIC_QUICK_REJECT_REASONS: string[] = [
  '商品外观/配色/Logo与主图多视图不符',
  '无背面实证却脑补生成了背面/背影',
  'AI人物假脸/手部多指畸变/穿模违和',
  '成图残留白底展板边框/拼图白线/水印',
  '主体或头部/鞋履被边缘裁切截断',
  '画面模糊/偏色严重或场景穿帮失真',
  '有效成图不足3张或4图角度高度雷同',
  '正文参数/材质/功能与商详事实不符',
  '编造未出镜穿法或含明显AI营销套话',
  '标题字数超标/空格断句或含违禁极限词',
];

/** 组合快捷驳回意见与自定义驳回原因（去重去空后以全角分号连接） */
export function composeJdRejectReason(
  selectedReasons: string[],
  customReason: string,
): string {
  const seen = new Set<string>();
  const parts: string[] = [];
  for (const r of selectedReasons) {
    const trimmed = r.trim();
    if (trimmed && !seen.has(trimmed)) {
      seen.add(trimmed);
      parts.push(trimmed);
    }
  }
  const custom = customReason.trim();
  if (custom && !seen.has(custom)) {
    parts.push(custom);
  }
  return parts.join('；');
}

export interface JdGraphicRejectModalProps {
  open: boolean;
  item?: JdContentItem | null;
  loading?: boolean;
  onCancel: () => void;
  onConfirm: (reason: string) => void | Promise<void>;
}

/**
 * 京东图文居中审核驳回弹窗：
 * 支持多选高频快捷驳回意见 + 自定义/补充原因输入框，并在底部实时预览组合后的驳回意见。
 */
export const JdGraphicRejectModal: React.FC<JdGraphicRejectModalProps> = ({
  open,
  item,
  loading = false,
  onCancel,
  onConfirm,
}) => {
  const { token } = theme.useToken();
  const { message } = App.useApp();
  const [selectedReasons, setSelectedReasons] = useState<string[]>([]);
  const [customReason, setCustomReason] = useState('');

  useEffect(() => {
    if (!open) {
      setSelectedReasons([]);
      setCustomReason('');
    }
  }, [open]);

  const composedReason = useMemo(
    () => composeJdRejectReason(selectedReasons, customReason),
    [selectedReasons, customReason],
  );

  const coverUrl = item?.coverUrl || item?.mediaFiles?.[0]?.url || '';
  const thumbUrl = coverUrl ? buildJdThumbImageUrl(coverUrl) : '';

  const toggleReason = (reason: string) => {
    setSelectedReasons((prev) =>
      prev.includes(reason)
        ? prev.filter((itemReason) => itemReason !== reason)
        : [...prev, reason],
    );
  };

  const handleSubmit = async () => {
    if (!composedReason) {
      message.warning('请至少选择一项驳回意见或填写自定义驳回原因');
      return;
    }
    await onConfirm(composedReason);
  };

  return (
    <Modal
      centered
      destroyOnHidden
      width={600}
      open={open}
      confirmLoading={loading}
      title={
        <Space size={8}>
          <ExclamationCircleOutlined style={{ color: token.red6 }} />
          <span>选择审核驳回原因</span>
        </Space>
      }
      okText="确认驳回"
      cancelText="取消"
      okButtonProps={{
        danger: true,
        style: {
          height: 36,
          paddingInline: 20,
          borderRadius: 8,
          fontWeight: 600,
        },
      }}
      cancelButtonProps={{
        disabled: loading,
        style: {
          height: 36,
          paddingInline: 18,
          borderRadius: 8,
        },
      }}
      onCancel={() => {
        if (loading) return;
        onCancel();
      }}
      onOk={() => void handleSubmit()}
      styles={{
        header: { marginBottom: 14 },
        body: { paddingTop: 4, paddingBottom: 4 },
        footer: {
          marginTop: 16,
          paddingTop: 14,
          borderTop: `1px solid ${token.colorSplit}`,
        },
      }}
    >
      <Flex vertical gap={14}>
        {item && (
          <Flex
            align="center"
            justify="space-between"
            gap={12}
            style={{
              padding: '10px 12px',
              borderRadius: 10,
              background: token.colorFillQuaternary,
              border: `1px solid ${token.colorBorderSecondary}`,
            }}
          >
            <Flex align="center" gap={10} style={{ minWidth: 0, flex: 1 }}>
              {thumbUrl && (
                <img
                  src={thumbUrl}
                  alt={item.title || item.productName || '成品封面'}
                  onError={(e) => {
                    e.currentTarget.src = JD_IMAGE_FALLBACK_DATA_URI;
                  }}
                  style={{
                    width: 40,
                    height: 52,
                    borderRadius: 6,
                    objectFit: 'cover',
                    flexShrink: 0,
                    border: `1px solid ${token.colorBorderSecondary}`,
                  }}
                />
              )}
              <div style={{ minWidth: 0, flex: 1 }}>
                <Text
                  strong
                  ellipsis
                  style={{
                    display: 'block',
                    fontSize: 13.5,
                    color: token.colorText,
                  }}
                >
                  {item.title || item.productName || '未命名种草图文'}
                </Text>
                <Text type="secondary" style={{ fontSize: 12 }}>
                  SKU: {item.skuId || '—'}
                </Text>
              </div>
            </Flex>
            {(item.directionTag || item.category) && (
              <Tag style={{ margin: 0, borderRadius: 999, flexShrink: 0 }}>
                {item.directionTag || item.category}
              </Tag>
            )}
          </Flex>
        )}

        <div>
          <Flex
            justify="space-between"
            align="center"
            wrap="wrap"
            gap={6}
            style={{ marginBottom: 8 }}
          >
            <Space size={8} align="center">
              <Text strong style={{ fontSize: 13.5, color: token.colorText }}>
                快捷驳回意见（可多选）
              </Text>
              {selectedReasons.length > 0 && (
                <Tag
                  color="error"
                  style={{
                    margin: 0,
                    borderRadius: 999,
                    fontSize: 11.5,
                    fontWeight: 600,
                  }}
                >
                  已选 {selectedReasons.length} 项
                </Tag>
              )}
            </Space>
            <Text type="secondary" style={{ fontSize: 12 }}>
              至少选择一项或填写自定义原因
            </Text>
          </Flex>

          <div
            style={{
              display: 'grid',
              gridTemplateColumns: 'repeat(2, minmax(0, 1fr))',
              gap: 8,
            }}
          >
            {JD_GRAPHIC_QUICK_REJECT_REASONS.map((reason) => {
              const active = selectedReasons.includes(reason);
              return (
                <button
                  key={reason}
                  type="button"
                  aria-pressed={active}
                  onClick={() => toggleReason(reason)}
                  style={{
                    minHeight: 38,
                    padding: '6px 12px',
                    borderRadius: 8,
                    border: `1px solid ${active ? token.red6 : token.colorBorderSecondary}`,
                    backgroundColor: active
                      ? token.red1
                      : token.colorBgContainer,
                    color: active ? token.red7 : token.colorText,
                    fontWeight: active ? 600 : 500,
                    fontSize: 12.5,
                    display: 'flex',
                    alignItems: 'center',
                    justifyContent: 'space-between',
                    gap: 6,
                    cursor: 'pointer',
                    textAlign: 'left',
                    transition: 'all 0.15s ease',
                  }}
                >
                  <span
                    style={{
                      overflow: 'hidden',
                      textOverflow: 'ellipsis',
                      whiteSpace: 'nowrap',
                    }}
                    title={reason}
                  >
                    {reason}
                  </span>
                  {active && (
                    <CheckCircleOutlined
                      style={{
                        fontSize: 14,
                        color: token.red6,
                        flexShrink: 0,
                      }}
                    />
                  )}
                </button>
              );
            })}
          </div>
        </div>

        <div>
          <Flex
            justify="space-between"
            align="center"
            style={{ marginBottom: 6 }}
          >
            <Text strong style={{ fontSize: 13.5, color: token.colorText }}>
              自定义 / 补充驳回原因
            </Text>
            <Text
              type="secondary"
              style={{ fontSize: 12, fontVariantNumeric: 'tabular-nums' }}
            >
              {customReason.length} / 300
            </Text>
          </Flex>
          <Input.TextArea
            rows={3}
            maxLength={300}
            placeholder="可直接填写自定义驳回原因，或在快捷意见基础上补充具体问题（支持 Ctrl/⌘ + Enter 提交）"
            value={customReason}
            onChange={(e) => setCustomReason(e.target.value)}
            style={{ resize: 'none', borderRadius: 8, padding: '8px 12px' }}
            onKeyDown={(e) => {
              if ((e.metaKey || e.ctrlKey) && e.key === 'Enter') {
                e.preventDefault();
                void handleSubmit();
              }
            }}
          />
        </div>

        {composedReason && (
          <div
            data-testid="composed-reject-reason-preview"
            style={{
              padding: '9px 12px',
              borderRadius: 8,
              background: token.red1,
              border: `1px solid ${token.red3}`,
              fontSize: 12.5,
              color: token.red7,
              fontWeight: 500,
              lineHeight: 1.5,
            }}
          >
            将提交驳回原因：{composedReason}
          </div>
        )}
      </Flex>
    </Modal>
  );
};
