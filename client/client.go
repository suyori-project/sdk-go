// Package client provides typed ConnectRPC facades for the Suyori Public API
// and read-only Ops API, together with RFC 7636 PKCE S256 helpers.
package client

import (
	"context"
	"net/http"
	"strings"

	"connectrpc.com/connect"
	"github.com/suyori-project/sdk-go/gen/suyori/api/v1/apiv1connect"
	"github.com/suyori-project/sdk-go/gen/suyori/ops/v1/opsv1connect"
	"github.com/suyori-project/sdk-go/secrets"
)

// PublicClient groups typed ConnectRPC clients for all 7 Suyori Public API services.
type PublicClient struct {
	Auth          apiv1connect.AuthServiceClient
	Profile       apiv1connect.ProfileServiceClient
	Library       apiv1connect.LibraryServiceClient
	Media         apiv1connect.MediaServiceClient
	View          apiv1connect.ViewServiceClient
	Playback      apiv1connect.PlaybackServiceClient
	WatchTogether apiv1connect.WatchTogetherServiceClient
}

// NewPublicClient constructs a PublicClient targeting baseURL.
// If httpClient is nil, http.DefaultClient is used.
func NewPublicClient(httpClient connect.HTTPClient, baseURL string, opts ...connect.ClientOption) *PublicClient {
	if httpClient == nil {
		httpClient = http.DefaultClient
	}
	normalized := strings.TrimRight(baseURL, "/")
	return &PublicClient{
		Auth:          apiv1connect.NewAuthServiceClient(httpClient, normalized, opts...),
		Profile:       apiv1connect.NewProfileServiceClient(httpClient, normalized, opts...),
		Library:       apiv1connect.NewLibraryServiceClient(httpClient, normalized, opts...),
		Media:         apiv1connect.NewMediaServiceClient(httpClient, normalized, opts...),
		View:          apiv1connect.NewViewServiceClient(httpClient, normalized, opts...),
		Playback:      apiv1connect.NewPlaybackServiceClient(httpClient, normalized, opts...),
		WatchTogether: apiv1connect.NewWatchTogetherServiceClient(httpClient, normalized, opts...),
	}
}

// OpsClient is a strictly read-only ConnectRPC facade for suyori.ops.v1.OpsService.
type OpsClient struct {
	opsv1connect.OpsServiceClient
}

// NewOpsClient constructs a read-only OpsClient targeting opsURL.
// If httpClient is nil, http.DefaultClient is used.
func NewOpsClient(httpClient connect.HTTPClient, opsURL string, opts ...connect.ClientOption) *OpsClient {
	if httpClient == nil {
		httpClient = http.DefaultClient
	}
	normalized := strings.TrimRight(opsURL, "/")
	return &OpsClient{
		OpsServiceClient: opsv1connect.NewOpsServiceClient(httpClient, normalized, opts...),
	}
}

// WithBearerToken attaches a static redacted bearer token to outbound ConnectRPC calls.
func WithBearerToken(token secrets.SecretString) connect.ClientOption {
	return WithBearerTokenFunc(func(context.Context) (secrets.SecretString, error) {
		return token, nil
	})
}

// WithBearerTokenFunc resolves a bearer token dynamically per outbound ConnectRPC call.
func WithBearerTokenFunc(fn func(context.Context) (secrets.SecretString, error)) connect.ClientOption {
	return connect.WithInterceptors(&bearerTokenInterceptor{tokenFn: fn})
}

type bearerTokenInterceptor struct {
	tokenFn func(context.Context) (secrets.SecretString, error)
}

func (b *bearerTokenInterceptor) WrapUnary(next connect.UnaryFunc) connect.UnaryFunc {
	return func(ctx context.Context, req connect.AnyRequest) (connect.AnyResponse, error) {
		if !req.Spec().IsClient || b.tokenFn == nil {
			return next(ctx, req)
		}
		tok, err := b.tokenFn(ctx)
		if err != nil {
			return nil, err
		}
		if !tok.IsEmpty() {
			req.Header().Set("Authorization", "Bearer "+tok.Expose())
		}
		return next(ctx, req)
	}
}

func (b *bearerTokenInterceptor) WrapStreamingClient(next connect.StreamingClientFunc) connect.StreamingClientFunc {
	return func(ctx context.Context, spec connect.Spec) connect.StreamingClientConn {
		conn := next(ctx, spec)
		if b.tokenFn != nil {
			if tok, err := b.tokenFn(ctx); err == nil && !tok.IsEmpty() {
				conn.RequestHeader().Set("Authorization", "Bearer "+tok.Expose())
			}
		}
		return conn
	}
}

func (b *bearerTokenInterceptor) WrapStreamingHandler(next connect.StreamingHandlerFunc) connect.StreamingHandlerFunc {
	return next
}
