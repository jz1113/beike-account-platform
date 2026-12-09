import { ApiOutlined } from '@ant-design/icons';
import { theme } from 'antd';
import React from 'react';
import { channelBrandImage } from './channelBrand';

interface AiVendorMeta {
  key: string;
  label: string;
  vendorLogo: string;
  sortRank: number;
}

const AI_VENDOR_CATALOG: Record<string, AiVendorMeta> = {
  openai: {
    key: 'openai',
    label: 'OpenAI',
    vendorLogo: '/manage/model-logos/openai.svg',
    sortRank: 10,
  },
  anthropic: {
    key: 'anthropic',
    label: 'Anthropic',
    vendorLogo: '/manage/model-logos/claude.svg',
    sortRank: 20,
  },
  google: {
    key: 'google',
    label: 'Google',
    vendorLogo: '/manage/model-logos/google.svg',
    sortRank: 30,
  },
  deepseek: {
    key: 'deepseek',
    label: 'DeepSeek',
    vendorLogo: '/manage/model-logos/deepseek.svg',
    sortRank: 40,
  },
  bytedance: {
    key: 'bytedance',
    label: '字节跳动',
    vendorLogo: '/manage/model-logos/bytedance.svg',
    sortRank: 50,
  },
  sandai: {
    key: 'sandai',
    label: 'Sand AI',
    vendorLogo: '/manage/model-logos/sandai.svg',
    sortRank: 60,
  },
  alibaba: {
    key: 'alibaba',
    label: '阿里通义',
    vendorLogo: '/manage/model-logos/qwen.svg',
    sortRank: 70,
  },
  minimax: {
    key: 'minimax',
    label: 'MiniMax',
    vendorLogo: '/manage/model-logos/minimax.svg',
    sortRank: 80,
  },
  xai: {
    key: 'xai',
    label: 'xAI',
    vendorLogo: '/manage/model-logos/grok.svg',
    sortRank: 90,
  },
  kuaishou: {
    key: 'kuaishou',
    label: '快手可灵',
    vendorLogo: '/manage/model-logos/kling.svg',
    sortRank: 100,
  },
  vidu: {
    key: 'vidu',
    label: '生数 Vidu',
    vendorLogo: '/manage/model-logos/vidu.svg',
    sortRank: 110,
  },
  zhipu: {
    key: 'zhipu',
    label: '智谱 AI',
    vendorLogo: '/manage/model-logos/zhipu.svg',
    sortRank: 120,
  },
  moonshot: {
    key: 'moonshot',
    label: '月之暗面',
    vendorLogo: '/manage/model-logos/kimi.svg',
    sortRank: 130,
  },
  meta: {
    key: 'meta',
    label: 'Meta',
    vendorLogo: '/manage/model-logos/meta.svg',
    sortRank: 140,
  },
  flux: {
    key: 'flux',
    label: 'FLUX',
    vendorLogo: '/manage/model-logos/flux.svg',
    sortRank: 150,
  },
  openmoss: {
    key: 'openmoss',
    label: 'OpenMOSS',
    vendorLogo: '/manage/model-logos/openmoss.svg',
    sortRank: 155,
  },
  midjourney: {
    key: 'midjourney',
    label: 'Midjourney',
    vendorLogo: '/manage/model-logos/midjourney.svg',
    sortRank: 160,
  },
  hunyuan: {
    key: 'hunyuan',
    label: '腾讯混元',
    vendorLogo: '/manage/model-logos/hunyuan.svg',
    sortRank: 170,
  },
  baidu: {
    key: 'baidu',
    label: '百度文心',
    vendorLogo: '/manage/model-logos/baidu.svg',
    sortRank: 180,
  },
  other: {
    key: 'other',
    label: '其他厂商',
    vendorLogo: '/manage/model-logos/unknown.svg',
    sortRank: 999,
  },
};

export const AI_VENDOR_OPTIONS = Object.values(AI_VENDOR_CATALOG)
  .filter((v) => v.key !== 'other')
  .sort((a, b) => a.sortRank - b.sortRank);

function resolveModelSpecificLogo(
  modelId: string,
  vendorMeta: AiVendorMeta,
): string {
  const m = modelId.trim().toLowerCase();
  if (!m) return vendorMeta.vendorLogo;
  if (m.includes('sora')) return '/manage/model-logos/sora.svg';
  if (m.includes('gemini') || m.includes('veo') || m.includes('banana')) {
    return '/manage/model-logos/gemini.svg';
  }
  if (
    m.includes('seedream') ||
    m.includes('seedance') ||
    m.includes('doubao') ||
    m.includes('jimeng')
  ) {
    return '/manage/model-logos/jimeng.svg';
  }
  return vendorMeta.vendorLogo;
}

