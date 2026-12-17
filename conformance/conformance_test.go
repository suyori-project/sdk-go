package conformance_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/suyori-project/sdk-go/conformance"
	commonv1 "github.com/suyori-project/sdk-go/gen/suyori/common/v1"
	pluginv1 "github.com/suyori-project/sdk-go/gen/suyori/plugin/v1"
	"github.com/suyori-project/sdk-go/gen/suyori/plugin/v1/pluginv1connect"
	"github.com/suyori-project/sdk-go/plugin"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type conformantPlugin struct {
	plugin.BaseLifecycle
	manifest *pluginv1.PluginManifest
}

func (p *conformantPlugin) Manifest() *pluginv1.PluginManifest {
	return p.manifest
}

func (*conformantPlugin) HealthCheck(context.Context) (plugin.HealthReport, error) {
	return plugin.Healthy("ready").WithDetail("mode", "test"), nil
}

func (*conformantPlugin) RateLimits(context.Context) ([]*pluginv1.RateLimitBucket, error) {
	return []*pluginv1.RateLimitBucket{
		{
			BucketName: "default",
			Limit:      60,
			Remaining:  59,
			ResetAt:    timestamppb.New(time.Now().Add(time.Minute)),
		},
	}, nil
}

func TestAssertPluginConformancePasses(t *testing.T) {
	t.Parallel()

	manifest, err := plugin.NewManifestBuilder("conformance-sample", "Conformance Sample", "1.0.0", "MIT OR Apache-2.0").
		Category(pluginv1.PluginCategory_PLUGIN_CATEGORY_CATALOG).
		Domain(commonv1.MediaDomain_MEDIA_DOMAIN_MOVIE).
		Build()
	if err != nil {
		t.Fatalf("build manifest: %v", err)
	}

	srv := plugin.NewServer(&conformantPlugin{manifest: manifest})
	report := conformance.AssertPluginConformance(t, srv.Handler())

	if report.Manifest.GetId() != "conformance-sample" {
		t.Fatalf("report manifest id = %q, want conformance-sample", report.Manifest.GetId())
	}
	if report.Health.GetState() != commonv1.HealthState_HEALTH_STATE_HEALTHY {
		t.Fatalf("report health state = %v, want HEALTHY", report.Health.GetState())
	}
	if !report.ConfigValidation.GetValid() {
		t.Fatal("report config validation = false, want true")
	}
	if len(report.RateLimits.GetBuckets()) != 1 {
		t.Fatalf("report rate limit buckets = %d, want 1", len(report.RateLimits.GetBuckets()))
	}
}

func TestCheckPluginConformanceURLOverH2CGRPC(t *testing.T) {
	t.Parallel()

	manifest, err := plugin.NewManifestBuilder("h2c-plugin", "H2C Plugin", "0.1.0", "Apache-2.0").
		Category(pluginv1.PluginCategory_PLUGIN_CATEGORY_NOTIFICATIONS).
		Build()
	if err != nil {
		t.Fatalf("build manifest: %v", err)
	}

	ts := httptest.NewUnstartedServer(plugin.NewServer(&conformantPlugin{manifest: manifest}).Handler())
	protocols := new(http.Protocols)
	protocols.SetHTTP1(true)
	protocols.SetUnencryptedHTTP2(true)
	ts.Config.Protocols = protocols
	ts.Start()
	defer ts.Close()

	report, err := conformance.CheckPluginConformanceURL(
		t.Context(),
		plugin.NewH2CClient(),
		ts.URL,
		connect.WithGRPC(),
	)
	if err != nil {
		t.Fatalf("CheckPluginConformanceURL(h2c gRPC) error = %v", err)
	}
	if report.Manifest.GetId() != "h2c-plugin" {
		t.Fatalf("got id %q, want h2c-plugin", report.Manifest.GetId())
	}
}

type brokenPluginHandler struct {
	manifest   *pluginv1.PluginManifest
	healthResp *pluginv1.HealthCheckResponse
	configResp *pluginv1.ValidateConfigResponse
	rateResp   *pluginv1.GetRateLimitStatusResponse
}

func (b *brokenPluginHandler) GetManifest(
	context.Context,
	*connect.Request[pluginv1.GetManifestRequest],
) (*connect.Response[pluginv1.GetManifestResponse], error) {
	return connect.NewResponse(&pluginv1.GetManifestResponse{Manifest: b.manifest}), nil
}

