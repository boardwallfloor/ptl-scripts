// Command catalog is the single-binary online catalog server.
//
// Usage:
//
//	catalog [serve]                     start the HTTP server
//	catalog admin create -email … -password …
//	catalog admin reset-password -email … -password …
//	catalog seed-demo [-email … -password …]   load the 20-product demo catalog
//	catalog cleanup                     delete orphaned media derivatives
//	catalog prune                       prune old raw analytics events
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
	"strconv"
	"strings"
	"syscall"
	"time"

	"citytop"
	"citytop/internal/app"
	"citytop/internal/config"
	"citytop/internal/media"
	"citytop/internal/secure"
	"citytop/internal/seed"
	"citytop/internal/store"
)

var version = "dev"

func usage() {
	fmt.Fprintf(os.Stderr, `Katalog — single-binary online catalog

Usage:
  catalog [serve]                                      Start the HTTP server
  catalog admin create -email E -password P            Create an admin account
  catalog admin reset-password -email E -password P    Reset an admin password
  catalog seed-demo [-email E -password P]             Load the 20-product demo catalog with placeholder images
  catalog cleanup                                      Delete orphaned media files (not referenced in the DB)
  catalog prune                                        Delete raw analytics events beyond the retention window
  catalog version                                      Print the version

Environment variables: APP_ADDR, APP_DB_PATH, APP_MEDIA_DIR, APP_BASE_URL, APP_COOKIE_SECURE,
APP_TRUSTED_PROXY, APP_PAGE_SIZE, APP_MAX_UPLOAD_MB, APP_LOG_LEVEL, ADMIN_EMAIL, ADMIN_PASSWORD.
`)
}

func main() {
	args := os.Args[1:]
	cmd := "serve"
	if len(args) > 0 {
		cmd = args[0]
		args = args[1:]
	}
	var err error
	switch cmd {
	case "serve":
		err = runServe()
	case "admin":
		err = runAdmin(args)
	case "seed-demo":
		err = runSeedDemo(args)
	case "cleanup":
		err = runCleanup()
	case "prune":
		err = runPrune()
	case "version":
		fmt.Println("catalog", version)
	case "help", "-h", "--help":
		usage()
	default:
		usage()
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func newLogger() *slog.Logger {
	level := slog.LevelInfo
	if strings.EqualFold(os.Getenv("APP_LOG_LEVEL"), "debug") {
		level = slog.LevelDebug
	}
	return slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: level}))
}

func openStore(cfg config.Config, log *slog.Logger) (*store.Store, error) {
	st, err := store.Open(cfg.DBPath)
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}
	if err := st.Migrate(citytop.Assets); err != nil {
		st.Close()
		return nil, fmt.Errorf("migrate database: %w", err)
	}
	if err := st.SeedDefaultSettings(); err != nil {
		st.Close()
		return nil, fmt.Errorf("seed settings: %w", err)
	}
	return st, nil
}

func runServe() error {
	cfg := config.Load()
	log := newLogger()
	st, err := openStore(cfg, log)
	if err != nil {
		return err
	}
	defer st.Close()

	// Bootstrap the first admin from env when provided.
	if n, _ := st.CountAdmins(); n == 0 {
		if cfg.AdminEmail != "" && cfg.AdminPassword != "" {
			if err := createAdmin(st, cfg.AdminEmail, cfg.AdminPassword); err != nil {
				return fmt.Errorf("bootstrap admin: %w", err)
			}
			log.Info("bootstrap admin created from ADMIN_EMAIL/ADMIN_PASSWORD", "email", strings.ToLower(strings.TrimSpace(cfg.AdminEmail)))
		} else {
			log.Warn("no admin account exists yet — run: catalog admin create -email <email> -password <password>")
		}
	}

	a, err := app.New(cfg, st, log)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	a.StartMaintenance(ctx)

	srv := &http.Server{
		Addr:              cfg.Addr,
		Handler:           a.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       120 * time.Second,
		WriteTimeout:      120 * time.Second,
		IdleTimeout:       120 * time.Second,
		MaxHeaderBytes:    1 << 20,
	}
	errCh := make(chan error, 1)
	go func() {
		log.Info("catalog server listening", "addr", cfg.Addr, "base_url", cfg.BaseURL, "db", cfg.DBPath, "media", cfg.MediaDir, "version", version)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
	}()

	select {
	case <-ctx.Done():
		log.Info("shutdown signal received, closing server…")
	case err := <-errCh:
		a.Close()
		return err
	}
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Warn("graceful shutdown", "err", err)
	}
	a.Close()
	log.Info("server stopped")
	return nil
}

