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
	pluginv1 "github.com/suyori-project/sdk-go/gen/suyori/plugin/v1"
	"github.com/suyori-project/sdk-go/secrets"
	"google.golang.org/protobuf/proto"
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

	for _, bad := range []string{
		strings.Repeat("a", 42),
		strings.Repeat("a", 129),
		strings.Repeat("a", 42) + "+",
		strings.Repeat("a", 42) + "/",
		strings.Repeat("a", 42) + "=",
		strings.Repeat("a", 42) + " ",
	} {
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
	apiv1connect.UnimplementedDataPortabilityServiceHandler

	mu            sync.Mutex
	lastAuthHdr   string
	lastChallenge string
	requests      int
}

func (m *mockPublicHandlers) recordAuth(hdr http.Header) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.requests++
	m.lastAuthHdr = hdr.Get("Authorization")
}

func (m *mockPublicHandlers) requestCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.requests
}

func (m *mockPublicHandlers) ListAuthProviders(_ context.Context, req *connect.Request[apiv1.ListAuthProvidersRequest]) (*connect.Response[apiv1.ListAuthProvidersResponse], error) {
	m.recordAuth(req.Header())
	return connect.NewResponse(&apiv1.ListAuthProvidersResponse{
		Providers: []*apiv1.AuthProviderInfo{{PluginId: "identity-oidc", DisplayName: "OIDC", SupportsOidcPkce: true}},
	}), nil
}

func (m *mockPublicHandlers) BeginLogin(_ context.Context, req *connect.Request[apiv1.BeginLoginRequest]) (*connect.Response[apiv1.BeginLoginResponse], error) {
	m.mu.Lock()
	m.requests++
	m.lastChallenge = req.Msg.GetCodeChallenge()
	m.mu.Unlock()
	return connect.NewResponse(&apiv1.BeginLoginResponse{AuthorizationUrl: "https://idp.example.test/authorize?state=st-1", State: "st-1"}), nil
}

func (m *mockPublicHandlers) ListProfiles(_ context.Context, req *connect.Request[apiv1.ListProfilesRequest]) (*connect.Response[apiv1.ListProfilesResponse], error) {
	m.recordAuth(req.Header())
	return connect.NewResponse(&apiv1.ListProfilesResponse{
		Profiles: []*apiv1.Profile{{ProfileId: "prof-1", Name: "Default", IsDefault: true}},
	}), nil
}

func (m *mockPublicHandlers) GetLibraryEntry(_ context.Context, req *connect.Request[apiv1.GetLibraryEntryRequest]) (*connect.Response[apiv1.GetLibraryEntryResponse], error) {
	m.recordAuth(req.Header())
	return connect.NewResponse(&apiv1.GetLibraryEntryResponse{
		Entry: &apiv1.LibraryEntry{
			ProfileId: req.Msg.GetProfileId(),
			Status:    commonv1.WatchStatus_WATCH_STATUS_WATCHING,
			Resume: &apiv1.PlaybackResumeState{
				CanonicalEpisodeId: proto.String("ep-0"),
				PositionSeconds:    420.5,
				DurationSeconds:    1440,
				UpdatedAt:          timestamppb.Now(),
			},
		},
	}), nil
}

func (m *mockPublicHandlers) GetMedia(_ context.Context, req *connect.Request[apiv1.GetMediaRequest]) (*connect.Response[apiv1.GetMediaResponse], error) {
	m.recordAuth(req.Header())
	mediaID := req.Msg.GetCanonicalMediaId()
	return connect.NewResponse(&apiv1.GetMediaResponse{
		Media: &apiv1.CanonicalMedia{Ref: &commonv1.CanonicalRef{CanonicalId: mediaID, Domain: commonv1.MediaDomain_MEDIA_DOMAIN_ANIME}},
		Episodes: []*pluginv1.EpisodeMetadata{
			{EpisodeRef: &commonv1.EpisodeRef{
				CanonicalEpisodeId: "ep-0", CanonicalMediaId: mediaID, Kind: commonv1.EpisodeKind_EPISODE_KIND_SPECIAL,
				SeasonNumber: proto.Uint32(0), EpisodeNumber: proto.Uint32(0),
			}},
			{EpisodeRef: &commonv1.EpisodeRef{
				CanonicalEpisodeId: "ep-unset", CanonicalMediaId: mediaID, Kind: commonv1.EpisodeKind_EPISODE_KIND_SPECIAL,
			}},
		},
		EpisodeProgress: []*apiv1.PlaybackResumeState{
			{CanonicalEpisodeId: proto.String("ep-0"), PositionSeconds: 420.5, DurationSeconds: 1440},
			{PositionSeconds: 90, DurationSeconds: 5400},
		},
	}), nil
}

