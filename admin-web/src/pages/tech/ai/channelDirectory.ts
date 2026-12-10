import type { AiProviderSite } from '@/services/manage/types';
import { OFFICIAL_MODEL_HOSTS } from '../../../../../creator/src/shared/domain/models/officialModelHosts';
import {
  AI_CHANNEL_PRESETS,
  type AiChannelPreset,
  matchesProviderHost,
  providerHostname,
} from './channelPresets';
import type { RelayChannel } from './RelayChannelEditor';

export type RelayModel = { id: string; modality: 'image' | 'video' };
export type RelayPreset = {
  key: string;
  name: string;
  baseUrl: string;
  alternateHosts?: string[];
  subtitle: string;
  protocol: string;
  models: RelayModel[];
};

export const RELAY_PRESETS: readonly RelayPreset[] = [
  {
    key: 'fal',
    name: 'fal.ai',
    baseUrl: 'https://queue.fal.run',
    alternateHosts: ['fal.run', 'fal.ai'],
    protocol: 'fal',
    subtitle: 'Fal 生成队列',
    models: [
      { id: 'minimax-h3-image', modality: 'image' },
      { id: 'gemini-omni-1.2-flash', modality: 'video' },
    ],
  },
  {
    key: 'qianwen',
    name: '千问创作',
    baseUrl: 'https://open-api-create.qianwen.com',
    alternateHosts: [
      'maas.qianwenaiapi.com',
      'token-plan.maas.qianwenaiapi.com',
      'dashscope.aliyuncs.com',
    ],
    protocol: 'dashscope',
    subtitle: '千问图像与视频生成',
    models: [
      { id: 'qwen-image-3.0-pro', modality: 'image' },
      { id: 'qwen-image-3.0', modality: 'image' },
      { id: 'wan3.0-video', modality: 'video' },
      { id: 'wan3.0-video-prime', modality: 'video' },
    ],
  },
  {
    key: 'moark',
    name: '模力方舟',
    baseUrl: 'https://api.moark.com',
    protocol: 'openai',
    subtitle: 'Gitee AI 图像与视频',
    models: [
      { id: 'minimax-h3-image', modality: 'image' },
      { id: 'MiniMax-H3', modality: 'video' },
    ],
  },
  {
    key: 'metaso',
    name: '秘塔海螺 H3',
    baseUrl: 'https://metaso.cn',
    protocol: 'openai',
    subtitle: '秘塔 H3 图像与视频',
    models: [
      { id: 'minimax-h3-image', modality: 'image' },
      { id: 'MiniMax-H3', modality: 'video' },
    ],
  },
];

export type DirectoryItem =
  | { kind: 'site'; site: AiProviderSite }
  | { kind: 'relay'; channel: RelayChannel }
  | { kind: 'sitePreset'; preset: AiChannelPreset }
  | { kind: 'relayPreset'; preset: RelayPreset }
  | { kind: 'wanbang' };

export const CHANNEL_CATEGORIES = [
  '模型网关',
  '官方网关',
  '自部署',
  '商品采集',
] as const;
type ChannelCategory = (typeof CHANNEL_CATEGORIES)[number];

const SELF_HOSTED_PROTOCOLS = new Set([
  'minimax_h3',
  'minimax-h3-selfhost',
  'nvidia_selfhost',
  'nvidia-selfhost',
  'ollama',
  'vllm',
]);

const SELF_HOSTED_DOMAINS = [
  'seetacloud.com',
  'autodl.com',
  'autodl.pro',
  'gpuhub.com',
  'featurize.cn',
];

function isIpv4Literal(host: string): boolean {
  const parts = host.split('.');
  if (parts.length !== 4) return false;
  return parts.every((part) => {
    if (!/^\d{1,3}$/.test(part)) return false;
    const num = Number(part);
    return num >= 0 && num <= 255;
  });
}

export function isSelfHostedChannel(
  baseUrl: string,
  protocolMode = '',
): boolean {
  if (SELF_HOSTED_PROTOCOLS.has(protocolMode.trim().toLowerCase())) {
    return true;
  }
  const host = providerHostname(baseUrl);
  if (!host) return false;
  if (
    host === 'localhost' ||
    host.endsWith('.localhost') ||
    host.endsWith('.local') ||
    host.endsWith('.lan') ||
    host.endsWith('.internal')
  ) {
    return true;
  }
  if ((host.startsWith('[') && host.endsWith(']')) || isIpv4Literal(host)) {
    return true;
  }
  return SELF_HOSTED_DOMAINS.some(
    (domain) => host === domain || host.endsWith(`.${domain}`),
  );
}

