import { expect, test } from './management-fixture';

test('查询缺少粉丝数的账号后仍可切换视图和继续搜索', async ({ page }) => {
  const accounts = [
    { id: 1, nickname: '常规账号', accountId: 'regular', followers: 12345 },
    { id: 2, nickname: '历史账号', accountId: 'legacy', followers: null },
    { id: 3, nickname: '零粉丝账号', accountId: 'zero', followers: 0 },
  ].map((account) => ({
    ...account,
    works: '75',
    platform: '小红书',
    status: 'READY',
    reviewState: 'PENDING',
  }));
  await page.route('**/api/quark/**', (route) => {
    const { pathname, searchParams } = new URL(route.request().url());
    if (pathname === '/api/quark/accounts') {
      const keyword = searchParams.get('keyword');
      const items = keyword
        ? accounts.filter((a) => [a.nickname, a.accountId].includes(keyword))
        : accounts.slice(0, 1);
      return route.fulfill({
        json: { success: true, data: { items, total: items.length } },
      });
    }
    return route.fulfill({
      json: { success: true, data: pathname.endsWith('/summary') ? {} : [] },
    });
  });

  await page.goto('/manage/quark/accounts');
  await expect(page.getByRole('cell', { name: '12,345 / 75' })).toBeVisible();
  const search = page.getByPlaceholder('昵称 / ID / 提报人');
  await search.fill('历史账号');
  await page.getByRole('button', { name: /^查\s*询$/ }).click();
  await expect(
    page
      .getByRole('row', { name: /历史账号/ })
      .getByRole('cell', { name: '- / 75' }),
  ).toBeVisible();

  await page
    .getByRole('radiogroup')
    .getByRole('img', { name: 'appstore' })
    .click();
  const followers = page.getByText('粉丝量', { exact: true }).locator('..');
  await expect(followers.getByText('—', { exact: true })).toBeVisible();
  await search.fill('zero');
  await search.press('Enter');
  await expect(followers.getByText('0', { exact: true })).toBeVisible();

  await search.fill('无匹配账号');
  await search.press('Enter');
  await expect(
    page.getByText('当前筛选条件下没有匹配的提报账号'),
  ).toBeVisible();
});
