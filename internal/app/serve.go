package app

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Nodus-my/desktop/internal/config"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"tailscale.com/tsnet"
)

const MCPPort = 34875

func Serve(ctx context.Context, store *config.Store, authKey string) error {
	cfg, err := store.Load()
	if err != nil {
		return err
	}
	if cfg.Hostname == "" {
		return errors.New("hostname is not configured; run `nodus-desktop serve --hostname NAME`")
	}
	ts := &tsnet.Server{
		Dir:      filepath.Join(store.Dir(), "tsnet-host"),
		Hostname: cfg.Hostname,
		AuthKey:  firstNonEmpty(authKey, os.Getenv("TS_AUTHKEY")),
	}
	defer ts.Close()
	status, err := ts.Up(ctx)
	if err != nil {
		return fmt.Errorf("start embedded Tailscale: %w", err)
	}
	listener, err := ts.Listen("tcp", fmt.Sprintf(":%d", MCPPort))
	if err != nil {
		return fmt.Errorf("listen on tailnet: %w", err)
	}
	defer listener.Close()

	server := newToolServer(store)
	handler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, &mcp.StreamableHTTPOptions{
		Stateless:      true,
		JSONResponse:   true,
		SessionTimeout: 5 * time.Minute,
	})
	httpServer := &http.Server{Handler: authenticate(store, handler), ReadHeaderTimeout: 10 * time.Second}
	go func() {
		<-ctx.Done()
		_ = httpServer.Close()
	}()
	address := cfg.Hostname
	if status.Self != nil && status.Self.DNSName != "" {
		address = strings.TrimSuffix(status.Self.DNSName, ".")
	}
	log.Printf("Nodus Desktop Sandbox available at http://%s:%d/mcp", address, MCPPort)
	if err := httpServer.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

func authenticate(store *config.Store, next http.Handler) http.Handler {
	return http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		authorization := request.Header.Get("Authorization")
		if !strings.HasPrefix(authorization, "Bearer ") {
			http.Error(response, "missing bearer token", http.StatusUnauthorized)
			return
		}
		cfg, err := store.Load()
		if err != nil {
			http.Error(response, "configuration unavailable", http.StatusInternalServerError)
			return
		}
		pairing, ok := cfg.PairingForToken(strings.TrimSpace(strings.TrimPrefix(authorization, "Bearer ")))
		if !ok {
			http.Error(response, "invalid or revoked pairing", http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(response, request.WithContext(context.WithValue(request.Context(), pairingContextKey{}, pairing)))
	})
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}
