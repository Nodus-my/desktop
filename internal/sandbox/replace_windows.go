//go:build windows

package sandbox

import (
	"os"
	"path/filepath"

	"golang.org/x/sys/windows"
)

func replaceWorkspaceFile(_ *os.Root, workspacePath, source, destination string) error {
	from, err := windows.UTF16PtrFromString(filepath.Join(workspacePath, source))
	if err != nil {
		return err
	}
	to, err := windows.UTF16PtrFromString(filepath.Join(workspacePath, destination))
	if err != nil {
		return err
	}
	return windows.MoveFileEx(from, to, windows.MOVEFILE_REPLACE_EXISTING|windows.MOVEFILE_WRITE_THROUGH)
}