func (m *mockPublicHandlers) SearchMedia(_ context.Context, req *connect.Request[apiv1.SearchMediaRequest]) (*connect.Response[apiv1.SearchMediaResponse], error) {
	m.recordAuth(req.Header())
	return connect.NewResponse(&apiv1.SearchMediaResponse{
		Items: []*apiv1.CanonicalMedia{{Ref: &commonv1.CanonicalRef{CanonicalId: "media-0196", Domain: commonv1.MediaDomain_MEDIA_DOMAIN_ANIME}}},
	}), nil
}

func (m *mockPublicHandlers) GetAiringSchedule(_ context.Context, req *connect.Request[apiv1.GetAiringScheduleRequest]) (*connect.Response[apiv1.GetAiringScheduleResponse], error) {
	m.recordAuth(req.Header())
	if req.Msg.GetStartAt() == nil || req.Msg.GetEndAt() == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, nil)
	}
	return connect.NewResponse(&apiv1.GetAiringScheduleResponse{
		Entries: []*apiv1.AiringScheduleEntry{{Media: &apiv1.CanonicalMedia{Ref: &commonv1.CanonicalRef{CanonicalId: "media-airing", Domain: commonv1.MediaDomain_MEDIA_DOMAIN_ANIME}}}},
	}), nil
}

func (m *mockPublicHandlers) GetLayout(_ context.Context, req *connect.Request[apiv1.GetLayoutRequest]) (*connect.Response[apiv1.GetLayoutResponse], error) {
	m.recordAuth(req.Header())
	return connect.NewResponse(&apiv1.GetLayoutResponse{
		Shelves: []*apiv1.RenderedShelf{{ShelfId: "continue-watching", Title: "Continue Watching", Placement: req.Msg.GetPlacement()}},
	}), nil
}

func (m *mockPublicHandlers) ListPlaybackOptions(_ context.Context, req *connect.Request[apiv1.ListPlaybackOptionsRequest]) (*connect.Response[apiv1.ListPlaybackOptionsResponse], error) {
	m.recordAuth(req.Header())
	return connect.NewResponse(&apiv1.ListPlaybackOptionsResponse{
		Options: []*apiv1.RankedStreamOption{{OptionId: "opt-1", ReleaseTitle: "1080p Direct", PredictedMode: commonv1.DeliveryMode_DELIVERY_MODE_DIRECT_STREAM}},
	}), nil
}

func (m *mockPublicHandlers) ReportPlaybackProgress(_ context.Context, req *connect.Request[apiv1.ReportPlaybackProgressRequest]) (*connect.Response[apiv1.ReportPlaybackProgressResponse], error) {
	m.recordAuth(req.Header())
	return connect.NewResponse(&apiv1.ReportPlaybackProgressResponse{AutoMarkedWatched: req.Msg.GetPositionSeconds() >= req.Msg.GetDurationSeconds()*0.9}), nil
}

func (m *mockPublicHandlers) CreateWatchTogetherRoom(_ context.Context, req *connect.Request[apiv1.CreateWatchTogetherRoomRequest]) (*connect.Response[apiv1.CreateWatchTogetherRoomResponse], error) {
	m.recordAuth(req.Header())
	return connect.NewResponse(&apiv1.CreateWatchTogetherRoomResponse{
		Room: &apiv1.WatchTogetherRoom{RoomId: "room-42", HostProfileId: req.Msg.GetProfileId(), Revision: 1},
	}), nil
}

func (m *mockPublicHandlers) ExportUserData(_ context.Context, req *connect.Request[apiv1.ExportUserDataRequest], stream *connect.ServerStream[apiv1.ExportUserDataResponse]) error {
	m.recordAuth(req.Header())
	if err := stream.Send(&apiv1.ExportUserDataResponse{ArchiveChunk: []byte("chunk-1")}); err != nil {
		return err
	}
	return stream.Send(&apiv1.ExportUserDataResponse{ArchiveChunk: []byte("chunk-2")})
}

