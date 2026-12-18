// Manual pending_fix only. Never imported by a scheduled runner.
import assert from 'node:assert/strict';
import { readFile, realpath } from 'node:fs/promises';
import { createRequire } from 'node:module';
import { fileURLToPath } from 'node:url';

export const scenario = 'stop-paused-detail';

export function validateFixture(f, approval, now = Date.now()) {
  assert.equal(f.environment, 'devbox', 'Only an explicitly approved devbox is allowed');
  for (const key of ['approval_ref', 'approved_by', 'identity_receipt', 'ownership_receipt',
    'account_id', 'team_id', 'sandbox_id', 'sandbox_name', 'region',
    'console_revision', 'sandbox_revision', 'status_selector']) {
    assert.equal(typeof f[key], 'string', `Missing fixture field: ${key}`);
    assert.ok(f[key].trim(), `Empty fixture field: ${key}`);
  }
  assert.equal(approval, f.approval_ref, 'Explicit human approval reference must match the fixture');
  const expiry = Date.parse(f.expires_at);
  assert.ok(expiry > now && expiry - now <= 3600000, 'Fixture approval must expire within one hour');
  assert.match(f.sandbox_id, /^[a-zA-Z0-9_-]+$/);
  for (const key of ['console_url', 'api_url']) {
    const url = new URL(f[key]);
    assert.ok(url.protocol === 'https:' ||
      (url.protocol === 'http:' && ['localhost', '127.0.0.1'].includes(url.hostname)), 'Use HTTPS or loopback');
    assert.ok(!url.username && !url.password && !url.search && !url.hash, 'URLs cannot contain credentials or queries');
    assert.ok(!['console.superserve.ai', 'api.superserve.ai'].includes(url.hostname), 'Production is excluded');
    assert.equal(url.pathname, '/', 'Use an approved origin, without a path');
  }
  return f;
}

export function assertAPIState(body, id, status) {
  assert.equal(body.id, id, 'Inspection returned another sandbox');
  assert.equal(body.status, status, `Expected persisted sandbox status ${status}`);
}

export function assertDetail(s, f) {
  assert.equal(s.detailPath, `/sandboxes/${f.sandbox_id}`, 'Detail route changed');
  assert.equal(s.nameVisible, true, 'Sandbox name must remain visible');
  assert.equal(s.statusText.trim().toLowerCase(), 'paused', 'Detail status must truthfully show Paused');
  assert.equal(s.startEnabled, true, 'Start control must remain usable (do not click it)');
  assert.equal(s.actionsEnabled, true, 'More actions control must remain usable');
  assert.equal(s.errorVisible, false, 'Detail contains an error boundary or error toast');
  assert.equal(s.pageErrors, 0, 'Detail emitted a browser page error');
}

