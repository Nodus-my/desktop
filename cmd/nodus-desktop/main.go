package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/Nodus-my/desktop/internal/app"
	"github.com/Nodus-my/desktop/internal/config"
)

var version = "0.1.0-dev"

func main() {
	if err := run(os.Args[1:]); err != nil {
		log.Printf("error: %v", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		printUsage()
		return nil
	}
	store, err := config.DefaultStore()
	if err != nil {
		return err
	}
	switch args[0] {
	case "serve":
		return serve(store, args[1:])
	case "mcp":
		return connectMCP(store, args[1:])
	case "workspace":
		return workspace(store, args[1:])
	case "pair":
		return pair(store, args[1:])
	case "version", "--version", "-v":
		fmt.Println(version)
		return nil
	case "help", "--help", "-h":
		printUsage()
		return nil
	default:
		return fmt.Errorf("unknown command %q", args[0])
	}
}

func serve(store *config.Store, args []string) error {
	hostname, args := takeOption(args, "--hostname")
	authKey, args := takeOption(args, "--auth-key")
	if len(args) != 0 {
		return fmt.Errorf("unexpected serve arguments: %s", strings.Join(args, " "))
	}
	if err := store.Update(func(cfg *config.File) error {
		if hostname != "" {
			cfg.Hostname = sanitizeHostname(hostname)
		}
		if cfg.Hostname == "" {
			cfg.Hostname = defaultHostname()
		}
		return nil
	}); err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return app.Serve(ctx, store, authKey)
}

func connectMCP(store *config.Store, args []string) error {
	pairCode, args := takeOption(args, "--pair")
	authKey, args := takeOption(args, "--auth-key")
	if len(args) != 0 {
		return fmt.Errorf("unexpected mcp arguments: %s", strings.Join(args, " "))
	}
	if pairCode == "" {
		pairCode = os.Getenv("NODUS_DESKTOP_PAIR")
	}
	if pairCode == "" {
		return errors.New("mcp requires --pair or NODUS_DESKTOP_PAIR")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return app.ConnectMCP(ctx, store, pairCode, authKey)
}

func workspace(store *config.Store, args []string) error {
	if len(args) == 0 {
		return errors.New("workspace requires add, list, grant, or revoke")
	}
	switch args[0] {
	case "add":
		name, rest := takeOption(args[1:], "--name")
		if len(rest) != 1 {
			return errors.New("usage: nodus-desktop workspace add <path> [--name NAME]")
		}
		path, err := filepath.Abs(rest[0])
		if err != nil {
			return err
		}
		path, err = filepath.EvalSymlinks(path)
		if err != nil {
			return err
		}
		info, err := os.Stat(path)
		if err != nil {
			return err
		}
		if !info.IsDir() {
			return errors.New("workspace path must be a directory")
		}
		if name == "" {
			name = filepath.Base(path)
		}
		id, err := config.NewID("ws")
		if err != nil {
			return err
		}
		if err := store.Update(func(cfg *config.File) error {
			for _, existing := range cfg.Workspaces {
				if existing.Path == path {
					return fmt.Errorf("workspace already exists as %s", existing.ID)
				}
			}
			cfg.Workspaces = append(cfg.Workspaces, config.Workspace{ID: id, Name: name, Path: path})
			return nil
		}); err != nil {
			return err
		}
		fmt.Printf("%s\t%s\t%s\tread-only\n", id, name, path)
		return nil
	case "list":
		cfg, err := store.Load()
		if err != nil {
			return err
		}
		for _, item := range cfg.Workspaces {
			fmt.Printf("%s\t%s\t%s\twrite=%t exec=%t\n", item.ID, item.Name, item.Path, item.Write, item.Exec)
		}
		return nil
	case "grant":
		write, rest := takeFlag(args[1:], "--write")
		execAccess, rest := takeFlag(rest, "--exec")
		if len(rest) != 1 || (!write && !execAccess) {
			return errors.New("usage: nodus-desktop workspace grant <id> [--write] [--exec]")
		}
		id := rest[0]
		return store.Update(func(cfg *config.File) error {
			for index := range cfg.Workspaces {
				if cfg.Workspaces[index].ID == id {
					cfg.Workspaces[index].Write = cfg.Workspaces[index].Write || write
					cfg.Workspaces[index].Exec = cfg.Workspaces[index].Exec || execAccess
					return nil
				}
			}
			return fmt.Errorf("workspace %q not found", id)
		})
	case "revoke":
		if len(args) != 2 {
			return errors.New("usage: nodus-desktop workspace revoke <id>")
		}
		id := args[1]
		return store.Update(func(cfg *config.File) error {
			before := len(cfg.Workspaces)
			cfg.Workspaces = slices.DeleteFunc(cfg.Workspaces, func(item config.Workspace) bool { return item.ID == id })
			if len(cfg.Workspaces) == before {
				return fmt.Errorf("workspace %q not found", id)
			}
			for index := range cfg.Pairings {
				cfg.Pairings[index].WorkspaceIDs = slices.DeleteFunc(cfg.Pairings[index].WorkspaceIDs, func(value string) bool { return value == id })
			}
			return nil
		})
	default:
		return fmt.Errorf("unknown workspace command %q", args[0])
	}
}

func pair(store *config.Store, args []string) error {
	if len(args) == 0 {
		return errors.New("pair requires create, list, or revoke")
	}
	switch args[0] {
	case "create":
		workspaceID, rest := takeOption(args[1:], "--workspace")
		if workspaceID == "" || len(rest) != 0 {
			return errors.New("usage: nodus-desktop pair create --workspace <id>")
		}
		pairID, err := config.NewID("pair")
		if err != nil {
			return err
		}
		token, err := config.NewToken()
		if err != nil {
			return err
		}
		var hostname string
		if err := store.Update(func(cfg *config.File) error {
			if _, ok := cfg.Workspace(workspaceID); !ok {
				return fmt.Errorf("workspace %q not found", workspaceID)
			}
			if cfg.Hostname == "" {
				cfg.Hostname = defaultHostname()
			}
			hostname = cfg.Hostname
			cfg.Pairings = append(cfg.Pairings, config.Pairing{
				ID: pairID, WorkspaceIDs: []string{workspaceID}, TokenHash: config.HashToken(token), CreatedAt: time.Now().UTC(),
			})
			return nil
		}); err != nil {
			return err
		}
		code, err := config.EncodePairCode(config.PairCode{
			Version: config.Version, Endpoint: fmt.Sprintf("http://%s:%d/mcp", hostname, app.MCPPort), Token: token,
		})
		if err != nil {
			return err
		}
		fmt.Println(code)
		return nil
	case "list":
		cfg, err := store.Load()
		if err != nil {
			return err
		}
		for _, item := range cfg.Pairings {
			status := "active"
			if item.RevokedAt != nil {
				status = "revoked"
			}
			fmt.Printf("%s\t%s\t%s\t%s\n", item.ID, strings.Join(item.WorkspaceIDs, ","), item.CreatedAt.Format(time.RFC3339), status)
		}
		return nil
	case "revoke":
		if len(args) != 2 {
			return errors.New("usage: nodus-desktop pair revoke <id>")
		}
		id := args[1]
		return store.Update(func(cfg *config.File) error {
			for index := range cfg.Pairings {
				if cfg.Pairings[index].ID == id {
					now := time.Now().UTC()
					cfg.Pairings[index].RevokedAt = &now
					return nil
				}
			}
			return fmt.Errorf("pairing %q not found", id)
		})
	default:
		return fmt.Errorf("unknown pair command %q", args[0])
	}
}

func takeOption(args []string, name string) (string, []string) {
	for index := 0; index < len(args); index++ {
		if args[index] == name && index+1 < len(args) {
			return args[index+1], append(slices.Clone(args[:index]), args[index+2:]...)
		}
	}
	return "", args
}

func takeFlag(args []string, name string) (bool, []string) {
	for index, arg := range args {
		if arg == name {
			return true, append(slices.Clone(args[:index]), args[index+1:]...)
		}
	}
	return false, args
}

func defaultHostname() string {
	hostname, _ := os.Hostname()
	return sanitizeHostname("nodus-" + hostname)
}

func sanitizeHostname(value string) string {
	value = strings.ToLower(value)
	var builder strings.Builder
	for _, char := range value {
		if char >= 'a' && char <= 'z' || char >= '0' && char <= '9' || char == '-' {
			builder.WriteRune(char)
		} else {
			builder.WriteByte('-')
		}
	}
	return strings.Trim(strings.Join(strings.FieldsFunc(builder.String(), func(char rune) bool { return char == '-' }), "-"), "-")
}

func printUsage() {
	fmt.Printf(`Nodus Desktop Sandbox %s (%s/%s)

Usage:
  nodus-desktop serve [--hostname NAME] [--auth-key TSKEY]
  nodus-desktop workspace add <path> [--name NAME]
  nodus-desktop workspace list
  nodus-desktop workspace grant <id> [--write] [--exec]
  nodus-desktop workspace revoke <id>
  nodus-desktop pair create --workspace <id>
  nodus-desktop pair list
  nodus-desktop pair revoke <id>
  nodus-desktop mcp --pair <code> [--auth-key TSKEY]
`, version, runtime.GOOS, runtime.GOARCH)
}
