package lifecycle

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"os"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"

	"github.com/superserve-ai/canaries/internal/canaryapi"
	"github.com/superserve-ai/canaries/internal/config"
)

// isPreviewConnect matches only the temporary preview_connect request: the
// churn port while it is published, sent with its current private token.
// preview_auth sends no token and preview_revoked runs after deletion.
func (f *soakFixture) isPreviewConnect(request *http.Request) bool {
	return strings.TrimSuffix(request.URL.Path, "/") == "/preview/18081" && f.published[18081] &&
		f.tokens[18081] != "" && request.Header.Get("X-Superserve-Preview-Token") == f.tokens[18081]
}

func connectionReset() error {
	return &net.OpError{Op: "read", Net: "tcp", Err: os.NewSyscallError("read", syscall.ECONNRESET)}
}

func captureSoakLogs(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	orig := log.Logger
	log.Logger = zerolog.New(&buf)
	t.Cleanup(func() { log.Logger = orig })
	return &buf
}

func TestSoakPreviewConnectRetriesOnceAfterConnectionReset(t *testing.T) {
	logs := captureSoakLogs(t)
	f := newSoakFixture(t)
	connects := 0
	f.previewHook = func(request *http.Request) (int, error) {
		if !f.isPreviewConnect(request) {
			return 0, nil
		}
		connects++
		if connects == 1 {
			return 0, connectionReset()
		}
		return 0, nil
	}
	if err := f.runner.Run(context.Background()); err != nil {
		t.Fatalf("one reset followed by a successful retry must pass: %v", err)
	}
	// Three cycles plus one retry; the retry is not counted as a new check.
	if connects != 4 {
		t.Fatalf("preview_connect requests = %d, want 4", connects)
	}
	f.wantSummary("passed · 3 check cycles", "🟢 Temporary preview connections: 3/3 succeeded (100.0%)")
	if got := f.steps.count("soak_preview_connect", "success"); got != 3 {
		t.Fatalf("preview_connect success metric = %d, want 3", got)
	}
	if got := f.steps.count("soak_preview_connect", "failure"); got != 0 {
		t.Fatalf("preview_connect failure metric = %d, want 0", got)
	}
	retryWaits := 0
	for _, wait := range f.waits {
		if wait == soakConnectionRetryDelay {
			retryWaits++
		}
	}
	if retryWaits != 1 || soakConnectionRetryDelay < 250*time.Millisecond || soakConnectionRetryDelay > 500*time.Millisecond {
		t.Fatalf("retry backoff waits = %d with delay %s, want one wait in [250ms, 500ms]", retryWaits, soakConnectionRetryDelay)
	}
	var retryLog map[string]any
	for _, line := range strings.Split(strings.TrimSpace(logs.String()), "\n") {
		var entry map[string]any
		if json.Unmarshal([]byte(line), &entry) == nil && entry["message"] == "soak connection error; retrying once" {
			if retryLog != nil {
				t.Fatalf("retry logged more than once:\n%s", logs.String())
			}
			retryLog = entry
		}
	}
	if retryLog == nil {
		t.Fatalf("retry was not logged:\n%s", logs.String())
	}
	if !strings.Contains(fmt.Sprint(retryLog["error"]), "connection reset by peer") || retryLog["region"] != "us-central1" ||
		retryLog["target"] != "staging-us-central1" || retryLog["sandbox_id"] != "sb-soak" || retryLog["port"] != float64(18081) {
		t.Fatalf("retry log lacks the original error or context: %v", retryLog)
	}
}

