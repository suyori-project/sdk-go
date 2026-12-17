package client_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"connectrpc.com/connect"
	"github.com/suyori-project/sdk-go/client"
	apiv1 "github.com/suyori-project/sdk-go/gen/suyori/api/v1"
	"github.com/suyori-project/sdk-go/gen/suyori/api/v1/apiv1connect"
	commonv1 "github.com/suyori-project/sdk-go/gen/suyori/common/v1"
	opsv1 "github.com/suyori-project/sdk-go/gen/suyori/ops/v1"
	"github.com/suyori-project/sdk-go/gen/suyori/ops/v1/opsv1connect"
	"github.com/suyori-project/sdk-go/secrets"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func TestPKCEHelper(t *testing.T) {
	t.Parallel()

	// Official RFC 7636 Appendix B test vector.
	const (
		rfcVerifier  = "dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk"
		rfcChallenge = "E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM"
	)
	gotChallenge, err := client.DerivePKCEChallenge(rfcVerifier)
	if err != nil {
		t.Fatalf("DerivePKCEChallenge(RFC 7636 vector) error = %v", err)
	}
	if gotChallenge != rfcChallenge {
		t.Fatalf("DerivePKCEChallenge() = %q, want %q", gotChallenge, rfcChallenge)
	}

	pair1, err := client.GeneratePKCE()
	if err != nil {
		t.Fatalf("GeneratePKCE() error = %v", err)
	}
	pair2, err := client.GeneratePKCE()
	if err != nil {
		t.Fatalf("second GeneratePKCE() error = %v", err)
	}

	if pair1.Method != client.PKCEMethodS256 {
		t.Errorf("Method = %q, want %q", pair1.Method, client.PKCEMethodS256)
	}
	v1 := pair1.Verifier.Expose()
	if len(v1) < 43 || len(v1) > 128 {
		t.Errorf("verifier length = %d, want [43, 128]", len(v1))
	}
	if pair1.Verifier.String() != secrets.RedactedPlaceholder {
		t.Errorf("verifier String() = %q, want redacted", pair1.Verifier.String())
	}
	if strings.Contains(pair1.Challenge, "=") {
		t.Errorf("challenge %q must not include base64 padding", pair1.Challenge)
	}
	derived, err := client.DerivePKCEChallenge(v1)
	if err != nil || derived != pair1.Challenge {
		t.Fatalf("re-derived challenge = (%q, %v), want %q", derived, err, pair1.Challenge)
	}
	if pair1.Verifier.Equal(pair2.Verifier) {
		t.Fatal("two consecutive GeneratePKCE() calls produced identical verifiers")
	}

	invalidVerifiers := []string{
		strings.Repeat("a", 42),
		strings.Repeat("a", 129),
		strings.Repeat("a", 42) + "+",
		strings.Repeat("a", 42) + "/",
		strings.Repeat("a", 42) + "=",
		strings.Repeat("a", 42) + " ",
	}
	for _, bad := range invalidVerifiers {
		if _, err := client.DerivePKCEChallenge(bad); err == nil {
			t.Errorf("DerivePKCEChallenge(%q) succeeded, want error", bad)
		}
	}
}

type mockPublicHandlers struct {
	apiv1connect.UnimplementedAuthServiceHandler
	apiv1connect.UnimplementedProfileServiceHandler
	apiv1connect.UnimplementedLibraryServiceHandler
	apiv1connect.UnimplementedMediaServiceHandler
	apiv1connect.UnimplementedViewServiceHandler
	apiv1connect.UnimplementedPlaybackServiceHandler
	apiv1connect.UnimplementedWatchTogetherServiceHandler

	mu            sync.Mutex
	lastAuthHdr   string
	lastChallenge string
}

func (m *mockPublicHandlers) recordAuth(hdr http.Header) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.lastAuthHdr = hdr.Get("Authorization")
}

func (m *mockPublicHandlers) ListAuthProviders(
	_ context.Context,
	req *connect.Request[apiv1.ListAuthProvidersRequest],
) (*connect.Response[apiv1.ListAuthProvidersResponse], error) {
	m.recordAuth(req.Header())
	return connect.NewResponse(&apiv1.ListAuthProvidersResponse{
		Providers: []*apiv1.AuthProviderInfo{
			{PluginId: "identity-oidc", DisplayName: "OIDC", SupportsOidcPkce: true},
		},
	}), nil
}

