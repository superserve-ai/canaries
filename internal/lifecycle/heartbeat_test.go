package lifecycle

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"

	"github.com/superserve-ai/canaries/internal/canaryapi"
	"github.com/superserve-ai/canaries/internal/config"
	"github.com/superserve-ai/canaries/internal/lock"
	"github.com/superserve-ai/canaries/internal/metrics"
)

const testHeartbeat = "https://incidents.betterstack.com/api/v1/heartbeat/fixture-token"

func TestLifecycleHeartbeat(t *testing.T) {
	for _, tc := range []struct {
		name      string
		wantCalls int
		wantErr   bool
	}{
		{"success", 1, false},
		{"delivery failure", 1, false},
		{"missing secret", 0, false},
		{"overlap", 0, false},
		{"resume failure", 0, true},
		{"cleanup failure", 0, true},
		{"cancelled during cleanup", 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			var logs bytes.Buffer
			orig := log.Logger
			log.Logger = zerolog.New(&logs)
			t.Cleanup(func() { log.Logger = orig })
			sb := canaryapi.Sandbox{ID: "sb-1", Status: "active", AccessToken: "test"}
			var preview string
			deleted := false
			client := &fakeClient{
				createSandboxFn: func(context.Context, canaryapi.CreateSandboxRequest) (canaryapi.Sandbox, error) {
					return sb, nil
				},
				getSandboxFn:   func(context.Context, string) (canaryapi.Sandbox, error) { return sb, nil },
				pauseSandboxFn: func(context.Context, string) error { sb.Status = "paused"; return nil },
				resumeSandboxFn: func(context.Context, string) (canaryapi.ResumeResponse, error) {
					if tc.name == "resume failure" {
						return canaryapi.ResumeResponse{}, errors.New("resume failed")
					}
					sb.Status = "active"
					return canaryapi.ResumeResponse{ID: sb.ID, Status: sb.Status, AccessToken: "new"}, nil
				},
				execFn: func(context.Context, string, string, canaryapi.ExecRequest) (canaryapi.ExecResult, error) {
					return canaryapi.ExecResult{}, nil
				},
				writeFileFn: func(_ context.Context, _, _, path string, body []byte) error {
					if strings.HasSuffix(path, "/index.html") {
						preview = string(body)
					}
					return nil
				},
				previewURLFn: func(string, int) string { return "https://preview.example.test" },
				deleteSandboxFn: func(context.Context, string) error {
					if tc.name == "cleanup failure" {
						return errors.New("delete failed")
					}
					if tc.name == "cancelled during cleanup" {
						cancel()
					}
					deleted = true
					return nil
				},
			}
			calls := 0
			path := filepath.Join(t.TempDir(), "url")
			if tc.name != "missing secret" {
				if err := os.WriteFile(path, []byte(testHeartbeat+"\n"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			r := Runner{
				Config: config.Config{
					Mode: config.ModeLifecycle, LifecycleHeartbeatFile: path,
					RunTimeout: time.Minute, CommandTimeout: time.Second, DeleteTimeout: time.Second,
					PollInterval: time.Millisecond, PreviewTimeout: time.Second, PreviewPort: 18080,
				},
				Client: client, Locker: lock.NoopLock{}, Metrics: metrics.NoopProvider{}, Clock: time.Now,
				HTTP: &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
					if req.URL.Host == "preview.example.test" {
						return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(preview))}, nil
					}
					calls++
					if !deleted || req.Method != http.MethodGet || req.URL.String() != testHeartbeat || req.Body != nil {
						t.Fatal("expected an empty heartbeat GET after deletion")
					}
					if until, ok := req.Context().Deadline(); !ok || time.Until(until) > 3*time.Second {
						t.Fatal("expected a bounded heartbeat deadline")
					}
					if tc.name == "delivery failure" {
						return nil, errors.New(testHeartbeat)
					}
					return &http.Response{StatusCode: 204, Body: http.NoBody}, nil
				})},
			}
			if tc.name == "overlap" {
				r.Locker = alreadyRunningLock{}
			}
			if err := r.Run(ctx); (err != nil) != tc.wantErr || calls != tc.wantCalls {
				t.Fatalf("run error = %v, heartbeat calls = %d", err, calls)
			}
			if strings.Contains(logs.String(), "fixture-token") || strings.Contains(logs.String(), "lifecycle heartbeat failed") != (tc.name == "delivery failure" || tc.name == "missing secret") {
				t.Fatal("heartbeat delivery logs must report errors without disclosing the endpoint")
			}
		})
	}
}

func TestHeartbeatRejectsRedirectAndMalformedEndpoints(t *testing.T) {
	calls := 0
	transport := roundTripFunc(func(req *http.Request) (*http.Response, error) {
		calls++
		return &http.Response{
			StatusCode: http.StatusFound,
			Header:     http.Header{"Location": {"https://other.example.test/"}},
			Body:       io.NopCloser(strings.NewReader(testHeartbeat)),
		}, nil
	})
	for _, endpoint := range []string{testHeartbeat, testHeartbeat + "/fail", testHeartbeat + "?extra=x",
		strings.Replace(testHeartbeat, "https:", "http:", 1), strings.Replace(testHeartbeat, "incidents.", "other.", 1)} {
		if err := requestHeartbeat(t.Context(), transport, endpoint); err == nil || strings.Contains(err.Error(), "fixture-token") {
			t.Fatal("expected a redacted delivery error")
		}
	}
	if calls != 1 {
		t.Fatalf("expected only the initial request, got %d", calls)
	}
}
