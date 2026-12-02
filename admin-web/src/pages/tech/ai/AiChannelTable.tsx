import {
  ApartmentOutlined,
  ApiOutlined,
  DeleteOutlined,
  FileTextOutlined,
  PlusOutlined,
  SearchOutlined,
} from '@ant-design/icons';
import { useQuery } from '@tanstack/react-query';
import { history } from '@umijs/max';
import {
  Alert,
  App,
  Button,
  Flex,
  Input,
  Popconfirm,
  Select,
  Space,
  Switch,
  Table,
  Tag,
  Tooltip,
  Typography,
} from 'antd';
import dayjs from 'dayjs';
import React, { useMemo, useState } from 'react';
import { AiChannelLogo } from '@/components';
import { requestCreatorAdminJson } from '@/services/creatorAdminApi';
import type { AiProviderSite } from '@/services/manage/types';
import {
  CHANNEL_CATEGORIES,
  channelDirectory,
  type DirectoryRow,
  RELAY_PRESETS,
} from './channelDirectory';
import { type AiChannelPreset, matchesProviderHost } from './channelPresets';
import { type RelayChannel, RelayChannelEditor } from './RelayChannelEditor';
import { RelayModelSetup } from './RelayModelSetup';
import { useWanbangIntegration } from './WanbangIntegration';

type Props = {
  sites: AiProviderSite[];
  sitesKnown: boolean;
  sitesLoading: boolean;
  sitesError: boolean;
  refetchSites(): void;
  probingSiteId: number | null;
  probingAll: boolean;
  onProbeSite(site: AiProviderSite): void;
  onProbeAll(): void;
  onEdit(site: AiProviderSite): void;
  onCreate(preset?: AiChannelPreset): void;
  onToggle(site: AiProviderSite, enabled: boolean): Promise<void>;
  onRemove(site: AiProviderSite): Promise<void>;
};

const protocols: Record<string, string> = {
  auto: '自动适配',
  openai_relay: 'OpenAI 兼容',
  openai: 'OpenAI 兼容',
  gemini: 'Gemini',
  anthropic: 'Anthropic',
  dashscope: 'DashScope',
  fal: 'Fal 队列',
  minimax_cn: 'MiniMax',
  minimax_h3: 'MiniMax-H3 自建',
  volc_ark: '火山方舟',
  sandai_cn: 'Sand AI',
};
const states = [
  '已启用',
  '已停用',
  '待配密钥',
  '待绑模型',
  '待验模型',
  '可接入',
  '本机已配置',
  '本机未配置',
];

const itemProtocol = (item: DirectoryRow['item']): string | undefined => {
  if (item.kind === 'site' || item.kind === 'sitePreset') {
    return item.kind === 'site'
      ? item.site.protocolMode
      : item.preset.protocolMode;
  }
  if (item.kind === 'relay') return item.channel.protocol;
  if (item.kind === 'relayPreset') return item.preset.protocol;
  return undefined;
};

