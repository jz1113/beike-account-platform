import { ApiOutlined } from '@ant-design/icons';
import React from 'react';

export interface AiVendorMeta {
  key: string;
  label: string;
  vendorLogo: string;
  sortRank: number;
}

export const AI_VENDOR_CATALOG: Record<string, AiVendorMeta> = {
  openai: {
    key: 'openai',
    label: 'OpenAI',
    vendorLogo: '/model-logos/openai.svg',
    sortRank: 10,
  },
  anthropic: {
    key: 'anthropic',
    label: 'Anthropic',
    vendorLogo: '/model-logos/claude.svg',
    sortRank: 20,
  },
  google: {
    key: 'google',
    label: 'Google',
    vendorLogo: '/model-logos/google.svg',
    sortRank: 30,
  },
  deepseek: {
    key: 'deepseek',
    label: 'DeepSeek',
    vendorLogo: '/model-logos/deepseek.svg',
    sortRank: 40,
  },
  bytedance: {
    key: 'bytedance',
    label: '字节跳动',
    vendorLogo: '/model-logos/bytedance.svg',
    sortRank: 50,
  },
  sandai: {
    key: 'sandai',
    label: 'Sand AI',
    vendorLogo: '/model-logos/sandai.svg',
    sortRank: 60,
  },
  alibaba: {
    key: 'alibaba',
    label: '阿里通义',
    vendorLogo: '/model-logos/qwen.svg',
    sortRank: 70,
  },
  minimax: {
    key: 'minimax',
    label: 'MiniMax',
    vendorLogo: '/model-logos/minimax.svg',
    sortRank: 80,
  },
  xai: {
    key: 'xai',
    label: 'xAI',
    vendorLogo: '/model-logos/grok.svg',
    sortRank: 90,
  },
  kuaishou: {
    key: 'kuaishou',
    label: '快手可灵',
    vendorLogo: '/model-logos/kling.svg',
    sortRank: 100,
  },
  vidu: {
    key: 'vidu',
    label: '生数 Vidu',
    vendorLogo: '/model-logos/vidu.svg',
    sortRank: 110,
  },
  zhipu: {
    key: 'zhipu',
    label: '智谱 AI',
    vendorLogo: '/model-logos/zhipu.svg',
    sortRank: 120,
  },
  moonshot: {
    key: 'moonshot',
    label: '月之暗面',
    vendorLogo: '/model-logos/kimi.svg',
    sortRank: 130,
  },
  meta: {
    key: 'meta',
    label: 'Meta',
    vendorLogo: '/model-logos/meta.svg',
    sortRank: 140,
  },
  flux: {
    key: 'flux',
    label: 'FLUX',
    vendorLogo: '/model-logos/flux.svg',
    sortRank: 150,
  },
  midjourney: {
    key: 'midjourney',
    label: 'Midjourney',
    vendorLogo: '/model-logos/midjourney.svg',
    sortRank: 160,
  },
  hunyuan: {
    key: 'hunyuan',
    label: '腾讯混元',
    vendorLogo: '/model-logos/hunyuan.svg',
    sortRank: 170,
  },
  baidu: {
    key: 'baidu',
    label: '百度文心',
    vendorLogo: '/model-logos/baidu.svg',
    sortRank: 180,
  },
  other: {
    key: 'other',
    label: '其他厂商',
    vendorLogo: '/model-logos/unknown.svg',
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
  if (m.includes('sora')) return '/model-logos/sora.svg';
  if (m.includes('gemini') || m.includes('veo') || m.includes('banana')) {
    return '/model-logos/gemini.svg';
  }
  if (
    m.includes('seedream') ||
    m.includes('seedance') ||
    m.includes('doubao') ||
    m.includes('jimeng')
  ) {
    return '/model-logos/jimeng.svg';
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
        background: '#f8fafc',
        border: '1px solid #eef2f6',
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
  const lowName = name.toLowerCase();
  const lowUrl = baseUrl.toLowerCase();
  const lowProto = protocolMode.toLowerCase();

  let src: string | null = null;
  if (
    lowProto === 'sandai_cn' ||
    lowUrl.includes('sandai') ||
    lowUrl.includes('sand.ai') ||
    lowName.includes('sand')
  ) {
    src = '/model-logos/sandai.svg';
  } else if (lowUrl.includes('comfly') || lowName.includes('comfly')) {
    src = '/model-logos/comfly.svg';
  } else if (lowUrl.includes('api.openai.com') || lowName.includes('openai')) {
    src = '/model-logos/openai.svg';
  } else if (lowUrl.includes('soonstudio') || lowName.includes('soon')) {
    return (
      <span
        style={{
          display: 'inline-flex',
          alignItems: 'center',
          justifyContent: 'center',
          width: size,
          height: size,
          borderRadius: Math.max(6, Math.round(size * 0.26)),
          flexShrink: 0,
          overflow: 'hidden',
        }}
      >
        <svg width={size} height={size} viewBox="0 0 24 24" fill="none">
          <title>Soon Studio</title>
          <defs>
            <linearGradient
              id="beike-soon-studio-logo"
              x1="0"
              y1="0"
              x2="24"
              y2="24"
              gradientUnits="userSpaceOnUse"
            >
              <stop offset="0%" stopColor="#6366F1" />
              <stop offset="100%" stopColor="#8B5CF6" />
            </linearGradient>
          </defs>
          <rect
            width="24"
            height="24"
            rx="6"
            fill="url(#beike-soon-studio-logo)"
          />
          <path
            d="M15.4 8.6C14.7 7.9 13.6 7.5 12.2 7.5C10.1 7.5 8.7 8.6 8.7 10.1C8.7 11.7 10 12.4 12.2 12.8C13.8 13.1 14.5 13.5 14.5 14.3C14.5 15.2 13.6 15.8 12.1 15.8C10.8 15.8 9.6 15.3 8.8 14.5L7.6 15.9C8.6 16.9 10.2 17.5 12 17.5C14.5 17.5 16.3 16.3 16.3 14.2C16.3 12.4 15 11.7 12.7 11.2C11.1 10.9 10.5 10.6 10.5 9.9C10.5 9.3 11.2 8.9 12.3 8.9C13.3 8.9 14.1 9.2 14.7 9.8L15.4 8.6Z"
            fill="#FFFFFF"
          />
        </svg>
      </span>
    );
  }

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
          background: '#f8fafc',
          border: '1px solid #eef2f6',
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
        background: '#eff6ff',
        border: '1px solid #dbeafe',
        color: '#2563eb',
        fontSize: Math.round(size * 0.56),
        flexShrink: 0,
      }}
    >
      <ApiOutlined />
    </span>
  );
};
