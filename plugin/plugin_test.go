package plugin_test

import (
	"context"
	"errors"
	"net"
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
	"google.golang.org/protobuf/types/known/structpb"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func TestManifestBuilder(t *testing.T) {
	t.Parallel()

	builder := plugin.NewManifestBuilder("metadata_sample", "Sample Metadata Plugin", "1.2.3-rc.1+build.7", "MIT OR Apache-2.0").
		Category(pluginv1.PluginCategory_PLUGIN_CATEGORY_METADATA, pluginv1.PluginCategory_PLUGIN_CATEGORY_METADATA).
		Category(pluginv1.PluginCategory_PLUGIN_CATEGORY_MAPPING).
		Domain(commonv1.MediaDomain_MEDIA_DOMAIN_ANIME, commonv1.MediaDomain_MEDIA_DOMAIN_ANIME, commonv1.MediaDomain_MEDIA_DOMAIN_SHOW).
		EgressHost("api.example.test", "api.example.test", "cdn.example.test").
		SupportsBatching(true)

	manifest, err := builder.Build()
	if err != nil {
		t.Fatalf("Build() error = %v", err)
	}

	if manifest.GetId() != "metadata_sample" {
		t.Errorf("id = %q, want metadata_sample", manifest.GetId())
	}
	if manifest.GetContractVersion() != plugin.ContractVersion {
		t.Errorf("contract_version = %q, want %q", manifest.GetContractVersion(), plugin.ContractVersion)
	}
	if len(manifest.GetCategories()) != 2 {
		t.Errorf("categories len = %d, want 2 (deduplicated)", len(manifest.GetCategories()))
	}
	if len(manifest.GetSupportedDomains()) != 2 {
		t.Errorf("supported_domains len = %d, want 2 (deduplicated)", len(manifest.GetSupportedDomains()))
	}
	if len(manifest.GetEgressHostsHint()) != 2 {
		t.Errorf("egress_hosts_hint len = %d, want 2 (deduplicated)", len(manifest.GetEgressHostsHint()))
	}
	if !manifest.GetSupportsBatching() {
		t.Error("supports_batching = false, want true")
	}

	// Mutating returned manifest must not affect future Build() calls.
	manifest.Name = "mutated"
	second, err := builder.Build()
	if err != nil {
		t.Fatalf("second Build() error = %v", err)
	}
	if second.GetName() != "Sample Metadata Plugin" {
		t.Errorf("second Build() name = %q, want original", second.GetName())
	}
}

func TestManifestValidationErrors(t *testing.T) {
	t.Parallel()

	longValidID := "a" + strings.Repeat("b", 62) // 63 chars
	tooLongID := "a" + strings.Repeat("b", 63)   // 64 chars

	if err := plugin.ValidateIdentifier("ab"); err != nil {
		t.Errorf("ValidateIdentifier(ab) error = %v", err)
	}
	if err := plugin.ValidateIdentifier(longValidID); err != nil {
		t.Errorf("ValidateIdentifier(63 chars) error = %v", err)
	}

	cases := []struct {
		name    string
		builder func() (*pluginv1.PluginManifest, error)
	}{
		{
			name: "id too short",
			builder: func() (*pluginv1.PluginManifest, error) {
				return plugin.NewManifestBuilder("a", "Name", "0.1.0", "MIT").
					Category(pluginv1.PluginCategory_PLUGIN_CATEGORY_METADATA).Build()
			},
		},
		{
			name: "id too long",
			builder: func() (*pluginv1.PluginManifest, error) {
				return plugin.NewManifestBuilder(tooLongID, "Name", "0.1.0", "MIT").
					Category(pluginv1.PluginCategory_PLUGIN_CATEGORY_METADATA).Build()
			},
		},
		{
			name: "id starts with digit",
			builder: func() (*pluginv1.PluginManifest, error) {
				return plugin.NewManifestBuilder("1plugin", "Name", "0.1.0", "MIT").
					Category(pluginv1.PluginCategory_PLUGIN_CATEGORY_METADATA).Build()
			},
		},
		{
			name: "id uppercase",
			builder: func() (*pluginv1.PluginManifest, error) {
				return plugin.NewManifestBuilder("MyPlugin", "Name", "0.1.0", "MIT").
					Category(pluginv1.PluginCategory_PLUGIN_CATEGORY_METADATA).Build()
			},
		},
		{
			name: "id illegal dot",
			builder: func() (*pluginv1.PluginManifest, error) {
				return plugin.NewManifestBuilder("my.plugin", "Name", "0.1.0", "MIT").
					Category(pluginv1.PluginCategory_PLUGIN_CATEGORY_METADATA).Build()
			},
		},
		{
			name: "empty name",
			builder: func() (*pluginv1.PluginManifest, error) {
				return plugin.NewManifestBuilder("valid-id", "   ", "0.1.0", "MIT").
					Category(pluginv1.PluginCategory_PLUGIN_CATEGORY_METADATA).Build()
			},
		},
		{
			name: "semver with v prefix",
			builder: func() (*pluginv1.PluginManifest, error) {
				return plugin.NewManifestBuilder("valid-id", "Name", "v0.1.0", "MIT").
					Category(pluginv1.PluginCategory_PLUGIN_CATEGORY_METADATA).Build()
			},
		},
		{
			name: "semver missing patch",
			builder: func() (*pluginv1.PluginManifest, error) {
				return plugin.NewManifestBuilder("valid-id", "Name", "1.0", "MIT").
					Category(pluginv1.PluginCategory_PLUGIN_CATEGORY_METADATA).Build()
			},
		},
		{
			name: "semver leading zero",
			builder: func() (*pluginv1.PluginManifest, error) {
				return plugin.NewManifestBuilder("valid-id", "Name", "01.2.3", "MIT").
					Category(pluginv1.PluginCategory_PLUGIN_CATEGORY_METADATA).Build()
			},
		},
		{
			name: "empty license",
			builder: func() (*pluginv1.PluginManifest, error) {
				return plugin.NewManifestBuilder("valid-id", "Name", "0.1.0", " ").
					Category(pluginv1.PluginCategory_PLUGIN_CATEGORY_METADATA).Build()
			},
		},
		{
			name: "no categories",
			builder: func() (*pluginv1.PluginManifest, error) {
				return plugin.NewManifestBuilder("valid-id", "Name", "0.1.0", "MIT").Build()
			},
		},
		{
			name: "unspecified category",
			builder: func() (*pluginv1.PluginManifest, error) {
				return plugin.NewManifestBuilder("valid-id", "Name", "0.1.0", "MIT").
					Category(pluginv1.PluginCategory_PLUGIN_CATEGORY_UNSPECIFIED).Build()
			},
		},
		{
			name: "unspecified domain",
			builder: func() (*pluginv1.PluginManifest, error) {
				return plugin.NewManifestBuilder("valid-id", "Name", "0.1.0", "MIT").
					Category(pluginv1.PluginCategory_PLUGIN_CATEGORY_METADATA).
					Domain(commonv1.MediaDomain_MEDIA_DOMAIN_UNSPECIFIED).Build()
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := tc.builder(); err == nil {
				t.Fatalf("Build() succeeded for %q, want error", tc.name)
			}
		})
	}

	// Direct ValidateManifest checks for contract_version and nil.
	if err := plugin.ValidateManifest(nil); err == nil {
		t.Error("ValidateManifest(nil) succeeded, want error")
	}
	wrongContract := &pluginv1.PluginManifest{
		Id:              "sample-plugin",
		Name:            "Sample",
		Version:         "0.1.0",
		ContractVersion: "v2",
		LicenseSpdx:     "MIT",
		Categories:      []pluginv1.PluginCategory{pluginv1.PluginCategory_PLUGIN_CATEGORY_METADATA},
	}
	if err := plugin.ValidateManifest(wrongContract); err == nil {
		t.Error("ValidateManifest(v2) succeeded, want error")
	}
}

type samplePlugin struct {
	manifest  *pluginv1.PluginManifest
	healthErr error
	configErr error
	rateErr   error
	resetAt   *timestamppb.Timestamp
}

func (p *samplePlugin) Manifest() *pluginv1.PluginManifest {
	return p.manifest
}

func (p *samplePlugin) HealthCheck(context.Context) (plugin.HealthReport, error) {
	if p.healthErr != nil {
		return plugin.HealthReport{}, p.healthErr
	}
	return plugin.Healthy("upstream reachable").WithDetail("upstream", "ok"), nil
}

func (p *samplePlugin) ValidateConfig(_ context.Context, cfg *structpb.Struct) (plugin.ConfigValidation, error) {
	if p.configErr != nil {
		return plugin.ConfigValidation{}, p.configErr
	}
	if cfg != nil {
		if v, ok := cfg.GetFields()["api_base_url"]; ok && strings.HasPrefix(v.GetStringValue(), "http://") {
			return plugin.ValidConfig().
				WithError("api_base_url must use https").
				WithWarning("plaintext endpoint rejected"), nil
		}
	}
	return plugin.ValidConfig().WithWarning("using default timeout"), nil
}

func (p *samplePlugin) RateLimits(context.Context) ([]*pluginv1.RateLimitBucket, error) {
	if p.rateErr != nil {
		return nil, p.rateErr
	}
	return []*pluginv1.RateLimitBucket{
		{
			BucketName: "api-default",
			Limit:      100,
			Remaining:  87,
			ResetAt:    p.resetAt,
		},
	}, nil
}

type sampleMetadataHandler struct {
	pluginv1connect.UnimplementedMetadataPluginServiceHandler
}

func (*sampleMetadataHandler) GetMetadataCapabilities(
	context.Context,
	*connect.Request[pluginv1.GetMetadataCapabilitiesRequest],
) (*connect.Response[pluginv1.GetMetadataCapabilitiesResponse], error) {
	return connect.NewResponse(&pluginv1.GetMetadataCapabilitiesResponse{
		Capabilities: &pluginv1.MetadataCapabilities{
			SupportedDomains: []commonv1.MediaDomain{commonv1.MediaDomain_MEDIA_DOMAIN_ANIME},
			SupportsEpisodes: true,
			SupportsSearch:   true,
			MaxBatchSize:     50,
		},
	}), nil
}

func TestServerLifecycleCategoryHandlersH2CAndShutdown(t *testing.T) {
	t.Parallel()

	manifest, err := plugin.NewManifestBuilder("sample-meta", "Sample Metadata", "0.2.0", "MIT OR Apache-2.0").
		Category(pluginv1.PluginCategory_PLUGIN_CATEGORY_METADATA).
		Domain(commonv1.MediaDomain_MEDIA_DOMAIN_ANIME).
		Build()
	if err != nil {
		t.Fatalf("build manifest: %v", err)
	}

	srv := plugin.NewServer(&samplePlugin{
		manifest: manifest,
		resetAt:  timestamppb.New(time.Now().Add(time.Minute)),
	}).Handle(pluginv1connect.NewMetadataPluginServiceHandler(&sampleMetadataHandler{}))

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}

	serveErrCh := make(chan error, 1)
	go func() {
		serveErrCh <- srv.Serve(ln)
	}()

	baseURL := "http://" + ln.Addr().String()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()

	// 1. Test over HTTP/1.1 Connect protocol.
	http1Client := pluginv1connect.NewPluginServiceClient(http.DefaultClient, baseURL)
	mResp, err := http1Client.GetManifest(ctx, connect.NewRequest(&pluginv1.GetManifestRequest{}))
	if err != nil {
		t.Fatalf("HTTP/1.1 GetManifest() error = %v", err)
	}
	if mResp.Msg.GetManifest().GetId() != "sample-meta" {
		t.Fatalf("manifest id = %q, want sample-meta", mResp.Msg.GetManifest().GetId())
	}

	// 2. Test over cleartext HTTP/2 (h2c) with gRPC protocol + category handler.
	h2cHTTP := plugin.NewH2CClient()
	h2cPluginClient := pluginv1connect.NewPluginServiceClient(h2cHTTP, baseURL, connect.WithGRPC())

	healthResp, err := h2cPluginClient.HealthCheck(ctx, connect.NewRequest(&pluginv1.HealthCheckRequest{}))
	if err != nil {
		t.Fatalf("h2c gRPC HealthCheck() error = %v", err)
	}
	if healthResp.Msg.GetState() != commonv1.HealthState_HEALTH_STATE_HEALTHY {
		t.Fatalf("health state = %v, want HEALTHY", healthResp.Msg.GetState())
	}
	if healthResp.Msg.GetDetails()["upstream"] != "ok" {
		t.Fatalf("health details = %v, want upstream=ok", healthResp.Msg.GetDetails())
	}

	// ValidateConfig with invalid struct config.
	badCfg, err := structpb.NewStruct(map[string]any{"api_base_url": "http://insecure.example"})
	if err != nil {
		t.Fatalf("structpb.NewStruct: %v", err)
	}
	valResp, err := h2cPluginClient.ValidateConfig(ctx, connect.NewRequest(&pluginv1.ValidateConfigRequest{
		Config: badCfg,
	}))
	if err != nil {
		t.Fatalf("ValidateConfig() error = %v", err)
	}
	if valResp.Msg.GetValid() || len(valResp.Msg.GetErrors()) != 1 || len(valResp.Msg.GetWarnings()) != 1 {
		t.Fatalf("unexpected ValidateConfig response: valid=%v errors=%v warnings=%v",
			valResp.Msg.GetValid(), valResp.Msg.GetErrors(), valResp.Msg.GetWarnings())
	}

	// RateLimits check.
	rlResp, err := h2cPluginClient.GetRateLimitStatus(ctx, connect.NewRequest(&pluginv1.GetRateLimitStatusRequest{}))
	if err != nil {
		t.Fatalf("GetRateLimitStatus() error = %v", err)
	}
	if len(rlResp.Msg.GetBuckets()) != 1 || rlResp.Msg.GetBuckets()[0].GetBucketName() != "api-default" {
		t.Fatalf("unexpected rate limit buckets: %v", rlResp.Msg.GetBuckets())
	}

	// Category service registered on same server over h2c.
	metaClient := pluginv1connect.NewMetadataPluginServiceClient(h2cHTTP, baseURL, connect.WithGRPC())
	capResp, err := metaClient.GetMetadataCapabilities(ctx, connect.NewRequest(&pluginv1.GetMetadataCapabilitiesRequest{}))
	if err != nil {
		t.Fatalf("GetMetadataCapabilities() error = %v", err)
	}
	if !capResp.Msg.GetCapabilities().GetSupportsEpisodes() || !capResp.Msg.GetCapabilities().GetSupportsSearch() || capResp.Msg.GetCapabilities().GetMaxBatchSize() != 50 {
		t.Fatalf("unexpected metadata capabilities: %+v", capResp.Msg)
	}

	// Verify actual HTTP/2 protocol version negotiated over h2c.
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+pluginv1connect.PluginServiceGetManifestProcedure, strings.NewReader(`{}`))
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	rawResp, err := h2cHTTP.Do(req)
	if err != nil {
		t.Fatalf("h2c raw Do(): %v", err)
	}
	_ = rawResp.Body.Close()
	if rawResp.ProtoMajor != 2 {
		t.Fatalf("h2c response ProtoMajor = %d, want 2", rawResp.ProtoMajor)
	}

	// Graceful shutdown.
	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer shutdownCancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		t.Fatalf("Shutdown() error = %v", err)
	}
	if err := <-serveErrCh; err != nil {
		t.Fatalf("Serve() returned error after graceful Shutdown: %v", err)
	}
}