func (b *brokenPluginHandler) HealthCheck(
	context.Context,
	*connect.Request[pluginv1.HealthCheckRequest],
) (*connect.Response[pluginv1.HealthCheckResponse], error) {
	return connect.NewResponse(b.healthResp), nil
}

func (b *brokenPluginHandler) ValidateConfig(
	context.Context,
	*connect.Request[pluginv1.ValidateConfigRequest],
) (*connect.Response[pluginv1.ValidateConfigResponse], error) {
	return connect.NewResponse(b.configResp), nil
}

func (b *brokenPluginHandler) GetRateLimitStatus(
	context.Context,
	*connect.Request[pluginv1.GetRateLimitStatusRequest],
) (*connect.Response[pluginv1.GetRateLimitStatusResponse], error) {
	return connect.NewResponse(b.rateResp), nil
}

func validManifestFixture(t *testing.T) *pluginv1.PluginManifest {
	t.Helper()
	m, err := plugin.NewManifestBuilder("valid-fixture", "Valid Fixture", "1.0.0", "MIT").
		Category(pluginv1.PluginCategory_PLUGIN_CATEGORY_LIBRARY).
		Build()
	if err != nil {
		t.Fatalf("build valid fixture: %v", err)
	}
	return m
}

func TestCheckPluginConformanceRejectsViolations(t *testing.T) {
	t.Parallel()

	newValidBroken := func() *brokenPluginHandler {
		return &brokenPluginHandler{
			manifest: validManifestFixture(t),
			healthResp: &pluginv1.HealthCheckResponse{
				State:     commonv1.HealthState_HEALTH_STATE_HEALTHY,
				Message:   "ok",
				CheckedAt: timestamppb.Now(),
			},
			configResp: &pluginv1.ValidateConfigResponse{Valid: true},
			rateResp:   &pluginv1.GetRateLimitStatusResponse{},
		}
	}

	if _, err := conformance.CheckPluginConformance(t.Context(), nil); err == nil {
		t.Fatal("nil handler passed conformance, want error")
	}

	if _, err := conformance.CheckPluginConformance(t.Context(), http.NewServeMux()); err == nil {
		t.Fatal("empty mux passed conformance, want error")
	}

	cases := []struct {
		name   string
		mutate func(h *brokenPluginHandler)
	}{
		{
			name:   "nil manifest",
			mutate: func(h *brokenPluginHandler) { h.manifest = nil },
		},
		{
			name:   "invalid manifest contract version",
			mutate: func(h *brokenPluginHandler) { h.manifest.ContractVersion = "v99" },
		},
		{
			name:   "unspecified health state",
			mutate: func(h *brokenPluginHandler) { h.healthResp.State = commonv1.HealthState_HEALTH_STATE_UNSPECIFIED },
		},
		{
			name:   "missing checked_at timestamp",
			mutate: func(h *brokenPluginHandler) { h.healthResp.CheckedAt = nil },
		},
		{
			name: "contradictory config validation",
			mutate: func(h *brokenPluginHandler) {
				h.configResp = &pluginv1.ValidateConfigResponse{
					Valid:  true,
					Errors: []string{"invalid field"},
				}
			},
		},
		{
			name: "rate limit bucket empty name",
			mutate: func(h *brokenPluginHandler) {
				h.rateResp = &pluginv1.GetRateLimitStatusResponse{
					Buckets: []*pluginv1.RateLimitBucket{{BucketName: "", Limit: 10, Remaining: 5}},
				}
			},
		},
		{
			name: "rate limit remaining exceeds limit",
			mutate: func(h *brokenPluginHandler) {
				h.rateResp = &pluginv1.GetRateLimitStatusResponse{
					Buckets: []*pluginv1.RateLimitBucket{{BucketName: "burst", Limit: 10, Remaining: 11}},
				}
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			broken := newValidBroken()
			tc.mutate(broken)
			mux := http.NewServeMux()
			mux.Handle(pluginv1connect.NewPluginServiceHandler(broken))
			if _, err := conformance.CheckPluginConformance(t.Context(), mux); err == nil {
				t.Fatalf("case %q passed conformance, want error", tc.name)
			}
		})
	}
}
