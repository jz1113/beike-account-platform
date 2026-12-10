import { describe, expect, it } from 'vitest';
import { canonicalManageHref } from './manageNavigation';

describe('管理地址兼容', () => {
  it.each([
    ['/manage/dashboard/workplace?mode=summary#cpu', '/?mode=summary#cpu'],
    ['/manage/ali/quark/accounts?track=pending#record', '/quark/accounts?track=pending#record'],
    ['/meituan/novel/reader?bookId=123&chapterId=22', '/novel/reader?bookId=123&chapterId=22'],
    ['/tech/ai/channels/', '/ai/channels'],
    ['/manage/ai/relay-channels?from=bookmark#model', '/ai/channels?from=bookmark#model'],
    ['/tech/ai/relay-channels/?source=a&source=b#quota', '/ai/channels?source=a&source=b#quota'],
    ['/admin/channels#account', '/ai/channels#account'],
    ['/tech/keys#registry', '/tech/platform?tab=registry#registry'],
    ['/tech/ai/keys', '/ai/channels?view=keys'],
    ['/manage/ai/keys?view=storage&tab=projects&tag=a&tag=b#codes', '/ai/channels?view=keys&tag=a&tag=b#codes'],
    ['/tech/commercial/?tab=list#codes', '/ai/channels?view=keys&tab=list#codes'],
    ['/tech/ai/billing-logs?view=keys&tab=keys&tab=list&status=all#recent', '/ai/channels?view=billing&tab=list&status=all#recent'],
    ['/ai/billing-logs?tab=keys', '/ai/channels?view=billing'],
    ['/manage/admin/logs?view=billing#event', '/admin/logs?view=billing#event'],
    ['/ai/channels?tab=keys&tag=a&tag=b#codes', '/ai/channels?view=keys&tag=a&tag=b#codes'],
    ['/ai/channels?tab=models&modality=video', '/ai/channels?view=models&modality=video'],
    ['/manage/tech/ai/channels?tab=projects#active', '/ai/projects#active'],
    ['/ai/channels?view=billing&tab=keys&tab=list#recent', '/ai/channels?view=billing&tab=list#recent'],
    ['/ai/channels?tab=list&view=storage#bucket', '/ai/channels?tab=list&view=storage#bucket'],
    ['/ai/channels?tab=keys&view=table', '/ai/channels'],
    ['/ai/channels?view=billing', '/ai/channels?view=billing'],
    ['/ai/gpu-logs?job=abc#tail', '/ai/channels?view=billing&job=abc#tail'],
    ['/ai/models?tab=list', '/ai/channels?view=models&tab=list'],
    ['/ai/models?sub=pricing', '/ai/channels?view=pricing'],
    ['/ai/models?sub=calculator', '/ai/channels?view=pricing'],
    ['/ai/channels?view=calculator', '/ai/channels?view=pricing'],
    ['/ai/projects?tab=keys', '/ai/projects?tab=keys'],
    ['/manage', '/'],
    ['/unknown', '/unknown'],
    ['/manage//external.example', '/'],
    ['/manage/../outside', '/'],
    ['/rules/templates?biz=quark&tag=1&tag=2#draft', '/rules/config?biz=quark&tag=1&tag=2&tab=templates#draft'],
    ['/rules/templates?tab=rules', '/rules/config?tab=rules'],
    ['/admin', '/ai/channels'],
    ['/admin/', '/ai/channels'],
    ['/admin?tab=keys#codes', '/ai/channels?view=keys#codes'],
    ['/manage/admin', '/admin/users'],
    ['/admin/users', '/admin/users'],
    ['/admin/logs?view=billing#event', '/admin/logs?view=billing#event'],
  ])('解析 %s', (original, expected) => {
    expect(canonicalManageHref(original)).toBe(expected);
    expect(canonicalManageHref(expected)).toBe(expected);
  });
});
