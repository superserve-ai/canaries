removed {
  from = google_logging_project_bucket_config.alert_sql

  lifecycle {
    destroy = false
  }
}

removed {
  from = google_logging_linked_dataset.alert_sql

  lifecycle {
    destroy = false
  }
}

locals {
  labels = {
    environment = "staging"
    region      = "us-central1"
    managed_by  = "terraform"
  }

  deployment_alerting_roles = toset([
    "roles/logging.configWriter",
    "roles/monitoring.alertPolicyEditor",
    "roles/monitoring.notificationChannelEditor",
  ])

  otlp_endpoint             = "https://telemetry.googleapis.com"
  retain_failed_sandbox     = true
  retain_failed_sandbox_ttl = "2h"

  dashboards = {
    canary = {
      display_name = "staging canary dashboard"
      definition = templatefile(abspath("${path.module}/../../../dashboards/cloud-monitoring/canary-overview.json.tftpl"), {
        project_id               = var.project_id
        environment              = local.labels.environment
        default_region           = "us-central1"
        regions                  = ["us-central1"]
        janitor_job_name_pattern = "api-canary-janitor-staging-us-central1"
      })
    }
  }
}

resource "google_storage_bucket" "locks" {
  project                     = var.project_id
  name                        = "${var.project_id}-api-canary-locks"
  location                    = "US-CENTRAL1"
  uniform_bucket_level_access = true
  labels                      = local.labels
}

module "lifecycle" {
  source = "../../../modules/canary_target"

  project_id                = var.project_id
  job_region                = var.job_region
  target_name               = "staging-us-central1"
  environment               = "staging"
  target_region             = "us-central1"
  api_base_url              = "https://api-staging.superserve.ai"
  preview_domain            = "staging-sandbox.superserve.ai"
  image                     = var.image
  api_key_secret_name       = "api-canary-key-staging-us-central1"
  lock_bucket_name          = google_storage_bucket.locks.name
  otlp_metrics_endpoint     = local.otlp_endpoint
  retain_failed_sandbox     = local.retain_failed_sandbox
  retain_failed_sandbox_ttl = local.retain_failed_sandbox_ttl
  manual_staging_opt_in     = true
  notification_channel_ids  = var.notification_channel_ids
  labels                    = local.labels
  create_alerts             = var.create_alerts
  vpc_connector             = "projects/rayai-dev/locations/us-central1/connectors/ss-vpc-conn-f1b3552"
  vpc_egress                = "ALL_TRAFFIC"
  depends_on                = [google_project_iam_member.deployment_alerting]
}

module "ui_canary" {
  source = "../../../modules/ui_canary"

  project_id                   = var.project_id
  job_region                   = var.job_region
  target_name                  = "staging-us-central1"
  environment                  = "staging"
  target_region                = "us-central1"
  console_url                  = "https://console-staging.superserve.ai"
  team_label                   = "superserve.canary@gmail.com"
  image                        = var.ui_canary_image
  scheduler_enabled            = var.ui_scheduler_enabled
  ui_email_secret_name         = "ui-canary-email-staging-us-central1"
  ui_password_secret_name      = "ui-canary-password-staging-us-central1"
  ui_vercel_bypass_secret_name = "ui-canary-vercel-bypass-staging-us-central1"
  api_key_secret_name          = module.lifecycle.api_key_secret_name
  api_base_url                 = "https://api-staging.superserve.ai"
  lock_bucket_name             = google_storage_bucket.locks.name
  otlp_metrics_endpoint        = local.otlp_endpoint
  labels                       = local.labels
  vpc_connector                = "projects/rayai-dev/locations/us-central1/connectors/ss-vpc-conn-f1b3552"
  vpc_egress                   = "ALL_TRAFFIC"
}

module "template" {
  source = "../../../modules/canary_target"

