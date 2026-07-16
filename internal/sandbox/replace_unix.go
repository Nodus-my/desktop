//go:build !windows

package sandbox

import "os"

func replaceWorkspaceFile(root *os.Root, _ string, source, destination string) error {
	return root.Rename(source, destination)
}
