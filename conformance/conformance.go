// Package conformance provides a live ConnectRPC contract conformance harness
// verifying mandatory suyori.plugin.v1.PluginService invariants over httptest.Server.
package conformance

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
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
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

const defaultConformanceTimeout = 30 * time.Second

// Report holds the responses captured during a successful conformance run.
type Report struct {
	Manifest         *pluginv1.PluginManifest
	Health           *pluginv1.HealthCheckResponse
	ConfigValidation *pluginv1.ValidateConfigResponse
	RateLimits       *pluginv1.GetRateLimitStatusResponse
	CategoryResults  map[pluginv1.PluginCategory]CategoryCheckResult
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

	report, err := CheckPluginConformanceURL(ctx, srv.Client(), srv.URL)
	if err != nil {
		return nil, err
	}
	if err := CheckWireSemantics(ctx, srv.Client(), srv.URL); err != nil {
		return nil, err
	}
	return report, nil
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

	catResults, err := checkCategories(ctx, httpClient, baseURL, manifest, opts)
	if err != nil {
		return nil, err
	}

	return &Report{
		Manifest:         manifest,
		Health:           health,
		ConfigValidation: validation,
		RateLimits:       rateResp.Msg,
		CategoryResults:  catResults,
	}, nil
}

// CheckWireSemantics verifies ConnectRPC binary Protobuf (application/proto),
// ProtoJSON (application/json), unknown-procedure 404/unimplemented, and
// unsupported-media-type HTTP 415 wire semantics on PluginService.GetManifest.
func CheckWireSemantics(ctx context.Context, httpClient *http.Client, baseURL string) error {
	if httpClient == nil {
		httpClient = http.DefaultClient
	}
	normalized := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if normalized == "" {
		return errors.New("conformance baseURL must not be empty")
	}

	manifestURL := normalized + pluginv1connect.PluginServiceGetManifestProcedure

	// 1. Binary Protobuf (application/proto) round-trip.
	protoBody, protoCT, status, err := postRaw(ctx, httpClient, manifestURL, "application/proto", nil)
	if err != nil {
		return fmt.Errorf("application/proto GetManifest request failed: %w", err)
	}
	if status != http.StatusOK {
		return fmt.Errorf("application/proto GetManifest status = %d, want 200", status)
	}
	if !strings.HasPrefix(protoCT, "application/proto") {
		return fmt.Errorf("application/proto GetManifest Content-Type = %q, want application/proto", protoCT)
	}
	var protoResp pluginv1.GetManifestResponse
	if err := proto.Unmarshal(protoBody, &protoResp); err != nil {
		return fmt.Errorf("application/proto GetManifest unmarshal failed: %w", err)
	}
	if err := plugin.ValidateManifest(protoResp.GetManifest()); err != nil {
		return fmt.Errorf("application/proto GetManifest invalid manifest: %w", err)
	}

	// 2. ProtoJSON (application/json) round-trip.
	jsonBody, jsonCT, status, err := postRaw(ctx, httpClient, manifestURL, "application/json", []byte("{}"))
	if err != nil {
		return fmt.Errorf("application/json GetManifest request failed: %w", err)
	}
	if status != http.StatusOK {
		return fmt.Errorf("application/json GetManifest status = %d, want 200", status)
	}
	if !strings.HasPrefix(jsonCT, "application/json") {
		return fmt.Errorf("application/json GetManifest Content-Type = %q, want application/json", jsonCT)
	}
	var jsonResp pluginv1.GetManifestResponse
	if err := protojson.Unmarshal(jsonBody, &jsonResp); err != nil {
		return fmt.Errorf("application/json GetManifest unmarshal failed: %w", err)
	}
	if err := plugin.ValidateManifest(jsonResp.GetManifest()); err != nil {
		return fmt.Errorf("application/json GetManifest invalid manifest: %w", err)
	}

	// 3. Unknown procedure returns HTTP 404 (and unimplemented code if JSON envelope).
	unknownURL := normalized + "/suyori.plugin.v1.PluginService/DoesNotExist"
	unkBody, unkCT, status, err := postRaw(ctx, httpClient, unknownURL, "application/json", []byte("{}"))
	if err != nil {
		return fmt.Errorf("unknown procedure request failed: %w", err)
	}
	if status != http.StatusNotFound {
		return fmt.Errorf("unknown procedure status = %d, want 404", status)
	}
	if strings.HasPrefix(unkCT, "application/json") && len(bytes.TrimSpace(unkBody)) > 0 {
		var envelope struct {
			Code string `json:"code"`
		}
		if err := json.Unmarshal(unkBody, &envelope); err == nil && envelope.Code != "" && envelope.Code != "unimplemented" {
			return fmt.Errorf("unknown procedure error code = %q, want unimplemented", envelope.Code)
		}
	}

	// 4. Unsupported Content-Type returns HTTP 415.
	_, _, status, err = postRaw(ctx, httpClient, manifestURL, "text/plain", []byte("invalid"))
	if err != nil {
		return fmt.Errorf("text/plain GetManifest request failed: %w", err)
	}
	if status != http.StatusUnsupportedMediaType {
		return fmt.Errorf("text/plain GetManifest status = %d, want 415", status)
	}
	return nil
}

func postRaw(ctx context.Context, httpClient *http.Client, url, contentType string, body []byte) ([]byte, string, int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return nil, "", 0, err
	}
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("Connect-Protocol-Version", "1")
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, "", 0, err
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, "", resp.StatusCode, err
	}
	return data, resp.Header.Get("Content-Type"), resp.StatusCode, nil
}
