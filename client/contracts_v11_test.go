package client_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"connectrpc.com/connect"
	apiv1 "github.com/suyori-project/sdk-go/gen/suyori/api/v1"
	commonv1 "github.com/suyori-project/sdk-go/gen/suyori/common/v1"
	pluginv1 "github.com/suyori-project/sdk-go/gen/suyori/plugin/v1"
	relayv1 "github.com/suyori-project/sdk-go/gen/suyori/relay/v1"
	"github.com/suyori-project/sdk-go/gen/suyori/relay/v1/relayv1connect"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type mockRelayControlHandler struct {
	expiresAt *timestamppb.Timestamp
}

func (m *mockRelayControlHandler) ResolveRelayGrant(_ context.Context, req *connect.Request[relayv1.ResolveRelayGrantRequest]) (*connect.Response[relayv1.ResolveRelayGrantResponse], error) {
	if req.Msg.GetTicket() == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, nil)
	}
	return connect.NewResponse(&relayv1.ResolveRelayGrantResponse{
		Grant: &relayv1.RelayGrant{
			GrantId:           "grant-1",
			SessionId:         "sess-1",
			Kind:              req.Msg.GetExpectedKind(),
			Revision:          1,
			UpstreamUrl:       "https://origin.example.test/media/object.bin",
			UpstreamHeaders:   map[string]string{"X-Origin-Scope": "internal"},
			ContentType:       proto.String("video/x-matroska"),
			ContentLength:     proto.Uint64(1048576),
			SupportsByteRange: true,
			ExpiresAt:         m.expiresAt,
			Renewable:         true,
			Limits: &relayv1.RelayGrantLimits{
				MaxConcurrentStreams: 2,
				MaxResponseBytes:     proto.Uint64(1048576),
				MaxBytesPerSecond:    proto.Uint64(524288),
			},
			DestinationPolicy: &relayv1.RelayDestinationPolicy{
				AllowPrivateNetworks:    false,
				MaxRedirects:            3,
				AllowCrossHostRedirects: false,
				RequireTls:              true,
				UpstreamTimeoutMs:       5000,
			},
		},
	}), nil
}

func (m *mockRelayControlHandler) RenewRelayGrant(_ context.Context, req *connect.Request[relayv1.RenewRelayGrantRequest]) (*connect.Response[relayv1.RenewRelayGrantResponse], error) {
	return connect.NewResponse(&relayv1.RenewRelayGrantResponse{
		Grant: &relayv1.RelayGrant{
			GrantId:           req.Msg.GetGrantId(),
			SessionId:         "sess-1",
			Kind:              relayv1.RelayGrantKind_RELAY_GRANT_KIND_STREAM,
			Revision:          req.Msg.GetCurrentRevision() + 1,
			UpstreamUrl:       "https://origin.example.test/media/object-renewed.bin",
			SupportsByteRange: true,
			ExpiresAt:         m.expiresAt,
			Renewable:         true,
		},
	}), nil
}

func (m *mockRelayControlHandler) WatchRevocations(_ context.Context, req *connect.Request[relayv1.WatchRevocationsRequest], stream *connect.ServerStream[relayv1.WatchRevocationsResponse]) error {
	events := []*relayv1.RevocationEvent{
		{
			Sequence:  req.Msg.GetAfterSequence() + 1,
			Kind:      relayv1.RevocationEventKind_REVOCATION_EVENT_KIND_GRANT_REVOKED,
			SessionId: "sess-1",
			GrantId:   "grant-1",
			Reason:    "failover",
			EmittedAt: m.expiresAt,
		},
		{
			Sequence:  req.Msg.GetAfterSequence() + 2,
			Kind:      relayv1.RevocationEventKind_REVOCATION_EVENT_KIND_HEARTBEAT,
			EmittedAt: m.expiresAt,
		},
	}
	for _, ev := range events {
		if err := stream.Send(&relayv1.WatchRevocationsResponse{Event: ev}); err != nil {
			return err
		}
	}
	return nil
}

