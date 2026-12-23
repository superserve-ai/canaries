mock_provider "google" {}

variables {
  project_id            = "rayai-prod"
  job_region            = "us-east4"
  target_name           = "production-us-east4"
  environment           = "production"
  target_region         = "us-east4"
  api_base_url          = "https://api.example.test"
  preview_domain        = "preview.example.test"
  image                 = "canary:test"
  api_key_secret_name   = "api-key"
  lock_bucket_name      = "test-locks"
  otlp_metrics_endpoint = "https://metrics.example.test"
  vpc_connector         = null
}

run "disabled_by_default" {
  command = plan
  assert {
    condition = (
      length(google_secret_manager_secret_iam_member.heartbeat_accessor) == 0 &&
      length(google_cloud_run_v2_job.lifecycle.template[0].template[0].volumes) == 0 &&
      !contains([for e in google_cloud_run_v2_job.lifecycle.template[0].template[0].containers[0].env : e.name], "BETTER_STACK_HEARTBEAT_FILE")
    )
    error_message = "A job without an explicit version must have no heartbeat access, volume or configuration."
  }
}

run "east_only" {
  command = plan
  variables {
    lifecycle_heartbeat_version = "2"
  }
  assert {
    condition = (
      one(google_secret_manager_secret_iam_member.heartbeat_accessor).secret_id == "canary-lifecycle-heartbeat-production-us-east4" &&
      one(google_cloud_run_v2_job.lifecycle.template[0].template[0].volumes).secret[0].secret == "canary-lifecycle-heartbeat-production-us-east4" &&
      one(google_cloud_run_v2_job.lifecycle.template[0].template[0].volumes).secret[0].items[0].version == "2" &&
      one(google_cloud_run_v2_job.lifecycle.template[0].template[0].containers[0].volume_mounts).mount_path == "/var/run/secrets/canary-heartbeat" &&
      one([for e in google_cloud_run_v2_job.lifecycle.template[0].template[0].containers[0].env : e.value if e.name == "BETTER_STACK_HEARTBEAT_FILE"]) == "/var/run/secrets/canary-heartbeat/url"
    )
    error_message = "East must mount the pinned version of its own secret and pass only the file path."
  }
}

run "west_only" {
  command = plan
  variables {
    job_region                  = "us-west2"
    target_region               = "us-west2"
    target_name                 = "production-us-west2"
    lifecycle_heartbeat_version = "1"
  }
  assert {
    condition     = one(google_secret_manager_secret_iam_member.heartbeat_accessor).secret_id == "canary-lifecycle-heartbeat-production-us-west2"
    error_message = "West must receive only its own heartbeat secret."
  }
}

run "reject_other_scenario" {
  command = plan
  variables {
    scenario                    = "snapshot"
    lifecycle_heartbeat_version = "1"
  }
  expect_failures = [google_secret_manager_secret_iam_member.heartbeat_accessor]
}

run "reject_mismatched_region" {
  command = plan
  variables {
    target_name                 = "production-us-west2"
    lifecycle_heartbeat_version = "1"
  }
  expect_failures = [google_secret_manager_secret_iam_member.heartbeat_accessor]
}
