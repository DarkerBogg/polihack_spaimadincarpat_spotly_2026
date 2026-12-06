// Command server runs the receipt-verified review API.
//
//	server -config config.jsonc
//
// It builds for Windows, macOS and Linux on x86-64 and ARM64 with no C
// compiler (see Makefile / build.ps1). Tesseract must be installed on the
// machine; everything else is inside the binary.
package main

import (
	"context"
	"crypto/tls"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
	_ "time/tzdata" // embed the time zone database (needed on Windows)

	"receiptreviews/internal/accounts"
	"receiptreviews/internal/auth"
	"receiptreviews/internal/config"
	"receiptreviews/internal/coupons"
	"receiptreviews/internal/db"
	"receiptreviews/internal/jobs"
	"receiptreviews/internal/locations"
	"receiptreviews/internal/maps"
	"receiptreviews/internal/ocr"
	"receiptreviews/internal/ratelimit"
	"receiptreviews/internal/receipt"
	"receiptreviews/internal/reviews"
	"receiptreviews/internal/server"
	"receiptreviews/internal/storage"
)

// version is set at build time: -ldflags "-X main.version=1.2.3".
var version = "dev"

func main() {
	if err := run(); err != nil {
		slog.Error("fatal", "err", err)
		os.Exit(1)
	}
}

func run() error {
	cfgPath := flag.String("config", "config.jsonc", "path to the configuration file")
	showVersion := flag.Bool("version", false, "print the version and exit")
	flag.Parse()
	if *showVersion {
		fmt.Println(version)
		return nil
	}

	// Structured JSON logs on stdout: works with every log collector.
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo})))

	cfg, err := config.Load(*cfgPath)
	if err != nil {
		return err
	}

	// Stop cleanly on Ctrl+C (all OSes) or SIGTERM (containers, systemd).
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// ---- Infrastructure ----------------------------------------------------
	database, err := db.Open(ctx, cfg.Database)
	if err != nil {
		return fmt.Errorf("database: %w", err)
	}
	defer database.Close()

	engine, err := ocr.NewTesseract(ctx, cfg.OCR)
	if err != nil {
		return fmt.Errorf("ocr: %w", err)
	}
	store, err := storage.New(cfg.Storage)
	if err != nil {
		return fmt.Errorf("storage: %w", err)
	}
	mapsClient := maps.New(cfg.Maps)

	// ---- Services ----------------------------------------------------------
	hasher := auth.NewHasher(cfg.Auth.Argon2, cfg.Auth.MaxConcurrentHashes)
	tokens := auth.NewTokens(cfg.Auth.JWTSecret, cfg.Auth.JWTPreviousSecret, cfg.Auth.Issuer, cfg.Auth.AccessTTL.Duration)
	refresh := auth.NewRefreshStore(database, cfg.Auth.RefreshTTL.Duration)
	scanner := receipt.NewScanner(engine, receipt.NewParser(cfg.Receipt),
		receipt.NewValidator(cfg.OCR, cfg.Receipt), cfg.OCR.MaxImagePixels)

	accountSvc := accounts.NewService(database, hasher, tokens, refresh, store)
	locationSvc := locations.NewService(database, cfg.Ranking, mapsClient, scanner, store)
	couponEngine := coupons.New(cfg.Coupons, database)
	reviewSvc := reviews.NewService(database, locationSvc, scanner, couponEngine, store)

	handler := server.New(server.Deps{
		Config:    cfg,
		DB:        database,
		Tokens:    tokens,
		Active:    accountSvc.IsActive,
		Accounts:  accounts.NewHandler(accountSvc, ratelimit.New(cfg.RateLimits.LoginPerMinute, time.Minute)),
		Locations: locations.NewHandler(locationSvc, cfg.Server.MaxUploadBytes),
		Reviews:   reviews.NewHandler(reviewSvc, cfg.Server.MaxUploadBytes),
		Coupons:   coupons.NewHandler(couponEngine),
	})

	jobs.New(cfg.Jobs, database, refresh).Start(ctx)

	// ---- HTTP server -------------------------------------------------------
	srv := &http.Server{
		Addr:              cfg.Server.Addr,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second, // slowloris protection
		ReadTimeout:       cfg.Server.ReadTimeout.Duration,
		WriteTimeout:      cfg.Server.WriteTimeout.Duration,
		IdleTimeout:       cfg.Server.IdleTimeout.Duration,
		MaxHeaderBytes:    64 << 10,
		TLSConfig:         &tls.Config{MinVersion: tls.VersionTLS12},
	}
	errc := make(chan error, 1)
	go func() {
		slog.Info("listening", "addr", cfg.Server.Addr, "version", version, "ocr", engine.Name())
		if cfg.Server.TLSCertFile != "" {
			errc <- srv.ListenAndServeTLS(cfg.Server.TLSCertFile, cfg.Server.TLSKeyFile)
		} else {
			errc <- srv.ListenAndServe()
		}
	}()

	select {
	case err := <-errc:
		if !errors.Is(err, http.ErrServerClosed) {
			return err
		}
	case <-ctx.Done():
		slog.Info("shutting down")
	}
	// Finish in-flight requests (including running OCR) before exiting.
	shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.Server.ShutdownTimeout.Duration)
	defer cancel()
	return srv.Shutdown(shutdownCtx)
}
