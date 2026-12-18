import test from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync, mkdtempSync, symlinkSync, rmSync } from 'node:fs';
import { spawnSync } from 'node:child_process';
import { join } from 'node:path';
import { fileURLToPath } from 'node:url';
import { ids, selectScenarios, assertInviteCopy, assertTerminalDenied, validateReceipt, reproduce, pageDriver } from './console_dec14.mjs';

const manifest = JSON.parse(readFileSync(new URL('./manifest.json', import.meta.url)));
const invite = { dialogVisible: true, defaultUntouched: true, copy: 'Invites join as Team Admin' };
const denied = { detailStatus: 404, denialVisible: true, denialText: 'Sandbox not found', loadingVisible: false,
  terminalInputVisible: false, protectedDataVisible: false, recoveryVisible: true, recoveredListVisible: true };
const now = Date.parse('2026-12-14T13:45:00Z');
function receipt(id = ids[0]) {
  return { scenario: id, fixtureScopeVerified: true, environment: 'disposable-devbox', origin: 'http://localhost:3000',
    capturedAt: '2026-12-14T13:44:00Z', actorId: '00000000-0000-4000-8000-00000000000b', teamId: '10000000-0000-4000-8000-00000000000b', routingReceipt: 'owned devbox forwarding receipt',
    membershipReceipt: 'verified active B membership, no A membership', scopeReceipt: 'verified owned disposable fixtures within authorized QA scope',
    consoleRevision: 'fixture-console', sandboxRevision: 'fixture-sandbox', ownsFixtures: true, activeMembership: true,
    entryURL: 'http://localhost:3000/settings/team', terminalURL: 'http://localhost:3000/sandbox/owned-A/terminal',
    detailURL: 'http://localhost:3000/api/sandboxes/owned-A', recoveryURL: 'http://localhost:3000/sandboxes',
    otherTeamId: '10000000-0000-4000-8000-00000000000a', otherActorId: '00000000-0000-4000-8000-00000000000a', ownsOtherTeamAndSandbox: true, memberOfOtherTeam: false,
    protectedMarker: 'owned-A-private-marker', selectors: Object.fromEntries(['actorIdentity', 'teamIdentity', 'inviteTrigger',
      'inviteDialog', 'defaultCopy', 'denial', 'loading', 'terminalInput', 'recovery', 'sandboxList'].map(k => [k, `#${k}`])) };
}

test('both stable IDs select pending entries with canonical Nimbus ownership', () => {
  for (const [index, id] of ids.entries()) {
    const [entry] = selectScenarios(manifest, id);
    assert.equal(entry.status, 'pending_fix');
    assert.equal(entry.scheduled, false);
    assert.match(entry.issue_url, new RegExp(`/SS-${940 + index}/`));
    assert.equal(entry.owner, 'Nimbus (7123cba0-9552-4c46-a7f4-9e2bf5b831eb)');
    assert.match(entry.activation_status, /human final approval/);
  }
});
test('scheduled selection excludes pending even if scheduled flag drifts', () => {
  const active = { id: 'existing-active', status: 'active', scheduled: true };
  const pending = manifest.scenarios.map(x => ({ ...x, scheduled: true }));
  assert.deepEqual(selectScenarios({ schema_version: 1, scenarios: [active, ...pending,
    { id: 'unscheduled-active', status: 'active', scheduled: false }] }, '--scheduled'), [active]);
  assert.deepEqual(selectScenarios(manifest, '--scheduled'), []);
});
test('missing, unknown and duplicate selection fail closed', () => {
  for (const id of [undefined, '', 'stop-paused-detail', 'wrong']) assert.throws(() => selectScenarios(manifest, id));
  assert.throws(() => selectScenarios({ ...manifest, scenarios: [...manifest.scenarios, manifest.scenarios[0]] }, ids[0]), /Duplicate/);
});
test('correct default team_admin copy passes without asserting accepted grant', async () => {
  for (const copy of ['Invites join as Team Admin', 'Invites join as team_admin', 'Invites join as team-admin']) {
    await reproduce(ids[0], { inviteDefault: async () => ({ ...invite, copy }) });
  }
});
test('observed Owner copy fails the customer expectation', async () => {
  await assert.rejects(reproduce(ids[0], { inviteDefault: async () => ({ ...invite, copy: 'Invites join as Owner with full access' }) }), /team_admin/);
});
test('missing, hidden, touched and contradictory invitation defaults fail', () => {
  for (const patch of [{ copy: '' }, { dialogVisible: false }, { defaultUntouched: false },
    { copy: 'Invites join as Team Admin. Owner with full access' }]) assert.throws(() => assertInviteCopy({ ...invite, ...patch }));
});
test('explicit denial and working list recovery pass', async () => {
  await reproduce(ids[1], { terminalDenied: async () => denied });
});
test('observed GET404 with blank skeleton and no input/data fails', async () => {
  await assert.rejects(reproduce(ids[1], { terminalDenied: async () => ({ ...denied,
    denialVisible: false, denialText: '', loadingVisible: true, recoveryVisible: false, recoveredListVisible: false }) }), /explicit denied/);
});
test('partial terminal repairs and leakage fail independently', () => {
  for (const patch of [{ detailStatus: 200 }, { denialText: 'Loading' }, { loadingVisible: true },
    { terminalInputVisible: true }, { protectedDataVisible: true }, { recoveryVisible: false },
    { recoveredListVisible: false }]) assert.throws(() => assertTerminalDenied({ ...denied, ...patch }));
});
test('unknown reproduction cannot execute a driver', async () => {
  await assert.rejects(reproduce('wrong', {}), /Explicit named/);
});
test('fresh verified owned devbox scope receipts pass without execution approval', () => {
  for (const id of ids) assert.equal(validateReceipt(receipt(id), id, now).scenario, id);
});
test('stale, future, unverified scope and external origins fail before dependency loading', () => {
  for (const patch of [{ fixtureScopeVerified: false }, { environment: 'production' }, { origin: 'https://console.superserve.ai' },
    { capturedAt: '2026-12-14T13:00:00Z' }, { capturedAt: '2026-12-14T14:00:00Z' }, { capturedAt: 'invalid' },
    { activeMembership: false }, { actorId: '' }, { actorId: 'partial-actor' }, { teamId: 'partial-team' },
    { membershipReceipt: '' }, { scopeReceipt: '' }, { ownsFixtures: false }, { routingReceipt: '' }, { entryURL: 'https://example.com' }]) {
    assert.throws(() => validateReceipt({ ...receipt(), ...patch }, ids[0], now));
  }
});
test('cross-team receipts require distinct owned actors, teams and same-origin URLs', () => {
  for (const patch of [{ otherTeamId: '10000000-0000-4000-8000-00000000000b' }, { otherActorId: '00000000-0000-4000-8000-00000000000b' }, { memberOfOtherTeam: true },
    { ownsOtherTeamAndSandbox: false }, { otherTeamId: 'partial-team' }, { otherActorId: 'partial-actor' }, { detailURL: 'https://example.com/private' }, { protectedMarker: '' },
    { selectors: {} }]) assert.throws(() => validateReceipt({ ...receipt(ids[1]), ...patch }, ids[1], now));
});

