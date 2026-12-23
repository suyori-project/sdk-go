package client_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/suyori-project/sdk-go/client"
	apiv1 "github.com/suyori-project/sdk-go/gen/suyori/api/v1"
	"github.com/suyori-project/sdk-go/gen/suyori/api/v1/apiv1connect"
	commonv1 "github.com/suyori-project/sdk-go/gen/suyori/common/v1"
	opsv1 "github.com/suyori-project/sdk-go/gen/suyori/ops/v1"
	"github.com/suyori-project/sdk-go/gen/suyori/ops/v1/opsv1connect"
	pluginv1 "github.com/suyori-project/sdk-go/gen/suyori/plugin/v1"
	"github.com/suyori-project/sdk-go/secrets"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func TestStreamingAuthErrorPropagationAndNoSecretLeak(t *testing.T) {
	t.Parallel()

	const leakedCandidate = "super-sensitive-stream-token-never-emit"
	mock := &mockPublicHandlers{}
	ts := newMockPublicServer(t, mock)

	// Return both a non-empty secret AND an error: interceptor must ignore the
	// secret, abort before hitting the network, and propagate the error cleanly.
	failingPub := client.NewPublicClient(ts.Client(), ts.URL, client.WithBearerTokenFunc(func(context.Context) (secrets.SecretString, error) {
		return secrets.New(leakedCandidate), connect.NewError(connect.CodeUnauthenticated, errors.New("token refresh failed"))
	}))

	// 1. Server-streaming RPC (ExportUserData)
	_, err := failingPub.DataPortability.ExportUserData(t.Context(), connect.NewRequest(&apiv1.ExportUserDataRequest{}))
	if err == nil {
		t.Fatal("ExportUserData() succeeded despite tokenFn error, want error")
	}
	if connect.CodeOf(err) != connect.CodeUnauthenticated {
		t.Fatalf("ExportUserData() error code = %v, want CodeUnauthenticated", connect.CodeOf(err))
	}
	if strings.Contains(err.Error(), leakedCandidate) {
		t.Fatalf("ExportUserData() error leaked secret: %q", err.Error())
	}

	// 2. Client-streaming RPC (ImportUserData): Send and CloseAndReceive fail closed.
	importStream := failingPub.DataPortability.ImportUserData(t.Context())
	importStream.RequestHeader().Set("X-Trace", "ok") // must not panic on nil header map
	if err := importStream.Send(&apiv1.ImportUserDataRequest{Payload: &apiv1.ImportUserDataRequest_ArchiveChunk{ArchiveChunk: []byte("abc")}}); connect.CodeOf(err) != connect.CodeUnauthenticated {
		t.Fatalf("ImportUserData.Send() code = %v, want CodeUnauthenticated", connect.CodeOf(err))
	}
	if _, err := importStream.CloseAndReceive(); connect.CodeOf(err) != connect.CodeUnauthenticated {
		t.Fatalf("ImportUserData.CloseAndReceive() code = %v, want CodeUnauthenticated", connect.CodeOf(err))
	} else if strings.Contains(err.Error(), leakedCandidate) {
		t.Fatalf("ImportUserData error leaked secret: %q", err.Error())
	}

	// Zero requests may reach the server when token resolution fails.
	if got := mock.requestCount(); got != 0 {
		t.Fatalf("server received %d requests despite tokenFn failure, want 0", got)
	}

	// 3. Success path on both streaming RPCs with dynamic tokenFn.
	okPub := client.NewPublicClient(ts.Client(), ts.URL, client.WithBearerTokenFunc(func(context.Context) (secrets.SecretString, error) {
		return secrets.New("stream-ok-token"), nil
	}))
	cs := okPub.DataPortability.ImportUserData(t.Context())
	if err := cs.Send(&apiv1.ImportUserDataRequest{Payload: &apiv1.ImportUserDataRequest_ArchiveChunk{ArchiveChunk: []byte("hello")}}); err != nil {
		t.Fatalf("ok ImportUserData.Send() error = %v", err)
	}
	importResp, err := cs.CloseAndReceive()
	if err != nil || importResp.Msg.GetInsertedRecords() != 5 {
		t.Fatalf("ok ImportUserData.CloseAndReceive() = (%v, %v), want 5", importResp, err)
	}
	mock.mu.Lock()
	gotAuth := mock.lastAuthHdr
	mock.mu.Unlock()
	if gotAuth != "Bearer stream-ok-token" {
		t.Fatalf("stream Authorization = %q, want Bearer stream-ok-token", gotAuth)
	}
}