func TestSoakPreviewConnectFailsAfterTwoConnectionResets(t *testing.T) {
	f := newSoakFixture(t)
	connects := 0
	f.previewHook = func(request *http.Request) (int, error) {
		if !f.isPreviewConnect(request) {
			return 0, nil
		}
		connects++
		switch connects {
		case 1:
			return 0, fmt.Errorf("first: %w", connectionReset())
		case 2:
			return 0, fmt.Errorf("second: %w", connectionReset())
		}
		return 0, nil
	}
	err := f.runner.Run(context.Background())
	if err == nil {
		t.Fatal("a reset on the retry must fail the run")
	}
	// The failing cycle makes exactly two requests; there is no third attempt.
	if connects != 4 {
		t.Fatalf("preview_connect requests = %d, want 2 for the failing check plus 2 later cycles", connects)
	}
	for _, part := range []string{"preview_connect failed after one retry", "first attempt:", "first: read tcp", "retry:", "second: read tcp", "connection reset by peer"} {
		if !strings.Contains(err.Error(), part) {
			t.Errorf("run error missing %q: %v", part, err)
		}
	}
	if !errors.Is(err, syscall.ECONNRESET) {
		t.Errorf("run error no longer wraps the connection reset: %v", err)
	}
	f.wantSummary("failed · 3 check cycles", "🟠 Temporary preview connections: 2/3 succeeded (66.7%)", "Failed step: `soak_preview_connect`")
	if got := f.steps.count("soak_preview_connect", "failure"); got != 1 {
		t.Fatalf("preview_connect failure metric = %d, want 1", got)
	}
}

func TestSoakPreviewConnectDoesNotRetryHTTPStatusFailures(t *testing.T) {
	for _, status := range []int{http.StatusBadGateway, http.StatusForbidden} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			f := newSoakFixture(t)
			connects := 0
			f.previewHook = func(request *http.Request) (int, error) {
				if !f.isPreviewConnect(request) {
					return 0, nil
				}
				connects++
				if connects == 1 {
					return status, nil
				}
				return 0, nil
			}
			err := f.runner.Run(context.Background())
			if err == nil {
				t.Fatalf("HTTP %d must fail the run", status)
			}
			if connects != 3 {
				t.Fatalf("preview_connect requests = %d, want 3 (one per cycle, no retry)", connects)
			}
			want := fmt.Sprintf("preview returned HTTP %d, expected 200", status)
			if err.Error() != want {
				t.Fatalf("run error = %q, want %q", err, want)
			}
			for _, wait := range f.waits {
				if wait == soakConnectionRetryDelay {
					t.Fatalf("status failure waited for a retry: %v", f.waits)
				}
			}
			f.wantSummary("Temporary preview connections: 2/3 succeeded (66.7%)", "Failed step: `soak_preview_connect`")
		})
	}
}

type soakTimeoutError struct{}

func (soakTimeoutError) Error() string   { return "i/o timeout" }
func (soakTimeoutError) Timeout() bool   { return true }
func (soakTimeoutError) Temporary() bool { return true }

func TestIsSoakConnectionError(t *testing.T) {
	transport := func(err error) error {
		return &url.Error{Op: "Get", URL: "https://preview.example/", Err: err}
	}
	cases := []struct {
		name string
		err  error
		want bool
	}{
		{"connection reset", transport(connectionReset()), true},
		{"connection reset text", transport(errors.New("read tcp 10.0.0.1:1->34.8.17.193:443: read: connection reset by peer")), true},
		{"eof", transport(io.EOF), true},
		{"unexpected eof", transport(io.ErrUnexpectedEOF), true},
		{"transport unexpected eof text", transport(errors.New("net/http: HTTP/1.x transport connection broken: unexpected EOF")), true},
		{"dial timeout", transport(&net.OpError{Op: "dial", Net: "tcp", Err: soakTimeoutError{}}), true},
		{"read timeout", transport(&net.OpError{Op: "read", Net: "tcp", Err: soakTimeoutError{}}), false},
		{"connection refused", transport(&net.OpError{Op: "dial", Net: "tcp", Err: os.NewSyscallError("connect", syscall.ECONNREFUSED)}), false},
		{"check deadline", transport(context.DeadlineExceeded), false},
		{"canceled", transport(context.Canceled), false},
		{"http status", errors.New("preview returned HTTP 502, expected 200"), false},
		{"content mismatch", errors.New("preview returned a different process identity or stale response"), false},
		{"truncated body", io.ErrUnexpectedEOF, false},
		{"bare reset outside transport", connectionReset(), false},
		{"api status 502", fmt.Errorf("wrapped: %w", &canaryapi.HTTPStatusError{Method: "GET", Path: "/sandboxes/sb", StatusCode: 502, Body: "connection reset by peer"}), false},
	}
	for _, tc := range cases {
		if got := isSoakConnectionError(tc.err); got != tc.want {
			t.Errorf("%s: isSoakConnectionError(%v) = %t, want %t", tc.name, tc.err, got, tc.want)
		}
	}
}

