import test from 'node:test';
import assert from 'node:assert/strict';
import { assertDiscoverable, lifecycleResult } from './docs_lifecycle_search.mjs';

test('correct guide passes with relative or absolute URL', () => {
  for (const href of ['/sandbox/lifecycle', 'https://docs.superserve.ai/sandbox/lifecycle']) {
    assertDiscoverable([{ href, visible: true }]);
  }
});

test('captured omission fails the correct customer expectation', () => {
  assert.throws(() => assertDiscoverable([
    { href: '/sdk-reference/sandbox#update', visible: true },
    { href: '/sandbox/connect#find-sandboxes-with-list', visible: true },
    { href: '/sandbox/create#common-options', visible: true },
    { href: '/templates/overview#related', visible: true },
    { href: '/integrations/mcp#related', visible: true },
    { href: '/integrations/evaluations/openenv#train-a-policy', visible: true },
  ]), /Expected lifecycle search/);
});

test('hidden, foreign-origin, fragment-only, and malformed results do not pass', () => {
  for (const result of [
    { href: '/sandbox/lifecycle', visible: false },
    { href: 'https://example.com/sandbox/lifecycle', visible: true },
    { href: '/sandbox/lifecycle#pause', visible: true },
    { href: 'http://[', visible: true },
  ]) assert.equal(lifecycleResult([result]), undefined);
});

test('manifest preserves manual-only pending status and verified issue link', async () => {
  const { readFile } = await import('node:fs/promises');
  const manifest = JSON.parse(await readFile(new URL('./manifest.json', import.meta.url)));
  assert.equal(manifest.scenarios.length, 1);
  const entry = manifest.scenarios[0];
  assert.equal(entry.id, 'docs-lifecycle-search');
  assert.equal(entry.status, 'pending_fix');
  assert.equal(entry.scheduled, false);
  assert.equal(entry.issue_url, 'https://linear.app/superserve/issue/SS-936/public-docs-search-omits-lifecycle-guide-for-lifecycle-query');
  assert.ok(entry.owner.includes('Ember'));
});
