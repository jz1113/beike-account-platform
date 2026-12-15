import { expect, test } from './management-fixture';

test('高价值账号页面展示等级列并支持按等级导出', async ({ page }) => {
  await page.route('**/api/quark/**', (route) => {
    const { pathname } = new URL(route.request().url());
    if (pathname === '/api/quark/orgs') {
      return route.fulfill({
        json: {
          success: true,
          data: [{ id: 2, name: '思伯尔', kind: 'SUPPLIER', active: true }],
        },
      });
    }
    if (pathname === '/api/quark/high-value') {
      return route.fulfill({
        json: {
          success: true,
          data: [
            {
              id: 101,
              platform: '抖音',
              nickname: '头部测试达人',
              homepage: 'https://www.douyin.com/user/MS4wLjABAAAAtest01',
              urlKey: 'https://www.douyin.com/user/MS4wLjABAAAAtest01',
              externalId: 'MS4wLjABAAAAtest01',
              accountLevel: 'S',
              assignedOrgId: 2,
              assignedSupplier: '思伯尔',
              assignedAt: 1796192000000,
              note: '',
              updatedAt: 1796192000000,
            },
            {
              id: 102,
              platform: '小红书',
              nickname: '优质测试达人',
              homepage: 'https://www.xiaohongshu.com/user/profile/test02',
              urlKey: 'https://www.xiaohongshu.com/user/profile/test02',
              externalId: 'test02',
              accountLevel: 'A',
              assignedOrgId: 0,
              assignedSupplier: '',
              assignedAt: 0,
              note: '',
              updatedAt: 1796192000000,
            },
          ],
        },
      });
    }
    if (pathname === '/api/quark/high-value.xlsx') {
      return route.fulfill({
        status: 200,
        headers: {
          'content-type':
            'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet',
        },
        body: Buffer.from('PK\x03\x04'),
      });
    }
    return route.fulfill({ json: { success: true, data: [] } });
  });

  await page.goto('/manage/quark/highvalue');
  await expect(page.getByRole('columnheader', { name: '等级' })).toBeVisible();
  await expect(
    page
      .getByRole('row', { name: /头部测试达人/ })
      .getByText('S', { exact: true }),
  ).toBeVisible();
  await expect(
    page
      .getByRole('row', { name: /优质测试达人/ })
      .getByText('A', { exact: true }),
  ).toBeVisible();

  const exportReqPromise = page.waitForRequest((req) =>
    req.url().includes('/api/quark/high-value.xlsx'),
  );
  await page.getByRole('button', { name: '导出名单' }).click();
  const exportReq = await exportReqPromise;
  expect(exportReq.url()).toContain('/api/quark/high-value.xlsx');
});

