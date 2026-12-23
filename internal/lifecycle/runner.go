package lifecycle

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog/log"

	"github.com/superserve-ai/canaries/internal/canaryapi"
	"github.com/superserve-ai/canaries/internal/config"
	"github.com/superserve-ai/canaries/internal/lock"
	"github.com/superserve-ai/canaries/internal/metrics"
	"github.com/superserve-ai/canaries/internal/sandboxmetadata"
	"github.com/superserve-ai/canaries/internal/slack"
)

type Runner struct {
	Config  config.Config
	Client  Client
	Locker  lock.Lock
	Metrics metrics.Provider
	Clock   func() time.Time
	HTTP    *http.Client
	// Wait allows the soak schedule to be exercised without real-time delays.
	Wait func(context.Context, time.Duration) error
}

type RunResources struct {
	SandboxID string
	RunID     string
	CreatedAt time.Time
	// RetainMetadata survives the retention update, which replaces the whole map.
	RetainMetadata map[string]string
}

type RunResult struct {
	Err        error
	FailedStep string
	SandboxID  string
	TemplateID string
	BuildID    string
	BuildError string
	SnapshotID string
	ForkID     string
	// Report is the benchmark summary posted to Slack, success or failure.
	Report string
}

type ExecValidationError struct {
	ExitCode int
	Stderr   string
}

type StepError struct {
	Step string
	Err  error
}

func logStep(step string) {
	log.Info().
		Str("step", step).
		Msg("canary step started")
}

func (e StepError) Error() string {
	if e.Err == nil {
		return e.Step
	}
	return e.Err.Error()
}

func (e ExecValidationError) Error() string {
	return fmt.Sprintf("command failed: exit=%d stderr=%s", e.ExitCode, strings.TrimSpace(e.Stderr))
}

func (e StepError) Unwrap() error { return e.Err }

func (r Runner) operations() Operations {
	return Operations{
		Client:  r.Client,
		Metrics: r.Metrics,
		Clock:   r.Clock,
		HTTP:    r.HTTP,
	}
}

func (r Runner) httpClient() *http.Client {
	if r.HTTP != nil {
		return r.HTTP
	}
	return http.DefaultClient
}

func (r Runner) telemetry() TelemetryContext {
	return TelemetryContext{
		Environment: r.Config.Environment,
		Region:      r.Config.Region,
		Target:      r.Config.Target,
		Scenario:    r.scenario(),
	}
}

func (r Runner) scenario() string {
	switch r.Config.Mode {
	case config.ModeTemplate, config.ModeSnapshot, config.ModeBurst, config.ModeDax, config.ModeSoak:
		return string(r.Config.Mode)
	}
	return "lifecycle"
}

// Each scenario holds its own lease so a slow run never blocks the lifecycle
// run on the same target.
func (r Runner) lockKey() string {
	if scenario := r.scenario(); scenario != "lifecycle" {
		return r.Config.Target + "-" + scenario
	}
	return r.Config.Target
}

type Client interface {
	CreateSandbox(context.Context, canaryapi.CreateSandboxRequest) (canaryapi.Sandbox, error)
	GetSandbox(context.Context, string) (canaryapi.Sandbox, error)
	PauseSandbox(context.Context, string) error
	ResumeSandbox(context.Context, string) (canaryapi.ResumeResponse, error)
	DeleteSandbox(context.Context, string) error
	UpdateSandbox(context.Context, string, canaryapi.UpdateSandboxRequest) error
	PublishPreviewPort(context.Context, string, canaryapi.PublishPreviewPortRequest) error
	WriteFile(context.Context, string, string, string, []byte) error
	Exec(context.Context, string, string, canaryapi.ExecRequest) (canaryapi.ExecResult, error)
	PreviewURL(string, int) string
	CreateTemplate(context.Context, canaryapi.CreateTemplateRequest) (canaryapi.Template, error)
	GetTemplateBuild(context.Context, string, string) (canaryapi.TemplateBuild, error)
	DeleteTemplate(context.Context, string) error
	ListTemplates(context.Context, map[string]string) ([]canaryapi.Template, error)
	CreateSnapshot(context.Context, string, canaryapi.CreateSnapshotRequest) (canaryapi.Snapshot, error)
	GetSnapshot(context.Context, string) (canaryapi.Snapshot, error)
	DeleteSnapshot(context.Context, string) error
}

