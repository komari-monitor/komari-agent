// Package hostcmd implements a short-lived administrator tool. It installs
// trusted metadata and diagnoses services; it is not a daemon or a sudo bypass.
package hostcmd

import (
	"errors"
	"flag"
	"fmt"
	"io"

	"github.com/komari-monitor/komari-agent/core/hostops"
	"github.com/komari-monitor/komari-agent/core/pluginprobe"
)

// ReleaseVersion is set by release builds. Never resolve "latest" during a
// privileged install, or infer executable authority from daemon-writable data.
var ReleaseVersion string

func Run(args []string, out io.Writer) error {
	if len(args) == 0 {
		return errors.New("usage: komari-host diagnose|migrate|migrate-pq|update|trust|apply|resume|restore|setup-rescue-ssh|setup-qga-audit|setup-plugin-sandbox|authorize-sandbox-egress|deny-sandbox-egress|authorize-plugin-job|install-media-unlock|sync-ipqa-export|sync-panel-upgrade|prepare-plugin|import-evidence")
	}
	if len(args) == 2 && args[0] == pluginprobe.SandboxExecChildFlag {
		return pluginprobe.ExecSandboxChild(args[1])
	}
	if len(args) == 2 && args[0] == pluginprobe.SandboxDropNobodyFlag && pluginprobe.IsSandboxCommand(args[1]) {
		return pluginprobe.SandboxProbeAsNobody(out, args[1])
	}
	if pluginprobe.IsSandboxCommand(args[0]) {
		if len(args) != 1 {
			return errors.New("plugin probe accepts no arguments")
		}
		return pluginprobe.SandboxProbe(out, args[0])
	}
	switch args[0] {
	case "setup-plugin-sandbox":
		return setupPluginSandbox(args[1:], out)
	case "authorize-sandbox-egress":
		return authorizeSandboxEgress(args[1:], out)
	case "deny-sandbox-egress":
		return denySandboxEgress(args[1:], out)
	case "authorize-plugin-job":
		return authorizePluginJob(args[1:], out)
	case "prepare-plugin":
		return preparePlugin(args[1:], out)
	case "install-media-unlock":
		return installMediaUnlock(args[1:], out)
	case "sync-ipqa-export":
		return syncIPQAExport(args[1:], out)
	case "setup-qga-audit":
		return setupQGA(args[1:], out)
	case "import-evidence":
		return importEvidence(args[1:], out)
	case "qga-audit-serve":
		if len(args) != 1 {
			return errors.New("qga-audit-serve accepts no arguments")
		}
		return qgaServe()
	case "version":
		_, err := fmt.Fprintf(out, "komari-host release=%s protocol=2; host actions require Linux systemd, protected trust and fresh PAM authentication; %s %s %s\n", ReleaseVersion, hostops.RootExecutionApprovalFeature, hostops.QGAInstallFeature, pluginprobe.HostToolFeatures())
		return err
	case "apply":
		return apply(args[1:], out)
	case "trust":
		return trust(args[1:], out)
	case "migrate-pq":
		return migratePQ(args[1:], out)
	case "write-pq-enrollment":
		return writePQEnrollment(args[1:])
	case "renew-panel-trust":
		return renewPanelTrust(args[1:], out)
	case "sync-panel-upgrade":
		return syncPanelUpgrade(args[1:], out)
	case "fetch-helper":
		return fetchHelper(args[1:], out)
	case "setup-rescue-ssh":
		return setupRescueSSH(args[1:], out)
	case "resume", "restore":
		return resume(args[1:], out, args[0] == "restore")
	case "diagnose":
		fs := flag.NewFlagSet("diagnose", flag.ContinueOnError)
		fs.SetOutput(out)
		path := fs.String("manifest", "", "installed service manifest")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if *path == "" {
			return errors.New("--manifest is required; do not infer installation from HOME")
		}
		m, err := hostops.ReadManifest(*path)
		if err != nil {
			return err
		}
		p, err := hostops.ReadPolicy(m)
		if err != nil {
			return err
		}
		return diagnose(m, p, out)
	case "install":
		return install(args[1:], out)
	case "migrate":
		return migrate(args[1:], out)
	case "update":
		return update(args[1:], out)
	case "check-upgrade":
		return checkUpgrade(args[1:], out)
	case "upgrade-installed-rescue":
		return upgradeInstalledRescue(args[1:], out)
	default:
		return fmt.Errorf("unknown command %q", args[0])
	}
}
