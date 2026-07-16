package sandbox

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Nodus-my/desktop/internal/config"
)

const (
	maxReadBytes   = 4 << 20
	maxWriteBytes  = 4 << 20
	maxOutputBytes = 1 << 20
	maxTimeout     = 10 * time.Minute
)

type Entry struct {
	Name  string `json:"name"`
	IsDir bool   `json:"isDir"`
	Size  int64  `json:"size,omitempty"`
}

type CommandResult struct {
	ExitCode  int    `json:"exitCode"`
	Stdout    string `json:"stdout"`
	Stderr    string `json:"stderr"`
	Truncated bool   `json:"truncated"`
	TimedOut  bool   `json:"timedOut"`
}

func List(workspace config.Workspace, name string) ([]Entry, error) {
	root, err := os.OpenRoot(workspace.Path)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	name = cleanRelative(name)
	entries, err := fs.ReadDir(root.FS(), name)
	if err != nil {
		return nil, err
	}
	result := make([]Entry, 0, len(entries))
	for _, entry := range entries {
		item := Entry{Name: entry.Name(), IsDir: entry.IsDir()}
		if info, infoErr := entry.Info(); infoErr == nil {
			item.Size = info.Size()
		}
		result = append(result, item)
	}
	return result, nil
}

func Read(workspace config.Workspace, name string) (string, error) {
	root, err := os.OpenRoot(workspace.Path)
	if err != nil {
		return "", err
	}
	defer root.Close()
	file, err := root.Open(cleanRelative(name))
	if err != nil {
		return "", err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return "", err
	}
	if info.Size() > maxReadBytes {
		return "", fmt.Errorf("file exceeds %d bytes", maxReadBytes)
	}
	data, err := fs.ReadFile(root.FS(), cleanRelative(name))
	if err != nil {
		return "", err
	}
	if !utf8.Valid(data) {
		return "", errors.New("file is not valid UTF-8")
	}
	return string(data), nil
}

func Write(workspace config.Workspace, name, content string) error {
	if !workspace.Write {
		return errors.New("workspace is read-only")
	}
	if len(content) > maxWriteBytes {
		return fmt.Errorf("content exceeds %d bytes", maxWriteBytes)
	}
	root, err := os.OpenRoot(workspace.Path)
	if err != nil {
		return err
	}
	defer root.Close()
	name = cleanRelative(name)
	parent := filepath.Dir(name)
	if parent != "." {
		if err := root.MkdirAll(parent, 0o755); err != nil {
			return err
		}
	}
	tmpID, err := config.NewID("write")
	if err != nil {
		return err
	}
	tmp := filepath.Join(parent, "."+tmpID+".tmp")
	if err := root.WriteFile(tmp, []byte(content), 0o644); err != nil {
		return err
	}
	defer root.Remove(tmp)
	return replaceWorkspaceFile(root, workspace.Path, tmp, name)
}

func Run(ctx context.Context, workspace config.Workspace, directory, command string, args []string, timeout time.Duration) (CommandResult, error) {
	if !workspace.Exec {
		return CommandResult{}, errors.New("command execution is disabled for this workspace")
	}
	if command == "" {
		return CommandResult{}, errors.New("command is required")
	}
	if timeout <= 0 {
		timeout = 2 * time.Minute
	}
	if timeout > maxTimeout {
		timeout = maxTimeout
	}
	root, err := os.OpenRoot(workspace.Path)
	if err != nil {
		return CommandResult{}, err
	}
	defer root.Close()
	directoryRoot, err := root.OpenRoot(cleanRelative(directory))
	if err != nil {
		return CommandResult{}, err
	}
	defer directoryRoot.Close()

	commandContext, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(commandContext, command, args...)
	cmd.Dir = directoryRoot.Name()
	configureProcess(cmd)
	stdout := &limitedBuffer{limit: maxOutputBytes}
	stderr := &limitedBuffer{limit: maxOutputBytes}
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	err = cmd.Run()
	result := CommandResult{
		ExitCode:  exitCode(err),
		Stdout:    stdout.String(),
		Stderr:    stderr.String(),
		Truncated: stdout.truncated || stderr.truncated,
		TimedOut:  errors.Is(commandContext.Err(), context.DeadlineExceeded),
	}
	if result.TimedOut {
		killProcessTree(cmd)
	}
	if err != nil {
		var exitErr *exec.ExitError
		if !errors.As(err, &exitErr) && !result.TimedOut {
			return result, err
		}
	}
	return result, nil
}

func cleanRelative(name string) string {
	name = filepath.Clean(strings.TrimSpace(name))
	if name == "" || name == string(filepath.Separator) {
		return "."
	}
	return name
}

func exitCode(err error) int {
	if err == nil {
		return 0
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return exitErr.ExitCode()
	}
	return -1
}

type limitedBuffer struct {
	bytes.Buffer
	limit     int
	truncated bool
}

func (buffer *limitedBuffer) Write(data []byte) (int, error) {
	originalLength := len(data)
	remaining := buffer.limit - buffer.Len()
	if remaining <= 0 {
		buffer.truncated = true
		return originalLength, nil
	}
	if len(data) > remaining {
		data = data[:remaining]
		buffer.truncated = true
	}
	_, _ = buffer.Buffer.Write(data)
	return originalLength, nil
}
