package cmd

import (
	"encoding/json"
	"testing"

	pkg_flags "github.com/komari-monitor/komari-agent/cmd/flags"
)

func TestZfsPoolsFlagRegistered(t *testing.T) {
	flag := RootCmd.PersistentFlags().Lookup("zfs-pools")
	if flag == nil {
		t.Fatal("expected --zfs-pools flag to be registered on RootCmd")
	}
}

func TestLoadFromEnvZfsPools(t *testing.T) {
	orig := flags.ZfsPools
	t.Cleanup(func() {
		flags.ZfsPools = orig
	})

	flags.ZfsPools = ""
	t.Setenv("AGENT_ZFS_POOLS", "rpool,tank")
	loadFromEnv()

	if flags.ZfsPools != "rpool,tank" {
		t.Fatalf("flags.ZfsPools = %q, want %q", flags.ZfsPools, "rpool,tank")
	}
}

func TestConfigJSONUnmarshalZfsPools(t *testing.T) {
	var cfg pkg_flags.Config
	if err := json.Unmarshal([]byte(`{"zfs_pools":"rpool,tank"}`), &cfg); err != nil {
		t.Fatalf("json.Unmarshal failed: %v", err)
	}
	if cfg.ZfsPools != "rpool,tank" {
		t.Fatalf("cfg.ZfsPools = %q, want %q", cfg.ZfsPools, "rpool,tank")
	}
}
