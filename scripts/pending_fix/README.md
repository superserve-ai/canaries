# Manual pending reproductions

These checks assert correct customer outcomes against known product failures.
They are explicitly runnable as `pending_fix`, never scheduled health checks.
No workflow, deployed binary, or Docker image loads this directory.
Existing active checks and schedules remain unchanged.

## docs-lifecycle-search

An unauthenticated reader searches `lifecycle` at
https://docs.superserve.ai/introduction. The search must expose the sidebar's
Lifecycle guide at https://docs.superserve.ai/sandbox/lifecycle and open a
readable `Pause, resume, and delete` page.

On December 9, 2026, at 22:44:44.525 UTC and 22:45:33.902 UTC, the search omitted
that guide. `pause resume` found it. Serving revision and root cause are unknown.
This is current-behavior evidence, not release qualification.

Ember owns the product fix through input channel `C0CDHD9E37B`. The parent QA
thread routed the finding. Ember's verified owned-channel receipt
`1796857003.956199` links the finding to
https://linear.app/superserve/issue/SS-936/public-docs-search-omits-lifecycle-guide-for-lifecycle-query.
Keep investigation updates and later verification on SS-936. Ember reports no
deployed fix or deployment receipt. Root cause remains unknown.

### Explicit execution

Use Node 22+, an installed `playwright-core`, and the existing shared Chrome.
Do not launch another browser or import a profile. With the QA sandbox tools:

```sh
PLAYWRIGHT_CORE_PATH=/opt/vorflux/video-tools/node_modules/playwright-core \
  timeout -k 5 120 node scripts/pending_fix/docs_lifecycle_search.mjs docs-lifecycle-search
```

`PLAYWRIGHT_CORE_PATH` can identify another installed module. Without that value,
Node resolves `playwright-core` normally. This check creates and closes only its
own tab. It uses public documentation only, with no account, resource, billing,
SDK, or API-reference execution. A known omission must exit nonzero, not pass.

Offline assertion tests do not contact the product or require a browser:

```sh
node --test scripts/pending_fix/docs_lifecycle_search.test.mjs
```

The earlier artifact-only reproduction received syntax validation but no live
execution. Do not transfer live manual observations to that script as a pass.
Record live execution of this repository check separately in the PR.

### Review and activation

Every final canary change needs Alejandro or designated human approval before
merge or rollout. Bot review is insufficient.
Merge after human approval; keep unscheduled until the fix is verified and activation is separately approved.
QA retains verification.
Before a separate activation PR, obtain the deployed-fix receipt, run this check,
verify the customer outcome, and obtain final human approval. A merged product
PR or an unexplained pass does not prove deployment or repair.

PD03 code-language/concurrency remains NOT RUN. All API818/authprobe401, Cloud
Logging, AWS returned-endpoint, Google/user-browser, and devbox-retry holds remain.

## stop-paused-detail

Canonical finding: https://linear.app/superserve/issue/SS-939/console-stop-pauses-sandbox-but-crashes-detail-with-undefined-bg.
Nimbus (`7123cba0-9552-4c46-a7f4-9e2bf5b831eb`) has routed ownership only.
No accepted, active, completed, or deployed repair is established.
QA work item `e4a261a0-1d61-5f1b-99f0-3f5d7353ad7d` remains parent-managed.
Keep investigation and live retest updates on SS-939.

### Expected outcome and evidence

One UI Stop must persist API status `paused`. The detail must show `Paused`,
retain the sandbox name, and expose usable Start and More actions controls.
Opening and dismissing More actions must work before and after reload.
The check never clicks Start or Delete. Resume and file-marker persistence remain NOT RUN.

Source-handler Report478v1 on December 12 observed API `paused` followed by
`Cannot read properties of undefined (reading 'bg')` in detail.
Installed revisions: sandbox `6581fca54edd1feb9b8a6beeb2b79274378ba780`,
console `66b30daf0a0a1c40a21a7ae74f19cb5fe79f42ee`.
Root cause remains unknown. The source handler also linked the December 4 evidence on SS-939.
The old VM is unavailable: the handler recorded exact HTTP404 at 07:00:27 UTC on December 13.
Do not reuse the expired devbox or reserve today's separately scheduled devbox run.

