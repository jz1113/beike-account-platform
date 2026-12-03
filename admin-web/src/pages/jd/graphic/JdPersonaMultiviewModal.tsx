import {
  CopyOutlined,
  FileTextOutlined,
  UserOutlined,
} from '@ant-design/icons';
import {
  App,
  Button,
  Empty,
  Flex,
  Modal,
  Space,
  Tag,
  Typography,
  theme,
} from 'antd';
import React from 'react';

const { Text } = Typography;

export interface JdPersonaMultiviewModalProps {
  open: boolean;
  title?: string;
  genderLabel?: string;
  ageLabel?: string;
  multiviewPromptCn?: string;
  multiviewPromptFile?: string;
  distilledAppearanceCn?: string;
  expressionManagement?: string;
  microActionRules?: string;
  onClose: () => void;
}

/**
 * 真实人设卡「人物三视图设定板提示词（16:9 · 1×4）」弹窗：
 * 用于查看、复制 3840×2160（16:9 · 1×4 纯白底：正/侧/背全身三视图 + 正面头肩特写）中文生图提示词及实拍提炼骨相/微动作规范。
 */
export const JdPersonaMultiviewModal: React.FC<
  JdPersonaMultiviewModalProps
> = ({
  open,
  title,
  genderLabel,
  ageLabel,
  multiviewPromptCn,
  multiviewPromptFile,
  distilledAppearanceCn,
  expressionManagement,
  microActionRules,
  onClose,
}) => {
  const { token } = theme.useToken();
  const { message } = App.useApp();

  const handleCopy = async (text?: string, label = '人物三视图提示词') => {
    const clean = (text || '').trim();
    if (!clean) return;
    try {
      await navigator.clipboard.writeText(clean);
      message.success(`${label}已复制到剪贴板`);
    } catch {
      message.warning('复制失败，请手动选中复制');
    }
  };

  return (
    <Modal
      centered
      width={760}
      open={open}
      onCancel={onClose}
      title={
        <Space size={8} wrap>
          <UserOutlined style={{ color: token.colorPrimary }} />
          <span>人物三视图设定板提示词（16:9 · 1×4）</span>
          {title && (
            <Text type="secondary" style={{ fontSize: 13, fontWeight: 400 }}>
              {title}
            </Text>
          )}
          {genderLabel && (
            <Tag color="blue" style={{ margin: 0 }}>
              {genderLabel}
            </Tag>
          )}
          {ageLabel && (
            <Tag color="cyan" style={{ margin: 0 }}>
              {ageLabel}
            </Tag>
          )}
        </Space>
      }
      footer={
        <Flex justify="space-between" align="center" wrap="wrap" gap={8}>
          <Text type="secondary" style={{ fontSize: 12 }}>
            规格：3840×2160（16:9 · 1×4 纯白底 · 正/侧/背全身三视图 + 正面头肩特写）
          </Text>
          <Space>
            {multiviewPromptCn && (
              <Button
                type="primary"
                icon={<CopyOutlined />}
                onClick={() => void handleCopy(multiviewPromptCn)}
              >
                一键复制人物三视图提示词
              </Button>
            )}
            <Button onClick={onClose}>关闭</Button>
          </Space>
        </Flex>
      }
    >
      <Flex vertical gap={12}>
        {multiviewPromptFile && (
          <Flex
            align="center"
            justify="space-between"
            gap={8}
            style={{
              padding: '6px 10px',
              borderRadius: 6,
              background: token.colorFillQuaternary,
              border: `1px solid ${token.colorBorderSecondary}`,
            }}
          >
            <Space size={6} style={{ minWidth: 0 }}>
              <FileTextOutlined style={{ color: token.colorTextSecondary }} />
              <Text
                type="secondary"
                ellipsis={{ tooltip: multiviewPromptFile }}
                style={{ fontSize: 12, fontFamily: 'monospace' }}
              >
                {multiviewPromptFile}
              </Text>
            </Space>
            <Button
              size="small"
              type="link"
              onClick={() => void handleCopy(multiviewPromptFile, '文件路径')}
            >
              复制路径
            </Button>
          </Flex>
        )}

        {(distilledAppearanceCn ||
          expressionManagement ||
          microActionRules) && (
          <Flex
            vertical
            gap={6}
            style={{
              padding: '10px 12px',
              borderRadius: 8,
              background: token.colorFillQuaternary,
              border: `1px solid ${token.colorBorderSecondary}`,
              fontSize: 12.5,
            }}
          >
            {distilledAppearanceCn && (
              <div>
                <Text strong>实拍提炼骨相/肤质：</Text>
                <Text>{distilledAppearanceCn}</Text>
              </div>
            )}
            {expressionManagement && (
              <div>
                <Text strong>表情管理规范：</Text>
                <Text>{expressionManagement}</Text>
              </div>
            )}
            {microActionRules && (
              <div>
                <Text strong>肢体微动作规范：</Text>
                <Text>{microActionRules}</Text>
              </div>
            )}
          </Flex>
        )}

        <div>
          <Flex
            justify="space-between"
            align="center"
            style={{ marginBottom: 6 }}
          >
            <Text strong style={{ fontSize: 13 }}>
              完整中文人物三视图绘图提示词 TXT
            </Text>
          </Flex>
          {multiviewPromptCn?.trim() ? (
            <pre
              style={{
                margin: 0,
                padding: '12px 14px',
                borderRadius: 8,
                border: `1px solid ${token.colorBorderSecondary}`,
                background: token.colorFillQuaternary,
                fontFamily:
                  'ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace',
                fontSize: 12,
                lineHeight: 1.6,
                whiteSpace: 'pre-wrap',
                wordBreak: 'break-word',
                maxHeight: 340,
                overflowY: 'auto',
              }}
            >
              {multiviewPromptCn}
            </pre>
          ) : (
            <Empty
              image={Empty.PRESENTED_IMAGE_SIMPLE}
              description="当前人设卡尚未同步人物三视图提示词 TXT（待资产库同步入库后自动展示）"
            />
          )}
        </div>
      </Flex>
    </Modal>
  );
};
