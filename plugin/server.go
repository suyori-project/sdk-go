package plugin

import (
	"context"
	"errors"
	"net"
	"net/http"
	"sync"
	"time"

	"connectrpc.com/connect"
	"github.com/suyori-project/sdk-go/gen/suyori/plugin/v1/pluginv1connect"
)

// Server hosts the mandatory PluginService together with arbitrary category handlers
// over HTTP/1.1, TLS HTTP/2, and cleartext HTTP/2 (h2c), with graceful shutdown support.
type Server struct {
	mux        *http.ServeMux
	httpServer *http.Server

	mu   sync.RWMutex
	addr string
}

// NewServer creates a plugin Server pre-registered with the mandatory PluginService.
func NewServer(lifecycle Lifecycle, opts ...connect.HandlerOption) *Server {
	mux := http.NewServeMux()
	path, handler := pluginv1connect.NewPluginServiceHandler(NewLifecycleHandler(lifecycle), opts...)
	mux.Handle(path, handler)

	protocols := new(http.Protocols)
	protocols.SetHTTP1(true)
	protocols.SetHTTP2(true)
	protocols.SetUnencryptedHTTP2(true)

	return &Server{
		mux: mux,
		httpServer: &http.Server{
			Handler:           mux,
			Protocols:         protocols,
			ReadHeaderTimeout: 10 * time.Second,
		},
	}
}

// Handle registers an additional ConnectRPC service handler (such as a category handler)
// onto the underlying http.ServeMux and returns the Server for chaining.
func (s *Server) Handle(pattern string, handler http.Handler) *Server {
	s.mux.Handle(pattern, handler)
	return s
}

// Mux returns the underlying http.ServeMux.
func (s *Server) Mux() *http.ServeMux {
	return s.mux
}

// Handler returns the root http.Handler serving all registered ConnectRPC services.
func (s *Server) Handler() http.Handler {
	return s.mux
}

// HTTPServer returns the underlying *http.Server for advanced configuration.
func (s *Server) HTTPServer() *http.Server {
	return s.httpServer
}

// Addr returns the listener address once Serve or ListenAndServe has bound a socket.
func (s *Server) Addr() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.addr
}

// Serve serves Connect, gRPC, and gRPC-Web traffic over an existing net.Listener
// (supporting both HTTP/1.1 and h2c HTTP/2). Returns nil after a graceful Shutdown.
func (s *Server) Serve(ln net.Listener) error {
	s.mu.Lock()
	s.addr = ln.Addr().String()
	s.mu.Unlock()

	err := s.httpServer.Serve(ln)
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

// ListenAndServe binds TCP address addr and serves ConnectRPC traffic until Shutdown.
func (s *Server) ListenAndServe(addr string) error {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	return s.Serve(ln)
}

// Shutdown gracefully drains active RPCs until all connections close or ctx expires.
func (s *Server) Shutdown(ctx context.Context) error {
	return s.httpServer.Shutdown(ctx)
}

// Close immediately closes all active listeners and connections.
func (s *Server) Close() error {
	return s.httpServer.Close()
}

// NewH2CClient returns an *http.Client configured to speak unencrypted HTTP/2 (h2c)
// over http:// endpoints using the Go standard library net/http.Protocols support.
func NewH2CClient() *http.Client {
	protocols := new(http.Protocols)
	protocols.SetUnencryptedHTTP2(true)
	return &http.Client{
		Transport: &http.Transport{
			Protocols: protocols,
		},
	}
}
