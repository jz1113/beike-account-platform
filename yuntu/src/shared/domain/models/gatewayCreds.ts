/** Accept a gateway root or OpenAI /v1 base while preserving reverse-proxy prefixes. */
export function normalizeGatewayBaseUrl(raw?: string | null): string {
  return String(raw || '').trim().replace(/\/+$/, '').replace(/\/v1$/i, '');
}

/** Explicitly approved HTTP bridge: only a literal, globally routable IPv4 address. */
export function isPublicHttpGatewayIpUrl(raw: string): boolean {
  try {
    const url = new URL(raw);
    if (url.protocol !== 'http:' || url.username || url.password || url.search || url.hash) return false;
    const parts = url.hostname.split('.').map(Number);
    if (parts.length !== 4 || parts.some((part) => !Number.isInteger(part) || part < 0 || part > 255)) return false;
    const [a, b, c] = parts;
    if (a === 0 || a === 10 || a === 127 || a >= 224) return false;
    if (a === 100 && b >= 64 && b <= 127) return false;
    if (a === 169 && b === 254) return false;
    if (a === 172 && b >= 16 && b <= 31) return false;
    if (a === 192 && (b === 168 || b === 0 || b === 88)) return false;
    if (a === 198 && (b === 18 || b === 19 || (b === 51 && c === 100))) return false;
    if (a === 203 && b === 0 && c === 113) return false;
    return !(a === 192 && b === 0 && c === 2);
  } catch {
    return false;
  }
}
