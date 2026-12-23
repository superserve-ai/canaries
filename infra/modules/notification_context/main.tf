# API endpoints identify a realm, never the workload placement. A Cloud Run
# job can create sandboxes in another region or provider, or fail before create.
variable "environment" { type = string }
variable "api_base_url" { type = string }
variable "job_region" { type = string }
variable "workload_kind" { type = string }

locals {
  endpoint = trimsuffix(var.api_base_url, "/")
  realm = var.environment == "production" ? lookup({
    "https://api.superserve.ai"     = "east"
    "https://api-usw.superserve.ai" = "west"
    "https://usw-api.superserve.ai" = "west"
  }, local.endpoint, "unknown") : "unknown"
  deployment = var.environment == "staging" ? "Staging" : (
    var.environment == "production" ? "Production ${local.realm == "unknown" ? "realm unknown" : title(local.realm)}" : "Unknown"
  )
  job_region = var.job_region == "" ? "unknown" : var.job_region
}

output "prefix" {
  value = "[${local.deployment} | target unknown | job GCP ${local.job_region} | ${var.workload_kind}]"
}

output "labels" {
  value = {
    environment      = var.environment
    realm            = local.realm
    workload_cloud   = "unknown"
    workload_region  = "unknown"
    workload_kind    = var.workload_kind
    execution_cloud  = "gcp"
    execution_region = local.job_region
  }
}
