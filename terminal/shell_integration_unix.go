//go:build !windows

package terminal

import (
	"fmt"
	"os"
	"strconv"
	"syscall"
)

func shellIntegrationUserKey() string {
	return strconv.Itoa(os.Geteuid())
}

func validateShellScriptDir(dir string) error {
	info, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("shell integration path %q is a symlink", dir)
	}
	if !info.IsDir() {
		return fmt.Errorf("shell integration path %q is not a directory", dir)
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return fmt.Errorf("cannot verify ownership of %q", dir)
	}
	euid := uint32(os.Geteuid())
	if stat.Uid != euid {
		return fmt.Errorf("shell integration path %q owned by uid %d, want %d", dir, stat.Uid, euid)
	}
	if info.Mode().Perm() != 0o700 {
		if err := os.Chmod(dir, 0o700); err != nil {
			return err
		}
	}
	return nil
}

func isValidShellScriptFile(info os.FileInfo) bool {
	if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		return false
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || stat.Uid != uint32(os.Geteuid()) {
		return false
	}
	return info.Mode().Perm() == 0o600
}