Offline tests simulate correct and broken outcomes through the same driver.
The crash simulation has API `paused` and an unusable detail with the reported
`bg` signature. Its expected rejection demonstrates local detection logic only.
It does not prove this executable detects the original deployed defect.
No live browser, API, original-failure detection, repaired-outcome verification,
or deployment qualification is claimed for this executable.

### Explicit future execution prerequisites

Obtain a new, separately authorized fixture; this PR does not authorize creation or execution.
Alejandro or a designated human must approve every final canary change before merge or rollout.
A human must also approve the specific future devbox target and one-Stop action.
Retain fresh account identity, full team UUID and membership, owned disposable
sandbox, region, routing, installed revisions, and the human approval receipt.
Confirm the approved API origin serves GET `/sandboxes/{id}` with top-level
`id` and `status`, as used by `internal/canaryapi.Client.GetSandbox`.
Confirm the exact status selector in the real detail before execution.
Missing identity, ownership, routing, API contract, login, or selector evidence blocks execution.
A receipt is an operator attestation, not automatic verification of ownership or human authority.
Never point this check at production or any held API/AWS endpoint.

Use a private JSON fixture file with these fields (do not commit credentials):

```json
{
  "environment": "devbox",
  "approval_ref": "human-approval-receipt",
  "approved_by": "Alejandro or designated human",
  "identity_receipt": "timestamped account/team/membership evidence reference",
  "ownership_receipt": "owned disposable sandbox and routing evidence reference",
  "account_id": "actual test account ID",
  "team_id": "actual approved full team UUID",
  "sandbox_id": "actual owned sandbox ID",
  "sandbox_name": "actual sandbox heading",
  "region": "approved route/region",
  "console_revision": "installed revision",
  "sandbox_revision": "installed revision",
  "console_url": "https://approved-console-devbox.example.test",
  "api_url": "https://approved-api-devbox.example.test",
  "status_selector": "exact selector for the single detail status badge",
  "expires_at": "replace with approval expiry no more than one hour ahead"
}
```

Use Node 22+, installed `playwright-core`, and the existing shared Chrome/profile
with a valid test-account session. Set `STOP_REPRO_API_KEY` through the approved
secret mechanism for the same test team. Never paste the key into a command or evidence.

```sh
STOP_REPRO_FIXTURE=/path/to/private-fixture.json \
STOP_REPRO_APPROVAL=human-approval-receipt \
PLAYWRIGHT_CORE_PATH=/opt/vorflux/video-tools/node_modules/playwright-core \
  timeout -k 5 240 node scripts/pending_fix/stop_paused_detail.mjs stop-paused-detail
```

The check creates and closes only its own tab. It clicks Stop once, polls only
the approved sandbox GET at most 12 times after Stop, and inspects paused state
after each detail usability check. Each request has a five-second timeout and
rejects redirects. It never creates, resumes, deletes, deploys, or activates resources.
Phase records contain only bounded status/detail evidence, not raw API bodies or keys.
Failure or missing prerequisites exits nonzero; no failure counts as a pass.
The CLI emits a generic failure rather than leaking request or credential details.
Retain sanitized phase evidence and classify fixture blocks separately from product failures.

Offline checks (no browser or product requests):

```sh
node --check scripts/pending_fix/stop_paused_detail.mjs
node --test scripts/pending_fix/*.test.mjs
```

Keep `pending_fix` and `scheduled: false`. Existing active detection stays unchanged.
Activation requires a deployed-fix receipt, live original-failure detection where
feasible (or an explicit limitation), successful live correct-outcome verification,
and a separate final human-reviewed activation PR. Other required reviews remain.
Branch-protection enforcement could not be inspected: GitHub returned HTTP403.
This access limitation does not remove the human approval requirement.
