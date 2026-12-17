package canaryapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func TestGetSandboxNotFoundIncludesMethodAndPath(t *testing.T) {
	t.Parallel()

	httpClient := &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		if req.Method != http.MethodGet {
			return nil, fmt.Errorf("unexpected method %s", req.Method)
		}
		if req.URL.Path != "/sandboxes/abc" {
			return nil, fmt.Errorf("unexpected path %s", req.URL.Path)
		}
		return &http.Response{
			StatusCode: http.StatusNotFound,
			Body:       io.NopCloser(strings.NewReader("missing")),
			Header:     make(http.Header),
			Request:    req,
		}, nil
	})}
	client := NewClient(httpClient, "https://api.example", "api-key", "preview.example")

	_, err := client.GetSandbox(context.Background(), "abc")
	if err == nil {
		t.Fatal("expected error")
	}
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
	if got := err.Error(); !strings.Contains(got, "GET /sandboxes/abc") {
		t.Fatalf("expected method and path in error, got %q", got)
	}
}

func TestUnexpectedStatusIncludesMethodAndPath(t *testing.T) {
	t.Parallel()

	httpClient := &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		if req.Method != http.MethodPost {
			return nil, fmt.Errorf("unexpected method %s", req.Method)
		}
		if req.URL.Path != "/sandboxes" {
			return nil, fmt.Errorf("unexpected path %s", req.URL.Path)
		}
		return &http.Response{
			StatusCode: http.StatusInternalServerError,
			Body:       io.NopCloser(strings.NewReader("boom")),
			Header:     make(http.Header),
			Request:    req,
		}, nil
	})}
	client := NewClient(httpClient, "https://api.example", "api-key", "preview.example")

	_, err := client.CreateSandbox(context.Background(), CreateSandboxRequest{Name: "test"})
	if err == nil {
		t.Fatal("expected error")
	}
	if got := err.Error(); !strings.Contains(got, "POST /sandboxes") {
		t.Fatalf("expected method and path in error, got %q", got)
	}
	if !strings.Contains(err.Error(), "unexpected status 500") {
		t.Fatalf("expected status in error, got %q", err.Error())
	}
}

func TestWriteFileUsesSandboxTokenAndPathQuery(t *testing.T) {
	t.Parallel()

	httpClient := &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		if req.URL.Scheme != "https" || req.URL.Host != "preview.example" {
			return nil, fmt.Errorf("unexpected URL %s", req.URL)
		}
		if req.Method != http.MethodPost {
			return nil, fmt.Errorf("unexpected method %s", req.Method)
		}
		if req.URL.Path != "/files" {
			return nil, fmt.Errorf("unexpected path %s", req.URL.Path)
		}
		if got := req.URL.Query().Get("path"); got != "/tmp/verification-utilities/verify_disk.sh" {
			return nil, fmt.Errorf("unexpected query path %q", got)
		}
		if got := req.Header.Get("X-Access-Token"); got != "sandbox-token" {
			return nil, fmt.Errorf("unexpected access token %q", got)
		}
		if got := req.Header.Get("X-Superserve-Sandbox-Id"); got != "sb-123" {
			return nil, fmt.Errorf("unexpected sandbox id %q", got)
		}
		if got := req.Header.Get("Content-Type"); got != "application/octet-stream" {
			return nil, fmt.Errorf("unexpected content type %q", got)
		}
		body, err := io.ReadAll(req.Body)
		if err != nil {
			return nil, err
		}
		if string(body) != "echo hi" {
			return nil, fmt.Errorf("unexpected body %q", string(body))
		}
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(strings.NewReader(`{"path":"/tmp/verification-utilities/verify_disk.sh"}`)),
			Header:     make(http.Header),
			Request:    req,
		}, nil
	})}
	client := NewClient(httpClient, "https://api.example", "api-key", "preview.example")

	if err := client.WriteFile(context.Background(), "sb-123", "sandbox-token", "/tmp/verification-utilities/verify_disk.sh", []byte("echo hi")); err != nil {
		t.Fatalf("WriteFile returned %v", err)
	}
}

