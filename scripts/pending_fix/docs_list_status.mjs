// Manual pending_fix only; no scheduled runner imports this module.
import assert from 'node:assert/strict';
import { createRequire } from 'node:module';
import { readFileSync, realpathSync } from 'node:fs';
import { fileURLToPath } from 'node:url';

export const scenario = 'docs-list-status';
export const origin = 'https://docs.superserve.ai';
export const guidePath = '/sandbox/connect';
export const sectionTitle = 'Find sandboxes with list';
const lookupPath = '/api-reference/sandboxes/look-up-the-status-of-a-batch-of-sandboxes';
const normalize = text => String(text || '').replace(/\s+/g, ' ').trim();

export function assertListGuidance(section) {
  assert.equal(normalize(section.heading), sectionTitle, 'Required list section is missing');
  const text = normalize(section.text);
  for (const required of ['metadata', 'status', 'active', 'starting', 'resuming', 'migrating']) {
    assert.match(text, new RegExp(`\\b${required}\\b`), `Missing required list content: ${required}`);
  }
  assert.match(text, /Sandbox\.list\s*\(/, 'Required executable list example is missing');
  // Check state enumerations within this section, not a global substring that
  // can pass when the page disappears or when punctuation changes.
  for (const match of text.matchAll(/(?:states|statuses)\s+(?:are|include)\s+([^.;()]+)/gi)) {
    assert.doesNotMatch(match[1], /\bdeleted\b/i, 'Listable states must exclude deleted');
  }
  assert.doesNotMatch(text, /(?:(["'])status\1|\bstatus)\s*[:=]\s*(?:["']deleted["']|\[[^\]]*?["']deleted["'])/i,
    'List examples must not request deleted');
  const paragraphs = (section.paragraphs || []).map(normalize);
  assert.ok(paragraphs.some(p =>
    /\bdeleted\b/i.test(p) &&
    /(?:not|cannot|can\s*not|excluded|instead)/i.test(p) &&
    /(?:list|filter)/i.test(p) &&
    /(?:lookup|look up|check whether a sandbox was deleted)/i.test(p)),
  'List section must explain deleted is not listable and direct readers to lookup');
  assert.ok((section.links || []).some(link => {
    try {
      const url = new URL(link.href, origin);
      return url.origin === origin &&
        ((url.pathname === '/sandbox/lifecycle' && url.hash === '#check-whether-a-sandbox-was-deleted') ||
          url.pathname === lookupPath) &&
        /(?:lookup|look up|check whether a sandbox was deleted)/i.test(normalize(link.text));
    } catch { return false; }
  }), 'List section must link to the deletion lookup guidance');
}

export async function run(args = process.argv.slice(2)) {
  assert.equal(args[0], scenario, `Explicit selection required: ${scenario}`);
  // Offline snapshots exercise the same assertion and exit behavior. They are
  // local detector checks, never live UI or API outcome evidence.
  if (args[1] === '--fixture') {
    assert.equal(args.length, 3, 'Expected --fixture <section.json>');
    assertListGuidance(JSON.parse(readFileSync(args[2], 'utf8')));
    console.log('PASS: local list-guidance fixture (not live UI)');
    return;
  }
  assert.equal(args.length, 1, 'Unexpected arguments');
  const require = createRequire(import.meta.url);
  const { chromium } = require(process.env.PLAYWRIGHT_CORE_PATH || 'playwright-core');
  const browser = await chromium.connectOverCDP(
    process.env.VCOMPUTER_SHARED_CHROME_CDP_ADDRESS || 'http://127.0.0.1:59031', { noDefaults: true });
  let page;
  try {
    page = await browser.contexts()[0].newPage();
    page.setDefaultTimeout(15000);
    await page.goto(`${origin}${guidePath}`, { waitUntil: 'domcontentloaded', timeout: 30000 });
    const heading = page.getByRole('heading', { name: sectionTitle, exact: true });
    await heading.waitFor({ state: 'visible' });
    const section = await heading.evaluate(element => {
      const root = element.closest('main') || element.closest('article');
      if (!root) throw new Error('Missing article/main container');
      const headings = [...root.querySelectorAll('h1,h2,h3,h4,h5,h6')];
      const level = Number(element.tagName.slice(1));
      const next = headings.slice(headings.indexOf(element) + 1)
        .find(node => Number(node.tagName.slice(1)) <= level);
      const range = document.createRange();
      range.selectNodeContents(root);
      range.setStartAfter(element);
      if (next) range.setEndBefore(next);
      const fragment = range.cloneContents();
      return {
        heading: element.textContent,
        text: fragment.textContent,
        paragraphs: [...fragment.querySelectorAll('p')].map(p => p.textContent),
        links: [...fragment.querySelectorAll('a')].map(a => ({ text: a.textContent, href: a.getAttribute('href') })),
      };
    });
    console.log(JSON.stringify({ scenario, at: new Date().toISOString(), url: page.url(), section }));
    assertListGuidance(section);
    console.log('PASS: live list section excludes deleted and directs readers to lookup');
  } finally {
    try { if (page) await page.close(); }
    finally { await browser.close(); } // Disconnect; preserve shared tabs/context.
  }
}

if (process.argv[1] && realpathSync(fileURLToPath(import.meta.url)) === realpathSync(process.argv[1])) {
  run().catch(error => { console.error(error.message); process.exitCode = 1; });
}
