import { describe, expect, it } from 'vitest';
import { channelBrandImage } from './channelBrand';

describe('渠道服务商标志', () => {
  it('根据实际主机识别容易混淆的服务商', () => {
    expect(channelBrandImage('模力方舟', 'https://api.moark.com')).toContain(
      'moark.png',
    );
    expect(
      channelBrandImage('模力方舟', 'https://ark.cn-beijing.volces.com/api/v3'),
    ).toContain('volcengine.png');
    expect(
      channelBrandImage('千问', 'https://maas.qianwenaiapi.com'),
    ).toContain('qwen.svg');
    expect(
      channelBrandImage('百炼', 'https://dashscope.aliyuncs.com'),
    ).toContain('bailian.png');
    expect(channelBrandImage('H3', 'https://metaso.cn')).toContain(
      'metaso.png',
    );
    expect(
      channelBrandImage('电商采集', 'https://api-gw.onebound.cn'),
    ).toContain('onebound.png');
  });

  it('自定义网关的兼容协议、路径不会改变服务商品牌', () => {
    expect(
      channelBrandImage(
        'OpenAI 兼容渠道',
        'https://custom.example/api.openai.com',
      ),
    ).toBeUndefined();
    expect(
      channelBrandImage('自定义渠道', 'https://api.openai.com.example'),
    ).toBeUndefined();
  });
});
