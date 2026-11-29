import { describe, expect, it } from 'vitest';
import { restoreWorkspaceTabs } from './workspaceTabs';

const origin = 'https://app.example';
const page = (path: string) => ({ id: `manage:${path}`, surface: 'manage' as const, href: path, managePath: path, title: path });
const chat = { id: 'chat:s1', surface: 'creator' as const, href: '/generate?session=s1', title: '未完成的对话', sessionId: 's1' };

describe('统一工作区页签', () => {
  it('清掉邮件设置标签，将旧用户管理书签恢复为部门与账号', () => {
    const legacy = { ...page('/admin/c-users'), href: '/manage/admin/c-users?page=2#account' };
    const result = restoreWorkspaceTabs([chat, page('/manage/admin/settings'), legacy], origin);
    expect(result).toEqual([chat, {
      id: 'manage:/admin/users', href: '/admin/users?page=2#account', managePath: '/admin/users',
      title: '部门与账号', iconKey: 'admin', surface: 'manage',
    }]);
  });

  it('把旧算力渠道标签合并到渠道与密钥，更新标签标题并保留筛选和锚点', () => {
    const legacy = { ...page('/manage/tech/ai/relay-channels'), title: '创作算力渠道', href: '/ai/relay-channels?provider=demo#credential' };
    const [restored] = restoreWorkspaceTabs([legacy], origin);
    expect(restored).toMatchObject({
      id: 'manage:/ai/channels', title: '渠道与密钥', iconKey: 'api',
      managePath: '/ai/channels', href: '/ai/channels?provider=demo#credential',
    });
    expect(restoreWorkspaceTabs([page('/ai/channels'), chat, legacy], origin)).toEqual([restored, chat]);
  });

  it('账单、卡密和云存储共用一个标签，模型、项目和操作日志仍可单独恢复', () => {
    const billing = { ...page('/tech/ai/billing-logs'), href: '/tech/ai/billing-logs?tab=keys#recent' };
    const keys = { ...page('/ai/keys'), href: '/ai/keys?view=billing&tab=list#batch' };
    expect(restoreWorkspaceTabs([billing], origin)[0].href).toBe('/ai/channels?view=billing#recent');
    const channel = page('/ai/channels');
    const merged = restoreWorkspaceTabs([
      billing, { ...channel, href: '/ai/channels?view=storage' }, keys,
      { ...channel, href: '/ai/channels?tab=models#pricing' }, { ...channel, href: '/ai/channels?tab=projects' },
      page('/manage/admin/logs'),
    ], origin);
    expect(merged.map(({ id, href }) => [id, href])).toEqual([
      ['manage:/ai/channels', '/ai/channels?view=keys&tab=list#batch'],
      ['manage:/ai/models', '/ai/models#pricing'], ['manage:/ai/projects', '/ai/projects'], ['manage:/admin/logs', '/admin/logs'],
    ]);
    expect(merged.slice(0, 3).map(tab => tab.title)).toEqual(['渠道与密钥', '模型与定价', '项目AI配置']);
  });

  it('迁移旧缓存并合并别名，保留历史参数、锚点、创作对话和排序', () => {
    const legacy = page('/manage/ali/quark/accounts');
    const current = page('/quark/accounts');
    const merged = restoreWorkspaceTabs([{ ...legacy, href: legacy.href + '?page=1' }, chat, { ...current, href: current.href + '?page=2#details' }, page('/rules/templates')], origin);
    expect(merged.map((tab) => tab.id)).toEqual(['manage:/quark/accounts', chat.id, 'manage:/rules/config']);
    expect(merged.map((tab) => tab.href)).toEqual(['/quark/accounts?page=2#details', chat.href, '/rules/config?tab=templates']);
    expect(restoreWorkspaceTabs([{ ...chat, href: '//outside.example' }, { ...current, managePath: '/ai/keys' }, page('/missing')], origin)).toEqual([]);
  });
});
