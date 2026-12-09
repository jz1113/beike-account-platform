import { SyncOutlined } from '@ant-design/icons';
import {
  App,
  Button,
  Flex,
  Input,
  Modal,
  Space,
  Typography,
  theme,
} from 'antd';
import React, { useCallback, useEffect, useMemo, useState } from 'react';
import type {
  JdAuditAssetDisposition,
  JdContentItem,
} from '@/services/manage/types';

const { Text } = Typography;

const QUICK_REASON_ITEMS = [
  { code: 1, label: '商品不符' },
  { code: 2, label: 'AI致幻' },
  { code: 3, label: 'AI感' },
  { code: 4, label: '标题文案AI感重' },
  { code: 5, label: '商品与场景不符' },
  { code: 6, label: '动作奇怪' },
] as const;

/** 京东图文审核高频快捷驳回意见预设 */
export const JD_GRAPHIC_QUICK_REJECT_REASONS: string[] = QUICK_REASON_ITEMS.map(
  (item) => item.label,
);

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

export interface JdGraphicRejectConfirmPayload {
  reason: string;
  reasons: string[];
  customNote: string;
  assetDispositions: JdAuditAssetDisposition[];
  regenerateNow?: boolean;
}

export interface JdGraphicRejectModalProps {
  open: boolean;
  item?: JdContentItem | null;
  loading?: boolean;
  allowRegenerate?: boolean;
  onCancel: () => void;
  onConfirm: (payload: JdGraphicRejectConfirmPayload) => void | Promise<void>;
}

/**
 * 京东图文居中审核驳回弹窗：
 * 极简 4 列快捷意见网格（支持数字键 1-6 秒选）+ 补充原因输入 + 驳回/重生成。
 */
