import { createHash, randomUUID } from 'node:crypto';

const api = 'https://api.superserve.ai';
const approvedTeam = 'a9eb0162acee9bc07346124e28d43662ec59d58baa3ba2d19eac8b6f640a12a7';

async function request(url, method, headers, expected, body) {
  const response = await fetch(url, {
    method, redirect: 'error', signal: AbortSignal.timeout(30000),
    headers: { ...headers, 'Content-Type': 'application/json' },
    body: JSON.stringify(body),
  });
  console.log(method, new URL(url).pathname.split('/')[1], response.status);
  if (response.status !== expected) throw new Error(`HTTP ${response.status}`);
  if (expected !== 204 && expected !== 404) return response.json();
}

function controlFor(key) {
  return (path, method, status, body) => request(api + path, method, { 'X-API-Key': key }, status, body);
}

async function reproduce(guestOrigin, key) {
  const control = controlFor(key);
  const name = `qa-use1-${randomUUID().slice(0, 13)}`;
  console.log(new Date().toISOString(), name, 'aws/us-east-1');
  const box = await control('/sandboxes', 'POST', 201, {
    name, metadata: { qa_run: name }, placement: { cloud: 'aws', region: 'us-east-1' },
    timeout_seconds: 600, auto_delete_seconds: 300,
  });
  if (box.name !== name || !/^(sb-use-)?[\da-f]{8}(-[\da-f]{4}){3}-[\da-f]{12}$/i.test(box.id)) {
    throw new Error('Unverified fixture; reconcile by name');
  }
  const path = `/sandboxes/${box.id}`;
  try {
    if (![guestOrigin, `${guestOrigin}/`].includes(box.endpoint) || !box.access_token) {
      throw new Error('Unexpected guest route or missing token');
    }
    const headers = { 'X-Access-Token': box.access_token, 'X-Superserve-Sandbox-Id': box.id };
    if (box.routing_hint) headers['X-Superserve-Routing-Hint'] = box.routing_hint;
    const result = await request(`${guestOrigin}/exec`, 'POST', headers, 200, { command: `printf ${name}` });
    if (result.exit_code !== 0 || result.stdout !== name) throw new Error('Guest marker mismatch');
  } finally {
    await control(path, 'DELETE', 204);
    await control(path, 'GET', 404);
  }
}

export async function run(args, env) {
  const { SUPERSERVE_API_KEY: key, QA_USE1_ORIGIN: origin, QA_VERIFIED_AT: verified } = env;
  const age = Date.now() - Date.parse(verified);
  const validOrigin = /^https:\/\/(?:[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?\.)+superserve\.ai$/;
  const validReceipt = Number.isFinite(age) && age >= 0 && age < 300000 &&
    new Date(verified).toISOString() === verified;
  if (args.length !== 1 || args[0] !== 'aws-use1-create' || !key?.trim() ||
      !validReceipt || !validOrigin.test(origin)) return 2;
  const control = controlFor(key);
  try {
    const team = await control('/billing/capabilities', 'GET', 200);
    if (createHash('sha256').update(team.team_id).digest('hex') !== approvedTeam) return 2;
  } catch { return 2; }
  try {
    await reproduce(origin, key);
    return 0;
  } catch { return 1; }
}

if (import.meta.main) {
  process.exitCode = await run(process.argv.slice(2), process.env);
  console.log(['PASS', 'FAIL: reconcile fixture by name', 'BLOCKED: verify selector and QA preflight'][process.exitCode]);
}
