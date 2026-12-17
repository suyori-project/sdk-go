package plugin

import (
	"context"
	"errors"
	"maps"
	"slices"

	"connectrpc.com/connect"
	commonv1 "github.com/suyori-project/sdk-go/gen/suyori/common/v1"
	pluginv1 "github.com/suyori-project/sdk-go/gen/suyori/plugin/v1"
	"github.com/suyori-project/sdk-go/gen/suyori/plugin/v1/pluginv1connect"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/structpb"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// HealthReport describes a plugin's live health check result.
type HealthReport struct {
	State   commonv1.HealthState
	Message string
	Details map[string]string
}

// Healthy constructs a healthy status report.
func Healthy(message string) HealthReport {
	return HealthReport{
		State:   commonv1.HealthState_HEALTH_STATE_HEALTHY,
		Message: message,
	}
}

// Degraded constructs a degraded status report.
func Degraded(message string) HealthReport {
	return HealthReport{
		State:   commonv1.HealthState_HEALTH_STATE_DEGRADED,
		Message: message,
	}
}

// Unhealthy constructs an unhealthy status report.
func Unhealthy(message string) HealthReport {
	return HealthReport{
		State:   commonv1.HealthState_HEALTH_STATE_UNHEALTHY,
		Message: message,
	}
}

// WithDetail returns a copy of the report with a non-secret diagnostic detail attached.
func (r HealthReport) WithDetail(key, value string) HealthReport {
	details := maps.Clone(r.Details)
	if details == nil {
		details = make(map[string]string, 1)
	}
	details[key] = value
	r.Details = details
	return r
}

// ConfigValidation summarizes plugin-specific declarative config validation.
type ConfigValidation struct {
	Errors   []string
	Warnings []string
}

// ValidConfig returns a valid ConfigValidation with no errors or warnings.
func ValidConfig() ConfigValidation {
	return ConfigValidation{}
}

// WithError returns a copy of the validation result with an error message appended.
func (v ConfigValidation) WithError(msg string) ConfigValidation {
	v.Errors = append(slices.Clone(v.Errors), msg)
	return v
}

// WithWarning returns a copy of the validation result with a warning message appended.
func (v ConfigValidation) WithWarning(msg string) ConfigValidation {
	v.Warnings = append(slices.Clone(v.Warnings), msg)
	return v
}

// Lifecycle is the ergonomic interface implemented by Suyori plugin authors
// to back the mandatory suyori.plugin.v1.PluginService.
type Lifecycle interface {
	Manifest() *pluginv1.PluginManifest
	HealthCheck(ctx context.Context) (HealthReport, error)
	ValidateConfig(ctx context.Context, cfg *structpb.Struct) (ConfigValidation, error)
	RateLimits(ctx context.Context) ([]*pluginv1.RateLimitBucket, error)
}

// BaseLifecycle provides default no-op implementations of ValidateConfig and RateLimits
// that plugin structs may optionally embed.
type BaseLifecycle struct{}

// ValidateConfig accepts any configuration without errors or warnings.
func (BaseLifecycle) ValidateConfig(context.Context, *structpb.Struct) (ConfigValidation, error) {
	return ValidConfig(), nil
}

// RateLimits reports no rate-limit buckets by default.
func (BaseLifecycle) RateLimits(context.Context) ([]*pluginv1.RateLimitBucket, error) {
	return nil, nil
}

type lifecycleHandler struct {
	lifecycle Lifecycle
}

// NewLifecycleHandler adapts a Lifecycle implementation to pluginv1connect.PluginServiceHandler.
func NewLifecycleHandler(l Lifecycle) pluginv1connect.PluginServiceHandler {
	return &lifecycleHandler{lifecycle: l}
}

func (h *lifecycleHandler) GetManifest(
	_ context.Context,
	_ *connect.Request[pluginv1.GetManifestRequest],
) (*connect.Response[pluginv1.GetManifestResponse], error) {
	if h.lifecycle == nil {
		return nil, connect.NewError(connect.CodeInternal, errors.New("plugin lifecycle handler is nil"))
	}
	manifest := h.lifecycle.Manifest()
	if manifest == nil {
		return nil, connect.NewError(connect.CodeInternal, errors.New("plugin manifest is nil"))
	}
	return connect.NewResponse(&pluginv1.GetManifestResponse{
		Manifest: proto.CloneOf(manifest),
	}), nil
}

func (h *lifecycleHandler) HealthCheck(
	ctx context.Context,
	_ *connect.Request[pluginv1.HealthCheckRequest],
) (*connect.Response[pluginv1.HealthCheckResponse], error) {
	if h.lifecycle == nil {
		return nil, connect.NewError(connect.CodeInternal, errors.New("plugin lifecycle handler is nil"))
	}
	report, err := h.lifecycle.HealthCheck(ctx)
	if err != nil {
		return nil, toConnectError(err)
	}
	return connect.NewResponse(&pluginv1.HealthCheckResponse{
		State:     report.State,
		Message:   report.Message,
		CheckedAt: timestamppb.Now(),
		Details:   maps.Clone(report.Details),
	}), nil
}

func (h *lifecycleHandler) ValidateConfig(
	ctx context.Context,
	req *connect.Request[pluginv1.ValidateConfigRequest],
) (*connect.Response[pluginv1.ValidateConfigResponse], error) {
	if h.lifecycle == nil {
		return nil, connect.NewError(connect.CodeInternal, errors.New("plugin lifecycle handler is nil"))
	}
	var cfg *structpb.Struct
	if req != nil && req.Msg != nil {
		cfg = req.Msg.GetConfig()
	}
	result, err := h.lifecycle.ValidateConfig(ctx, cfg)
	if err != nil {
		return nil, toConnectError(err)
	}
	return connect.NewResponse(&pluginv1.ValidateConfigResponse{
		Valid:    len(result.Errors) == 0,
		Errors:   slices.Clone(result.Errors),
		Warnings: slices.Clone(result.Warnings),
	}), nil
}

func (h *lifecycleHandler) GetRateLimitStatus(
	ctx context.Context,
	_ *connect.Request[pluginv1.GetRateLimitStatusRequest],
) (*connect.Response[pluginv1.GetRateLimitStatusResponse], error) {
	if h.lifecycle == nil {
		return nil, connect.NewError(connect.CodeInternal, errors.New("plugin lifecycle handler is nil"))
	}
	buckets, err := h.lifecycle.RateLimits(ctx)
	if err != nil {
		return nil, toConnectError(err)
	}
	cloned := make([]*pluginv1.RateLimitBucket, 0, len(buckets))
	for _, b := range buckets {
		if b != nil {
			cloned = append(cloned, proto.CloneOf(b))
		}
	}
	return connect.NewResponse(&pluginv1.GetRateLimitStatusResponse{
		Buckets: cloned,
	}), nil
}

func toConnectError(err error) error {
	var connectErr *connect.Error
	if errors.As(err, &connectErr) {
		return connectErr
	}
	return connect.NewError(connect.CodeInternal, err)
}
