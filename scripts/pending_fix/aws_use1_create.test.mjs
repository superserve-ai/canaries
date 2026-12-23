import test from 'node:test';
import assert from 'node:assert/strict';
import { Hash } from 'node:crypto';
import { run } from './aws_use1_create.mjs';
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

const selector = 'aws-use1-create';
const now = Date.UTC(2026, 11, 23, 22);
const at = age => new Date(now - age).toISOString();
const env = { SUPERSERVE_API_KEY: 'fake', QA_USE1_ORIGIN: origin, QA_VERIFIED_AT: at(0) };

for (const [label, override, args = [selector]] of [
  ['extra selector', {}, [selector, selector]],
  ['wrong selector', {}, ['other']],
  ['blank key', { SUPERSERVE_API_KEY: ' ' }],
  ['invalid receipt', { QA_VERIFIED_AT: 'invalid' }],
  ['future receipt', { QA_VERIFIED_AT: at(-1) }],
  ['noncanonical receipt', { QA_VERIFIED_AT: at(0).replace('.000Z', 'Z') }],
  ['leading hyphen', { QA_USE1_ORIGIN: 'https://-a.superserve.ai' }],
  ['trailing hyphen', { QA_USE1_ORIGIN: 'https://a-.superserve.ai' }],
  ['long label', { QA_USE1_ORIGIN: `https://${'a'.repeat(64)}.superserve.ai` }],
  ['expired receipt', { QA_VERIFIED_AT: at(300000) }],
  ['insecure origin', { QA_USE1_ORIGIN: 'http://fixture.superserve.ai' }],
  ['empty label', { QA_USE1_ORIGIN: 'https://a..superserve.ai' }],
  ['foreign origin', { QA_USE1_ORIGIN: `${origin}.example.org` }],
  ['origin with path', { QA_USE1_ORIGIN: `${origin}/exec` }],
]) {
  test(`preflight blocks ${label} without traffic`, async t => {
    t.mock.method(Date, 'now', () => now);
    const fetch = t.mock.method(globalThis, 'fetch', () => assert.fail());
    assert.equal(await run(args, { ...env, ...override }), 2);
    assert.equal(fetch.mock.callCount(), 0);
  });
}

const api = 'https://api.superserve.ai';
const team = `GET ${api}/billing/capabilities`;
const create = `POST ${api}/sandboxes`;
const exec = `POST ${origin}/exec`;
const remove = `DELETE ${api}/sandboxes/${id}`;
const inspect = `GET ${api}/sandboxes/${id}`;
const lifecycle = [team, create, exec, remove, inspect];

for (const status of [200, 403]) {
  test(`capabilities ${status} with invalid body blocks creation`, async t => {
    t.mock.method(Date, 'now', () => now);
    const fetch = t.mock.method(globalThis, 'fetch', () => new Response('invalid', { status }));
    assert.equal(await run([selector], env), 2);
    assert.equal(fetch.mock.callCount(), 1);
    assert.equal(fetch.mock.calls[0].arguments[0], `${api}/billing/capabilities`);
  });
}

for (const [outcome, code, expected = lifecycle] of [
  ['success', 0],
  ['503', 1, [team, create]],
  ['wrong name', 1, [team, create]],
  ['invalid id', 1, [team, create]],
  ['missing token', 1, [team, create, remove, inspect]],
  ['wrong endpoint', 1, [team, create, remove, inspect]],
  ['wrong marker', 1],
  ['guest error', 1],
  ['delete failed', 1, [team, create, exec, remove]],
  ['still present', 1],
]) {
  test(`approved team: ${outcome}`, async t => {
    t.mock.method(Date, 'now', () => now);
    // Stand in for the approved team without publishing its UUID.
    t.mock.method(Hash.prototype, 'digest', () =>
      'a9eb0162acee9bc07346124e28d43662ec59d58baa3ba2d19eac8b6f640a12a7');
    const requests = [];
    let box;
    t.mock.method(globalThis, 'fetch', (url, options) => {
      const route = `${options.method} ${url}`;
      requests.push({ route, ...options });
      switch (route) {
        case team: return Response.json({ team_id: 'fixture' });
        case create:
          if (outcome === '503') return Response.json({ message: 'No hosts available' }, { status: 503 });
          box = { name: JSON.parse(options.body).name, id, endpoint: origin, access_token: 'token' };
          if (outcome === 'wrong name') box.name = 'other';
          if (outcome === 'invalid id') box.id = '../other';
          if (outcome === 'missing token') delete box.access_token;
          if (outcome === 'wrong endpoint') box.endpoint = 'https://other.superserve.ai';
          return Response.json(box, { status: 201 });
        case exec:
          return Response.json({ exit_code: outcome === 'guest error' ? 1 : 0,
            stdout: outcome === 'wrong marker' ? '' : box.name });
        case remove: return new Response(null, { status: outcome === 'delete failed' ? 500 : 204 });
        case inspect: return new Response(null, { status: outcome === 'still present' ? 200 : 404 });
        default: throw new Error('Unexpected route');
      }
    });
    assert.equal(await run([selector], { ...env, QA_VERIFIED_AT: at(299999) }), code);
    assert.deepEqual(requests.map(r => r.route), expected);
    const body = JSON.parse(requests[1].body);
    assert.deepEqual(body.placement, { cloud: 'aws', region: 'us-east-1' });
    for (const { route, headers, redirect, body: payload } of requests) {
      assert.equal(redirect, 'error');
      assert.equal(headers['X-API-Key'], route === exec ? undefined : 'fake');
      assert.equal(headers['X-Access-Token'], route === exec ? 'token' : undefined);
      if (route === exec) assert.equal(JSON.parse(payload).command, `printf ${body.name}`);
    }
  });
}
