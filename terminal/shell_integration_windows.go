//go:build windows

package terminal

import (
	"fmt"
	"os"
	"os/user"
	"syscall"

	"golang.org/x/sys/windows"
)

func shellIntegrationUserKey() string {
	if cur, err := user.Current(); err == nil {
		if key := sanitizePathToken(cur.Uid); key != "" {
			return key
		}
		if key := sanitizePathToken(cur.Username); key != "" {
			return key
		}
	}
	if key := sanitizePathToken(os.Getenv("USERNAME")); key != "" {
		return key
	}
	return "default"
}

func hasWindowsReparsePoint(info os.FileInfo) bool {
	if info.Mode()&os.ModeSymlink != 0 {
		return true
	}
	if attr, ok := info.Sys().(*syscall.Win32FileAttributeData); ok {
		return attr.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0
	}
	return false
}

func verifyWindowsDirOwner(dir string) error {
	sd, err := windows.GetNamedSecurityInfo(dir, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION)
	if err != nil {
		return fmt.Errorf("cannot verify ownership of %q: %w", dir, err)
	}
	if sd == nil {
		// 无安全描述符的文件系统（如 FAT32/exFAT）无法校验属主
		return nil
	}
	owner, _, err := sd.Owner()
	if err != nil || owner == nil {
		return fmt.Errorf("cannot read owner SID of %q: %v", dir, err)
	}
	tokenUser, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return fmt.Errorf("cannot read current token user: %w", err)
	}
	if owner.Equals(tokenUser.User.Sid) {
		return nil
	}
	for _, wellKnown := range []windows.WELL_KNOWN_SID_TYPE{
		windows.WinLocalSystemSid,
		windows.WinBuiltinAdministratorsSid,
	} {
		if sid, sidErr := windows.CreateWellKnownSid(wellKnown); sidErr == nil && owner.Equals(sid) {
			return nil
		}
	}
	return fmt.Errorf("shell integration path %q owned by unexpected SID %s", dir, owner.String())
}

func validateShellScriptDir(dir string) error {
	info, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if hasWindowsReparsePoint(info) {
		return fmt.Errorf("shell integration path %q is a symlink or reparse point", dir)
	}
	if !info.IsDir() {
		return fmt.Errorf("shell integration path %q is not a directory", dir)
	}
	return verifyWindowsDirOwner(dir)
}

func isValidShellScriptFile(info os.FileInfo) bool {
	return !hasWindowsReparsePoint(info) && info.Mode().IsRegular()
}
