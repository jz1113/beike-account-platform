import { canonicalManageHref } from './manageNavigation';

export type UnifiedTabIconKey =
  | 'create'
  | 'canvas'
  | 'skills'
  | 'assets'
  | 'chat'
  | 'workplace'
  | 'quark'
  | 'meituan'
  | 'jd'
  | 'suppliers'
  | 'rules'
  | 'agi'
  | 'api'
  | 'admin';

export interface UnifiedWorkspaceTab {
  id: string;
  surface: 'creator' | 'manage';
  title: string;
  href: string;
  managePath?: string;
  creatorView?: string;
  homeMode?: 'generate' | 'canvas';
  sessionId?: string;
  iconKey?: UnifiedTabIconKey;
}

interface RouteMeta {
  title: string;
  iconKey?: UnifiedTabIconKey;
}

export const ROUTE_TAB_META: Record<string, RouteMeta> = {
  '/': { title: '工作台', iconKey: 'workplace' },
  '/quark/accounts': { title: '账号提报', iconKey: 'quark' },
  '/quark/review': { title: '终审工作台', iconKey: 'quark' },
  '/quark/distribution': { title: '客户评级校准', iconKey: 'quark' },
  '/quark/auth': { title: '夸克授权', iconKey: 'quark' },
  '/quark/highvalue': { title: '高价值账号', iconKey: 'quark' },
  '/quark/public-pool': { title: '公共账号池', iconKey: 'quark' },
  '/novel/books': { title: '书籍管理', iconKey: 'meituan' },
  '/novel/chapters': { title: '卷与章节', iconKey: 'meituan' },
  '/novel/reader': { title: '在线阅读', iconKey: 'meituan' },
  '/jd/graphic': { title: '京东图文', iconKey: 'jd' },
  '/jd/graphic/audit': { title: '图文质检', iconKey: 'jd' },
  '/jd/video': { title: '京东视频', iconKey: 'jd' },
  '/jd/video/audit': { title: '视频质检', iconKey: 'jd' },
  '/suppliers/orgs': { title: '合作机构', iconKey: 'suppliers' },
  '/suppliers/members': { title: '人员账号', iconKey: 'suppliers' },
  '/rules/config': { title: '规则与模板', iconKey: 'rules' },
  '/rules/databank': { title: '数据底库', iconKey: 'rules' },
  '/datacenter/skills': { title: 'Skill总控', iconKey: 'agi' },
  '/datacenter/materials': { title: 'AI知识库', iconKey: 'agi' },
  '/ai/channels': { title: '渠道与定价', iconKey: 'api' },
  '/ai/projects': { title: '项目AI配置', iconKey: 'api' },
  '/tech/platform': { title: '平台接口', iconKey: 'api' },
  '/admin/users': { title: '部门与账号', iconKey: 'admin' },
  '/admin/logs': { title: '操作日志', iconKey: 'admin' },
};

const CREATOR_PATHS = new Set(['/home', '/canvas', '/generate', '/skills', '/skill', '/library', '/assets']);

/** 两个工作区读取同一份标签，兼容旧书签并把同一管理页面合并。 */
export function restoreWorkspaceTabs(value: unknown, origin: string): UnifiedWorkspaceTab[] {
  if (!Array.isArray(value)) return [];
  const tabs = new Map<string, UnifiedWorkspaceTab>();
  for (const item of value) {
    if (typeof item?.id !== 'string' || !item.id || typeof item.title !== 'string' ||
        typeof item.href !== 'string' || !item.href.startsWith('/') ||
        item.href.startsWith('//') || item.href.includes('\\')) continue;
    let url: URL;
    try { url = new URL(item.href, origin); } catch { continue; }
    if (url.origin !== origin) continue;
    if (item.surface === 'creator' && CREATOR_PATHS.has(url.pathname) &&
        (item.sessionId === undefined || typeof item.sessionId === 'string')) {
      tabs.set(item.id, item);
      continue;
    }
    if (item.surface !== 'manage' || typeof item.managePath !== 'string') continue;
    const href = canonicalManageHref(url.pathname + url.search + url.hash);
    const managePath = new URL(href, origin).pathname;
    const storedPath = new URL(canonicalManageHref(item.managePath), origin).pathname;
    if (!Object.hasOwn(ROUTE_TAB_META, managePath)) continue;
    // 很早的管理页在同一路径用 tab 切换模型、项目与卡密，旧缓存的 managePath 只有路径。
    if (storedPath !== managePath && storedPath !== new URL(canonicalManageHref(url.pathname), origin).pathname) continue;
    const id = `manage:${managePath}`;
    const meta = managePath === '/ai/channels' || managePath === '/admin/users' || storedPath !== managePath
      ? ROUTE_TAB_META[managePath] : undefined;
    tabs.set(id, { ...item, ...meta, id, href, managePath });
  }
  return [...tabs.values()];
}
