import CryptoJS from 'crypto-js';

export interface SignDebugSteps {
  sortedParams: Record<string, string>;
  joinedStr: string;
  base64EncodedStr: string;
  sha1Key: string;
  hmacSha1Hex: string;
  sign: string;
}

/**
 * 严格复刻《美团小说三方接口文档》Java 验签方法
 */
export function generateMeituanSign(
  params: Record<string, string | number | boolean | undefined>,
  appSecret: string,
  appSeverAuthStaticKey: string,
): SignDebugSteps {
  const keys = Object.keys(params)
    .filter((k) => params[k] !== undefined && params[k] !== '')
    .sort((a, b) => (a < b ? -1 : a > b ? 1 : 0));

  const sortedParams: Record<string, string> = {};
  const pairs: string[] = [];

  for (const key of keys) {
    const val = String(params[key]);
    sortedParams[key] = val;
    pairs.push(`${key}=${val}`);
  }

  const joinedStr = pairs.join('&');
  const base64EncodedStr = CryptoJS.enc.Base64.stringify(
    CryptoJS.enc.Utf8.parse(joinedStr),
  );
  const sha1Key = `${appSecret}${appSeverAuthStaticKey}`;
  const hmacWordArray = CryptoJS.HmacSHA1(base64EncodedStr, sha1Key);
  const sign = CryptoJS.MD5(hmacWordArray).toString(CryptoJS.enc.Hex);

  return {
    sortedParams,
    joinedStr,
    base64EncodedStr,
    sha1Key,
    hmacSha1Hex: hmacWordArray.toString(CryptoJS.enc.Hex),
    sign,
  };
}

export function normalizeChapterContent(raw: string): string {
  return raw
    .replace(/\r\n/g, '\n')
    .split(/\n+/)
    .map((line) => line.trim())
    .filter(Boolean)
    .join('\n\n');
}

export function countChapterWords(content: string): number {
  return content.replace(/\s+/g, '').length;
}
