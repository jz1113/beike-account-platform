import { describe, expect, it } from 'vitest';
import type { AiProviderSite } from '@/services/manage/types';
import {
  CHANNEL_CATEGORIES,
  channelDirectory,
  isSelfHostedChannel,
} from './channelDirectory';
import type { RelayChannel } from './RelayChannelEditor';

function site(
  id: number,
  name: string,
  baseUrl: string,
  hasApiKey = false,
  enabled = true,
  protocolMode = 'auto',
): AiProviderSite {
  return {
    id,
    name,
    baseUrl,
    hasApiKey,
    enabled,
    protocolMode,
  } as AiProviderSite;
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
  it('按实际域名与协议判定渠道类型，兼容自定义名称、地区端点、自部署和不同接入方式', () => {
    expect(CHANNEL_CATEGORIES).toEqual([
      '模型网关',
      '官方网关',
      '自部署',
      '商品采集',
    ]);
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
        site(5, 'AutoDL 推理', 'https://u1315441.westd.seetacloud.com:8443'),
        site(
          6,
          'H3 隧道',
          'https://h3-gpu.example.test',
          false,
          true,
          'minimax_h3',
        ),
      ],
      [
        relay('千问直连', 'https://maas.qianwenaiapi.com'),
        relay('MiniMax 中转', 'https://metaso.cn'),
        relay('自建网关', 'http://localhost:8000/v1'),
        relay('内网推理', 'http://192.168.1.20:8000/v1'),
        relay('本地 IPv6', 'http://[::1]:11434/v1'),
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
      'site:5': '自部署',
      'site:6': '自部署',
      'relay:千问直连': '官方网关',
      'relay:MiniMax 中转': '模型网关',
      'relay:自建网关': '自部署',
      'relay:内网推理': '自部署',
      'relay:本地 IPv6': '自部署',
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
    expect(rows.find((row) => row.key === 'preset:minimax_h3')?.category).toBe(
      '自部署',
    );
  });

  it('已配置 AutoDL 或 minimax_h3 协议时不再重复显示预设，普通本地端口保留可接入', () => {
    const autodl = site(
      8,
      '英伟达自建',
      'https://u1315441.westd.seetacloud.com:8443',
      false,
      true,
      'minimax_h3',
    );
    const localQwen = site(
      10,
      '英伟达自建',
      'http://127.0.0.1:6007',
      false,
      true,
      'auto',
    );
    const customDomainH3 = site(
      9,
      '自建 H3 隧道',
      'https://gpu-tunnel.example.test',
      false,
      true,
      'minimax_h3',
    );
    const plainLocal = relay('普通本地网关', 'http://localhost:8000/v1');

    expect(
      channelDirectory([autodl], [], false, true, true).some(
        (row) => row.key === 'preset:minimax_h3',
      ),
    ).toBe(false);
    expect(
      channelDirectory([localQwen], [], false, true, true).some(
        (row) => row.key === 'preset:minimax_h3',
      ),
    ).toBe(false);
    expect(
      channelDirectory([customDomainH3], [], false, true, true).some(
        (row) => row.key === 'preset:minimax_h3',
      ),
    ).toBe(false);
    expect(
      channelDirectory([], [plainLocal], false, true, true).some(
        (row) => row.key === 'preset:minimax_h3',
      ),
    ).toBe(true);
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

  it('protocolMode=auto 的本地/自建推理渠道免密即判定为已启用，不误标待配密钥', () => {
    const localQwen = site(
      11,
      'Qwen 本地推理',
      'http://127.0.0.1:6007/v1',
      false,
      true,
      'auto',
    );
    const localH3 = site(
      12,
      'H3 本地隧道',
      'http://localhost:16006',
      false,
      true,
      'auto',
    );
    const autodlAuto = site(
      13,
      'AutoDL 双端口',
      'https://u1315441.westd.seetacloud.com:8443',
      false,
      false,
      'auto',
    );
    const cloudPaid = site(
      14,
      '未配密钥外部站',
      'https://api.example.com/v1',
      false,
      true,
      'auto',
    );

    expect(isSelfHostedChannel(localQwen.baseUrl, localQwen.protocolMode)).toBe(
      true,
    );
    expect(isSelfHostedChannel(cloudPaid.baseUrl, cloudPaid.protocolMode)).toBe(
      false,
    );

    const rows = channelDirectory(
      [localQwen, localH3, autodlAuto, cloudPaid],
      [],
      false,
      true,
      true,
    );
    expect(rows.find((row) => row.key === 'site:11')?.state).toBe('已启用');
    expect(rows.find((row) => row.key === 'site:12')?.state).toBe('已启用');
    expect(rows.find((row) => row.key === 'site:13')?.state).toBe('已停用');
    expect(rows.find((row) => row.key === 'site:14')?.state).toBe('待配密钥');
  });
});
