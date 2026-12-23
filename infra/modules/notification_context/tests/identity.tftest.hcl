variables {
  environment   = "production"
  api_base_url  = "https://api.superserve.ai"
  job_region    = "us-west2"
  workload_kind = "synthetic"
}

run "east_from_west" {
  command = plan
  assert {
    condition = (
      output.prefix == "[Production East | target unknown | job GCP us-west2 | synthetic]" &&
      output.labels.realm == "east" && output.labels.execution_region == "us-west2" &&
      output.labels.workload_cloud == "unknown" && output.labels.workload_region == "unknown"
    )
    error_message = "Do not infer sandbox placement or API realm from the execution region."
  }
}

run "west" {
  command = plan
  variables {
    api_base_url  = "https://api-usw.superserve.ai/"
    workload_kind = "load"
  }
  assert {
    condition     = output.prefix == "[Production West | target unknown | job GCP us-west2 | load]" && output.labels.realm == "west" && output.labels.workload_kind == "load"
    error_message = "West must retain the load source."
  }
}

run "staging" {
  command = plan
  variables {
    environment  = "staging"
    api_base_url = "https://api-staging.superserve.ai"
    job_region   = "us-central1"
  }
  assert {
    condition     = output.prefix == "[Staging | target unknown | job GCP us-central1 | synthetic]" && output.labels.realm == "unknown"
    error_message = "Staging must not inherit a production realm."
  }
}

run "unknown_api" {
  command = plan
  variables {
    api_base_url = "https://api.superserve.ai.example.invalid"
    job_region   = ""
  }
  assert {
    condition     = output.prefix == "[Production realm unknown | target unknown | job GCP unknown | synthetic]" && output.labels.realm == "unknown"
    error_message = "Unrecognized endpoints and absent location must remain unknown."
  }
}