test('终审工作台显示今日通过与今日驳回按钮并可查看每日机构排行', async ({
  page,
}) => {
  await page.route('**/api/quark/**', (route) => {
    const { pathname } = new URL(route.request().url());
    if (pathname === '/api/quark/orgs') {
      return route.fulfill({
        json: {
          success: true,
          data: [
            { id: 2, name: '思伯尔', kind: 'SUPPLIER', active: true },
            { id: 3, name: '星芒传媒', kind: 'SUPPLIER', active: true },
          ],
        },
      });
    }
    if (pathname === '/api/quark/groups') {
      return route.fulfill({ json: { success: true, data: [] } });
    }
    if (pathname === '/api/quark/settings') {
      return route.fulfill({
        json: {
          success: true,
          data: {
            minFollowersDouyin: 1000,
            minFollowersXiaohongshu: 1000,
            minFollowersBilibili: 1000,
            minWorks: 50,
          },
        },
      });
    }
    if (pathname === '/api/quark/reviews/filters') {
      return route.fulfill({
        json: { success: true, data: { total: 1, users: [], dates: [] } },
      });
    }
    if (pathname === '/api/quark/reviews/daily-stats') {
      return route.fulfill({
        json: {
          success: true,
          data: {
            date: '2026-12-02',
            approvedCount: 18,
            rejectedCount: 11,
            reviewedCount: 29,
            topRejectedOrg: {
              orgId: 3,
              orgName: '星芒传媒',
              approved: 4,
              rejected: 7,
              total: 11,
              approveRate: 36.4,
              rejectRate: 63.6,
              rejectShare: 63.6,
              approveShare: 22.2,
              topReasons: [{ reason: '粉丝数不符合要求', count: 5 }],
            },
            topApprovedOrg: {
              orgId: 2,
              orgName: '思伯尔',
              approved: 14,
              rejected: 4,
              total: 18,
              approveRate: 77.8,
              rejectRate: 22.2,
              rejectShare: 36.4,
              approveShare: 77.8,
              topReasons: [{ reason: '主页链接无法访问', count: 3 }],
            },
            orgs: [
              {
                orgId: 3,
                orgName: '星芒传媒',
                approved: 4,
                rejected: 7,
                total: 11,
                approveRate: 36.4,
                rejectRate: 63.6,
                rejectShare: 63.6,
                approveShare: 22.2,
                topReasons: [{ reason: '粉丝数不符合要求', count: 5 }],
              },
              {
                orgId: 2,
                orgName: '思伯尔',
                approved: 14,
                rejected: 4,
                total: 18,
                approveRate: 77.8,
                rejectRate: 22.2,
                rejectShare: 36.4,
                approveShare: 77.8,
                topReasons: [{ reason: '主页链接无法访问', count: 3 }],
              },
            ],
          },
        },
      });
    }
    if (pathname === '/api/quark/accounts') {
      return route.fulfill({
        json: {
          success: true,
          data: {
            items: [
              {
                id: 564539,
                orgId: 2,
                orgName: '思伯尔',
                platform: 'B站',
                nickname: 'Superhhhhhero',
                accountId: '3546939419265145',
                homepage: 'https://space.bilibili.com/3546939419265145',
                urlKey: 'https://space.bilibili.com/3546939419265145',
                followers: 24000,
                works: '217',
                category: '科普',
                reporter: '蔡',
                status: 'READY',
                reviewState: 'PENDING',
              },
            ],
            total: 1,
          },
        },
      });
    }
    return route.fulfill({
      json: { success: true, data: { items: [], total: 0 } },
    });
  });

  await page.goto('/manage/quark/review');
  const approveBtn = page.getByRole('button', { name: /今日通过账号数量/ });
  const rejectBtn = page.getByRole('button', { name: /今日驳回账号数量/ });
  await expect(approveBtn).toContainText('18');
  await expect(rejectBtn).toContainText('11');

  await rejectBtn.click();
  const modal = page.getByRole('dialog');
  await expect(modal.getByText('当日驳回最多机构')).toBeVisible();
  await expect(modal.getByText('星芒传媒').first()).toBeVisible();
  await expect(modal.getByText('驳回 7 条（占全天 63.6%）')).toBeVisible();
  await expect(modal.getByText('驳回最多', { exact: true })).toBeVisible();

  await modal.getByText('通过机构排行').click();
  await expect(
    modal.getByRole('columnheader', { name: '当日通过率' }),
  ).toBeVisible();
  await expect(
    modal.getByRole('columnheader', { name: '占当日通过比' }),
  ).toHaveCount(0);
  await expect(modal.getByText('77.8%')).toBeVisible();
  await expect(modal.getByText('36.4%')).toBeVisible();
});

