//go:build linux

package hostcmd

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/komari-monitor/komari-agent/core/hostops"
	"github.com/komari-monitor/komari-agent/rescue"
	"github.com/r11234567/komari-proto/signatures"
)

const panelUpgradeAppliedFile = "panel-upgrade-applied.json"

func syncPanelUpgrade(args []string, out io.Writer) error {
	fs := flag.NewFlagSet("sync-panel-upgrade", flag.ContinueOnError)
	fs.SetOutput(out)
	manifest := fs.String("manifest", "", "installed service manifest")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return errors.New("unexpected sync-panel-upgrade arguments")
	}
	if err := requireRoot(); err != nil {
		return err
	}
	unlock, err := acquireHostLock()
	if err != nil {
		return err
	}
	defer unlock()
	m, err := resolveManifest(*manifest)
	if err != nil {
		return err
	}
	t, err := hostops.ReadTrust(m)
	if err != nil {
		return err
	}
	policy, err := hostops.ReadPolicy(m)
	if err != nil {
		return err
	}
	return syncPanelUpgradeLocked(m, t, policy, out)
}

func fetchPanelUpgradeIntent(ctx context.Context, t *hostops.Trust) (*PanelUpgradeIntent, error) {
	httpClient, err := t.PanelHTTPClient(&http.Client{
		Timeout: 10 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	})
	if err != nil {
		return nil, err
	}
	endpoint := strings.TrimRight(t.Endpoint, "/") + "/api/agent-upgrade/intent?agent_id=" + url.QueryEscape(t.AgentID)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	res, err := httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusNoContent || res.StatusCode == http.StatusNotFound {
		return nil, nil
	}
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("panel upgrade intent request returned HTTP %d", res.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, (16<<10)+1))
	if err != nil {
		return nil, err
	}
	if len(body) > 16<<10 {
		return nil, errors.New("panel upgrade intent response exceeds size limit")
	}
	var intent PanelUpgradeIntent
	if err := json.Unmarshal(body, &intent); err != nil {
		return nil, fmt.Errorf("invalid panel upgrade intent JSON: %w", err)
	}
	return &intent, nil
}

func isUpgradeAlreadyApplied(m *hostops.Manifest, targetVersion string) bool {
	want := normalizeUpgradeVersion(targetVersion)
	if want == "" {
		return false
	}
	if ReleaseVersion != "" && normalizeUpgradeVersion(ReleaseVersion) == want {
		return true
	}
	var rec appliedUpgradeRecord
	if err := hostops.ReadJSON(filepath.Join(journalDir(m), panelUpgradeAppliedFile), &rec, true); err == nil {
		return normalizeUpgradeVersion(rec.Version) == want
	}
	return false
}

func downloadSignedComponent(ctx context.Context, t *hostops.Trust, component, version string, client *http.Client) ([]byte, hostops.ReleaseManifest, hostops.ReleasePayload, error) {
	var signed hostops.ReleaseManifest
	var payload hostops.ReleasePayload
	if len(t.ReleaseKeys) == 0 {
		return nil, signed, payload, errors.New("pin an independently verified release signing key first")
	}
	asset := component + "-" + runtime.GOOS + "-" + runtime.GOARCH
	base := "https://github.com/r11234567/komari-agent/releases/download/" + version + "/" + asset
	download := func(rawURL string, limit int64) ([]byte, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
		if err != nil {
			return nil, err
		}
		res, err := client.Do(req)
		if err != nil {
			return nil, err
		}
		defer res.Body.Close()
		if res.StatusCode != http.StatusOK || res.ContentLength > limit {
			return nil, fmt.Errorf("release asset %s unavailable (HTTP %d)", rawURL, res.StatusCode)
		}
		b, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
		if err != nil {
			return nil, err
		}
		if int64(len(b)) > limit {
			return nil, errors.New("release asset exceeds size limit")
		}
		return b, nil
	}
	manifestSuffix := ".release.json"
	if t.ReleaseAlgorithm() == signatures.MLDSA65 {
		manifestSuffix = ".release.pq.json"
	}
	metadata, err := download(base+manifestSuffix, 16<<10)
	if err != nil {
		return nil, signed, payload, err
	}
	if err := json.Unmarshal(metadata, &signed); err != nil {
		return nil, signed, payload, err
	}
	binary, err := download(base, 256<<20)
	if err != nil {
		return nil, signed, payload, err
	}
	payload, err = hostops.VerifyComponentReleaseWithPublisher(t.ReleaseAlgorithm(), t.ReleaseKeys, signed, binary, component)
	if err != nil {
		return nil, signed, payload, fmt.Errorf("verify %s release: %w", component, err)
	}
	if payload.Version != version {
		return nil, signed, payload, fmt.Errorf("%s signed release version %s does not match %s", component, payload.Version, version)
	}
	if len(binary) < 4 || string(binary[:4]) != "\x7fELF" {
		return nil, signed, payload, fmt.Errorf("%s release must be a Linux ELF binary", component)
	}
	return binary, signed, payload, nil
}

