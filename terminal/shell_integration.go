package terminal

import (
	"embed"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
)

//go:embed scripts/shellIntegration-bash.sh scripts/shellIntegration-zsh/.zshenv scripts/shellIntegration-zsh/.zshrc scripts/shellIntegration-fish.fish scripts/shellIntegration-pwsh.ps1
var embeddedShellScripts embed.FS

type shellIntegrationLaunch struct {
	args    []string
	env     []string
	cmdline string
	enabled bool
}

var (
	shellScriptMu  sync.Mutex
	shellScriptDir string
)

func ensureShellScriptDir() (string, error) {
	shellScriptMu.Lock()
	defer shellScriptMu.Unlock()

	if shellScriptDir != "" {
		if info, err := os.Stat(shellScriptDir); err == nil && info.IsDir() {
			return shellScriptDir, nil
		}
		shellScriptDir = ""
	}

	dir, err := os.MkdirTemp("", "komari-si-*")
	if err != nil {
		return "", err
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		_ = os.RemoveAll(dir)
		return "", err
	}
	shellScriptDir = dir
	return dir, nil
}

func materializeScript(relEmbedPath, relDiskPath string) (string, error) {
	baseDir, err := ensureShellScriptDir()
	if err != nil {
		return "", err
	}
	target := filepath.Join(baseDir, relDiskPath)
	if info, statErr := os.Stat(target); statErr == nil && !info.IsDir() && info.Size() > 0 {
		return target, nil
	}

	shellScriptMu.Lock()
	defer shellScriptMu.Unlock()

	// 重新检查并确保父目录在运行期临时清理后可自愈重建
	if baseDir == "" {
		baseDir = shellScriptDir
	}
	if _, statErr := os.Stat(baseDir); statErr != nil {
		dir, mkErr := os.MkdirTemp("", "komari-si-*")
		if mkErr != nil {
			return "", mkErr
		}
		_ = os.Chmod(dir, 0o700)
		shellScriptDir = dir
		baseDir = dir
	}
	target = filepath.Join(baseDir, relDiskPath)
	if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
		return "", err
	}
	data, err := embeddedShellScripts.ReadFile(relEmbedPath)
	if err != nil {
		return "", err
	}
	if err := os.WriteFile(target, data, 0o600); err != nil {
		return "", err
	}
	return target, nil
}

func lookupEnv(env []string, key string) (string, bool) {
	prefix := key + "="
	for i := len(env) - 1; i >= 0; i-- {
		if strings.HasPrefix(env[i], prefix) {
			return strings.TrimPrefix(env[i], prefix), true
		}
	}
	return "", false
}

func upsertEnv(env []string, key, value string) []string {
	prefix := key + "="
	out := make([]string, 0, len(env)+1)
	for _, entry := range env {
		if !strings.HasPrefix(entry, prefix) {
			out = append(out, entry)
		}
	}
	return append(out, prefix+value)
}

func formatCmdline(shell string, args []string) string {
	if len(args) == 0 {
		return shell
	}
	parts := make([]string, 0, 1+len(args))
	parts = append(parts, quoteCmdArg(shell))
	for _, arg := range args {
		parts = append(parts, quoteCmdArg(arg))
	}
	return strings.Join(parts, " ")
}

func quoteCmdArg(arg string) string {
	if arg == "" || strings.ContainsAny(arg, " \t\n\"") {
		return `"` + strings.ReplaceAll(arg, `"`, `\"`) + `"`
	}
	return arg
}

// prepareShellIntegration 根据目标 Shell 构造按需注入的启动参数与环境变量。
// 若 Shell 不受支持或脚本落盘失败，自动静默退回普通无注入配置，不阻塞会话建立。
func prepareShellIntegration(shell string, baseEnv []string, enabled bool) shellIntegrationLaunch {
	envCopy := append([]string(nil), baseEnv...)
	if !enabled {
		return shellIntegrationLaunch{
			env:     envCopy,
			cmdline: shell,
			enabled: false,
		}
	}

	baseName := strings.ToLower(filepath.Base(shell))
	baseName = strings.TrimSuffix(baseName, ".exe")

	switch baseName {
	case "bash":
		scriptPath, err := materializeScript("scripts/shellIntegration-bash.sh", "shellIntegration-bash.sh")
		if err != nil {
			return shellIntegrationLaunch{env: envCopy, cmdline: shell, enabled: false}
		}
		args := []string{"--init-file", scriptPath}
		return shellIntegrationLaunch{
			args:    args,
			env:     envCopy,
			cmdline: formatCmdline(shell, args),
			enabled: true,
		}

	case "zsh":
		zshenvPath, err := materializeScript("scripts/shellIntegration-zsh/.zshenv", filepath.Join("zsh", ".zshenv"))
		if err != nil {
			return shellIntegrationLaunch{env: envCopy, cmdline: shell, enabled: false}
		}
		if _, err := materializeScript("scripts/shellIntegration-zsh/.zshrc", filepath.Join("zsh", ".zshrc")); err != nil {
			return shellIntegrationLaunch{env: envCopy, cmdline: shell, enabled: false}
		}
		zshDir := filepath.Dir(zshenvPath)
		if origZdotdir, ok := lookupEnv(envCopy, "ZDOTDIR"); ok {
			envCopy = upsertEnv(envCopy, "KOMARI_ORIG_ZDOTDIR", origZdotdir)
		}
		envCopy = upsertEnv(envCopy, "ZDOTDIR", zshDir)
		envCopy = upsertEnv(envCopy, "_KOMARI_ZDOTDIR", zshDir)
		return shellIntegrationLaunch{
			env:     envCopy,
			cmdline: shell,
			enabled: true,
		}

	case "fish":
		fishScript, err := materializeScript(
			"scripts/shellIntegration-fish.fish",
			filepath.Join("fish_xdg", "fish", "vendor_conf.d", "komari_shell_integration.fish"),
		)
		if err != nil {
			return shellIntegrationLaunch{env: envCopy, cmdline: shell, enabled: false}
		}
		fishXdgDir := filepath.Dir(filepath.Dir(filepath.Dir(fishScript)))
		origXdg, ok := lookupEnv(envCopy, "XDG_DATA_DIRS")
		if !ok || strings.TrimSpace(origXdg) == "" {
			origXdg = "/usr/local/share:/usr/share"
		}
		envCopy = upsertEnv(envCopy, "XDG_DATA_DIRS", fmt.Sprintf("%s%c%s", fishXdgDir, os.PathListSeparator, origXdg))
		envCopy = upsertEnv(envCopy, "_KOMARI_FISH_XDG_DIR", fishXdgDir)
		return shellIntegrationLaunch{
			env:     envCopy,
			cmdline: shell,
			enabled: true,
		}

	case "powershell", "pwsh":
		ps1Path, err := materializeScript("scripts/shellIntegration-pwsh.ps1", "shellIntegration-pwsh.ps1")
		if err != nil {
			return shellIntegrationLaunch{env: envCopy, cmdline: shell, enabled: false}
		}
		var args []string
		if runtime.GOOS == "windows" || baseName == "powershell" {
			args = []string{"-NoExit", "-ExecutionPolicy", "Bypass", "-File", ps1Path}
		} else {
			args = []string{"-NoExit", "-File", ps1Path}
		}
		return shellIntegrationLaunch{
			args:    args,
			env:     envCopy,
			cmdline: formatCmdline(shell, args),
			enabled: true,
		}

	default:
		return shellIntegrationLaunch{
			env:     envCopy,
			cmdline: shell,
			enabled: false,
		}
	}
}