  scenario                  = "template"
  create_api_key_secret     = false
  scheduler_cron            = "0 * * * *"
  job_timeout               = "1800s"
  run_timeout               = "25m"
  lock_ttl                  = "30m"
  missing_runs_window       = "2h"
  project_id                = var.project_id
  job_region                = var.job_region
  target_name               = "staging-us-central1"
  environment               = "staging"
  target_region             = "us-central1"
  api_base_url              = "https://api-staging.superserve.ai"
  preview_domain            = "staging-sandbox.superserve.ai"
  image                     = var.image
  api_key_secret_name       = module.lifecycle.api_key_secret_name
  lock_bucket_name          = google_storage_bucket.locks.name
  otlp_metrics_endpoint     = local.otlp_endpoint
  retain_failed_sandbox     = local.retain_failed_sandbox
  retain_failed_sandbox_ttl = local.retain_failed_sandbox_ttl
  manual_staging_opt_in     = true
  notification_channel_ids  = var.notification_channel_ids
  labels                    = local.labels
  create_alerts             = var.create_alerts
  vpc_connector             = "projects/rayai-dev/locations/us-central1/connectors/ss-vpc-conn-f1b3552"
  vpc_egress                = "ALL_TRAFFIC"
  depends_on                = [google_project_iam_member.deployment_alerting]
}

module "snapshot" {
  source = "../../../modules/canary_target"

  scenario                  = "snapshot"
  create_api_key_secret     = false
  scheduler_cron            = "*/15 * * * *"
  job_timeout               = "900s"
  run_timeout               = "10m"
  lock_ttl                  = "15m"
  missing_runs_window       = "45m"
  project_id                = var.project_id
  job_region                = var.job_region
  target_name               = "staging-us-central1"
  environment               = "staging"
  target_region             = "us-central1"
  api_base_url              = "https://api-staging.superserve.ai"
  preview_domain            = "staging-sandbox.superserve.ai"
  image                     = var.image
  api_key_secret_name       = module.lifecycle.api_key_secret_name
  lock_bucket_name          = google_storage_bucket.locks.name
  otlp_metrics_endpoint     = local.otlp_endpoint
  retain_failed_sandbox     = local.retain_failed_sandbox
  retain_failed_sandbox_ttl = local.retain_failed_sandbox_ttl
  manual_staging_opt_in     = true
  notification_channel_ids  = var.notification_channel_ids
  labels                    = local.labels
  create_alerts             = var.create_alerts
  vpc_connector             = "projects/rayai-dev/locations/us-central1/connectors/ss-vpc-conn-f1b3552"
  vpc_egress                = "ALL_TRAFFIC"
  depends_on                = [google_project_iam_member.deployment_alerting]
}

resource "google_service_account" "load_runner" {
  project      = var.project_id
  account_id   = "sbx-load-runner-staging"
  display_name = "Sandbox Load Runner staging"
}

resource "google_secret_manager_secret_iam_member" "load_runner_staging_accessor" {
  project   = var.project_id
  secret_id = module.lifecycle.api_key_secret_name
  role      = "roles/secretmanager.secretAccessor"
  member    = "serviceAccount:${google_service_account.load_runner.email}"
}

