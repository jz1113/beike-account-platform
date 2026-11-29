import {
  ApiOutlined,
  ArrowRightOutlined,
  AudioOutlined,
  CheckCircleFilled,
  DeleteOutlined,
  MessageOutlined,
  PictureOutlined,
  PlusOutlined,
  SearchOutlined,
  VideoCameraOutlined,
} from '@ant-design/icons';
import {
  Badge,
  Button,
  Empty,
  Flex,
  Input,
  Popconfirm,
  Space,
  Switch,
  Tag,
  Tooltip,
  Typography,
  theme,
} from 'antd';
import dayjs from 'dayjs';
import React, { useMemo, useState } from 'react';
import { AiChannelLogo } from '@/components';
import type { AiProviderSite } from '@/services/novel/types';
import {
  AI_CHANNEL_PRESETS,
  type AiChannelPreset,
  type ChannelCapability,
  inferSiteCapabilities,
  matchPresetForSite,
} from './channelPresets';

const { Text, Title } = Typography;

const CAPABILITY_META: Record<
  ChannelCapability,
  { label: string; icon: React.ReactNode }
> = {
  text: { label: '文本对话', icon: <MessageOutlined /> },
  image: { label: '图像生成', icon: <PictureOutlined /> },
  video: { label: '视频生成', icon: <VideoCameraOutlined /> },
  audio: { label: '语音音频', icon: <AudioOutlined /> },
};

const ALL_CAPABILITIES: readonly ChannelCapability[] = [
  'text',
  'image',
  'video',
  'audio',
];

const PROTOCOL_TITLE_MAP: Record<string, string> = {
  openai_relay: 'OpenAI 全模态聚合协议',
  auto: '标准自动匹配协议',
  sandai_cn: 'Sand AI 视频协议（中国站）',
  volc_ark: '火山方舟 Ark 协议',
  dashscope: '阿里云百炼 DashScope 协议',
  minimax_cn: 'MiniMax-H3 中国站协议',
  anthropic: 'Anthropic 对话协议',
  gemini: 'Google Gemini 原生协议',
};

type ShowcaseSelection =
  | { kind: 'site'; site: AiProviderSite }
  | { kind: 'preset'; preset: AiChannelPreset };

export interface AiChannelShowcasePanelProps {
  sites: AiProviderSite[];
  totalCatalogModels: number;
  probingSiteId: number | null;
  onSelectEditSite: (site: AiProviderSite) => void;
  onProbeSite: (site: AiProviderSite) => void;
  onToggleSiteEnabled: (
    site: AiProviderSite,
    enabled: boolean,
  ) => Promise<void>;
  onDeleteSite: (site: AiProviderSite) => Promise<void>;
  onOpenNewSite: (preset?: AiChannelPreset) => void;
  onNavigateModels: () => void;
}

