import test from 'node:test';
import assert from 'node:assert/strict';
import { reproduce, run } from './aws_use1_create.mjs';
import manifest from './manifest.json' with { type: 'json' };

const origin = 'https://fixture.superserve.ai';
const id = 'sb-use-00000000-0000-0000-0000-000000000001';

test('manual only; no selector or receipt means no traffic', async t => {
  const entry = manifest.scenarios.find(s => s.id === 'aws-use1-create');
  assert.equal(entry.status, 'pending_fix');
  assert.equal(entry.scheduled, false);
  const fetch = t.mock.method(globalThis, 'fetch', () => assert.fail());
  assert.equal(await run([], {}), 2);
  assert.equal(await run([entry.selector], {}), 2);
  assert.equal(fetch.mock.callCount(), 0);
});

test('wrong team blocks before create', async t => {
  const fetch = t.mock.method(globalThis, 'fetch', () => Response.json({ team_id: 'other' }));
  assert.equal(await run(['aws-use1-create'], {
    SUPERSERVE_API_KEY: 'fake', QA_USE1_ORIGIN: origin, QA_VERIFIED_AT: new Date().toISOString(),
  }), 2);
  assert.equal(fetch.mock.callCount(), 1);
});

for (const outcome of ['503', 'wrong marker', 'success']) {
  test(outcome, async t => {
    const calls = [];
    t.mock.method(globalThis, 'fetch', (url, options) => {
      calls.push(options.method);
      if (url.endsWith('/sandboxes')) {
        const body = JSON.parse(options.body);
        assert.deepEqual(body.placement, { cloud: 'aws', region: 'us-east-1' });
        if (outcome === '503') return Response.json({ message: 'No hosts available' }, { status: 503 });
        return Response.json({ name: body.name, id, endpoint: origin, access_token: 'fake' }, { status: 201 });
      }
      if (url === `${origin}/exec`) {
        assert.equal(options.headers['X-API-Key'], undefined);
        const marker = JSON.parse(options.body).command.split(' ')[1];
        return Response.json({ exit_code: 0, stdout: outcome === 'success' ? marker : '' });
      }
      assert.ok(url.endsWith(`/sandboxes/${id}`));
      return new Response(null, { status: options.method === 'DELETE' ? 204 : 404 });
    });
    const attempt = reproduce(origin, 'fake');
    if (outcome === 'success') await attempt;
    else await assert.rejects(attempt, outcome === '503' ? /HTTP 503/ : /marker mismatch/);
    assert.deepEqual(calls, outcome === '503' ? ['POST'] : ['POST', 'POST', 'DELETE', 'GET']);
  });
}