resource "google_cloud_run_v2_job" "load_runner" {
  project             = var.project_id
  name                = "sandbox-load-runner-staging-us-central1"
  location            = var.job_region
  deletion_protection = false
  labels = merge(local.labels, {
    component = "sandbox-load-runner"
  })
  depends_on = [
    module.lifecycle,
    google_secret_manager_secret_iam_member.load_runner_staging_accessor,
  ]

  template {
    labels = merge(local.labels, {
      component = "sandbox-load-runner"
    })

    template {
      service_account = google_service_account.load_runner.email
      timeout         = "3600s"
      max_retries     = 0

      vpc_access {
        connector = "projects/rayai-dev/locations/us-central1/connectors/ss-vpc-conn-f1b3552"
        egress    = "ALL_TRAFFIC"
      }

      containers {
        image   = var.load_runner_image
        command = ["/load-runner"]

        # This deployment is staging-only by configuration, but the binary is
        # environment-agnostic and can be deployed separately for production.
        env {
          name  = "CANARY_ENVIRONMENT"
          value = "staging"
        }
        env {
          name  = "CANARY_JOB_REGION"
          value = var.job_region
        }
        env {
          name  = "CANARY_REGION"
          value = "us-central1"
        }
        env {
          name  = "CANARY_TARGET"
          value = "staging-us-central1"
        }
        env {
          name  = "API_BASE_URL"
          value = "https://api-staging.superserve.ai"
        }
        env {
          name  = "PREVIEW_DOMAIN"
          value = "staging-sandbox.superserve.ai"
        }
        env {
          name  = "CANARY_RUNTIME"
          value = "cloud-run"
        }
        env {
          name  = "CANARY_LOCK_BACKEND"
          value = "gcs"
        }
        env {
          name  = "LOCK_BUCKET"
          value = google_storage_bucket.locks.name
        }
        env {
          name  = "LOAD_TEST_LOCK_TTL"
          value = "45m"
        }
        env {
          name  = "LOAD_TEST_BENCHMARK_GUARD"
          value = "true"
        }
        env {
          name  = "LOAD_TEST_EXTERNAL_BENCHMARK_GUARD"
          value = "true"
        }
        env {
          name  = "LOAD_TEST_GLOBAL_LOCK"
          value = "true"
        }
        env {
          name  = "LOAD_TEST_OPERATIONS"
          value = "100"
        }
        env {
          name  = "LOAD_TEST_CONCURRENCY"
          value = "10"
        }
        env {
          name  = "LOAD_TEST_RESOURCE_TTL"
          value = "2h"
        }
        env {
          name  = "LOAD_TEST_RUN_TIMEOUT"
          value = "30m"
        }
        env {
          name  = "LOAD_TEST_SANDBOX_TEMPLATE"
          value = "superserve/python-3.11"
        }
        env {
          name  = "OTEL_SERVICE_NAME"
          value = "superserve-sandbox-load-runner"
        }
        env {
          name  = "OTEL_ENVIRONMENT"
          value = "staging"
        }
        env {
          name  = "OTEL_EXPORTER_OTLP_ENDPOINT"
          value = local.otlp_endpoint
        }
        env {
          name = "OTEL_RESOURCE_ATTRIBUTES"
          value = join(",", [
            "gcp.project_id=${var.project_id}",
            "cloud.region=us-central1",
            "deployment.environment.name=staging",
          ])
        }
        env {
          name = "CANARY_API_KEY_STAGING"
          value_source {
            secret_key_ref {
              secret  = module.lifecycle.api_key_secret_name
              version = "latest"
            }
          }
        }
      }
    }
  }
}

module "daily_load" {
  source = "../../../modules/load_runner"

  project_id                     = var.project_id
  job_region                     = var.job_region
  target_name                    = "staging-us-central1"
  environment                    = "staging"
  target_region                  = "us-central1"
  api_base_url                   = "https://api-staging.superserve.ai"
  preview_domain                 = "staging-sandbox.superserve.ai"
  image                          = var.load_runner_image
  api_key_secret_name            = module.lifecycle.api_key_secret_name
  lock_bucket_name               = google_storage_bucket.locks.name
  otlp_metrics_endpoint          = local.otlp_endpoint
  create_runtime_service_account = false
  runtime_service_account_email  = google_service_account.load_runner.email
  manage_api_key_access          = false
  manage_slack_webhook_access    = false
  slack_webhook_secret_name      = "projects/887554770957/secrets/canary-benchmark-slack-webhook"
  scheduler_enabled              = var.daily_load_scheduler_enabled
  scheduler_cron                 = "45 7 * * *"
  daily_window_start             = "07:45"
  daily_window_end               = "08:12"
  notification_channel_ids       = var.oncall_notification_channel_ids
  create_alerts                  = var.create_alerts
  labels                         = local.labels
  vpc_connector                  = "projects/rayai-dev/locations/us-central1/connectors/ss-vpc-conn-f1b3552"
  vpc_egress                     = "ALL_TRAFFIC"
  # The production 1000 x 100 load halts early on the two small staging hosts;
  # match the manual staging job's 100 lifecycles at 10 concurrent.
  load_operations  = 100
  load_concurrency = 10
  depends_on = [
    google_secret_manager_secret_iam_member.load_runner_staging_accessor,
    google_project_iam_member.deployment_alerting,
  ]
}

