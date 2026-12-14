//go:build !linux && !windows

package terminal

import (
	"github.com/shirou/gopsutil/v4/process"
	"golang.org/x/sys/unix"
)

// InspectMeta 通过 TIOCGPGRP 与 gopsutil 获取 macOS / BSD 终端的前台进程与 CWD。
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

	readProc := func(pid int) (string, string, bool) {
		p, err := process.NewProcess(int32(pid))
		if err != nil {
			return "", "", false
		}
		name, err := p.Name()
		if err != nil || name == "" {
			return "", "", false
		}
		cwd, _ := p.Cwd()
		return name, cwd, true
	}

	if name, cwd, ok := readProc(fgPID); ok {
		meta.FgPID = fgPID
		meta.FgProcess = name
		meta.Cwd = cwd
	} else if fgPID != shellPID {
		if name, cwd, ok := readProc(shellPID); ok {
			meta.FgPID = shellPID
			meta.FgProcess = name
			meta.Cwd = cwd
		}
	}

	if meta.Cwd == "" && fgPID != shellPID {
		if p, err := process.NewProcess(int32(shellPID)); err == nil {
			if cwd, err := p.Cwd(); err == nil {
				meta.Cwd = cwd
			}
		}
	}

	return meta
}