func TestRelayControlServiceProtoAndJSON(t *testing.T) {
	t.Parallel()

	expiresAt := timestamppb.New(time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC))
	mux := http.NewServeMux()
	mux.Handle(relayv1connect.NewRelayControlServiceHandler(&mockRelayControlHandler{expiresAt: expiresAt}))
	ts := httptest.NewServer(mux)
	defer ts.Close()

	encodings := []struct {
		name string
		opts []connect.ClientOption
	}{
		{name: "application/proto"},
		{name: "application/json", opts: []connect.ClientOption{connect.WithProtoJSON()}},
	}

	for _, enc := range encodings {
		t.Run(enc.name, func(t *testing.T) {
			rc := relayv1connect.NewRelayControlServiceClient(ts.Client(), ts.URL, enc.opts...)

			resolveResp, err := rc.ResolveRelayGrant(t.Context(), connect.NewRequest(&relayv1.ResolveRelayGrantRequest{
				Ticket:          "opaque-ticket-1",
				ExpectedKind:    relayv1.RelayGrantKind_RELAY_GRANT_KIND_STREAM,
				RelayInstanceId: "relay-a",
			}))
			if err != nil {
				t.Fatalf("ResolveRelayGrant(%s) error = %v", enc.name, err)
			}
			grant := resolveResp.Msg.GetGrant()
			if grant.GetGrantId() != "grant-1" || grant.GetRevision() != 1 || grant.GetKind() != relayv1.RelayGrantKind_RELAY_GRANT_KIND_STREAM {
				t.Fatalf("ResolveRelayGrant(%s) grant = %+v", enc.name, grant)
			}
			if grant.GetContentLength() != 1048576 || grant.GetContentType() != "video/x-matroska" {
				t.Fatalf("ResolveRelayGrant(%s) metadata = (%q, %d)", enc.name, grant.GetContentType(), grant.GetContentLength())
			}
			if !grant.GetDestinationPolicy().GetRequireTls() || grant.GetDestinationPolicy().GetAllowPrivateNetworks() {
				t.Fatalf("ResolveRelayGrant(%s) policy = %+v", enc.name, grant.GetDestinationPolicy())
			}
			if grant.GetLimits().GetMaxConcurrentStreams() != 2 || grant.GetLimits().GetMaxBytesPerSecond() != 524288 {
				t.Fatalf("ResolveRelayGrant(%s) limits = %+v", enc.name, grant.GetLimits())
			}

			renewResp, err := rc.RenewRelayGrant(t.Context(), connect.NewRequest(&relayv1.RenewRelayGrantRequest{
				Ticket:             "opaque-ticket-1",
				GrantId:            grant.GetGrantId(),
				CurrentRevision:    grant.GetRevision(),
				Reason:             relayv1.RelayRenewalReason_RELAY_RENEWAL_REASON_UPSTREAM_REJECTED,
				UpstreamStatusCode: proto.Uint32(403),
				RelayInstanceId:    "relay-a",
			}))
			if err != nil {
				t.Fatalf("RenewRelayGrant(%s) error = %v", enc.name, err)
			}
			if renewResp.Msg.GetGrant().GetRevision() != 2 {
				t.Fatalf("RenewRelayGrant(%s) revision = %d, want 2", enc.name, renewResp.Msg.GetGrant().GetRevision())
			}

			stream, err := rc.WatchRevocations(t.Context(), connect.NewRequest(&relayv1.WatchRevocationsRequest{
				RelayInstanceId: "relay-a",
				AfterSequence:   10,
			}))
			if err != nil {
				t.Fatalf("WatchRevocations(%s) error = %v", enc.name, err)
			}
			defer func() { _ = stream.Close() }()

			var received []*relayv1.RevocationEvent
			for stream.Receive() {
				received = append(received, stream.Msg().GetEvent())
			}
			if err := stream.Err(); err != nil {
				t.Fatalf("WatchRevocations(%s) stream error = %v", enc.name, err)
			}
			if len(received) != 2 || received[0].GetSequence() != 11 || received[0].GetKind() != relayv1.RevocationEventKind_REVOCATION_EVENT_KIND_GRANT_REVOKED {
				t.Fatalf("WatchRevocations(%s) events = %+v", enc.name, received)
			}
			if received[1].GetSequence() != 12 || received[1].GetKind() != relayv1.RevocationEventKind_REVOCATION_EVENT_KIND_HEARTBEAT {
				t.Fatalf("WatchRevocations(%s) heartbeat = %+v", enc.name, received[1])
			}
		})
	}
}

