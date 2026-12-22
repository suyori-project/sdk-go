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

type samplePlugin struct {
	manifest  *pluginv1.PluginManifest
	healthErr error
	configErr error
	rateErr   error
	resetAt   *timestamppb.Timestamp
}

func (p *samplePlugin) Manifest() *pluginv1.PluginManifest { return p.manifest }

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
	return []*pluginv1.RateLimitBucket{{BucketName: "api-default", Limit: 100, Remaining: 87, ResetAt: p.resetAt}}, nil
}

type sampleMetadataHandler struct {
	pluginv1connect.UnimplementedMetadataPluginServiceHandler
}

func (*sampleMetadataHandler) GetMetadataCapabilities(context.Context, *connect.Request[pluginv1.GetMetadataCapabilitiesRequest]) (*connect.Response[pluginv1.GetMetadataCapabilitiesResponse], error) {
	return connect.NewResponse(&pluginv1.GetMetadataCapabilitiesResponse{
		Capabilities: &pluginv1.MetadataCapabilities{
			SupportedDomains: []commonv1.MediaDomain{commonv1.MediaDomain_MEDIA_DOMAIN_ANIME},
			SupportsEpisodes: true, SupportsSearch: true, MaxBatchSize: 50,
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
	go func() { serveErrCh <- srv.Serve(ln) }()

	baseURL := "http://" + ln.Addr().String()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()

	// HTTP/1.1 Connect protocol.
	http1Client := pluginv1connect.NewPluginServiceClient(http.DefaultClient, baseURL)
	if mResp, err := http1Client.GetManifest(ctx, connect.NewRequest(&pluginv1.GetManifestRequest{})); err != nil || mResp.Msg.GetManifest().GetId() != "sample-meta" {
		t.Fatalf("HTTP/1.1 GetManifest() = (%v, %v)", mResp, err)
	}

	// Cleartext HTTP/2 (h2c) gRPC protocol + category handler.
	h2cHTTP := plugin.NewH2CClient()
	h2cPluginClient := pluginv1connect.NewPluginServiceClient(h2cHTTP, baseURL, connect.WithGRPC())
	healthResp, err := h2cPluginClient.HealthCheck(ctx, connect.NewRequest(&pluginv1.HealthCheckRequest{}))
	if err != nil || healthResp.Msg.GetState() != commonv1.HealthState_HEALTH_STATE_HEALTHY || healthResp.Msg.GetDetails()["upstream"] != "ok" {
		t.Fatalf("h2c gRPC HealthCheck() = (%v, %v)", healthResp, err)
	}

	badCfg, err := structpb.NewStruct(map[string]any{"api_base_url": "http://insecure.example"})
	if err != nil {
		t.Fatalf("structpb.NewStruct: %v", err)
	}
	valResp, err := h2cPluginClient.ValidateConfig(ctx, connect.NewRequest(&pluginv1.ValidateConfigRequest{Config: badCfg}))
	if err != nil || valResp.Msg.GetValid() || len(valResp.Msg.GetErrors()) != 1 || len(valResp.Msg.GetWarnings()) != 1 {
		t.Fatalf("unexpected ValidateConfig response: (%v, %v)", valResp, err)
	}

	rlResp, err := h2cPluginClient.GetRateLimitStatus(ctx, connect.NewRequest(&pluginv1.GetRateLimitStatusRequest{}))
	if err != nil || len(rlResp.Msg.GetBuckets()) != 1 || rlResp.Msg.GetBuckets()[0].GetBucketName() != "api-default" {
		t.Fatalf("unexpected rate limit buckets: (%v, %v)", rlResp, err)
	}

	metaClient := pluginv1connect.NewMetadataPluginServiceClient(h2cHTTP, baseURL, connect.WithGRPC())
	capResp, err := metaClient.GetMetadataCapabilities(ctx, connect.NewRequest(&pluginv1.GetMetadataCapabilitiesRequest{}))
	if err != nil || !capResp.Msg.GetCapabilities().GetSupportsEpisodes() || !capResp.Msg.GetCapabilities().GetSupportsSearch() || capResp.Msg.GetCapabilities().GetMaxBatchSize() != 50 {
		t.Fatalf("unexpected metadata capabilities: (%+v, %v)", capResp, err)
	}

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

	degraded := plugin.Degraded("high latency").WithDetail("p99_ms", "1200")
	if degraded.State != commonv1.HealthState_HEALTH_STATE_DEGRADED || degraded.Details["p99_ms"] != "1200" {
		t.Errorf("unexpected degraded report: %+v", degraded)
	}
	unhealthy := plugin.Unhealthy("db unreachable")
	if unhealthy.State != commonv1.HealthState_HEALTH_STATE_UNHEALTHY || unhealthy.Message != "db unreachable" {
		t.Errorf("unexpected unhealthy report: %+v", unhealthy)
	}
}