test('终审工作台支持管理快捷驳回原因（添加、修改、删除并联动驳回提交）', async ({
  page,
}) => {
  let storedReasons = [
    '粉丝数不符合要求',
    '作品数不符合要求',
    '主页链接无法访问',
    '主页信息与提报不符',
    '账号内容不符合要求',
    '账号已注销或异常',
    '账号内容重复',
    '账号资料不完整',
  ];
  let lastSavedPayload: { reasons?: string[] } | undefined;

  await page.route('**/api/quark/**', async (route) => {
    const req = route.request();
    const { pathname } = new URL(req.url());
    if (pathname === '/api/quark/reject-reasons') {
      if (req.method() === 'PUT') {
        const body = req.postDataJSON() as { reasons?: string[] } | null;
        if (body) {
          lastSavedPayload = body;
        }
        if (Array.isArray(body?.reasons)) {
          storedReasons = body.reasons;
        }
        return route.fulfill({
          json: { success: true, data: { reasons: storedReasons } },
        });
      }
      return route.fulfill({
        json: { success: true, data: { reasons: storedReasons } },
      });
    }
    if (pathname === '/api/quark/orgs') {
      return route.fulfill({
        json: {
          success: true,
          data: [{ id: 2, name: '思伯尔', kind: 'SUPPLIER', active: true }],
        },
      });
    }
    if (pathname === '/api/quark/groups') {
      return route.fulfill({ json: { success: true, data: [] } });
    }
    if (pathname === '/api/quark/settings') {
      return route.fulfill({
        json: {
          success: true,
          data: {
            minFollowersDouyin: 1000,
            minFollowersXiaohongshu: 1000,
            minFollowersBilibili: 1000,
            minWorks: 50,
          },
        },
      });
    }
    if (pathname === '/api/quark/reviews/filters') {
      return route.fulfill({
        json: { success: true, data: { total: 1, users: [], dates: [] } },
      });
    }
    if (pathname === '/api/quark/reviews/daily-stats') {
      return route.fulfill({
        json: {
          success: true,
          data: {
            date: '2026-12-02',
            approvedCount: 0,
            rejectedCount: 0,
            reviewedCount: 0,
            orgs: [],
          },
        },
      });
    }
    if (pathname === '/api/quark/accounts') {
      return route.fulfill({
        json: {
          success: true,
          data: {
            items: [
              {
                id: 564540,
                orgId: 2,
                orgName: '思伯尔',
                platform: '小红书',
                nickname: '我是听安呀',
                accountId: '9654793793',
                homepage: 'https://www.xiaohongshu.com/user/profile/test9654',
                urlKey: 'https://www.xiaohongshu.com/user/profile/test9654',
                followers: 800,
                works: '30',
                category: '兴趣爱好',
                reporter: '蔡',
                status: 'READY',
                reviewState: 'PENDING',
              },
            ],
            total: 1,
          },
        },
      });
    }
    return route.fulfill({
      json: { success: true, data: { items: [], total: 0 } },
    });
  });

  await page.goto('/manage/quark/review');
  await page.getByRole('button', { name: /审核驳回/ }).click();

  const rejectDialog = page.getByRole('dialog', { name: '选择审核驳回原因' });
  await expect(rejectDialog).toBeVisible();

  await rejectDialog.getByRole('button', { name: '粉丝数不符合要求' }).click();
  await rejectDialog.getByRole('button', { name: '账号资料不完整' }).click();
  await expect(rejectDialog.getByText('已选 2 项')).toBeVisible();

  const manageBtn = rejectDialog.getByRole('button', {
    name: /管理快捷驳回原因/,
  });
  await expect(manageBtn).toBeVisible();
  await manageBtn.click();

  const manageDialog = page.getByRole('dialog', { name: '管理快捷驳回原因' });
  await expect(manageDialog).toBeVisible();

  // 1. 添加新原因
  await manageDialog
    .getByPlaceholder('输入新的快捷驳回原因，回车或点击添加（最多 40 字）')
    .fill('近期断更严重');
  await manageDialog.getByRole('button', { name: /添\s*加/ }).click();
  await expect(manageDialog.getByText('近期断更严重')).toBeVisible();

  // 2. 修改第一项原因
  const firstRow = manageDialog
    .getByRole('listitem')
    .filter({ hasText: '粉丝数不符合要求' });
  await firstRow.getByRole('button', { name: /修\s*改/ }).click();
  await manageDialog
    .locator('input[value="粉丝数不符合要求"]')
    .fill('粉丝量未达准入线');
  await manageDialog.getByRole('button', { name: /完\s*成/ }).click();
  await expect(manageDialog.getByText('粉丝量未达准入线')).toBeVisible();

  // 3. 删除「账号资料不完整」
  const deleteRow = manageDialog
    .getByRole('listitem')
    .filter({ hasText: '账号资料不完整' });
  await deleteRow.getByRole('button', { name: /删\s*除/ }).click();

  // 4. 保存并校验同步结果
  await manageDialog.getByRole('button', { name: /保\s*存/ }).click();
  await expect(manageDialog).toBeHidden();

  expect(lastSavedPayload?.reasons).toContain('粉丝量未达准入线');
  expect(lastSavedPayload?.reasons).toContain('近期断更严重');
  expect(lastSavedPayload?.reasons).not.toContain('账号资料不完整');
  expect(lastSavedPayload?.reasons).not.toContain('粉丝数不符合要求');

  await expect(
    rejectDialog.getByRole('button', { name: '粉丝量未达准入线' }),
  ).toBeVisible();
  await expect(
    rejectDialog.getByRole('button', { name: '近期断更严重' }),
  ).toBeVisible();
  await expect(
    rejectDialog.getByRole('button', { name: '账号资料不完整' }),
  ).toHaveCount(0);
  await expect(rejectDialog.getByText('已选 1 项')).toBeVisible();
  await expect(
    rejectDialog.getByText('将提交驳回原因：粉丝量未达准入线'),
  ).toBeVisible();
});

