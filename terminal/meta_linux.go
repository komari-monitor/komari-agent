//go:build linux

package terminal

import (
	"fmt"
	"os"
	"strings"

	"golang.org/x/sys/unix"
)

func readProcComm(pid int) (string, error) {
	if pid <= 0 {
		return "", fmt.Errorf("invalid pid %d", pid)
	}
	data, err := os.ReadFile(fmt.Sprintf("/proc/%d/comm", pid))
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(data)), nil
}

func readProcCwd(pid int) (string, error) {
	if pid <= 0 {
		return "", fmt.Errorf("invalid pid %d", pid)
	}
	return os.Readlink(fmt.Sprintf("/proc/%d/cwd", pid))
}

// InspectMeta 采集当前 PTY 前台进程组与 Shell 进程信息（微秒级无锁读取 /proc）。
func (t *unixTerminal) InspectMeta() TerminalMeta {
	meta := TerminalMeta{
		Shell:            t.shell,
		Cmdline:          t.cmdline,
		ShellIntegration: t.shellIntegration,
	}
	if t.cmd == nil || t.cmd.Process == nil || t.cmd.Process.Pid <= 0 {
		return meta
	}

	shellPID := t.cmd.Process.Pid
	meta.PID = shellPID

	fgPID := shellPID
	if t.tty != nil {
		if rawConn, err := t.tty.SyscallConn(); err == nil {
			var pgid int
			var ioctlErr error
			if ctrlErr := rawConn.Control(func(fd uintptr) {
				pgid, ioctlErr = unix.IoctlGetInt(int(fd), unix.TIOCGPGRP)
			}); ctrlErr == nil && ioctlErr == nil && pgid > 0 {
				fgPID = pgid
			}
		}
	}

	if comm, err := readProcComm(fgPID); err == nil && comm != "" {
		meta.FgPID = fgPID
		meta.FgProcess = comm
	} else if comm, err := readProcComm(shellPID); err == nil && comm != "" {
		meta.FgPID = shellPID
		meta.FgProcess = comm
		fgPID = shellPID
	}

	if cwd, err := readProcCwd(fgPID); err == nil && cwd != "" {
		meta.Cwd = cwd
	} else if fgPID != shellPID {
		if cwd, err := readProcCwd(shellPID); err == nil && cwd != "" {
			meta.Cwd = cwd
		}
	}

	return meta
}
