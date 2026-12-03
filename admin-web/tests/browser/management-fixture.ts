import { test as base } from '@playwright/test';

export { expect } from '@playwright/test';

export const test = base.extend({
  page: async ({ page, context }, use) => {
    await context.route('**/api/currentUser', (route) =>
      route.fulfill({
        json: {
          success: true,
          data: {
            userid: '123',
            name: '测试管理员',
            role: 'admin',
            access: 'admin',
            deptCode: 'platform',
            orgId: 1,
          },
        },
      }),
    );
    await use(page);
  },
});
