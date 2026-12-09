import { describe, expect, it } from 'vitest';
import {
  formatBillingUser,
  formatPointsValue,
  resolveBillingChannel,
  resolveEndpointSource,
  resolveModalityLabel,
  summarizeBillingError,
} from './billingLogHelpers';

describe('billingLogHelpers', () => {
  it('清洗内部伪邮箱后缀并识别专属卡密备注', () => {
    expect(
      formatBillingUser({
        userEmail: '金卓@internal.beike',
      }),
    ).toEqual({
      displayName: '金卓',
      tooltip: '金卓@internal.beike',
      keyBadge: '',
    });

    expect(
      formatBillingUser({
        userEmail: 'emp_12@internal.beike',
        keyPrefix: 'ent_12',
      }),
    ).toEqual({
      displayName: '员工 #12',
      tooltip: 'emp_12@internal.beike',
      keyBadge: '',
    });

    expect(
      formatBillingUser({
        userEmail: 'mapp@internal.beike',
        userNickname: '马培培',
        keyPrefix: 'bk_live_abc',
        keyNote: '京东批产卡密',
      }),
    ).toEqual({
      displayName: '马培培',
      tooltip: '马培培 (mapp@internal.beike)',
      keyBadge: '京东批产卡密',
    });
  });

  it('剥离平台共享前缀并在渠道缺失时从报错中兜底识别', () => {
    expect(
      resolveBillingChannel({
        channelName: '[平台共享] 英伟达自建',
      }),
    ).toEqual({
      displayName: '英伟达自建',
      isPlatformShared: true,
      inferredFromError: false,
    });

    expect(
      resolveBillingChannel({
        channelName: '',
        errorMessage:
          '[Comfly] The origin web server did not return a complete response within the 120-second Proxy Read Timeout window.',
      }),
    ).toEqual({
      displayName: 'Comfly',
      isPlatformShared: false,
      inferredFromError: true,
    });
  });

  it('将冗长上游超时与网络异常提炼为单行可读摘要', () => {
    const cf524 = summarizeBillingError(
      '[Comfly] The origin web server did not return a complete response within the 120-second Proxy Read Timeout window. The...',
      'Comfly',
    );
    expect(cf524.summary).toBe('上游网关响应超时 (120s)');
    expect(cf524.fullText).toContain('Proxy Read Timeout');

    const imgTimeout = summarizeBillingError(
      '拉取自建图片失败: context deadline exceeded',
    );
    expect(imgTimeout.summary).toBe('拉取自建图片超时');

    const ssrf = summarizeBillingError(
      '拉取自建图片失败: 自建外部图片禁止访问内网或保留地址',
    );
    expect(ssrf.summary).toBe('自建图片地址受限（内网/保留地址）');

    const rateLimit = summarizeBillingError(
      '[OpenRouter] HTTP 429 Too Many Requests',
      'OpenRouter',
    );
    expect(rateLimit.summary).toBe('上游限流或并发超限 (429)');
  });

  it('正确解析来源、模态与积分格式', () => {
    expect(resolveEndpointSource('/jd_graphic/v1/generate').label).toBe(
      '京东图文',
    );
    expect(resolveEndpointSource('/api/assistant/turn/start').key).toBe(
      'creator',
    );
    expect(resolveModalityLabel('image')).toBe('图像');
    expect(resolveModalityLabel('multimodal')).toBe('对话');
    expect(formatPointsValue(0)).toBe('0');
    expect(formatPointsValue(0.24)).toBe('0.24');
  });
});
