import { OFFICIAL_MODEL_HOSTS } from '../../../../../creator/src/shared/domain/models/officialModelHosts';
import type { AiProviderSite } from '@/services/manage/types';
import {
  AI_CHANNEL_PRESETS,
  type AiChannelPreset,
  matchesProviderHost,
  providerHostname,
} from './channelPresets';
import type { RelayChannel } from './RelayChannelEditor';

export type RelayModel = { id: string; modality: 'image' | 'video' };
type RelayPreset = {
  key: string;
  name: string;
  baseUrl: string;
  subtitle: string;
  protocol: string;
  models: RelayModel[];
};

export const RELAY_PRESETS: readonly RelayPreset[] = [
  {
    key: 'fal',
    name: 'fal.ai',
    baseUrl: 'https://queue.fal.run',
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
    baseUrl: 'https://maas.qianwenaiapi.com',
    protocol: 'dashscope',
    subtitle: '千问原生生图',
    models: [
      { id: 'qwen-image-3.0-pro', modality: 'image' },
      { id: 'qwen-image-3.0', modality: 'image' },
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

export const CHANNEL_CATEGORIES = ['模型网关', '官方网关', '商品采集'] as const;
type ChannelCategory = (typeof CHANNEL_CATEGORIES)[number];

function modelGatewayCategory(baseUrl: string): ChannelCategory {
  return OFFICIAL_MODEL_HOSTS.has(providerHostname(baseUrl))
    ? '官方网关'
    : '模型网关';
}

export type DirectoryRow = {
  key: string;
  name: string;
  baseUrl: string;
  category: ChannelCategory;
  state: string;
  item: DirectoryItem;
};

export function channelDirectory(
  sites: AiProviderSite[],
  channels: RelayChannel[],
  wanbangConfigured: boolean,
  sitesKnown: boolean,
  channelsKnown: boolean,
): DirectoryRow[] {
  const rows: DirectoryRow[] = [];
  const native = channels.filter(
    (channel) => !channel.id.startsWith('ent_site_'),
  );
  for (const site of sites) {
    const keyOptional = site.protocolMode === 'minimax_h3';
    rows.push({
      key: `site:${site.id}`,
      name: site.name,
      baseUrl: site.baseUrl,
      category: modelGatewayCategory(site.baseUrl),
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
    const state = !channel.keyCount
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
      category: modelGatewayCategory(channel.baseUrl),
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
    const configured = [...sites, ...native];
    for (const preset of AI_CHANNEL_PRESETS) {
      if (
        configured.some((channel) =>
          matchesProviderHost(channel.baseUrl, preset),
        )
      )
        continue;
      rows.push({
        key: `preset:${preset.key}`,
        name: preset.name,
        baseUrl: preset.baseUrl,
        category: modelGatewayCategory(preset.baseUrl),
        state: '可接入',
        item: { kind: 'sitePreset', preset },
      });
    }
    for (const preset of RELAY_PRESETS) {
      if (
        configured.some((channel) =>
          matchesProviderHost(channel.baseUrl, preset),
        )
      )
        continue;
      rows.push({
        key: `relay-preset:${preset.key}`,
        name: preset.name,
        baseUrl: preset.baseUrl,
        category: modelGatewayCategory(preset.baseUrl),
        state: '可接入',
        item: { kind: 'relayPreset', preset },
      });
    }
  }
  return rows;
}
