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

// PublicClient groups typed ConnectRPC clients for all 8 Suyori Public API services.
type PublicClient struct {
	Auth            apiv1connect.AuthServiceClient
	Profile         apiv1connect.ProfileServiceClient
	Library         apiv1connect.LibraryServiceClient
	Media           apiv1connect.MediaServiceClient
	View            apiv1connect.ViewServiceClient
	Playback        apiv1connect.PlaybackServiceClient
	WatchTogether   apiv1connect.WatchTogetherServiceClient
	DataPortability apiv1connect.DataPortabilityServiceClient
}

// NewPublicClient constructs a PublicClient targeting baseURL.
// If httpClient is nil, http.DefaultClient is used.
func NewPublicClient(httpClient connect.HTTPClient, baseURL string, opts ...connect.ClientOption) *PublicClient {
	if httpClient == nil {
		httpClient = http.DefaultClient
	}
	normalized := strings.TrimRight(baseURL, "/")
	return &PublicClient{
		Auth:            apiv1connect.NewAuthServiceClient(httpClient, normalized, opts...),
		Profile:         apiv1connect.NewProfileServiceClient(httpClient, normalized, opts...),
		Library:         apiv1connect.NewLibraryServiceClient(httpClient, normalized, opts...),
		Media:           apiv1connect.NewMediaServiceClient(httpClient, normalized, opts...),
		View:            apiv1connect.NewViewServiceClient(httpClient, normalized, opts...),
		Playback:        apiv1connect.NewPlaybackServiceClient(httpClient, normalized, opts...),
		WatchTogether:   apiv1connect.NewWatchTogetherServiceClient(httpClient, normalized, opts...),
		DataPortability: apiv1connect.NewDataPortabilityServiceClient(httpClient, normalized, opts...),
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
		if !spec.IsClient || b.tokenFn == nil {
			return next(ctx, spec)
		}
		tok, err := b.tokenFn(ctx)
		if err != nil {
			return &errStreamingClientConn{
				spec:       spec,
				err:        err,
				reqHeader:  make(http.Header),
				respHeader: make(http.Header),
				trailer:    make(http.Header),
			}
		}
		conn := next(ctx, spec)
		if !tok.IsEmpty() {
			conn.RequestHeader().Set("Authorization", "Bearer "+tok.Expose())
		}
		return conn
	}
}

func (b *bearerTokenInterceptor) WrapStreamingHandler(next connect.StreamingHandlerFunc) connect.StreamingHandlerFunc {
	return next
}

// errStreamingClientConn short-circuits streaming RPCs when bearer token resolution
// fails, preventing any unauthenticated outbound request from reaching the transport.
type errStreamingClientConn struct {
	spec       connect.Spec
	err        error
	reqHeader  http.Header
	respHeader http.Header
	trailer    http.Header
}

func (c *errStreamingClientConn) Spec() connect.Spec           { return c.spec }
func (c *errStreamingClientConn) Peer() connect.Peer           { return connect.Peer{} }
func (c *errStreamingClientConn) Send(any) error               { return c.err }
func (c *errStreamingClientConn) RequestHeader() http.Header   { return c.reqHeader }
func (c *errStreamingClientConn) CloseRequest() error          { return c.err }
func (c *errStreamingClientConn) Receive(any) error            { return c.err }
func (c *errStreamingClientConn) ResponseHeader() http.Header  { return c.respHeader }
func (c *errStreamingClientConn) ResponseTrailer() http.Header { return c.trailer }
func (c *errStreamingClientConn) CloseResponse() error         { return c.err }
