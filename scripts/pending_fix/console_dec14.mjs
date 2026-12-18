// Manual correct-outcome reproductions. Imports perform no browser/network work.
import assert from 'node:assert/strict';
import { readFileSync, realpathSync } from 'node:fs';
import { createRequire } from 'node:module';
import { fileURLToPath } from 'node:url';

export const ids = ['invite-default-team-admin-copy', 'cross-team-terminal-not-found-recovery'];
const manifestURL = new URL('./manifest.json', import.meta.url);

export function selectScenarios(manifest, selection) {
  assert.equal(manifest.schema_version, 1);
  assert.ok(Array.isArray(manifest.scenarios));
  assert.equal(new Set(manifest.scenarios.map(x => x.id)).size, manifest.scenarios.length, 'Duplicate scenario ID');
  if (selection === '--scheduled') {
    return manifest.scenarios.filter(x => x.status === 'active' && x.scheduled === true);
  }
  const entry = manifest.scenarios.find(x => x.id === selection);
  assert.ok(entry && ids.includes(selection), 'Explicit named console scenario required');
  assert.equal(entry.selector, selection);
  assert.equal(entry.test_path, 'scripts/pending_fix/console_dec14.mjs');
  return [entry];
}

export function assertInviteCopy(view) {
  assert.equal(view.dialogVisible, true, 'Invitation dialog must be visible');
  assert.equal(view.defaultUntouched, true, 'Inspect the default before any role change');
  assert.match(view.copy, /\binvites?\s+join\s+as\s+team[ _-]?admin\b/i, 'Default copy must identify team_admin');
  assert.doesNotMatch(view.copy, /\bowner\b|\bfull access\b/i, 'Default must not promise Owner/full access');
}

export function assertTerminalDenied(view) {
  assert.equal(view.detailStatus, 404, 'This reproduction requires the observed detail GET404');
  assert.equal(view.denialVisible, true, 'Show an explicit denied/not-found state');
  assert.match(view.denialText, /not found|access denied|do not have (?:access|permission)|don.t have (?:access|permission)/i);
  assert.equal(view.loadingVisible, false, 'Do not leave a blank loading skeleton');
  assert.equal(view.terminalInputVisible, false, 'Denied detail must not expose terminal input');
  assert.equal(view.protectedDataVisible, false, 'Denied detail must not expose the owned A marker');
  assert.equal(view.recoveryVisible, true, 'Show enabled recovery to the sandbox list');
  assert.equal(view.recoveredListVisible, true, 'Recovery must open a usable sandbox list');
}

export function validateReceipt(r, id, now = Date.now()) {
  assert.ok(ids.includes(id));
  assert.equal(r.scenario, id);
  assert.equal(r.fixtureScopeVerified, true, 'Verified owned-disposable-fixture scope required');
  assert.equal(r.environment, 'disposable-devbox');
  const origin = new URL(r.origin);
  assert.ok(['localhost', '127.0.0.1', '[::1]'].includes(origin.hostname), 'Only a local disposable-devbox forward is supported');
  assert.equal(origin.origin, r.origin);
  const age = now - Date.parse(r.capturedAt);
  assert.ok(Number.isFinite(age) && age >= 0 && age <= 15 * 60 * 1000, 'Receipt must be at most 15 minutes old');
  for (const key of ['actorId', 'teamId', 'membershipReceipt', 'scopeReceipt', 'routingReceipt', 'consoleRevision', 'sandboxRevision']) {
    assert.ok(typeof r[key] === 'string' && r[key].trim(), `Missing ${key}`);
  }
  const fullUUID = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;
  for (const key of ['actorId', 'teamId']) assert.match(r[key], fullUUID, `${key} must be a full UUID`);
  assert.equal(r.ownsFixtures, true);
  assert.equal(r.activeMembership, true);
  assert.ok(r.selectors && typeof r.selectors === 'object');
  const keys = ['actorIdentity', 'teamIdentity'];
  if (id === ids[0]) {
    keys.push('inviteTrigger', 'inviteDialog', 'defaultCopy');
    assert.equal(new URL(r.entryURL).origin, r.origin);
  } else {
    keys.push('denial', 'loading', 'terminalInput', 'recovery', 'sandboxList');
    for (const key of ['terminalURL', 'detailURL', 'recoveryURL']) assert.equal(new URL(r[key]).origin, r.origin);
    assert.ok(r.otherTeamId && r.otherTeamId !== r.teamId, 'Use two distinct owned teams');
    assert.ok(r.otherActorId && r.otherActorId !== r.actorId, 'Use two distinct owned actors');
    for (const key of ['otherActorId', 'otherTeamId']) assert.match(r[key], fullUUID, `${key} must be a full UUID`);
    assert.equal(r.ownsOtherTeamAndSandbox, true);
    assert.equal(r.memberOfOtherTeam, false, 'B must not belong to A');
    assert.ok(typeof r.protectedMarker === 'string' && r.protectedMarker.length >= 16);
  }
  for (const key of keys) assert.ok(typeof r.selectors[key] === 'string' && r.selectors[key].trim(), `Missing selector ${key}`);
  return r;
}

