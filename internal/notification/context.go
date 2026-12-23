// Package notification formats a bounded identity for operator summaries.
package notification

import (
	"fmt"
	"os"
	"strings"

	"github.com/superserve-ai/canaries/internal/canaryapi"
)

type Identity struct {
	Prefix         string
	WorkloadCloud  string
	WorkloadRegion string
}

// ForRun keeps the tested API realm, reported placement, and job location
// separate. Keep the endpoint list in sync with infra/modules/notification_context.
func ForRun(environment, api, kind string, p canaryapi.Placement) Identity {
	deployment := "Unknown"
	target := "unknown"
	api = strings.TrimSuffix(api, "/")
	switch environment {
	case "staging":
		deployment = "Staging"
		if api == "https://api-staging.superserve.ai" && p.Cloud == "gcp" && p.Region == "us-central1" {
			target = "GCP us-central1"
		}
	case "production":
		deployment = "Production realm unknown"
		switch api {
		case "https://api-usw.superserve.ai", "https://usw-api.superserve.ai":
			deployment = "Production West"
			if p.Cloud == "gcp" && p.Region == "us-west2" {
				target = "GCP us-west2"
			}
		case "https://api.superserve.ai":
			deployment = "Production East"
			switch p {
			case canaryapi.Placement{Cloud: "gcp", Region: "us-east4"}:
				target = "GCP us-east4"
			case canaryapi.Placement{Cloud: "aws", Region: "us-east-1"}:
				target = "AWS Virginia us-east-1"
			case canaryapi.Placement{Cloud: "aws", Region: "us-east-2"}:
				target = "AWS Ohio us-east-2"
			}
		}
	}
	if target == "unknown" {
		p = canaryapi.Placement{Cloud: "unknown", Region: "unknown"}
	}
	job := "unknown"
	if os.Getenv("CLOUD_RUN_JOB") != "" {
		job = "GCP unknown"
		switch region := os.Getenv("CANARY_JOB_REGION"); region {
		case "us-central1", "us-east4", "us-west2":
			job = "GCP " + region
		}
	}
	return Identity{
		Prefix:         fmt.Sprintf("[%s | target %s | job %s | %s]", deployment, target, job, kind),
		WorkloadCloud:  p.Cloud,
		WorkloadRegion: p.Region,
	}
}