func (r Runner) Run(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, r.Config.RunTimeout)
	defer cancel()

	scenario := r.scenario()
	outcome, lease, err := r.Locker.Acquire(ctx, r.lockKey(), r.Config.LockTTL)
	if err != nil {
		return fmt.Errorf("acquire lock: %w", err)
	}
	if outcome == lock.OutcomeAlreadyRunning {
		r.Metrics.RecordOverlapSkip(ctx, r.Config.Environment, r.Config.Region, r.Config.Target, scenario)
		log.Info().Str("target", r.Config.Target).Msg("canary skipped because another run holds the target lock")
		return nil
	}
	defer func() {
		if lease == nil {
			return
		}
		if err := lease.Release(context.Background()); err != nil {
			log.Error().Err(err).Msg("release lock failed")
		}
	}()

	r.Metrics.RecordExecutionDelta(ctx, r.Config.Environment, r.Config.Region, r.Config.Target, scenario, 1)
	defer r.Metrics.RecordExecutionDelta(ctx, r.Config.Environment, r.Config.Region, r.Config.Target, scenario, -1)

	runID := fmt.Sprintf("%s-%s-%d-%s", r.Config.Environment, r.Config.Region, r.Clock().Unix(), uuid.NewString()[:8])
	start := r.Clock()
	result := "failure"

	log.Info().
		Str("run_id", runID).
		Str("target", r.Config.Target).
		Str("environment", r.Config.Environment).
		Str("region", r.Config.Region).
		Msg(scenario + " canary started")

	var runResult RunResult
	switch r.Config.Mode {
	case config.ModeTemplate:
		runResult = r.runTemplate(ctx, runID)
	case config.ModeSnapshot:
		runResult = r.runSnapshot(ctx, runID)
	case config.ModeBurst:
		runResult = r.runBurst(ctx, runID)
	case config.ModeDax:
		runResult = r.runDax(ctx, runID)
	case config.ModeSoak:
		runResult = r.runSoak(ctx, runID)
	default:
		runResult = r.runLifecycle(ctx, runID)
	}
	err = runResult.Err
	if err == nil {
		result = "success"
	}
	duration := r.Clock().Sub(start)
	if runResult.Report != "" {
		log.Info().Str("run_id", runID).Str("summary", runResult.Report).Msg(scenario + " summary")
	}
	if runResult.Report != "" && r.Config.SlackWebhookURL != "" {
		if err := slack.Post(context.Background(), r.httpClient(), r.Config.SlackWebhookURL, runResult.Report); err != nil {
			log.Warn().Err(err).Str("run_id", runID).Msg("slack post failed")
		}
	}
	r.Metrics.RecordRun(ctx, r.Config.Environment, r.Config.Region, r.Config.Target, scenario, result, duration)

	if err != nil {
		evt := log.Error().
			Err(err).
			Str("run_id", runID).
			Str("sandbox_id", runResult.SandboxID).
			Str("result", result).
			Str("failed_step", runResult.FailedStep).
			Dur("duration", duration)
		if runResult.TemplateID != "" {
			evt = evt.Str("template_id", runResult.TemplateID).
				Str("build_id", runResult.BuildID).
				Str("build_error", runResult.BuildError)
		}
		if runResult.SnapshotID != "" || runResult.ForkID != "" {
			evt = evt.Str("snapshot_id", runResult.SnapshotID).Str("fork_id", runResult.ForkID)
		}
		evt.Msg(scenario + " canary completed")
		return err
	}

	log.Info().
		Str("run_id", runID).
		Str("result", result).
		Dur("duration", duration).
		Msg(scenario + " canary completed")

	// runLifecycle has already finalized the sandbox. Skipped runs and
	// failures (including a failed deletion) return before this point.
	if r.Config.Mode == config.ModeLifecycle && r.Config.LifecycleHeartbeatFile != "" && runResult.SandboxID != "" && ctx.Err() == nil {
		if err := sendHeartbeat(ctx, r.httpClient().Transport, r.Config.LifecycleHeartbeatFile); err != nil {
			log.Warn().Err(err).Str("run_id", runID).Msg("lifecycle heartbeat failed")
		}
	}
	return nil
}

