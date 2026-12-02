package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"runtime/debug"
	"syscall"
	"time"

	wormhole "github.com/garyblankenship/wormhole/v4"
	"github.com/garyblankenship/wormhole/v4/internal/server"
	"github.com/garyblankenship/wormhole/v4/types"
)

var version = "dev"

type proxyServer interface {
	Start() error
	Shutdown(context.Context) error
}

var newProxyServer = func(cfg server.Config) proxyServer {
	return server.New(cfg)
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr, os.Getenv))
}

func run(args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	if len(args) < 1 {
		printUsage(stdout)
		return 0
	}

	switch args[0] {
	case "serve":
		return runServe(args[1:], stdout, stderr, getenv)
	case "version":
		_, _ = fmt.Fprintf(stdout, "wormhole %s\n", resolvedVersion())
	case "help", "--help", "-h":
		printUsage(stdout)
	default:
		_, _ = fmt.Fprintf(stderr, "unknown command: %s\n", args[0])
		printUsage(stderr)
		return 1
	}
	return 0
}

func resolvedVersion() string {
	if version != "" && version != "dev" {
		return version
	}
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" && info.Main.Version != "(devel)" {
		return info.Main.Version
	}
	return version
}

func printUsage(w io.Writer) {
	_, _ = fmt.Fprintln(w, `wormhole - OpenAI-compatible LLM proxy

Commands:
  serve     Start the proxy server
  version   Print version
  help      Show this help

Run "wormhole serve --help" for serve options.`)
}

func runServe(args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	fs.SetOutput(stderr)
	addr := fs.String("addr", "127.0.0.1:8080", "Listen address (use \":8080\" to bind all interfaces; requires WORMHOLE_API_KEY)")
	defaultProvider := fs.String("default-provider", "", "Default provider when model has no prefix")
	var modelAliases []string
	fs.Func("model-alias", "Map `NAME=PROVIDER/MODEL` for proxy clients (repeatable)", func(value string) error {
		modelAliases = append(modelAliases, value)
		return nil
	})
	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 1
	}

	logger := slog.New(slog.NewJSONHandler(stdout, &slog.HandlerOptions{
		Level: slog.LevelInfo,
	}))

	var opts []wormhole.Option
	opts = append(opts, wormhole.WithAllProvidersFromEnv())
	opts = append(opts, explicitLocalProviderOptions(getenv)...)

	if profile, ok := wormhole.ProviderProfileByName("ollama"); ok && profile.BaseURLEnv != "" {
		if ollamaURL := getenv(profile.BaseURLEnv); ollamaURL != "" {
			opts = append(opts, wormhole.WithOllama(types.ProviderConfig{
				BaseURL: ollamaURL,
			}))
		}
	}

	cfg := server.Config{
		Addr:            *addr,
		DefaultProvider: *defaultProvider,
		ModelAliases:    modelAliases,
		WormholeOpts:    opts,
		ProxyAPIKey:     getenv("WORMHOLE_API_KEY"),
		Logger:          logger,
	}

	srv := newProxyServer(cfg)

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	defer signal.Stop(sigCh)

	serveDone := make(chan struct{})
	defer close(serveDone)
	shutdownDone := make(chan error, 1)
	go func() {
		select {
		case <-sigCh:
		case <-serveDone:
			return
		}
		logger.Info("shutting down")
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		shutdownDone <- srv.Shutdown(ctx)
	}()

	if err := srv.Start(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		logger.Error("server error", "error", err)
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if err := srv.Shutdown(ctx); err != nil {
			logger.Error("shutdown error", "error", err)
		}
		return 1
	}
	// ErrServerClosed means Shutdown was invoked; wait for the shutdown
	// goroutine to finish wh.Shutdown before exiting.
	if err := <-shutdownDone; err != nil {
		logger.Error("shutdown error", "error", err)
		return 1
	}
	return 0
}
