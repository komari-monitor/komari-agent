package cmd

import (
	"encoding/json"
	"testing"
)

func TestCgroupMemoryConfig(t *testing.T) {
	old := *flags
	defer func() { *flags = old }()
	f := RootCmd.PersistentFlags().Lookup("cgroup-memory")
	if f == nil || f.DefValue != "false" {
		t.Fatal("expected an opt-in --cgroup-memory flag")
	}
	if err := f.Value.Set("true"); err != nil || !flags.CgroupMemory {
		t.Fatal("CLI flag did not enable cgroup memory")
	}
	flags.CgroupMemory = false
	t.Setenv("AGENT_CGROUP_MEMORY", "1")
	loadFromEnv()
	if !flags.CgroupMemory {
		t.Fatal("environment did not enable cgroup memory")
	}
	if err := json.Unmarshal([]byte(`{"cgroup_memory":false}`), flags); err != nil || flags.CgroupMemory {
		t.Fatal("JSON override did not disable cgroup memory")
	}
}
