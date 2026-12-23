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

## aws-use1-create (SS-960)

Manual production QA only. Use Node 24+. Before execution, retain a timestamped
receipt for the actual test principal, full approved team UUID, membership,
owned disposable fixture scope and verified AWS us-east-1 routing. Set
`QA_VERIFIED_AT` to that UTC timestamp (`YYYY-MM-DDTHH:mm:ss.sssZ`) (under five minutes old),
`QA_USE1_ORIGIN` to the independently verified HTTPS guest origin without a
trailing slash, and `SUPERSERVE_API_KEY` to the corresponding QA key.
The timestamp attests to external checks; the script only checks team scope.

```sh
node scripts/pending_fix/aws_use1_create.mjs aws-use1-create
```

Exit 2 blocks on missing preflight. Exit 1 fails the journey. Reconcile any
uncertain creation or cleanup by exact team and printed name before retrying.
Exit 0 requires create, returned-route marker execution and deletion with 404.
Independently verify actual placement before release sign-off. A 503 does not
establish a capacity cause or a release regression. Keep this unscheduled.
