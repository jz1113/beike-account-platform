import {
  CopyOutlined,
  FileTextOutlined,
  UserOutlined,
} from '@ant-design/icons';
import {
  App,
  Button,
  Collapse,
  Empty,
  Flex,
  Modal,
  Space,
  Tag,
  Typography,
  theme,
} from 'antd';
import React, { useMemo } from 'react';
import { formatVibeKeywordsText } from './jdVisualRecipeHelpers';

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
  hair?: string;
  faceBone?: string;
  skinTexture?: string;
  vibeKeywords?: string | string[];
  promptOnly?: boolean;
  onClose: () => void;
}

/**
 * 「虚拟素人骨相与神态档案（纯文本 · 零真人照片）」弹窗：
 * 用于查看与复制 Stage A 实景首镜纯文本素人骨相定妆锚点、肤质发型、表情管理与肢体微动作规范；
 * 若历史自定义卡仍携带非空 multiviewPromptCn，则以折叠区块兼容展示。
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
  hair,
  faceBone,
  skinTexture,
  vibeKeywords,
  promptOnly = true,
  onClose,
}) => {
  const { token } = theme.useToken();
  const { message } = App.useApp();

  const vibeKeywordsText = useMemo(
    () => formatVibeKeywordsText(vibeKeywords),
    [vibeKeywords],
  );
  const cleanAppearance = (distilledAppearanceCn || '').trim();
  const cleanFaceBone = (faceBone || '').trim();
  const cleanSkinTexture = (skinTexture || '').trim();
  const cleanHair = (hair || '').trim();
  const cleanExpr = (expressionManagement || '').trim();
  const cleanMicro = (microActionRules || '').trim();
  const cleanLegacyPrompt = (multiviewPromptCn || '').trim();
  const cleanLegacyFile = (multiviewPromptFile || '').trim();

  const hasStructuredFields = Boolean(
    cleanAppearance ||
      cleanFaceBone ||
      cleanSkinTexture ||
      cleanHair ||
      vibeKeywordsText ||
      cleanExpr ||
      cleanMicro,
  );
  const hasAnyContent = Boolean(hasStructuredFields || cleanLegacyPrompt);

  const personaAnchorCopyText = useMemo(() => {
    const lines = [
      title || genderLabel || ageLabel
        ? `【素人档案】${[title, genderLabel, ageLabel].filter(Boolean).join(' · ')}`
        : '',
      cleanAppearance ? `【实拍提炼骨相/肤质】${cleanAppearance}` : '',
      cleanFaceBone ? `【骨相特征】${cleanFaceBone}` : '',
      cleanSkinTexture ? `【肤质细节】${cleanSkinTexture}` : '',
      cleanHair ? `【自然发型】${cleanHair}` : '',
      vibeKeywordsText ? `【气质氛围】${vibeKeywordsText}` : '',
      cleanExpr ? `【表情管理规范】${cleanExpr}` : '',
      cleanMicro ? `【肢体微动作规范】${cleanMicro}` : '',
    ].filter(Boolean);
    return lines.join('\n') || cleanLegacyPrompt;
  }, [
    title,
    genderLabel,
    ageLabel,
    cleanAppearance,
    cleanFaceBone,
    cleanSkinTexture,
    cleanHair,
    vibeKeywordsText,
    cleanExpr,
    cleanMicro,
    cleanLegacyPrompt,
  ]);

  const handleCopy = async (text?: string, label = '素人骨相锚点') => {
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
          <span>虚拟素人骨相与神态档案（纯文本 · 零真人照片）</span>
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
          {promptOnly && (
            <Tag color="green" style={{ margin: 0 }}>
              纯文本入词
            </Tag>
          )}
        </Space>
      }
      footer={
        <Flex justify="space-between" align="center" wrap="wrap" gap={8}>
          <Text type="secondary" style={{ fontSize: 12 }}>
            机制：Stage A 实景首镜纯文本骨相定妆 -&gt; Stage B 自动裁取首镜 3:4
            头肩特写锁脸（已废除 1×4 白底棚拍板）
          </Text>
          <Space>
            {personaAnchorCopyText && (
              <Button
                type="primary"
                icon={<CopyOutlined />}
                onClick={() => void handleCopy(personaAnchorCopyText)}
              >
                一键复制素人骨相锚点
              </Button>
            )}
            <Button onClick={onClose}>关闭</Button>
          </Space>
        </Flex>
      }
    >
      <Flex vertical gap={12}>
        {!hasAnyContent ? (
          <Empty
            image={Empty.PRESENTED_IMAGE_SIMPLE}
            description="当前素人档案尚未同步骨相与神态规范文本（待资产库同步入库后自动展示）"
          />
        ) : (
          <>
            {hasStructuredFields && (
              <Flex
                vertical
                gap={8}
                style={{
                  padding: '12px 14px',
                  borderRadius: 8,
                  background: token.colorFillQuaternary,
                  border: `1px solid ${token.colorBorderSecondary}`,
                  fontSize: 13,
                  lineHeight: 1.65,
                }}
              >
                {cleanAppearance && (
                  <div>
                    <Text strong>实拍提炼骨相/肤质：</Text>
                    <Text>{cleanAppearance}</Text>
                  </div>
                )}
                {cleanFaceBone && (
                  <div>
                    <Text strong>骨相特征：</Text>
                    <Text>{cleanFaceBone}</Text>
                  </div>
                )}
                {cleanSkinTexture && (
                  <div>
                    <Text strong>皮肤质感：</Text>
                    <Text>{cleanSkinTexture}</Text>
                  </div>
                )}
                {cleanHair && (
                  <div>
                    <Text strong>自然发型：</Text>
                    <Text>{cleanHair}</Text>
                  </div>
                )}
                {vibeKeywordsText && (
                  <div>
                    <Text strong>气质氛围：</Text>
                    <Text>{vibeKeywordsText}</Text>
                  </div>
                )}
                {cleanExpr && (
                  <div>
                    <Text strong>表情管理规范：</Text>
                    <Text>{cleanExpr}</Text>
                  </div>
                )}
                {cleanMicro && (
                  <div>
                    <Text strong>肢体微动作规范：</Text>
                    <Text>{cleanMicro}</Text>
                  </div>
                )}
              </Flex>
            )}

            {cleanLegacyPrompt && (
              <Collapse
                size="small"
                defaultActiveKey={hasStructuredFields ? [] : ['legacy']}
                items={[
                  {
                    key: 'legacy',
                    label: (
                      <Space size={6}>
                        <FileTextOutlined />
                        <span>历史自定义设定板补充文本（兼容留存）</span>
                      </Space>
                    ),
                    extra: (
                      <Button
                        size="small"
                        type="link"
                        style={{ padding: 0, height: 'auto' }}
                        onClick={(e) => {
                          e.stopPropagation();
                          void handleCopy(cleanLegacyPrompt, '历史补充文本');
                        }}
                      >
                        复制文本
                      </Button>
                    ),
                    children: (
                      <Flex vertical gap={8}>
                        {cleanLegacyFile && (
                          <Flex
                            align="center"
                            justify="space-between"
                            gap={8}
                            style={{
                              padding: '4px 8px',
                              borderRadius: 6,
                              background: token.colorBgContainer,
                              border: `1px solid ${token.colorBorderSecondary}`,
                            }}
                          >
                            <Text
                              type="secondary"
                              ellipsis={{ tooltip: cleanLegacyFile }}
                              style={{ fontSize: 12, fontFamily: 'monospace' }}
                            >
                              {cleanLegacyFile}
                            </Text>
                            <Button
                              size="small"
                              type="link"
                              onClick={() =>
                                void handleCopy(cleanLegacyFile, '文件路径')
                              }
                            >
                              复制路径
                            </Button>
                          </Flex>
                        )}
                        <pre
                          style={{
                            margin: 0,
                            padding: '10px 12px',
                            borderRadius: 6,
                            border: `1px solid ${token.colorBorderSecondary}`,
                            background: token.colorBgContainer,
                            fontFamily:
                              'ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace',
                            fontSize: 12,
                            lineHeight: 1.6,
                            whiteSpace: 'pre-wrap',
                            wordBreak: 'break-word',
                            maxHeight: 280,
                            overflowY: 'auto',
                          }}
                        >
                          {cleanLegacyPrompt}
                        </pre>
                      </Flex>
                    ),
                  },
                ]}
              />
            )}
          </>
        )}
      </Flex>
    </Modal>
  );
};