// TestSoakPreviewConnectRetriesRealConnectionFailures drives a real
// http.Client against a server that aborts the first connection, so the
// classifier is checked against errors the Go transport actually returns.
func TestSoakPreviewConnectRetriesRealConnectionFailures(t *testing.T) {
	identity := soakIdentity{InstanceID: "original-process", PID: 42, StartedAt: "startup-time"}
	for _, tc := range []struct {
		name  string
		abort func(*net.TCPConn)
	}{
		{"reset", func(conn *net.TCPConn) { _ = conn.SetLinger(0); _ = conn.Close() }},
		{"eof", func(conn *net.TCPConn) { _ = conn.Close() }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var requests atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
				if requests.Add(1) == 1 {
					conn, _, err := w.(http.Hijacker).Hijack()
					if err != nil {
						t.Error(err)
						return
					}
					tc.abort(conn.(*net.TCPConn))
					return
				}
				current := identity
				current.Challenge = request.URL.Query().Get("challenge")
				_ = json.NewEncoder(w).Encode(current)
			}))
			defer server.Close()
			client := &soakFakeClient{fakeClient: &fakeClient{}}
			client.previewURLFn = func(string, int) string { return server.URL }
			var waited time.Duration
			runner := Runner{
				Config: config.Config{PreviewTimeout: 5 * time.Second, Region: "us-east4", Target: "production-us-east4"},
				Client: client,
				HTTP:   server.Client(),
				Wait: func(ctx context.Context, delay time.Duration) error {
					waited += delay
					return ctx.Err()
				},
			}
			token := canaryapi.PreviewToken{Token: "private", Header: "X-Superserve-Preview-Token"}
			first := runner.checkSoakPreview(context.Background(), "sb", 18081, token, identity, http.StatusOK)
			if first == nil || !isSoakConnectionError(first) {
				t.Fatalf("aborted connection error %v not classified as connection-level", first)
			}
			requests.Store(0)
			if err := runner.checkSoakPreviewConnect(context.Background(), "preview_connect", "sb", 18081, token, identity); err != nil {
				t.Fatalf("retry after a real %s should pass: %v", tc.name, err)
			}
			if requests.Load() != 2 || waited != soakConnectionRetryDelay {
				t.Fatalf("requests = %d, waited = %s; want 2 requests and one retry delay", requests.Load(), waited)
			}
		})
	}
}

// failCycleStatus makes GetSandbox calls from the soak status check fail
// with the error that fail returns for the nth such call. Status checks are
// the only GetSandbox calls once the first cycle has activated the sandbox,
// so only calls in cycles 2 and 3 are counted.
func (f *soakFixture) failCycleStatus(fail func(call int) error) *int {
	calls := 0
	get := f.client.getSandboxFn
	f.client.getSandboxFn = func(ctx context.Context, id string) (canaryapi.Sandbox, error) {
		if f.activateCalls >= 1 {
			calls++
			if err := fail(calls); err != nil {
				return canaryapi.Sandbox{}, err
			}
		}
		return get(ctx, id)
	}
	return &calls
}

func apiReset(id string) error {
	return &url.Error{Op: "Get", URL: "https://api.superserve.ai/sandboxes/" + id, Err: connectionReset()}
}