func (m *mockPublicHandlers) BeginLogin(
	_ context.Context,
	req *connect.Request[apiv1.BeginLoginRequest],
) (*connect.Response[apiv1.BeginLoginResponse], error) {
	m.mu.Lock()
	m.lastChallenge = req.Msg.GetCodeChallenge()
	m.mu.Unlock()
	return connect.NewResponse(&apiv1.BeginLoginResponse{
		AuthorizationUrl: "https://idp.example.test/authorize?state=st-1",
		State:            "st-1",
	}), nil
}

func (m *mockPublicHandlers) ListProfiles(
	_ context.Context,
	req *connect.Request[apiv1.ListProfilesRequest],
) (*connect.Response[apiv1.ListProfilesResponse], error) {
	m.recordAuth(req.Header())
	return connect.NewResponse(&apiv1.ListProfilesResponse{
		Profiles: []*apiv1.Profile{{ProfileId: "prof-1", Name: "Default", IsDefault: true}},
	}), nil
}

func (m *mockPublicHandlers) GetLibraryEntry(
	_ context.Context,
	req *connect.Request[apiv1.GetLibraryEntryRequest],
) (*connect.Response[apiv1.GetLibraryEntryResponse], error) {
	m.recordAuth(req.Header())
	return connect.NewResponse(&apiv1.GetLibraryEntryResponse{
		Entry: &apiv1.LibraryEntry{
			ProfileId: req.Msg.GetProfileId(),
			Status:    commonv1.WatchStatus_WATCH_STATUS_WATCHING,
		},
	}), nil
}

func (m *mockPublicHandlers) SearchMedia(
	_ context.Context,
	req *connect.Request[apiv1.SearchMediaRequest],
) (*connect.Response[apiv1.SearchMediaResponse], error) {
	m.recordAuth(req.Header())
	return connect.NewResponse(&apiv1.SearchMediaResponse{
		Items: []*apiv1.CanonicalMedia{
			{
				Ref: &commonv1.CanonicalRef{
					CanonicalId: "media-0196",
					Domain:      commonv1.MediaDomain_MEDIA_DOMAIN_ANIME,
				},
			},
		},
	}), nil
}

func (m *mockPublicHandlers) GetLayout(
	_ context.Context,
	req *connect.Request[apiv1.GetLayoutRequest],
) (*connect.Response[apiv1.GetLayoutResponse], error) {
	m.recordAuth(req.Header())
	return connect.NewResponse(&apiv1.GetLayoutResponse{
		Shelves: []*apiv1.RenderedShelf{
			{ShelfId: "continue-watching", Title: "Continue Watching", Placement: req.Msg.GetPlacement()},
		},
	}), nil
}

func (m *mockPublicHandlers) ReportPlaybackProgress(
	_ context.Context,
	req *connect.Request[apiv1.ReportPlaybackProgressRequest],
) (*connect.Response[apiv1.ReportPlaybackProgressResponse], error) {
	m.recordAuth(req.Header())
	return connect.NewResponse(&apiv1.ReportPlaybackProgressResponse{
		AutoMarkedWatched: req.Msg.GetPositionSeconds() >= req.Msg.GetDurationSeconds()*0.9,
	}), nil
}

func (m *mockPublicHandlers) CreateWatchTogetherRoom(
	_ context.Context,
	req *connect.Request[apiv1.CreateWatchTogetherRoomRequest],
) (*connect.Response[apiv1.CreateWatchTogetherRoomResponse], error) {
	m.recordAuth(req.Header())
	return connect.NewResponse(&apiv1.CreateWatchTogetherRoomResponse{
		Room: &apiv1.WatchTogetherRoom{
			RoomId:        "room-42",
			HostProfileId: req.Msg.GetProfileId(),
			Revision:      1,
		},
	}), nil
}

type mockOpsHandler struct {
	opsv1connect.UnimplementedOpsServiceHandler
}

func (*mockOpsHandler) GetSystemOverview(
	context.Context,
	*connect.Request[opsv1.GetSystemOverviewRequest],
) (*connect.Response[opsv1.GetSystemOverviewResponse], error) {
	return connect.NewResponse(&opsv1.GetSystemOverviewResponse{
		ServerVersion:   "0.1.0",
		ContractVersion: "v1",
		HaMode:          true,
		OverallHealth:   commonv1.HealthState_HEALTH_STATE_HEALTHY,
		PluginsTotal:    3,
		StartedAt:       timestamppb.Now(),
	}), nil
}