test('高价值账号表头全选可选中跨页全部账号并一次性派单', async ({ page }) => {
  const hvList = Array.from({ length: 30 }, (_, idx) => ({
    id: 2000 + idx,
    platform: '抖音',
    nickname: `跨页全选达人_${idx + 1}`,
    homepage: `https://www.douyin.com/user/hv_all_${idx + 1}`,
    urlKey: `https://www.douyin.com/user/hv_all_${idx + 1}`,
    externalId: `hv_all_${idx + 1}`,
    accountLevel: 'B',
    assignedOrgId: 0,
    assignedSupplier: '',
    assignedAt: 0,
    note: '',
    updatedAt: 1796192000000,
  }));
  let assignPayload: { ids?: number[]; orgId?: number } | null = null;

  await page.route('**/api/quark/**', async (route) => {
    const req = route.request();
    const { pathname } = new URL(req.url());
    if (pathname === '/api/quark/orgs') {
      return route.fulfill({
        json: {
          success: true,
          data: [
            { id: 2, name: '思伯尔', kind: 'SUPPLIER', active: true },
            { id: 3, name: '予安', kind: 'SUPPLIER', active: true },
          ],
        },
      });
    }
    if (pathname === '/api/quark/high-value') {
      return route.fulfill({ json: { success: true, data: hvList } });
    }
    if (pathname === '/api/quark/high-value/assign' && req.method() === 'POST') {
      assignPayload = JSON.parse(req.postData() || '{}');
      return route.fulfill({ json: { success: true, data: null } });
    }
    return route.fulfill({ json: { success: true, data: [] } });
  });

  await page.goto('/manage/quark/highvalue');
  await expect(
    page.getByText('跨页全选达人_1', { exact: true }),
  ).toBeVisible();

  await page.getByRole('checkbox', { name: '全选全部高价值账号' }).check();
  await expect(page.getByText('已选中 30 个高价值账号')).toBeVisible();

  // 未选供应商时阻止静默误派
  await page.getByRole('button', { name: '下发 / 改派到供应商' }).click();
  await expect(page.getByText('请先选择目标合作供应商')).toBeVisible();
  expect(assignPayload).toBeNull();

  // 选择供应商后提交全量 30 条 ID
  await page
    .locator('.ant-select')
    .filter({ hasText: '选择目标合作供应商' })
    .click();
  await page.getByTitle('予安').click();
  await page.getByRole('button', { name: '下发 / 改派到供应商' }).click();

  await expect.poll(() => assignPayload?.ids?.length ?? 0).toBe(30);
  expect((assignPayload as { orgId?: number } | null)?.orgId).toBe(3);
});

