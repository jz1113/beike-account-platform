import { expect, test } from './management-fixture';

test('云存储表单适配宽窄屏，连通测试使用草稿并在保存后恢复配置', async ({
  page,
}) => {
  const probes: Record<string, unknown>[] = [];
  await page.route('**/api/**', (route) => {
    const path = new URL(route.request().url()).pathname;
    if (path === '/api/assets/storage/test') {
      probes.push(route.request().postDataJSON().config);
      return route.fulfill({ json: { success: true } });
    }
    if (path === '/api/currentUser') {
      return route.fulfill({
        json: {
          success: true,
          data: {
            userid: '123',
            name: '存储验收',
            role: 'admin',
            access: 'admin',
            deptCode: 'platform',
            orgId: 1,
          },
        },
      });
    }
    return route.fulfill({ json: { success: true, data: [] } });
  });

  await page.setViewportSize({ width: 1600, height: 900 });
  await page.goto('/manage/ai/channels?view=storage');
  const panel = page.getByRole('region', { name: '云端存储', exact: true });
  const location = panel.getByRole('region', { name: '存储位置' });
  const credentials = panel.getByRole('region', { name: '访问凭证' });
  const folders = panel.getByRole('region', { name: '上传目录' });
  const upload = panel.getByRole('switch', { name: '自动上传' });
  const endpoint = panel.getByLabel('接入点（Endpoint）');
  const bucket = panel.getByLabel('存储空间（Bucket）');
  const domain = panel.getByLabel('公网访问域名');
  const accessKey = panel.getByLabel('AccessKey ID');
  const probe = panel.getByRole('button', { name: '测试上传连通性' });
  const footer = panel.getByRole('button', { name: '保存存储配置' });
  await expect(panel).toBeVisible();
  const [top, left, right] = await Promise.all(
    [location, credentials, folders].map((section) => section.boundingBox()),
  );
  if (!top || !left || !right) throw new Error('未找到桌面存储表单分区');
  expect(left.y).toBeGreaterThanOrEqual(top.y + top.height);
  expect(right.y).toBeGreaterThanOrEqual(top.y + top.height);
  expect(right.y).toBeLessThan(left.y + left.height);
  expect(right.x).toBeGreaterThanOrEqual(left.x + left.width);
  const [bucketBox, endpointBox, domainBox] = await Promise.all(
    [bucket, endpoint, domain].map((field) => field.boundingBox()),
  );
  if (!bucketBox || !endpointBox || !domainBox)
    throw new Error('未找到存储位置字段');
  expect(endpointBox.x).toBeGreaterThanOrEqual(bucketBox.x + bucketBox.width);
  expect(domainBox.x).toBeGreaterThanOrEqual(endpointBox.x + endpointBox.width);
  const locationFields = [bucketBox, endpointBox, domainBox];
  expect(Math.max(...locationFields.map((field) => field.y))).toBeLessThan(
    Math.min(...locationFields.map((field) => field.y + field.height)),
  );
  for (const field of [bucket, endpoint, domain, accessKey]) {
    const width = await field.evaluate(
      (el) => el.getBoundingClientRect().width,
    );
    expect(width).toBeLessThanOrEqual(560);
  }
  const panelHeight = () =>
    panel.evaluate((el) => el.getBoundingClientRect().height);
  const desktopHeight = await panelHeight();
  await page.setViewportSize({ width: 1600, height: 1100 });
  await expect
    .poll(async () => Math.abs((await panelHeight()) - desktopHeight))
    .toBeLessThan(2);
  const fieldsBottom = await panel
    .getByRole('textbox')
    .evaluateAll((fields) =>
      Math.max(...fields.map((field) => field.getBoundingClientRect().bottom)),
    );
  const actionsTop = await footer.evaluate(
    (el) => el.getBoundingClientRect().top,
  );
  expect(actionsTop - fieldsBottom).toBeGreaterThanOrEqual(0);
  expect(actionsTop - fieldsBottom).toBeLessThan(80);
  await endpoint.fill('https://oss.example.test');
  await bucket.fill('media-fixture');
  await domain.fill('https://cdn.example.test');
  await accessKey.fill('fixture-ak');
  const secret = panel.getByLabel('AccessKey Secret');
  await expect(secret).toHaveAttribute('type', 'password');
  await secret.fill('fixture-storage-secret');
  await credentials.getByRole('button', { name: '显示' }).click();
  await expect(secret).toHaveAttribute('type', 'text');
  await credentials.getByRole('button', { name: '隐藏' }).click();
  await expect(secret).toHaveAttribute('type', 'password');
  await panel.getByText('七牛云 Kodo', { exact: true }).click();
  await expect(endpoint).toBeHidden();
  await panel.getByRole('combobox', { name: '存储区域（Zone）' }).click();
  await page.getByText('华北-河北 (z1)', { exact: true }).click();
  await upload.click();
  await expect(upload).toBeChecked();

  await probe.click();
  await expect.poll(() => probes.length).toBe(1);
  expect(probes[0]).toMatchObject({
    enabled: true,
    persistResults: false,
    provider: 'qiniu',
    zone: 'z1',
    endpoint: 'https://upload-z1.qiniup.com',
    bucketName: 'media-fixture',
    accessKeyId: 'fixture-ak',
    secretAccessKey: 'fixture-storage-secret',
  });
  expect(
    await page.evaluate(() => localStorage.getItem('storage_enabled')),
  ).toBeNull();

  await panel.getByRole('button', { name: '保存存储配置' }).click();
  await expect
    .poll(() => page.evaluate(() => localStorage.getItem('storage_enabled')))
    .toBe('true');
  await page.reload();
  await expect(panel.getByRole('radio', { name: '七牛云 Kodo' })).toBeChecked();
  await expect(panel.getByLabel('Secret Key (SK)')).toHaveAttribute(
    'type',
    'password',
  );
  await expect(upload).toBeChecked();
  await panel.getByText('阿里云 OSS / S3 兼容', { exact: true }).click();
  await expect(endpoint).toHaveValue('https://oss.example.test');
  await upload.click();
  await panel.getByRole('button', { name: '保存存储配置' }).click();
  await expect
    .poll(() => page.evaluate(() => localStorage.getItem('storage_enabled')))
    .toBe('false');

  await page.setViewportSize({ width: 390, height: 844 });
  await expect
    .poll(() =>
      panel
        .locator('form')
        .evaluate((el) => innerWidth - el.getBoundingClientRect().width),
    )
    .toBeLessThanOrEqual(60);
  const providerButtons = [
    panel.getByText('阿里云 OSS / S3 兼容', { exact: true }),
    panel.getByText('七牛云 Kodo', { exact: true }),
  ];
  for (const pair of [providerButtons, [probe, footer]]) {
    const [first, second] = await Promise.all(
      pair.map((item) => item.boundingBox()),
    );
    if (!first || !second) throw new Error('未找到移动端同行控件');
    expect(
      Math.abs(first.y + first.height / 2 - (second.y + second.height / 2)),
    ).toBeLessThan(2);
    expect(second.x).toBeGreaterThanOrEqual(first.x + first.width - 1);
  }
  const [narrowTop, narrowMiddle, narrowBottom] = await Promise.all(
    [location, credentials, folders].map((section) => section.boundingBox()),
  );
  if (!narrowTop || !narrowMiddle || !narrowBottom)
    throw new Error('未找到移动端存储表单分区');
  expect(narrowMiddle.y).toBeGreaterThanOrEqual(narrowTop.y + narrowTop.height);
  expect(narrowBottom.y).toBeGreaterThanOrEqual(
    narrowMiddle.y + narrowMiddle.height,
  );
  await expect
    .poll(() =>
      panel.evaluate(
        (el) =>
          el.scrollWidth <= el.clientWidth &&
          el.getBoundingClientRect().right <= innerWidth &&
          document.documentElement.scrollWidth <= innerWidth,
      ),
    )
    .toBe(true);
  await panel.getByText('七牛云 Kodo', { exact: true }).click();
  const zone = panel.getByRole('combobox', { name: '存储区域（Zone）' });
  await expect(zone).toBeVisible();
  await expect(endpoint).toBeHidden();
  await panel.getByText('阿里云 OSS / S3 兼容', { exact: true }).click();
  await expect(endpoint).toBeVisible();
  for (const control of [
    bucket,
    endpoint,
    domain,
    secret,
    upload,
    probe,
    footer,
  ]) {
    const fitsViewport = await control.evaluate((el) => {
      const { left, right, width } = el.getBoundingClientRect();
      return left >= 0 && right <= innerWidth && width > 0;
    });
    expect(fitsViewport).toBe(true);
  }
});