function modelGatewayCategory(
  baseUrl: string,
  protocolMode = '',
): ChannelCategory {
  const host = providerHostname(baseUrl);
  if (OFFICIAL_MODEL_HOSTS.has(host)) return '官方网关';
  if (isSelfHostedChannel(baseUrl, protocolMode)) return '自部署';
  return '模型网关';
}

export type DirectoryRow = {
  key: string;
  name: string;
  baseUrl: string;
  category: ChannelCategory;
  state: string;
  item: DirectoryItem;
};

/** 接入状态展示优先级：已启用/已配置统一置顶，未配置与可接入靠后 */
const CHANNEL_STATE_RANK: Record<string, number> = {
  已启用: 0,
  本机已配置: 1,
  待验模型: 2,
  待绑模型: 3,
  待配密钥: 4,
  已停用: 5,
  本机未配置: 6,
  可接入: 7,
};

function matchesConfiguredPreset(
  channel: AiProviderSite | RelayChannel,
  preset: {
    key: string;
    name: string;
    baseUrl: string;
    alternateHosts?: string[];
  },
): boolean {
  if (matchesProviderHost(channel.baseUrl, preset)) return true;
  if (preset.key !== 'minimax_h3') return false;
  const proto = (
    'protocolMode' in channel ? channel.protocolMode : channel.protocol
  )
    ?.trim()
    .toLowerCase();
  if (
    proto === 'minimax_h3' ||
    proto === 'minimax-h3-selfhost' ||
    proto === 'nvidia_selfhost' ||
    proto === 'nvidia-selfhost'
  )
    return true;
  try {
    const parsed = new URL(channel.baseUrl.trim());
    const host = parsed.hostname.toLowerCase();
    if (
      ['6006', '16006', '6007', '16007'].includes(parsed.port) &&
      (host === '127.0.0.1' || host === 'localhost' || host === '::1')
    ) {
      return true;
    }
  } catch {
    // 忽略非法 URL，继续按名称兜底
  }
  const normalizedName = channel.name.trim().replace(/\s+/g, '').toLowerCase();
  return (
    normalizedName === '英伟达自建' || normalizedName === 'minimax-h3自建推理'
  );
}

export type RelayProbeSummary = {
  status: 'ok' | 'warn' | 'error' | null;
  lastProbeAt: string;
  message: string;
  enabledCount: number;
  passedCount: number;
  failedCount: number;
};

/** 汇总中转渠道启用绑定的探测结果，与站点渠道上次探测状态保持一致 */
export function relayProbeSummary(channel: RelayChannel): RelayProbeSummary {
  const enabledBindings = (channel.bindings || []).filter((b) => b.enabled);
  const enabledCount = enabledBindings.length;
  if (enabledCount === 0) {
    return {
      status: null,
      lastProbeAt: '',
      message: '',
      enabledCount: 0,
      passedCount: 0,
      failedCount: 0,
    };
  }
  const passedCount = enabledBindings.filter((b) =>
    ['passed', 'bypassed'].includes(b.verifiedStatus),
  ).length;
  const failedBindings = enabledBindings.filter(
    (b) => b.verifiedStatus === 'failed',
  );
  const failedCount = failedBindings.length;
  const unverifiedCount = enabledCount - passedCount - failedCount;
  const lastProbeAt =
    enabledBindings
      .map((b) => b.lastProbeAt || '')
      .filter(Boolean)
      .sort()
      .slice(-1)[0] || '';
  const firstError = failedBindings
    .map((b) => b.lastProbeError?.trim())
    .filter(Boolean)[0];

  if (passedCount === 0 && failedCount === 0) {
    return {
      status: null,
      lastProbeAt,
      message: '',
      enabledCount,
      passedCount,
      failedCount,
    };
  }
  if (passedCount === enabledCount) {
    return {
      status: 'ok',
      lastProbeAt,
      message: `已通过 ${passedCount}/${enabledCount} 个模型校验`,
      enabledCount,
      passedCount,
      failedCount,
    };
  }
  if (failedCount === enabledCount) {
    return {
      status: 'error',
      lastProbeAt,
      message: firstError || `${failedCount}/${enabledCount} 个模型校验失败`,
      enabledCount,
      passedCount,
      failedCount,
    };
  }
  const detailParts = [`通过 ${passedCount}/${enabledCount} 个模型`];
  if (failedCount > 0) {
    detailParts.push(firstError || `${failedCount} 个失败`);
  } else if (unverifiedCount > 0) {
    detailParts.push(`${unverifiedCount} 个待校验`);
  }
  return {
    status: 'warn',
    lastProbeAt,
    message: detailParts.join(' · '),
    enabledCount,
    passedCount,
    failedCount,
  };
}

