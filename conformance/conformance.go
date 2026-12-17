// Package conformance provides a live ConnectRPC contract conformance harness
// verifying mandatory suyori.plugin.v1.PluginService invariants over httptest.Server.
package conformance

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	commonv1 "github.com/suyori-project/sdk-go/gen/suyori/common/v1"
	pluginv1 "github.com/suyori-project/sdk-go/gen/suyori/plugin/v1"
	"github.com/suyori-project/sdk-go/gen/suyori/plugin/v1/pluginv1connect"
	"github.com/suyori-project/sdk-go/plugin"
)

const defaultConformanceTimeout = 30 * time.Second

// Report holds the responses captured during a successful conformance run.
type Report struct {
	Manifest         *pluginv1.PluginManifest
	Health           *pluginv1.HealthCheckResponse
	ConfigValidation *pluginv1.ValidateConfigResponse
	RateLimits       *pluginv1.GetRateLimitStatusResponse
}

// AssertPluginConformance runs mandatory PluginService conformance checks against
// handler using a live httptest.NewServer and fails t immediately if any invariant fails.
func AssertPluginConformance(t testing.TB, handler http.Handler) *Report {
	t.Helper()

	ctx, cancel := context.WithTimeout(t.Context(), defaultConformanceTimeout)
	defer cancel()

	report, err := CheckPluginConformance(ctx, handler)
	if err != nil {
		t.Fatalf("plugin conformance failed: %v", err)
	}
	return report
}

// CheckPluginConformance spins up an httptest.Server serving handler (with both
// HTTP/1.1 and unencrypted HTTP/2 h2c enabled) and executes live GetManifest,
// HealthCheck, ValidateConfig, and GetRateLimitStatus ConnectRPC round-trips.
func CheckPluginConformance(ctx context.Context, handler http.Handler) (*Report, error) {
	if handler == nil {
		return nil, errors.New("conformance handler must not be nil")
	}

	srv := httptest.NewUnstartedServer(handler)
	protocols := new(http.Protocols)
	protocols.SetHTTP1(true)
	protocols.SetUnencryptedHTTP2(true)
	srv.Config.Protocols = protocols
	srv.Start()
	defer srv.Close()

	return CheckPluginConformanceURL(ctx, srv.Client(), srv.URL)
}

// CheckPluginConformanceURL executes mandatory PluginService conformance assertions
// against an already-running ConnectRPC endpoint at baseURL.
func CheckPluginConformanceURL(
	ctx context.Context,
	httpClient connect.HTTPClient,
	baseURL string,
	opts ...connect.ClientOption,
) (*Report, error) {
	if httpClient == nil {
		httpClient = http.DefaultClient
	}
	if strings.TrimSpace(baseURL) == "" {
		return nil, errors.New("conformance baseURL must not be empty")
	}

	client := pluginv1connect.NewPluginServiceClient(httpClient, baseURL, opts...)

	// 1. GetManifest
	manifestResp, err := client.GetManifest(ctx, connect.NewRequest(&pluginv1.GetManifestRequest{}))
	if err != nil {
		return nil, fmt.Errorf("GetManifest RPC failed: %w", err)
	}
	manifest := manifestResp.Msg.GetManifest()
	if manifest == nil {
		return nil, errors.New("GetManifest returned empty manifest")
	}
	if err := plugin.ValidateManifest(manifest); err != nil {
		return nil, fmt.Errorf("GetManifest validation failed: %w", err)
	}

	// 2. HealthCheck
	healthResp, err := client.HealthCheck(ctx, connect.NewRequest(&pluginv1.HealthCheckRequest{}))
	if err != nil {
		return nil, fmt.Errorf("HealthCheck RPC failed: %w", err)
	}
	health := healthResp.Msg
	if health.GetState() == commonv1.HealthState_HEALTH_STATE_UNSPECIFIED {
		return nil, errors.New("HealthCheck returned HEALTH_STATE_UNSPECIFIED")
	}
	if _, ok := commonv1.HealthState_name[int32(health.GetState())]; !ok {
		return nil, fmt.Errorf("HealthCheck returned unknown health state %d", health.GetState())
	}
	if health.GetCheckedAt() == nil || !health.GetCheckedAt().IsValid() {
		return nil, errors.New("HealthCheck must populate a valid checked_at timestamp")
	}

	// 3. ValidateConfig
	validateResp, err := client.ValidateConfig(ctx, connect.NewRequest(&pluginv1.ValidateConfigRequest{}))
	if err != nil {
		return nil, fmt.Errorf("ValidateConfig RPC failed: %w", err)
	}
	validation := validateResp.Msg
	if validation.GetValid() && len(validation.GetErrors()) > 0 {
		return nil, errors.New("ValidateConfig returned valid=true alongside non-empty errors")
	}

	// 4. GetRateLimitStatus
	rateResp, err := client.GetRateLimitStatus(ctx, connect.NewRequest(&pluginv1.GetRateLimitStatusRequest{}))
	if err != nil {
		return nil, fmt.Errorf("GetRateLimitStatus RPC failed: %w", err)
	}
	for i, bucket := range rateResp.Msg.GetBuckets() {
		if strings.TrimSpace(bucket.GetBucketName()) == "" {
			return nil, fmt.Errorf("GetRateLimitStatus bucket[%d] has empty bucket_name", i)
		}
		if bucket.GetLimit() > 0 && bucket.GetRemaining() > bucket.GetLimit() {
			return nil, fmt.Errorf(
				"GetRateLimitStatus bucket %q remaining (%d) exceeds limit (%d)",
				bucket.GetBucketName(),
				bucket.GetRemaining(),
				bucket.GetLimit(),
			)
		}
	}

	return &Report{
		Manifest:         manifest,
		Health:           health,
		ConfigValidation: validation,
		RateLimits:       rateResp.Msg,
	}, nil
}
