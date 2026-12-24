//go:build windows

package terminal

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/UserExistsError/conpty"
)

func newTerminalImpl(opts StartOptions) (*terminalImpl, error) {
	// 查找 shell
	shell, err := exec.LookPath("powershell.exe")
	if err != nil || shell == "" {
		shell = "cmd.exe"
	}
	if shell == "" {
		return nil, fmt.Errorf("no supported shell found")
	}

	// 获取工作目录
	workingDir := "."
	if executable, err := os.Executable(); err == nil {
		workingDir = filepath.Dir(executable)
	}
	workingDir = resolveStartWorkingDir(opts.Cwd, workingDir)

	launch := prepareShellIntegration(shell, os.Environ(), opts.ShellIntegration)
	commandLine := launch.cmdline
	cmdline := launch.cmdline
	shellIntegration := launch.enabled

	// 启动 ConPTY；若注入参数启动失败则回退到普通 Shell
	tty, err := conpty.Start(commandLine, conpty.ConPtyWorkDir(workingDir))
	if err != nil && shellIntegration {
		cmdline = shell
		shellIntegration = false
		tty, err = conpty.Start(shell, conpty.ConPtyWorkDir(workingDir))
	}
	if err != nil {
		return nil, fmt.Errorf("failed to start conpty: %v", err)
	}

	// 设置初始终端大小
	tty.Resize(80, 24)

	return &terminalImpl{
		shell:            shell,
		cmdline:          cmdline,
		workingDir:       workingDir,
		shellIntegration: shellIntegration,
		term: &windowsTerminal{
			tty:              tty,
			shell:            shell,
			cmdline:          cmdline,
			workingDir:       workingDir,
			shellIntegration: shellIntegration,
		},
	}, nil
}

type windowsTerminal struct {
	tty              *conpty.ConPty
	shell            string
	cmdline          string
	workingDir       string
	shellIntegration bool
	closed           bool
}

func (t *windowsTerminal) Close() error {
	if t.closed {
		return nil
	}
	if err := t.tty.Close(); err != nil {
		return err
	}
	t.closed = true
	return nil
}

func (t *windowsTerminal) Read(p []byte) (int, error) {
	return t.tty.Read(p)
}

func (t *windowsTerminal) Write(p []byte) (int, error) {
	return t.tty.Write(p)
}

func (t *windowsTerminal) Resize(cols, rows int) error {
	return t.tty.Resize(cols, rows)
}

func (t *windowsTerminal) Wait() error {
	_, err := t.tty.Wait(context.Background())
	return err
}
