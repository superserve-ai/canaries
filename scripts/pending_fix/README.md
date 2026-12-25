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

## snapshot-after-active-create

Owner: Sandbox API. Nimbus handled initial triage only. Confirm the implementation bot before finalizing.
Three of four reported immediate attempts returned 409. One mentioned `starting`.
Both controls with a sandbox poll passed. The cause is unknown.

Run only with a complete, sanitized JSON array on stdin. Replace IDs with
consistent aliases (letters, digits, `_`, `-`). Omit headers, tokens, request
bodies and unrelated response fields. Preserve every exchange in order.
Set `immediate` to true only for the first attempt without any wait, polling
or retry after create. The verifier cannot detect omitted events or delays.

```sh
node scripts/pending_fix/snapshot_after_active_create.mjs snapshot-after-active-create <<'JSON'
[
  {"method":"POST","path":"/sandboxes","http":201,"body":{"id":"box","status":"active"}},
  {"method":"POST","path":"/sandboxes/box/snapshot","immediate":true,"http":201,"body":{"id":"snap","sandbox_id":"box","status":"ready"}}
]
JSON
node --test scripts/pending_fix/snapshot_after_active_create.test.mjs
```

For 202 `creating`, append only `GET /snapshots/snap` exchanges with HTTP 200
and the same snapshot and source IDs. The last must be `ready`; any earlier
reads must be `creating`. A replay or a later success cannot excuse a 409.

This offline check never contacts the API. It does not change active detection.
Alejandro or a designated human must approve the final head before merge.
Keep it unscheduled. Require evidence of deployment and verification of the
immediate outcome before a separate human-approved activation PR.
