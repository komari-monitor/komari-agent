package cmd

import (
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"strings"

	"github.com/komari-monitor/komari-agent/dnsresolver"
	"github.com/komari-monitor/komari-agent/update"
	"github.com/spf13/cobra"
)

var (
	updateTargetVersion   string
	updateVersionLineFunc = update.CheckAndUpdateForVersionLine
)

var UpdateCmd = &cobra.Command{
	Use:   "update [version]",
	Short: "Manually update or switch the agent binary version",
	Long: `Manually update or switch the komari-agent binary to the latest release or a specific version while preserving existing configuration.

Examples:
  komari-agent update
  komari-agent update --version 1.6.20
  komari-agent update --version 1.6.*
  komari-agent update --version snapshot`,
	Args:         cobra.MaximumNArgs(1),
	SilenceUsage: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		loadFromEnv()
		if flags.ConfigFile != "" {
			data, err := os.ReadFile(flags.ConfigFile)
			if err != nil {
				return fmt.Errorf("failed to read config file: %w", err)
			}
			if err := json.Unmarshal(data, flags); err != nil {
				return fmt.Errorf("failed to parse config file: %w", err)
			}
		}
		if flags.CustomDNS != "" {
			dnsresolver.SetCustomDNSServer(flags.CustomDNS)
		}
		if flags.IgnoreUnsafeCert {
			http.DefaultTransport.(*http.Transport).TLSClientConfig = &tls.Config{InsecureSkipVerify: true}
		}
		return runManualUpdate(updateTargetVersion, args, update.CurrentVersion, updateVersionLineFunc)
	},
}

func resolveManualUpdateTarget(flagVersion string, args []string, currentVersion string) (string, error) {
	flagVersion = strings.TrimSpace(flagVersion)
	if len(args) > 1 {
		return "", fmt.Errorf("expected at most 1 version argument, got %d", len(args))
	}

	var argVersion string
	if len(args) == 1 {
		argVersion = strings.TrimSpace(args[0])
	}
	if flagVersion != "" && argVersion != "" {
		return "", errors.New("cannot specify both --version and a positional version argument")
	}

	if flagVersion != "" {
		return flagVersion, nil
	}
	if argVersion != "" {
		return argVersion, nil
	}
	if strings.HasPrefix(currentVersion, "Snapshot-") {
		return "snapshot", nil
	}
	return "latest", nil
}

func runManualUpdate(flagVersion string, args []string, currentVersion string, updater func(string) error) error {
	target, err := resolveManualUpdateTarget(flagVersion, args, currentVersion)
	if err != nil {
		return err
	}
	log.Printf("Checking update (current: %s, target: %s)...", currentVersion, target)
	err = updater(target)
	if errors.Is(err, update.ErrRestartRequired) {
		log.Println("Update installed successfully. Please restart the komari-agent service to run the new version.")
		return nil
	}
	return err
}

func init() {
	UpdateCmd.Flags().StringVar(&updateTargetVersion, "version", "", "Target version to install (e.g. latest, 1.6.*, 1.6.20, snapshot, Snapshot-2612051239)")
	RootCmd.AddCommand(UpdateCmd)
}
