import {
  canonicalModelId,
  falRelayBase,
  isFalDirectBase,
  isFalOmniVideoModel,
  isFalVideoBase,
} from '@shared/domain/model-registry/modelRegistry';

export { falRelayBase, isFalDirectBase, isFalOmniVideoModel, isFalVideoBase };

/** Capabilities are channel-specific; lookalike hosts must not inherit Metaso limits. */
export function isMetasoH3(model: string, baseUrl?: string): boolean {
  const canonical = canonicalModelId(model).toLowerCase();
  if (!['minimax-h3', 'h3', 'minimax-h3-max'].includes(canonical) || !baseUrl) return false;
  try {
    return new URL(baseUrl).hostname.toLowerCase() === 'metaso.cn';
  } catch {
    return false;
  }
}

export function isSoonStudioBase(baseUrl?: string): boolean {
  if (!baseUrl) return false;
  try {
    const host = new URL(baseUrl.trim()).hostname.toLowerCase();
    return host === 'api.soonstudio.ai' || host === 'soonstudio.ai';
  } catch {
    return false;
  }
}

const SELF_HOST_PORTS = new Set(['6006', '16006', '6007', '16007']);
const SELF_HOST_DOMAINS = ['seetacloud.com', 'autodl.com', 'autodl.pro'] as const;

export function isMiniMaxH3SelfHostBase(baseUrl?: string): boolean {
  if (!baseUrl) return false;
  try {
    const parsed = new URL(baseUrl.trim());
    const host = parsed.hostname.toLowerCase();
    if (SELF_HOST_PORTS.has(parsed.port) && (host === '127.0.0.1' || host === 'localhost' || host === '::1' || host === '[::1]')) {
      return true;
    }
    return SELF_HOST_DOMAINS.some((domain) => host === domain || host.endsWith(`.${domain}`));
  } catch {
    return false;
  }
}

export const METASO_BASE_URL = 'https://metaso.cn';
export const METASO_CATALOG_PATH = '/api/openai/v1/models';

export function isMetasoBase(baseUrl?: string): boolean {
  try {
    const url = new URL(baseUrl?.trim() || '');
    return url.origin === METASO_BASE_URL && !url.username && !url.password && !url.search && !url.hash;
  } catch {
    return false;
  }
}

export function isMiniMaxOfficialBase(baseUrl?: string): boolean {
  if (!baseUrl) return false;
  try {
    return ['api.minimax.cn', 'api.minimaxi.com', 'api.minimax.io'].includes(new URL(baseUrl).hostname.toLowerCase());
  } catch {
    return false;
  }
}

export function officialVideoProvider(baseUrl?: string): 'seedance' | 'kling' | 'vidu' | 'grok' | undefined {
  try {
    const host = new URL(baseUrl || '').hostname.toLowerCase();
    if (/^ark\.[\w-]+\.volces\.com$/.test(host)) return 'seedance';
    if (['api.klingai.com', 'api-beijing.klingai.com', 'api-singapore.klingai.com'].includes(host)) return 'kling';
    if (['api.vidu.cn', 'api.vidu.com'].includes(host)) return 'vidu';
    if (host === 'api.x.ai' || host.endsWith('.api.x.ai')) return 'grok';
  } catch { /* Custom gateway URLs are validated by their caller. */ }
}

export function isComflyVideoBase(baseUrl?: string): boolean {
  try { return ['ai.comfly.org', 'comfly.org'].includes(new URL(baseUrl || '').hostname.toLowerCase()); }
  catch { return false; }
}

export const MOARK_BASE_URL = 'https://api.moark.com';

export function isMoarkBase(baseUrl?: string): boolean {
  try {
    const url = new URL(baseUrl?.trim() || '');
    return url.origin === MOARK_BASE_URL && !url.username && !url.password && !url.search && !url.hash
      && ['', '/v1'].includes(url.pathname.replace(/\/+$/, ''));
  } catch {
    return false;
  }
}

export const SAND_AI_BASE_URL = 'https://api.sand.ai';
export const SAND_AI_CHINA_BASE_URL = 'https://api.sandai.cn';

export function isSandAIBase(baseUrl?: string): boolean {
  const base = baseUrl?.trim().replace(/\/+$/, '').toLowerCase();
  return base === SAND_AI_BASE_URL || base === SAND_AI_CHINA_BASE_URL;
}
