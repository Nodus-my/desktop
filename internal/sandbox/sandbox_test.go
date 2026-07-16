package sandbox

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/Nodus-my/desktop/internal/config"
)

func TestWorkspaceBoundaryAndPermissions(t *testing.T) {
	root := t.TempDir()
	outside := filepath.Join(t.TempDir(), "secret.txt")
	if err := os.WriteFile(filepath.Join(root, "readme.txt"), []byte("hello"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(outside, []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	workspace := config.Workspace{ID: "ws", Path: root}
	content, err := Read(workspace, "readme.txt")
	if err != nil || content != "hello" {
		t.Fatalf("read failed: content=%q err=%v", content, err)
	}
	if _, err := Read(workspace, "../secret.txt"); err == nil {
		t.Fatal("path traversal escaped the workspace")
	}
	if runtime.GOOS != "windows" {
		if err := os.Symlink(outside, filepath.Join(root, "escape")); err != nil {
			t.Fatal(err)
		}
		if _, err := Read(workspace, "escape"); err == nil {
			t.Fatal("symlink escaped the workspace")
		}
	}
	if err := Write(workspace, "new.txt", "blocked"); err == nil {
		t.Fatal("read-only workspace accepted a write")
	}
	workspace.Write = true
	if err := Write(workspace, "nested/new.txt", "written"); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(filepath.Join(root, "nested", "new.txt")); err != nil || string(got) != "written" {
		t.Fatalf("atomic write failed: content=%q err=%v", got, err)
	}
	if _, err := Run(context.Background(), workspace, ".", "unused", nil, time.Second); err == nil {
		t.Fatal("workspace without exec permission ran a command")
	}
}
