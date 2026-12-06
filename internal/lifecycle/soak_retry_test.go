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
		if wait == soakPreviewConnectRetryDelay {
			retryWaits++
		}
	}
	if retryWaits != 1 || soakPreviewConnectRetryDelay < 250*time.Millisecond || soakPreviewConnectRetryDelay > 500*time.Millisecond {
		t.Fatalf("retry backoff waits = %d with delay %s, want one wait in [250ms, 500ms]", retryWaits, soakPreviewConnectRetryDelay)
	}
	var retryLog map[string]any
	for _, line := range strings.Split(strings.TrimSpace(logs.String()), "\n") {
		var entry map[string]any
		if json.Unmarshal([]byte(line), &entry) == nil && entry["message"] == "soak preview connection error; retrying once" {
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
	for _, part := range []string{"preview connection failed after one retry", "first attempt:", "first: read tcp", "retry:", "second: read tcp", "connection reset by peer"} {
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
				if wait == soakPreviewConnectRetryDelay {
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
		return soakPreviewTransportError{err: &urlError{err}}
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
	}
	for _, tc := range cases {
		if got := isSoakConnectionError(tc.err); got != tc.want {
			t.Errorf("%s: isSoakConnectionError(%v) = %t, want %t", tc.name, tc.err, got, tc.want)
		}
	}
}

// urlError mimics *url.Error wrapping without importing net/url's Op/URL text.
type urlError struct{ err error }

func (e *urlError) Error() string { return `Get "https://preview.example/": ` + e.err.Error() }
func (e *urlError) Unwrap() error { return e.err }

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
			if err := runner.checkSoakPreviewConnect(context.Background(), "sb", 18081, token, identity); err != nil {
				t.Fatalf("retry after a real %s should pass: %v", tc.name, err)
			}
			if requests.Load() != 2 || waited != soakPreviewConnectRetryDelay {
				t.Fatalf("requests = %d, waited = %s; want 2 requests and one retry delay", requests.Load(), waited)
			}
		})
	}
}
