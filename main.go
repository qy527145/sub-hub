package main

import (
	"context"
	"errors"
	"flag"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"subhub/internal/api"
	"subhub/internal/secretbox"
	"subhub/internal/service"
	"subhub/internal/store"
)

var version = "dev"

func main() {
	addr := flag.String("addr", env("SUBHUB_ADDR", "0.0.0.0:8080"), "listen address")
	dbPath := flag.String("db", env("SUBHUB_DB", "data/subhub.db"), "SQLite database path")
	webDir := flag.String("web", env("SUBHUB_WEB_DIR", "web/dist"), "frontend dist directory")
	flag.Parse()

	st, err := store.Open(*dbPath)
	if err != nil {
		log.Fatalf("open database: %v", err)
	}
	defer st.Close()

	adminUser := env("SUBHUB_ADMIN_USER", "admin")
	adminPass := env("SUBHUB_ADMIN_PASSWORD", "admin123")
	created, err := st.EnsureAdmin(adminUser, adminPass)
	if err != nil {
		log.Fatalf("ensure admin: %v", err)
	}
	if created {
		log.Printf("created admin account %q (password: %s)", adminUser, adminPass)
		if adminPass == "admin123" {
			log.Printf("WARNING: default password in use; the panel will ask you to change it after login")
		}
	}

	box, err := secretbox.OpenOrCreate(filepath.Join(filepath.Dir(*dbPath), "subhub.key"))
	if err != nil {
		log.Fatalf("open secret key: %v", err)
	}
	svc := service.New(st, box)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	svc.Start(ctx)

	handler := api.New(st, svc, api.Config{
		WebDir:  *webDir,
		Version: version,
		Box:     box,
	})
	srv := &http.Server{
		Addr:              *addr,
		Handler:           handler.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      3 * time.Minute,
		IdleTimeout:       120 * time.Second,
		MaxHeaderBytes:    1 << 20,
	}

	go func() {
		log.Printf("SubHub %s listening on http://%s (db: %s)", version, *addr, *dbPath)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("http server: %v", err)
		}
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	<-stop
	log.Printf("shutting down")
	cancel()
	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer shutdownCancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Printf("shutdown: %v", err)
	}
}

func env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