func TestWireInteropProtoAndJSON(t *testing.T) {
	t.Parallel()

	mock := &mockPublicHandlers{}
	ts := newMockPublicServer(t, mock)
	token := secrets.New("interop-bearer-99")
	start := timestamppb.New(time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC))
	end := timestamppb.New(time.Date(2026, 12, 27, 0, 0, 0, 0, time.UTC))

	cases := []struct {
		name        string
		opts        []connect.ClientOption
		contentType string
	}{
		{name: "application/proto", opts: nil, contentType: "application/proto"},
		{name: "application/json", opts: []connect.ClientOption{connect.WithProtoJSON()}, contentType: "application/json"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			opts := append([]connect.ClientOption{client.WithBearerToken(token)}, tc.opts...)
			pub := client.NewPublicClient(ts.Client(), ts.URL, opts...)

			playResp, err := pub.Playback.ListPlaybackOptions(t.Context(), connect.NewRequest(&apiv1.ListPlaybackOptionsRequest{
				ProfileId:        "prof-1",
				CanonicalMediaId: "media-0196",
				Client:           &commonv1.ClientCapabilities{},
			}))
			if err != nil || len(playResp.Msg.GetOptions()) != 1 {
				t.Fatalf("ListPlaybackOptions(%s) = (%v, %v)", tc.name, playResp, err)
			}
			if playResp.Msg.GetOptions()[0].GetOptionId() != "opt-1" {
				t.Fatalf("option_id = %q, want opt-1", playResp.Msg.GetOptions()[0].GetOptionId())
			}

			airResp, err := pub.Media.GetAiringSchedule(t.Context(), connect.NewRequest(&apiv1.GetAiringScheduleRequest{
				StartAt: start,
				EndAt:   end,
			}))
			if err != nil || len(airResp.Msg.GetEntries()) != 1 {
				t.Fatalf("GetAiringSchedule(%s) = (%v, %v)", tc.name, airResp, err)
			}

			// Verify ConnectRPC error code propagation over both encodings.
			_, err = pub.Media.GetAiringSchedule(t.Context(), connect.NewRequest(&apiv1.GetAiringScheduleRequest{}))
			if connect.CodeOf(err) != connect.CodeInvalidArgument {
				t.Fatalf("error code = %v, want CodeInvalidArgument", connect.CodeOf(err))
			}

			// Raw HTTP check verifies exact Content-Type framing on the wire.
			reqMsg := &apiv1.ListPlaybackOptionsRequest{ProfileId: "prof-1", CanonicalMediaId: "media-0196"}
			var payload []byte
			if tc.contentType == "application/proto" {
				payload, err = proto.Marshal(reqMsg)
			} else {
				payload, err = protojson.Marshal(reqMsg)
			}
			if err != nil {
				t.Fatalf("marshal request: %v", err)
			}
			httpReq, err := http.NewRequestWithContext(t.Context(), http.MethodPost, ts.URL+apiv1connect.PlaybackServiceListPlaybackOptionsProcedure, bytes.NewReader(payload))
			if err != nil {
				t.Fatalf("new request: %v", err)
			}
			httpReq.Header.Set("Content-Type", tc.contentType)
			httpReq.Header.Set("Connect-Protocol-Version", "1")
			httpResp, err := ts.Client().Do(httpReq)
			if err != nil {
				t.Fatalf("raw Do: %v", err)
			}
			defer func() { _ = httpResp.Body.Close() }()
			rawBody, _ := io.ReadAll(httpResp.Body)
			if httpResp.StatusCode != http.StatusOK {
				t.Fatalf("raw status = %d, body = %q", httpResp.StatusCode, string(rawBody))
			}
			if !strings.HasPrefix(httpResp.Header.Get("Content-Type"), tc.contentType) {
				t.Fatalf("response Content-Type = %q, want prefix %q", httpResp.Header.Get("Content-Type"), tc.contentType)
			}
			var decoded apiv1.ListPlaybackOptionsResponse
			if tc.contentType == "application/proto" {
				err = proto.Unmarshal(rawBody, &decoded)
			} else {
				err = protojson.Unmarshal(rawBody, &decoded)
			}
			if err != nil || len(decoded.GetOptions()) != 1 {
				t.Fatalf("decode raw response = (%v, %v)", &decoded, err)
			}
		})
	}

	// OpsClient over both binary Protobuf and ProtoJSON.
	opsMux := http.NewServeMux()
	opsMux.Handle(opsv1connect.NewOpsServiceHandler(&mockOpsHandler{}))
	opsTS := httptest.NewServer(opsMux)
	defer opsTS.Close()
	for _, tc := range cases {
		ops := client.NewOpsClient(opsTS.Client(), opsTS.URL, tc.opts...)
		resp, err := ops.GetSystemOverview(t.Context(), connect.NewRequest(&opsv1.GetSystemOverviewRequest{}))
		if err != nil || resp.Msg.GetContractVersion() != "v1" {
			t.Fatalf("OpsClient(%s) = (%v, %v)", tc.name, resp, err)
		}
	}

	// Secret redaction check with slog.
	var logBuf bytes.Buffer
	slog.New(slog.NewJSONHandler(&logBuf, nil)).Info("client init", "token", token)
	if strings.Contains(logBuf.String(), token.Expose()) {
		t.Fatalf("slog leaked bearer token: %s", logBuf.String())
	}
}