func (m *mockPublicHandlers) ImportUserData(_ context.Context, stream *connect.ClientStream[apiv1.ImportUserDataRequest]) (*connect.Response[apiv1.ImportUserDataResponse], error) {
	m.recordAuth(stream.RequestHeader())
	var total uint64
	for stream.Receive() {
		total += uint64(len(stream.Msg().GetArchiveChunk()))
	}
	if err := stream.Err(); err != nil {
		return nil, err
	}
	return connect.NewResponse(&apiv1.ImportUserDataResponse{InsertedRecords: total}), nil
}

type mockOpsHandler struct {
	opsv1connect.UnimplementedOpsServiceHandler
}

func (*mockOpsHandler) GetSystemOverview(context.Context, *connect.Request[opsv1.GetSystemOverviewRequest]) (*connect.Response[opsv1.GetSystemOverviewResponse], error) {
	return connect.NewResponse(&opsv1.GetSystemOverviewResponse{
		ServerVersion: "0.1.0", ContractVersion: "v1", HaMode: true,
		OverallHealth: commonv1.HealthState_HEALTH_STATE_HEALTHY, PluginsTotal: 3, StartedAt: timestamppb.Now(),
	}), nil
}

func (*mockOpsHandler) GetEffectiveConfig(context.Context, *connect.Request[opsv1.GetEffectiveConfigRequest]) (*connect.Response[opsv1.GetEffectiveConfigResponse], error) {
	return connect.NewResponse(&opsv1.GetEffectiveConfigResponse{
		SchemaVersion: "v1", ConfigSha256: "deadbeef", RedactedYaml: "server:\n  ha: true\n", LoadedAt: timestamppb.Now(),
	}), nil
}

func newMockPublicServer(t *testing.T, mock *mockPublicHandlers) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.Handle(apiv1connect.NewAuthServiceHandler(mock))
	mux.Handle(apiv1connect.NewProfileServiceHandler(mock))
	mux.Handle(apiv1connect.NewLibraryServiceHandler(mock))
	mux.Handle(apiv1connect.NewMediaServiceHandler(mock))
	mux.Handle(apiv1connect.NewViewServiceHandler(mock))
	mux.Handle(apiv1connect.NewPlaybackServiceHandler(mock))
	mux.Handle(apiv1connect.NewWatchTogetherServiceHandler(mock))
	mux.Handle(apiv1connect.NewDataPortabilityServiceHandler(mock))
	ts := httptest.NewServer(mux)
	t.Cleanup(ts.Close)
	return ts
}

