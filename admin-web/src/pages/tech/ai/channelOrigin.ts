/** 凭据绑定协议、域名与有效端口，调整接口路径不会改变来源。 */
export function channelOrigin(address: string): string {
  try {
    const url = new URL(address);
    return ['http:', 'https:'].includes(url.protocol) &&
      !url.username &&
      !url.password
      ? url.origin
      : '';
  } catch {
    return '';
  }
}