module "janitor" {
  source = "../../../modules/janitor"

  project_id                = var.project_id
  job_region                = var.job_region
  target_name               = "staging-us-central1"
  environment               = "staging"
  api_base_url              = "https://api-staging.superserve.ai"
  preview_domain            = "staging-sandbox.superserve.ai"
  image                     = var.image
  api_key_secret_name       = "api-canary-key-staging-us-central1"
  lock_bucket_name          = google_storage_bucket.locks.name
  otlp_metrics_endpoint     = local.otlp_endpoint
  retain_failed_sandbox     = local.retain_failed_sandbox
  retain_failed_sandbox_ttl = local.retain_failed_sandbox_ttl
  notification_channel_ids  = var.notification_channel_ids
  labels                    = local.labels
  create_alerts             = var.create_alerts
  vpc_connector             = "projects/rayai-dev/locations/us-central1/connectors/ss-vpc-conn-f1b3552"
  vpc_egress                = "ALL_TRAFFIC"
  depends_on                = [google_project_iam_member.deployment_alerting]
}

module "dashboard" {
  source = "../../../modules/dashboard"

  project_id = var.project_id
  dashboards = local.dashboards
}

module "permissions" {
  source = "../../../modules/permissions"

  project_id                              = var.project_id
  lock_bucket_name                        = google_storage_bucket.locks.name
  lifecycle_runtime_service_account_email = module.lifecycle.runtime_service_account_email
  janitor_runtime_service_account_email   = module.janitor.runtime_service_account_email
  template_runtime_service_account_email  = module.template.runtime_service_account_email
  snapshot_runtime_service_account_email  = module.snapshot.runtime_service_account_email
}

resource "google_project_iam_member" "deployment_alerting" {
  for_each = local.deployment_alerting_roles

  project = var.project_id
  role    = each.value
  member  = "serviceAccount:${var.deployment_service_account_email}"
}

resource "google_monitoring_alert_policy" "metrics_shutdown_failed" {
  count                 = var.create_alerts ? 1 : 0
  project               = var.project_id
  display_name          = "[Staging shared | target unknown | job GCP unknown] staging API canary: metrics shutdown failed"
  combiner              = "OR"
  enabled               = true
  notification_channels = var.notification_channel_ids
  depends_on            = [google_project_iam_member.deployment_alerting]

  lifecycle {
    precondition {
      condition     = !var.create_alerts || length(var.notification_channel_ids) > 0
      error_message = "notification_channel_ids must be set when create_alerts is enabled"
    }
  }

  conditions {
    display_name = "Cloud Run logs contain metrics shutdown failed"

    condition_matched_log {
      filter = "resource.type=\"cloud_run_job\" AND severity>=WARNING AND jsonPayload.message=\"metrics shutdown failed\""
    }
  }

  alert_strategy {
    notification_rate_limit {
      period = "300s"
    }
    auto_close = "1800s"
  }

  documentation {
    content   = "The project-wide Cloud Run filter saw a metrics shutdown failure. The job and its workload are not necessarily a canary. Review the Cloud Run Job logs and verify OTLP connectivity before treating the run as healthy."
    mime_type = "text/markdown"
  }

  user_labels = merge(local.labels, {
    scope            = "shared"
    realm            = "unknown"
    workload_cloud   = "unknown"
    workload_region  = "unknown"
    workload_kind    = "unknown"
    execution_cloud  = "gcp"
    execution_region = "unknown"
  })
}
