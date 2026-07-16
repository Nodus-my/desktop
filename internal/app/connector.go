package app

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"

	"github.com/Nodus-my/desktop/internal/config"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"tailscale.com/tsnet"
)

func ConnectMCP(ctx context.Context, store *config.Store, encodedPairCode, authKey string) error {
	pairCode, err := config.DecodePairCode(encodedPairCode)
	if err != nil {
		return err
	}
	ts := &tsnet.Server{
		Dir:       filepath.Join(store.Dir(), "tsnet-connector"),
		Hostname:  "nodus-desktop-agent",
		AuthKey:   firstNonEmpty(authKey, os.Getenv("TS_AUTHKEY")),
		Ephemeral: false,
	}
	defer ts.Close()
	if _, err := ts.Up(ctx); err != nil {
		return fmt.Errorf("start embedded Tailscale: %w", err)
	}
	httpClient := ts.HTTPClient()
	next := httpClient.Transport
	if next == nil {
		next = http.DefaultTransport
	}
	httpClient.Transport = bearerTransport{token: pairCode.Token, next: next}
	client := mcp.NewClient(&mcp.Implementation{Name: "nodus-desktop-connector", Version: "0.1.0"}, nil)
	remote, err := client.Connect(ctx, &mcp.StreamableClientTransport{
		Endpoint:             pairCode.Endpoint,
		HTTPClient:           httpClient,
		DisableStandaloneSSE: true,
	}, nil)
	if err != nil {
		return fmt.Errorf("connect to desktop sandbox: %w", err)
	}
	defer remote.Close()
	tools, err := remote.ListTools(ctx, nil)
	if err != nil {
		return fmt.Errorf("list remote tools: %w", err)
	}
	local := mcp.NewServer(&mcp.Implementation{Name: "nodus-desktop", Version: "0.1.0"}, nil)
	for _, remoteTool := range tools.Tools {
		tool := *remoteTool
		local.AddTool(&tool, func(callContext context.Context, request *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			return remote.CallTool(callContext, &mcp.CallToolParams{
				Name:      request.Params.Name,
				Arguments: request.Params.Arguments,
			})
		})
	}
	return local.Run(ctx, &mcp.StdioTransport{})
}

type bearerTransport struct {
	token string
	next  http.RoundTripper
}

func (transport bearerTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	clone := request.Clone(request.Context())
	clone.Header.Set("Authorization", "Bearer "+transport.token)
	return transport.next.RoundTrip(clone)
}
