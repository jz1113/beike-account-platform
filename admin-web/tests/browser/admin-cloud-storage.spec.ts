import { expect, test } from './management-fixture';

type StorageConfigViewFixture = {
  enabled: boolean;
  persistResults: boolean;
  provider: 'tos' | 'oss' | 'qiniu';
  region: string;
  endpoint: string;
  bucketName: string;
  publicDomain: string;
  accessKeyId: string;
  hasSecret: boolean;
  maskedSecret: string;
  apiPrefix: string;
  materialsPrefix: string;
  jdPrefix: string;
  jdAssetsPrefix: string;
  zone: string;
  configured: boolean;
  source: 'server_config' | 'env' | 'none';
  updatedBy: string;
  updatedAt: number;
};

test('云存储表单适配宽窄屏，连通测试使用草稿并在保存后恢复配置', async ({
  page,
}) => {
  const probes: Record<string, unknown>[] = [];
  const saves: Record<string, unknown>[] = [];
  let serverConfig: StorageConfigViewFixture = {
    enabled: false,
    persistResults: false,
    provider: 'tos',
    region: 'cn-beijing',
    endpoint: 'https://tos-s3-cn-beijing.volces.com',
    bucketName: '',
    publicDomain: '',
    accessKeyId: '',
    hasSecret: false,
    maskedSecret: '',
    apiPrefix: 'seedance/',
    materialsPrefix: 'canvas-materials/',
    jdPrefix: '产出图文内容/',
    jdAssetsPrefix: '资产库/',
    zone: 'z2',
    configured: false,
    source: 'none',
    updatedBy: '',
    updatedAt: 0,
  };

  await page.route('**/api/**', (route) => {
    const path = new URL(route.request().url()).pathname;
    if (path === '/api/tech/storage/config') {
      if (route.request().method() === 'GET') {
        return route.fulfill({ json: { success: true, data: serverConfig } });
      }
      const body = route.request().postDataJSON() as Record<string, unknown>;
      saves.push(body);
      const nextSecret = String(body.secretAccessKey || '').trim();
      serverConfig = {
        ...serverConfig,
        enabled: Boolean(body.enabled),
        persistResults: Boolean(body.persistResults),
        provider: (body.provider as 'tos' | 'oss' | 'qiniu') || 'tos',
        region: String(body.region || 'cn-beijing'),
        endpoint: String(body.endpoint || ''),
        bucketName: String(body.bucketName || ''),
        publicDomain: String(body.publicDomain || ''),
        accessKeyId: String(body.accessKeyId || ''),
        hasSecret: Boolean(nextSecret || serverConfig.hasSecret),
        maskedSecret: nextSecret
          ? 'fixt****cret'
          : serverConfig.maskedSecret,
        apiPrefix: String(body.apiPrefix || 'seedance/'),
        materialsPrefix: String(body.materialsPrefix || 'canvas-materials/'),
        jdPrefix: String(body.jdPrefix || '产出图文内容/'),
        jdAssetsPrefix: String(body.jdAssetsPrefix || '资产库/'),
        zone: String(body.zone || 'z2'),
        configured: Boolean(body.bucketName && body.accessKeyId),
        source: 'server_config',
        updatedBy: '存储验收',
        updatedAt: Date.now(),
      };
      return route.fulfill({ json: { success: true, data: serverConfig } });
    }
    if (path === '/api/tech/storage/test') {
      const body = route.request().postDataJSON() as Record<string, unknown>;
      probes.push(body);
      return route.fulfill({
        json: {
          success: true,
          data: {
            ok: true,
            provider: String(body.provider || 'tos'),
            region: String(body.region || 'cn-beijing'),
            endpoint: String(body.endpoint || ''),
            bucketName: String(body.bucketName || ''),
            testUrl: 'https://cdn.example.test/healthcheck.txt',
          },
        },
      });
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
  const panel = page.getByRole('region', { name: '云端对象存储', exact: true });
  const location = panel.getByRole('region', { name: '存储位置' });
  const credentials = panel.getByRole('region', { name: '访问凭证' });
  const folders = panel.getByRole('region', { name: '目录前缀' });
  const upload = panel.getByRole('switch', { name: '启用云存储' });
  const endpoint = panel.getByLabel('接入点（Endpoint）');
  const bucket = panel.getByLabel(/存储桶名称/);
  const domain = panel.getByLabel(/公网 \/ CDN 域名/);
  const accessKey = panel.getByLabel(/AccessKey ID|Access Key/);
  const secret = panel.getByLabel(/SecretAccessKey|Secret Key/);
  const slimSync = panel.getByRole('button', { name: '瘦身并同步上云' });
  const probe = panel.getByRole('button', { name: '测试连通性' });
  const footer = panel.getByRole('button', { name: '保存存储配置' });
  await expect(panel).toBeVisible();

  const [top, left, right] = await Promise.all(
    [location, credentials, folders].map((section) => section.boundingBox()),
  );
  if (!top || !left || !right) throw new Error('未找到桌面存储表单分区');
  expect(left.y).toBeGreaterThanOrEqual(top.y + top.height - 1);
  expect(right.y).toBeGreaterThanOrEqual(top.y + top.height - 1);
  expect(right.y).toBeLessThan(left.y + left.height);
  expect(right.x).toBeGreaterThanOrEqual(left.x + left.width - 1);

  const [bucketBox, domainBox, endpointBox] = await Promise.all(
    [bucket, domain, endpoint].map((field) => field.boundingBox()),
  );
  if (!bucketBox || !domainBox || !endpointBox)
    throw new Error('未找到存储位置字段');
  expect(domainBox.x).toBeGreaterThanOrEqual(bucketBox.x + bucketBox.width);
  expect(Math.max(bucketBox.y, domainBox.y)).toBeLessThan(
    Math.min(bucketBox.y + bucketBox.height, domainBox.y + domainBox.height),
  );
  expect(endpointBox.y).toBeGreaterThanOrEqual(bucketBox.y + bucketBox.height);

  for (const field of [bucket, domain, accessKey]) {
    const width = await field.evaluate(
      (el) => el.getBoundingClientRect().width,
    );
    expect(width).toBeLessThanOrEqual(640);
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
  expect(actionsTop - fieldsBottom).toBeLessThan(90);

  await panel.getByText('阿里云 OSS', { exact: true }).click();
  await expect(endpoint).toHaveValue('');
  await endpoint.fill('https://oss.example.test');
  await bucket.fill('media-fixture');
  await domain.fill('https://cdn.example.test');
  await accessKey.fill('fixture-ak');
  await expect(secret).toHaveAttribute('type', 'password');
  await secret.fill('fixture-storage-secret');
  const passwordToggle = credentials.locator('.ant-input-password-icon');
  await passwordToggle.click();
  await expect(secret).toHaveAttribute('type', 'text');
  await passwordToggle.click();
  await expect(secret).toHaveAttribute('type', 'password');

  await panel.getByText('七牛云 Kodo', { exact: true }).click();
  await expect(endpoint).toBeHidden();
  await panel.getByRole('combobox', { name: /存储区域/ }).click();
  await page.getByText('华北-河北 (z1)', { exact: true }).click();
  await upload.click();
  await expect(upload).toBeChecked();

  await probe.click();
  await expect.poll(() => probes.length).toBe(1);
  expect(probes[0]).toMatchObject({
    enabled: true,
    persistResults: true,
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
  expect(
    await page.evaluate(() =>
      localStorage.getItem('storage_secret_access_key'),
    ),
  ).toBeNull();

  await footer.click();
  await expect.poll(() => saves.length).toBe(1);
  await expect
    .poll(() => page.evaluate(() => localStorage.getItem('storage_enabled')))
    .toBe('true');
  expect(
    await page.evaluate(() =>
      localStorage.getItem('storage_secret_access_key'),
    ),
  ).toBeNull();

  await page.reload();
  await expect(panel.getByRole('radio', { name: '七牛云 Kodo' })).toBeChecked();
  await expect(secret).toHaveAttribute('type', 'password');
  await expect(secret).toHaveValue('');
  await expect(credentials).toContainText('已配置');
  await expect(upload).toBeChecked();

  await panel.getByText('阿里云 OSS', { exact: true }).click();
  await expect(endpoint).toHaveValue('');
  await endpoint.fill('https://oss.example.test');
  await upload.click();
  await footer.click();
  await expect.poll(() => saves.length).toBe(2);
  expect(saves[1]).toMatchObject({
    enabled: false,
    provider: 'oss',
    endpoint: 'https://oss.example.test',
  });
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
    panel.getByText('火山引擎 TOS', { exact: true }),
    panel.getByText('阿里云 OSS', { exact: true }),
    panel.getByText('七牛云 Kodo', { exact: true }),
  ];
  const providerBoxes = await Promise.all(
    providerButtons.map((item) => item.boundingBox()),
  );
  for (let i = 0; i < providerBoxes.length - 1; i++) {
    const first = providerBoxes[i];
    const second = providerBoxes[i + 1];
    if (!first || !second) throw new Error('未找到移动端服务商切换按钮');
    expect(
      Math.abs(first.y + first.height / 2 - (second.y + second.height / 2)),
    ).toBeLessThan(2);
    expect(second.x).toBeGreaterThanOrEqual(first.x + first.width - 1);
  }
  const [saveBox, slimBox, probeBox] = await Promise.all(
    [footer, slimSync, probe].map((item) => item.boundingBox()),
  );
  if (!saveBox || !slimBox || !probeBox)
    throw new Error('未找到移动端底部操作按钮');
  expect(slimBox.y).toBeGreaterThanOrEqual(saveBox.y + saveBox.height - 1);
  expect(
    Math.abs(
      slimBox.y + slimBox.height / 2 - (probeBox.y + probeBox.height / 2),
    ),
  ).toBeLessThan(2);
  expect(probeBox.x).toBeGreaterThanOrEqual(slimBox.x + slimBox.width - 1);

  const [narrowTop, narrowMiddle, narrowBottom] = await Promise.all(
    [location, credentials, folders].map((section) => section.boundingBox()),
  );
  if (!narrowTop || !narrowMiddle || !narrowBottom)
    throw new Error('未找到移动端存储表单分区');
  expect(narrowMiddle.y).toBeGreaterThanOrEqual(
    narrowTop.y + narrowTop.height - 1,
  );
  expect(narrowBottom.y).toBeGreaterThanOrEqual(
    narrowMiddle.y + narrowMiddle.height - 1,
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
  const zone = panel.getByRole('combobox', { name: /存储区域/ });
  await expect(zone).toBeVisible();
  await expect(endpoint).toBeHidden();
  await panel.getByText('阿里云 OSS', { exact: true }).click();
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
