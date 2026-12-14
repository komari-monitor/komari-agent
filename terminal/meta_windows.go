//go:build windows

package terminal

import (
	"strings"

	"github.com/shirou/gopsutil/v4/process"
)

func isConPtyHelperProcess(name string) bool {
	lower := strings.ToLower(strings.TrimSpace(name))
	return lower == "conhost.exe" || lower == "openconsole.exe"
}

// InspectMeta 采集 Windows ConPTY 终端进程树中的活跃前景进程与初始工作目录。
func (t *windowsTerminal) InspectMeta() TerminalMeta {
	meta := TerminalMeta{
		Shell:            t.shell,
		Cmdline:          t.cmdline,
		Cwd:              t.workingDir,
		ShellIntegration: t.shellIntegration,
	}
	if t.tty == nil {
		return meta
	}

	shellPID := t.tty.Pid()
	if shellPID <= 0 {
		return meta
	}
	meta.PID = shellPID
	meta.FgPID = shellPID

	shellProc, err := process.NewProcess(int32(shellPID))
	if err != nil {
		return meta
	}
	if name, err := shellProc.Name(); err == nil && name != "" {
		meta.FgProcess = name
	}
	if cwd, err := shellProc.Cwd(); err == nil && cwd != "" {
		meta.Cwd = cwd
	}

	// 向下遍历活跃子进程（跳过 ConPTY 内部辅助进程）识别前景命令
	curProc := shellProc
	for depth := 0; depth < 4; depth++ {
		children, err := curProc.Children()
		if err != nil || len(children) == 0 {
			break
		}
		var picked *process.Process
		var pickedName string
		for i := len(children) - 1; i >= 0; i-- {
			name, err := children[i].Name()
			if err != nil || name == "" || isConPtyHelperProcess(name) {
				continue
			}
			picked = children[i]
			pickedName = name
			break
		}
		if picked == nil {
			break
		}
		meta.FgPID = int(picked.Pid)
		meta.FgProcess = pickedName
		if cwd, err := picked.Cwd(); err == nil && cwd != "" {
			meta.Cwd = cwd
		}
		curProc = picked
	}

	return meta
}
