import { expect, test } from './management-fixture';

for (const role of ['admin', 'biz_lead'] as const) {
  const isAdmin = role === 'admin';
  test(`账号与安全显示${isAdmin ? '超管的全平台权限' : '机构主管的授权明细'}`, async ({
    page,
  }) => {
    const account = {
      userid: '321',
      username: 'finance-team',
      name: '权限验收',
      nickname: '权限验收',
      role,
      access: role,
      orgId: isAdmin ? 0 : 2,
      orgName: isAdmin ? '' : '合作机构',
      deptCode: isAdmin ? 'platform' : 'supplier',
      isSupplier: !isAdmin,
      allowedProjects: ['quark_account'],
      bizLine: isAdmin ? 'ALL' : 'quark_supplier',
      deptAllProjects: true,
      yuntuEnabled: isAdmin,
    };
    await page.route('**/api/**', (route) => {
      const path = new URL(route.request().url()).pathname;
      let data: unknown = { items: [], total: 0 };
      if (path === '/api/currentUser' || path === '/api/auth/profile')
        data = account;
      if (path.endsWith('/orgs') || path.endsWith('/groups')) data = [];
      return route.fulfill({ json: { success: true, data } });
    });
    await page.goto('/manage/quark/accounts');
    await page.locator('.beike-nav-account-name').click();
    await page.getByRole('button', { name: /个人中心/ }).click();
    const dialog = page.getByRole('dialog', { name: '个人中心' });
    await dialog.getByText('账号与安全', { exact: true }).click();
    if (isAdmin) {
      await expect(dialog.getByText('全平台权限', { exact: true })).toHaveCount(
        1,
      );
      await expect(dialog.getByText('授权子项目', { exact: true })).toHaveCount(
        0,
      );
      await expect(dialog.getByText('操作权限', { exact: true })).toHaveCount(
        0,
      );
    } else {
      await expect(
        dialog.getByText('授权子项目', { exact: true }),
      ).toBeVisible();
      await expect(dialog.getByText('操作权限', { exact: true })).toBeVisible();
      await expect(
        dialog.getByText('阿里业务部 · 夸克引入（合作机构）'),
      ).toBeVisible();
      await expect(dialog.getByText('数据提报与编辑')).toBeVisible();
      await expect(dialog.getByText('运营终审与导出')).toHaveCount(0);
      await expect(dialog.getByText('全平台权限')).toHaveCount(0);
    }
  });
}
