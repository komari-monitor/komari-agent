package cmd

import (
	"errors"
	"testing"

	"github.com/komari-monitor/komari-agent/update"
)

func TestUpdateCmdRegistered(t *testing.T) {
	cmd, _, err := RootCmd.Find([]string{"update"})
	if err != nil {
		t.Fatalf("RootCmd.Find(update) error = %v", err)
	}
	if cmd == nil || cmd.Name() != "update" {
		t.Fatalf("expected update subcommand, got %#v", cmd)
	}
	if cmd.Flags().Lookup("version") == nil {
		t.Fatal("expected --version flag to be registered on update subcommand")
	}
}

func TestResolveManualUpdateTarget(t *testing.T) {
	tests := []struct {
		name           string
		flagVersion    string
		args           []string
		currentVersion string
		want           string
		wantErr        bool
	}{
		{
			name:           "default on stable",
			currentVersion: "1.6.20",
			want:           "latest",
		},
		{
			name:           "default on dev build",
			currentVersion: "0.0.1",
			want:           "latest",
		},
		{
			name:           "default on snapshot",
			currentVersion: "Snapshot-2612051239",
			want:           "snapshot",
		},
		{
			name:           "explicit --version flag",
			flagVersion:    " 1.6.20 ",
			currentVersion: "1.6.19",
			want:           "1.6.20",
		},
		{
			name:           "positional version arg",
			args:           []string{"1.6.*"},
			currentVersion: "1.6.19",
			want:           "1.6.*",
		},
		{
			name:           "switch snapshot to latest via flag",
			flagVersion:    "latest",
			currentVersion: "Snapshot-2612051239",
			want:           "latest",
		},
		{
			name:           "both flag and positional arg fails",
			flagVersion:    "1.6.20",
			args:           []string{"1.6.21"},
			currentVersion: "1.6.19",
			wantErr:        true,
		},
		{
			name:           "more than one positional arg fails",
			args:           []string{"1.6.20", "1.6.21"},
			currentVersion: "1.6.19",
			wantErr:        true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := resolveManualUpdateTarget(tt.flagVersion, tt.args, tt.currentVersion)
			if (err != nil) != tt.wantErr {
				t.Fatalf("resolveManualUpdateTarget() error = %v, wantErr=%v", err, tt.wantErr)
			}
			if !tt.wantErr && got != tt.want {
				t.Fatalf("resolveManualUpdateTarget() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestRunManualUpdate(t *testing.T) {
	t.Run("restart required returns nil", func(t *testing.T) {
		var gotTarget string
		err := runManualUpdate("1.6.20", nil, "1.6.19", func(target string) error {
			gotTarget = target
			return update.ErrRestartRequired
		})
		if err != nil {
			t.Fatalf("runManualUpdate() error = %v, want nil", err)
		}
		if gotTarget != "1.6.20" {
			t.Fatalf("updater received target %q, want %q", gotTarget, "1.6.20")
		}
	})

	t.Run("up to date returns nil", func(t *testing.T) {
		var gotTarget string
		err := runManualUpdate("", nil, "Snapshot-2612051239", func(target string) error {
			gotTarget = target
			return nil
		})
		if err != nil {
			t.Fatalf("runManualUpdate() error = %v, want nil", err)
		}
		if gotTarget != "snapshot" {
			t.Fatalf("updater received target %q, want %q", gotTarget, "snapshot")
		}
	})

	t.Run("error propagates", func(t *testing.T) {
		wantErr := errors.New("network failure")
		err := runManualUpdate("", []string{"1.6.*"}, "1.6.19", func(string) error {
			return wantErr
		})
		if !errors.Is(err, wantErr) {
			t.Fatalf("runManualUpdate() error = %v, want %v", err, wantErr)
		}
	})
}