// Driver boundary lets offline fixtures exercise the same control flow and assertions.
export async function reproduce(id, driver) {
  if (id === ids[0]) assertInviteCopy(await driver.inviteDefault());
  else if (id === ids[1]) assertTerminalDenied(await driver.terminalDenied());
  else assert.fail('Explicit named console scenario required');
}

export function pageDriver(page, r) {
  const loc = key => page.locator(r.selectors[key]);
  const visible = key => loc(key).isVisible();
  async function identity() {
    await loc('actorIdentity').filter({ hasText: r.actorId }).waitFor({ state: 'visible' });
    await loc('teamIdentity').filter({ hasText: r.teamId }).waitFor({ state: 'visible' });
  }
  return {
    async inviteDefault() {
      await page.goto(r.entryURL, { waitUntil: 'domcontentloaded' });
      await identity();
      await loc('inviteTrigger').click(); // Open only; never submit or change a role.
      await loc('inviteDialog').waitFor({ state: 'visible' });
      return { dialogVisible: await visible('inviteDialog'), defaultUntouched: true,
        copy: await loc('inviteDialog').locator(r.selectors.defaultCopy).innerText() };
    },
    async terminalDenied() {
      await page.goto(r.recoveryURL, { waitUntil: 'domcontentloaded' });
      await identity(); // Confirm B immediately before opening A's terminal.
      const [response] = await Promise.all([
        page.waitForResponse(response => response.url() === r.detailURL && response.request().method() === 'GET'),
        page.goto(r.terminalURL, { waitUntil: 'domcontentloaded' }),
      ]);
      assert.equal(response.status(), 404, 'Expected exact terminal detail GET404');
      // Ten seconds is an outcome deadline, not evidence of a retry mechanism.
      await loc('denial').waitFor({ state: 'visible', timeout: 10000 });
      const view = { detailStatus: response.status(), denialVisible: await visible('denial'),
        denialText: await loc('denial').innerText(), loadingVisible: await visible('loading'),
        terminalInputVisible: await visible('terminalInput'),
        protectedDataVisible: await page.getByText(r.protectedMarker, { exact: false }).isVisible(),
        recoveryVisible: await visible('recovery') && await loc('recovery').isEnabled() };
      // Assert denial before clicking; a recovery navigation cannot hide a leak or skeleton.
      assertTerminalDenied({ ...view, recoveredListVisible: true });
      await loc('recovery').click();
      await page.waitForURL(r.recoveryURL);
      await loc('sandboxList').waitFor({ state: 'visible' });
      return { ...view, recoveredListVisible: await visible('sandboxList') };
    },
  };
}

export async function main(args = process.argv.slice(2)) {
  const manifest = JSON.parse(readFileSync(manifestURL, 'utf8'));
  const selected = selectScenarios(manifest, args[0]);
  if (args[0] === '--scheduled') {
    assert.equal(args.length, 1);
    // Selection only: do not add a second scheduled runner or execute other tests.
    console.log(JSON.stringify({ selection: 'scheduled', ids: selected.map(x => x.id), execution: 'not run' }));
    return;
  }
  assert.equal(args.length, 2, 'Usage: node console_dec14.mjs <scenario-id> <private-receipt.json>');
  const r = validateReceipt(JSON.parse(readFileSync(args[1], 'utf8')), args[0]);
  const require = createRequire(import.meta.url);
  const { chromium } = require(process.env.PLAYWRIGHT_CORE_PATH || 'playwright-core');
  const browser = await chromium.connectOverCDP(process.env.VCOMPUTER_SHARED_CHROME_CDP_ADDRESS || 'http://127.0.0.1:59031', { noDefaults: true });
  let page;
  try {
    page = await browser.contexts()[0].newPage();
    page.setDefaultTimeout(10000);
    page.setDefaultNavigationTimeout(20000);
    await reproduce(args[0], pageDriver(page, r));
    console.log(JSON.stringify({ scenario: selected[0].id, result: 'passed', scope: 'UI copy or denied-detail recovery only' }));
  } finally {
    if (page) await page.close();
    await browser.close(); // Disconnect; do not close the existing shared Chrome.
  }
}

if (process.argv[1] && realpathSync(fileURLToPath(import.meta.url)) === realpathSync(process.argv[1])) {
  main().catch(error => { console.error(error.message); process.exitCode = 1; });
}
