package lifecycle

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"regexp"
	"strings"
	"time"
)

// Accept just the success endpoint. The path is a credential, so never
// follow redirects or propagate request errors, response bodies or URLs.
var heartbeatURL = regexp.MustCompile(`^https://incidents\.betterstack\.com/api/v1/heartbeat/[A-Za-z0-9_-]+$`)

func sendHeartbeat(ctx context.Context, transport http.RoundTripper, path string) error {
	payload, err := os.ReadFile(path)
	if err != nil {
		return errors.New("could not read lifecycle heartbeat secret")
	}
	return requestHeartbeat(ctx, transport, strings.TrimSpace(string(payload)))
}

func requestHeartbeat(ctx context.Context, transport http.RoundTripper, endpoint string) error {
	if !heartbeatURL.MatchString(endpoint) {
		return errors.New("invalid Better Stack heartbeat endpoint")
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return errors.New("could not build heartbeat request")
	}
	client := &http.Client{
		Transport: transport,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	resp, err := client.Do(req)
	if err != nil {
		return errors.New("heartbeat delivery failed")
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("heartbeat returned HTTP %d", resp.StatusCode)
	}
	return nil
}