func createAdmin(st *store.Store, email, password string) error {
	email = strings.ToLower(strings.TrimSpace(email))
	if !strings.Contains(email, "@") || len(email) < 5 {
		return errors.New("invalid email address")
	}
	if len(password) < 8 {
		return errors.New("password must be at least 8 characters")
	}
	if _, err := st.AdminByEmail(email); err == nil {
		return errors.New("an admin with that email already exists")
	}
	hash, err := secure.HashPassword(password)
	if err != nil {
		return err
	}
	_, err = st.CreateAdmin(email, hash)
	return err
}

func runAdmin(args []string) error {
	if len(args) == 0 {
		usage()
		return errors.New("admin subcommand required: create | reset-password")
	}
	sub := args[0]
	fs := flag.NewFlagSet("admin "+sub, flag.ContinueOnError)
	email := fs.String("email", "", "admin email")
	password := fs.String("password", "", "password (min 8 characters)")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	cfg := config.Load()
	log := newLogger()
	st, err := openStore(cfg, log)
	if err != nil {
		return err
	}
	defer st.Close()
	switch sub {
	case "create":
		if err := createAdmin(st, *email, *password); err != nil {
			return err
		}
		fmt.Println("admin created:", strings.ToLower(strings.TrimSpace(*email)))
	case "reset-password":
		if len(*password) < 8 {
			return errors.New("password must be at least 8 characters")
		}
		hash, err := secure.HashPassword(*password)
		if err != nil {
			return err
		}
		if err := st.UpdateAdminPassword(strings.ToLower(strings.TrimSpace(*email)), hash); err != nil {
			if errors.Is(err, store.ErrNotFound) {
				return errors.New("no admin found with that email")
			}
			return err
		}
		fmt.Println("password updated for:", strings.ToLower(strings.TrimSpace(*email)))
	default:
		usage()
		return fmt.Errorf("unknown admin subcommand: %s", sub)
	}
	return nil
}

func runSeedDemo(args []string) error {
	fs := flag.NewFlagSet("seed-demo", flag.ContinueOnError)
	email := fs.String("email", "admin@tokocontoh.id", "demo admin email (created when no admin exists yet)")
	password := fs.String("password", "admin12345", "demo admin password")
	skipImages := fs.Bool("no-images", false, "skip generating placeholder images")
	if err := fs.Parse(args); err != nil {
		return err
	}
	cfg := config.Load()
	log := newLogger()
	st, err := openStore(cfg, log)
	if err != nil {
		return err
	}
	defer st.Close()
	ms := media.New(cfg.MediaDir, cfg.MaxUploadBytes)
	if err := seed.SeedDemo(st, ms, *email, *password, *skipImages, log); err != nil {
		return err
	}
	fmt.Printf("seed complete. Admin login: %s / %s (change this password!)\n", strings.ToLower(*email), *password)
	return nil
}

func runCleanup() error {
	cfg := config.Load()
	log := newLogger()
	st, err := openStore(cfg, log)
	if err != nil {
		return err
	}
	defer st.Close()
	ref, err := st.AllImagePaths()
	if err != nil {
		return err
	}
	ms := media.New(cfg.MediaDir, cfg.MaxUploadBytes)
	removed, err := ms.CleanupOrphans(ref)
	if err != nil {
		return err
	}
	fmt.Printf("cleanup complete: removed %d orphan media files, %d image paths referenced\n", removed, len(ref))
	return nil
}

func runPrune() error {
	cfg := config.Load()
	log := newLogger()
	st, err := openStore(cfg, log)
	if err != nil {
		return err
	}
	defer st.Close()
	settings, err := st.Settings()
	if err != nil {
		return err
	}
	days, _ := strconv.Atoi(settings["analytics_retention_days"])
	if days < 7 {
		days = 90
	}
	cutoff := time.Now().In(store.Jakarta).AddDate(0, 0, -days).Format("2006-01-02")
	n, err := st.PruneEvents(cutoff)
	if err != nil {
		return err
	}
	fmt.Printf("prune complete: deleted %d raw events older than %s (retention %d days; daily rollups kept)\n", n, cutoff, days)
	return nil
}