func (r Runner) RunLifecycle(ctx context.Context, runID string) RunResult {
	return r.runLifecycle(ctx, runID)
}

func (r Runner) runLifecycle(ctx context.Context, runID string) (res RunResult) {
	ops := r.operations()
	telemetry := r.telemetry()
	resources := RunResources{RunID: runID, CreatedAt: r.Clock().UTC()}
	defer func() {
		if resources.SandboxID == "" {
			return
		}
		res.Err = r.FinalizeSandbox(context.Background(), resources, res)
	}()

	createStart := r.Clock()
	logStep("create_request")
	sb, err := ops.CreateSandbox(ctx, CreateSandboxOptions{
		Request:   r.canaryCreateSandboxRequest(resources),
		Telemetry: telemetry,
	})
	if err != nil {
		r.Metrics.RecordStep(ctx, r.Config.Environment, r.Config.Region, r.Config.Target, "lifecycle", "create_total", result(err), r.Clock().Sub(createStart))
		res.Err = err
		res.FailedStep = "create_request"
		return res
	}
	resources.SandboxID = sb.ID
	res.SandboxID = sb.ID

	logStep("create_wait_active")
	if err := ops.WaitForStatusTimed(ctx, sb.ID, WaitForStatusOptions{
		Want:         "active",
		Step:         "create_wait_active",
		PollInterval: r.Config.PollInterval,
		Timeout:      r.Config.CommandTimeout,
		Telemetry:    telemetry,
	}); err != nil {
		r.Metrics.RecordStep(ctx, r.Config.Environment, r.Config.Region, r.Config.Target, "lifecycle", "create_total", result(err), r.Clock().Sub(createStart))
		res.Err = fmt.Errorf("waiting for sandbox to become active: %w", err)
		res.FailedStep = "create_wait_active"
		return res
	}
	r.Metrics.RecordStep(ctx, r.Config.Environment, r.Config.Region, r.Config.Target, "lifecycle", "create_total", "success", r.Clock().Sub(createStart))

	state, err := r.seedState(ctx, sb, telemetry)
	if err != nil {
		return failStep(res, err)
	}

	pauseStart := r.Clock()
	logStep("pause_request")
	if err := ops.Pause(ctx, sb.ID, telemetry); err != nil {
		r.Metrics.RecordStep(ctx, r.Config.Environment, r.Config.Region, r.Config.Target, "lifecycle", "pause_total", result(err), r.Clock().Sub(pauseStart))
		res.Err = fmt.Errorf("pausing sandbox: %w", err)
		res.FailedStep = "pause_request"
		return res
	}
	logStep("pause_wait_paused")
	if err := ops.WaitForStatusTimed(ctx, sb.ID, WaitForStatusOptions{
		Want:         "paused",
		Step:         "pause_wait_paused",
		PollInterval: r.Config.PollInterval,
		Timeout:      r.Config.CommandTimeout,
		Telemetry:    telemetry,
	}); err != nil {
		r.Metrics.RecordStep(ctx, r.Config.Environment, r.Config.Region, r.Config.Target, "lifecycle", "pause_total", result(err), r.Clock().Sub(pauseStart))
		res.Err = fmt.Errorf("waiting for sandbox to pause: %w", err)
		res.FailedStep = "pause_wait_paused"
		return res
	}
	r.Metrics.RecordStep(ctx, r.Config.Environment, r.Config.Region, r.Config.Target, "lifecycle", "pause_total", "success", r.Clock().Sub(pauseStart))

	resumeStart := r.Clock()
	logStep("resume_request")
	resumeResp, err := ops.Resume(ctx, sb.ID, telemetry)
	if err != nil {
		r.Metrics.RecordStep(ctx, r.Config.Environment, r.Config.Region, r.Config.Target, "lifecycle", "resume_total", result(err), r.Clock().Sub(resumeStart))
		res.Err = fmt.Errorf("resuming sandbox: %w", err)
		res.FailedStep = "resume_request"
		return res
	}
	logStep("resume_wait_active")
	if err := ops.WaitForStatusTimed(ctx, sb.ID, WaitForStatusOptions{
		Want:         "active",
		Step:         "resume_wait_active",
		PollInterval: r.Config.PollInterval,
		Timeout:      r.Config.CommandTimeout,
		Telemetry:    telemetry,
	}); err != nil {
		r.Metrics.RecordStep(ctx, r.Config.Environment, r.Config.Region, r.Config.Target, "lifecycle", "resume_total", result(err), r.Clock().Sub(resumeStart))
		res.Err = fmt.Errorf("waiting for sandbox to resume: %w", err)
		res.FailedStep = "resume_wait_active"
		return res
	}
	r.Metrics.RecordStep(ctx, r.Config.Environment, r.Config.Region, r.Config.Target, "lifecycle", "resume_total", "success", r.Clock().Sub(resumeStart))

	if err := r.verifyState(ctx, sb.ID, resumeResp.AccessToken, state, telemetry); err != nil {
		return failStep(res, err)
	}

	serveToken := "preview-" + runID
	logStep("seed_preview_page")
	if err := ops.WriteSandboxFileWithRetry(ctx, sb.ID, resumeResp.AccessToken, "/tmp/canary-preview/index.html", []byte(serveToken)); err != nil {
		res.Err = fmt.Errorf("seeding preview page: %w", err)
		res.FailedStep = "seed_preview_page"
		return res
	}

	serveCmd := fmt.Sprintf("sh -lc 'mkdir -p /tmp/canary-preview && nohup python3 -m http.server %d --directory /tmp/canary-preview >/tmp/canary-preview.log 2>&1 & sleep 1 && echo preview_started'", r.Config.PreviewPort)
	logStep("start_http_server")
	if _, err := ops.ExecStep(ctx, sb.ID, resumeResp.AccessToken, ExecStepOptions{
		Step:      "start_http_server",
		Command:   serveCmd,
		Timeout:   r.Config.CommandTimeout,
		Telemetry: telemetry,
	}); err != nil {
		res.Err = fmt.Errorf("starting preview server: %w", err)
		res.FailedStep = "start_http_server"
		return res
	}

	logStep("publish_preview_port")
	err = ops.PublishPreviewPort(ctx, sb.ID, PublishPreviewPortOptions{
		Port:      r.Config.PreviewPort,
		Access:    "public",
		Telemetry: telemetry,
	})
	if err != nil {
		res.Err = fmt.Errorf("publishing preview port: %w", err)
		res.FailedStep = "publish_preview_port"
		return res
	}

	logStep("check_preview_url")
	if err := ops.VerifyPreview(ctx, sb.ID, serveToken, VerifyPreviewOptions{
		Port:         r.Config.PreviewPort,
		Timeout:      r.Config.PreviewTimeout,
		PollInterval: r.Config.PollInterval,
		Telemetry:    telemetry,
	}); err != nil {
		res.Err = fmt.Errorf("verifying preview URL: %w", err)
		res.FailedStep = "check_preview_url"
		var stepErr StepError
		if errors.As(err, &stepErr) {
			res.FailedStep = stepErr.Step
		}
		return res
	}

	return res
}

