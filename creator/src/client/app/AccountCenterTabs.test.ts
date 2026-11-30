import { createElement } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { expect, it, vi } from 'vitest';
import type { AuthUserSummary } from '@client/shared/api/authClient';
import { AccountOverviewTab } from './AccountCenterTabs';

function accountOverview(fields: Partial<AuthUserSummary>): string {
  return renderToStaticMarkup(createElement(AccountOverviewTab, {
    user: {
      id: 'test', email: '', nickname: '成员', status: 'active', workspaceId: 'test',
      activeKeyId: '', lastActiveAt: '', createdAt: '', ...fields,
    },
    onSwitchTab: vi.fn(), onClose: vi.fn(),
  }));
}

it('平台超管的项目及操作权限汇总显示一次', () => {
  const html = accountOverview({ role: 'admin', accountType: 'admin', deptAllProjects: true });
  expect(html.match(/全平台权限/g)).toHaveLength(1);
  expect(html).not.toMatch(/授权子项目|操作权限|数据提报与编辑|京东视频/);
});

it.each([
  { role: 'biz_lead', accountType: 'supplier', isSupplier: true, audit: false },
  { role: 'biz_auditor', accountType: 'internal', isSupplier: false, audit: true },
])('保留 $accountType 账号的授权明细', ({ audit, ...role }) => {
  const html = accountOverview({ ...role, deptAllProjects: true, allowedProjects: ['quark_account'] });
  expect(html).toContain('授权子项目');
  expect(html).toContain('夸克引入');
  expect(html).toContain('操作权限');
  expect(html).toContain('数据提报与编辑');
  expect(html.includes('运营终审与导出')).toBe(audit);
  expect(html).not.toContain('全平台权限');
});
