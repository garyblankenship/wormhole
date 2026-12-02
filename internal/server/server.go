package server

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	wormhole "github.com/garyblankenship/wormhole/v4"
)

const (
	maxProxyRequestHeaderBytes      = 1 << 20
	wormholeShutdownFallbackTimeout = 5 * time.Second
)

// Config holds server configuration.
type Config struct {
	Addr            string
	DefaultProvider string
	ModelAliases    []string // Static NAME=PROVIDER/MODEL mappings.
	WormholeOpts    []wormhole.Option
	ProxyAPIKey     string
	Logger          *slog.Logger
}

type proxy struct {
	wh               *wormhole.Wormhole
	server           *http.Server
	logger           *slog.Logger
	apiKey           string
	defaultProvider  string
	modelAliases     map[string]resolvedModelRoute
	aliasConfigErr   error
	baseCancel       context.CancelFunc
	cleartextWarning sync.Once
}

type proxyRoute struct {
	pattern string
	handler http.HandlerFunc
}

// routes is the complete app-facing HTTP surface of the proxy. Keep provider
// administration in official provider SDKs rather than registering it here.
func (p *proxy) routes() []proxyRoute {
	return []proxyRoute{
		{pattern: "POST /v1/chat/completions", handler: p.handleChatCompletions},
		{pattern: "POST /v1/responses", handler: p.handleResponses},
		{pattern: "POST /v1/embeddings", handler: p.handleEmbeddings},
		{pattern: "POST /v1/rerank", handler: p.handleRerank},
		{pattern: "GET /v1/models", handler: p.handleListModels},
		{pattern: "GET /health", handler: p.handleHealth},
	}
}

// New creates and wires a new proxy server from the given config.
func New(cfg Config) *proxy {
	if cfg.Logger == nil {
		cfg.Logger = slog.Default()
	}
	if cfg.Addr == "" {
		// Default to loopback: an unauthenticated proxy bound to all interfaces
		// would let anyone on the network spend the operator's provider credits.
		cfg.Addr = "127.0.0.1:8080"
	}

	opts := make([]wormhole.Option, len(cfg.WormholeOpts))
	copy(opts, cfg.WormholeOpts)
	if cfg.DefaultProvider != "" {
		opts = append(opts, wormhole.WithDefaultProvider(cfg.DefaultProvider))
	}

	baseCtx, baseCancel := context.WithCancel(context.Background())

	p := &proxy{
		wh:              wormhole.New(opts...),
		logger:          cfg.Logger,
		apiKey:          cfg.ProxyAPIKey,
		defaultProvider: cfg.DefaultProvider,
		baseCancel:      baseCancel,
	}
	if len(cfg.ModelAliases) > 0 {
		p.modelAliases, p.aliasConfigErr = parseModelAliases(cfg.ModelAliases, p.wh.ConfiguredProviders())
	}

	if p.apiKey == "" {
		p.logger.Warn("proxy authentication disabled: WORMHOLE_API_KEY not set; /v1/ endpoints are unauthenticated")
	}

	mux := http.NewServeMux()
	for _, route := range p.routes() {
		mux.HandleFunc(route.pattern, route.handler)
	}

	p.server = &http.Server{
		Addr:              cfg.Addr,
		Handler:           p.auth(mux),
		BaseContext:       func(net.Listener) context.Context { return baseCtx },
		MaxHeaderBytes:    maxProxyRequestHeaderBytes,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       60 * time.Second,
		IdleTimeout:       120 * time.Second,
		// SSE handlers refresh their deadline for each write and flush, allowing
		// healthy streams to outlive the individual downstream write timeout.
	}

	return p
}

// Start begins listening and serving. Blocks until error or shutdown.
func (p *proxy) Start() error {
	if p.aliasConfigErr != nil {
		return p.aliasConfigErr
	}
	// Fail closed: never expose an unauthenticated proxy on a non-loopback
	// interface. Anyone who could reach it would spend the operator's credits.
	if p.apiKey == "" && !isLoopbackAddr(p.server.Addr) {
		return fmt.Errorf("refusing to bind %q without authentication: set WORMHOLE_API_KEY, or bind to localhost", p.server.Addr)
	}
	if p.apiKey != "" && !isLoopbackAddr(p.server.Addr) {
		p.cleartextWarning.Do(func() {
			p.logger.Warn("authenticated proxy serving cleartext HTTP on a nonloopback address; deploy behind a trusted TLS proxy", "addr", p.server.Addr)
		})
	}
	p.logger.Info("starting wormhole proxy", "addr", p.server.Addr)
	return p.server.ListenAndServe()
}

// isLoopbackAddr reports whether addr binds only the loopback interface.
// An empty host (e.g. ":8080") binds all interfaces and is NOT loopback.
func isLoopbackAddr(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		host = addr
	}
	if host == "" {
		return false
	}
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// Shutdown gracefully stops the HTTP server and the wormhole client.
func (p *proxy) Shutdown(ctx context.Context) error {
	if p.baseCancel != nil {
		p.baseCancel()
	}
	hadLiveCtx := ctx.Err() == nil
	serverErr := p.server.Shutdown(ctx)
	whCtx := ctx
	var whCancel context.CancelFunc
	if hadLiveCtx && ctx.Err() != nil {
		whCtx, whCancel = context.WithTimeout(context.WithoutCancel(ctx), wormholeShutdownFallbackTimeout)
		defer whCancel()
	}
	wormholeErr := p.wh.Shutdown(whCtx)
	return errors.Join(serverErr, wormholeErr)
}

func (p *proxy) auth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if p.apiKey != "" && strings.HasPrefix(r.URL.Path, "/v1/") {
			auth := r.Header.Get("Authorization")
			scheme, token, found := strings.Cut(auth, " ")
			// Hash per request so comparison stays fixed-size and constant-time
			// regardless of token length, without pinning the key at construction.
			expected := sha256.Sum256([]byte(p.apiKey))
			actual := sha256.Sum256([]byte(token))
			if !found || !strings.EqualFold(scheme, "Bearer") || subtle.ConstantTimeCompare(actual[:], expected[:]) != 1 {
				writeError(w, http.StatusUnauthorized, "invalid_api_key",
					"Invalid or missing API key", "authentication_error")
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}