func (r Runner) retentionTTL() time.Duration {
	if r.Config.RetainFailedSandbox && r.Config.RetainFailedSandboxTTL > 0 {
		if r.Config.RetainFailedSandboxTTL > r.Config.ResourceTTL {
			return r.Config.RetainFailedSandboxTTL
		}
	}
	return r.Config.ResourceTTL
}

func (r Runner) FinalizeSandbox(ctx context.Context, resources RunResources, res RunResult) error {
	telemetry := r.telemetry()
	if !(res.Err != nil && r.Config.RetainFailedSandbox) {
		logStep("delete_request")
	}
	retainedAt := r.Clock().UTC()
	retainExpiresAt := retainedAt.Add(r.Config.RetainFailedSandboxTTL).UTC()
	retainMetadata := sandboxmetadata.LegacyCanaryRetentionMetadata(r.Config.Environment, r.Config.Region, r.Config.Target, resources.RunID, res.FailedStep, resources.CreatedAt, retainedAt, retainExpiresAt)
	for k, v := range resources.RetainMetadata {
		retainMetadata[k] = v
	}
	autoDeleteSeconds := int(r.Config.RetainFailedSandboxTTL.Seconds())
	if retainMetadata[sandboxmetadata.KeySnapshotID] != "" {
		autoDeleteSeconds *= snapshotPointerAutoDeleteFactor
	}

	outcome, err := r.operations().FinalizeSandbox(ctx, resources, res, FinalizeOptions{
		Delete: DeleteSandboxOptions{
			Timeout:   r.Config.DeleteTimeout,
			Telemetry: telemetry,
		},
		Retain: RetentionOptions{
			Enabled:           r.Config.RetainFailedSandbox,
			Metadata:          retainMetadata,
			AutoDeleteSeconds: &autoDeleteSeconds,
		},
		Telemetry: telemetry,
	})
	if outcome.RetentionError != nil {
		log.Warn().
			Err(outcome.RetentionError).
			Str("sandbox_id", resources.SandboxID).
			Str("run_id", resources.RunID).
			Str("failed_step", res.FailedStep).
			Msg("sandbox retention metadata update failed")
	}
	if outcome.DeleteError != nil && res.Err != nil {
		log.Warn().Err(outcome.DeleteError).Str("sandbox_id", resources.SandboxID).Msg("sandbox delete failed")
	}
	if outcome.Retained {
		log.Info().
			Str("event", "canary_sandbox_retained").
			Str("target", r.Config.Target).
			Str("environment", r.Config.Environment).
			Str("region", r.Config.Region).
			Str("run_id", resources.RunID).
			Str("sandbox_id", resources.SandboxID).
			Str("failed_step", res.FailedStep).
			Str("retained_at", retainedAt.Format(time.RFC3339)).
			Str("expires_at", retainExpiresAt.Format(time.RFC3339)).
			Msg("sandbox retained for debugging; inspect sandbox_id=" + resources.SandboxID + "; janitor expiration=" + retainExpiresAt.Format(time.RFC3339))
	}
	return err
}

