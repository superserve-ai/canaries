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
    environment = "production"
    managed_by  = "terraform"
  }

  deployment_alerting_roles = toset([
    "roles/logging.configWriter",
    "roles/monitoring.alertPolicyEditor",
    "roles/monitoring.notificationChannelEditor",
  ])

  retain_failed_sandbox     = false
  retain_failed_sandbox_ttl = "2h"

  lifecycle_targets = {
    production-us-west2 = {
      target_region       = "us-west2"
      job_region          = "us-west2"
      api_base_url        = "https://api-usw.superserve.ai"
      preview_domain      = "usw-sandbox.superserve.ai"
      api_key_secret_name = "api-canary-key-production-us-west2"
      otlp_endpoint       = "https://telemetry.googleapis.com"
      vpc_network         = "superserve-production-vpc"
      vpc_subnetwork      = "superserve-usw2-cr-subnet"
      vpc_tags            = ["cr-usw2"]
      vpc_egress          = "PRIVATE_RANGES_ONLY"
    }
  }

  dashboards = {
    canary = {
      display_name = "production canary dashboard"
      definition = templatefile(abspath("${path.module}/../../dashboards/cloud-monitoring/canary-overview.json.tftpl"), {
        project_id               = var.project_id
        environment              = local.labels.environment
        default_region           = "us-east4"
        regions                  = ["us-west2", "us-east4"]
        janitor_job_name_pattern = "api-canary-janitor-production-.*"
      })
    }
  }
}

resource "google_storage_bucket" "locks" {
  project                     = var.project_id
  name                        = "${var.project_id}-api-canary-locks"
  location                    = "US"
  uniform_bucket_level_access = true
  labels                      = local.labels
}

module "lifecycle" {
  for_each = local.lifecycle_targets
  source   = "../../modules/canary_target"

  lifecycle_heartbeat_version = "1"

  project_id                = var.project_id
  job_region                = each.value.job_region
  target_name               = each.key
  environment               = "production"
  target_region             = each.value.target_region
  api_base_url              = each.value.api_base_url
  preview_domain            = each.value.preview_domain
  image                     = var.image
  api_key_secret_name       = each.value.api_key_secret_name
  lock_bucket_name          = google_storage_bucket.locks.name
  otlp_metrics_endpoint     = each.value.otlp_endpoint
  retain_failed_sandbox     = local.retain_failed_sandbox
  retain_failed_sandbox_ttl = local.retain_failed_sandbox_ttl
  scheduler_enabled         = true
  notification_channel_ids  = var.notification_channel_ids
  labels                    = merge(local.labels, { region = each.value.target_region })
  create_alerts             = var.create_alerts
  vpc_connector             = try(each.value.vpc_connector, null)
  vpc_egress                = try(each.value.vpc_egress, "ALL_TRAFFIC")
  vpc_network               = try(each.value.vpc_network, null)
  vpc_subnetwork            = try(each.value.vpc_subnetwork, null)
  vpc_tags                  = try(each.value.vpc_tags, [])
  depends_on                = [google_project_iam_member.deployment_alerting]
}

module "ui_canary" {
  for_each = local.lifecycle_targets
  source   = "../../modules/ui_canary"

  project_id              = var.project_id
  job_region              = each.value.job_region
  target_name             = each.key
  environment             = "production"
  target_region           = each.value.target_region
  console_url             = "https://console.superserve.ai"
  sandbox_id_prefix       = "sb-usw-"
  team_label              = "Canary West · US West"
  image                   = var.ui_canary_image
  scheduler_enabled       = var.ui_scheduler_enabled
  ui_email_secret_name    = "ui-canary-email-${each.key}"
  ui_password_secret_name = "ui-canary-password-${each.key}"
  api_key_secret_name     = module.lifecycle[each.key].api_key_secret_name
  api_base_url            = each.value.api_base_url
  lock_bucket_name        = google_storage_bucket.locks.name
  otlp_metrics_endpoint   = each.value.otlp_endpoint
  labels                  = merge(local.labels, { region = each.value.target_region })
  vpc_connector           = try(each.value.vpc_connector, null)
  vpc_egress              = try(each.value.vpc_egress, "ALL_TRAFFIC")
  vpc_network             = try(each.value.vpc_network, null)
  vpc_subnetwork          = try(each.value.vpc_subnetwork, null)
  vpc_tags                = try(each.value.vpc_tags, [])
}

module "template" {
  for_each = local.lifecycle_targets
  source   = "../../modules/canary_target"

