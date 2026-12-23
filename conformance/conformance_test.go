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

func (p *conformantPlugin) Manifest() *pluginv1.PluginManifest { return p.manifest }

func (*conformantPlugin) HealthCheck(context.Context) (plugin.HealthReport, error) {
	return plugin.Healthy("ready").WithDetail("mode", "test"), nil
}

func (*conformantPlugin) RateLimits(context.Context) ([]*pluginv1.RateLimitBucket, error) {
	return []*pluginv1.RateLimitBucket{{
		BucketName: "default", Limit: 60, Remaining: 59, ResetAt: timestamppb.New(time.Now().Add(time.Minute)),
	}}, nil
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

	srv := plugin.NewServer(&conformantPlugin{manifest: manifest}).
		Handle(pluginv1connect.NewCatalogPluginServiceHandler(stubCatalog{}))
	report := conformance.AssertPluginConformance(t, srv.Handler())

	if report.Manifest.GetId() != "conformance-sample" {
		t.Fatalf("report manifest id = %q, want conformance-sample", report.Manifest.GetId())
	}
	if report.Health.GetState() != commonv1.HealthState_HEALTH_STATE_HEALTHY {
		t.Fatalf("report health state = %v, want HEALTHY", report.Health.GetState())
	}
	if !report.ConfigValidation.GetValid() || len(report.RateLimits.GetBuckets()) != 1 {
		t.Fatalf("unexpected report: valid=%v buckets=%d", report.ConfigValidation.GetValid(), len(report.RateLimits.GetBuckets()))
	}
	if cat := report.CategoryResults[pluginv1.PluginCategory_PLUGIN_CATEGORY_CATALOG]; !cat.Declared {
		t.Fatalf("catalog category result = %+v, want Declared=true", cat)
	}
	if meta := report.CategoryResults[pluginv1.PluginCategory_PLUGIN_CATEGORY_METADATA]; meta.Declared || meta.ErrorCode != connect.CodeUnimplemented {
		t.Fatalf("metadata category result = %+v, want undeclared CodeUnimplemented", meta)
	}
}