func TestContractsV11WireFieldsAndV10Compat(t *testing.T) {
	t.Parallel()

	roundTrip := func(t *testing.T, msg proto.Message, out proto.Message, useJSON bool) {
		t.Helper()
		var (
			wire []byte
			err  error
		)
		if useJSON {
			wire, err = protojson.Marshal(msg)
		} else {
			wire, err = proto.Marshal(msg)
		}
		if err != nil {
			t.Fatalf("marshal %T: %v", msg, err)
		}
		if useJSON {
			err = protojson.Unmarshal(wire, out)
		} else {
			err = proto.Unmarshal(wire, out)
		}
		if err != nil {
			t.Fatalf("unmarshal %T: %v", out, err)
		}
	}

	for _, useJSON := range []bool{false, true} {
		name := "application/proto"
		if useJSON {
			name = "application/json"
		}
		t.Run(name, func(t *testing.T) {
			capsIn := &commonv1.ClientCapabilities{
				ClientId:                   "web-1",
				Platform:                   "web",
				SupportsWebgpu:             true,
				SupplementalVideoCodecs:    []string{"hevc"},
				SupplementalAudioCodecs:    []string{"flac"},
				SupportedSubtitleRenderers: []string{"jassub", "webvtt"},
				SupportsToneMapping:        true,
			}
			var capsOut commonv1.ClientCapabilities
			roundTrip(t, capsIn, &capsOut, useJSON)
			if !capsOut.GetSupportsWebgpu() || !capsOut.GetSupportsToneMapping() || len(capsOut.GetSupplementalVideoCodecs()) != 1 || len(capsOut.GetSupportedSubtitleRenderers()) != 2 {
				t.Fatalf("ClientCapabilities mismatch: %+v", &capsOut)
			}

			extIn := &commonv1.ExternalId{
				Provider:                "synthetic",
				Domain:                  commonv1.MediaDomain_MEDIA_DOMAIN_ANIME,
				Value:                   "123",
				GloballyUniqueEpisodeId: true,
			}
			var extOut commonv1.ExternalId
			roundTrip(t, extIn, &extOut, useJSON)
			if !extOut.GetGloballyUniqueEpisodeId() {
				t.Fatalf("ExternalId.GloballyUniqueEpisodeId = false, want true")
			}

			linkIn := &apiv1.TrackerLinkSummary{
				PluginId:          "tracker-a",
				PluginDisplayName: "Tracker A",
			}
			var linkOut apiv1.TrackerLinkSummary
			roundTrip(t, linkIn, &linkOut, useJSON)
			if linkOut.GetPluginDisplayName() != "Tracker A" {
				t.Fatalf("TrackerLinkSummary.PluginDisplayName = %q, want Tracker A", linkOut.GetPluginDisplayName())
			}

			conflictIn := &apiv1.SyncConflict{
				ConflictId:        "c-1",
				PluginId:          "tracker-a",
				PluginDisplayName: "Tracker A",
			}
			var conflictOut apiv1.SyncConflict
			roundTrip(t, conflictIn, &conflictOut, useJSON)
			if conflictOut.GetPluginDisplayName() != "Tracker A" {
				t.Fatalf("SyncConflict.PluginDisplayName = %q, want Tracker A", conflictOut.GetPluginDisplayName())
			}

			recCapsIn := &pluginv1.RecommendationCapabilities{
				SupportedSeedIdProviders: []string{"ns-a", "ns-b"},
			}
			var recCapsOut pluginv1.RecommendationCapabilities
			roundTrip(t, recCapsIn, &recCapsOut, useJSON)
			if len(recCapsOut.GetSupportedSeedIdProviders()) != 2 {
				t.Fatalf("RecommendationCapabilities.SupportedSeedIdProviders = %v", recCapsOut.GetSupportedSeedIdProviders())
			}

			libCapsIn := &pluginv1.LibraryCapabilities{
				NativeIdProvider:     "ns-a",
				SupportedIdProviders: []string{"ns-a", "ns-b"},
			}
			var libCapsOut pluginv1.LibraryCapabilities
			roundTrip(t, libCapsIn, &libCapsOut, useJSON)
			if libCapsOut.GetNativeIdProvider() != "ns-a" || len(libCapsOut.GetSupportedIdProviders()) != 2 {
				t.Fatalf("LibraryCapabilities mismatch: %+v", &libCapsOut)
			}

			metaCapsIn := &pluginv1.MetadataCapabilities{NativeIdProvider: "ns-meta"}
			var metaCapsOut pluginv1.MetadataCapabilities
			roundTrip(t, metaCapsIn, &metaCapsOut, useJSON)
			if metaCapsOut.GetNativeIdProvider() != "ns-meta" {
				t.Fatalf("MetadataCapabilities.NativeIdProvider = %q", metaCapsOut.GetNativeIdProvider())
			}

			subCapsIn := &pluginv1.SubtitleCapabilities{SupportedHashAlgorithms: []string{"sha256-sample"}}
			var subCapsOut pluginv1.SubtitleCapabilities
			roundTrip(t, subCapsIn, &subCapsOut, useJSON)
			if len(subCapsOut.GetSupportedHashAlgorithms()) != 1 {
				t.Fatalf("SubtitleCapabilities.SupportedHashAlgorithms = %v", subCapsOut.GetSupportedHashAlgorithms())
			}

			subReqIn := &pluginv1.SearchSubtitlesRequest{
				FileHash:   "legacy-hash",
				FileHashes: map[string]string{"sha256-sample": "deadbeef"},
			}
			var subReqOut pluginv1.SearchSubtitlesRequest
			roundTrip(t, subReqIn, &subReqOut, useJSON)
			if subReqOut.GetFileHash() != "legacy-hash" || subReqOut.GetFileHashes()["sha256-sample"] != "deadbeef" {
				t.Fatalf("SearchSubtitlesRequest mismatch: %+v", &subReqOut)
			}
		})
	}

	// v1.0 JSON payloads lacking v1.1.0 fields unmarshal cleanly with zero defaults.
	var v10Caps commonv1.ClientCapabilities
	if err := protojson.Unmarshal([]byte(`{"clientId":"legacy","platform":"web"}`), &v10Caps); err != nil {
		t.Fatalf("unmarshal v1.0 ClientCapabilities: %v", err)
	}
	if v10Caps.GetSupportsWebgpu() || v10Caps.GetSupportsToneMapping() || len(v10Caps.GetSupplementalVideoCodecs()) != 0 {
		t.Fatalf("expected zero v1.1 defaults for v1.0 payload, got %+v", &v10Caps)
	}
}
