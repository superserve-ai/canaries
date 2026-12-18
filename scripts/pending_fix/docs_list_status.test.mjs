import assert from 'node:assert/strict';
import { mkdtempSync, readFileSync, rmSync, symlinkSync, writeFileSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { spawnSync } from 'node:child_process';
import { fileURLToPath } from 'node:url';
import test from 'node:test';
import { assertListGuidance, scenario } from './docs_list_status.mjs';

const here = dirname(fileURLToPath(import.meta.url));
const entry = join(here, 'docs_list_status.mjs');
const originalPath = join(here, 'fixtures/docs_list_status_original.json');
const original = JSON.parse(readFileSync(originalPath, 'utf8'));
const corrected = () => {
  const warning = 'A listing excludes deleted sandboxes; deleted is not a list filter. Use lookup to check whether a sandbox was deleted.';
  return {
    ...original,
    text: original.text.replace(', and deleted', '') + ' ' + warning,
    paragraphs: [original.paragraphs[0].replace(', and deleted', ''), warning],
    links: [{ text: 'Check whether a sandbox was deleted', href: '/sandbox/lifecycle#check-whether-a-sandbox-was-deleted' }],
  };
};
const invoke = (...args) => spawnSync(process.execPath, args, { encoding: 'utf8' });

test('rejects the recorded incorrect enumeration, including reordered punctuation', () => {
  assert.throws(() => assertListGuidance(original), /exclude deleted/);
  for (const enumeration of ['deleted, active, starting, resuming, migrating', 'active,deleted,resuming,migrating,starting']) {
    const value = corrected();
    value.text = value.text.replace(/The states are[^.]+\./, `The states are ${enumeration}.`);
    assert.throws(() => assertListGuidance(value), /exclude deleted/);
  }
});

test('accepts complete corrected guidance and exact same-origin lookup targets', () => {
  assert.doesNotThrow(() => assertListGuidance(corrected()));
  for (const example of [
    'Sandbox.list({"status": "active"})',
    'Sandbox.list({"status": ["starting", "resuming"]})',
    "Sandbox.list({'status': 'active'})",
    "Sandbox.list({'status': ['starting', 'resuming']})",
  ]) {
    assert.doesNotThrow(() => assertListGuidance({ ...corrected(), text: corrected().text + example }));
  }
  const value = corrected();
  value.links = [{ text: 'Lookup', href: 'https://docs.superserve.ai/api-reference/sandboxes/look-up-the-status-of-a-batch-of-sandboxes' }];
  assert.doesNotThrow(() => assertListGuidance(value));
});

test('a correct warning cannot hide an incorrect deleted code filter', () => {
  for (const example of [
    'Sandbox.list({ status: "deleted" })',
    'Sandbox.list({status:["active", "deleted"]})',
    'Sandbox.list(status="deleted")',
    'Sandbox.list({"status": "deleted"})',
    'Sandbox.list({"status": ["active", "deleted"]})',
    "Sandbox.list({'status': 'deleted'})",
    "Sandbox.list({'status': ['active', 'deleted']})",
  ]) {
    assert.throws(() => assertListGuidance({ ...corrected(), text: corrected().text + example }), /must not request deleted/);
  }
});

test('missing section, examples, or core filter content cannot produce a pass', () => {
  assert.throws(() => assertListGuidance({}), /section is missing/);
  for (const token of ['metadata', 'status', 'active', 'starting', 'resuming', 'migrating', 'Sandbox.list']) {
    const value = corrected();
    value.text = value.text.replaceAll(token, 'removed');
    assert.throws(() => assertListGuidance(value));
  }
});

test('removing the bad word alone is insufficient: warning and lookup link are required', () => {
  const value = corrected();
  value.paragraphs = [original.paragraphs[0].replace(', and deleted', '')];
  assert.throws(() => assertListGuidance(value), /must explain/);
  for (const links of [[], [{ text: 'Lookup', href: '/sandbox/lifecycle' }], [{ text: 'Lookup', href: 'https://example.com/sandbox/lifecycle#check-whether-a-sandbox-was-deleted' }]]) {
    assert.throws(() => assertListGuidance({ ...corrected(), links }), /must link/);
  }
});

test('CLI returns failure for original evidence and success only for corrected local fixture, including symlink entry', () => {
  const dir = mkdtempSync('/var/tmp/pd04-fixture-');
  try {
    const fixed = join(dir, 'fixed.json');
    writeFileSync(fixed, JSON.stringify(corrected()));
    const link = join(dir, 'pending');
    symlinkSync(here, link, 'dir');
    for (const cli of [entry, join(link, 'docs_list_status.mjs')]) {
      const bad = invoke(cli, scenario, '--fixture', originalPath);
      assert.equal(bad.status, 1, bad.stderr);
      assert.match(bad.stderr, /exclude deleted/);
      const good = invoke(cli, scenario, '--fixture', fixed);
      assert.equal(good.status, 0, good.stderr);
      assert.match(good.stdout, /local.*not live UI/);
      const missing = invoke(cli);
      assert.equal(missing.status, 1);
      assert.match(missing.stderr, /Explicit selection required/);
      const imported = invoke('--input-type=module', '-e', `await import(${JSON.stringify('file://' + cli)})`);
      assert.equal(imported.status, 0, imported.stderr);
      assert.equal(imported.stdout, '');
    }
  } finally { rmSync(dir, { recursive: true, force: true }); }
});