func TestSoakStatusRetriesOnceAfterConnectionReset(t *testing.T) {
	logs := captureSoakLogs(t)
	f := newSoakFixture(t)
	calls := f.failCycleStatus(func(call int) error {
		if call == 1 {
			return apiReset("sb-soak")
		}
		return nil
	})
	if err := f.runner.Run(context.Background()); err != nil {
		t.Fatalf("one reset followed by a successful retry must pass: %v", err)
	}
	// Cycles 2 and 3 plus one retry.
	if *calls != 3 {
		t.Fatalf("status requests in cycles 2-3 = %d, want 3", *calls)
	}
	f.wantSummary("passed · 3 check cycles", "🟢 Status checks: 3/3 succeeded (100.0%)")
	if f.steps.count("soak_status", "success") != 3 || f.steps.count("soak_status", "failure") != 0 {
		t.Fatalf("status metrics = %v", f.steps.steps)
	}
	retries := 0
	for _, wait := range f.waits {
		if wait == soakConnectionRetryDelay {
			retries++
		}
	}
	if retries != 1 {
		t.Fatalf("retry waits = %d, want 1 (%v)", retries, f.waits)
	}
	var retryLog map[string]any
	for _, line := range strings.Split(strings.TrimSpace(logs.String()), "\n") {
		var entry map[string]any
		if json.Unmarshal([]byte(line), &entry) == nil && entry["message"] == "soak connection error; retrying once" {
			if retryLog != nil {
				t.Fatalf("retry logged more than once:\n%s", logs.String())
			}
			retryLog = entry
		}
	}
	if retryLog == nil || retryLog["operation"] != "status" || retryLog["region"] != "us-central1" || retryLog["sandbox_id"] != "sb-soak" ||
		!strings.Contains(fmt.Sprint(retryLog["error"]), "connection reset by peer") {
		t.Fatalf("status retry log lacks the original error or context: %v\n%s", retryLog, logs.String())
	}
	if _, ok := retryLog["port"]; ok {
		t.Fatalf("status retry log must not carry a preview port: %v", retryLog)
	}
}

func TestSoakStatusFailsAfterTwoConnectionResets(t *testing.T) {
	f := newSoakFixture(t)
	calls := f.failCycleStatus(func(call int) error {
		switch call {
		case 1:
			return fmt.Errorf("first: %w", apiReset("sb-soak"))
		case 2:
			return fmt.Errorf("second: %w", &url.Error{Op: "Get", URL: "https://api.superserve.ai/sandboxes/sb-soak", Err: io.ErrUnexpectedEOF})
		}
		return nil
	})
	err := f.runner.Run(context.Background())
	if err == nil {
		t.Fatal("a failure on the retry must fail the run")
	}
	// The failing check makes exactly two requests; cycle 3 makes one.
	if *calls != 3 {
		t.Fatalf("status requests in cycles 2-3 = %d, want 3", *calls)
	}
	for _, part := range []string{"status failed after one retry", "first attempt: first:", "connection reset by peer", "retry: second:", "unexpected EOF"} {
		if !strings.Contains(err.Error(), part) {
			t.Errorf("run error missing %q: %v", part, err)
		}
	}
	if !errors.Is(err, syscall.ECONNRESET) || !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Errorf("run error no longer wraps both causes: %v", err)
	}
	f.wantSummary("failed · 3 check cycles", "🟠 Status checks: 2/3 succeeded (66.7%)", "Failed step: `soak_status`")
	if got := f.steps.count("soak_status", "failure"); got != 1 {
		t.Fatalf("status failure metric = %d, want 1", got)
	}
}

func TestSoakStatusDoesNotRetryStatusOrBodyFailures(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
	}{
		{"503", &canaryapi.HTTPStatusError{Method: "GET", Path: "/sandboxes/sb-soak", StatusCode: 503, Body: "unavailable"}},
		{"404", &canaryapi.HTTPStatusError{Method: "GET", Path: "/sandboxes/sb-soak", StatusCode: 404, Body: "not found"}},
		{"truncated body", io.ErrUnexpectedEOF},
		{"body reset", connectionReset()},
		{"bad json", &json.SyntaxError{Offset: 1}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newSoakFixture(t)
			calls := f.failCycleStatus(func(call int) error {
				if call == 1 {
					return tc.err
				}
				return nil
			})
			err := f.runner.Run(context.Background())
			if !errors.Is(err, tc.err) {
				t.Fatalf("run error = %v, want the original %v", err, tc.err)
			}
			if *calls != 2 {
				t.Fatalf("status requests in cycles 2-3 = %d, want 2 (no retry)", *calls)
			}
			if strings.Contains(err.Error(), "after one retry") {
				t.Fatalf("status failure was retried: %v", err)
			}
			for _, wait := range f.waits {
				if wait == soakConnectionRetryDelay {
					t.Fatalf("status failure waited for a retry: %v", f.waits)
				}
			}
			f.wantSummary("Status checks: 2/3 succeeded (66.7%)", "Failed step: `soak_status`")
		})
	}
}