  scenario                  = "template"
  create_api_key_secret     = false
  scheduler_cron            = "0 * * * *"
  job_timeout               = "1800s"
  run_timeout               = "25m"
  lock_ttl                  = "30m"
  missing_runs_window       = "2h"
  create_alerts             = var.create_alerts
  project_id                = var.project_id
  job_region                = each.value.job_region
  target_name               = each.key
  environment               = "production"
  target_region             = each.value.target_region
  api_base_url              = each.value.api_base_url
  preview_domain            = each.value.preview_domain
  image                     = var.image
  api_key_secret_name       = module.lifecycle[each.key].api_key_secret_name
  lock_bucket_name          = google_storage_bucket.locks.name
  otlp_metrics_endpoint     = each.value.otlp_endpoint
  retain_failed_sandbox     = local.retain_failed_sandbox
  retain_failed_sandbox_ttl = local.retain_failed_sandbox_ttl
  notification_channel_ids  = var.notification_channel_ids
  labels                    = merge(local.labels, { region = each.value.target_region })
  vpc_connector             = try(each.value.vpc_connector, null)
  vpc_egress                = try(each.value.vpc_egress, "ALL_TRAFFIC")
  vpc_network               = try(each.value.vpc_network, null)
  vpc_subnetwork            = try(each.value.vpc_subnetwork, null)
  vpc_tags                  = try(each.value.vpc_tags, [])
  depends_on                = [google_project_iam_member.deployment_alerting]
}

module "snapshot" {
  for_each = local.lifecycle_targets
  source   = "../../modules/canary_target"

  scenario                  = "snapshot"
  create_api_key_secret     = false
  scheduler_cron            = "*/15 * * * *"
  job_timeout               = "900s"
  run_timeout               = "10m"
  lock_ttl                  = "15m"
  missing_runs_window       = "45m"
  create_alerts             = var.create_alerts
  project_id                = var.project_id
  job_region                = each.value.job_region
  target_name               = each.key
  environment               = "production"
  target_region             = each.value.target_region
  api_base_url              = each.value.api_base_url
  preview_domain            = each.value.preview_domain
  image                     = var.image
  api_key_secret_name       = module.lifecycle[each.key].api_key_secret_name
  lock_bucket_name          = google_storage_bucket.locks.name
  otlp_metrics_endpoint     = each.value.otlp_endpoint
  retain_failed_sandbox     = local.retain_failed_sandbox
  retain_failed_sandbox_ttl = local.retain_failed_sandbox_ttl
  notification_channel_ids  = var.notification_channel_ids
  labels                    = merge(local.labels, { region = each.value.target_region })
  vpc_connector             = try(each.value.vpc_connector, null)
  vpc_egress                = try(each.value.vpc_egress, "ALL_TRAFFIC")
  vpc_network               = try(each.value.vpc_network, null)
  vpc_subnetwork            = try(each.value.vpc_subnetwork, null)
  vpc_tags                  = try(each.value.vpc_tags, [])
  depends_on                = [google_project_iam_member.deployment_alerting]
}

# Daily runs of the public burst and dax benchmarks; each posts its result to
# Slack. Terraform creates the webhook secret container only.
resource "google_secret_manager_secret" "benchmark_slack_webhook" {
  project   = var.project_id
  secret_id = "canary-benchmark-slack-webhook"

  replication {
    auto {}
  }

  labels = local.labels
}

# This existing staging runtime identity must read the populated production
# reporting secret before the staging daily job is created.
resource "google_secret_manager_secret_iam_member" "staging_load_reporting_accessor" {
  project   = var.project_id
  secret_id = google_secret_manager_secret.benchmark_slack_webhook.secret_id
  role      = "roles/secretmanager.secretAccessor"
  member    = "serviceAccount:sbx-load-runner-staging@rayai-dev.iam.gserviceaccount.com"
}

module "daily_load" {
  for_each = local.lifecycle_targets
  source   = "../../modules/load_runner"

