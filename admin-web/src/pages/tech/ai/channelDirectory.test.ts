import { describe, expect, it } from 'vitest';
import type { AiProviderSite } from '@/services/manage/types';
import type { RelayChannel } from './RelayChannelEditor';
import { channelDirectory } from './channelDirectory';

function site(
  id: number,
  name: string,
  baseUrl: string,
  hasApiKey = false,
  enabled = true,
): AiProviderSite {
  return { id, name, baseUrl, hasApiKey, enabled } as AiProviderSite;
}
function relay(
  id: string,
  baseUrl: string,
  verifiedStatus?: string,
): RelayChannel {
  return {
    id,
    name: id,
    baseUrl,
    protocol: 'openai',
    status: 'enabled',
    keyCount: 1,
    bindings: verifiedStatus
      ? [
          {
            id: 'model',
            canonicalModelId: 'test',
            upstreamModelId: 'test',
            enabled: true,
            verifiedStatus,
          },
        ]
      : [],
  } as RelayChannel;
}

describe('渠道目录', () => {
  it('按实际域名判定渠道类型，兼容自定义名称、地区端点和不同接入方式', () => {
    const rows = channelDirectory(
      [
        site(1, '自定义名称', 'https://API.OPENAI.COM./v1'),
        site(2, 'OpenAI 官方', 'https://api.openai.com.example.test/v1'),
        site(3, 'OpenAI', 'https://example.test/openai/v1'),
        site(
          4,
          '百炼海外',
          'https://dashscope-intl.aliyuncs.com/compatible-mode/v1',
        ),
      ],
      [
        relay('千问直连', 'https://maas.qianwenaiapi.com'),
        relay('MiniMax 中转', 'https://metaso.cn'),
        relay('自建网关', 'http://localhost:8000/v1'),
      ],
      false,
      true,
      false,
    );
    expect(
      Object.fromEntries(rows.map((row) => [row.key, row.category])),
    ).toEqual({
      'site:1': '官方网关',
      'site:2': '模型网关',
      'site:3': '模型网关',
      'site:4': '官方网关',
      'relay:千问直连': '官方网关',
      'relay:MiniMax 中转': '模型网关',
      'relay:自建网关': '模型网关',
      wanbang: '商品采集',
    });
  });

  it('按真实域名排除预设和镜像，保留同供应商独立渠道', () => {
    const siteA = site(1, '主线路', 'https://ai.comfly.org/v1');
    const siteB = site(
      2,
      '自定义 OpenAI 代理',
      'https://api.openai.com.example.test',
    );
    const channels = [
      relay('ent_site_1', siteA.baseUrl),
      relay('独立凭据', siteA.baseUrl),
    ];
    const rows = channelDirectory([siteA, siteB], channels, false, true, true);
    expect(rows.find((row) => row.key === 'site:1')?.state).toBe('待配密钥');
    expect(rows.find((row) => row.key === 'relay:独立凭据')?.state).toBe(
      '待绑模型',
    );
    expect(
      rows.some(
        (row) => row.key === 'relay:ent_site_1' || row.key === 'preset:comfly',
      ),
    ).toBe(false);
    expect(rows.find((row) => row.key === 'preset:openai')?.state).toBe(
      '可接入',
    );
  });
  it('分开处理千问、阿里云百炼、未验证绑定和本机凭据', () => {
    const channels = [
      relay('千问', 'https://maas.qianwenaiapi.com', 'unverified'),
      relay('已验', 'https://api.moark.com', 'passed'),
    ];
    const rows = channelDirectory([], channels, true, true, true);
    expect(rows.find((row) => row.key === 'relay:千问')?.state).toBe(
      '待验模型',
    );
    expect(rows.find((row) => row.key === 'relay:已验')?.state).toBe('已启用');
    expect(rows.some((row) => row.key === 'relay-preset:qianwen')).toBe(false);
    expect(rows.find((row) => row.key === 'preset:dashscope')?.state).toBe(
      '可接入',
    );
    expect(rows.find((row) => row.key === 'wanbang')?.state).toBe('本机已配置');
    expect(
      channelDirectory([], [], false, true, false).map((row) => row.key),
    ).toEqual(['wanbang']);
  });
});
