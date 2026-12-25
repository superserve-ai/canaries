#!/usr/bin/env node
import assert from 'node:assert/strict';
import { readFileSync, realpathSync } from 'node:fs';
import { fileURLToPath } from 'node:url';

const selector = 'snapshot-after-active-create';
const alias = /^[a-zA-Z0-9_-]+$/;

export function verify(trace) {
  assert.ok(Array.isArray(trace) && trace.length >= 2, 'Expected create and snapshot');
  const [create, snapshot, ...reads] = trace;
  const source = create.body?.id;
  assert.ok(create.method === 'POST' && create.path === '/sandboxes' && create.http === 201 &&
    create.body?.status === 'active' && typeof source === 'string' && alias.test(source),
    'Expected a new active sandbox');
  assert.ok(snapshot.immediate === true && snapshot.method === 'POST' &&
    snapshot.path === `/sandboxes/${source}/snapshot`, 'Expected immediate same-source snapshot');
  assert.ok(snapshot.http === 201 || snapshot.http === 202, 'Snapshot admission failed: expected 201 or 202');

  const id = snapshot.body?.id;
  assert.ok(typeof id === 'string' && alias.test(id) && snapshot.body.sandbox_id === source,
    'Expected snapshot linked to source');
  if (snapshot.http === 201) {
    assert.ok(snapshot.body.status === 'ready' && !reads.length, 'Expected immediate ready result only');
    return;
  }
  assert.ok(snapshot.body.status === 'creating' && reads.length > 0, 'Expected creating and settlement');
  for (const [index, read] of reads.entries()) {
    assert.ok(read.method === 'GET' && read.path === `/snapshots/${id}` && read.http === 200 &&
      read.body?.id === id && read.body.sandbox_id === source, 'Expected linked settlement read');
    assert.ok(read.body.status === (index === reads.length - 1 ? 'ready' : 'creating'),
      'Expected creating until ready');
  }
}

if (process.argv[1] && realpathSync(fileURLToPath(import.meta.url)) === realpathSync(process.argv[1])) {
  try {
    assert.ok(process.argv.length === 3 && process.argv[2] === selector, `Explicit selection required: ${selector}`);
    verify(JSON.parse(readFileSync(0, 'utf8')));
    console.log(`PASS: ${selector}`);
  } catch (error) {
    console.error(error instanceof assert.AssertionError ? error.message : 'Invalid trace');
    process.exitCode = 1;
  }
}