export function channelDirectory(
  sites: AiProviderSite[],
  channels: RelayChannel[],
  wanbangConfigured: boolean,
  sitesKnown: boolean,
  channelsKnown: boolean,
): DirectoryRow[] {
  const rows: DirectoryRow[] = [];
  const seenSiteIds = new Set<number>();
  const uniqueSites = sites.filter((site) => {
    if (site.scopeType === 'project') return false;
    if (seenSiteIds.has(site.id)) return false;
    seenSiteIds.add(site.id);
    return true;
  });
  const native = channels.filter(
    (channel) => !channel.id.startsWith('ent_site_'),
  );
  for (const site of uniqueSites) {
    const keyOptional = isSelfHostedChannel(site.baseUrl, site.protocolMode);
    rows.push({
      key: `site:${site.id}`,
      name: site.name,
      baseUrl: site.baseUrl,
      category: modelGatewayCategory(site.baseUrl, site.protocolMode),
      state:
        !site.hasApiKey && !keyOptional
          ? '待配密钥'
          : site.enabled
            ? '已启用'
            : '已停用',
      item: { kind: 'site', site },
    });
  }
  for (const channel of native) {
    const bound = channel.bindings || [];
    const active = bound.some(
      (model) =>
        model.enabled && ['passed', 'bypassed'].includes(model.verifiedStatus),
    );
    const keyOptional = isSelfHostedChannel(channel.baseUrl, channel.protocol);
    const state =
      !channel.keyCount && !keyOptional
        ? '待配密钥'
        : channel.status !== 'enabled'
          ? '已停用'
          : !bound.some((model) => model.enabled)
            ? '待绑模型'
            : !active
              ? '待验模型'
              : '已启用';
    rows.push({
      key: `relay:${channel.id}`,
      name: channel.name,
      baseUrl: channel.baseUrl,
      category: modelGatewayCategory(channel.baseUrl, channel.protocol),
      state,
      item: { kind: 'relay', channel },
    });
  }
  rows.push({
    key: 'wanbang',
    name: '万邦电商（OneBound）',
    baseUrl: 'https://api-gw.onebound.cn',
    category: '商品采集',
    state: wanbangConfigured ? '本机已配置' : '本机未配置',
    item: { kind: 'wanbang' },
  });
  if (sitesKnown && channelsKnown) {
    const configured = [...uniqueSites, ...native];
    for (const preset of AI_CHANNEL_PRESETS) {
      if (
        configured.some((channel) => matchesConfiguredPreset(channel, preset))
      )
        continue;
      rows.push({
        key: `preset:${preset.key}`,
        name: preset.name,
        baseUrl: preset.baseUrl,
        category: modelGatewayCategory(preset.baseUrl, preset.protocolMode),
        state: '可接入',
        item: { kind: 'sitePreset', preset },
      });
    }
    for (const preset of RELAY_PRESETS) {
      if (
        configured.some((channel) => matchesConfiguredPreset(channel, preset))
      )
        continue;
      rows.push({
        key: `relay-preset:${preset.key}`,
        name: preset.name,
        baseUrl: preset.baseUrl,
        category: modelGatewayCategory(preset.baseUrl, preset.protocol),
        state: '可接入',
        item: { kind: 'relayPreset', preset },
      });
    }
  }
  return rows.sort((a, b) => {
    const rankA = CHANNEL_STATE_RANK[a.state] ?? 99;
    const rankB = CHANNEL_STATE_RANK[b.state] ?? 99;
    return rankA - rankB;
  });
}