func (r Runner) canaryCreateSandboxRequest(resources RunResources) canaryapi.CreateSandboxRequest {
	expiresAt := resources.CreatedAt.Add(r.retentionTTL()).UTC()
	return canaryapi.CreateSandboxRequest{
		Name:              sandboxName(r.Config.Target, resources.RunID),
		FromTemplate:      r.Config.SandboxTemplate,
		TimeoutSeconds:    int(r.Config.RunTimeout.Seconds()),
		AutoDeleteSeconds: int(r.retentionTTL().Seconds()),
		Metadata:          sandboxmetadata.LegacyCanaryMetadata(r.Config.Environment, r.Config.Region, r.Config.Target, resources.RunID, resources.CreatedAt, expiresAt),
	}
}

func (r Runner) CreateSandbox(ctx context.Context, runID string) (RunResources, canaryapi.Sandbox, error) {
	resources := RunResources{RunID: runID, CreatedAt: r.Clock().UTC()}
	createStart := r.Clock()
	sb, err := r.operations().CreateSandbox(ctx, CreateSandboxOptions{
		Request:   r.canaryCreateSandboxRequest(resources),
		Telemetry: r.telemetry(),
	})
	if err != nil {
		r.Metrics.RecordStep(ctx, r.Config.Environment, r.Config.Region, r.Config.Target, "lifecycle", "create_total", result(err), r.Clock().Sub(createStart))
		return resources, canaryapi.Sandbox{}, err
	}
	resources.SandboxID = sb.ID
	if err := r.operations().WaitForStatusTimed(ctx, sb.ID, WaitForStatusOptions{
		Want:         "active",
		Step:         "create_wait_active",
		PollInterval: r.Config.PollInterval,
		Timeout:      r.Config.CommandTimeout,
		Telemetry:    r.telemetry(),
	}); err != nil {
		r.Metrics.RecordStep(ctx, r.Config.Environment, r.Config.Region, r.Config.Target, "lifecycle", "create_total", result(err), r.Clock().Sub(createStart))
		return resources, canaryapi.Sandbox{}, StepError{Step: "create_wait_active", Err: fmt.Errorf("waiting for sandbox to become active: %w", err)}
	}
	r.Metrics.RecordStep(ctx, r.Config.Environment, r.Config.Region, r.Config.Target, "lifecycle", "create_total", "success", r.Clock().Sub(createStart))
	return resources, sb, nil
}