func TestPublishPreviewPortUsesPreviewPortEndpoint(t *testing.T) {
	t.Parallel()

	httpClient := &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		if req.Method != http.MethodPost {
			return nil, fmt.Errorf("unexpected method %s", req.Method)
		}
		if req.URL.Path != "/sandboxes/sb-123/preview-ports" {
			return nil, fmt.Errorf("unexpected path %s", req.URL.Path)
		}
		if got := req.Header.Get("X-API-Key"); got != "api-key" {
			return nil, fmt.Errorf("unexpected api key %q", got)
		}
		if got := req.Header.Get("Content-Type"); got != "application/json" {
			return nil, fmt.Errorf("unexpected content type %q", got)
		}
		body, err := io.ReadAll(req.Body)
		if err != nil {
			return nil, err
		}
		if string(body) != `{"port":18080,"access":"public"}` {
			return nil, fmt.Errorf("unexpected body %q", string(body))
		}
		return &http.Response{
			StatusCode: http.StatusCreated,
			Body:       io.NopCloser(strings.NewReader(`{"ok":true}`)),
			Header:     make(http.Header),
			Request:    req,
		}, nil
	})}
	client := NewClient(httpClient, "https://api.example", "api-key", "preview.example")

	if err := client.PublishPreviewPort(context.Background(), "sb-123", PublishPreviewPortRequest{Port: 18080, Access: "public"}); err != nil {
		t.Fatalf("PublishPreviewPort returned %v", err)
	}
}

func TestPublishPreviewPortRejectsUnexpectedStatus(t *testing.T) {
	t.Parallel()

	httpClient := &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusInternalServerError,
			Body:       io.NopCloser(strings.NewReader("boom")),
			Header:     make(http.Header),
			Request:    req,
		}, nil
	})}
	client := NewClient(httpClient, "https://api.example", "api-key", "preview.example")

	err := client.PublishPreviewPort(context.Background(), "sb-123", PublishPreviewPortRequest{Port: 18080, Access: "public"})
	if err == nil {
		t.Fatal("expected error")
	}
	if got := err.Error(); !strings.Contains(got, "unexpected status 500") {
		t.Fatalf("unexpected error %q", got)
	}
}

func TestCreateTemplateAcceptsQueuedBuild(t *testing.T) {
	t.Parallel()

	httpClient := &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		if req.Method != http.MethodPost || req.URL.Path != "/templates" {
			return nil, fmt.Errorf("unexpected request %s %s", req.Method, req.URL.Path)
		}
		return &http.Response{
			StatusCode: http.StatusAccepted,
			Body:       io.NopCloser(strings.NewReader(`{"id":"tpl-1","name":"api-canary-template-x","status":"building","build_id":"b-1","created_at":"2026-10-06T20:00:00Z"}`)),
			Header:     make(http.Header),
			Request:    req,
		}, nil
	})}
	client := NewClient(httpClient, "https://api.example", "api-key", "preview.example")

	tpl, err := client.CreateTemplate(context.Background(), CreateTemplateRequest{Name: "api-canary-template-x"})
	if err != nil {
		t.Fatal(err)
	}
	if tpl.ID != "tpl-1" || tpl.BuildID != "b-1" || tpl.CreatedAt.IsZero() {
		t.Fatalf("unexpected template %+v", tpl)
	}
}

func TestDeleteSnapshotAcceptsDeferredDelete(t *testing.T) {
	t.Parallel()

	httpClient := &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		if req.Method != http.MethodDelete || req.URL.Path != "/snapshots/snap-1" {
			return nil, fmt.Errorf("unexpected request %s %s", req.Method, req.URL.Path)
		}
		return &http.Response{
			StatusCode: http.StatusAccepted,
			Body:       io.NopCloser(strings.NewReader(`{"status":"deleting"}`)),
			Header:     http.Header{"Retry-After": []string{"30"}},
			Request:    req,
		}, nil
	})}
	client := NewClient(httpClient, "https://api.example", "api-key", "preview.example")

	if err := client.DeleteSnapshot(context.Background(), "snap-1"); err != nil {
		t.Fatalf("a deferred delete is a success, got %v", err)
	}
}

func TestDataPlaneRequestsSendLatestRoutingHint(t *testing.T) {
	t.Parallel()

	var execHints []string
	httpClient := &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		status, body := http.StatusOK, `{}`
		switch req.URL.Host + req.URL.Path {
		case "api.example/sandboxes":
			status, body = http.StatusCreated, `{"id":"sb-123","access_token":"t","routing_hint":"hint-create"}`
		case "api.example/sandboxes/sb-123/resume":
			body = `{"id":"sb-123","access_token":"t","routing_hint":"hint-resume"}`
		case "preview.example/exec":
			execHints = append(execHints, req.Header.Get("X-Superserve-Routing-Hint"))
			body = `{"exit_code":0}`
		case "api.example/sandboxes/sb-123":
			return &http.Response{StatusCode: http.StatusNoContent, Body: io.NopCloser(strings.NewReader("")), Header: make(http.Header), Request: req}, nil
		}
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header), Request: req}, nil
	})}
	client := NewClient(httpClient, "https://api.example", "api-key", "preview.example")
	ctx := context.Background()
	exec := func() {
		t.Helper()
		if _, err := client.Exec(ctx, "sb-123", "t", ExecRequest{Command: "true"}); err != nil {
			t.Fatalf("Exec returned %v", err)
		}
	}

	if _, err := client.CreateSandbox(ctx, CreateSandboxRequest{Name: "example"}); err != nil {
		t.Fatalf("CreateSandbox returned %v", err)
	}
	exec()
	if _, err := client.ResumeSandbox(ctx, "sb-123"); err != nil {
		t.Fatalf("ResumeSandbox returned %v", err)
	}
	exec()
	if err := client.DeleteSandbox(ctx, "sb-123"); err != nil {
		t.Fatalf("DeleteSandbox returned %v", err)
	}
	exec()
	if want := []string{"hint-create", "hint-resume", ""}; strings.Join(execHints, ",") != strings.Join(want, ",") {
		t.Fatalf("exec routing hints = %q, want %q", execHints, want)
	}
}