func (*mockOpsHandler) GetEffectiveConfig(
	context.Context,
	*connect.Request[opsv1.GetEffectiveConfigRequest],
) (*connect.Response[opsv1.GetEffectiveConfigResponse], error) {
	return connect.NewResponse(&opsv1.GetEffectiveConfigResponse{
		SchemaVersion: "v1",
		ConfigSha256:  "deadbeef",
		RedactedYaml:  "server:\n  ha: true\n",
		LoadedAt:      timestamppb.Now(),
	}), nil
}

func TestPublicClientAllSevenServicesAndBearerAuth(t *testing.T) {
	t.Parallel()

	mock := &mockPublicHandlers{}
	mux := http.NewServeMux()
	mux.Handle(apiv1connect.NewAuthServiceHandler(mock))
	mux.Handle(apiv1connect.NewProfileServiceHandler(mock))
	mux.Handle(apiv1connect.NewLibraryServiceHandler(mock))
	mux.Handle(apiv1connect.NewMediaServiceHandler(mock))
	mux.Handle(apiv1connect.NewViewServiceHandler(mock))
	mux.Handle(apiv1connect.NewPlaybackServiceHandler(mock))
	mux.Handle(apiv1connect.NewWatchTogetherServiceHandler(mock))

	ts := httptest.NewServer(mux)
	defer ts.Close()

	token := secrets.New("session-bearer-token-xyz")
	pub := client.NewPublicClient(ts.Client(), ts.URL+"/", client.WithBearerToken(token))
	ctx := t.Context()

	// 1. Auth (+ PKCE)
	pkce, err := client.GeneratePKCE()
	if err != nil {
		t.Fatalf("GeneratePKCE: %v", err)
	}
	providers, err := pub.Auth.ListAuthProviders(ctx, connect.NewRequest(&apiv1.ListAuthProvidersRequest{}))
	if err != nil || len(providers.Msg.GetProviders()) != 1 {
		t.Fatalf("ListAuthProviders = (%v, %v)", providers, err)
	}
	loginResp, err := pub.Auth.BeginLogin(ctx, connect.NewRequest(&apiv1.BeginLoginRequest{
		PluginId:      "identity-oidc",
		RedirectUri:   "suyori://callback",
		CodeChallenge: pkce.Challenge,
	}))
	if err != nil || loginResp.Msg.GetState() != "st-1" {
		t.Fatalf("BeginLogin = (%v, %v)", loginResp, err)
	}
	if mock.lastChallenge != pkce.Challenge {
		t.Fatalf("server saw challenge %q, want %q", mock.lastChallenge, pkce.Challenge)
	}

	// 2. Profile
	profiles, err := pub.Profile.ListProfiles(ctx, connect.NewRequest(&apiv1.ListProfilesRequest{}))
	if err != nil || len(profiles.Msg.GetProfiles()) != 1 {
		t.Fatalf("ListProfiles = (%v, %v)", profiles, err)
	}

	// 3. Library
	libResp, err := pub.Library.GetLibraryEntry(ctx, connect.NewRequest(&apiv1.GetLibraryEntryRequest{
		ProfileId:        "prof-1",
		CanonicalMediaId: "media-0196",
	}))
	if err != nil || libResp.Msg.GetEntry().GetStatus() != commonv1.WatchStatus_WATCH_STATUS_WATCHING {
		t.Fatalf("GetLibraryEntry = (%v, %v)", libResp, err)
	}

	// 4. Media
	mediaResp, err := pub.Media.SearchMedia(ctx, connect.NewRequest(&apiv1.SearchMediaRequest{
		ProfileId: "prof-1",
		Query:     "sample",
	}))
	if err != nil || len(mediaResp.Msg.GetItems()) != 1 {
		t.Fatalf("SearchMedia = (%v, %v)", mediaResp, err)
	}

	// 5. View
	layoutResp, err := pub.View.GetLayout(ctx, connect.NewRequest(&apiv1.GetLayoutRequest{
		ProfileId: "prof-1",
		Placement: "home",
	}))
	if err != nil || len(layoutResp.Msg.GetShelves()) != 1 {
		t.Fatalf("GetLayout = (%v, %v)", layoutResp, err)
	}

	// 6. Playback
	pbResp, err := pub.Playback.ReportPlaybackProgress(ctx, connect.NewRequest(&apiv1.ReportPlaybackProgressRequest{
		ProfileId:        "prof-1",
		CanonicalMediaId: "media-0196",
		PositionSeconds:  1350,
		DurationSeconds:  1440,
	}))
	if err != nil || !pbResp.Msg.GetAutoMarkedWatched() {
		t.Fatalf("ReportPlaybackProgress = (%v, %v)", pbResp, err)
	}

	// 7. WatchTogether
	wtResp, err := pub.WatchTogether.CreateWatchTogetherRoom(ctx, connect.NewRequest(&apiv1.CreateWatchTogetherRoomRequest{
		ProfileId:        "prof-1",
		CanonicalMediaId: "media-0196",
	}))
	if err != nil || wtResp.Msg.GetRoom().GetRoomId() != "room-42" {
		t.Fatalf("CreateWatchTogetherRoom = (%v, %v)", wtResp, err)
	}

	mock.mu.Lock()
	gotAuth := mock.lastAuthHdr
	mock.mu.Unlock()
	if gotAuth != "Bearer session-bearer-token-xyz" {
		t.Fatalf("Authorization header = %q, want Bearer token", gotAuth)
	}
}