  project_id                = var.project_id
  job_region                = each.value.job_region
  target_name               = each.key
  environment               = "production"
  target_region             = each.value.target_region
  api_base_url              = each.value.api_base_url
  preview_domain            = each.value.preview_domain
  image                     = var.load_runner_image
  api_key_secret_name       = module.lifecycle[each.key].api_key_secret_name
  lock_bucket_name          = google_storage_bucket.locks.name
  otlp_metrics_endpoint     = each.value.otlp_endpoint
  slack_webhook_secret_name = google_secret_manager_secret.benchmark_slack_webhook.secret_id
  scheduler_enabled         = var.daily_load_scheduler_enabled
  scheduler_cron            = "30 22 * * *"
  daily_window_start        = "22:30"
  daily_window_end          = "22:57"
  notification_channel_ids  = var.oncall_notification_channel_ids
  create_alerts             = var.create_alerts
  labels                    = merge(local.labels, { region = each.value.target_region })
  vpc_connector             = try(each.value.vpc_connector, null)
  vpc_egress                = try(each.value.vpc_egress, "ALL_TRAFFIC")
  vpc_network               = try(each.value.vpc_network, null)
  vpc_subnetwork            = try(each.value.vpc_subnetwork, null)
  vpc_tags                  = try(each.value.vpc_tags, [])
  depends_on                = [google_project_iam_member.deployment_alerting]
}

module "burst" {
  for_each = local.lifecycle_targets
  source   = "../../modules/canary_target"

  scenario                  = "burst"
  create_api_key_secret     = false
  scheduler_cron            = "0 12 * * *"
  scheduler_time_zone       = "America/Los_Angeles"
  job_timeout               = "900s"
  run_timeout               = "10m"
  lock_ttl                  = "15m"
  missing_runs_window       = "27h"
  missing_runs_duration     = "0s" # lookback plus retest window must be at most 25h
  extra_env                 = { HTTP_TIMEOUT = "2m" }
  slack_webhook_secret_name = google_secret_manager_secret.benchmark_slack_webhook.secret_id
  create_alerts             = var.create_alerts
  project_id                = var.project_id
  job_region                = each.value.job_region
  target_name               = each.key
  environment               = "production"
  target_region             = each.value.target_region
  api_base_url              = each.value.api_base_url
  preview_domain            = each.value.preview_domain
  image                     = var.image
  api_key_secret_name       = module.lifecycle[each.key].api_key_secret_name
  lock_bucket_name          = google_storage_bucket.locks.name
  otlp_metrics_endpoint     = each.value.otlp_endpoint
  retain_failed_sandbox     = local.retain_failed_sandbox
  retain_failed_sandbox_ttl = local.retain_failed_sandbox_ttl
  notification_channel_ids  = var.notification_channel_ids
  labels                    = merge(local.labels, { region = each.value.target_region })
  vpc_connector             = try(each.value.vpc_connector, null)
  vpc_egress                = try(each.value.vpc_egress, "ALL_TRAFFIC")
  vpc_network               = try(each.value.vpc_network, null)
  vpc_subnetwork            = try(each.value.vpc_subnetwork, null)
  vpc_tags                  = try(each.value.vpc_tags, [])
  depends_on                = [google_project_iam_member.deployment_alerting]
}

module "dax" {
  for_each = local.lifecycle_targets
  source   = "../../modules/canary_target"

  scenario                  = "dax"
  create_api_key_secret     = false
  scheduler_cron            = "30 12 * * *"
  scheduler_time_zone       = "America/Los_Angeles"
  job_timeout               = "2700s"
  run_timeout               = "40m"
  lock_ttl                  = "45m"
  missing_runs_window       = "27h"
  missing_runs_duration     = "0s" # lookback plus retest window must be at most 25h
  extra_env                 = { HTTP_TIMEOUT = "11m" }
  slack_webhook_secret_name = google_secret_manager_secret.benchmark_slack_webhook.secret_id
  create_alerts             = var.create_alerts
  project_id                = var.project_id
  job_region                = each.value.job_region
  target_name               = each.key
  environment               = "production"
  target_region             = each.value.target_region
  api_base_url              = each.value.api_base_url
  preview_domain            = each.value.preview_domain
  image                     = var.image
  api_key_secret_name       = module.lifecycle[each.key].api_key_secret_name
  lock_bucket_name          = google_storage_bucket.locks.name
  otlp_metrics_endpoint     = each.value.otlp_endpoint
  retain_failed_sandbox     = local.retain_failed_sandbox
  retain_failed_sandbox_ttl = local.retain_failed_sandbox_ttl
  notification_channel_ids  = var.notification_channel_ids
  labels                    = merge(local.labels, { region = each.value.target_region })
  vpc_connector             = try(each.value.vpc_connector, null)
  vpc_egress                = try(each.value.vpc_egress, "ALL_TRAFFIC")
  vpc_network               = try(each.value.vpc_network, null)
  vpc_subnetwork            = try(each.value.vpc_subnetwork, null)
  vpc_tags                  = try(each.value.vpc_tags, [])
  depends_on                = [google_project_iam_member.deployment_alerting]
}