func (r Runner) WaitForStatus(ctx context.Context, sandboxID, want string) error {
	return r.operations().WaitForStatus(ctx, sandboxID, WaitForStatusOptions{
		Want:         want,
		PollInterval: r.Config.PollInterval,
		Timeout:      r.Config.CommandTimeout,
	})
}

func (r Runner) WriteSandboxFileWithRetry(ctx context.Context, sandboxID, accessToken, path string, content []byte) error {
	return r.operations().WriteSandboxFileWithRetry(ctx, sandboxID, accessToken, path, content)
}

func (r Runner) UploadVerificationUtilities(ctx context.Context, sandboxID, accessToken string) error {
	return r.operations().UploadVerificationUtilities(ctx, VerificationUtilitiesInput{
		SandboxID:   sandboxID,
		AccessToken: accessToken,
		Step:        "prepare_verification_utilities",
		Telemetry:   r.telemetry(),
	})
}

func (r Runner) Exec(ctx context.Context, sandboxID, accessToken string, req canaryapi.ExecRequest) (canaryapi.ExecResult, error) {
	return r.operations().Exec(ctx, sandboxID, accessToken, req)
}

func (r Runner) ExecStep(ctx context.Context, sandboxID, accessToken, step, command string) (canaryapi.ExecResult, error) {
	return r.operations().ExecStep(ctx, sandboxID, accessToken, ExecStepOptions{
		Step:      step,
		Command:   command,
		Timeout:   r.Config.CommandTimeout,
		Telemetry: r.telemetry(),
	})
}

func (r Runner) DeleteSandboxBestEffort(ctx context.Context, sandboxID string) error {
	return r.operations().DeleteSandboxBestEffort(ctx, sandboxID, DeleteSandboxOptions{
		Timeout:   r.Config.DeleteTimeout,
		Telemetry: r.telemetry(),
	})
}

func (r Runner) PublishPreviewPort(ctx context.Context, sandboxID string) error {
	return r.operations().PublishPreviewPort(ctx, sandboxID, PublishPreviewPortOptions{
		Port:      r.Config.PreviewPort,
		Access:    "public",
		Telemetry: r.telemetry(),
	})
}

func (r Runner) VerifyPreview(ctx context.Context, sandboxID, expected string) error {
	return r.operations().VerifyPreview(ctx, sandboxID, expected, VerifyPreviewOptions{
		Port:         r.Config.PreviewPort,
		Timeout:      r.Config.PreviewTimeout,
		PollInterval: r.Config.PollInterval,
		Telemetry:    r.telemetry(),
	})
}

func sandboxName(target, runID string) string {
	const (
		prefix = "api-canary-"
		limit  = 64
	)
	name := fmt.Sprintf("%s%s-%s", prefix, target, runID)
	if len(name) <= limit {
		return name
	}
	maxRunIDLen := limit - len(prefix) - len(target) - 1
	if maxRunIDLen < 8 {
		maxTargetLen := limit - len(prefix) - 1 - 8
		if maxTargetLen < 1 {
			maxTargetLen = 1
		}
		if len(target) > maxTargetLen {
			target = target[:maxTargetLen]
		}
		maxRunIDLen = limit - len(prefix) - len(target) - 1
		if maxRunIDLen < 8 {
			maxRunIDLen = 8
		}
	}
	if len(runID) > maxRunIDLen {
		runID = runID[:maxRunIDLen]
	}
	return fmt.Sprintf("%s%s-%s", prefix, target, runID)
}

