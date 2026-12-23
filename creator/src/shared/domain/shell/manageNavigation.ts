// 旧书签与分组入口均直接指向最终页面，避免多次导航。路径相对于管理端挂载点。
const destinations: Readonly<Record<string, string>> = {
  '/user': '/user/login',
  '/dashboard/workplace': '/',
  '/dashboard': '/',
  '/ali': '/quark/accounts',
  '/ali/quark': '/quark/accounts',
  '/ali/quark/accounts': '/quark/accounts',
  '/ali/quark/review': '/quark/review',
  '/ali/quark/distribution': '/quark/distribution',
  '/ali/quark/auth': '/quark/auth',
  '/ali/quark/highvalue': '/quark/highvalue',
  '/ali/quark/public-pool': '/quark/public-pool',
  '/meituan': '/novel/books',
  '/meituan/novel': '/novel/books',
  '/meituan/novel/books': '/novel/books',
  '/meituan/novel/chapters': '/novel/chapters',
  '/meituan/novel/reader': '/novel/reader',
  '/jd': '/jd/graphic',
  '/suppliers': '/suppliers/orgs',
  '/rules': '/rules/config',
  '/suppliers/overview': '/suppliers/orgs?biz=all',
  '/rules/admission': '/rules/config',
  '/rules/templates': '/rules/config?tab=templates',
  '/rules/distribution': '/quark/distribution',
  '/rules/history': '/rules/databank?tab=history',
  '/rules/dedup-check': '/rules/databank?tab=history&dedup=1',
  '/rules/library': '/rules/databank?tab=library',
  '/ali/quark/dashboard': '/',
  '/ali/quark/records': '/quark/accounts',
  '/ali/quark/manage': '/suppliers/orgs?biz=quark_account',
  '/ali/quark/manage/logs': '/admin/logs',
  '/ali/quark/manage/rules': '/rules/config?biz=quark_account',
  '/ali/quark/manage/suppliers': '/suppliers/orgs?biz=quark_account',
  '/ali/quark/database': '/rules/databank',
  '/ali/quark/orgs': '/suppliers/orgs?biz=quark_account',
  '/meituan/novel/dashboard': '/',
  '/meituan/novel/manage': '/suppliers/orgs?biz=meituan_novel',
  '/meituan/novel/manage/suppliers': '/suppliers/orgs?biz=meituan_novel',
  '/meituan/novel/manage/logs': '/admin/logs',
  '/meituan/novel/manage/rules': '/rules/config?biz=meituan_novel',
  '/jd/graphic/contents': '/jd/graphic',
  '/jd/graphic/dashboard': '/',
  '/jd/graphic/manage': '/suppliers/orgs?biz=jd_graphic',
  '/jd/graphic/manage/suppliers': '/suppliers/orgs?biz=jd_graphic',
  '/jd/graphic/manage/logs': '/admin/logs',
  '/jd/graphic/manage/rules': '/rules/config?biz=jd_graphic',
  '/jd/video/contents': '/jd/video',
  '/jd/video/dashboard': '/',
  '/jd/video/manage': '/suppliers/orgs?biz=jd_video',
  '/jd/video/manage/suppliers': '/suppliers/orgs?biz=jd_video',
  '/jd/video/manage/logs': '/admin/logs',
  '/jd/video/manage/rules': '/rules/config?biz=jd_video',
  '/quark-account': '/quark/accounts',
  '/quark-account/accounts': '/quark/accounts',
  '/quark-account/review': '/quark/review',
  '/quark-account/auth': '/quark/auth',
  '/quark-account/highvalue': '/quark/highvalue',
  '/quark-account/public-pool': '/quark/public-pool',
  '/quark-account/dashboard': '/',
  '/quark-account/database': '/rules/databank',
  '/quark-account/orgs': '/suppliers/orgs?biz=quark_account',
  '/quark-account/distribution': '/quark/distribution',
  '/quark-account/templates': '/rules/config?biz=quark_account',
  '/meituan-novel': '/novel/books',
  '/meituan-novel/books': '/novel/books',
  '/meituan-novel/chapters': '/novel/chapters',
  '/meituan-novel/reader': '/novel/reader',
  '/jd-graphic': '/jd/graphic',
  '/jd-graphic/contents': '/jd/graphic',
  '/jd-graphic/audit': '/jd/graphic/audit',
  '/jd-video': '/jd/video',
  '/jd-video/contents': '/jd/video',
  '/jd-video/audit': '/jd/video/audit',
  '/admin/suppliers': '/suppliers/orgs?biz=all',
  '/datacenter': '/datacenter/skills',
  '/datacenter/projects': '/ai/projects',
  '/ai-center': '/datacenter/skills',
  '/ai-center/skills': '/datacenter/skills',
  '/ai-center/materials': '/datacenter/materials',
  '/tech': '/ai/channels',
  '/tech/ai': '/ai/channels',
  '/tech/ai/channels': '/ai/channels',
  '/ai/relay-channels': '/ai/channels',
  '/tech/ai/relay-channels': '/ai/channels',
  '/admin/channels': '/ai/channels',
  '/tech/ai/projects': '/ai/projects',
  '/tech/tasks': '/ai/channels',
  '/tech/gateway': '/tech/platform',
  '/tech/keys': '/tech/platform?tab=registry',
  '/tech/debug': '/tech/platform?tab=meituan&sub=debug',
  '/tech/logs': '/admin/logs?category=api',
  '/account': '/',
  '/account/center': '/',
  '/account/settings': '/',
  '/admin': '/admin/users',
  '/admin/c-users': '/admin/users',
  '/quark': '/quark/accounts',
  '/novel': '/novel/books',
  '/ai': '/ai/channels',
};

