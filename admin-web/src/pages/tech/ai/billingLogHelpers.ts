export type BillingLogSummary = {
  totalCount: number;
  successCount: number;
  refundedCount: number;
  reservedCount: number;
  selfHostedFreeCount: number;
  settledPoints: number;
  reservedPoints: number;
  costYuan: number;
};

export type BillingLogRow = {
  id: string;
  reservationId?: string;
  canReconcile?: boolean;
  legacyUnverified?: boolean;
  model: string;
  modality?: string;
  channelId?: string;
  channelName: string;
  userId?: string;
  userEmail: string;
  userNickname?: string;
  keyPrefix?: string;
  keyNote?: string;
  endpoint?: string;
  promptTokens?: number;
  completionTokens?: number;
  totalTokens?: number;
  units?: number;
  rawUpstreamCost?: number;
  rawCurrency?: string;
  costSource?: string;
  costYuan?: number;
  latencyMs?: number;
  status: string;
  errorMessage?: string;
  points: number;
  reservedPoints?: number;
  createdAt: string;
};

export const BILLING_SOURCE_OPTIONS = [
  { value: 'creator', label: '创作空间', color: 'green' },
  { value: 'jd_graphic', label: '京东图文', color: 'orange' },
  { value: 'jd_video', label: '京东视频', color: 'volcano' },
  { value: 'meituan_novel', label: '美团小说', color: 'gold' },
  { value: 'quark', label: '夸克业务', color: 'cyan' },
  { value: 'open_api', label: '开放接口', color: 'geekblue' },
  { value: 'agent', label: 'Skill智能体', color: 'purple' },
  { value: 'tech_ai', label: 'API控制台', color: 'blue' },
] as const;

export function resolveEndpointSource(endpoint?: string): {
  key: string;
  label: string;
  color: string;
} {
  const ep = (endpoint || '').trim().toLowerCase();
  if (ep.startsWith('/jd_graphic')) {
    return { key: 'jd_graphic', label: '京东图文', color: 'orange' };
  }
  if (ep.startsWith('/jd_video')) {
    return { key: 'jd_video', label: '京东视频', color: 'volcano' };
  }
  if (ep.startsWith('/meituan_novel')) {
    return { key: 'meituan_novel', label: '美团小说', color: 'gold' };
  }
  if (ep.startsWith('/quark')) {
    return { key: 'quark', label: '夸克业务', color: 'cyan' };
  }
  if (ep.startsWith('/api/open/')) {
    return { key: 'open_api', label: '开放接口', color: 'geekblue' };
  }
  if (ep.startsWith('/api/agent/')) {
    return { key: 'agent', label: 'Skill智能体', color: 'purple' };
  }
  if (ep.startsWith('/api/tech/ai/')) {
    return { key: 'tech_ai', label: 'API控制台', color: 'blue' };
  }
  if (ep.startsWith('/api/generate/') || ep.startsWith('/api/assistant/')) {
    return { key: 'creator', label: '创作空间', color: 'green' };
  }
  return { key: 'other', label: ep || '平台调度', color: 'default' };
}

export function formatBillingUser(row: {
  userEmail?: string;
  userNickname?: string;
  userId?: string;
  keyPrefix?: string;
  keyNote?: string;
}): {
  displayName: string;
  tooltip: string;
  keyBadge: string;
} {
  const rawEmail = (row.userEmail || '').trim();
  const rawNick = (row.userNickname || '').trim();
  const rawUid = (row.userId || '').trim();

  let cleanedAccount = rawEmail;
  if (/@internal\.beike$/i.test(cleanedAccount)) {
    cleanedAccount = cleanedAccount.replace(/@internal\.beike$/i, '').trim();
    const empMatch = /^emp_(\d+)$/i.exec(cleanedAccount);
    if (empMatch) {
      cleanedAccount = `员工 #${empMatch[1]}`;
    }
  }

  const displayName = rawNick || cleanedAccount || rawUid || '系统任务';
  const rawAccountDesc = rawEmail || rawUid;
  const tooltip =
    rawNick && rawAccountDesc && rawNick !== rawAccountDesc
      ? `${rawNick} (${rawAccountDesc})`
      : rawAccountDesc || displayName;

  const prefix = (row.keyPrefix || '').trim();
  const note = (row.keyNote || '').trim();
  const keyBadge = prefix && !prefix.startsWith('ent_') ? note || prefix : '';

  return { displayName, tooltip, keyBadge };
}

