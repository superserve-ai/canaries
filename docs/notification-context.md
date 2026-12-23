# Notification context

A job's API endpoint identifies its logical realm. Cloud Run location identifies
where the job executes. Neither identifies where a sandbox ran. The previous
policy name remains the suffix of the new display name.

## Coverage and ownership

| Source and owner in this repository | Scope | Example notification family |
| --- | --- | --- |
| `canary_target` | Synthetic API job, scenario, realm, job region, reported placement on terminal failure | Terminal failure, overlapping run, missing completions |
| `janitor` | Synthetic cleanup job, realm, job region | Stale resources, failed run in 24 hours, Cloud Run execution failure |
| `load_runner` | Load job, realm, job region, reported placement on terminal failure | Terminal failure, execution failure, scheduler dispatch failure |
| Staging Terraform root | Shared project filter for Cloud Run jobs, job location and workload unknown | Metrics shutdown failure |
| `lifecycle.Runner` and `cmd/load-runner` | Single Slack summary with observed placement when available | Soak, burst, DAX and load reports. A report has no later resolution event. |

The UI job has no dedicated notification policy here. External channels,
independently configured monitors and their message templates are owned by
the consuming integrations. Check each integration before rollout for filters
or deduplication keyed by exact display name. Migrate those to stable policy
IDs and labels first. Verify the integration includes policy names on open,
repeat and closure, and preserves extracted log labels when available.

## Reading the notification

Example policy names below use the same prefix for each notification state
the channel emits. These are rendering examples, not live notifications.

| Example states | Policy name |
| --- | --- |
| Open, repeat, closed | `[Production East \| target unknown \| job GCP us-east4 \| synthetic] API Canary production-us-east4: soak failed` |
| Open, repeat, closed | `[Production West \| target unknown \| job GCP us-west2 \| synthetic] API Canary Janitor production-us-west2: stale resources` |
| Open, repeat, closed | `[Production East \| target unknown \| job GCP us-east4 \| load] Daily Load production-us-east4: Scheduler dispatch failed` |
| Open, repeat, closed | `[Staging shared \| target unknown \| job GCP unknown] staging API canary: metrics shutdown failed` |

Use `environment`, `realm`, `execution_cloud`, `execution_region`, and
`workload_kind` on policies alongside existing component and target labels.
The legacy `region` label is configuration, not evidence of placement.
A static policy can span multiple placements. Its `workload_cloud` and
`workload_region` defaults are unknown. Prefer the event's bounded extracted
log labels of the same names when present. Preserve that pair on the incident
through resolution. Empty, omitted, inconsistent, mixed and pre-create
placements remain unknown. A synthetic or load source says nothing about
customer impact. No host is supplied by the sandbox create response.

For example, a single run with a confirmed placement can have one of these
summary prefixes. This matrix tests formatting and does not provision probes.

- `[Staging | target GCP us-central1 | job GCP us-central1 | synthetic]`
- `[Production West | target GCP us-west2 | job GCP us-west2 | synthetic]`
- `[Production East | target GCP us-east4 | job GCP us-east4 | synthetic]`
- `[Production East | target AWS Virginia us-east-1 | job GCP us-east4 | synthetic]`
- `[Production East | target AWS Ohio us-east-2 | job GCP us-east4 | load]`

Before promotion, inspect each Terraform plan for in-place policy changes
and unchanged filters, schedules and channel IDs. Verify an existing staging
incident and its closure using the same policy ID. If rollback is needed,
revert the change and deploy the previous job images and policies together.
