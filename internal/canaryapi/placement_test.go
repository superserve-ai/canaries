package canaryapi

import (
	"context"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
)

func TestCommonCreatePlacement(t *testing.T) {
	const ohio = `{"id":"example","placement":{"cloud":"aws","region":"us-east-2"}}`
	create := func(ctx context.Context, body string) {
		client := NewClient(&http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: http.StatusCreated, Body: io.NopCloser(strings.NewReader(body)), Request: req}, nil
		})}, "https://api.example", "", "")
		sb, err := client.CreateSandbox(ctx, CreateSandboxRequest{})
		if err != nil || sb.ID != "example" {
			t.Errorf("create changed by optional placement field: %v, %q", err, sb.ID)
		}
	}
	for _, other := range []string{
		`{"id":"example"}`,
		`{"id":"example","placement":"unknown"}`,
		`{"id":"example","placement":{"cloud":"aws","region":"us-east-1"}}`,
	} {
		ctx, p := TrackPlacements(context.Background())
		var wg sync.WaitGroup
		for range 8 {
			wg.Go(func() { create(ctx, ohio) })
		}
		wg.Wait()
		if p.Common() != (Placement{Cloud: "aws", Region: "us-east-2"}) {
			t.Fatal("missing common placement")
		}
		create(ctx, other)
		create(ctx, ohio)
		if p.Common() != (Placement{}) {
			t.Fatal("ambiguous run attributed to one placement")
		}
	}
}