// TestSoakStatusRetriesRealConnectionReset drives the real API client against
// a server that resets the first connection, and checks that a reset while
// reading the response body is not retried.
func TestSoakStatusRetriesRealConnectionReset(t *testing.T) {
	var requests atomic.Int32
	var mode atomic.Value
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		n := requests.Add(1)
		switch {
		case mode.Load() == "reset-first" && n == 1:
			conn, _, err := w.(http.Hijacker).Hijack()
			if err != nil {
				t.Error(err)
				return
			}
			_ = conn.(*net.TCPConn).SetLinger(0)
			_ = conn.Close()
		case mode.Load() == "reset-body":
			conn, buf, err := w.(http.Hijacker).Hijack()
			if err != nil {
				t.Error(err)
				return
			}
			_, _ = buf.WriteString("HTTP/1.1 200 OK\r\nContent-Type: application/json\r\nContent-Length: 200\r\n\r\n{\"id\":\"sb\",")
			_ = buf.Flush()
			_ = conn.(*net.TCPConn).SetLinger(0)
			_ = conn.Close()
		default:
			_ = json.NewEncoder(w).Encode(canaryapi.Sandbox{ID: "sb", Status: "active"})
		}
	}))
	defer server.Close()
	var waited time.Duration
	runner := Runner{
		Config: config.Config{Region: "us-east4", Target: "production-us-east4"},
		Client: canaryapi.NewClient(server.Client(), server.URL, "key", "preview.example"),
		Wait: func(ctx context.Context, delay time.Duration) error {
			waited += delay
			return ctx.Err()
		},
	}

	mode.Store("reset-first")
	current, err := runner.checkSoakStatus(context.Background(), "sb")
	if err != nil || current.Status != "active" {
		t.Fatalf("retry after a real reset should pass: %+v, %v", current, err)
	}
	if requests.Load() != 2 || waited != soakConnectionRetryDelay {
		t.Fatalf("requests = %d, waited = %s; want 2 requests and one retry delay", requests.Load(), waited)
	}

	mode.Store("reset-body")
	requests.Store(0)
	waited = 0
	if _, err := runner.checkSoakStatus(context.Background(), "sb"); err == nil {
		t.Fatal("a reset while reading the status body must fail")
	} else if isSoakConnectionError(err) {
		t.Fatalf("body read error %v classified as connection-level", err)
	}
	if requests.Load() != 1 || waited != 0 {
		t.Fatalf("body error retried: requests = %d, waited = %s", requests.Load(), waited)
	}
}

// TestSoakPreviewConnectDoesNotRetryBodyReadReset checks that a reset after
// the preview response headers arrive is a body error and is not retried.
func TestSoakPreviewConnectDoesNotRetryBodyReadReset(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		requests.Add(1)
		conn, buf, err := w.(http.Hijacker).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		_, _ = buf.WriteString("HTTP/1.1 200 OK\r\nContent-Type: application/json\r\nContent-Length: 200\r\n\r\n{\"instance_id\":")
		_ = buf.Flush()
		_ = conn.(*net.TCPConn).SetLinger(0)
		_ = conn.Close()
	}))
	defer server.Close()
	client := &soakFakeClient{fakeClient: &fakeClient{}}
	client.previewURLFn = func(string, int) string { return server.URL }
	waited := time.Duration(0)
	runner := Runner{
		Config: config.Config{PreviewTimeout: 5 * time.Second},
		Client: client,
		HTTP:   server.Client(),
		Wait: func(ctx context.Context, delay time.Duration) error {
			waited += delay
			return ctx.Err()
		},
	}
	identity := soakIdentity{InstanceID: "original-process", PID: 42, StartedAt: "startup-time"}
	token := canaryapi.PreviewToken{Token: "private", Header: "X-Superserve-Preview-Token"}
	if err := runner.checkSoakPreviewConnect(context.Background(), "preview_connect", "sb", 18081, token, identity); err == nil {
		t.Fatal("a reset while reading the preview body must fail")
	}
	if requests.Load() != 1 || waited != 0 {
		t.Fatalf("body error retried: requests = %d, waited = %s", requests.Load(), waited)
	}
}