type RetiredChannelView = 'billing' | 'keys' | 'models';

const retiredChannelViews: Readonly<Record<string, RetiredChannelView>> = {
  '/ai/billing-logs': 'billing',
  '/tech/ai/billing-logs': 'billing',
  '/ai/gpu-logs': 'billing',
  '/tech/ai/gpu-logs': 'billing',
  '/ai/cloud-tasks': 'billing',
  '/tech/ai/cloud-tasks': 'billing',
  '/ai/keys': 'keys',
  '/tech/ai/keys': 'keys',
  '/tech/commercial': 'keys',
  '/admin/keys': 'keys',
  '/ai/models': 'models',
  '/tech/ai/models': 'models',
  '/tech/models': 'models',
};

function channelHref(search: string, hash: string, fixedView?: RetiredChannelView): string {
  const params = new URLSearchParams(search);
  const oldTab = params.get('tab');
  const hasOldTab = oldTab === 'keys' || oldTab === 'models' || oldTab === 'projects';
  const view = params.get('view');
  const sub = params.get('sub');
  const hasModelSub = sub === 'pricing' || sub === 'calculator';
  if (
    !fixedView &&
    !hasOldTab &&
    view !== 'table' &&
    view !== 'gpu-logs' &&
    view !== 'calculator' &&
    !(view === 'models' && hasModelSub)
  ) {
    return '/ai/channels' + search + hash;
  }

  for (const oldSection of ['keys', 'models', 'projects']) params.delete('tab', oldSection);
  params.delete('view');
  if (hasModelSub) params.delete('sub');
  const filters = params.toString();
  const currentView =
    view === 'gpu-logs'
      ? 'billing'
      : view === 'calculator'
        ? 'pricing'
        : view === 'storage' ||
            view === 'billing' ||
            view === 'keys' ||
            view === 'models' ||
            view === 'pricing' ||
            view === 'table'
          ? view
          : null;
  let selected = fixedView || currentView || (hasOldTab ? oldTab : 'table');
  if (selected === 'models' && hasModelSub) {
    selected = 'pricing';
  }
  if (selected === 'projects' || selected === 'table') {
    const path = selected === 'table' ? '/ai/channels' : '/ai/' + selected;
    return path + (filters ? '?' + filters : '') + hash;
  }
  return '/ai/channels?view=' + selected + (filters ? '&' + filters : '') + hash;
}

/** 解析历史或现行管理地址，保留书签中的筛选和锚点。 */
export function canonicalManageHref(href: string): string {
  const input = href.trim();
  if (input.startsWith('//') || input.includes('\\') || /^[a-z][a-z0-9+.-]*:/i.test(input)) return '/';
  const hashAt = input.indexOf('#');
  const hash = hashAt < 0 ? '' : input.slice(hashAt);
  const beforeHash = hashAt < 0 ? input : input.slice(0, hashAt);
  const queryAt = beforeHash.indexOf('?');
  const search = queryAt < 0 ? '' : beforeHash.slice(queryAt);
  const rawPath = queryAt < 0 ? beforeHash : beforeHash.slice(0, queryAt);
  const hadManagePrefix = /^\/?manage(?:\/|$)/.test(rawPath);
  const internalPath = rawPath.replace(/^\/?manage(?:\/|$)/, '/');
  if (internalPath.startsWith('//') || /(?:^|\/)\.{1,2}(?:\/|$)/.test(internalPath)) return '/';
  const path = ('/' + internalPath.replace(/^\//, '')).replace(/\/+$/, '') || '/';
  const fixedView = retiredChannelViews[path];
  const destination = fixedView
    ? '/ai/channels'
    : path === '/admin' && !hadManagePrefix
      ? '/ai/channels'
      : destinations[path] || path;
  if (destination === '/ai/channels') return channelHref(search, hash, fixedView);
  const [page, defaults] = destination.split('?');
  if (!defaults) return page + search + hash;
  const params = new URLSearchParams(search);
  for (const [key, value] of new URLSearchParams(defaults)) {
    if (!params.has(key)) params.append(key, value);
  }
  return page + '?' + params.toString() + hash;
}
