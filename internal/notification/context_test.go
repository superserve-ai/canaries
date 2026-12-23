package notification

import (
	"strings"
	"testing"

	"github.com/superserve-ai/canaries/internal/canaryapi"
)

func TestRunIdentities(t *testing.T) {
	t.Setenv("CLOUD_RUN_JOB", "test")
	t.Setenv("CANARY_JOB_REGION", "us-east4")
	const east = "https://api.superserve.ai"
	const west = "https://api-usw.superserve.ai"
	for _, tc := range []struct {
		env, endpoint, cloud, region, want string
	}{
		{"staging", "https://api-staging.superserve.ai", "gcp", "us-central1", "Staging | target GCP us-central1"},
		{"production", west, "gcp", "us-west2", "Production West | target GCP us-west2"},
		{"production", east, "gcp", "us-east4", "Production East | target GCP us-east4"},
		{"production", east + "/", "aws", "us-east-1", "Production East | target AWS Virginia us-east-1"},
		{"production", east, "aws", "us-east-2", "Production East | target AWS Ohio us-east-2"},
		{"production", east, "", "", "Production East | target unknown"},
		{"production", west, "aws", "us-east-2", "Production West | target unknown"},
		{"production", east, "aws", "untrusted", "Production East | target unknown"},
		{"production", west + ".example.invalid", "gcp", "us-west2", "Production realm unknown | target unknown"},
	} {
		id := ForRun(tc.env, tc.endpoint, "synthetic", canaryapi.Placement{Cloud: tc.cloud, Region: tc.region})
		if id.Prefix != "["+tc.want+" | job GCP us-east4 | synthetic]" {
			t.Errorf("%+v: unexpected identity %+v", tc, id)
		}
		if strings.HasSuffix(tc.want, "unknown") {
			if id.WorkloadCloud != "unknown" || id.WorkloadRegion != "unknown" {
				t.Errorf("unsafe placement %+v", id)
			}
		} else if id.WorkloadCloud != tc.cloud || id.WorkloadRegion != tc.region {
			t.Errorf("lost placement %+v", id)
		}
	}
	t.Setenv("CLOUD_RUN_JOB", "")
	if got := ForRun("production", east, "load", canaryapi.Placement{}); got.Prefix != "[Production East | target unknown | job unknown | load]" {
		t.Fatalf("non-Cloud Run execution: %+v", got)
	}
}