func TestOpsClientReadOnlyEndpoints(t *testing.T) {
	t.Parallel()

	mux := http.NewServeMux()
	mux.Handle(opsv1connect.NewOpsServiceHandler(&mockOpsHandler{}))
	ts := httptest.NewServer(mux)
	defer ts.Close()

	ops := client.NewOpsClient(ts.Client(), ts.URL+"/")
	ctx := t.Context()

	overview, err := ops.GetSystemOverview(ctx, connect.NewRequest(&opsv1.GetSystemOverviewRequest{}))
	if err != nil {
		t.Fatalf("GetSystemOverview() error = %v", err)
	}
	if overview.Msg.GetContractVersion() != "v1" || overview.Msg.GetPluginsTotal() != 3 {
		t.Fatalf("unexpected overview: %+v", overview.Msg)
	}

	cfg, err := ops.GetEffectiveConfig(ctx, connect.NewRequest(&opsv1.GetEffectiveConfigRequest{}))
	if err != nil {
		t.Fatalf("GetEffectiveConfig() error = %v", err)
	}
	if cfg.Msg.GetSchemaVersion() != "v1" || cfg.Msg.GetConfigSha256() != "deadbeef" {
		t.Fatalf("unexpected effective config: %+v", cfg.Msg)
	}
}

func TestWithBearerTokenFuncAndNilHTTPClientDefaults(t *testing.T) {
	t.Parallel()

	mock := &mockPublicHandlers{}
	mux := http.NewServeMux()
	mux.Handle(apiv1connect.NewProfileServiceHandler(mock))
	ts := httptest.NewServer(mux)
	defer ts.Close()

	// nil httpClient defaults to http.DefaultClient and dynamic token provider works.
	pub := client.NewPublicClient(nil, ts.URL, client.WithBearerTokenFunc(func(context.Context) (secrets.SecretString, error) {
		return secrets.New("dynamic-token-42"), nil
	}))
	if _, err := pub.Profile.ListProfiles(t.Context(), connect.NewRequest(&apiv1.ListProfilesRequest{})); err != nil {
		t.Fatalf("ListProfiles() error = %v", err)
	}
	mock.mu.Lock()
	gotAuth := mock.lastAuthHdr
	mock.mu.Unlock()
	if gotAuth != "Bearer dynamic-token-42" {
		t.Fatalf("Authorization = %q, want Bearer dynamic-token-42", gotAuth)
	}

	// Token provider error aborts outbound request.
	failingPub := client.NewPublicClient(ts.Client(), ts.URL, client.WithBearerTokenFunc(func(context.Context) (secrets.SecretString, error) {
		return secrets.SecretString{}, connect.NewError(connect.CodeUnauthenticated, context.Canceled)
	}))
	if _, err := failingPub.Profile.ListProfiles(t.Context(), connect.NewRequest(&apiv1.ListProfilesRequest{})); connect.CodeOf(err) != connect.CodeUnauthenticated {
		t.Fatalf("failing token provider error code = %v, want CodeUnauthenticated", connect.CodeOf(err))
	}

	// OpsClient nil httpClient default.
	opsMux := http.NewServeMux()
	opsMux.Handle(opsv1connect.NewOpsServiceHandler(&mockOpsHandler{}))
	opsTS := httptest.NewServer(opsMux)
	defer opsTS.Close()

	ops := client.NewOpsClient(nil, opsTS.URL)
	if _, err := ops.GetSystemOverview(t.Context(), connect.NewRequest(&opsv1.GetSystemOverviewRequest{})); err != nil {
		t.Fatalf("OpsClient(nil) GetSystemOverview() error = %v", err)
	}
}
