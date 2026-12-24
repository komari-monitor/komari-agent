package terminal

import (
	"bytes"
	"embed"
	"errors"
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

var shellScriptMu sync.Mutex

func sanitizePathToken(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	var b strings.Builder
	b.Grow(len(raw))
	for i := 0; i < len(raw); i++ {
		c := raw[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '_' || c == '.' {
			b.WriteByte(c)
		} else {
			b.WriteByte('_')
		}
	}
	return strings.Trim(b.String(), ".")
}

func shellScriptBaseDir() string {
	key := sanitizePathToken(shellIntegrationUserKey())
	if key == "" {
		key = "default"
	}
	return filepath.Join(os.TempDir(), "komari-si-"+key)
}

func ensurePrivateDir(dir string) error {
	if err := os.Mkdir(dir, 0o700); err != nil && !errors.Is(err, os.ErrExist) {
		return err
	}
	return validateShellScriptDir(dir)
}

func ensureShellScriptDirTree(baseDir, relDir string) error {
	if err := ensurePrivateDir(baseDir); err != nil {
		return err
	}
	if relDir == "." || relDir == "" {
		return nil
	}
	cur := baseDir
	for _, part := range strings.Split(filepath.ToSlash(filepath.Clean(relDir)), "/") {
		if part == "" || part == "." || part == ".." {
			continue
		}
		cur = filepath.Join(cur, part)
		if err := ensurePrivateDir(cur); err != nil {
			return err
		}
	}
	return nil
}

func writeFileAtomic(target string, data []byte) error {
	tmpFile, err := os.CreateTemp(filepath.Dir(target), ".komari-si-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmpFile.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if _, err := tmpFile.Write(data); err != nil {
		_ = tmpFile.Close()
		return err
	}
	if err := tmpFile.Chmod(0o600); err != nil {
		_ = tmpFile.Close()
		return err
	}
	if err := tmpFile.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, target); err != nil {
		return err
	}
	cleanup = false
	return nil
}

func materializeScript(relEmbedPath, relDiskPath string) (string, error) {
	data, err := embeddedShellScripts.ReadFile(relEmbedPath)
	if err != nil {
		return "", err
	}

	shellScriptMu.Lock()
	defer shellScriptMu.Unlock()

	baseDir := shellScriptBaseDir()
	target := filepath.Join(baseDir, relDiskPath)
	if err := ensureShellScriptDirTree(baseDir, filepath.Dir(relDiskPath)); err != nil {
		return "", err
	}

	if info, statErr := os.Lstat(target); statErr == nil && isValidShellScriptFile(info) && info.Size() == int64(len(data)) {
		if existing, readErr := os.ReadFile(target); readErr == nil && bytes.Equal(existing, data) {
			return target, nil
		}
	}

	if err := writeFileAtomic(target, data); err != nil {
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
