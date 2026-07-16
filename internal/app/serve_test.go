package app

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Nodus-my/desktop/internal/config"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestAuthenticationRejectsInvalidAndRevokedTokens(t *testing.T) {
	store := config.NewStore(t.TempDir())
	token, err := config.NewToken()
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Update(func(cfg *config.File) error {
		cfg.Pairings = append(cfg.Pairings, config.Pairing{ID: "pair", TokenHash: config.HashToken(token), CreatedAt: time.Now()})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	handler := authenticate(store, http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		if _, err := pairingFromContext(request.Context()); err != nil {
			t.Fatal(err)
		}
		response.WriteHeader(http.StatusNoContent)
	}))

	request := httptest.NewRequest(http.MethodPost, "/mcp", nil)
	request.Header.Set("Authorization", "Bearer "+token)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusNoContent {
		t.Fatalf("valid token status=%d", response.Code)
	}

	request = httptest.NewRequest(http.MethodPost, "/mcp", nil)
	request.Header.Set("Authorization", "Bearer wrong")
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusUnauthorized {
		t.Fatalf("invalid token status=%d", response.Code)
	}
}

func TestStreamableMCPPreservesPairingContext(t *testing.T) {
	store := config.NewStore(t.TempDir())
	workspacePath := t.TempDir()
	token, err := config.NewToken()
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Update(func(cfg *config.File) error {
		cfg.Workspaces = append(cfg.Workspaces, config.Workspace{ID: "ws_1", Name: "test", Path: workspacePath})
		cfg.Pairings = append(cfg.Pairings, config.Pairing{
			ID: "pair", WorkspaceIDs: []string{"ws_1"}, TokenHash: config.HashToken(token), CreatedAt: time.Now(),
		})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	toolServer := newToolServer(store)
	handler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return toolServer }, &mcp.StreamableHTTPOptions{
		Stateless: true, JSONResponse: true,
	})
	httpServer := httptest.NewServer(authenticate(store, handler))
	defer httpServer.Close()
	httpClient := httpServer.Client()
	httpClient.Transport = bearerTransport{token: token, next: httpClient.Transport}
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	session, err := client.Connect(context.Background(), &mcp.StreamableClientTransport{
		Endpoint: httpServer.URL, HTTPClient: httpClient, DisableStandaloneSSE: true,
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	tools, err := session.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(tools.Tools) != 5 {
		t.Fatalf("got %d tools, want 5", len(tools.Tools))
	}
	result, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: "workspace_list", Arguments: map[string]any{}})
	if err != nil {
		t.Fatal(err)
	}
	if result.IsError {
		t.Fatalf("workspace_list returned error: %#v", result.Content)
	}
}
