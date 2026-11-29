import { chromium, expect, test } from '@playwright/test';
import { resolve } from 'node:path';

const appOrigin = 'http://127.0.0.1:3000';
const billingURL = 'https://platform.openai.com/settings/organization/billing/overview';
const extensionId = 'hhaiegndfdgpfmhjeoifacpnlonkokll';

test('OpenAI balance extension reads only the API credits displayed on the official billing page', async () => {
  const extension = resolve('tools/extensions/openai-balance');
  const context = await chromium.launchPersistentContext('', {
    channel: 'chromium',
    args: [`--disable-extensions-except=${extension}`, `--load-extension=${extension}`],
  });
  try {
    let amount = '52.33美元';
    let billingLoads = 0;
    await context.route('**/*', route => {
      const url = route.request().url();
      if (url === `${appOrigin}/`) return route.fulfill({ contentType: 'text/html; charset=utf-8', body: '<h1>贝壳测试</h1>' });
      if (url === billingURL) {
        billingLoads++;
        return route.fulfill({
          contentType: 'text/html; charset=utf-8',
          body: `<main>
            <div>
              <span><span><font>API信用余额</font></span><svg></svg></span>
              <div>${amount}</div><p>Next grant: $99.87</p>
            </div>
            <section><h2>Wallet balance</h2><div>$31.17</div></section>
          </main>`,
        });
      }
      return route.abort();
    });

    const app = context.pages()[0] ?? await context.newPage();
    await app.goto(appOrigin);
    const existingBilling = await context.newPage();
    await existingBilling.goto(billingURL);
    await app.bringToFront();

    const requestBalance = () => app.evaluate(id => {
      const { chrome } = window as Window & { chrome: { runtime: {
        sendMessage: (id: string, message: { type: string }, callback: (response: unknown) => void) => void;
        lastError?: { message: string };
      } } };
      return new Promise<unknown>((resolve, reject) => {
        const runtime = chrome.runtime;
        runtime.sendMessage(id, { type: 'beike.openai.balance.read.v1' }, response => {
          if (runtime.lastError) reject(new Error(runtime.lastError.message));
          else resolve(response);
        });
      });
    }, extensionId);
    const first = await Promise.all([requestBalance(), requestBalance()]);
    expect(first).toEqual([{ status: 'ok', cents: 5233 }, { status: 'ok', cents: 5233 }]);
    expect(billingLoads).toBe(2);

    amount = '-$0.07';
    expect(await requestBalance()).toEqual({ status: 'ok', cents: -7 });
    expect(billingLoads).toBe(3);
    await expect.poll(() => context.pages().length).toBe(2);
    await expect(existingBilling.getByText('52.33美元')).toBeVisible();
  } finally {
    await context.close();
  }
});