func TestAWSCreatePlacementAndReturnedEndpoint(t *testing.T) {
	for _, endpoint := range []string{"https://multihost.aws.superserve.ai", "https://foreign.example", "http://multihost.aws.superserve.ai", "https://multihost.aws.superserve.ai?secret=bad", "https://user:pass@multihost.aws.superserve.ai", ""} {
		t.Run(endpoint, func(t *testing.T) {
			execCalls := 0
			h := &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
				body := ""
				status := http.StatusOK
				if req.URL.Path == "/sandboxes" {
					status = http.StatusCreated
					var got CreateSandboxRequest
					if err := json.NewDecoder(req.Body).Decode(&got); err != nil {
						return nil, err
					}
					if got.Placement == nil || *got.Placement != (Placement{Cloud: "aws", Region: "us-east-1"}) {
						t.Fatalf("placement=%+v", got.Placement)
					}
					raw, _ := json.Marshal(Sandbox{ID: "new-id", Endpoint: endpoint, VCPUCount: 2, MemoryMib: 4096})
					body = string(raw)
				} else {
					execCalls++
					if req.URL.String() != "https://multihost.aws.superserve.ai/exec" || req.Header.Get("X-Access-Token") != "token" || req.Header.Get("X-API-Key") != "" {
						t.Fatal("wrong public credential route")
					}
					body = `{"stdout":"ok","exit_code":0}`
				}
				return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header), Request: req}, nil
			})}
			c := NewClient(h, "https://api.superserve.ai", "api-key", "multihost.aws.superserve.ai")
			sb, err := c.CreateSandbox(context.Background(), CreateSandboxRequest{Placement: &Placement{Cloud: "aws", Region: "us-east-1"}})
			if err != nil {
				t.Fatal(err)
			}
			if sb.VCPUCount != 2 || sb.MemoryMib != 4096 {
				t.Fatal("returned shape lost")
			}
			_, err = c.Exec(context.Background(), sb.ID, "token", ExecRequest{Command: "printf ok"})
			valid := endpoint == "https://multihost.aws.superserve.ai"
			if (err == nil) != valid || (execCalls == 1) != valid {
				t.Fatalf("err=%v calls=%d", err, execCalls)
			}
		})
	}
}

func TestAWSExecDoesNotForwardTokenOnRedirect(t *testing.T) {
	calls := 0
	h := &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		calls++
		return &http.Response{StatusCode: http.StatusTemporaryRedirect, Header: http.Header{"Location": []string{"https://foreign.example/exec"}}, Body: io.NopCloser(strings.NewReader("redirect")), Request: req}, nil
	})}
	c := NewClient(h, "https://api.superserve.ai", "api-key", "multihost.aws.superserve.ai")
	c.sandboxEndpoints.Store("new-id", "https://multihost.aws.superserve.ai")
	if _, err := c.Exec(context.Background(), "new-id", "token", ExecRequest{}); err == nil || calls != 1 {
		t.Fatalf("err=%v calls=%d", err, calls)
	}
}

func TestAWSExecAcceptsNormalizedConfiguredGateway(t *testing.T) {
	for _, domain := range []string{"MULTIHOST.AWS.SUPERSERVE.AI", "multihost.aws.superserve.ai."} {
		t.Run(domain, func(t *testing.T) {
			calls := 0
			h := &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
				calls++
				if req.URL.String() != "https://multihost.aws.superserve.ai/exec" {
					t.Fatalf("wrong URL %s", req.URL)
				}
				return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{"stdout":"ok","exit_code":0}`)), Request: req}, nil
			})}
			c := NewClient(h, "https://api.superserve.ai", "key", domain)
			c.sandboxEndpoints.Store("new-id", "https://multihost.aws.superserve.ai")
			if _, err := c.Exec(context.Background(), "new-id", "token", ExecRequest{}); err != nil || calls != 1 {
				t.Fatalf("err=%v calls=%d", err, calls)
			}
		})
	}
}
