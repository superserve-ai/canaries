# December 14 console reproductions

These two checks assert correct customer outcomes. Both remain `pending_fix`
and `scheduled: false` in the existing manifest. Nimbus owns both repair TODOs;
no fix, deployed-fix receipt, or live retest exists in this proposal.
Alejandro or a designated human must approve final changes before merge or rollout.
Activation needs a separate human-reviewed PR after deployed-fix verification.

## Confirmed scope

- `invite-default-team-admin-copy`: the untouched invitation dialog must say
  that invites join as Team Admin (`team_admin`), not Owner with full access.
  Canonical issue: https://linear.app/superserve/issue/SS-940/default-invitation-dialog-says-owner-instead-of-intended-team-admin
  This check opens the dialog but never sends an invitation or changes a role.
  It does not establish the accepted grant or invitation acceptance behavior.
- `cross-team-terminal-not-found-recovery`: authenticated disposable actor B,
  active in owned team B and not a member of owned team A, opens A's terminal.
  The exact detail GET must return 404. The UI must show an explicit denied or
  not-found state, no blank loading skeleton, no terminal input or protected
  marker, and an enabled recovery action that opens a usable sandbox list.
  Canonical issue: https://linear.app/superserve/issue/SS-941/cross-team-terminal-detail-404-leaves-blank-loading-ui-without
  This is a presentation/recovery check, not a cross-team API exec test.
  The ten-second UI outcome deadline is not proof of a retry-delay mechanism.

Source report: https://us1.vorflux.com/e51ec58c-0421-5e94-b76c-22c5643527fd/agent-sessions/d00ea0f5-5f81-4687-9517-ec374634751f?tab=testReport

Source installed console: `5582207d160d53cb2052bacdb8dcdedb5b09b968`.
Source installed sandbox: `6581fca54edd1feb9b8a6beeb2b79274378ba780`.
Source totals: FAILED, 4 passed, 2 failed, 8 blocked across 14 cases.
Those totals are historical live QA, not execution of these new checks.
Sanitized terminal screenshot: https://api.us1.vorflux.com/assets/artifacts/ZTUxZWM1OGMtMDQyMS01ZTk0LWI3NmMtMjJjNTY0MzUyN2ZkOmY6OTI2Ng.kwNKWQSFawvTcwVCsbroamWwudSxwg6yzVeas6LQBCw.png

The actual issued-key resource matrix was NOT RUN. Cross-team API exec denial
was NOT EXERCISED. Invitation unavailable cause remains unresolved despite full
URL fidelity because the immediate recipient actor receipt is absent.
Do not convert those gaps into defects. No protected data or input appeared in
the source terminal observation. A 404 retry-delay is only an inferred mechanism.

## Offline verification and selection

```sh
node --check scripts/pending_fix/console_dec14.mjs
node --test scripts/pending_fix/console_dec14.test.mjs
node --test scripts/pending_fix/*.test.mjs
node scripts/pending_fix/console_dec14.mjs --scheduled
```

The last command only prints the active scheduled manifest selection; it executes
nothing. Currently it returns `ids: []`. Pending entries stay excluded even if
their scheduled flag changes. An explicit stable ID selects its pending entry.
Unknown names and missing receipts fail before loading Playwright.
No workflow, active runner, schedule, or deployed binary changes here.
PR 53's Stop reproduction remains separate and untouched:
https://github.com/superserve-ai/canaries/pull/53

## Future explicit execution (not authorized by this proposal)

Use Node 22+, installed `playwright-core`, and the existing shared Chrome.
Read the current browser-testing skill before future execution.
Never start another browser or import a profile. The script creates and closes
only its own page, then disconnects from Chrome.

```sh
PLAYWRIGHT_CORE_PATH=/path/to/installed/playwright-core \
  timeout -k 5 90 node scripts/pending_fix/console_dec14.mjs \
  invite-default-team-admin-copy /private/approved-receipt.json
PLAYWRIGHT_CORE_PATH=/path/to/installed/playwright-core \
  timeout -k 5 90 node scripts/pending_fix/console_dec14.mjs \
  cross-team-terminal-not-found-recovery /private/approved-receipt.json
```

There is no default URL, login, fixture creation, API probe, exec, retry, or
mutation. Do not run these commands in this offline-only authoring task.
The receipt must be private, fresh within 15 minutes, and verified for owned disposable
fixtures within the already-authorized QA scope. No new human approval is
required to execute already-authorized QA. This authoring task remains offline-only.
Only a loopback forwarded disposable devbox origin is accepted.

Required common receipt fields:

- `scenario`: exact stable ID; `fixtureScopeVerified: true`;
  `environment: "disposable-devbox"`; `origin`, for example `http://localhost:3000`.
- `capturedAt`: ISO timestamp; `actorId`, `teamId`: actual owned full UUIDs;
  `activeMembership: true`; `ownsFixtures: true`.
- `membershipReceipt`, `scopeReceipt`, `routingReceipt`: verified active membership,
  owned-disposable-fixture scope, and intended routing evidence.
- `consoleRevision`, `sandboxRevision`: verified fixture revisions.
- `selectors.actorIdentity`, `selectors.teamIdentity`: visible identity elements
  that contain the actual actor ID and team ID immediately before the action.
  If the console cannot expose those identity receipts, execution stays blocked.

Invitation-specific fields:

- `entryURL`: same-origin team settings URL.
- `selectors.inviteTrigger`: opens the dialog without submitting.
- `selectors.inviteDialog`: unique invitation dialog.
- `selectors.defaultCopy`: role copy inside that dialog, not unrelated page text.

Terminal-specific fields:

- `terminalURL`, `detailURL`, `recoveryURL`: exact same-origin terminal, detail
  GET, and B's sandbox-list URLs. Response matching uses the exact detail URL.
- `otherActorId`, `otherTeamId`: distinct owned A full UUIDs;
  `ownsOtherTeamAndSandbox: true`; `memberOfOtherTeam: false` for B.
- `protectedMarker`: an existing unique disposable A marker, at least 16 characters.
- `selectors.denial`, `loading`, `terminalInput`, `recovery`, `sandboxList`:
  unique selectors for the terminal content, not unrelated page elements.
  `loading` must identify the original blank skeleton. `sandboxList` must identify
  the usable list, including its valid empty state, not just a shell heading.

Selectors are fixture inputs, not claims of stable application selectors.
Verify selector scope against the intended devbox before execution.
The protected-marker check is a limited UI sentinel, not a complete data-leak audit.
Never put secrets, invitation tokens, or real customer data in the receipt.
Missing selectors or receipts are fixture blockers, not product failures.

## Review and activation stops

Local same-head Codex review remains BLOCKED by the independently confirmed
`openai-pavitra-vorflux` HTTP401 `expired_secret_key`. Renewal was requested.
Do not retry Codex, the provider, or credentials until renewal is confirmed.
Do not substitute providers/connections or repeat access requests.
This proposal does not claim that offline fixtures replace Codex or human review.

Before activation: obtain deployed-fix evidence, run the explicit reproduction,
verify the correct customer outcome, record original-defect detection where
feasible and its limits, then obtain final human approval in a separate PR.
Keep investigation and live retest results on SS-940 and SS-941.