function matchVendorKey(raw: string): string | null {
  const s = raw.trim().toLowerCase();
  if (!s) return null;
  if (AI_VENDOR_CATALOG[s]) return s;
  if (s.includes('openai') || s.includes('gpt') || s.includes('sora')) {
    return 'openai';
  }
  if (s.includes('anthropic') || s.includes('claude')) {
    return 'anthropic';
  }
  if (
    s.includes('google') ||
    s.includes('gemini') ||
    s.includes('veo') ||
    s.includes('banana')
  ) {
    return 'google';
  }
  if (s.includes('deepseek')) {
    return 'deepseek';
  }
  if (
    s.includes('bytedance') ||
    s.includes('字节') ||
    s.includes('doubao') ||
    s.includes('seedream') ||
    s.includes('seedance') ||
    s.includes('jimeng')
  ) {
    return 'bytedance';
  }
  if (s.includes('sandai') || s.includes('sand ai') || s.includes('magi')) {
    return 'sandai';
  }
  if (
    s.includes('alibaba') ||
    s.includes('aliyun') ||
    s.includes('阿里') ||
    s.includes('通义') ||
    s.includes('qwen') ||
    /^wan[\d.-]|wan3/.test(s)
  ) {
    return 'alibaba';
  }
  if (s.includes('minimax') || s.includes('hailuo')) {
    return 'minimax';
  }
  if (s.includes('xai') || s.includes('grok')) {
    return 'xai';
  }
  if (s.includes('kuaishou') || s.includes('kling') || s.includes('可灵')) {
    return 'kuaishou';
  }
  if (s.includes('vidu')) {
    return 'vidu';
  }
  if (s.includes('zhipu') || s.includes('glm') || s.includes('智谱')) {
    return 'zhipu';
  }
  if (s.includes('moonshot') || s.includes('kimi') || s.includes('月之暗面')) {
    return 'moonshot';
  }
  if (s.includes('meta') || s.includes('llama')) {
    return 'meta';
  }
  if (s.includes('flux')) {
    return 'flux';
  }
  if (s.includes('openmoss') || s.includes('moss')) {
    return 'openmoss';
  }
  if (s.includes('midjourney') || s.includes('niji')) {
    return 'midjourney';
  }
  if (s.includes('hunyuan') || s.includes('混元')) {
    return 'hunyuan';
  }
  if (s.includes('baidu') || s.includes('ernie') || s.includes('文心')) {
    return 'baidu';
  }
  return null;
}

/** 根据厂商字段与模型 ID 规范化解析厂商元数据与专属图标路径 */
export function resolveAiVendor(
  vendorRaw?: string,
  modelId?: string,
): AiVendorMeta & { modelLogo: string } {
  const matchedKey =
    matchVendorKey(vendorRaw || '') || matchVendorKey(modelId || '') || 'other';
  const meta = AI_VENDOR_CATALOG[matchedKey] || AI_VENDOR_CATALOG.other;
  return {
    ...meta,
    modelLogo: resolveModelSpecificLogo(modelId || '', meta),
  };
}

export const AiVendorLogo: React.FC<{
  vendor?: string;
  modelId?: string;
  size?: number;
  useModelLogo?: boolean;
  style?: React.CSSProperties;
}> = ({ vendor, modelId, size = 22, useModelLogo = false, style }) => {
  const info = resolveAiVendor(vendor, modelId);
  const src = useModelLogo ? info.modelLogo : info.vendorLogo;
  const padding = Math.max(2, Math.round(size * 0.14));
  const innerSize = Math.max(10, size - padding * 2);

  return (
    <span
      style={{
        display: 'inline-flex',
        alignItems: 'center',
        justifyContent: 'center',
        width: size,
        height: size,
        padding,
        borderRadius: Math.max(5, Math.round(size * 0.26)),
        background: 'rgba(148, 163, 184, 0.12)',
        border: '1px solid rgba(148, 163, 184, 0.22)',
        flexShrink: 0,
        boxSizing: 'border-box',
        ...style,
      }}
    >
      <img
        src={src}
        alt={info.label}
        width={innerSize}
        height={innerSize}
        style={{
          width: innerSize,
          height: innerSize,
          objectFit: 'contain',
          display: 'block',
        }}
      />
    </span>
  );
};

export const AiChannelLogo: React.FC<{
  name?: string;
  baseUrl?: string;
  protocolMode?: string;
  size?: number;
}> = ({ name = '', baseUrl = '', protocolMode = '', size = 24 }) => {
  const { token } = theme.useToken();
  const src = channelBrandImage(name, baseUrl, protocolMode);
  if (src) {
    const padding = Math.max(2, Math.round(size * 0.14));
    const innerSize = Math.max(10, size - padding * 2);
    return (
      <span
        style={{
          display: 'inline-flex',
          alignItems: 'center',
          justifyContent: 'center',
          width: size,
          height: size,
          padding,
          borderRadius: Math.max(5, Math.round(size * 0.26)),
          background: token.colorFillTertiary,
          border: `1px solid ${token.colorBorderSecondary}`,
          flexShrink: 0,
          boxSizing: 'border-box',
        }}
      >
        <img
          src={src}
          alt={name || 'AI渠道'}
          width={innerSize}
          height={innerSize}
          style={{
            width: innerSize,
            height: innerSize,
            objectFit: 'contain',
            display: 'block',
          }}
        />
      </span>
    );
  }

  return (
    <span
      style={{
        display: 'inline-flex',
        alignItems: 'center',
        justifyContent: 'center',
        width: size,
        height: size,
        borderRadius: Math.max(5, Math.round(size * 0.26)),
        background: token.colorPrimaryBg,
        border: `1px solid ${token.colorPrimaryBorder}`,
        color: token.colorPrimary,
        fontSize: Math.round(size * 0.56),
        flexShrink: 0,
      }}
    >
      <ApiOutlined />
    </span>
  );
};