# Keep the six-hour run separate from the short lifecycle canaries.
module "soak" {
  for_each = local.lifecycle_targets
  source   = "../../modules/canary_target"

  scenario              = "soak"
  create_api_key_secret = false
  scheduler_cron        = "0 0,12 * * *"
  scheduler_time_zone   = "America/Los_Angeles"
  job_timeout           = "22800s"
  run_timeout           = "6h15m"
  lock_ttl              = "6h30m"
  missing_runs_window   = "19h"
  extra_env = {
    CANARY_SOAK_DURATION = "6h"
    CANARY_SOAK_INTERVAL = "1m"
    RESOURCE_TTL         = "6h30m"
  }
  slack_webhook_secret_name = google_secret_manager_secret.benchmark_slack_webhook.secret_id
  create_alerts             = var.create_alerts
  project_id                = var.project_id
  job_region                = each.value.job_region
  target_name               = each.key
  environment               = "production"
  target_region             = each.value.target_region
  api_base_url              = each.value.api_base_url
  preview_domain            = each.value.preview_domain
  image                     = var.image
  api_key_secret_name       = module.lifecycle[each.key].api_key_secret_name
  lock_bucket_name          = google_storage_bucket.locks.name
  otlp_metrics_endpoint     = each.value.otlp_endpoint
  retain_failed_sandbox     = false
  retain_failed_sandbox_ttl = local.retain_failed_sandbox_ttl
  notification_channel_ids  = var.notification_channel_ids
  labels                    = merge(local.labels, { region = each.value.target_region })
  vpc_connector             = try(each.value.vpc_connector, null)
  vpc_egress                = try(each.value.vpc_egress, "ALL_TRAFFIC")
  vpc_network               = try(each.value.vpc_network, null)
  vpc_subnetwork            = try(each.value.vpc_subnetwork, null)
  vpc_tags                  = try(each.value.vpc_tags, [])
  depends_on                = [google_project_iam_member.deployment_alerting]
}

module "janitor" {
  for_each = local.lifecycle_targets
  source   = "../../modules/janitor"

  project_id                = var.project_id
  job_region                = each.value.job_region
  target_name               = each.key
  environment               = "production"
  api_base_url              = each.value.api_base_url
  preview_domain            = each.value.preview_domain
  image                     = var.image
  api_key_secret_name       = each.value.api_key_secret_name
  lock_bucket_name          = google_storage_bucket.locks.name
  otlp_metrics_endpoint     = each.value.otlp_endpoint
  retain_failed_sandbox     = local.retain_failed_sandbox
  retain_failed_sandbox_ttl = local.retain_failed_sandbox_ttl
  notification_channel_ids  = var.notification_channel_ids
  labels                    = merge(local.labels, { region = each.value.target_region })
  enable_alerts             = false
  vpc_connector             = try(each.value.vpc_connector, null)
  vpc_egress                = try(each.value.vpc_egress, "ALL_TRAFFIC")
  vpc_network               = try(each.value.vpc_network, null)
  vpc_subnetwork            = try(each.value.vpc_subnetwork, null)
  vpc_tags                  = try(each.value.vpc_tags, [])
  depends_on                = [google_project_iam_member.deployment_alerting]
}

module "dashboard" {
  source = "../../modules/dashboard"

  project_id = var.project_id
  dashboards = local.dashboards
}

module "permissions" {
  for_each = local.lifecycle_targets
  source   = "../../modules/permissions"

  project_id                              = var.project_id
  lock_bucket_name                        = google_storage_bucket.locks.name
  lifecycle_runtime_service_account_email = module.lifecycle[each.key].runtime_service_account_email
  janitor_runtime_service_account_email   = module.janitor[each.key].runtime_service_account_email
  template_runtime_service_account_email  = module.template[each.key].runtime_service_account_email
  snapshot_runtime_service_account_email  = module.snapshot[each.key].runtime_service_account_email
  benchmark_runtime_service_account_emails = {
    burst = module.burst[each.key].runtime_service_account_email
    dax   = module.dax[each.key].runtime_service_account_email
    soak  = module.soak[each.key].runtime_service_account_email
  }
}

resource "google_project_iam_member" "deployment_alerting" {
  for_each = local.deployment_alerting_roles

  project = var.project_id
  role    = each.value
  member  = "serviceAccount:${var.deployment_service_account_email}"
}
