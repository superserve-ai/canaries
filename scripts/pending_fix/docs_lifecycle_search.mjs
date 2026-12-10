// Manual pending_fix only. No scheduled runner imports this module.
import assert from 'node:assert/strict';
import { createRequire } from 'node:module';
import { realpathSync } from 'node:fs';
import { fileURLToPath } from 'node:url';

export const scenario = 'docs-lifecycle-search';
export const origin = 'https://docs.superserve.ai';
export const expectedPath = '/sandbox/lifecycle';

export function lifecycleResult(results) {
  return results.find(result => {
    if (!result.visible) return false;
    try {
      const url = new URL(result.href, origin);
      return url.origin === origin && url.pathname === expectedPath;
    } catch { return false; }
  });
}

export function assertDiscoverable(results) {
  assert.ok(lifecycleResult(results),
    `Expected lifecycle search to expose ${origin}${expectedPath}; visible results: ${JSON.stringify(results)}`);
}

export async function run() {
  assert.equal(process.argv[2], scenario, `Explicit selection required: node ${process.argv[1]} ${scenario}`);
  const require = createRequire(import.meta.url);
  const { chromium } = require(process.env.PLAYWRIGHT_CORE_PATH || 'playwright-core');
  const browser = await chromium.connectOverCDP(
    process.env.VCOMPUTER_SHARED_CHROME_CDP_ADDRESS || 'http://127.0.0.1:59031', { noDefaults: true });
  let page;
  try {
    page = await browser.contexts()[0].newPage();
    page.setDefaultTimeout(15000);
    await page.goto(`${origin}/introduction`, { waitUntil: 'domcontentloaded', timeout: 30000 });
    await page.getByRole('button', { name: /search/i }).first().click();
    const dialog = page.getByRole('dialog');
    await dialog.getByRole('textbox').fill('lifecycle');
    // Wait for the expected result, not an arbitrary debounce delay. On failure,
    // retain the settled visible result list so a missing result fails truthfully.
    const dialogElement = await dialog.elementHandle();
    let waitError;
    try {
      await page.waitForFunction(({ root, expectedOrigin, path }) =>
        [...root.querySelectorAll('a')].some(link => {
          const url = new URL(link.href);
          return url.origin === expectedOrigin && url.pathname === path &&
            link.getClientRects().length > 0 && getComputedStyle(link).visibility !== 'hidden';
        }), { root: dialogElement, expectedOrigin: origin, path: expectedPath }, { timeout: 15000 });
    }
    catch (error) { waitError = error; }
    const results = await dialog.locator('a').evaluateAll(links => links.map(link => ({
      text: (link.textContent || '').trim(), href: link.href, rawHref: link.getAttribute('href'),
      visible: link.getClientRects().length > 0 && getComputedStyle(link).visibility !== 'hidden',
    })));
    console.log(JSON.stringify({ scenario, at: new Date().toISOString(), query: 'lifecycle', results }));
    assertDiscoverable(results);
    if (waitError) throw waitError;
    const match = lifecycleResult(results);
    const target = dialog.locator(`a[href=${JSON.stringify(match.rawHref)}]`).filter({ visible: true }).first();
    await target.click();
    await page.waitForURL(url => url.origin === origin && url.pathname === expectedPath);
    await page.getByRole('heading', { level: 1, name: 'Pause, resume, and delete' }).waitFor();
    console.log('PASS: lifecycle guide is discoverable and readable');
  } finally {
    if (page) await page.close();
    await browser.close(); // Disconnect only; preserve the shared context.
  }
}

if (process.argv[1] && realpathSync(fileURLToPath(import.meta.url)) === realpathSync(process.argv[1])) {
  run().catch(error => { console.error(error); process.exitCode = 1; });
}