test('账号提报操作列包含修改按钮并支持修改所属机构', async ({ page }) => {
  let accountOrgId = 2;
  let accountOrgName = '予安';
  let updateOrgPayload: { orgId?: number; groupId?: number } | null = null;

  await page.route('**/api/quark/**', async (route) => {
    const req = route.request();
    const { pathname } = new URL(req.url());
    if (pathname === '/api/quark/orgs') {
      return route.fulfill({
        json: {
          success: true,
          data: [
            { id: 1, name: '贝壳', kind: 'BEIKE', active: true },
            { id: 2, name: '予安', kind: 'SUPPLIER', active: true },
            { id: 3, name: '思伯尔', kind: 'SUPPLIER', active: true },
          ],
        },
      });
    }
    if (pathname === '/api/quark/groups') {
      return route.fulfill({
        json: {
          success: true,
          data: [{ id: 11, orgId: 3, orgName: '思伯尔', name: '二组' }],
        },
      });
    }
    if (pathname === '/api/quark/accounts/summary') {
      return route.fulfill({ json: { success: true, data: { total: 1 } } });
    }
    if (pathname === '/api/quark/accounts') {
      return route.fulfill({
        json: {
          success: true,
          data: {
            items: [
              {
                id: 501,
                orgId: accountOrgId,
                orgName: accountOrgName,
                groupId: 0,
                groupName: '',
                platform: 'B站',
                nickname: '测试修改机构达人',
                accountId: 'bili_501',
                homepage: 'https://space.bilibili.com/501',
                followers: 12000,
                works: '137',
                category: '知识',
                reporter: '一组黄明阳',
                status: 'EXPORTED',
                reviewState: 'APPROVED',
                customerAuditStatus: '审核通过',
                customerLevel: 'B',
                createdAt: 1796192000000,
              },
            ],
            total: 1,
          },
        },
      });
    }
    if (
      pathname === '/api/quark/accounts/501/org' &&
      req.method() === 'PUT'
    ) {
      updateOrgPayload = JSON.parse(req.postData() || '{}');
      accountOrgId = Number(updateOrgPayload?.orgId || 3);
      accountOrgName = accountOrgId === 3 ? '思伯尔' : '予安';
      return route.fulfill({
        json: {
          success: true,
          data: { id: 501, orgId: accountOrgId, orgName: accountOrgName },
        },
      });
    }
    return route.fulfill({ json: { success: true, data: [] } });
  });

  await page.goto('/manage/quark/accounts');
  const row = page.getByRole('row', { name: /测试修改机构达人/ });
  await expect(row.getByRole('link', { name: '主页' })).toBeVisible();
  await expect(row.getByText('评级', { exact: true })).toBeVisible();
  await expect(row.getByText('记录', { exact: true })).toBeVisible();
  await expect(row.getByText('修改', { exact: true })).toBeVisible();

  await row.getByText('修改', { exact: true }).click();
  const modal = page.getByRole('dialog', { name: /修改所属机构/ });
  await expect(modal).toBeVisible();

  await modal.locator('.ant-select').first().click();
  await page.getByTitle('思伯尔').click();
  await modal.getByRole('button', { name: /确\s*定|提\s*交|保\s*存|OK/ }).click();

  await expect.poll(() => updateOrgPayload?.orgId ?? 0).toBe(3);
  await expect(modal).toBeHidden();
  await expect(row.getByText('思伯尔', { exact: true })).toBeVisible();
});