func TestContractsV1WireFieldsProtoAndJSON(t *testing.T) {
	t.Parallel()

	mock := &mockPublicHandlers{}
	ts := newMockPublicServer(t, mock)
	updatedAt := timestamppb.New(time.Date(2026, 12, 23, 0, 0, 0, 0, time.UTC))

	encodings := []struct {
		name string
		opts []connect.ClientOption
		json bool
	}{
		{name: "application/proto"},
		{name: "application/json", opts: []connect.ClientOption{connect.WithProtoJSON()}, json: true},
	}

	for _, enc := range encodings {
		t.Run(enc.name, func(t *testing.T) {
			pub := client.NewPublicClient(ts.Client(), ts.URL, enc.opts...)

			entryResp, err := pub.Library.GetLibraryEntry(t.Context(), connect.NewRequest(&apiv1.GetLibraryEntryRequest{
				ProfileId:        "prof-1",
				CanonicalMediaId: "media-0196",
			}))
			if err != nil {
				t.Fatalf("GetLibraryEntry(%s) error = %v", enc.name, err)
			}
			resume := entryResp.Msg.GetEntry().GetResume()
			if resume == nil || resume.CanonicalEpisodeId == nil || *resume.CanonicalEpisodeId != "ep-0" {
				t.Fatalf("LibraryEntry.Resume = %+v, want episode ep-0", resume)
			}
			if resume.GetPositionSeconds() != 420.5 || resume.GetDurationSeconds() != 1440 {
				t.Fatalf("LibraryEntry.Resume timing = (%v, %v), want (420.5, 1440)", resume.GetPositionSeconds(), resume.GetDurationSeconds())
			}

			mediaResp, err := pub.Media.GetMedia(t.Context(), connect.NewRequest(&apiv1.GetMediaRequest{
				ProfileId:        "prof-1",
				CanonicalMediaId: "media-0196",
			}))
			if err != nil {
				t.Fatalf("GetMedia(%s) error = %v", enc.name, err)
			}
			episodes := mediaResp.Msg.GetEpisodes()
			if len(episodes) != 2 {
				t.Fatalf("len(Episodes) = %d, want 2", len(episodes))
			}
			epZero := episodes[0].GetEpisodeRef()
			if epZero.EpisodeNumber == nil || *epZero.EpisodeNumber != 0 || epZero.SeasonNumber == nil || *epZero.SeasonNumber != 0 {
				t.Fatalf("episode 0 ref = %+v, want explicit SeasonNumber=0 and EpisodeNumber=0", epZero)
			}
			epUnset := episodes[1].GetEpisodeRef()
			if epUnset.EpisodeNumber != nil || epUnset.SeasonNumber != nil {
				t.Fatalf("unset episode ref = %+v, want nil SeasonNumber and EpisodeNumber", epUnset)
			}

			progress := mediaResp.Msg.GetEpisodeProgress()
			if len(progress) != 2 {
				t.Fatalf("len(EpisodeProgress) = %d, want 2", len(progress))
			}
			if progress[0].CanonicalEpisodeId == nil || *progress[0].CanonicalEpisodeId != "ep-0" {
				t.Fatalf("EpisodeProgress[0] = %+v, want ep-0", progress[0])
			}
			if progress[1].CanonicalEpisodeId != nil || progress[1].GetPositionSeconds() != 90 {
				t.Fatalf("EpisodeProgress[1] = %+v, want title-level resume at 90s", progress[1])
			}

			remote := &pluginv1.RemoteLibraryEntry{
				ExternalId: &commonv1.ExternalId{Provider: "tracker", Domain: commonv1.MediaDomain_MEDIA_DOMAIN_ANIME, Value: "42"},
				Status:     commonv1.WatchStatus_WATCH_STATUS_WATCHING,
				WatchedEpisodes: []*commonv1.EpisodeRef{
					{
						CanonicalEpisodeId: "ep-0",
						CanonicalMediaId:   "media-0196",
						Kind:               commonv1.EpisodeKind_EPISODE_KIND_SPECIAL,
						EpisodeNumber:      proto.Uint32(0),
					},
				},
				UpdatedAt:        updatedAt,
				ClearScore:       true,
				ClearNotes:       true,
				ClearCustomLists: true,
				ClearStartedAt:   true,
				ClearCompletedAt: true,
			}
			var wire []byte
			if enc.json {
				wire, err = protojson.Marshal(remote)
			} else {
				wire, err = proto.Marshal(remote)
			}
			if err != nil {
				t.Fatalf("marshal RemoteLibraryEntry(%s): %v", enc.name, err)
			}
			var decoded pluginv1.RemoteLibraryEntry
			if enc.json {
				err = protojson.Unmarshal(wire, &decoded)
			} else {
				err = proto.Unmarshal(wire, &decoded)
			}
			if err != nil {
				t.Fatalf("unmarshal RemoteLibraryEntry(%s): %v", enc.name, err)
			}
			if !decoded.GetClearStartedAt() || !decoded.GetClearCompletedAt() || !decoded.GetClearScore() || !decoded.GetClearNotes() || !decoded.GetClearCustomLists() {
				t.Fatalf("decoded RemoteLibraryEntry clear flags = %+v, want all true", &decoded)
			}
			if len(decoded.GetWatchedEpisodes()) != 1 || decoded.GetWatchedEpisodes()[0].EpisodeNumber == nil || *decoded.GetWatchedEpisodes()[0].EpisodeNumber != 0 {
				t.Fatalf("decoded WatchedEpisodes = %+v, want explicit EpisodeNumber=0", decoded.GetWatchedEpisodes())
			}
		})
	}
}
