// Command smw serves a searchable page of GCP Secret Manager secrets.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/azubuikeokom/gcp-secret-manager-wrapper/internal/config"
	"github.com/azubuikeokom/gcp-secret-manager-wrapper/internal/loader"
	"github.com/azubuikeokom/gcp-secret-manager-wrapper/internal/render"
	"github.com/azubuikeokom/gcp-secret-manager-wrapper/internal/server"
	"github.com/azubuikeokom/gcp-secret-manager-wrapper/internal/source"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "smw:", err)
		os.Exit(1)
	}
}

func run() error {
	configPath := flag.String("config", envOr("SMW_CONFIG", "configs/config.yaml"), "path to config YAML")
	fakePath := flag.String("fake", os.Getenv("SMW_FAKE"), "serve from a fake secrets YAML instead of GCP (local dev)")
	addr := flag.String("addr", envOr("SMW_ADDR", ""), "listen address (default 127.0.0.1:<port>, or :<port> when -iap-audience is set)")
	iapAud := flag.String("iap-audience", os.Getenv("SMW_IAP_AUDIENCE"), "require IAP JWTs with this audience")
	flag.Parse()

	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	slog.SetDefault(log)

	cfg, err := config.Load(*configPath)
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	var src source.SecretSource
	if *fakePath != "" {
		src, err = source.LoadFake(*fakePath)
		log.Warn("using fake secrets source", "path", *fakePath)
	} else {
		src, err = source.NewGCP(ctx)
	}
	if err != nil {
		return err
	}
	defer src.Close()

	r, err := render.New()
	if err != nil {
		return err
	}

	srv := server.New(server.Options{CacheTTL: cfg.Server.CacheTTL, IAPAudience: *iapAud},
		loader.New(cfg, src).Load, r, log)

	// Without IAP there is no authentication, so only listen on localhost.
	listen := *addr
	if listen == "" {
		if *iapAud != "" {
			listen = fmt.Sprintf(":%d", cfg.Server.Port)
		} else {
			listen = fmt.Sprintf("127.0.0.1:%d", cfg.Server.Port)
		}
	}
	if *iapAud == "" {
		log.Warn("no -iap-audience set: authentication is off, local dev only")
	}

	hs := &http.Server{
		Addr:              listen,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
		WriteTimeout:      60 * time.Second,
	}

	go srv.Warm(ctx)
	go func() {
		<-ctx.Done()
		shutCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = hs.Shutdown(shutCtx)
	}()

	log.Info("listening", "addr", listen)
	if err := hs.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

func envOr(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}