// TestIsSoakConnectionErrorMatchesProductionResets rebuilds the three logged
// production resets (East 12-05 soak_preview_connect, execution 6qsll; East
// 12-06 soak_status, execution cm947; East 12-07 soak_connect, execution
// cfqs5) as the Go transport returns them, checks
// the text matches the logs, and checks both are retried. The same reset
// without the *url.Error wrapper (a body read) must not retry.
func TestIsSoakConnectionErrorMatchesProductionResets(t *testing.T) {
	reset := func(local, remote string) *net.OpError {
		return &net.OpError{
			Op: "read", Net: "tcp",
			Source: net.TCPAddrFromAddrPort(netip.MustParseAddrPort(local)),
			Addr:   net.TCPAddrFromAddrPort(netip.MustParseAddrPort(remote)),
			Err:    os.NewSyscallError("read", syscall.ECONNRESET),
		}
	}
	for _, tc := range []struct {
		name   string
		err    error
		logged string
	}{
		{
			name: "12-05 preview_connect",
			err: &url.Error{Op: "Get", URL: "https://18081-a9d66d22-0a86-430b-8c5d-7059e4931fd9.sandbox.superserve.ai/?challenge=e232e2b7-e991-47d8-92f5-d8a91b3973b9",
				Err: reset("169.254.8.1:36004", "34.8.17.193:443")},
			logged: `Get "https://18081-a9d66d22-0a86-430b-8c5d-7059e4931fd9.sandbox.superserve.ai/?challenge=e232e2b7-e991-47d8-92f5-d8a91b3973b9": read tcp 169.254.8.1:36004->34.8.17.193:443: read: connection reset by peer`,
		},
		{
			name: "12-07 connect",
			err: &url.Error{Op: "Get", URL: "https://18080-581e3357-68cd-4e67-9dee-925d6424d712.sandbox.superserve.ai/?challenge=fba739b6-525c-4dfa-8f04-dc4f700ff4dc",
				Err: reset("169.254.8.1:60690", "34.8.17.193:443")},
			logged: `Get "https://18080-581e3357-68cd-4e67-9dee-925d6424d712.sandbox.superserve.ai/?challenge=fba739b6-525c-4dfa-8f04-dc4f700ff4dc": read tcp 169.254.8.1:60690->34.8.17.193:443: read: connection reset by peer`,
		},
		{
			name:   "12-06 status",
			err:    &url.Error{Op: "Get", URL: "https://api.superserve.ai/sandboxes/sb-soak", Err: reset("169.254.8.1:36606", "34.49.216.194:443")},
			logged: `Get "https://api.superserve.ai/sandboxes/sb-soak": read tcp 169.254.8.1:36606->34.49.216.194:443: read: connection reset by peer`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.err.Error() != tc.logged {
				t.Fatalf("error text = %q, want logged %q", tc.err.Error(), tc.logged)
			}
			if !isSoakConnectionError(tc.err) {
				t.Fatalf("production reset %q not retried", tc.logged)
			}
			var urlErr *url.Error
			errors.As(tc.err, &urlErr)
			if isSoakConnectionError(urlErr.Err) {
				t.Fatalf("bare body-read reset %q must not retry", urlErr.Err)
			}
		})
	}
}

// isOriginalConnect matches only the connect request: the original preview
// port sent with its private token.
func (f *soakFixture) isOriginalConnect(request *http.Request) bool {
	return strings.TrimSuffix(request.URL.Path, "/") == "/preview/18080" &&
		f.tokens[18080] != "" && request.Header.Get("X-Superserve-Preview-Token") == f.tokens[18080]
}

