const warmedEntries = new Set<string>();

/** 两个工作区独立启动。只在用户准备跨区时预取公开入口引用的脚本和样式。 */
export function warmWorkspaceAssets(href: string): void {
  if (typeof window === 'undefined' || !href) return;
  const connection = (navigator as Navigator & {
    connection?: { saveData?: boolean; effectiveType?: string };
  }).connection;
  if (connection?.saveData || ['slow-2g', '2g'].includes(connection?.effectiveType ?? '')) return;

  const target = new URL(href, window.location.href);
  if (target.origin !== window.location.origin) return;
  const isManage = (path: string) => path === '/manage' || path.startsWith('/manage/');
  if (isManage(target.pathname) === isManage(window.location.pathname)) return;
  const entry = isManage(target.pathname) ? '/manage/' : '/home';
  if (warmedEntries.has(entry)) return;
  warmedEntries.add(entry);

  // 用固定入口发现当前构建的资源，不预先打开业务页面或附带其查询参数。
  void fetch(entry, { credentials: 'omit', redirect: 'error', priority: 'low' }).then(async response => {
    if (!response.ok || !response.headers.get('content-type')?.includes('text/html')) {
      warmedEntries.delete(entry);
      return;
    }
    const template = document.createElement('template');
    template.innerHTML = await response.text();
    const assets = new Set<string>();
    for (const node of template.content.querySelectorAll('script[src],link[rel="modulepreload"],link[rel="stylesheet"]')) {
      const path = node.getAttribute('src') || node.getAttribute('href');
      if (!path) continue;
      const url = new URL(path, response.url);
      if (url.origin !== target.origin || url.search || url.hash) continue;
      // 只缓存带构建指纹的资源，开发服务继续按热更新协议处理源码。
      const fingerprint = entry === '/manage/'
        ? /^\/manage\/[^/]+\.[a-f\d]{8}\.(?:async\.)?(?:js|css)$/
        : /^\/assets\/[^/]+-[\w-]{8}\.(?:js|css)$/;
      if (fingerprint.test(url.pathname)) assets.add(url.href);
    }
    for (const href of assets) {
      const link = document.createElement('link');
      link.rel = 'prefetch';
      link.href = href;
      document.head.appendChild(link);
    }
  }).catch(() => warmedEntries.delete(entry));
}
