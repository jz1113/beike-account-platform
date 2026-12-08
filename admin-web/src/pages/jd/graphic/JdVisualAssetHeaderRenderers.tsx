import {
  BgColorsOutlined,
  BulbOutlined,
  CameraOutlined,
  UserOutlined,
} from '@ant-design/icons';
import { Col, Flex, Row, Space, Tag, Typography, theme } from 'antd';
import React from 'react';
import type { JdVisualAssetItem } from '@/services/manage/types';
import { JdGridPreviewImage } from './JdSafeImage';
import {
  formatAgeGroupLabel,
  formatGenderLabel,
  formatLightingTagLabel,
  readStringField,
} from './jdVisualRecipeHelpers';

const { Text } = Typography;

export interface JdVisualAssetCardHeaderProps {
  item: JdVisualAssetItem;
  title: string;
  meta: Record<string, unknown> | null;
}

/**
 * 视觉资产卡片头部视觉区：区分机位/光影文本规则、穿搭色卡、图文预览图与纯文本素人骨相卡。
 */
export const JdVisualAssetCardHeader: React.FC<
  JdVisualAssetCardHeaderProps
> = ({ item, title, meta }) => {
  const { token } = theme.useToken();
  const headerHeight = item.assetKind === 'pose_single' ? 208 : 192;

  if (item.assetKind === 'camera_card' || item.assetKind === 'lighting_rule') {
    const isLight = item.assetKind === 'lighting_rule';
    const rows = isLight
      ? [
          {
            k: '光影标签',
            v: formatLightingTagLabel(
              readStringField(meta, 'lighting_tag', 'lightingTag'),
            ),
          },
          { k: '自然光源', v: readStringField(meta, 'light', 'source') },
          {
            k: '色温氛围',
            v: [
              readStringField(meta, 'color_temp', 'colorTemp'),
              readStringField(meta, 'mood'),
            ]
              .filter(Boolean)
              .join(' · '),
          },
          {
            k: '明暗控制',
            v: readStringField(
              meta,
              'rule_text',
              'shadow_rule',
              'highlight_rule',
            ),
          },
        ].filter((r) => r.v)
      : [
          {
            k: '机型焦段',
            v: [
              readStringField(meta, 'device'),
              readStringField(meta, 'focal_length'),
            ]
              .filter(Boolean)
              .join(' · '),
          },
          {
            k: '光圈景深',
            v: [readStringField(meta, 'aperture'), readStringField(meta, 'dof')]
              .filter(Boolean)
              .join(' · '),
          },
          {
            k: '构图规则',
            v: readStringField(
              meta,
              'rule_text',
              'composition',
              'color_rule',
            ),
          },
        ].filter((r) => r.v);

    return (
      <div
        style={{
          height: headerHeight,
          borderRadius: 8,
          padding: 12,
          background: token.colorFillQuaternary,
          border: `1px solid ${token.colorBorderSecondary}`,
          display: 'flex',
          flexDirection: 'column',
          justifyContent: 'space-between',
          overflow: 'hidden',
        }}
      >
        <Flex justify="space-between" align="center" gap={6}>
          <Space size={6}>
            {isLight ? (
              <BulbOutlined style={{ color: '#ea580c' }} />
            ) : (
              <CameraOutlined style={{ color: token.colorWarning }} />
            )}
            <Text strong ellipsis style={{ fontSize: 12.5 }}>
              {isLight ? '光学光影规则' : '相机机位规则'}
            </Text>
          </Space>
          <Tag color="gold" style={{ margin: 0, fontSize: 10.5 }}>
            纯文本入词
          </Tag>
        </Flex>
        <Flex vertical gap={5} style={{ fontSize: 11.5, marginTop: 6 }}>
          {rows.length > 0 ? (
            rows.slice(0, 3).map((r) => (
              <div
                key={r.k}
                style={{
                  display: 'flex',
                  gap: 6,
                  lineHeight: 1.4,
                  color: token.colorTextSecondary,
                }}
              >
                <Text type="secondary" style={{ fontSize: 11, flexShrink: 0 }}>
                  {r.k}：
                </Text>
                <Text
                  ellipsis={{ tooltip: r.v }}
                  style={{ fontSize: 11.5, color: token.colorText }}
                >
                  {r.v}
                </Text>
              </div>
            ))
          ) : (
            <Text type="secondary" style={{ fontSize: 11.5 }}>
              {item.promptText || title}
            </Text>
          )}
        </Flex>
      </div>
    );
  }

  const isPersona = item.assetKind === 'persona_card';
  const isPersonaPromptOnly =
    isPersona &&
    (Boolean(item.promptOnly ?? item.prompt_only ?? meta?.prompt_only) ||
      !item.fileUrl);

  if (item.fileUrl && !isPersonaPromptOnly) {
    const versionedFileUrl = item.updatedAt
      ? `${item.fileUrl}${item.fileUrl.includes('?') ? '&' : '?'}v=${item.updatedAt}`
      : item.fileUrl;
    const isColor = item.assetKind === 'color_harmony';
    if (isColor) {
      return (
        <div
          style={{
            position: 'relative',
            width: '100%',
            aspectRatio: '4 / 3',
            borderRadius: 8,
            overflow: 'hidden',
            background: '#f7f7f5',
            border: `1px solid ${token.colorBorderSecondary}`,
          }}
        >
          <JdGridPreviewImage
            rawUrl={versionedFileUrl}
            alt={title}
            width="100%"
            height="100%"
            style={{
              position: 'absolute',
              inset: 0,
              objectFit: 'cover',
              background: '#f7f7f5',
            }}
          />
        </div>
      );
    }
    return (
      <div
        style={{
          height: headerHeight,
          borderRadius: 8,
          overflow: 'hidden',
          background: '#ffffff',
          border: `1px solid ${token.colorBorderSecondary}`,
        }}
      >
        <JdGridPreviewImage
          rawUrl={versionedFileUrl}
          alt={title}
          width="100%"
          height={headerHeight}
          style={{
            objectFit: 'contain',
            background: '#ffffff',
          }}
        />
      </div>
    );
  }

  if (item.assetKind === 'color_harmony') {
    const ruleMeta =
      meta &&
      typeof meta.rule === 'object' &&
      meta.rule !== null &&
      !Array.isArray(meta.rule)
        ? (meta.rule as Record<string, unknown>)
        : meta;
    const primaryHex =
      readStringField(meta, 'primary_hex', 'main_hex', 'dominant_hex') ||
      readStringField(ruleMeta, 'primary_hex', 'main_hex', 'dominant_hex');
    const swatches = [
      { label: '内搭', hex: readStringField(ruleMeta, 'inner_layer_hex') },
      {
        label: '下装',
        hex: readStringField(ruleMeta, 'secondary_garment_hex'),
      },
      { label: '鞋履', hex: readStringField(ruleMeta, 'footwear_hex') },
      { label: '背景', hex: readStringField(ruleMeta, 'background_hex') },
    ].filter((s) => s.hex);

    return (
      <div
        style={{
          height: headerHeight,
          borderRadius: 8,
          padding: 10,
          background: token.colorFillQuaternary,
          border: `1px solid ${token.colorBorderSecondary}`,
          display: 'flex',
          flexDirection: 'column',
          justifyContent: 'space-between',
          gap: 8,
        }}
      >
        <Flex
          align="center"
          justify="space-between"
          gap={8}
          style={{
            padding: '7px 10px',
            borderRadius: 6,
            background: token.colorBgContainer,
            border: `1px solid ${token.colorBorderSecondary}`,
          }}
        >
          <Flex align="center" gap={8}>
            <span
              style={{
                width: 22,
                height: 22,
                borderRadius: 5,
                background: primaryHex || swatches[0]?.hex || '#cbd5e1',
                border: '1px solid rgba(0,0,0,0.12)',
                flexShrink: 0,
              }}
            />
            <div>
              <div style={{ fontSize: 11, color: token.colorTextSecondary }}>
                主品基调
              </div>
              <div
                style={{
                  fontSize: 12,
                  fontWeight: 600,
                  fontFamily: 'monospace',
                  color: token.colorText,
                }}
              >
                {primaryHex || '自适应主色'}
              </div>
            </div>
          </Flex>
          <BgColorsOutlined
            style={{ color: token.colorPrimary, fontSize: 15 }}
          />
        </Flex>
        <Row gutter={[6, 6]}>
          {swatches.map((sw) => (
            <Col span={12} key={sw.label}>
              <Flex
                align="center"
                gap={6}
                style={{
                  padding: '6px 8px',
                  borderRadius: 6,
                  background: token.colorBgContainer,
                  border: `1px solid ${token.colorBorderSecondary}`,
                }}
              >
                <span
                  style={{
                    width: 16,
                    height: 16,
                    borderRadius: 4,
                    background: sw.hex,
                    border: '1px solid rgba(0,0,0,0.12)',
                    flexShrink: 0,
                  }}
                />
                <div style={{ minWidth: 0 }}>
                  <div
                    style={{ fontSize: 11, color: token.colorTextSecondary }}
                  >
                    {sw.label}
                  </div>
                  <div
                    style={{
                      fontSize: 11,
                      fontFamily: 'monospace',
                      color: token.colorText,
                    }}
                  >
                    {sw.hex}
                  </div>
                </div>
              </Flex>
            </Col>
          ))}
        </Row>
      </div>
    );
  }

  if (isPersona) {
    const genderText =
      formatGenderLabel(readStringField(meta, 'gender') || item.gender) || '-';
    const ageLabelText =
      formatAgeGroupLabel(
        readStringField(meta, 'age_group', 'ageGroup') || item.ageGroup,
        readStringField(meta, 'age'),
      ) || '-';
    const hairText =
      readStringField(meta, 'hair') || '自然日常发式 · 无真人底照';

    return (
      <div
        style={{
          height: 76,
          borderRadius: 8,
          padding: '10px 12px',
          background: `linear-gradient(135deg, ${token.colorInfoBg} 0%, ${token.colorFillQuaternary} 100%)`,
          border: `1px solid ${token.colorInfoBorder || token.colorBorderSecondary}`,
          display: 'flex',
          flexDirection: 'column',
          justifyContent: 'space-between',
          overflow: 'hidden',
        }}
      >
        <Flex justify="space-between" align="center" gap={6}>
          <Space size={6}>
            <UserOutlined style={{ color: token.colorInfo, flexShrink: 0 }} />
            <Text strong style={{ fontSize: 12.5 }}>
              {genderText} · {ageLabelText}
            </Text>
          </Space>
          <Tag
            color="cyan"
            style={{ margin: 0, fontSize: 10.5, flexShrink: 0 }}
          >
            纯文本 · 零真人照
          </Tag>
        </Flex>
        <Text type="secondary" ellipsis style={{ fontSize: 11.5 }}>
          发型：{hairText}
        </Text>
      </div>
    );
  }

  return (
    <div
      style={{
        height: headerHeight,
        borderRadius: 8,
        padding: 12,
        background: token.colorFillQuaternary,
        border: `1px solid ${token.colorBorderSecondary}`,
        display: 'flex',
        flexDirection: 'column',
        justifyContent: 'space-between',
      }}
    >
      <Space size={6}>
        <CameraOutlined style={{ color: token.colorWarning }} />
        <Text strong style={{ fontSize: 13 }}>
          {title}
        </Text>
      </Space>
      <Flex
        vertical
        gap={4}
        style={{ fontSize: 12, color: token.colorTextSecondary }}
      >
        <div>机型：{readStringField(meta, 'device') || '-'}</div>
        <div
          style={{
            overflow: 'hidden',
            textOverflow: 'ellipsis',
            whiteSpace: 'nowrap',
          }}
        >
          景深：{readStringField(meta, 'dof') || '-'}
        </div>
        <div
          style={{
            overflow: 'hidden',
            textOverflow: 'ellipsis',
            whiteSpace: 'nowrap',
          }}
        >
          光线：{readStringField(meta, 'light') || '-'}
        </div>
      </Flex>
    </div>
  );
};
