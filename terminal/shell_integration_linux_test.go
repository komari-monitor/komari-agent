//go:build linux

package terminal

import (
	"bytes"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/creack/pty"
)

func TestLinuxRealBashPTYAndProcMeta(t *testing.T) {
	t.Setenv("TMPDIR", t.TempDir())
	bashPath, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("bash not found")
	}

	baseEnv := []string{
		"PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin",
		"HOME=" + t.TempDir(),
		"TERM=xterm-256color",
		"LANG=C.UTF-8",
		"LC_ALL=C.UTF-8",
	}
	launch := prepareShellIntegration(bashPath, baseEnv, true)
	if !launch.enabled {
		t.Fatalf("expected shell integration enabled for bash")
	}

	cmd := exec.Command(bashPath, launch.args...)
	cmd.Env = launch.env

	tty, err := pty.Start(cmd)
	if err != nil {
		t.Fatalf("pty.Start failed: %v", err)
	}
	_ = pty.Setsize(tty, &pty.Winsize{Rows: 24, Cols: 120})

	ut := &unixTerminal{
		tty:              tty,
		cmd:              cmd,
		shell:            bashPath,
		cmdline:          launch.cmdline,
		shellIntegration: true,
	}
	defer func() {
		_ = ut.Close()
	}()

	var outMu sync.Mutex
	var outBuf bytes.Buffer
	stopRead := make(chan struct{})
	go func() {
		defer close(stopRead)
		buf := make([]byte, 4096)
		for {
			n, readErr := ut.Read(buf)
			if n > 0 {
				outMu.Lock()
				outBuf.Write(buf[:n])
				outMu.Unlock()
			}
			if readErr != nil {
				return
			}
		}
	}()

	waitForOutput := func(substr string, timeout time.Duration) bool {
		deadline := time.Now().Add(timeout)
		for time.Now().Before(deadline) {
			outMu.Lock()
			s := outBuf.String()
			outMu.Unlock()
			if strings.Contains(s, substr) {
				return true
			}
			time.Sleep(25 * time.Millisecond)
		}
		return false
	}

	if !waitForOutput("\x1b]633;P;Cwd=", 4*time.Second) {
		outMu.Lock()
		got := outBuf.String()
		outMu.Unlock()
		t.Fatalf("expected initial OSC 633;P;Cwd= from bash PTY, got %q", got)
	}
	if !waitForOutput("\x1b]633;A\a", 2*time.Second) || !waitForOutput("\x1b]633;B\a", 2*time.Second) {
		outMu.Lock()
		got := outBuf.String()
		outMu.Unlock()
		t.Fatalf("expected OSC 633;A and 633;B markers from bash PTY, got %q", got)
	}

	// 启动前台子进程 sleep 并切换工作目录至 /tmp，验证 TIOCGPGRP + /proc 采集与 633;E/C/D/P
	if _, err := ut.Write([]byte("cd /tmp && sleep 2\n")); err != nil {
		t.Fatalf("write command to PTY failed: %v", err)
	}

	var sawSleepMeta bool
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		m := ut.InspectMeta()
		if m.FgProcess == "sleep" && m.Cwd == "/tmp" && m.PID > 0 && m.FgPID != m.PID {
			sawSleepMeta = true
			break
		}
		time.Sleep(40 * time.Millisecond)
	}
	if !sawSleepMeta {
		t.Fatalf("expected InspectMeta to detect fg_process=sleep in /tmp, last snapshot: %+v", ut.InspectMeta())
	}

	if !waitForOutput("\x1b]633;D;0\a\x1b]633;P;Cwd=/tmp\a", 5*time.Second) {
		outMu.Lock()
		got := outBuf.String()
		outMu.Unlock()
		t.Fatalf("expected OSC 633;D;0 and updated Cwd=/tmp after sleep finished, got %q", got)
	}
}