func result(err error) string {
	if err != nil {
		return "failure"
	}
	return "success"
}

// seededState is what a sandbox holds after seeding: a token on disk and a
// token held only in a background process's argv, so a restore has to bring
// back both the filesystem and memory for verifyState to pass.
type seededState struct {
	DiskToken   string
	MemoryToken string
}

func (r Runner) seedState(ctx context.Context, sb canaryapi.Sandbox, telemetry TelemetryContext) (seededState, error) {
	ops := r.operations()
	state := seededState{DiskToken: "disk-" + uuid.NewString(), MemoryToken: "mem-" + uuid.NewString()}
	accessTokenPrefix := sb.AccessToken
	if len(accessTokenPrefix) > 8 {
		accessTokenPrefix = accessTokenPrefix[:8]
	}
	log.Info().
		Str("sandbox_id", sb.ID).
		Str("access_token_prefix", accessTokenPrefix).
		Msg("writing canary token")
	logStep("seed_canary_token")
	if err := ops.WriteSandboxFileWithRetry(ctx, sb.ID, sb.AccessToken, "/tmp/canary-token", []byte(state.DiskToken)); err != nil {
		return state, StepError{Step: "seed_canary_token", Err: fmt.Errorf("seeding canary token: %w", err)}
	}

	backgroundCmd := fmt.Sprintf("sh -lc 'nohup python3 -c \"import time; time.sleep(3600)\" %q >/tmp/canary-bg.log 2>&1 & echo started'", state.MemoryToken)
	logStep("initial_command")
	if _, err := ops.ExecStep(ctx, sb.ID, sb.AccessToken, ExecStepOptions{
		Step:      "initial_command",
		Command:   backgroundCmd,
		Timeout:   r.Config.CommandTimeout,
		Telemetry: telemetry,
	}); err != nil {
		return state, StepError{Step: "initial_command", Err: fmt.Errorf("priming sandbox: %w", err)}
	}
	return state, nil
}

func (r Runner) verifyState(ctx context.Context, sandboxID, accessToken string, state seededState, telemetry TelemetryContext) error {
	ops := r.operations()
	logStep("prepare_verification_utilities")
	if err := ops.UploadVerificationUtilities(ctx, VerificationUtilitiesInput{
		SandboxID:   sandboxID,
		AccessToken: accessToken,
		Step:        "prepare_verification_utilities",
		Telemetry:   telemetry,
	}); err != nil {
		return StepError{Step: "prepare_verification_utilities", Err: err}
	}

	verifyDiskCmd := fmt.Sprintf("sh -lc 'CANARY_DISK_TOKEN=%q sh /tmp/verification-utilities/verify_disk.sh'", state.DiskToken)
	logStep("verify_disk")
	if _, err := ops.ExecStep(ctx, sandboxID, accessToken, ExecStepOptions{
		Step:      "verify_disk",
		Command:   verifyDiskCmd,
		Timeout:   r.Config.CommandTimeout,
		Telemetry: telemetry,
	}); err != nil {
		return StepError{Step: "verify_disk", Err: fmt.Errorf("verifying disk state: %w", err)}
	}

	verifyMemoryCmd := fmt.Sprintf("sh -lc 'CANARY_MEMORY_TOKEN=%q python3 /tmp/verification-utilities/verify_memory.py'", state.MemoryToken)
	logStep("verify_memory")
	if _, err := ops.ExecStep(ctx, sandboxID, accessToken, ExecStepOptions{
		Step:      "verify_memory",
		Command:   verifyMemoryCmd,
		Timeout:   r.Config.CommandTimeout,
		Telemetry: telemetry,
	}); err != nil {
		return StepError{Step: "verify_memory", Err: fmt.Errorf("verifying memory state: %w", err)}
	}
	return nil
}

func failStep(res RunResult, err error) RunResult {
	res.Err = err
	var stepErr StepError
	if errors.As(err, &stepErr) {
		res.FailedStep = stepErr.Step
	}
	return res
}
