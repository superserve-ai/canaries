package canaryapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

type Client struct {
	httpClient    *http.Client
	baseURL       string
	apiKey        string
	previewDomain string
	// routingHints holds the latest signed hint per sandbox, as the SDK does,
	// so data-plane requests route directly instead of via an ownership lookup.
	routingHints     sync.Map
	sandboxEndpoints sync.Map
}

func NewClient(httpClient *http.Client, baseURL, apiKey, previewDomain string) *Client {
	return &Client{
		httpClient:    httpClient,
		baseURL:       strings.TrimRight(baseURL, "/"),
		apiKey:        apiKey,
		previewDomain: previewDomain,
	}
}

type Sandbox struct {
	Endpoint           string            `json:"endpoint,omitempty"`
	VCPUCount          int               `json:"vcpu_count,omitempty"`
	MemoryMib          int               `json:"memory_mib,omitempty"`
	ID                 string            `json:"id"`
	Name               string            `json:"name"`
	Status             string            `json:"status"`
	AccessToken        string            `json:"access_token"`
	RoutingHint        string            `json:"routing_hint,omitempty"`
	Metadata           map[string]string `json:"metadata"`
	AutoDeleteAt       *time.Time        `json:"auto_delete_at"`
	TimeoutSeconds     *int              `json:"timeout_seconds,omitempty"`
	IdleTimeoutSeconds *int              `json:"idle_timeout_seconds,omitempty"`
	PreviewAccess      string            `json:"preview_access,omitempty"`
	AutoDeleteSecond   *int              `json:"auto_delete_seconds,omitempty"`
	SourceSnapshotID   string            `json:"source_snapshot_id,omitempty"`
}

// Optional allocation fields must not discard an accepted ID on a type mismatch.
// The load runner validates their values after registering exact-ID cleanup.
func (s *Sandbox) UnmarshalJSON(data []byte) error {
	type fields Sandbox
	*s = Sandbox{}
	wire := struct {
		*fields
		Endpoint  json.RawMessage `json:"endpoint"`
		VCPUCount json.RawMessage `json:"vcpu_count"`
		MemoryMib json.RawMessage `json:"memory_mib"`
	}{fields: (*fields)(s)}
	if err := json.Unmarshal(data, &wire); err != nil {
		return err
	}
	_ = json.Unmarshal(wire.Endpoint, &s.Endpoint)
	_ = json.Unmarshal(wire.VCPUCount, &s.VCPUCount)
	_ = json.Unmarshal(wire.MemoryMib, &s.MemoryMib)
	return nil
}

type Placement struct {
	Cloud  string `json:"cloud"`
	Region string `json:"region"`
}

type CreateSandboxRequest struct {
	Placement          *Placement        `json:"placement,omitempty"`
	Name               string            `json:"name"`
	FromTemplate       string            `json:"from_template,omitempty"`
	FromSnapshot       string            `json:"from_snapshot,omitempty"`
	TimeoutSeconds     int               `json:"timeout_seconds,omitempty"`
	AutoDeleteSeconds  int               `json:"auto_delete_seconds,omitempty"`
	IdleTimeoutSeconds *int              `json:"idle_timeout_seconds,omitempty"`
	PreviewAccess      string            `json:"preview_access,omitempty"`
	Metadata           map[string]string `json:"metadata,omitempty"`
}

type UpdateSandboxRequest struct {
	Metadata          map[string]string `json:"metadata,omitempty"`
	AutoDeleteSeconds *int              `json:"auto_delete_seconds,omitempty"`
	TimeoutSeconds    *int              `json:"timeout_seconds,omitempty"`
}

type PublishPreviewPortRequest struct {
	Port   int    `json:"port"`
	Access string `json:"access"`
}

type PreviewToken struct {
	Token         string     `json:"token"`
	Port          int        `json:"port"`
	Header        string     `json:"header"`
	QueryParam    string     `json:"query_param"`
	Access        string     `json:"access"`
	PreviewAccess string     `json:"preview_access"`
	TokenVersion  int64      `json:"token_version"`
	ExpiresAt     *time.Time `json:"expires_at,omitempty"`
}

type ExecRequest struct {
	Command    string `json:"command"`
	WorkingDir string `json:"working_dir,omitempty"`
	TimeoutS   int    `json:"timeout_s,omitempty"`
}

type ExecResult struct {
	Stdout   string `json:"stdout"`
	Stderr   string `json:"stderr"`
	ExitCode int    `json:"exit_code"`
}

type ResumeResponse struct {
	ID          string `json:"id"`
	Status      string `json:"status"`
	AccessToken string `json:"access_token"`
	RoutingHint string `json:"routing_hint,omitempty"`
}

