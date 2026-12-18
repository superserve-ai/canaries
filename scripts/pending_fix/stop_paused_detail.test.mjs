import assert from 'node:assert/strict';
import test from 'node:test';
import { readFile } from 'node:fs/promises';
import { assertAPIState, assertDetail, reproduce, scenario, validateFixture } from './stop_paused_detail.mjs';

const fixture = {
  environment: 'devbox', approval_ref: 'human-approval-receipt', approved_by: 'designated human',
  identity_receipt: 'timestamped-account-team-membership', ownership_receipt: 'owned-disposable-fixture',
  account_id: 'test-account', team_id: 'test-team', sandbox_id: 'sb-owned', sandbox_name: 'Stop QA',
  region: 'test-region', console_revision: 'fixture-console-revision', sandbox_revision: 'fixture-api-revision',
  status_selector: '#hero-status', console_url: 'https://qa.example.test', api_url: 'https://api.qa.example.test',
  expires_at: new Date(Date.now() + 600000).toISOString(),
};
const correct = {
  detailPath: '/sandboxes/sb-owned', nameVisible: true, statusText: 'Paused',
  startEnabled: true, actionsEnabled: true, errorVisible: false, pageErrors: 0,
};

test('fixture approval is mandatory and time bounded before browser/API access', () => {
  assert.equal(validateFixture(fixture, fixture.approval_ref), fixture);
  assert.throws(() => validateFixture(fixture, undefined));
  for (const change of [
    { expires_at: '2026-12-12T14:39:38Z' }, { expires_at: new Date(Date.now() + 7200000).toISOString() },
    { environment: 'production' }, { ownership_receipt: '' }, { identity_receipt: '' },
    { console_url: 'https://console.superserve.ai' }, { api_url: 'https://api.superserve.ai' },
    { api_url: 'https://user:secret@qa.example.test' }, { api_url: 'https://qa.example.test/path' },
    { sandbox_id: '../other' }, { console_url: 'http://public.example.test' },
  ]) assert.throws(() => validateFixture({ ...fixture, ...change }, fixture.approval_ref));
});

test('correct paused state and usable detail pass; no bug expectation inversion', () => {
  assert.doesNotThrow(() => assertAPIState({ id: 'sb-owned', status: 'paused' }, 'sb-owned', 'paused'));
  assert.doesNotThrow(() => assertDetail(correct, fixture));
  for (const change of [
    { detailPath: '/sandboxes/other' }, { nameVisible: false }, { statusText: 'Active' },
    { startEnabled: false }, { actionsEnabled: false }, { errorVisible: true }, { pageErrors: 1 },
  ]) assert.throws(() => assertDetail({ ...correct, ...change }, fixture));
  assert.throws(() => assertAPIState({ id: 'other', status: 'paused' }, 'sb-owned', 'paused'));
  assert.throws(() => assertAPIState({ id: 'sb-owned', status: 'active' }, 'sb-owned', 'paused'));
});

function fake({ crash = false, reloadCrash = false, stale = false } = {}) {
  let stopped = false, reloaded = false, menu = false;
  const calls = { stops: 0, reloads: 0, inspections: 0, menuOpens: 0 };
  let pageError;
  const broken = () => (stopped && crash) || (reloaded && reloadCrash);
  const locator = name => ({
    waitFor: async () => {
      if (broken() && name === 'status') throw new Error("Cannot read properties of undefined (reading 'bg')");
      if (name === 'menuitem') assert.ok(menu);
    },
    isVisible: async () => name === 'error' ? broken() : !broken(),
    isEnabled: async () => !broken(),
    innerText: async () => stale ? 'Active' : 'Paused',
    count: async () => name === 'error' && broken() ? 1 : 0,
    filter: () => locator(name), first: () => locator(name),
    getByText: () => locator(name), or: () => locator(name),
    click: async () => {
      if (name === 'Stop') { calls.stops++; stopped = true; if (crash) pageError(); }
      else if (name === 'More actions') { menu = true; calls.menuOpens++; }
      else throw new Error(`Unexpected mutation ${name}`);
    },
  });
  return { calls, page: {
    on: (event, cb) => { assert.equal(event, 'pageerror'); pageError = cb; },
    goto: async () => {}, url: () => `${fixture.console_url}/sandboxes/sb-owned/`,
    reload: async () => { calls.reloads++; reloaded = true; },
    getByRole: (role, opts) => locator(role === 'heading' ? 'heading' : role === 'menuitem' ? 'menuitem' : opts.name),
    locator: selector => locator(selector === fixture.status_selector ? 'status' : 'error'),
    getByText: () => locator('error'), keyboard: { press: async key => { assert.equal(key, 'Escape'); menu = false; } },
  }, inspect: async () => { calls.inspections++; return { id: 'sb-owned', status: stopped ? 'paused' : 'active' }; } };
}

test('offline driver exercises one Stop, persisted checks, usable menu, and reload', async () => {
  const driver = fake(); const evidence = [];
  await reproduce({ ...driver, fixture, emit: line => evidence.push(line) });
  assert.deepEqual(driver.calls, { stops: 1, reloads: 1, inspections: 4, menuOpens: 2 });
  assert.match(evidence.at(-1), /^PASS:/);
});

test('offline driver rejects the reported signature even when API is paused', async () => {
  const driver = fake({ crash: true }); const evidence = [];
  await assert.rejects(reproduce({ ...driver, fixture, emit: line => evidence.push(line) }), /reading 'bg'/);
  assert.equal(driver.calls.stops, 1);
  assert.equal(JSON.parse(evidence[0]).status, 'paused');
  assert.equal(JSON.parse(evidence[0]).browserPageErrors, 1);
  assert.ok(!evidence.some(line => line.startsWith('PASS:')));
});

test('offline driver rejects unusable reloaded detail and stale visible state', async () => {
  for (const options of [{ reloadCrash: true }, { stale: true }]) {
    const driver = fake(options);
    await assert.rejects(reproduce({ ...driver, fixture, emit: () => {} }));
    assert.equal(driver.calls.stops, 1);
  }
});

test('manifest keeps Stop manual, canonical, and pending without altering docs entry', async () => {
  const m = JSON.parse(await readFile(new URL('./manifest.json', import.meta.url)));
  const entry = m.scenarios.find(s => s.id === scenario);
  assert.equal(entry.test_path, 'scripts/pending_fix/stop_paused_detail.mjs');
  assert.equal(entry.selector, scenario);
  assert.equal(entry.status, 'pending_fix');
  assert.equal(entry.scheduled, false);
  assert.match(entry.issue_url, /\/SS-939\//);
  assert.match(entry.owner, /Nimbus.*7123cba0-9552-4c46-a7f4-9e2bf5b831eb/);
  assert.match(entry.activation_status, /human approval required/);
  assert.equal(m.scenarios.filter(s => s.id === scenario).length, 1);
  assert.ok(m.scenarios.find(s => s.id === 'docs-lifecycle-search'));
});