// syncPanelUpgradeLocked runs while the caller holds acquireHostLock().
func syncPanelUpgradeLocked(m *hostops.Manifest, t *hostops.Trust, policy *hostops.Policy, out io.Writer) error {
	if err := noPendingHostTransaction(m); err != nil {
		return err
	}
	if err := rejectPendingSoftwareUpgrade(m); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	intent, err := fetchPanelUpgradeIntent(ctx, t)
	if err != nil {
		return err
	}
	if intent == nil {
		return nil
	}
	if err := verifyPanelUpgradeIntent(*intent, t.AgentID, t.PanelKeys, time.Now().UTC()); err != nil {
		return fmt.Errorf("rejected panel upgrade intent: %w", err)
	}
	if isUpgradeAlreadyApplied(m, intent.TargetVersion) {
		return nil
	}
	fmt.Fprintf(out, "Verified panel upgrade intent for %s; downloading signed release artifacts.\n", intent.TargetVersion)
	client := newReleaseClient()
	agentBytes, _, _, err := downloadSignedComponent(ctx, t, "komari-agent", intent.TargetVersion, client)
	if err != nil {
		return err
	}
	hostBytes, _, _, err := downloadSignedComponent(ctx, t, "komari-host", intent.TargetVersion, client)
	if err != nil {
		return err
	}
	var helperBytes []byte
	if policy.HelperInstalled {
		helperBytes, _, _, err = downloadSignedComponent(ctx, t, "komari-agent-rescue", intent.TargetVersion, client)
		if err != nil {
			return err
		}
	}
	if err := applyPanelUpgradeLocked(m, t, policy, intent.TargetVersion, agentBytes, hostBytes, helperBytes, out); err != nil {
		return err
	}
	recordPath := filepath.Join(journalDir(m), panelUpgradeAppliedFile)
	if err := ensureTrustedDir(filepath.Dir(recordPath)); err != nil {
		return err
	}
	if err := hostops.WriteJSON(recordPath, appliedUpgradeRecord{
		Version: intent.TargetVersion,
		Nonce:   intent.Nonce,
		At:      time.Now().UTC(),
	}, 0o600); err != nil {
		return err
	}
	return nil
}