func TestCheckPluginConformanceAllSixteenCategories(t *testing.T) {
	t.Parallel()

	builder := plugin.NewManifestBuilder("all-cats", "All Categories", "1.0.0", "MIT OR Apache-2.0")
	var expectedCount int
	for name, num := range pluginv1.PluginCategory_value {
		cat := pluginv1.PluginCategory(num)
		if cat == pluginv1.PluginCategory_PLUGIN_CATEGORY_UNSPECIFIED {
			continue
		}
		expectedCount++
		builder.Category(cat)
		_ = name
	}
	manifest, err := builder.Build()
	if err != nil {
		t.Fatalf("build manifest: %v", err)
	}

	srv := plugin.NewServer(&conformantPlugin{manifest: manifest})
	registerAllCategoryStubs(srv)

	report := conformance.AssertPluginConformance(t, srv.Handler())
	if len(report.CategoryResults) != expectedCount {
		t.Fatalf("probed %d categories, want %d", len(report.CategoryResults), expectedCount)
	}
	for cat, res := range report.CategoryResults {
		if !res.Declared || res.ErrorCode != 0 {
			t.Errorf("category %s result = %+v, want declared success", cat, res)
		}
	}
	if got := report.CategoryResults[pluginv1.PluginCategory_PLUGIN_CATEGORY_SUBTITLES].Procedure; got != pluginv1connect.SubtitlesPluginServiceGetSubtitleCapabilitiesProcedure {
		t.Fatalf("subtitles probe procedure = %q, want %q", got, pluginv1connect.SubtitlesPluginServiceGetSubtitleCapabilitiesProcedure)
	}
	if got := report.CategoryResults[pluginv1.PluginCategory_PLUGIN_CATEGORY_PLAYBACK_ENRICHMENT].Procedure; got != pluginv1connect.PlaybackEnrichmentPluginServiceGetEnrichmentCapabilitiesProcedure {
		t.Fatalf("playback enrichment probe procedure = %q, want %q", got, pluginv1connect.PlaybackEnrichmentPluginServiceGetEnrichmentCapabilitiesProcedure)
	}

	// Verify ProtoJSON client option also passes across all 16 category probes.
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	if _, err := conformance.CheckPluginConformanceURL(t.Context(), ts.Client(), ts.URL, connect.WithProtoJSON()); err != nil {
		t.Fatalf("CheckPluginConformanceURL(ProtoJSON) error = %v", err)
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

	srv := plugin.NewServer(&conformantPlugin{manifest: manifest}).
		Handle(pluginv1connect.NewNotificationsPluginServiceHandler(stubNotifications{}))
	ts := httptest.NewUnstartedServer(srv.Handler())
	protocols := new(http.Protocols)
	protocols.SetHTTP1(true)
	protocols.SetUnencryptedHTTP2(true)
	ts.Config.Protocols = protocols
	ts.Start()
	defer ts.Close()

	report, err := conformance.CheckPluginConformanceURL(t.Context(), plugin.NewH2CClient(), ts.URL, connect.WithGRPC())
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

func (b *brokenPluginHandler) GetManifest(context.Context, *connect.Request[pluginv1.GetManifestRequest]) (*connect.Response[pluginv1.GetManifestResponse], error) {
	return connect.NewResponse(&pluginv1.GetManifestResponse{Manifest: b.manifest}), nil
}

func (b *brokenPluginHandler) HealthCheck(context.Context, *connect.Request[pluginv1.HealthCheckRequest]) (*connect.Response[pluginv1.HealthCheckResponse], error) {
	return connect.NewResponse(b.healthResp), nil
}

func (b *brokenPluginHandler) ValidateConfig(context.Context, *connect.Request[pluginv1.ValidateConfigRequest]) (*connect.Response[pluginv1.ValidateConfigResponse], error) {
	return connect.NewResponse(b.configResp), nil
}

func (b *brokenPluginHandler) GetRateLimitStatus(context.Context, *connect.Request[pluginv1.GetRateLimitStatusRequest]) (*connect.Response[pluginv1.GetRateLimitStatusResponse], error) {
	return connect.NewResponse(b.rateResp), nil
}

func validManifestFixture(t *testing.T, cats ...pluginv1.PluginCategory) *pluginv1.PluginManifest {
	t.Helper()
	if len(cats) == 0 {
		cats = []pluginv1.PluginCategory{pluginv1.PluginCategory_PLUGIN_CATEGORY_LIBRARY}
	}
	m, err := plugin.NewManifestBuilder("valid-fixture", "Valid Fixture", "1.0.0", "MIT").Category(cats...).Build()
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
				State: commonv1.HealthState_HEALTH_STATE_HEALTHY, Message: "ok", CheckedAt: timestamppb.Now(),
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
		mutate func(h *brokenPluginHandler, mux *http.ServeMux)
	}{
		{name: "nil manifest", mutate: func(h *brokenPluginHandler, _ *http.ServeMux) { h.manifest = nil }},
		{name: "invalid manifest contract version", mutate: func(h *brokenPluginHandler, _ *http.ServeMux) { h.manifest.ContractVersion = "v99" }},
		{name: "unspecified health state", mutate: func(h *brokenPluginHandler, _ *http.ServeMux) {
			h.healthResp.State = commonv1.HealthState_HEALTH_STATE_UNSPECIFIED
		}},
		{name: "missing checked_at timestamp", mutate: func(h *brokenPluginHandler, _ *http.ServeMux) { h.healthResp.CheckedAt = nil }},
		{name: "contradictory config validation", mutate: func(h *brokenPluginHandler, _ *http.ServeMux) {
			h.configResp = &pluginv1.ValidateConfigResponse{Valid: true, Errors: []string{"invalid field"}}
		}},
		{name: "rate limit bucket empty name", mutate: func(h *brokenPluginHandler, _ *http.ServeMux) {
			h.rateResp = &pluginv1.GetRateLimitStatusResponse{Buckets: []*pluginv1.RateLimitBucket{{BucketName: "", Limit: 10, Remaining: 5}}}
		}},
		{name: "rate limit remaining exceeds limit", mutate: func(h *brokenPluginHandler, _ *http.ServeMux) {
			h.rateResp = &pluginv1.GetRateLimitStatusResponse{Buckets: []*pluginv1.RateLimitBucket{{BucketName: "burst", Limit: 10, Remaining: 11}}}
		}},
		{name: "declared category handler missing", mutate: func(h *brokenPluginHandler, _ *http.ServeMux) {
			h.manifest = validManifestFixture(t, pluginv1.PluginCategory_PLUGIN_CATEGORY_LIBRARY, pluginv1.PluginCategory_PLUGIN_CATEGORY_METADATA)
		}},
		{name: "declared category returns nil capabilities", mutate: func(h *brokenPluginHandler, mux *http.ServeMux) {
			h.manifest = validManifestFixture(t, pluginv1.PluginCategory_PLUGIN_CATEGORY_LIBRARY, pluginv1.PluginCategory_PLUGIN_CATEGORY_IDENTITY)
			mux.Handle(pluginv1connect.NewIdentityPluginServiceHandler(stubIdentity{nilCaps: true}))
		}},
		{name: "declared subtitles category missing", mutate: func(h *brokenPluginHandler, _ *http.ServeMux) {
			h.manifest = validManifestFixture(t, pluginv1.PluginCategory_PLUGIN_CATEGORY_LIBRARY, pluginv1.PluginCategory_PLUGIN_CATEGORY_SUBTITLES)
		}},
		{name: "declared subtitles category returns nil capabilities", mutate: func(h *brokenPluginHandler, mux *http.ServeMux) {
			h.manifest = validManifestFixture(t, pluginv1.PluginCategory_PLUGIN_CATEGORY_LIBRARY, pluginv1.PluginCategory_PLUGIN_CATEGORY_SUBTITLES)
			mux.Handle(pluginv1connect.NewSubtitlesPluginServiceHandler(stubSubtitles{nilCaps: true}))
		}},
		{name: "declared playback enrichment category returns nil capabilities", mutate: func(h *brokenPluginHandler, mux *http.ServeMux) {
			h.manifest = validManifestFixture(t, pluginv1.PluginCategory_PLUGIN_CATEGORY_LIBRARY, pluginv1.PluginCategory_PLUGIN_CATEGORY_PLAYBACK_ENRICHMENT)
			mux.Handle(pluginv1connect.NewPlaybackEnrichmentPluginServiceHandler(stubPlaybackEnrichment{nilCaps: true}))
		}},
		{name: "undeclared category unexpectedly implemented", mutate: func(_ *brokenPluginHandler, mux *http.ServeMux) {
			mux.Handle(pluginv1connect.NewMetadataPluginServiceHandler(stubMetadata{}))
		}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			broken := newValidBroken()
			mux := http.NewServeMux()
			mux.Handle(pluginv1connect.NewLibraryPluginServiceHandler(stubLibrary{}))
			tc.mutate(broken, mux)
			mux.Handle(pluginv1connect.NewPluginServiceHandler(broken))
			if _, err := conformance.CheckPluginConformance(t.Context(), mux); err == nil {
				t.Fatalf("case %q passed conformance, want error", tc.name)
			}
		})
	}
}

func TestCheckWireSemanticsRejectsBrokenServer(t *testing.T) {
	t.Parallel()

	badTS := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("not protobuf"))
	}))
	defer badTS.Close()

	if err := conformance.CheckWireSemantics(t.Context(), badTS.Client(), badTS.URL); err == nil {
		t.Fatal("CheckWireSemantics accepted non-protobuf text/plain 200 response, want error")
	}
}