// Page double verifies adapter action order, not just the assertion predicates.
function fakePage({ copy = invite.copy, skeleton = false, recoveryWorks = true } = {}) {
  const events = [];
  const locator = key => ({
    filter: () => locator(key), locator: selector => locator(selector),
    waitFor: async () => { events.push(`wait:${key}`); },
    isVisible: async () => key === '#loading' ? skeleton : key !== '#terminalInput' && key !== 'marker' && (key !== '#sandboxList' || recoveryWorks),
    isEnabled: async () => true,
    innerText: async () => key === '#denial' ? denied.denialText : copy,
    click: async () => { events.push(`click:${key}`); },
  });
  return { events, locator, getByText: () => locator('marker'),
    goto: async url => { events.push(`goto:${url}`); },
    waitForURL: async url => { events.push(`url:${url}`); },
    waitForResponse: async predicate => {
      events.push('detail-listener');
      assert.equal(predicate({ url: () => receipt(ids[1]).detailURL, request: () => ({ method: () => 'POST' }) }), false);
      assert.equal(predicate({ url: () => receipt(ids[1]).detailURL, request: () => ({ method: () => 'GET' }) }), true);
      return { status: () => 404 };
    } };
}
test('page adapter opens untouched default only and rejects original copy', async () => {
  const page = fakePage();
  await reproduce(ids[0], pageDriver(page, receipt()));
  assert.deepEqual(page.events.filter(x => x.startsWith('click:')), ['click:#inviteTrigger']);
  await assert.rejects(reproduce(ids[0], pageDriver(fakePage({ copy: 'Invites join as Owner with full access' }), receipt())));
});
test('page adapter confirms identity before terminal and exercises recovery', async () => {
  const page = fakePage();
  await reproduce(ids[1], pageDriver(page, receipt(ids[1])));
  assert.ok(page.events.indexOf('wait:#teamIdentity') < page.events.indexOf(`goto:${receipt(ids[1]).terminalURL}`));
  assert.ok(page.events.indexOf('detail-listener') < page.events.indexOf(`goto:${receipt(ids[1]).terminalURL}`));
  assert.ok(page.events.includes('click:#recovery'));
});
test('page adapter rejects skeleton before recovery and rejects unusable recovery', async () => {
  const page = fakePage({ skeleton: true });
  await assert.rejects(reproduce(ids[1], pageDriver(page, receipt(ids[1]))), /skeleton/);
  assert.ok(!page.events.includes('click:#recovery'));
  await assert.rejects(reproduce(ids[1], pageDriver(fakePage({ recoveryWorks: false }), receipt(ids[1]))), /usable sandbox list/);
});
test('canonical and symlink CLI selection stays offline; invalid calls cannot load browser', () => {
  const directory = mkdtempSync('/var/tmp/console-dec14-');
  const source = fileURLToPath(new URL('./console_dec14.mjs', import.meta.url));
  try {
    const link = join(directory, 'console.mjs');
    symlinkSync(source, link);
    for (const path of [source, link]) {
      const run = args => spawnSync(process.execPath, [path, ...args], { encoding: 'utf8', timeout: 10000,
        env: { ...process.env, PLAYWRIGHT_CORE_PATH: '/does-not-exist-browser-sentinel' } });
      const scheduled = run(['--scheduled']);
      assert.equal(scheduled.status, 0);
      assert.deepEqual(JSON.parse(scheduled.stdout).ids, []);
      for (const args of [[], ['wrong'], [ids[0]], [ids[1], '/nonexistent-private-receipt']]) {
        const result = run(args);
        assert.equal(result.status, 1);
        assert.doesNotMatch(result.stderr, /does-not-exist-browser-sentinel/);
      }
    }
  } finally { rmSync(directory, { recursive: true, force: true }); }
});
