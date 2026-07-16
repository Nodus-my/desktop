package app

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/Nodus-my/desktop/internal/config"
	"github.com/Nodus-my/desktop/internal/sandbox"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type pairingContextKey struct{}

type workspaceListInput struct{}

type workspaceView struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	ReadOnly bool   `json:"readOnly"`
	Exec     bool   `json:"exec"`
}

type workspaceListOutput struct {
	Workspaces []workspaceView `json:"workspaces"`
}

type directoryListInput struct {
	WorkspaceID string `json:"workspaceId" jsonschema:"authorized workspace identifier"`
	Path        string `json:"path,omitempty" jsonschema:"path relative to the workspace root"`
}

type directoryListOutput struct {
	Entries []sandbox.Entry `json:"entries"`
}

type fileReadInput struct {
	WorkspaceID string `json:"workspaceId" jsonschema:"authorized workspace identifier"`
	Path        string `json:"path" jsonschema:"file path relative to the workspace root"`
}

type fileReadOutput struct {
	Content string `json:"content"`
}

type fileWriteInput struct {
	WorkspaceID string `json:"workspaceId" jsonschema:"authorized workspace identifier"`
	Path        string `json:"path" jsonschema:"file path relative to the workspace root"`
	Content     string `json:"content" jsonschema:"complete UTF-8 file content"`
}

type fileWriteOutput struct {
	Written bool `json:"written"`
}

type commandRunInput struct {
	WorkspaceID   string   `json:"workspaceId" jsonschema:"authorized workspace identifier"`
	Directory     string   `json:"directory,omitempty" jsonschema:"working directory relative to the workspace root"`
	Command       string   `json:"command" jsonschema:"executable name or path"`
	Args          []string `json:"args,omitempty" jsonschema:"arguments passed directly to the executable without a shell"`
	TimeoutSecond int      `json:"timeoutSeconds,omitempty" jsonschema:"timeout from 1 to 600 seconds"`
}

func newToolServer(store *config.Store) *mcp.Server {
	server := mcp.NewServer(&mcp.Implementation{Name: "nodus-desktop-sandbox", Version: "0.1.0"}, nil)
	mcp.AddTool(server, &mcp.Tool{
		Name:        "workspace_list",
		Description: "List workspaces authorized for this connection and their read, write, and command permissions.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, _ workspaceListInput) (*mcp.CallToolResult, workspaceListOutput, error) {
		pairing, err := pairingFromContext(ctx)
		if err != nil {
			return nil, workspaceListOutput{}, err
		}
		cfg, err := store.Load()
		if err != nil {
			return nil, workspaceListOutput{}, err
		}
		output := workspaceListOutput{}
		for _, workspace := range cfg.Workspaces {
			if slices.Contains(pairing.WorkspaceIDs, workspace.ID) {
				output.Workspaces = append(output.Workspaces, workspaceView{
					ID: workspace.ID, Name: workspace.Name, ReadOnly: !workspace.Write, Exec: workspace.Exec,
				})
			}
		}
		return nil, output, nil
	})

	mcp.AddTool(server, &mcp.Tool{
		Name:        "directory_list",
		Description: "List files and directories beneath an authorized workspace root.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, input directoryListInput) (*mcp.CallToolResult, directoryListOutput, error) {
		workspace, err := authorizedWorkspace(ctx, store, input.WorkspaceID)
		if err != nil {
			return nil, directoryListOutput{}, err
		}
		entries, err := sandbox.List(workspace, input.Path)
		return nil, directoryListOutput{Entries: entries}, err
	})

	mcp.AddTool(server, &mcp.Tool{
		Name:        "file_read",
		Description: "Read a UTF-8 text file beneath an authorized workspace root.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, input fileReadInput) (*mcp.CallToolResult, fileReadOutput, error) {
		workspace, err := authorizedWorkspace(ctx, store, input.WorkspaceID)
		if err != nil {
			return nil, fileReadOutput{}, err
		}
		content, err := sandbox.Read(workspace, input.Path)
		return nil, fileReadOutput{Content: content}, err
	})

	mcp.AddTool(server, &mcp.Tool{
		Name:        "file_write",
		Description: "Atomically write a UTF-8 text file when write access is enabled for the workspace.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, input fileWriteInput) (*mcp.CallToolResult, fileWriteOutput, error) {
		workspace, err := authorizedWorkspace(ctx, store, input.WorkspaceID)
		if err != nil {
			return nil, fileWriteOutput{}, err
		}
		err = sandbox.Write(workspace, input.Path, input.Content)
		return nil, fileWriteOutput{Written: err == nil}, err
	})

	mcp.AddTool(server, &mcp.Tool{
		Name:        "command_run",
		Description: "Run an executable in an authorized workspace when command execution is enabled. Arguments are passed without a shell.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, input commandRunInput) (*mcp.CallToolResult, sandbox.CommandResult, error) {
		workspace, err := authorizedWorkspace(ctx, store, input.WorkspaceID)
		if err != nil {
			return nil, sandbox.CommandResult{}, err
		}
		if input.TimeoutSecond < 0 {
			return nil, sandbox.CommandResult{}, errors.New("timeoutSeconds must be positive")
		}
		result, err := sandbox.Run(ctx, workspace, input.Directory, input.Command, input.Args, time.Duration(input.TimeoutSecond)*time.Second)
		return nil, result, err
	})
	return server
}

func pairingFromContext(ctx context.Context) (config.Pairing, error) {
	pairing, ok := ctx.Value(pairingContextKey{}).(config.Pairing)
	if !ok {
		return config.Pairing{}, errors.New("unauthorized connection")
	}
	return pairing, nil
}

func authorizedWorkspace(ctx context.Context, store *config.Store, id string) (config.Workspace, error) {
	pairing, err := pairingFromContext(ctx)
	if err != nil {
		return config.Workspace{}, err
	}
	if !slices.Contains(pairing.WorkspaceIDs, id) {
		return config.Workspace{}, errors.New("workspace is not authorized for this connection")
	}
	cfg, err := store.Load()
	if err != nil {
		return config.Workspace{}, err
	}
	workspace, ok := cfg.Workspace(id)
	if !ok {
		return config.Workspace{}, fmt.Errorf("workspace %q not found", id)
	}
	return workspace, nil
}
