import { describe, expect, it } from 'vitest';
import nvidiaLogo from '../../../../creator/src/client/assets/provider-logos/nvidia.svg';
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
    expect(
      channelBrandImage('英伟达自建', 'http://127.0.0.1:6006', 'minimax_h3'),
    ).toBe(nvidiaLogo);
    expect(channelBrandImage('英伟达自建', 'http://127.0.0.1:6007')).toBe(
      nvidiaLogo,
    );
    expect(
      channelBrandImage(
        'MiniMax-H3 自建推理',
        'http://127.0.0.1:6006',
        'minimax_h3',
      ),
    ).toBe(nvidiaLogo);
    expect(
      channelBrandImage(
        '自定义显卡节点',
        'http://127.0.0.1:8000',
        'minimax_h3',
      ),
    ).toBe(nvidiaLogo);
    expect(
      channelBrandImage(
        'AutoDL 推理',
        'https://u12345.westx.seetacloud.com:8443',
      ),
    ).toBe(nvidiaLogo);
    expect(
      channelBrandImage('MiniMax', 'https://api.minimaxi.com', 'minimax_cn'),
    ).toContain('minimax.svg');
    expect(
      channelBrandImage('Anthropic', 'https://api.anthropic.com'),
    ).toContain('claude.svg');
    expect(
      channelBrandImage(
        'Google Gemini',
        'https://generativelanguage.googleapis.com',
      ),
    ).toContain('gemini.svg');
    expect(channelBrandImage('xAI', 'https://api.x.ai')).toContain('grok.svg');
    expect(channelBrandImage('生数 Vidu', 'https://api.vidu.cn')).toContain(
      'vidu.svg',
    );
    expect(
      channelBrandImage('智谱 AI', 'https://open.bigmodel.cn/api/paas/v4'),
    ).toContain('zhipu.svg');
    expect(
      channelBrandImage('月之暗面 Kimi', 'https://api.moonshot.cn'),
    ).toContain('kimi.svg');
    expect(
      channelBrandImage('Meta AI', 'https://api.llama.com/compat/v1'),
    ).toContain('meta.svg');
  });

  it('自定义网关的兼容协议、路径不会改变服务商品牌', () => {
    expect(
      channelBrandImage('自建网关', 'http://localhost:8000/v1', 'openai_relay'),
    ).toBeUndefined();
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