export function resolveBillingChannel(row: {
  channelName?: string;
  errorMessage?: string;
}): {
  displayName: string;
  isPlatformShared: boolean;
  inferredFromError: boolean;
} {
  const raw = (row.channelName || '').trim();
  if (raw) {
    const sharedPrefix = /^\[平台共享\]\s*/;
    const isPlatformShared = sharedPrefix.test(raw);
    const displayName = raw.replace(sharedPrefix, '').trim() || raw;
    return {
      displayName,
      isPlatformShared,
      inferredFromError: false,
    };
  }

  const err = (row.errorMessage || '').trim();
  const bracketMatch = /^\[([^\]\r\n]{1,32})\]\s+\S/.exec(err);
  if (bracketMatch) {
    const candidate = bracketMatch[1].trim();
    if (candidate && !/^\d+$/.test(candidate)) {
      return {
        displayName: candidate,
        isPlatformShared: false,
        inferredFromError: true,
      };
    }
  }

  return {
    displayName: '',
    isPlatformShared: false,
    inferredFromError: false,
  };
}

export function summarizeBillingError(
  errorMessage?: string,
  channelDisplayName?: string,
): {
  summary: string;
  fullText: string;
} {
  const fullText = (errorMessage || '')
    .replace(/<[^>]+>/g, ' ')
    .replace(/\s+/g, ' ')
    .trim();
  if (!fullText) {
    return { summary: '', fullText: '' };
  }

  let body = fullText;
  if (channelDisplayName) {
    const escaped = channelDisplayName.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
    body = body
      .replace(new RegExp(`^\\[(?:平台共享\\]\\s*)?${escaped}\\]\\s*`, 'i'), '')
      .replace(new RegExp(`^\\[${escaped}\\]\\s*`, 'i'), '')
      .trim();
  } else {
    body = body.replace(/^\[([^\]\r\n]{1,32})\]\s+/, '').trim();
  }

  if (
    /proxy read timeout|error code 524|did not return a complete response within/i.test(
      body,
    )
  ) {
    const secMatch = /(\d+)\s*-?\s*second/i.exec(body);
    return {
      summary: secMatch
        ? `上游网关响应超时 (${secMatch[1]}s)`
        : '上游网关响应超时',
      fullText,
    };
  }

  if (
    /context deadline exceeded|client\.timeout exceeded|i\/o timeout/i.test(
      body,
    )
  ) {
    if (/拉取(?:并持久化)?自建图片失败/.test(body)) {
      return { summary: '拉取自建图片超时', fullText };
    }
    const colonIdx = body.search(/[:：]/);
    if (colonIdx > 0 && colonIdx <= 18) {
      const stage = body.slice(0, colonIdx).replace(/失败$/, '').trim();
      if (stage && /[\u4e00-\u9fa5]/.test(stage)) {
        return { summary: `${stage}超时`, fullText };
      }
    }
    return { summary: '请求上游超时', fullText };
  }

  if (/自建外部图片禁止访问内网或保留地址/.test(body)) {
    return { summary: '自建图片地址受限（内网/保留地址）', fullText };
  }

  if (/too many requests|rate limit|\b429\b/i.test(body)) {
    return { summary: '上游限流或并发超限 (429)', fullText };
  }

  return { summary: body || fullText, fullText };
}

export function resolveModalityLabel(modality?: string): string {
  const m = (modality || '').trim().toLowerCase();
  if (m === 'image') return '图像';
  if (m === 'video') return '视频';
  if (m === 'multimodal' || m === 'chat' || m === 'text') return '对话';
  return '';
}

export function formatPointsValue(val?: number): string {
  const num = Number(val ?? 0);
  if (!Number.isFinite(num) || num === 0) return '0';
  return Number(num.toFixed(6)).toString();
}