func applyPanelUpgradeLocked(m *hostops.Manifest, t *hostops.Trust, policy *hostops.Policy, version string, agentBytes, hostBytes, helperBytes []byte, out io.Writer) (result error) {
	if err := ensureExecutionAccount(); err != nil {
		return err
	}
	units := []string{m.ServiceName}
	paths := []string{m.Executable, m.HostTool}
	modes := []os.FileMode{0o755, 0o755}
	replacements := [][]byte{agentBytes, hostBytes}
	if policy.HelperInstalled {
		units = append(units, helperUnit(m))
		paths = upgradePaths(m)
		modes = []os.FileMode{0o755, 0o755, 0o755, 0o600}
		replacements = [][]byte{agentBytes, hostBytes, helperBytes}
		var cfg rescue.Config
		if err := hostops.ReadJSON(helperConfig(m), &cfg, true); err != nil {
			return err
		}
		if err := validateUpgradeConfig(m, t, cfg); err != nil {
			return err
		}
		if err := hostops.TrustedPath(helperUnitPath(m)); err != nil {
			return err
		}
		actual, err := observe(helperUnit(m))
		if err != nil {
			return err
		}
		argv, err := parseExecStart(actual.ExecStart)
		if err != nil || len(argv) != 3 || argv[0] != helperBinary(m) || argv[1] != "--config" || argv[2] != helperConfig(m) || actual.FragmentPath != helperUnitPath(m) || actual.User != "root" || actual.DropInPaths != "" {
			return errors.New("installed rescue unit differs from its protected installation; review locally before upgrade")
		}
		cfg.Version = version
		if t.AgentCAFile != "" {
			cfg.UsePostQuantumEndpoint(t.Endpoint)
		} else if t.AgentPinFile != "" || t.AgentPanelKey != "" {
			cfg.Endpoint, cfg.Action.ControlPlaneURL = t.Endpoint, t.Endpoint
			cfg.IgnoreUnsafeCert = false
		}
		cfgBytes, err := json.Marshal(cfg)
		if err != nil {
			return err
		}
		replacements = append(replacements, cfgBytes)
	}
	active := make([]bool, len(units))
	for i, unit := range units {
		var err error
		active[i], err = upgradeServiceActive(unit, i == 1)
		if err != nil {
			return err
		}
	}
	parent := journalDir(m)
	if err := ensureTrustedDir(parent); err != nil {
		return err
	}
	originals := make([][]byte, len(paths))
	for i, path := range paths {
		if err := hostops.TrustedPath(path); err != nil {
			return err
		}
		info, err := os.Stat(path)
		if err != nil || !info.Mode().IsRegular() || info.Size() > 256<<20 {
			return fmt.Errorf("invalid installed upgrade file: %s", path)
		}
		originals[i], err = os.ReadFile(path)
		if err != nil {
			return err
		}
		modes[i] = info.Mode().Perm()
	}
	backup, err := os.MkdirTemp(parent, "upgrade-")
	if err != nil {
		return err
	}
	if err := os.Chmod(backup, 0o700); err != nil {
		return err
	}
	for i, data := range originals {
		if err := hostops.AtomicWrite(filepath.Join(backup, strconv.Itoa(i)), data, 0o600); err != nil {
			return err
		}
	}
	writePhase := func(phase string) error {
		return hostops.WriteJSON(filepath.Join(backup, "upgrade.json"), softwareUpgrade{
			Phase:    phase,
			Version:  version,
			Manifest: m.ManifestPath,
			Paths:    paths,
			Modes:    modes,
			Active:   active,
			At:       time.Now().UTC(),
		}, 0o600)
	}
	if err := writePhase("prepared"); err != nil {
		return err
	}
	defer func() {
		if result == nil {
			return
		}
		var failures []error
		for _, unit := range units {
			if _, err := systemctl("stop", unit); err != nil {
				failures = append(failures, err)
			}
		}
		for i, path := range paths {
			if err := hostops.AtomicWrite(path, originals[i], modes[i]); err != nil {
				failures = append(failures, err)
			}
		}
		if len(failures) == 0 {
			for i, unit := range units {
				if active[i] {
					if err := restartReviewedService(unit); err != nil {
						failures = append(failures, err)
					} else {
						want := m.Executable
						if i == 1 {
							want = helperBinary(m)
						}
						if err := verifyUpgradeService(unit, want); err != nil {
							failures = append(failures, err)
						}
					}
				}
			}
		}
		if len(failures) != 0 {
			_ = writePhase("restore_failed")
			result = fmt.Errorf("panel upgrade failed: %v; rollback incomplete: %w; protected backups=%s", result, errors.Join(failures...), backup)
		} else {
			_ = writePhase("restored")
			result = fmt.Errorf("panel upgrade failed; previous binaries restored: %w; backups=%s", result, backup)
		}
	}()
	for _, unit := range units {
		if _, err := systemctl("stop", unit); err != nil {
			return err
		}
	}
	if err := writePhase("replacing"); err != nil {
		return err
	}
	for i, data := range replacements {
		if err := hostops.AtomicWrite(paths[i], data, modes[i]); err != nil {
			return err
		}
	}
	for i, unit := range units {
		if !active[i] {
			continue
		}
		if err := restartReviewedService(unit); err != nil {
			return err
		}
		want := m.Executable
		if i == 1 {
			want = helperBinary(m)
		}
		if err := verifyUpgradeService(unit, want); err != nil {
			return err
		}
	}
	if err := writePhase("completed"); err != nil {
		return err
	}
	_, err = fmt.Fprintf(out, "Upgraded installation to signed release %s; backups=%s\n", version, backup)
	return err
}