type BuildStep struct {
	Run string `json:"run,omitempty"`
}

type BuildSpec struct {
	From  string      `json:"from"`
	Steps []BuildStep `json:"steps,omitempty"`
}

type CreateTemplateRequest struct {
	Name      string    `json:"name"`
	Vcpu      int       `json:"vcpu,omitempty"`
	MemoryMib int       `json:"memory_mib,omitempty"`
	DiskMib   int       `json:"disk_mib,omitempty"`
	BuildSpec BuildSpec `json:"build_spec"`
}

type Template struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Status    string    `json:"status"`
	BuildID   string    `json:"build_id,omitempty"`
	CreatedAt time.Time `json:"created_at"`
}

type TemplateBuild struct {
	ID           string `json:"id"`
	TemplateID   string `json:"template_id"`
	Status       string `json:"status"`
	ErrorMessage string `json:"error_message,omitempty"`
}

type CreateSnapshotRequest struct {
	Kind           string `json:"kind"`
	Name           string `json:"name,omitempty"`
	IdempotencyKey string `json:"idempotency_key,omitempty"`
}

type Snapshot struct {
	ID        string    `json:"id"`
	SandboxID string    `json:"sandbox_id"`
	Status    string    `json:"status"`
	CreatedAt time.Time `json:"created_at"`
}