export function AiChannelTable(props: Props) {
  const { message } = App.useApp();
  const wanbang = useWanbangIntegration();
  const relay = useQuery({
    queryKey: ['creator-relay-channels'],
    queryFn: () =>
      requestCreatorAdminJson<{ channels: RelayChannel[] }>(
        '/api/admin/channels',
      ),
  });
  const [search, setSearch] = useState('');
  const [state, setState] = useState<string>();
  const [category, setCategory] = useState<DirectoryRow['category']>();
  const [editing, setEditing] = useState<RelayChannel>();
  const [modelSetup, setModelSetup] = useState<{
    preset: (typeof RELAY_PRESETS)[number];
    channel?: RelayChannel;
  }>();
  const [changingId, setChangingId] = useState<number>();
  const rows = useMemo(
    () =>
      channelDirectory(
        props.sites,
        relay.data?.channels || [],
        wanbang.configured,
        props.sitesKnown,
        relay.isSuccess,
      ),
    [
      props.sites,
      relay.data,
      wanbang.configured,
      props.sitesKnown,
      relay.isSuccess,
    ],
  );
  const keyword = search.trim().toLowerCase();
  const visible = rows.filter((row) => {
    const { item } = row;
    const details =
      item.kind === 'site'
        ? [
            item.site.protocolMode,
            item.site.remark,
            ...(item.site.supportedModels || []),
          ]
        : item.kind === 'relay'
          ? [
              item.channel.protocol,
              ...(item.channel.bindings || []).map((b) => b.canonicalModelId),
            ]
          : item.kind === 'wanbang'
            ? ['OneBound', '淘宝', '京东']
            : [item.preset.subtitle];
    return (
      (!state || row.state === state) &&
      (!category || row.category === category) &&
      [row.name, row.baseUrl, row.category, ...details].some((value) =>
        value?.toLowerCase().includes(keyword),
      )
    );
  });
  const refreshRelay = () => void relay.refetch();
  return (
    <>
      {(props.sitesError || relay.isError) && (
        <Alert
          showIcon
          type="error"
          title={
            props.sitesError && relay.isError
              ? '渠道列表读取失败'
              : '部分渠道读取失败'
          }
          action={
            <Button
              onClick={() => {
                props.refetchSites();
                refreshRelay();
              }}
            >
              重试
            </Button>
          }
        />
      )}
      <Flex justify="space-between" align="center" wrap gap={12}>
        <Space wrap size={8}>
          <Input
            allowClear
            prefix={<SearchOutlined />}
            placeholder="搜索渠道、网址或模型"
            aria-label="搜索渠道"
            value={search}
            onChange={(event) => setSearch(event.target.value)}
            style={{ width: 215 }}
          />
          <Select
            allowClear
            aria-label="渠道类型"
            placeholder="全部类型"
            value={category}
            onChange={setCategory}
            options={CHANNEL_CATEGORIES.map((value) => ({
              value,
              label: value,
            }))}
            style={{ width: 112 }}
          />
          <Select
            allowClear
            aria-label="接入状态"
            placeholder="全部状态"
            value={state}
            onChange={setState}
            options={states.map((value) => ({ value, label: value }))}
            style={{ width: 125 }}
          />
        </Space>
        <Space wrap size={8}>
          <Button
            icon={<ApiOutlined />}
            loading={props.probingAll}
            disabled={
              !props.sites.some(
                (s) =>
                  s.enabled && (s.hasApiKey || s.protocolMode === 'minimax_h3'),
              )
            }
            onClick={props.onProbeAll}
          >
            探测已启用网关
          </Button>
          <Button
            icon={<ApartmentOutlined />}
            onClick={() => history.push('/ai/models')}
          >
            按模型设优先渠道
          </Button>
          <Button
            icon={<FileTextOutlined />}
            onClick={() => history.push('/admin/logs?category=api_ai')}
          >
            调用日志
          </Button>
          <Button
            type="primary"
            icon={<PlusOutlined />}
            onClick={() => props.onCreate()}
          >
            新增 AI 渠道
          </Button>
        </Space>
      </Flex>
      <Table<DirectoryRow>
        rowKey="key"
        size="middle"
        loading={props.sitesLoading || relay.isLoading}
        dataSource={visible}
        pagination={
          visible.length > 20
            ? { defaultPageSize: 20, showSizeChanger: true }
            : false
        }
        scroll={{ x: 990 }}
        columns={[
          {
            title: '渠道',
            width: 185,
            render: (_, row) => (
              <Space size={8}>
                <AiChannelLogo
                  name={row.name}
                  baseUrl={row.baseUrl}
                  protocolMode={itemProtocol(row.item)}
                  size={30}
                />
                <Space orientation="vertical" size={0}>
                  <Typography.Text strong>{row.name}</Typography.Text>
                  <Typography.Text type="secondary" style={{ fontSize: 12 }}>
                    {row.category}
                  </Typography.Text>
                </Space>
              </Space>
            ),
          },
          {
            title: '接口地址',
            dataIndex: 'baseUrl',
            width: 200,
            render: (url: string) => (
              <Typography.Text
                copyable={{ text: url }}
                style={{ overflowWrap: 'anywhere' }}
              >
                {url}
              </Typography.Text>
            ),
          },
          {
            title: '协议与模型',
            width: 145,
            render: (_, { item }) => {
              if (item.kind === 'wanbang') return '淘宝、京东商品接口';
              if (item.kind === 'sitePreset' || item.kind === 'relayPreset')
                return item.preset.subtitle;
              if (item.kind === 'relay')
                return (
                  <Space orientation="vertical" size={0}>
                    {protocols[item.channel.protocol] || item.channel.protocol}
                    <Typography.Text type="secondary">
                      {item.channel.bindings?.length || 0} 个模型绑定
                    </Typography.Text>
                  </Space>
                );
              const site = item.site;
              return (
                <Space orientation="vertical" size={0}>
                  {protocols[site.protocolMode] || site.protocolMode}
                  <Tooltip
                    title={[
                      ...(site.supportedModels || []),
                      ...Object.entries(site.modelMapping || {}).map(
                        ([from, to]) => `${from} → ${to}`,
                      ),
                    ].join('、')}
                  >
                    <Typography.Text type="secondary">
                      {site.allowAnyModel
                        ? '模型通配'
                        : (site.supportedModels?.length || 0) +
                          ' 个指定模型'}{' '}
                      · 权重 {site.priority}
                    </Typography.Text>
                  </Tooltip>
                </Space>
              );
            },
          },
          {
            title: '接入状态',
            width: 108,
            render: (_, row) => {
              const { item } = row;
              const keyInfo =
                item.kind === 'site'
                  ? item.site.apiKeyMasked ||
                    (item.site.protocolMode === 'minimax_h3' ? '免密直连' : '')
                  : item.kind === 'relay' && item.channel.keyCount
                    ? `${item.channel.keyCount} 把密钥`
                    : '';
              return (
                <Space orientation="vertical" size={3}>
                  <Tag
                    color={
                      ['已启用', '本机已配置'].includes(row.state)
                        ? 'success'
                        : row.state.startsWith('待')
                          ? 'warning'
                          : undefined
                    }
                  >
                    {row.state}
                  </Tag>
                  {keyInfo && (
                    <Typography.Text type="secondary">
                      {keyInfo}
                    </Typography.Text>
                  )}
                  {item.kind === 'relay' && item.channel.hasSystemToken && (
                    <Typography.Text type="secondary">
                      含系统令牌
                    </Typography.Text>
                  )}
                </Space>
              );
            },
          },
          {
            title: '上次探测',
            width: 112,
            render: (_, { item }) => {
              if (item.kind !== 'site') return '—';
              const site = item.site;
              if (!site.lastCheckStatus) return '待探测';
              return (
                <Tooltip
                  title={[
                    site.lastCheckAt > 0
                      ? dayjs(site.lastCheckAt).format('YYYY-MM-DD HH:mm')
                      : '',
                    site.lastCheckMsg,
                  ]
                    .filter(Boolean)
                    .join(' · ')}
                >
                  <Tag
                    color={
                      site.lastCheckStatus === 'ok'
                        ? 'success'
                        : site.lastCheckStatus === 'warn'
                          ? 'warning'
                          : 'error'
                    }
                  >
                    {site.lastCheckStatus === 'ok'
                      ? '正常'
                      : site.lastCheckStatus === 'warn'
                        ? '告警'
                        : '异常'}
                  </Tag>
                </Tooltip>
              );
            },
          },
          {
            title: '操作',
            key: 'actions',
            width: 208,
            fixed: 'right',
            render: (_, row) => {
              const { item } = row;
              if (item.kind === 'wanbang')
                return (
                  <Button size="small" onClick={wanbang.open}>
                    配置
                  </Button>
                );
              if (item.kind === 'sitePreset')
                return (
                  <Button
                    size="small"
                    onClick={() => props.onCreate(item.preset)}
                  >
                    接入
                  </Button>
                );
              if (item.kind === 'relayPreset')
                return (
                  <Button
                    size="small"
                    onClick={() => setModelSetup({ preset: item.preset })}
                  >
                    接入
                  </Button>
                );
              if (item.kind === 'relay') {
                const preset = RELAY_PRESETS.find((p) =>
                  matchesProviderHost(item.channel.baseUrl, p),
                );
                return (
                  <Space size={4}>
                    <Button
                      size="small"
                      onClick={() => setEditing(item.channel)}
                    >
                      编辑
                    </Button>
                    {preset && (
                      <Button
                        size="small"
                        onClick={() =>
                          setModelSetup({ preset, channel: item.channel })
                        }
                      >
                        模型绑定
                      </Button>
                    )}
                  </Space>
                );
              }
              const site = item.site;
              const nativePreset = RELAY_PRESETS.find((p) =>
                matchesProviderHost(site.baseUrl, p),
              );
              const canAddNative =
                nativePreset &&
                relay.isSuccess &&
                !relay.data.channels.some(
                  (ch) =>
                    !ch.id.startsWith('ent_site_') &&
                    matchesProviderHost(ch.baseUrl, nativePreset),
                );
              return (
                <Space size={5} wrap>
                  <Switch
                    size="small"
                    aria-label={`启用${site.name}`}
                    checked={site.enabled}
                    loading={changingId === site.id}
                    onChange={async (enabled) => {
                      setChangingId(site.id);
                      try {
                        await props.onToggle(site, enabled);
                      } finally {
                        setChangingId(undefined);
                      }
                    }}
                  />
                  <Button
                    size="small"
                    disabled={
                      !site.hasApiKey && site.protocolMode !== 'minimax_h3'
                    }
                    loading={props.probingSiteId === site.id}
                    onClick={() => props.onProbeSite(site)}
                  >
                    探测
                  </Button>
                  <Button size="small" onClick={() => props.onEdit(site)}>
                    编辑
                  </Button>
                  {canAddNative && (
                    <Button
                      size="small"
                      onClick={() => setModelSetup({ preset: nativePreset })}
                    >
                      接入创作算力
                    </Button>
                  )}
                  <Popconfirm
                    title={`删除渠道「${site.name}」？`}
                    onConfirm={async () => {
                      await props.onRemove(site);
                      message.success('渠道已删除');
                    }}
                  >
                    <Button
                      size="small"
                      danger
                      icon={<DeleteOutlined />}
                      aria-label={`删除${site.name}`}
                    />
                  </Popconfirm>
                </Space>
              );
            },
          },
        ]}
      />
      {editing && (
        <RelayChannelEditor
          key={editing.id}
          channel={editing}
          close={() => setEditing(undefined)}
          refresh={refreshRelay}
        />
      )}
      {modelSetup && (
        <RelayModelSetup
          {...modelSetup}
          onClose={() => setModelSetup(undefined)}
          refresh={refreshRelay}
        />
      )}
      {wanbang.editor}
    </>
  );
}