export const JdGraphicRejectModal: React.FC<JdGraphicRejectModalProps> = ({
  open,
  item,
  loading = false,
  allowRegenerate = true,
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
  }, [open, item?.id]);

  const composedReason = useMemo(
    () => composeJdRejectReason(selectedReasons, customReason),
    [selectedReasons, customReason],
  );

  const toggleReason = useCallback((reason: string) => {
    setSelectedReasons((prev) =>
      prev.includes(reason)
        ? prev.filter((itemReason) => itemReason !== reason)
        : [...prev, reason],
    );
  }, []);

  const handleSubmit = useCallback(
    async (regenerateNow = false) => {
      if (!composedReason) {
        message.warning('请至少选择一项驳回意见或填写自定义驳回原因');
        return;
      }
      await onConfirm({
        reason: composedReason,
        reasons: selectedReasons,
        customNote: customReason.trim(),
        assetDispositions: [],
        regenerateNow,
      });
    },
    [composedReason, customReason, message, onConfirm, selectedReasons],
  );

  useEffect(() => {
    if (!open || loading) return;
    const handleKeyDown = (e: KeyboardEvent) => {
      if (e.metaKey || e.ctrlKey || e.altKey) return;
      const activeTag = document.activeElement?.tagName;
      if (activeTag === 'INPUT' || activeTag === 'TEXTAREA') return;

      const idx = Number(e.key);
      if (idx >= 1 && idx <= QUICK_REASON_ITEMS.length) {
        e.preventDefault();
        const target = QUICK_REASON_ITEMS[idx - 1];
        if (target) toggleReason(target.label);
        return;
      }

      if (e.key === 'Enter' && composedReason) {
        e.preventDefault();
        void handleSubmit(false);
      }
    };
    window.addEventListener('keydown', handleKeyDown);
    return () => window.removeEventListener('keydown', handleKeyDown);
  }, [composedReason, handleSubmit, loading, open, toggleReason]);

  return (
    <Modal
      centered
      destroyOnHidden
      width={640}
      open={open}
      title={null}
      onCancel={() => {
        if (loading) return;
        onCancel();
      }}
      footer={
        <Flex justify="space-between" align="center" wrap="wrap" gap={8}>
          <Button
            disabled={loading}
            onClick={() => {
              if (!loading) onCancel();
            }}
            style={{ height: 34, paddingInline: 16, borderRadius: 8 }}
          >
            取消
          </Button>
          <Space size={8}>
            <Button
              danger
              type="primary"
              loading={loading}
              onClick={() => void handleSubmit(false)}
              style={{
                height: 34,
                paddingInline: 18,
                borderRadius: 8,
                fontWeight: 600,
              }}
            >
              确认驳回
            </Button>
            {allowRegenerate && item?.id && (
              <Button
                type="primary"
                icon={<SyncOutlined />}
                loading={loading}
                onClick={() => void handleSubmit(true)}
                style={{
                  height: 34,
                  paddingInline: 16,
                  borderRadius: 8,
                  fontWeight: 600,
                  background: '#d97706',
                  borderColor: '#d97706',
                }}
              >
                驳回并立即重生成
              </Button>
            )}
          </Space>
        </Flex>
      }
      styles={{
        body: { paddingTop: 10, paddingBottom: 2 },
        footer: {
          marginTop: 16,
          paddingTop: 12,
          borderTop: `1px solid ${token.colorSplit}`,
        },
      }}
    >
      <Flex vertical gap={14}>
        <div>
          <Flex
            align="center"
            gap={10}
            style={{ paddingRight: 28, marginBottom: 10 }}
          >
            <Text strong style={{ fontSize: 13.5, color: token.colorText }}>
              快捷意见（可多选）
            </Text>
            {selectedReasons.length > 0 && (
              <Button
                size="small"
                type="link"
                style={{ padding: 0, height: 'auto', fontSize: 12 }}
                onClick={() => setSelectedReasons([])}
              >
                清空
              </Button>
            )}
          </Flex>

          <div
            style={{
              display: 'grid',
              gridTemplateColumns: 'repeat(4, minmax(0, 1fr))',
              gap: 10,
            }}
          >
            {QUICK_REASON_ITEMS.map((itemOption) => {
              const active = selectedReasons.includes(itemOption.label);
              return (
                <button
                  key={itemOption.label}
                  type="button"
                  aria-pressed={active}
                  onClick={() => toggleReason(itemOption.label)}
                  style={{
                    height: 40,
                    padding: '0 9px',
                    borderRadius: 8,
                    border: `1.5px solid ${
                      active ? token.red5 : token.colorBorderSecondary
                    }`,
                    backgroundColor: active
                      ? token.red1
                      : token.colorBgContainer,
                    color: active ? token.red7 : token.colorText,
                    fontWeight: active ? 600 : 500,
                    fontSize: 12.5,
                    lineHeight: 1.2,
                    whiteSpace: 'nowrap',
                    display: 'inline-flex',
                    alignItems: 'center',
                    gap: 6,
                    cursor: 'pointer',
                    transition: 'all 0.15s ease',
                    minWidth: 0,
                  }}
                >
                  <span
                    style={{
                      width: 18,
                      height: 18,
                      borderRadius: 5,
                      backgroundColor: active
                        ? token.red6
                        : token.colorFillSecondary,
                      color: active ? '#ffffff' : token.colorTextSecondary,
                      fontSize: 11,
                      fontWeight: 600,
                      display: 'inline-flex',
                      alignItems: 'center',
                      justifyContent: 'center',
                      flexShrink: 0,
                    }}
                  >
                    {itemOption.code}
                  </span>
                  <span
                    style={{
                      overflow: 'hidden',
                      textOverflow: 'ellipsis',
                    }}
                  >
                    {itemOption.label}
                  </span>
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
            <Text strong style={{ fontSize: 13, color: token.colorText }}>
              补充原因（可选）
            </Text>
            <Text
              type="secondary"
              style={{ fontSize: 11.5, fontVariantNumeric: 'tabular-nums' }}
            >
              {customReason.length} / 300
            </Text>
          </Flex>
          <Input.TextArea
            rows={2}
            maxLength={300}
            placeholder="补充具体画面或文案问题（支持 ⌘/Ctrl + Enter 提交）"
            value={customReason}
            onChange={(e) => setCustomReason(e.target.value)}
            style={{ resize: 'none', borderRadius: 8, padding: '8px 12px' }}
            onKeyDown={(e) => {
              if ((e.metaKey || e.ctrlKey) && e.key === 'Enter') {
                e.preventDefault();
                void handleSubmit(false);
              }
            }}
          />
        </div>
      </Flex>
    </Modal>
  );
};
