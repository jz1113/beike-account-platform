const productId = /^\d{7,20}$/;
const refreshJD = /^重新采集\s+京东\s+(\d{7,20})$/;

export function collectionRequest(prompt: string) {
  const url = prompt.trim();
  const refresh = refreshJD.exec(url);
  return refresh ? { url: refresh[1], platform: 'jd', forceRefresh: true } : { url, platform: 'auto' };
}

export function collectionInputIssue(prompt: string) {
  const { url: raw } = collectionRequest(prompt);
  if (productId.test(raw)) return null;
  const links = raw.match(/https?:\/\/[^\s"'<>，。；）)\]]+/gi) ?? [];
  if (links.length > 1) return 'oneLink';
  const candidate = (links[0] ?? raw).replace(/[，。；）)\]]+$/, '');
  let url: URL;
  try {
    url = new URL(candidate.includes('://') ? candidate : 'https://' + candidate);
  } catch {
    return 'inputFormat';
  }
  const matches = (host: string) => url.hostname === host || url.hostname.endsWith('.' + host);
  if (['3.cn', 'tb.cn', 'u.jd.com'].some(matches)) return 'expandLink';
  const jd = ['jd.com', '360buy.com'].some(matches);
  const pdd = ['pinduoduo.com', 'yangkeduo.com'].some(matches);
  const offer = matches('1688.com');
  if (!['http:', 'https:'].includes(url.protocol) || url.username || url.password
      || !(jd || pdd || offer || matches('tmall.com') || matches('taobao.com'))) {
    return 'supportedLink';
  }
  const keys = jd ? ['skuId', 'sku', 'wareId', 'itemId', 'item_id'] : pdd ? ['goods_id', 'goodsId'] : ['id', 'itemId', 'item_id'];
  if (keys.some(key => productId.test(url.searchParams.get(key) ?? ''))) return null;
  if (jd && /^\/(?:product\/)?\d{7,20}(?:\.html?)?\/?$/i.test(url.pathname)) return null;
  if (offer && /^\/offer\/\d{7,20}(?:\.html?)?\/?$/i.test(url.pathname)) return null;
  return 'missingProductId';
}
