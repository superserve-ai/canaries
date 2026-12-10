import test from 'node:test';
import assert from 'node:assert/strict';
import { assertDiscoverable, lifecycleResult } from './docs_lifecycle_search.mjs';

test('correct guide passes with relative or absolute URL', () => {
  for (const href of [
    '/sandbox/lifecycle', 'https://docs.superserve.ai/sandbox/lifecycle',
    '/sandbox/lifecycle#pause', 'https://docs.superserve.ai/sandbox/lifecycle#resume',
    '/sandbox/lifecycle?source=search#pause',
  ]) {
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

test('hidden, wrong-origin, wrong-path, and malformed results do not pass', () => {
  for (const result of [
    { href: '/sandbox/lifecycle', visible: false },
    { href: 'https://example.com/sandbox/lifecycle', visible: true },
    { href: 'https://example.com/sandbox/lifecycle#pause', visible: true },
    { href: '/sandbox/connect#pause', visible: true },
    { href: '/sandbox/lifecycle-other#pause', visible: true },
    { href: 'http://[', visible: true },
  ]) assert.equal(lifecycleResult([result]), undefined);
});

function assertScenario(manifest) {
  const entry = manifest.scenarios.find(item => item.id === 'docs-lifecycle-search');
  assert.ok(entry, 'docs-lifecycle-search entry must exist');
  assert.equal(entry.selector, 'docs-lifecycle-search');
  assert.equal(entry.status, 'pending_fix');
  assert.equal(entry.scheduled, false);
  assert.equal(entry.issue_url, 'https://linear.app/superserve/issue/SS-936/public-docs-search-omits-lifecycle-guide-for-lifecycle-query');
  assert.equal(entry.owner, 'Ember (a52aa87e-b97d-40f3-9455-2140472ad868)');
}

test('manifest preserves manual-only pending status and verified issue link', async () => {
  const { readFile } = await import('node:fs/promises');
  const manifest = JSON.parse(await readFile(new URL('./manifest.json', import.meta.url)));
  assertScenario(manifest);
  const entry = manifest.scenarios.find(item => item.id === 'docs-lifecycle-search');
  const other = { id: 'another-scenario', status: 'active' };
  assertScenario({ scenarios: [other, entry] });
  assertScenario({ scenarios: [entry, other] });
  assert.throws(() => assertScenario({ scenarios: [other] }), /entry must exist/);
});
