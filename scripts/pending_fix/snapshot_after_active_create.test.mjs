import assert from 'node:assert/strict';
import { spawnSync } from 'node:child_process';
import test from 'node:test';
import { fileURLToPath } from 'node:url';
import { verify } from './snapshot_after_active_create.mjs';

const create = { method: 'POST', path: '/sandboxes', http: 201, body: { id: 'box', status: 'active' } };
const ready = { id: 'snap', sandbox_id: 'box', status: 'ready' };
const snapshot = { method: 'POST', path: '/sandboxes/box/snapshot', immediate: true, http: 201, body: ready };
const conflict = { ...snapshot, http: 409, body: { status: 'starting' } };
const accepted = { ...snapshot, http: 202, body: { ...ready, status: 'creating' } };
const read = { method: 'GET', path: '/snapshots/snap', http: 200, body: ready };

test('explicit CLI rejects the reported conflict and passes a ready control', () => {
  const script = fileURLToPath(new URL('./snapshot_after_active_create.mjs', import.meta.url));
  const run = (event, ...args) => spawnSync(process.execPath, [script, ...args], {
    input: JSON.stringify([create, event]), encoding: 'utf8', timeout: 5000,
  });
  const failed = run(conflict, 'snapshot-after-active-create');
  assert.equal(failed.status, 1);
  assert.match(failed.stderr, /admission failed/);
  assert.equal(run(snapshot, 'snapshot-after-active-create').status, 0);
  assert.equal(run(snapshot).status, 1);
  assert.equal(run(snapshot, 'wrong').status, 1);
});

test('polls, delays, retries, replays and unrelated results cannot mask failure', () => {
  for (const trace of [
    [create, { method: 'GET', path: '/sandboxes/box' }, snapshot],
    [create, { ...snapshot, immediate: false }], [create, conflict, snapshot],
    [{ ...create, http: 200 }, snapshot], [{ ...create, body: { id: 'box', status: 'paused' } }, snapshot],
    [create, { ...snapshot, http: 200 }], [create, { ...snapshot, path: '/sandboxes/other/snapshot' }],
    [create, { ...snapshot, body: { ...ready, sandbox_id: 'other' } }],
    [create, { ...snapshot, body: accepted.body }], [create, snapshot, snapshot],
  ]) assert.throws(() => verify(trace), assert.AssertionError);
});

test('202 needs linked snapshot reads ending in ready', () => {
  verify([create, accepted, read]);
  verify([create, accepted, { ...read, body: accepted.body }, read]);
  assert.throws(() => verify([create, accepted]));
  for (const invalid of [
    snapshot, { ...read, path: '/snapshots/other' }, { ...read, http: 404 },
    ...[{ status: 'creating' }, { status: 'failed' }, { id: 'other' }, { sandbox_id: 'other' }]
      .map(fields => ({ ...read, body: { ...ready, ...fields } })),
  ]) assert.throws(() => verify([create, accepted, invalid]), assert.AssertionError);
});