export async function reproduce({ page, inspect, fixture: f, emit = console.log }) {
  const errors = [];
  page.on('pageerror', () => errors.push(true));
  const detailURL = `${new URL(f.console_url).origin}/sandboxes/${f.sandbox_id}/`;
  const assertRoute = () => {
    const url = new URL(page.url());
    assert.equal(url.origin, new URL(f.console_url).origin, 'Console origin changed');
    assert.equal(url.pathname.replace(/\/$/, ''), `/sandboxes/${f.sandbox_id}`, 'Wrong detail route');
  };
  await page.goto(detailURL, { waitUntil: 'domcontentloaded', timeout: 30000 });
  assertRoute();
  assertAPIState(await inspect(), f.sandbox_id, 'active');
  await page.getByRole('heading', { name: f.sandbox_name, exact: true }).waitFor();
  const stop = page.getByRole('button', { name: 'Stop', exact: true });
  await stop.waitFor();
  assert.equal(await stop.isEnabled(), true, 'Stop must be enabled before the action');
  // One Stop only. No API pause fallback, retries, resume, create, or cleanup.
  await stop.click();
  let persisted;
  for (let i = 0; i < 12; i++) {
    persisted = await inspect();
    assert.equal(persisted.id, f.sandbox_id, 'Inspection returned another sandbox');
    if (persisted.status === 'paused') break;
    if (i < 11) await new Promise(resolve => setTimeout(resolve, 500));
  }
  emit(JSON.stringify({ scenario, phase: 'after-stop-api', at: new Date().toISOString(),
    status: persisted.status, browserPageErrors: errors.length }));
  assertAPIState(persisted, f.sandbox_id, 'paused');
  for (const phase of ['after-stop', 'after-reload']) {
    if (phase === 'after-reload') await page.reload({ waitUntil: 'domcontentloaded', timeout: 30000 });
    assertRoute();
    const status = page.locator(f.status_selector);
    await status.getByText('Paused', { exact: true }).or(status.filter({ hasText: /^Paused$/i })).first().waitFor();
    const start = page.getByRole('button', { name: /^(Start|Resume)$/ });
    const actions = page.getByRole('button', { name: 'More actions', exact: true });
    const snapshot = {
      detailPath: new URL(page.url()).pathname.replace(/\/$/, ''),
      nameVisible: await page.getByRole('heading', { name: f.sandbox_name, exact: true }).isVisible(),
      statusText: await status.innerText(),
      startEnabled: await start.isVisible() && await start.isEnabled(),
      actionsEnabled: await actions.isVisible() && await actions.isEnabled(),
      errorVisible: await page.locator('[data-sonner-toast][data-type="error"]').filter({ visible: true }).count() > 0 ||
        await page.getByText(/Cannot read properties|Something went wrong|Application error|Failed to pause sandbox/i).first().isVisible(),
      pageErrors: errors.length,
    };
    emit(JSON.stringify({ scenario, phase, at: new Date().toISOString(), ...snapshot }));
    assertDetail(snapshot, f);
    // Opening and dismissing the menu tests usability without another resource mutation.
    await actions.click();
    await page.getByRole('menuitem', { name: /Delete sandbox/i }).waitFor();
    await page.keyboard.press('Escape');
    assertAPIState(await inspect(), f.sandbox_id, 'paused');
  }
  emit('PASS: one UI Stop persisted paused state and left usable, truthful detail before and after reload; resume/persistence NOT RUN');
}

export async function run() {
  assert.equal(process.argv[2], scenario, `Explicit selection required: ${scenario}`);
  assert.ok(process.env.STOP_REPRO_FIXTURE, 'STOP_REPRO_FIXTURE must name a fresh human-approved fixture receipt');
  const f = validateFixture(JSON.parse(await readFile(process.env.STOP_REPRO_FIXTURE, 'utf8')),
    process.env.STOP_REPRO_APPROVAL);
  assert.ok(process.env.STOP_REPRO_API_KEY, 'STOP_REPRO_API_KEY must belong to the approved test team');
  const require = createRequire(import.meta.url);
  const { chromium } = require(process.env.PLAYWRIGHT_CORE_PATH || 'playwright-core');
  const browser = await chromium.connectOverCDP(
    process.env.VCOMPUTER_SHARED_CHROME_CDP_ADDRESS || 'http://127.0.0.1:59031', { noDefaults: true });
  let page;
  try {
    page = await browser.contexts()[0].newPage();
    page.setDefaultTimeout(15000);
    const inspect = async () => {
      const response = await fetch(`${new URL(f.api_url).origin}/sandboxes/${f.sandbox_id}`, {
        headers: { 'X-API-Key': process.env.STOP_REPRO_API_KEY },
        redirect: 'error', signal: AbortSignal.timeout(5000),
      });
      assert.equal(response.status, 200, 'Approved inspection endpoint must return HTTP 200');
      const body = await response.json();
      return { id: body.id, status: body.status }; // Never log tokens or the raw API response.
    };
    await reproduce({ page, inspect, fixture: f });
  } finally {
    if (page) await page.close();
    await browser.close(); // Disconnect; keep the shared Chrome and profile.
  }
}

if (process.argv[1] && await realpath(fileURLToPath(import.meta.url)) === await realpath(process.argv[1])) {
  run().catch(() => { console.error('FAIL/BLOCKED: Stop reproduction did not verify the correct outcome. Review sanitized phase evidence and fixture prerequisites.'); process.exitCode = 1; });
}