func TestLifecycleHandlerErrorPropagation(t *testing.T) {
	t.Parallel()

	p := &samplePlugin{
		manifest:  nil,
		healthErr: connect.NewError(connect.CodeUnavailable, errors.New("upstream down")),
		configErr: errors.New("boom"),
		rateErr:   errors.New("quota lookup failed"),
	}
	ts := httptest.NewServer(plugin.NewServer(p).Handler())
	defer ts.Close()

	cli := pluginv1connect.NewPluginServiceClient(ts.Client(), ts.URL)
	ctx := t.Context()

	if _, err := cli.GetManifest(ctx, connect.NewRequest(&pluginv1.GetManifestRequest{})); connect.CodeOf(err) != connect.CodeInternal {
		t.Errorf("nil manifest code = %v, want CodeInternal", connect.CodeOf(err))
	}
	if _, err := cli.HealthCheck(ctx, connect.NewRequest(&pluginv1.HealthCheckRequest{})); connect.CodeOf(err) != connect.CodeUnavailable {
		t.Errorf("health error code = %v, want CodeUnavailable", connect.CodeOf(err))
	}
	if _, err := cli.ValidateConfig(ctx, connect.NewRequest(&pluginv1.ValidateConfigRequest{})); connect.CodeOf(err) != connect.CodeInternal {
		t.Errorf("config error code = %v, want CodeInternal", connect.CodeOf(err))
	}
	if _, err := cli.GetRateLimitStatus(ctx, connect.NewRequest(&pluginv1.GetRateLimitStatusRequest{})); connect.CodeOf(err) != connect.CodeInternal {
		t.Errorf("rate limit error code = %v, want CodeInternal", connect.CodeOf(err))
	}

	// Nil lifecycle handler fails safely with CodeInternal across all 4 RPCs.
	nilTS := httptest.NewServer(plugin.NewServer(nil).Handler())
	defer nilTS.Close()
	nilCli := pluginv1connect.NewPluginServiceClient(nilTS.Client(), nilTS.URL)
	if _, err := nilCli.GetManifest(ctx, connect.NewRequest(&pluginv1.GetManifestRequest{})); connect.CodeOf(err) != connect.CodeInternal {
		t.Errorf("nil lifecycle GetManifest code = %v, want CodeInternal", connect.CodeOf(err))
	}
	if _, err := nilCli.HealthCheck(ctx, connect.NewRequest(&pluginv1.HealthCheckRequest{})); connect.CodeOf(err) != connect.CodeInternal {
		t.Errorf("nil lifecycle HealthCheck code = %v, want CodeInternal", connect.CodeOf(err))
	}
	if _, err := nilCli.ValidateConfig(ctx, connect.NewRequest(&pluginv1.ValidateConfigRequest{})); connect.CodeOf(err) != connect.CodeInternal {
		t.Errorf("nil lifecycle ValidateConfig code = %v, want CodeInternal", connect.CodeOf(err))
	}
	if _, err := nilCli.GetRateLimitStatus(ctx, connect.NewRequest(&pluginv1.GetRateLimitStatusRequest{})); connect.CodeOf(err) != connect.CodeInternal {
		t.Errorf("nil lifecycle GetRateLimitStatus code = %v, want CodeInternal", connect.CodeOf(err))
	}

	// HealthReport constructors preserve immutability and state.
	degraded := plugin.Degraded("high latency").WithDetail("p99_ms", "1200")
	if degraded.State != commonv1.HealthState_HEALTH_STATE_DEGRADED || degraded.Details["p99_ms"] != "1200" {
		t.Errorf("unexpected degraded report: %+v", degraded)
	}
	unhealthy := plugin.Unhealthy("db unreachable")
	if unhealthy.State != commonv1.HealthState_HEALTH_STATE_UNHEALTHY || unhealthy.Message != "db unreachable" {
		t.Errorf("unexpected unhealthy report: %+v", unhealthy)
	}
}
