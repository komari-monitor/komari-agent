package cmd

import (
	"encoding/json"
	"testing"
)

func TestCgroupCPUConfig(t *testing.T) {
	old := *flags
	defer func() { *flags = old }()
	f := RootCmd.PersistentFlags().Lookup("cgroup-cpu")
	if f == nil || f.DefValue != "false" {
		t.Fatal("expected an opt-in --cgroup-cpu flag")
	}
	if err := f.Value.Set("true"); err != nil || !flags.CgroupCPU {
		t.Fatal("CLI flag did not enable cgroup CPU")
	}
	flags.CgroupCPU = false
	t.Setenv("AGENT_CGROUP_CPU", "1")
	loadFromEnv()
	if !flags.CgroupCPU {
		t.Fatal("environment did not enable cgroup CPU")
	}
	if err := json.Unmarshal([]byte(`{"cgroup_cpu":false}`), flags); err != nil || flags.CgroupCPU {
		t.Fatal("JSON override did not disable cgroup CPU")
	}
}
