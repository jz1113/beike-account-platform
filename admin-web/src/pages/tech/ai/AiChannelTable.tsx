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
  isSelfHostedChannel,
  RELAY_PRESETS,
  type RelayPreset,
  relayProbeSummary,
} from './channelDirectory';
import { type AiChannelPreset, matchesProviderHost } from './channelPresets';
import {
  type RelayChannel,
  type RelayChannelBinding,
  RelayChannelEditor,
} from './RelayChannelEditor';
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
  onProbeAll(opts?: {
    silent?: boolean;
  }): Promise<{ okCount: number; errCount: number }>;
  onRelayProbeResult?(result: {
    siteName: string;
    status: string;
    message: string;
    discoveredModels: string[];
  }): void;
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
  minimax_h3: '英伟达自建',
  volc_ark: '火山方舟',
  sandai_cn: 'Sand AI',
  zhipu: '智谱 BigModel',
  kling: '可灵官方',
  vidu: 'Vidu 官方',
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
  const [page, setPage] = useState(1);
  const [pageSize, setPageSize] = useState(30);
  const [relayModal, setRelayModal] = useState<{
    channel?: RelayChannel;
    preset?: RelayPreset;
  }>();
  const [syncingBalanceId, setSyncingBalanceId] = useState<string>();
  const [probingRelayId, setProbingRelayId] = useState<string | null>(null);
  const [probingRelayAll, setProbingRelayAll] = useState(false);
  const [changingRelayId, setChangingRelayId] = useState<string>();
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
  const nativeRelays = useMemo(
    () =>
      (relay.data?.channels || []).filter(
        (channel) => !channel.id.startsWith('ent_site_'),
      ),
    [relay.data],
  );
  const hasProbeableSite = useMemo(
    () =>
      props.sites.some(
        (s) =>
          s.scopeType !== 'project' &&
          s.enabled &&
          (s.hasApiKey || isSelfHostedChannel(s.baseUrl, s.protocolMode)),
      ),
    [props.sites],
  );
  const hasProbeableRelay = nativeRelays.some(
    (ch) =>
      ch.status !== 'disabled' &&
      ch.protocol !== 'fal' &&
      (ch.keyCount > 0 || isSelfHostedChannel(ch.baseUrl, ch.protocol)) &&
      (ch.bindings || []).some((b) => b.enabled),
  );
  const syncRelayBalance = async (channel: RelayChannel) => {
    if (syncingBalanceId) return;
    setSyncingBalanceId(channel.id);
    try {
      const res = await requestCreatorAdminJson<{
        message?: string;
        probe?: { message?: string };
      }>(`/api/admin/channels/${encodeURIComponent(channel.id)}/sync-balance`, {
        method: 'POST',
      });
      refreshRelay();
      message.success(res.probe?.message || res.message || '余额已同步');
    } catch (err) {
      message.error(err instanceof Error ? err.message : '同步余额失败');
    } finally {
      setSyncingBalanceId(undefined);
    }
  };
  const probeRelayChannel = async (channel: RelayChannel) => {
    if (probingRelayId) return;
    if (channel.protocol === 'fal') {
      message.info(
        'Fal 公开目录不支持自动探活，请点击「编辑」在模型列表确认后手动启用',
      );
      return;
    }
    const enabledBindings = (channel.bindings || []).filter((b) => b.enabled);
    if (enabledBindings.length === 0) {
      message.info('该渠道尚未指定启用模型，请先点击「编辑」选择白名单模型');
      return;
    }
    setProbingRelayId(channel.id);
    try {
      const res = await requestCreatorAdminJson<{
        checked: number;
        passed: number;
        results?: RelayChannelBinding[];
      }>(`/api/admin/channels/${encodeURIComponent(channel.id)}/verify-all`, {
        method: 'POST',
      });
      if (
        channel.baseUrl.toLowerCase().includes('open-api-create.qianwen.com')
      ) {
        await requestCreatorAdminJson(
          `/api/admin/channels/${encodeURIComponent(channel.id)}/sync-balance`,
          { method: 'POST' },
        ).catch(() => null);
      }
      refreshRelay();
      const results = res.results || [];
      const passedModels = results
        .filter((b) => ['passed', 'bypassed'].includes(b.verifiedStatus))
        .map((b) => b.upstreamModelId);
      const firstErr = results
        .map((b) => b.lastProbeError?.trim())
        .filter(Boolean)[0];
      const probeStatus =
        res.checked > 0 && res.passed === res.checked
          ? 'ok'
          : res.passed > 0
            ? 'warn'
            : 'error';
      const detail =
        probeStatus === 'ok'
          ? `全部 ${res.passed}/${res.checked} 个指定模型探测连通正常`
          : firstErr ||
            `已探测 ${res.checked} 个模型，通过 ${res.passed} 个，请核对凭据或模型权限`;
      if (props.onRelayProbeResult) {
        props.onRelayProbeResult({
          siteName: channel.name,
          status: probeStatus,
          message: detail,
          discoveredModels: passedModels,
        });
      } else if (probeStatus === 'ok') {
        message.success(detail);
      } else {
        message.warning(detail);
      }
    } catch (err) {
      message.error(err instanceof Error ? err.message : '探测失败');
    } finally {
      setProbingRelayId(null);
    }
  };
  const removeRelayChannel = async (channel: RelayChannel) => {
    try {
      await requestCreatorAdminJson(
        `/api/admin/channels/${encodeURIComponent(channel.id)}`,
        { method: 'DELETE' },
      );
      refreshRelay();
      message.success('渠道已删除');
    } catch (err) {
      message.error(err instanceof Error ? err.message : '删除失败');
    }
  };
  const probeAllGateways = async () => {
    if (props.probingAll || probingRelayAll) return;
    const relayTargets = nativeRelays.filter(
      (ch) =>
        ch.status !== 'disabled' &&
        ch.protocol !== 'fal' &&
        (ch.keyCount > 0 || isSelfHostedChannel(ch.baseUrl, ch.protocol)) &&
        (ch.bindings || []).some((b) => b.enabled),
    );
    if (!hasProbeableSite && relayTargets.length === 0) {
      message.info('暂无已启用且配置密钥或免密自建的渠道可供探测');
      return;
    }
    if (relayTargets.length > 0) {
      setProbingRelayAll(true);
    }
    try {
      const [siteSummary, relayResults] = await Promise.all([
        hasProbeableSite
          ? props.onProbeAll({ silent: true })
          : Promise.resolve({ okCount: 0, errCount: 0 }),
        relayTargets.length > 0
          ? Promise.allSettled(
              relayTargets.map((ch) =>
                requestCreatorAdminJson<{ checked: number; passed: number }>(
                  `/api/admin/channels/${encodeURIComponent(ch.id)}/verify-all`,
                  { method: 'POST' },
                ),
              ),
            )
          : Promise.resolve([]),
      ]);
      if (relayTargets.length > 0) {
        refreshRelay();
      }
      const relayOk = relayResults.filter(
        (r) =>
          r.status === 'fulfilled' &&
          r.value.checked > 0 &&
          r.value.passed === r.value.checked,
      ).length;
      const relayErr = relayResults.length - relayOk;
      const totalOk = siteSummary.okCount + relayOk;
      const totalErr = siteSummary.errCount + relayErr;
      if (totalErr === 0) {
        message.success(`全部 ${totalOk} 个渠道连通正常`);
      } else {
        message.warning(`探测完成：正常 ${totalOk} 个，异常 ${totalErr} 个`);
      }
    } finally {
      setProbingRelayAll(false);
    }
  };
  const safePage = Math.min(
    page,
    Math.max(1, Math.ceil(visible.length / pageSize)),
  );
  return (
    <Flex vertical gap={14} style={{ minWidth: 0 }}>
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
            onChange={(event) => {
              setSearch(event.target.value);
              setPage(1);
            }}
            style={{ width: 215 }}
          />
          <Select
            allowClear
            aria-label="渠道类型"
            placeholder="全部类型"
            value={category}
            onChange={(val) => {
              setCategory(val);
              setPage(1);
            }}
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
            onChange={(val) => {
              setState(val);
              setPage(1);
            }}
            options={states.map((value) => ({ value, label: value }))}
            style={{ width: 125 }}
          />
        </Space>
        <Space wrap size={8}>
          <Button
            icon={<ApiOutlined />}
            loading={props.probingAll || probingRelayAll}
            disabled={!hasProbeableSite && !hasProbeableRelay}
            onClick={() => void probeAllGateways()}
          >
            探测已启用网关
          </Button>
          <Button
            icon={<ApartmentOutlined />}
            onClick={() => history.push('/ai/channels?view=models')}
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
          visible.length > 30 || pageSize !== 30
            ? {
                current: safePage,
                pageSize,
                showSizeChanger: true,
                onChange: (nextPage, nextSize) => {
                  if (nextSize !== pageSize) {
                    setPageSize(nextSize);
                    setPage(1);
                  } else {
                    setPage(nextPage);
                  }
                },
              }
            : false
        }
        scroll={{ x: 1080 }}
        columns={[
          {
            title: '渠道',
            width: 210,
            render: (_, row) => (
              <Space size={10} align="center">
                <AiChannelLogo
                  name={row.name}
                  baseUrl={row.baseUrl}
                  protocolMode={itemProtocol(row.item)}
                  size={32}
                />
                <Space orientation="vertical" size={1}>
                  <Typography.Text
                    strong
                    style={{ fontSize: 13.5, lineHeight: 1.35 }}
                  >
                    {row.name}
                  </Typography.Text>
                  <Typography.Text
                    type="secondary"
                    style={{ fontSize: 12, lineHeight: 1.3 }}
                  >
                    {row.category}
                  </Typography.Text>
                </Space>
              </Space>
            ),
          },
          {
            title: '接口地址',
            dataIndex: 'baseUrl',
            width: 290,
            render: (url: string) => (
              <Flex
                align="center"
                gap={6}
                style={{ maxWidth: 266, minWidth: 0 }}
              >
                <Tooltip title={url} placement="topLeft">
                  <span
                    style={{
                      display: 'inline-block',
                      maxWidth: '100%',
                      overflow: 'hidden',
                      textOverflow: 'ellipsis',
                      whiteSpace: 'nowrap',
                      fontFamily:
                        'ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace',
                      fontSize: 12.5,
                      lineHeight: '20px',
                      padding: '2px 8px',
                      borderRadius: 6,
                      background: 'var(--ant-color-fill-quaternary)',
                      border: '1px solid var(--ant-color-border-secondary)',
                      color: 'var(--ant-color-text-secondary)',
                    }}
                  >
                    {url}
                  </span>
                </Tooltip>
                <Typography.Text
                  copyable={{ text: url, tooltips: ['复制接口地址', '已复制'] }}
                  style={{ flexShrink: 0, fontSize: 13 }}
                />
              </Flex>
            ),
          },
          {
            title: '协议与模型',
            width: 215,
            render: (_, { item }) => {
              if (item.kind === 'wanbang') {
                return (
                  <Typography.Text
                    type="secondary"
                    ellipsis={{ tooltip: true }}
                    style={{ maxWidth: 195, fontSize: 13 }}
                  >
                    淘宝、京东商品接口
                  </Typography.Text>
                );
              }
              if (item.kind === 'sitePreset' || item.kind === 'relayPreset') {
                return (
                  <Typography.Text
                    type="secondary"
                    ellipsis={{ tooltip: true }}
                    style={{ maxWidth: 195, fontSize: 13 }}
                  >
                    {item.preset.subtitle}
                  </Typography.Text>
                );
              }
              if (item.kind === 'relay') {
                const enabledBindings = (item.channel.bindings || []).filter(
                  (b) => b.enabled,
                );
                const weightVal =
                  item.channel.priority || item.channel.weight || 100;
                return (
                  <Space orientation="vertical" size={1}>
                    <Typography.Text style={{ fontSize: 13, fontWeight: 500 }}>
                      {protocols[item.channel.protocol] ||
                        item.channel.protocol}
                    </Typography.Text>
                    <Tooltip
                      title={enabledBindings
                        .map((b) => b.upstreamModelId)
                        .join('、')}
                    >
                      <Typography.Text
                        type="secondary"
                        style={{ fontSize: 12 }}
                      >
                        {enabledBindings.length} 个指定模型 · 权重 {weightVal}
                      </Typography.Text>
                    </Tooltip>
                  </Space>
                );
              }
              const site = item.site;
              return (
                <Space orientation="vertical" size={1}>
                  <Typography.Text style={{ fontSize: 13, fontWeight: 500 }}>
                    {protocols[site.protocolMode] || site.protocolMode}
                  </Typography.Text>
                  <Tooltip
                    title={[
                      ...(site.supportedModels || []),
                      ...Object.entries(site.modelMapping || {}).map(
                        ([from, to]) => `${from} → ${to}`,
                      ),
                    ].join('、')}
                  >
                    <Typography.Text type="secondary" style={{ fontSize: 12 }}>
                      {site.allowAnyModel
                        ? '模型通配'
                        : `${site.supportedModels?.length || 0} 个指定模型`}{' '}
                      · 权重 {site.priority}
                    </Typography.Text>
                  </Tooltip>
                </Space>
              );
            },
          },
          {
            title: '接入状态',
            width: 195,
            render: (_, row) => {
              const { item } = row;
              const relayMaskedKey =
                item.kind === 'relay' ? item.channel.maskedKeys?.[0] : '';
              const keyInfo =
                item.kind === 'site'
                  ? item.site.apiKeyMasked ||
                    (item.site.protocolMode === 'minimax_h3'
                      ? '可选密钥 / 免鉴权'
                      : '')
                  : item.kind === 'relay' && item.channel.keyCount
                    ? relayMaskedKey
                      ? item.channel.keyCount > 1
                        ? `${relayMaskedKey} (+${item.channel.keyCount - 1})`
                        : relayMaskedKey
                      : `${item.channel.keyCount} 把密钥`
                    : '';
              const isMaskedKey =
                (item.kind === 'site' && Boolean(item.site.apiKeyMasked)) ||
                (item.kind === 'relay' && Boolean(relayMaskedKey));
              const relayChannel =
                item.kind === 'relay' ? item.channel : undefined;
              const cleanBalanceNote = relayChannel?.balanceSyncNote
                ?.replace(/^\[INFO\]\s*/i, '')
                .trim();
              const hasPointsNote = Boolean(cleanBalanceNote?.includes('积分'));
              const fallbackBalanceText =
                !hasPointsNote &&
                relayChannel?.balanceSyncAt &&
                typeof relayChannel.balanceCnyCents === 'number'
                  ? `余额 ¥${(relayChannel.balanceCnyCents / 100).toFixed(2)}`
                  : '';
              const balanceText = hasPointsNote
                ? cleanBalanceNote
                : fallbackBalanceText;
              const balanceTooltip = [
                typeof relayChannel?.balanceCnyCents === 'number' &&
                hasPointsNote
                  ? `折合约 ¥${(relayChannel.balanceCnyCents / 100).toFixed(2)}（¥1 = 10 积分）`
                  : '',
                relayChannel?.balanceSyncAt
                  ? `同步于 ${dayjs(relayChannel.balanceSyncAt).format('MM-DD HH:mm')}`
                  : '',
              ]
                .filter(Boolean)
                .join(' · ');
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
                    style={{ margin: 0, width: 'fit-content' }}
                  >
                    {row.state}
                  </Tag>
                  {keyInfo && (
                    <Space size={6} align="center">
                      <Typography.Text
                        type="secondary"
                        style={{
                          fontSize: 12,
                          fontFamily: isMaskedKey
                            ? 'ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace'
                            : undefined,
                          whiteSpace: 'nowrap',
                        }}
                      >
                        {keyInfo}
                      </Typography.Text>
                      {relayChannel && relayChannel.keyCount > 0 && (
                        <Button
                          type="link"
                          size="small"
                          style={{ padding: 0, height: 'auto', fontSize: 12 }}
                          loading={syncingBalanceId === relayChannel.id}
                          onClick={() => void syncRelayBalance(relayChannel)}
                        >
                          {balanceText ? '刷新余额' : '查余额'}
                        </Button>
                      )}
                    </Space>
                  )}
                  {balanceText && (
                    <Tooltip title={balanceTooltip || undefined}>
                      <Typography.Text
                        style={{
                          fontSize: 12,
                          color: '#1677ff',
                          whiteSpace: 'nowrap',
                        }}
                      >
                        {balanceText}
                      </Typography.Text>
                    </Tooltip>
                  )}
                  {item.kind === 'relay' && item.channel.hasSystemToken && (
                    <Typography.Text type="secondary" style={{ fontSize: 12 }}>
                      含系统令牌
                    </Typography.Text>
                  )}
                </Space>
              );
            },
          },
          {
            title: '上次探测',
            width: 100,
            render: (_, { item }) => {
              if (item.kind === 'relay') {
                const probe = relayProbeSummary(item.channel);
                if (!probe.status) {
                  return (
                    <Typography.Text type="secondary">待探测</Typography.Text>
                  );
                }
                return (
                  <Tooltip
                    title={[
                      probe.lastProbeAt
                        ? dayjs(probe.lastProbeAt).format('YYYY-MM-DD HH:mm')
                        : '',
                      probe.message,
                    ]
                      .filter(Boolean)
                      .join(' · ')}
                  >
                    <Tag
                      style={{ margin: 0 }}
                      color={
                        probe.status === 'ok'
                          ? 'success'
                          : probe.status === 'warn'
                            ? 'warning'
                            : 'error'
                      }
                    >
                      {probe.status === 'ok'
                        ? '正常'
                        : probe.status === 'warn'
                          ? '告警'
                          : '异常'}
                    </Tag>
                  </Tooltip>
                );
              }
              if (item.kind !== 'site') {
                return <Typography.Text type="secondary">—</Typography.Text>;
              }
              const site = item.site;
              if (!site.lastCheckStatus) {
                return (
                  <Typography.Text type="secondary">待探测</Typography.Text>
                );
              }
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
                    style={{ margin: 0 }}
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
            width: 216,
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
                    onClick={() => setRelayModal({ preset: item.preset })}
                  >
                    接入
                  </Button>
                );
              if (item.kind === 'relay') {
                const preset = RELAY_PRESETS.find((p) =>
                  matchesProviderHost(item.channel.baseUrl, p),
                );
                const keyOptional = isSelfHostedChannel(
                  item.channel.baseUrl,
                  item.channel.protocol,
                );
                return (
                  <Space size={6} align="center" wrap>
                    <Switch
                      size="small"
                      checked={item.channel.status !== 'disabled'}
                      loading={changingRelayId === item.channel.id}
                      aria-label={`启用${item.channel.name}`}
                      onChange={async (checked) => {
                        setChangingRelayId(item.channel.id);
                        try {
                          const {
                            name,
                            protocol,
                            billingCurrency,
                            quotaPerUsd,
                            customFxRate,
                            costFactor,
                            balanceQueryMode,
                            upstreamUserId,
                            priority,
                            weight,
                            baseUrl,
                          } = item.channel;
                          await requestCreatorAdminJson(
                            `/api/admin/channels/${encodeURIComponent(item.channel.id)}`,
                            {
                              method: 'PUT',
                              body: JSON.stringify({
                                name,
                                protocol,
                                billingCurrency,
                                quotaPerUsd,
                                customFxRate,
                                costFactor,
                                balanceQueryMode,
                                upstreamUserId,
                                priority,
                                weight,
                                baseUrl,
                                apiKeys: [],
                                status: checked ? 'enabled' : 'disabled',
                              }),
                            },
                          );
                          refreshRelay();
                          message.success(
                            checked ? '渠道已启用' : '渠道已停用',
                          );
                        } catch (err) {
                          message.error(
                            err instanceof Error ? err.message : '切换失败',
                          );
                        } finally {
                          setChangingRelayId(undefined);
                        }
                      }}
                    />
                    <Button
                      size="small"
                      disabled={!item.channel.keyCount && !keyOptional}
                      loading={probingRelayId === item.channel.id}
                      onClick={() => void probeRelayChannel(item.channel)}
                    >
                      探测
                    </Button>
                    <Button
                      size="small"
                      onClick={() =>
                        setRelayModal({ channel: item.channel, preset })
                      }
                    >
                      编辑
                    </Button>
                    <Popconfirm
                      title={`删除渠道「${item.channel.name}」？`}
                      onConfirm={() => removeRelayChannel(item.channel)}
                    >
                      <Button
                        size="small"
                        danger
                        icon={<DeleteOutlined />}
                        aria-label={`删除${item.channel.name}`}
                      />
                    </Popconfirm>
                  </Space>
                );
              }
              const site = item.site;
              return (
                <Space size={6} align="center" wrap>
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
      {relayModal && (
        <RelayChannelEditor
          key={
            relayModal.channel
              ? `relay-${relayModal.channel.id}`
              : `relay-preset-${relayModal.preset?.key || 'new'}`
          }
          channel={relayModal.channel}
          preset={relayModal.preset}
          close={() => setRelayModal(undefined)}
          refresh={refreshRelay}
        />
      )}
      {wanbang.editor}
    </Flex>
  );
}
