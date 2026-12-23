//go:build linux

package hostcmd

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"reflect"
	"time"

	"github.com/komari-monitor/komari-agent/core/enrollment"
	"github.com/komari-monitor/komari-agent/core/hostops"
)

func renewPanelTrust(args []string, out io.Writer) error {
	fs := flag.NewFlagSet("renew-panel-trust", flag.ContinueOnError)
	fs.SetOutput(out)
	manifest := fs.String("manifest", "", "installed service manifest")
	enable := fs.Bool("enable-timer", false, "enable automatic verification of signed panel key rotations")
	skipUpgrade := fs.Bool("skip-upgrade", false, "skip checking for signed panel-triggered upgrades")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return errors.New("unexpected trust renewal arguments")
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
	if *enable {
		return enablePanelTrustTimer(m)
	}
	if err = noPendingHostTransaction(m); err != nil {
		return err
	}
	if err = rejectPendingSoftwareUpgrade(m); err != nil {
		return err
	}
	policy, err := hostops.ReadPolicy(m)
	if err != nil {
		return err
	}

	if t.RestartAfterRotation {
		if err := restartRotatedServices(m, policy); err != nil {
			return err
		}
		t.RestartAfterRotation = false
		if err := hostops.WriteJSON(hostops.TrustPath(m), t, 0o644); err != nil {
			return err
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	httpClient, err := t.PanelHTTPClient(&http.Client{
		Timeout: 10 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	})
	if err != nil {
		return err
	}
	client, err := enrollment.New(t.Endpoint, httpClient)
	if err != nil {
		return err
	}
	before := t.Identity()
	after, err := client.FetchVerifiedHostTrustBundle(ctx, before)
	if err != nil {
		return err
	}
	if reflect.DeepEqual(before, after) {
		if !*skipUpgrade {
			if upgradeErr := syncPanelUpgradeLocked(m, t, policy, out); upgradeErr != nil {
				fmt.Fprintf(out, "Warning: panel upgrade check failed: %v\n", upgradeErr)
			}
		}
		return nil
	}
	keysChanged := before.AgentPanelKey != after.AgentPanelKey || !reflect.DeepEqual(before.ControlPlaneKeys, after.ControlPlaneKeys)
	t.PanelKeys = after.ControlPlaneKeys
	t.AgentPanelKey = after.AgentPanelKey
	t.TrustRevision = after.TrustRevision
	t.TrustSigningKeyID = after.TrustSigningKeyID
	t.RestartAfterRotation = keysChanged
	if err := t.Validate(); err != nil {
		return err
	}
	if err := hostops.WriteJSON(hostops.TrustPath(m), t, 0o644); err != nil {
		return err
	}
	if keysChanged {
		if err := restartRotatedServices(m, policy); err != nil {
			return err
		}
		t.RestartAfterRotation = false
		if err := hostops.WriteJSON(hostops.TrustPath(m), t, 0o644); err != nil {
			return err
		}
	}
	_, err = fmt.Fprintf(out, "Verified panel trust revision %d\n", t.TrustRevision)
	if err == nil && !*skipUpgrade {
		if upgradeErr := syncPanelUpgradeLocked(m, t, policy, out); upgradeErr != nil {
			fmt.Fprintf(out, "Warning: panel upgrade check failed: %v\n", upgradeErr)
		}
	}
	return err
}

func restartRotatedServices(m *hostops.Manifest, policy *hostops.Policy) error {
	units := []string{m.ServiceName + ".service"}
	if policy.HelperInstalled {
		units = append(units, helperUnit(m))
	}
	if _, err := systemctl(append([]string{"try-restart"}, units...)...); err != nil {
		return fmt.Errorf("verified trust saved, restart the previously active services: %w", err)
	}
	return nil
}

func enablePanelTrustTimer(m *hostops.Manifest) error {
	const unitDir = "/etc/systemd/system"
	if err := ensureTrustedDir(unitDir); err != nil {
		return err
	}
	name := "komari-trust-renew-" + m.ServiceName
	service := "[Unit]\nDescription=Verify Komari panel key rotation\nAfter=network-online.target\n" +
		"[Service]\nType=oneshot\nTimeoutStartSec=45s\nExecStart=" + unitQuote(m.HostTool) +
		" renew-panel-trust --manifest " + unitQuote(m.ManifestPath) + "\n"
	timer := "[Unit]\nDescription=Verify Komari panel key rotation periodically\n" +
		"[Timer]\nOnBootSec=5m\nOnUnitActiveSec=10m\nRandomizedDelaySec=1m\n" +
		"[Install]\nWantedBy=timers.target\n"
	for _, unit := range []struct{ suffix, content string }{{".service", service}, {".timer", timer}} {
		if err := hostops.AtomicWrite(filepath.Join(unitDir, name+unit.suffix), []byte(unit.content), 0o644); err != nil {
			return err
		}
	}
	if _, err := systemctl("daemon-reload"); err != nil {
		return err
	}
	_, err := systemctl("enable", "--now", name+".timer")
	return err
}