type ErrorResponse struct {
	Error struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

type HTTPStatusError struct {
	Method     string
	Path       string
	StatusCode int
	Body       string
}

func (e *HTTPStatusError) Error() string {
	return fmt.Sprintf("%s %s: unexpected status %d: %s", e.Method, e.Path, e.StatusCode, strings.TrimSpace(e.Body))
}

func (c *Client) CreateSandbox(ctx context.Context, req CreateSandboxRequest) (Sandbox, error) {
	var out Sandbox
	err := c.doJSON(ctx, http.MethodPost, "/sandboxes", req, &out)
	c.rememberRoutingHint(out.ID, out.RoutingHint)
	if err == nil && out.ID != "" && req.Placement != nil && req.Placement.Cloud == "aws" {
		c.sandboxEndpoints.Store(out.ID, out.Endpoint)
	}
	return out, err
}

func (c *Client) GetSandbox(ctx context.Context, id string) (Sandbox, error) {
	var out Sandbox
	err := c.doJSON(ctx, http.MethodGet, "/sandboxes/"+url.PathEscape(id), nil, &out)
	return out, err
}

func (c *Client) ListSandboxes(ctx context.Context, query map[string]string) ([]Sandbox, error) {
	var out []Sandbox
	err := c.getJSONWithQuery(ctx, "/sandboxes", query, &out)
	return out, err
}

func (c *Client) CreateTemplate(ctx context.Context, req CreateTemplateRequest) (Template, error) {
	var out Template
	err := c.doJSON(ctx, http.MethodPost, "/templates", req, &out)
	return out, err
}

func (c *Client) GetTemplateBuild(ctx context.Context, templateID, buildID string) (TemplateBuild, error) {
	var out TemplateBuild
	err := c.doJSON(ctx, http.MethodGet, "/templates/"+url.PathEscape(templateID)+"/builds/"+url.PathEscape(buildID), nil, &out)
	return out, err
}

func (c *Client) ListTemplates(ctx context.Context, query map[string]string) ([]Template, error) {
	var out []Template
	err := c.getJSONWithQuery(ctx, "/templates", query, &out)
	return out, err
}

func (c *Client) CreateSnapshot(ctx context.Context, sandboxID string, req CreateSnapshotRequest) (Snapshot, error) {
	var out Snapshot
	err := c.doJSON(ctx, http.MethodPost, "/sandboxes/"+url.PathEscape(sandboxID)+"/snapshot", req, &out)
	return out, err
}

func (c *Client) GetSnapshot(ctx context.Context, id string) (Snapshot, error) {
	var out Snapshot
	err := c.doJSON(ctx, http.MethodGet, "/snapshots/"+url.PathEscape(id), nil, &out)
	return out, err
}

func (c *Client) DeleteSnapshot(ctx context.Context, id string) error {
	return c.doNoContent(ctx, http.MethodDelete, "/snapshots/"+url.PathEscape(id))
}

func (c *Client) DeleteTemplate(ctx context.Context, id string) error {
	return c.doNoContent(ctx, http.MethodDelete, "/templates/"+url.PathEscape(id))
}

func (c *Client) getJSONWithQuery(ctx context.Context, path string, query map[string]string, out any) error {
	u, _ := url.Parse(c.baseURL + path)
	values := u.Query()
	for key, value := range query {
		values.Set(key, value)
	}
	u.RawQuery = values.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return err
	}
	req.Header.Set("X-API-Key", c.apiKey)
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if err := requireStatus(http.MethodGet, u.Path, resp, http.StatusOK); err != nil {
		return err
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

func (c *Client) PauseSandbox(ctx context.Context, id string) error {
	return c.doNoContent(ctx, http.MethodPost, "/sandboxes/"+url.PathEscape(id)+"/pause")
}

func (c *Client) DeleteSandbox(ctx context.Context, id string) error {
	if err := c.doNoContent(ctx, http.MethodDelete, "/sandboxes/"+url.PathEscape(id)); err != nil {
		return err
	}
	c.routingHints.Delete(id)
	c.sandboxEndpoints.Delete(id)
	return nil
}

func (c *Client) ResumeSandbox(ctx context.Context, id string) (ResumeResponse, error) {
	var out ResumeResponse
	err := c.doJSON(ctx, http.MethodPost, "/sandboxes/"+url.PathEscape(id)+"/resume", map[string]any{}, &out)
	c.rememberRoutingHint(id, out.RoutingHint)
	return out, err
}

// ActivateSandbox is the SDK connect path: it resumes a paused sandbox and is
// idempotent when the sandbox is already active. Data-plane calls alone do not
// resume it.
func (c *Client) ActivateSandbox(ctx context.Context, id string) (Sandbox, error) {
	var out Sandbox
	err := c.doJSON(ctx, http.MethodPost, "/sandboxes/"+url.PathEscape(id)+"/activate", map[string]any{}, &out)
	if err == nil {
		c.rememberRoutingHint(id, out.RoutingHint)
	}
	return out, err
}

func (c *Client) rememberRoutingHint(sandboxID, hint string) {
	if sandboxID != "" && hint != "" {
		c.routingHints.Store(sandboxID, hint)
	}
}

func (c *Client) setRoutingHint(req *http.Request, sandboxID string) {
	if hint, ok := c.routingHints.Load(sandboxID); ok {
		req.Header.Set("X-Superserve-Routing-Hint", hint.(string))
	}
}

func (c *Client) UpdateSandbox(ctx context.Context, id string, req UpdateSandboxRequest) error {
	return c.doPatch(ctx, "/sandboxes/"+url.PathEscape(id), req)
}

// TagSandbox implements uicanary.SandboxTagger. It patches ownership metadata
// onto a sandbox so the janitor can discover and reap it if it leaks.
func (c *Client) TagSandbox(ctx context.Context, sandboxID string, metadata map[string]string) error {
	return c.UpdateSandbox(ctx, sandboxID, UpdateSandboxRequest{Metadata: metadata})
}

func (c *Client) PublishPreviewPort(ctx context.Context, sandboxID string, req PublishPreviewPortRequest) error {
	payload, err := json.Marshal(req)
	if err != nil {
		return err
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/sandboxes/"+url.PathEscape(sandboxID)+"/preview-ports", bytes.NewReader(payload))
	if err != nil {
		return err
	}
	httpReq.Header.Set("X-API-Key", c.apiKey)
	httpReq.Header.Set("Content-Type", "application/json")
	resp, err := c.httpClient.Do(httpReq)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	return require2xx(http.MethodPost, "/sandboxes/"+url.PathEscape(sandboxID)+"/preview-ports", resp)
}

func (c *Client) CreatePreviewToken(ctx context.Context, sandboxID string, port int) (PreviewToken, error) {
	var out PreviewToken
	// An empty request explicitly asks for a token without time expiry.
	err := c.doJSON(ctx, http.MethodPost, "/sandboxes/"+url.PathEscape(sandboxID)+"/preview-ports/"+strconv.Itoa(port)+"/token", map[string]any{}, &out)
	if err == nil && out.ExpiresAt != nil {
		return PreviewToken{}, errors.New("preview token unexpectedly expires despite a non-expiring request")
	}
	return out, err
}

func (c *Client) DeletePreviewPort(ctx context.Context, sandboxID string, port int) error {
	// Preview unpublication completes synchronously with a 204 response.
	return c.doJSON(ctx, http.MethodDelete, "/sandboxes/"+url.PathEscape(sandboxID)+"/preview-ports/"+strconv.Itoa(port), nil, nil)
}

func (c *Client) Exec(ctx context.Context, sandboxID, accessToken string, req ExecRequest) (ExecResult, error) {
	var out ExecResult
	payload, err := json.Marshal(req)
	if err != nil {
		return out, err
	}
	target := "https://" + c.previewDomain + "/exec"
	httpClient := c.httpClient
	if endpoint, ok := c.sandboxEndpoints.Load(sandboxID); ok {
		u, err := url.Parse(endpoint.(string))
		if err != nil || u.Scheme != "https" || u.Host != strings.ToLower(strings.TrimSuffix(strings.TrimSpace(c.previewDomain), ".")) || u.User != nil || (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
			return out, errors.New("sandbox endpoint does not match configured gateway")
		}
		target = strings.TrimRight(endpoint.(string), "/") + "/exec"
		boundedClient := *c.httpClient
		boundedClient.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
		httpClient = &boundedClient
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, target, bytes.NewReader(payload))
	if err != nil {
		return out, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("X-Access-Token", accessToken)
	httpReq.Header.Set("X-Superserve-Sandbox-Id", sandboxID)
	c.setRoutingHint(httpReq, sandboxID)
	resp, err := httpClient.Do(httpReq)
	if err != nil {
		return out, err
	}
	defer resp.Body.Close()
	if err := requireStatus(http.MethodPost, "/exec", resp, http.StatusOK); err != nil {
		return out, err
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return out, err
	}
	return out, nil
}

func (c *Client) WriteFile(ctx context.Context, sandboxID, accessToken, path string, content []byte) error {
	target, err := url.Parse("https://" + c.previewDomain + "/files")
	if err != nil {
		return err
	}
	values := target.Query()
	values.Set("path", path)
	target.RawQuery = values.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target.String(), bytes.NewReader(content))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Header.Set("X-Access-Token", accessToken)
	req.Header.Set("X-Superserve-Sandbox-Id", sandboxID)
	c.setRoutingHint(req, sandboxID)
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if err := requireStatus(http.MethodPost, "/files", resp, http.StatusOK, http.StatusCreated); err != nil {
		return err
	}
	return nil
}

func (c *Client) PreviewURL(sandboxID string, port int) string {
	return fmt.Sprintf("https://%d-%s.%s", port, sandboxID, c.previewDomain)
}

func (c *Client) doJSON(ctx context.Context, method, path string, in, out any) error {
	var body io.Reader
	if in != nil {
		payload, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(payload)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, body)
	if err != nil {
		return err
	}
	req.Header.Set("X-API-Key", c.apiKey)
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if out == nil {
		return requireStatus(method, path, resp, http.StatusNoContent)
	}
	switch method {
	case http.MethodPost:
		if strings.HasSuffix(path, "/resume") || strings.HasSuffix(path, "/activate") {
			if err := requireStatus(method, path, resp, http.StatusOK); err != nil {
				return err
			}
		} else if path == "/sandboxes" {
			if err := requireStatus(method, path, resp, http.StatusCreated); err != nil {
				return err
			}
		} else if err := requireStatus(method, path, resp, http.StatusOK, http.StatusCreated, http.StatusAccepted); err != nil {
			return err
		}
	default:
		if err := requireStatus(method, path, resp, http.StatusOK); err != nil {
			return err
		}
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

func (c *Client) doNoContent(ctx context.Context, method, path string) error {
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, nil)
	if err != nil {
		return err
	}
	req.Header.Set("X-API-Key", c.apiKey)
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	// 202 means the server took the request and finishes it asynchronously;
	// every caller polls the resource state afterwards.
	return requireStatus(method, path, resp, http.StatusNoContent, http.StatusAccepted)
}

func (c *Client) doPatch(ctx context.Context, path string, in any) error {
	payload, err := json.Marshal(in)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPatch, c.baseURL+path, bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("X-API-Key", c.apiKey)
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNoContent || resp.StatusCode == http.StatusOK {
		_, _ = io.Copy(io.Discard, resp.Body)
		return nil
	}
	return requireStatus(http.MethodPatch, path, resp, http.StatusNoContent, http.StatusOK)
}

func requireStatus(method, path string, resp *http.Response, allowed ...int) error {
	for _, status := range allowed {
		if resp.StatusCode == status {
			return nil
		}
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 8192))
	if resp.StatusCode == http.StatusNotFound {
		return fmt.Errorf("%s %s: %w", method, path, ErrNotFound)
	}
	return &HTTPStatusError{
		Method:     method,
		Path:       path,
		StatusCode: resp.StatusCode,
		Body:       string(body),
	}
}

func require2xx(method, path string, resp *http.Response) error {
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return nil
	}
	return requireStatus(method, path, resp)
}

var ErrNotFound = errors.New("resource not found")
