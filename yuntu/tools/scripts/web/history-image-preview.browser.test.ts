import type { Page } from '@playwright/test';
import { expect, test } from './browser-fixtures';

const portrait = { id: 'portrait', prompt: '竖幅海报', resultUrl: '/inspirations/insp_13.jpg' };
const landscape = { id: 'landscape', prompt: '粉色少女三视图', resultUrl: '/inspirations/neon-car/5.png' };

async function openDetail(page: Page, portraitUrl = portrait.resultUrl) {
  const tasks = [{ ...portrait, resultUrl: portraitUrl }, landscape].map((item, index) => ({
    ...item, status: 'SUCCESS', mediaType: 'image', createdAt: Date.now() - index * 60_000,
  }));
  await page.route('**/api/assets/tasks?*', route => route.fulfill({ json: { success: true, total: tasks.length, tasks } }));
  await page.addInitScript(() => localStorage.setItem('beike_theme', 'dark'));
  await page.goto('/history');
  await page.getByRole('button', { name: '预览：' + portrait.prompt, exact: true }).click();
  return {
    detail: page.getByRole('dialog', { name: '图片预览', exact: true }),
    enlarged: page.getByRole('dialog', { name: '查看大图', exact: true }),
  };
}

test('enlarges the current history image and returns to its detail without navigating the gallery', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  const { detail, enlarged } = await openDetail(page);
  await detail.getByRole('button', { name: /^下一张/ }).click();
  await expect(detail.getByRole('button', { name: '关闭预览', exact: true })).toHaveCount(0);
  await expect(detail.getByRole('button', { name: '复用生成参数', exact: true })).toHaveCount(0);
  const image = detail.getByRole('img', { name: landscape.prompt, exact: true });
  await expect(detail.getByText('2 / 2', { exact: true })).toHaveCount(0);
  await expect.poll(() => image.evaluate((img: HTMLImageElement) => img.naturalWidth)).toBeGreaterThan(0);
  const initial = await image.boundingBox();
  await page.mouse.click(initial!.x + initial!.width / 2, initial!.y + initial!.height / 2);
  const fullImage = enlarged.getByRole('img', { name: landscape.prompt, exact: true });
  await expect(fullImage).toBeInViewport({ ratio: 1 });
  await expect.poll(() => fullImage.evaluate((img: HTMLImageElement) => img.naturalWidth)).toBeGreaterThan(1000);
  const full = await fullImage.boundingBox();
  const close = await enlarged.getByRole('button', { name: '关闭预览', exact: true }).boundingBox();
  expect(close!.y + close!.height).toBeLessThanOrEqual(full!.y);
  expect(full!.width).toBeGreaterThan(initial!.width);
  expect(full!.height).toBeGreaterThan(initial!.height);
  await page.screenshot({ path: test.info().outputPath('history-image-desktop.png'), animations: 'disabled' });
  await page.keyboard.press('ArrowLeft');
  await page.keyboard.press('Escape');
  await expect(enlarged).toBeHidden();
  const trigger = detail.getByRole('button', { name: '查看大图', exact: true });
  await expect(trigger).toBeFocused();
  await expect(image).toBeVisible();
  await trigger.press('Enter');
  await expect(enlarged).toBeVisible();
  await page.mouse.click(4, 4);
  await expect(enlarged).toBeHidden();
  await expect(image).toBeVisible();
  await page.keyboard.press('Escape');
  await expect(detail).toBeHidden();
  await expect(page.getByRole('button', { name: '预览：' + landscape.prompt, exact: true })).toBeVisible();
});

test.describe('touchscreen history image detail', () => {
  test.use({ viewport: { width: 390, height: 844 }, hasTouch: true });

  test('fits the portrait image and returns to the same detail by tapping the image or close', async ({ page }) => {
    const remote = 'https://history-fixture.invalid/portrait.png';
    let releaseOriginal!: () => void;
    const originalReady = new Promise<void>(resolve => { releaseOriginal = resolve; });
    await page.route('**/api/system/proxy-image?*', async route => {
      const params = new URL(route.request().url()).searchParams;
      expect(params.get('url')).toBe(remote);
      if (params.has('w')) return route.fulfill({ path: 'src/client/public/inspirations/thumbnails/gen_royal_cat.jpg' });
      await originalReady;
      return route.fulfill({ path: 'src/client/public/inspirations/gen_royal_cat.png' });
    });
    const { detail, enlarged } = await openDetail(page, remote);
    const trigger = detail.getByRole('button', { name: '查看大图', exact: true });
    await trigger.tap();
    const fullImage = enlarged.getByRole('img', { name: portrait.prompt, exact: true });
    try {
      await expect(fullImage).toBeInViewport({ ratio: 1 });
      await expect.poll(() => fullImage.evaluate((img: HTMLImageElement) => img.naturalWidth)).toBe(768);
    } finally {
      releaseOriginal();
    }
    await expect.poll(() => fullImage.evaluate((img: HTMLImageElement) => img.naturalWidth)).toBe(2480);
    await expect(fullImage).toBeInViewport({ ratio: 1 });
    const close = enlarged.getByRole('button', { name: '关闭预览', exact: true });
    await expect(close).toBeInViewport({ ratio: 1 });
    await page.screenshot({ path: test.info().outputPath('history-image-mobile.png'), animations: 'disabled' });
    await fullImage.tap();
    await expect(enlarged).toBeHidden();
    await expect(detail.getByRole('img', { name: portrait.prompt, exact: true })).toBeVisible();
    await trigger.tap();
    await close.tap();
    await expect(enlarged).toBeHidden();
    await expect(detail.getByRole('img', { name: portrait.prompt, exact: true })).toBeVisible();
  });
});