export const AiChannelShowcasePanel: React.FC<AiChannelShowcasePanelProps> = ({
  sites,
  totalCatalogModels,
  probingSiteId,
  onSelectEditSite,
  onProbeSite,
  onToggleSiteEnabled,
  onDeleteSite,
  onOpenNewSite,
  onNavigateModels,
}) => {
  const { token } = theme.useToken();
  const [searchText, setSearchText] = useState('');
  const [selectionKey, setSelectionKey] = useState<string>('');
  const [togglingId, setTogglingId] = useState<number | null>(null);

  const kw = searchText.trim().toLowerCase();

  const filteredSites = useMemo(() => {
    if (!kw) return sites;
    return sites.filter(
      (s) =>
        s.name.toLowerCase().includes(kw) ||
        s.baseUrl.toLowerCase().includes(kw) ||
        s.protocolMode.toLowerCase().includes(kw),
    );
  }, [sites, kw]);

  const unlinkedPresets = useMemo(() => {
    return AI_CHANNEL_PRESETS.filter((preset) => {
      const exists = sites.some(
        (s) => matchPresetForSite(s)?.key === preset.key,
      );
      if (exists) return false;
      if (!kw) return true;
      return (
        preset.name.toLowerCase().includes(kw) ||
        preset.subtitle.toLowerCase().includes(kw) ||
        preset.baseUrl.toLowerCase().includes(kw)
      );
    });
  }, [sites, kw]);

  const activeSelection: ShowcaseSelection | null = useMemo(() => {
    if (selectionKey.startsWith('site:')) {
      const id = Number(selectionKey.slice(5));
      const found = sites.find((s) => s.id === id);
      if (found) return { kind: 'site', site: found };
    }
    if (selectionKey.startsWith('preset:')) {
      const key = selectionKey.slice(7);
      const found = unlinkedPresets.find((p) => p.key === key);
      if (found) return { kind: 'preset', preset: found };
    }
    if (filteredSites.length > 0) {
      return { kind: 'site', site: filteredSites[0] };
    }
    if (sites.length > 0) {
      return { kind: 'site', site: sites[0] };
    }
    if (unlinkedPresets.length > 0) {
      return { kind: 'preset', preset: unlinkedPresets[0] };
    }
    return null;
  }, [selectionKey, sites, filteredSites, unlinkedPresets]);

  const isSelected = (candidateKey: string): boolean => {
    if (!activeSelection) return false;
    const curKey =
      activeSelection.kind === 'site'
        ? `site:${activeSelection.site.id}`
        : `preset:${activeSelection.preset.key}`;
    return curKey === candidateKey;
  };

  const resolveStatusDotColor = (site: AiProviderSite): string => {
    if (!site.enabled) return token.colorTextQuaternary;
    if (!site.hasApiKey) return token.colorWarning;
    if (site.lastCheckStatus === 'ok') return token.colorSuccess;
    if (site.lastCheckStatus === 'error') return token.colorError;
    return token.colorPrimary;
  };

  const renderSiteDetail = (site: AiProviderSite) => {
    const capabilities = inferSiteCapabilities(site);
    const presetMeta = matchPresetForSite(site);
    const protoTitle =
      PROTOCOL_TITLE_MAP[site.protocolMode] || site.protocolMode || '标准协议';
    const ok = site.lastCheckStatus === 'ok';
    const hasError = site.lastCheckStatus === 'error';

    return (
      <div
        style={{
          border: `1px solid ${token.colorBorderSecondary}`,
          borderRadius: 16,
          background: token.colorBgContainer,
          padding: 24,
          display: 'flex',
          flexDirection: 'column',
          gap: 20,
        }}
      >
        {/* 头部品牌信息与启用开关 */}
        <Flex align="center" justify="space-between" gap={16} wrap>
          <Flex align="center" gap={14} style={{ minWidth: 0 }}>
            <AiChannelLogo
              name={site.name}
              baseUrl={site.baseUrl}
              protocolMode={site.protocolMode}
              size={44}
            />
            <div style={{ minWidth: 0 }}>
              <Space size={8} align="center" wrap>
                <Title level={5} style={{ margin: 0 }}>
                  {site.name}
                </Title>
                <Tag color="blue" style={{ margin: 0 }}>
                  调度权重 {site.priority}
                </Tag>
                {site.region && (
                  <Tag style={{ margin: 0 }}>
                    {site.region === 'cn' ? '中国节点' : '国际/中转节点'}
                  </Tag>
                )}
              </Space>
              <div style={{ marginTop: 4 }}>
                <Text type="secondary" style={{ fontSize: 13 }}>
                  {site.remark || presetMeta?.subtitle || protoTitle}
                </Text>
              </div>
            </div>
          </Flex>
          <Space size={10}>
            <Text type="secondary" style={{ fontSize: 13 }}>
              {site.enabled ? '已启用' : '已停用'}
            </Text>
            <Switch
              checked={site.enabled}
              loading={togglingId === site.id}
              onChange={async (checked) => {
                setTogglingId(site.id);
                try {
                  await onToggleSiteEnabled(site, checked);
                } finally {
                  setTogglingId(null);
                }
              }}
            />
          </Space>
        </Flex>

        {/* 能力概览横幅（参考图 1 视觉亮点，自适应深浅主题） */}
        <div
          style={{
            borderRadius: 14,
            padding: '20px 22px',
            background: token.colorFillQuaternary,
            border: `1px solid ${token.colorBorderSecondary}`,
          }}
        >
          <Flex justify="space-between" align="flex-start" gap={20} wrap>
            <div style={{ flex: '1 1 280px' }}>
              <Title level={3} style={{ margin: 0, letterSpacing: '-0.02em' }}>
                接入模型，统配全局算力
              </Title>
              <ParagraphHint
                text={`协议标准为 ${protoTitle}，保存后全平台创作工作台与 OpenAPI 网关实时同步生效。`}
              />
            </div>

            <div style={{ minWidth: 210 }}>
              <Text
                type="secondary"
                style={{ fontSize: 12.5, display: 'block', marginBottom: 8 }}
              >
                模型支持能力
              </Text>
              <div
                style={{
                  display: 'grid',
                  gridTemplateColumns: 'repeat(2, minmax(96px, 1fr))',
                  gap: '8px 14px',
                }}
              >
                {ALL_CAPABILITIES.map((cap) => {
                  const supported = capabilities.includes(cap);
                  const meta = CAPABILITY_META[cap];
                  return (
                    <Space
                      key={cap}
                      size={6}
                      style={{
                        color: supported
                          ? token.colorText
                          : token.colorTextQuaternary,
                        fontWeight: supported ? 500 : 400,
                        fontSize: 13,
                      }}
                    >
                      <span
                        style={{
                          color: supported
                            ? token.colorPrimary
                            : token.colorTextQuaternary,
                        }}
                      >
                        {meta.icon}
                      </span>
                      <span>{meta.label}</span>
                    </Space>
                  );
                })}
              </div>
            </div>
          </Flex>
        </div>

        {/* 三步配置状态清单（01 / 02 / 03） */}
        <div
          style={{
            borderTop: `1px solid ${token.colorBorderSecondary}`,
          }}
        >
          <StepInfoRow
            step="01"
            title="连接服务"
            content={
              <Flex align="center" justify="space-between" gap={12} wrap>
                <Text
                  code
                  copyable={{ text: site.baseUrl }}
                  style={{ fontSize: 13.5 }}
                >
                  {site.baseUrl}
                </Text>
                <Text type="secondary" style={{ fontSize: 12.5 }}>
                  {protoTitle}
                </Text>
              </Flex>
            }
          />
          <StepInfoRow
            step="02"
            title="配置密钥"
            content={
              <Flex align="center" justify="space-between" gap={12} wrap>
                {site.hasApiKey ? (
                  <Space size={8} wrap>
                    <CheckCircleFilled style={{ color: token.colorSuccess }} />
                    <Text>已配置密钥</Text>
                    <Text code style={{ fontSize: 12.5 }}>
                      {site.apiKeyMasked}
                    </Text>
                  </Space>
                ) : (
                  <Space size={8}>
                    <Badge status="warning" />
                    <Text type="warning">
                      尚未配置 API 密钥，点击右下角补充后即可调度
                    </Text>
                  </Space>
                )}
                {site.lastCheckStatus ? (
                  <Tooltip title={site.lastCheckMsg}>
                    <Tag
                      color={ok ? 'success' : hasError ? 'error' : 'default'}
                      style={{ margin: 0 }}
                    >
                      {ok ? '连通正常' : '连接异常'}
                      {site.lastCheckAt > 0
                        ? ` · ${dayjs(site.lastCheckAt).format('HH:mm')}`
                        : ''}
                    </Tag>
                  </Tooltip>
                ) : (
                  <Tag style={{ margin: 0 }}>待探测</Tag>
                )}
              </Flex>
            }
          />
          <StepInfoRow
            step="03"
            title="使用模型"
            content={
              <Flex align="center" justify="space-between" gap={12} wrap>
                <div>
                  {site.allowAnyModel ? (
                    <Text>
                      已开启全量模型通配（自动路由平台目录内{' '}
                      {totalCatalogModels} 款标准模型）
                    </Text>
                  ) : (
                    <Space size={4} wrap>
                      <Text>白名单模型：</Text>
                      {(site.supportedModels || []).length > 0 ? (
                        site.supportedModels.slice(0, 6).map((m) => (
                          <Tag key={m} style={{ margin: 0 }}>
                            {m}
                          </Tag>
                        ))
                      ) : (
                        <Text type="secondary">暂未声明白名单模型</Text>
                      )}
                      {(site.supportedModels || []).length > 6 && (
                        <Tag style={{ margin: 0 }}>
                          +{site.supportedModels.length - 6}
                        </Tag>
                      )}
                    </Space>
                  )}
                </div>
                <Button
                  type="link"
                  size="small"
                  onClick={onNavigateModels}
                  style={{ paddingInline: 0 }}
                >
                  查看模型与定价 <ArrowRightOutlined />
                </Button>
              </Flex>
            }
          />
        </div>

        {/* 底部操作区 */}
        <Flex align="center" justify="space-between" gap={12} wrap>
          <Popconfirm
            title={`确认删除 AI 渠道「${site.name}」？`}
            description="删除后不再参与算力调度，可在右侧预设随时重新添加。"
            onConfirm={() => onDeleteSite(site)}
          >
            <Button danger icon={<DeleteOutlined />}>
              删除渠道
            </Button>
          </Popconfirm>

          <Space size={10}>
            <Button
              icon={<ApiOutlined />}
              loading={probingSiteId === site.id}
              onClick={() => onProbeSite(site)}
            >
              探测连通
            </Button>
            <Button
              type="primary"
              size="large"
              icon={<ArrowRightOutlined />}
              iconPlacement="end"
              onClick={() => onSelectEditSite(site)}
            >
              {site.hasApiKey ? '编辑接入配置' : '配置密钥与参数'}
            </Button>
          </Space>
        </Flex>
      </div>
    );
  };

  const renderPresetDetail = (preset: AiChannelPreset) => (
    <div
      style={{
        border: `1px solid ${token.colorBorderSecondary}`,
        borderRadius: 16,
        background: token.colorBgContainer,
        padding: 24,
        display: 'flex',
        flexDirection: 'column',
        gap: 20,
      }}
    >
      <Flex align="center" justify="space-between" gap={16} wrap>
        <Flex align="center" gap={14}>
          <AiChannelLogo
            name={preset.name}
            baseUrl={preset.baseUrl}
            protocolMode={preset.protocolMode}
            size={44}
          />
          <div>
            <Space size={8} align="center">
              <Title level={5} style={{ margin: 0 }}>
                {preset.name}
              </Title>
              <Tag color="processing" style={{ margin: 0 }}>
                推荐预设 · 待接入
              </Tag>
            </Space>
            <div style={{ marginTop: 4 }}>
              <Text type="secondary" style={{ fontSize: 13 }}>
                {preset.subtitle}
              </Text>
            </div>
          </div>
        </Flex>
      </Flex>

      <div
        style={{
          borderRadius: 14,
          padding: '20px 22px',
          background: token.colorFillQuaternary,
          border: `1px solid ${token.colorBorderSecondary}`,
        }}
      >
        <Flex justify="space-between" align="flex-start" gap={20} wrap>
          <div style={{ flex: '1 1 280px' }}>
            <Title level={3} style={{ margin: 0, letterSpacing: '-0.02em' }}>
              一键填入，快速扩容算力池
            </Title>
            <ParagraphHint text={preset.remark} />
          </div>
          <div style={{ minWidth: 210 }}>
            <Text
              type="secondary"
              style={{ fontSize: 12.5, display: 'block', marginBottom: 8 }}
            >
              预设支持能力
            </Text>
            <div
              style={{
                display: 'grid',
                gridTemplateColumns: 'repeat(2, minmax(96px, 1fr))',
                gap: '8px 14px',
              }}
            >
              {ALL_CAPABILITIES.map((cap) => {
                const supported = preset.capabilities.includes(cap);
                const meta = CAPABILITY_META[cap];
                return (
                  <Space
                    key={cap}
                    size={6}
                    style={{
                      color: supported
                        ? token.colorText
                        : token.colorTextQuaternary,
                      fontWeight: supported ? 500 : 400,
                      fontSize: 13,
                    }}
                  >
                    <span
                      style={{
                        color: supported
                          ? token.colorPrimary
                          : token.colorTextQuaternary,
                      }}
                    >
                      {meta.icon}
                    </span>
                    <span>{meta.label}</span>
                  </Space>
                );
              })}
            </div>
          </div>
        </Flex>
      </div>

      <div style={{ borderTop: `1px solid ${token.colorBorderSecondary}` }}>
        <StepInfoRow
          step="01"
          title="默认接口"
          content={
            <Text code style={{ fontSize: 13.5 }}>
              {preset.baseUrl}
            </Text>
          }
        />
        <StepInfoRow
          step="02"
          title="适配协议"
          content={
            <Text>
              {PROTOCOL_TITLE_MAP[preset.protocolMode] || preset.protocolMode} ·{' '}
              {preset.region === 'cn' ? '中国节点' : '国际/中转节点'}
            </Text>
          }
        />
        <StepInfoRow
          step="03"
          title="搭载模型"
          content={
            preset.allowAnyModel ? (
              <Text>默认开启全量模型通配（自动适配全平台模型）</Text>
            ) : (
              <Space size={4} wrap>
                {preset.supportedModels.map((m) => (
                  <Tag key={m} style={{ margin: 0 }}>
                    {m}
                  </Tag>
                ))}
              </Space>
            )
          }
        />
      </div>

      <Flex justify="flex-end">
        <Button
          type="primary"
          size="large"
          icon={<ArrowRightOutlined />}
          iconPlacement="end"
          onClick={() => onOpenNewSite(preset)}
        >
          一键接入此服务商
        </Button>
      </Flex>
    </div>
  );

  return (
    <div
      style={{
        display: 'grid',
        gridTemplateColumns: 'minmax(248px, 280px) minmax(0, 1fr)',
        gap: 18,
        alignItems: 'start',
      }}
    >
      {/* 左侧服务商列表 */}
      <div
        style={{
          border: `1px solid ${token.colorBorderSecondary}`,
          borderRadius: 14,
          background: token.colorFillQuaternary,
          padding: 12,
          display: 'flex',
          flexDirection: 'column',
          gap: 10,
        }}
      >
        <Flex gap={8}>
          <Input
            allowClear
            prefix={
              <SearchOutlined style={{ color: token.colorTextQuaternary }} />
            }
            placeholder="搜索渠道或服务商"
            value={searchText}
            onChange={(e) => setSearchText(e.target.value)}
          />
          <Tooltip title="手动添加自定义 AI 渠道">
            <Button icon={<PlusOutlined />} onClick={() => onOpenNewSite()} />
          </Tooltip>
        </Flex>

        <div>
          <Flex
            justify="space-between"
            align="center"
            style={{ padding: '4px 6px 6px' }}
          >
            <Text type="secondary" style={{ fontSize: 12, fontWeight: 600 }}>
              已接入渠道
            </Text>
            <Tag style={{ margin: 0, fontSize: 11 }}>
              {filteredSites.length}
            </Tag>
          </Flex>
          <Flex vertical gap={4}>
            {filteredSites.map((site, idx) => {
              const key = `site:${site.id}`;
              const active = isSelected(key);
              const preset = matchPresetForSite(site);
              return (
                <button
                  key={site.id}
                  type="button"
                  onClick={() => setSelectionKey(key)}
                  style={{
                    display: 'flex',
                    alignItems: 'center',
                    gap: 10,
                    width: '100%',
                    padding: '9px 10px',
                    borderRadius: 11,
                    border: active
                      ? `1px solid ${token.colorPrimaryBorder}`
                      : '1px solid transparent',
                    background: active ? token.colorBgContainer : 'transparent',
                    boxShadow: active ? token.boxShadowTertiary : 'none',
                    cursor: 'pointer',
                    textAlign: 'left',
                    transition: 'all 0.15s ease',
                  }}
                >
                  <AiChannelLogo
                    name={site.name}
                    baseUrl={site.baseUrl}
                    protocolMode={site.protocolMode}
                    size={28}
                  />
                  <div style={{ minWidth: 0, flex: 1 }}>
                    <Flex align="center" gap={6}>
                      <Text
                        strong
                        ellipsis
                        style={{ fontSize: 13.5, maxWidth: 130 }}
                      >
                        {site.name}
                      </Text>
                      <Text
                        type="secondary"
                        style={{ fontSize: 11, flexShrink: 0 }}
                      >
                        #{idx + 1}
                      </Text>
                    </Flex>
                    <Text
                      type="secondary"
                      ellipsis
                      style={{ fontSize: 11.5, display: 'block' }}
                    >
                      {preset?.subtitle || site.baseUrl}
                    </Text>
                  </div>
                  <span
                    style={{
                      width: 8,
                      height: 8,
                      borderRadius: '50%',
                      flexShrink: 0,
                      background: resolveStatusDotColor(site),
                    }}
                  />
                </button>
              );
            })}
          </Flex>
        </div>

        {unlinkedPresets.length > 0 && (
          <div>
            <Flex
              justify="space-between"
              align="center"
              style={{ padding: '6px 6px 6px' }}
            >
              <Text type="secondary" style={{ fontSize: 12, fontWeight: 600 }}>
                快速接入预设
              </Text>
              <Tag color="blue" style={{ margin: 0, fontSize: 11 }}>
                {unlinkedPresets.length}
              </Tag>
            </Flex>
            <Flex vertical gap={4}>
              {unlinkedPresets.map((preset) => {
                const key = `preset:${preset.key}`;
                const active = isSelected(key);
                return (
                  <button
                    key={preset.key}
                    type="button"
                    onClick={() => setSelectionKey(key)}
                    style={{
                      display: 'flex',
                      alignItems: 'center',
                      gap: 10,
                      width: '100%',
                      padding: '9px 10px',
                      borderRadius: 11,
                      border: active
                        ? `1px solid ${token.colorPrimaryBorder}`
                        : '1px solid transparent',
                      background: active
                        ? token.colorBgContainer
                        : 'transparent',
                      boxShadow: active ? token.boxShadowTertiary : 'none',
                      cursor: 'pointer',
                      textAlign: 'left',
                      transition: 'all 0.15s ease',
                    }}
                  >
                    <AiChannelLogo
                      name={preset.name}
                      baseUrl={preset.baseUrl}
                      protocolMode={preset.protocolMode}
                      size={28}
                    />
                    <div style={{ minWidth: 0, flex: 1 }}>
                      <Text
                        strong
                        ellipsis
                        style={{ fontSize: 13.5, display: 'block' }}
                      >
                        {preset.name}
                      </Text>
                      <Text
                        type="secondary"
                        ellipsis
                        style={{ fontSize: 11.5, display: 'block' }}
                      >
                        {preset.subtitle}
                      </Text>
                    </div>
                    <PlusOutlined
                      style={{ fontSize: 12, color: token.colorTextQuaternary }}
                    />
                  </button>
                );
              })}
            </Flex>
          </div>
        )}
      </div>

      {/* 右侧详细配置卡片 */}
      <div style={{ minWidth: 0 }}>
        {activeSelection?.kind === 'site' ? (
          renderSiteDetail(activeSelection.site)
        ) : activeSelection?.kind === 'preset' ? (
          renderPresetDetail(activeSelection.preset)
        ) : (
          <Empty description="暂无匹配的服务商或渠道" />
        )}
      </div>
    </div>
  );
};

function ParagraphHint({ text }: { text: string }) {
  return (
    <Typography.Paragraph
      type="secondary"
      style={{ margin: '10px 0 0', fontSize: 13.5, lineHeight: 1.6 }}
    >
      {text}
    </Typography.Paragraph>
  );
}

function StepInfoRow({
  step,
  title,
  content,
}: {
  step: string;
  title: string;
  content: React.ReactNode;
}) {
  const { token } = theme.useToken();
  return (
    <Flex
      align="center"
      gap={16}
      style={{
        padding: '15px 4px',
        borderBottom: `1px solid ${token.colorBorderSecondary}`,
      }}
    >
      <Tag style={{ margin: 0, fontVariantNumeric: 'tabular-nums' }}>
        {step}
      </Tag>
      <Text strong style={{ width: 76, flexShrink: 0, fontSize: 13.5 }}>
        {title}
      </Text>
      <div style={{ minWidth: 0, flex: 1 }}>{content}</div>
    </Flex>
  );
}