func TestSoakConnectRetriesOnceAfterConnectionReset(t *testing.T) {
	logs := captureSoakLogs(t)
	f := newSoakFixture(t)
	connects := 0
	f.previewHook = func(request *http.Request) (int, error) {
		if !f.isOriginalConnect(request) {
			return 0, nil
		}
		connects++
		if connects == 1 {
			return 0, connectionReset()
		}
		return 0, nil
	}
	if err := f.runner.Run(context.Background()); err != nil {
		t.Fatalf("one reset followed by a successful retry must pass: %v", err)
	}
	if connects != 4 {
		t.Fatalf("connect requests = %d, want 4 (3 cycles plus one retry)", connects)
	}
	f.wantSummary("passed · 3 check cycles", "🟢 Original preview connections: 3/3 succeeded (100.0%)")
	if f.steps.count("soak_connect", "success") != 3 || f.steps.count("soak_connect", "failure") != 0 {
		t.Fatalf("connect metrics = %v", f.steps.steps)
	}
	retries := 0
	for _, wait := range f.waits {
		if wait == soakConnectionRetryDelay {
			retries++
		}
	}
	if retries != 1 {
		t.Fatalf("retry waits = %d, want 1 (%v)", retries, f.waits)
	}
	var retryLog map[string]any
	for _, line := range strings.Split(strings.TrimSpace(logs.String()), "\n") {
		var entry map[string]any
		if json.Unmarshal([]byte(line), &entry) == nil && entry["message"] == "soak connection error; retrying once" {
			if retryLog != nil {
				t.Fatalf("retry logged more than once:\n%s", logs.String())
			}
			retryLog = entry
		}
	}
	if retryLog == nil || retryLog["operation"] != "connect" || retryLog["region"] != "us-central1" || retryLog["sandbox_id"] != "sb-soak" ||
		retryLog["port"] != float64(18080) || !strings.Contains(fmt.Sprint(retryLog["error"]), "connection reset by peer") {
		t.Fatalf("connect retry log lacks the original error or context: %v\n%s", retryLog, logs.String())
	}
}

func TestSoakConnectFailsAfterTwoConnectionResets(t *testing.T) {
	f := newSoakFixture(t)
	connects := 0
	f.previewHook = func(request *http.Request) (int, error) {
		if !f.isOriginalConnect(request) {
			return 0, nil
		}
		connects++
		switch connects {
		case 1:
			return 0, fmt.Errorf("first: %w", connectionReset())
		case 2:
			return 0, fmt.Errorf("second: %w", connectionReset())
		}
		return 0, nil
	}
	err := f.runner.Run(context.Background())
	if err == nil {
		t.Fatal("a reset on the retry must fail the run")
	}
	if connects != 4 {
		t.Fatalf("connect requests = %d, want 2 for the failing check plus 2 later cycles", connects)
	}
	for _, part := range []string{"connect failed after one retry", "first attempt:", "first: read tcp", "retry:", "second: read tcp"} {
		if !strings.Contains(err.Error(), part) {
			t.Errorf("run error missing %q: %v", part, err)
		}
	}
	if !errors.Is(err, syscall.ECONNRESET) {
		t.Errorf("run error no longer wraps the connection reset: %v", err)
	}
	f.wantSummary("failed · 3 check cycles", "🟠 Original preview connections: 2/3 succeeded (66.7%)", "Failed step: `soak_connect`")
	if got := f.steps.count("soak_connect", "failure"); got != 1 {
		t.Fatalf("connect failure metric = %d, want 1", got)
	}
}

func TestSoakConnectDoesNotRetryHTTPStatusFailures(t *testing.T) {
	for _, status := range []int{http.StatusServiceUnavailable, http.StatusNotFound} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			f := newSoakFixture(t)
			connects := 0
			f.previewHook = func(request *http.Request) (int, error) {
				if !f.isOriginalConnect(request) {
					return 0, nil
				}
				connects++
				if connects == 1 {
					return status, nil
				}
				return 0, nil
			}
			err := f.runner.Run(context.Background())
			want := fmt.Sprintf("preview returned HTTP %d, expected 200", status)
			if err == nil || err.Error() != want {
				t.Fatalf("run error = %v, want %q", err, want)
			}
			if connects != 3 {
				t.Fatalf("connect requests = %d, want 3 (one per cycle, no retry)", connects)
			}
			for _, wait := range f.waits {
				if wait == soakConnectionRetryDelay {
					t.Fatalf("status failure waited for a retry: %v", f.waits)
				}
			}
			f.wantSummary("Original preview connections: 2/3 succeeded (66.7%)", "Failed step: `soak_connect`")
		})
	}
}