func TestPublicClientAllEightServicesAndBearerAuth(t *testing.T) {
	t.Parallel()

	mock := &mockPublicHandlers{}
	ts := newMockPublicServer(t, mock)
	pub := client.NewPublicClient(ts.Client(), ts.URL+"/", client.WithBearerToken(secrets.New("session-bearer-token-xyz")))
	ctx := t.Context()

	pkce, err := client.GeneratePKCE()
	if err != nil {
		t.Fatalf("GeneratePKCE: %v", err)
	}
	if resp, err := pub.Auth.ListAuthProviders(ctx, connect.NewRequest(&apiv1.ListAuthProvidersRequest{})); err != nil || len(resp.Msg.GetProviders()) != 1 {
		t.Fatalf("ListAuthProviders = (%v, %v)", resp, err)
	}
	if resp, err := pub.Auth.BeginLogin(ctx, connect.NewRequest(&apiv1.BeginLoginRequest{PluginId: "identity-oidc", RedirectUri: "suyori://callback", CodeChallenge: pkce.Challenge})); err != nil || resp.Msg.GetState() != "st-1" {
		t.Fatalf("BeginLogin = (%v, %v)", resp, err)
	}
	if mock.lastChallenge != pkce.Challenge {
		t.Fatalf("server saw challenge %q, want %q", mock.lastChallenge, pkce.Challenge)
	}
	if resp, err := pub.Profile.ListProfiles(ctx, connect.NewRequest(&apiv1.ListProfilesRequest{})); err != nil || len(resp.Msg.GetProfiles()) != 1 {
		t.Fatalf("ListProfiles = (%v, %v)", resp, err)
	}
	if resp, err := pub.Library.GetLibraryEntry(ctx, connect.NewRequest(&apiv1.GetLibraryEntryRequest{ProfileId: "prof-1", CanonicalMediaId: "media-0196"})); err != nil || resp.Msg.GetEntry().GetStatus() != commonv1.WatchStatus_WATCH_STATUS_WATCHING {
		t.Fatalf("GetLibraryEntry = (%v, %v)", resp, err)
	}
	if resp, err := pub.Media.SearchMedia(ctx, connect.NewRequest(&apiv1.SearchMediaRequest{ProfileId: "prof-1", Query: "sample"})); err != nil || len(resp.Msg.GetItems()) != 1 {
		t.Fatalf("SearchMedia = (%v, %v)", resp, err)
	}
	if resp, err := pub.View.GetLayout(ctx, connect.NewRequest(&apiv1.GetLayoutRequest{ProfileId: "prof-1", Placement: "home"})); err != nil || len(resp.Msg.GetShelves()) != 1 {
		t.Fatalf("GetLayout = (%v, %v)", resp, err)
	}
	if resp, err := pub.Playback.ReportPlaybackProgress(ctx, connect.NewRequest(&apiv1.ReportPlaybackProgressRequest{ProfileId: "prof-1", CanonicalMediaId: "media-0196", PositionSeconds: 1350, DurationSeconds: 1440})); err != nil || !resp.Msg.GetAutoMarkedWatched() {
		t.Fatalf("ReportPlaybackProgress = (%v, %v)", resp, err)
	}
	if resp, err := pub.WatchTogether.CreateWatchTogetherRoom(ctx, connect.NewRequest(&apiv1.CreateWatchTogetherRoomRequest{ProfileId: "prof-1", CanonicalMediaId: "media-0196"})); err != nil || resp.Msg.GetRoom().GetRoomId() != "room-42" {
		t.Fatalf("CreateWatchTogetherRoom = (%v, %v)", resp, err)
	}
	stream, err := pub.DataPortability.ExportUserData(ctx, connect.NewRequest(&apiv1.ExportUserDataRequest{}))
	if err != nil {
		t.Fatalf("ExportUserData() error = %v", err)
	}
	var gotChunks []string
	for stream.Receive() {
		gotChunks = append(gotChunks, string(stream.Msg().GetArchiveChunk()))
	}
	if err := stream.Err(); err != nil {
		t.Fatalf("ExportUserData stream err = %v", err)
	}
	if strings.Join(gotChunks, ",") != "chunk-1,chunk-2" {
		t.Fatalf("ExportUserData chunks = %v, want [chunk-1 chunk-2]", gotChunks)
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
	overview, err := ops.GetSystemOverview(t.Context(), connect.NewRequest(&opsv1.GetSystemOverviewRequest{}))
	if err != nil || overview.Msg.GetContractVersion() != "v1" || overview.Msg.GetPluginsTotal() != 3 {
		t.Fatalf("GetSystemOverview() = (%+v, %v)", overview, err)
	}
	cfg, err := ops.GetEffectiveConfig(t.Context(), connect.NewRequest(&opsv1.GetEffectiveConfigRequest{}))
	if err != nil || cfg.Msg.GetSchemaVersion() != "v1" || cfg.Msg.GetConfigSha256() != "deadbeef" {
		t.Fatalf("GetEffectiveConfig() = (%+v, %v)", cfg, err)
	}
}

func TestWithBearerTokenFuncAndNilHTTPClientDefaults(t *testing.T) {
	t.Parallel()

	mock := &mockPublicHandlers{}
	ts := newMockPublicServer(t, mock)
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

	failingPub := client.NewPublicClient(ts.Client(), ts.URL, client.WithBearerTokenFunc(func(context.Context) (secrets.SecretString, error) {
		return secrets.SecretString{}, connect.NewError(connect.CodeUnauthenticated, context.Canceled)
	}))
	if _, err := failingPub.Profile.ListProfiles(t.Context(), connect.NewRequest(&apiv1.ListProfilesRequest{})); connect.CodeOf(err) != connect.CodeUnauthenticated {
		t.Fatalf("failing token provider error code = %v, want CodeUnauthenticated", connect.CodeOf(err))
	}

	opsMux := http.NewServeMux()
	opsMux.Handle(opsv1connect.NewOpsServiceHandler(&mockOpsHandler{}))
	opsTS := httptest.NewServer(opsMux)
	defer opsTS.Close()

	if _, err := client.NewOpsClient(nil, opsTS.URL).GetSystemOverview(t.Context(), connect.NewRequest(&opsv1.GetSystemOverviewRequest{})); err != nil {
		t.Fatalf("OpsClient(nil) GetSystemOverview() error = %v", err)
	}
}
