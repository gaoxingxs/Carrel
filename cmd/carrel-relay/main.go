// Command carrel-relay runs a standalone, zero-trust WSS relay for Carrel
// phone access. Deploy it on any VPS (optionally behind Caddy or Nginx TLS)
// and configure its URL and token under Settings -> Phone access -> Custom Relay.
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"carrel/internal/relay"
)

func main() {
	listen := flag.String("listen", envOr("CARREL_RELAY_LISTEN", ":8080"), "address to listen on (e.g. :8080 or 127.0.0.1:8080)")
	token := flag.String("token", os.Getenv("CARREL_RELAY_TOKEN"), "shared bearer token required by Carrel desktop (prefer CARREL_RELAY_TOKEN env var to avoid exposing in process lists)")
	cert := flag.String("cert", os.Getenv("CARREL_RELAY_CERT"), "optional TLS certificate PEM path")
	key := flag.String("key", os.Getenv("CARREL_RELAY_KEY"), "optional TLS private key PEM path")
	flag.Parse()

	if strings.TrimSpace(*token) == "" {
		fmt.Fprintln(os.Stderr, "carrel-relay: -token or CARREL_RELAY_TOKEN is required")
		os.Exit(2)
	}

	handler, err := relay.NewServer(*token)
	if err != nil {
		log.Fatalf("carrel-relay: %v", err)
	}

	srv := &http.Server{
		Addr:              *listen,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}

	errCh := make(chan error, 1)
	go func() {
		if *cert != "" || *key != "" {
			log.Printf("carrel-relay listening with TLS on %s", *listen)
			errCh <- srv.ListenAndServeTLS(*cert, *key)
		} else {
			log.Printf("carrel-relay listening on %s", *listen)
			errCh <- srv.ListenAndServe()
		}
	}()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)

	select {
	case sig := <-sigCh:
		log.Printf("carrel-relay received %s, shutting down", sig)
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(ctx)
	case err := <-errCh:
		if err != nil && err != http.ErrServerClosed {
			log.Fatalf("carrel-relay: %v", err)
		}
	}
}

func envOr(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}
