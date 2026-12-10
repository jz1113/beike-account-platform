/**
 * 校验外部链接仅允许 http: / https: 协议，阻断 javascript:/data:/vbscript: 等危险协议注入。
 * 合法时返回归一化后的 URL 字符串，否则返回 null。
 */
export function toSafeHttpUrl(raw?: string | null): string | null {
  const trimmed = (raw ?? '').trim();
  if (!trimmed || !/^https?:\/\//i.test(trimmed)) return null;
  try {
    const parsed = new URL(trimmed);
    if (parsed.protocol !== 'http:' && parsed.protocol !== 'https:') {
      return null;
    }
    return parsed.href;
  } catch {
    return null;
  }
}
