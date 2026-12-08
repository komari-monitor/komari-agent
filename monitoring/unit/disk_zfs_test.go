package monitoring

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/shirou/gopsutil/v4/disk"
)

func setupZfsDiskTest(t *testing.T) {
	t.Helper()
	origZfsPools := flags.ZfsPools
	origIncludeMountpoints := flags.IncludeMountpoints
	origRunner := zpoolListRunner
	origUsage := diskUsageFunc
	clearZfsWarning()

	t.Cleanup(func() {
		flags.ZfsPools = origZfsPools
		flags.IncludeMountpoints = origIncludeMountpoints
		zpoolListRunner = origRunner
		diskUsageFunc = origUsage
		clearZfsWarning()
	})
}

func TestParseZfsPoolsFlag(t *testing.T) {
	tests := []struct {
		name         string
		raw          string
		wantPools    []string
		wantWildcard bool
	}{
		{
			name:         "empty",
			raw:          "",
			wantPools:    nil,
			wantWildcard: false,
		},
		{
			name:         "whitespace and empty separators",
			raw:          " , ; \t ",
			wantPools:    nil,
			wantWildcard: false,
		},
		{
			name:         "single pool",
			raw:          " rpool ",
			wantPools:    []string{"rpool"},
			wantWildcard: false,
		},
		{
			name:         "comma separated",
			raw:          "rpool, tank",
			wantPools:    []string{"rpool", "tank"},
			wantWildcard: false,
		},
		{
			name:         "semicolon separated",
			raw:          "rpool; tank",
			wantPools:    []string{"rpool", "tank"},
			wantWildcard: false,
		},
		{
			name:         "mixed separators and deduplication preserving order",
			raw:          "rpool, tank;rpool ; nvme-pool , tank",
			wantPools:    []string{"rpool", "tank", "nvme-pool"},
			wantWildcard: false,
		},
		{
			name:         "wildcard",
			raw:          "*",
			wantPools:    nil,
			wantWildcard: true,
		},
		{
			name:         "wildcard alongside explicit name",
			raw:          "rpool, * ",
			wantPools:    nil,
			wantWildcard: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gotPools, gotWildcard := parseZfsPoolsFlag(tt.raw)
			if gotWildcard != tt.wantWildcard {
				t.Fatalf("parseZfsPoolsFlag(%q) wildcard = %v, want %v", tt.raw, gotWildcard, tt.wantWildcard)
			}
			if !reflect.DeepEqual(gotPools, tt.wantPools) {
				t.Fatalf("parseZfsPoolsFlag(%q) pools = %#v, want %#v", tt.raw, gotPools, tt.wantPools)
			}
		})
	}
}

func TestParseZpoolListOutput(t *testing.T) {
	raw := "\n" +
		"rpool\t3994319585280\t490592624640\t3503726960640\r\n" +
		"faulted\t-\t-\t-\n" +
		"tank 1000000000000 250000000000\n" +
		"malformed line\n" +
		"rpool\t999\t999\t0\n" +
		"badnum\t1000\tnotanumber\t0\n"

	got := parseZpoolListOutput(raw)
	want := []ZfsPoolStat{
		{
			Name:  "rpool",
			Size:  3994319585280,
			Alloc: 490592624640,
			Free:  3503726960640,
		},
		{
			Name:  "tank",
			Size:  1000000000000,
			Alloc: 250000000000,
			Free:  750000000000,
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("parseZpoolListOutput() = %#v, want %#v", got, want)
	}
}

func TestDiskZfsPoolMode(t *testing.T) {
	const (
		rpoolSize  uint64 = 3994319585280
		rpoolAlloc uint64 = 490592624640
		tankSize   uint64 = 2000000000000
		tankAlloc  uint64 = 500000000000
	)
	sampleOutput := "rpool\t3994319585280\t490592624640\t3503726960640\n" +
		"tank\t2000000000000\t500000000000\t1500000000000\n"

	t.Run("single pool rpool", func(t *testing.T) {
		setupZfsDiskTest(t)
		flags.IncludeMountpoints = ""
		flags.ZfsPools = "rpool"
		zpoolListRunner = func(context.Context) (string, error) {
			return sampleOutput, nil
		}

		got := Disk()
		if got.Total != rpoolSize || got.Used != rpoolAlloc {
			t.Fatalf("Disk() = %+v, want Total=%d Used=%d", got, rpoolSize, rpoolAlloc)
		}
	})

	t.Run("duplicate pool counted once", func(t *testing.T) {
		setupZfsDiskTest(t)
		flags.IncludeMountpoints = ""
		flags.ZfsPools = "rpool,rpool;rpool"
		zpoolListRunner = func(context.Context) (string, error) {
			return sampleOutput, nil
		}

		got := Disk()
		if got.Total != rpoolSize || got.Used != rpoolAlloc {
			t.Fatalf("Disk() = %+v, want Total=%d Used=%d", got, rpoolSize, rpoolAlloc)
		}
	})

	t.Run("multiple pools summed once each", func(t *testing.T) {
		setupZfsDiskTest(t)
		flags.IncludeMountpoints = ""
		flags.ZfsPools = "rpool,tank"
		zpoolListRunner = func(context.Context) (string, error) {
			return sampleOutput, nil
		}

		got := Disk()
		wantTotal := rpoolSize + tankSize
		wantUsed := rpoolAlloc + tankAlloc
		if got.Total != wantTotal || got.Used != wantUsed {
			t.Fatalf("Disk() = %+v, want Total=%d Used=%d", got, wantTotal, wantUsed)
		}
	})

	t.Run("wildcard sums all healthy pools", func(t *testing.T) {
		setupZfsDiskTest(t)
		flags.IncludeMountpoints = ""
		flags.ZfsPools = "*"
		zpoolListRunner = func(context.Context) (string, error) {
			return sampleOutput + "broken\t-\t-\t-\n", nil
		}

		got := Disk()
		wantTotal := rpoolSize + tankSize
		wantUsed := rpoolAlloc + tankAlloc
		if got.Total != wantTotal || got.Used != wantUsed {
			t.Fatalf("Disk() = %+v, want Total=%d Used=%d", got, wantTotal, wantUsed)
		}
	})

	t.Run("missing pool returns zero cleanly", func(t *testing.T) {
		setupZfsDiskTest(t)
		flags.IncludeMountpoints = ""
		flags.ZfsPools = "nonexistent"
		zpoolListRunner = func(context.Context) (string, error) {
			return sampleOutput, nil
		}

		got := Disk()
		if got.Total != 0 || got.Used != 0 {
			t.Fatalf("Disk() = %+v, want zero", got)
		}
	})

	t.Run("partial match still reports matched pool", func(t *testing.T) {
		setupZfsDiskTest(t)
		flags.IncludeMountpoints = ""
		flags.ZfsPools = "rpool,nonexistent"
		zpoolListRunner = func(context.Context) (string, error) {
			return sampleOutput, nil
		}

		got := Disk()
		if got.Total != rpoolSize || got.Used != rpoolAlloc {
			t.Fatalf("Disk() = %+v, want Total=%d Used=%d", got, rpoolSize, rpoolAlloc)
		}
	})

	t.Run("runner error returns zero without panic", func(t *testing.T) {
		setupZfsDiskTest(t)
		flags.IncludeMountpoints = ""
		flags.ZfsPools = "rpool"
		zpoolListRunner = func(context.Context) (string, error) {
			return "", errors.New("zpool failed")
		}

		got := Disk()
		if got.Total != 0 || got.Used != 0 {
			t.Fatalf("Disk() = %+v, want zero", got)
		}
	})

	t.Run("combined mountpoint and zfs pool", func(t *testing.T) {
		setupZfsDiskTest(t)
		flags.IncludeMountpoints = "/boot"
		flags.ZfsPools = "rpool"
		zpoolListRunner = func(context.Context) (string, error) {
			return sampleOutput, nil
		}
		diskUsageFunc = func(path string) (*disk.UsageStat, error) {
			if path != "/boot" {
				t.Fatalf("unexpected diskUsageFunc path %q", path)
			}
			return &disk.UsageStat{Total: 1000, Used: 250}, nil
		}

		got := Disk()
		wantTotal := rpoolSize + 1000
		wantUsed := rpoolAlloc + 250
		if got.Total != wantTotal || got.Used != wantUsed {
			t.Fatalf("Disk() = %+v, want Total=%d Used=%d", got, wantTotal, wantUsed)
		}
	})

	t.Run("default mode does not invoke zpool runner", func(t *testing.T) {
		setupZfsDiskTest(t)
		flags.IncludeMountpoints = ""
		flags.ZfsPools = ""
		called := false
		zpoolListRunner = func(context.Context) (string, error) {
			called = true
			return sampleOutput, nil
		}

		_ = Disk()
		if called {
			t.Fatal("default mode must not invoke zpoolListRunner")
		}
	})
}

func TestDiskListZfsPoolMode(t *testing.T) {
	sampleOutput := "rpool\t1000\t200\t800\ntank\t2000\t500\t1500\n"

	t.Run("single pool", func(t *testing.T) {
		setupZfsDiskTest(t)
		flags.IncludeMountpoints = ""
		flags.ZfsPools = "rpool"
		zpoolListRunner = func(context.Context) (string, error) {
			return sampleOutput, nil
		}

		got, err := DiskList()
		if err != nil {
			t.Fatalf("DiskList() error = %v", err)
		}
		want := []string{"rpool (zfs pool)"}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("DiskList() = %#v, want %#v", got, want)
		}
	})

	t.Run("multiple pools", func(t *testing.T) {
		setupZfsDiskTest(t)
		flags.IncludeMountpoints = ""
		flags.ZfsPools = "rpool;tank"
		zpoolListRunner = func(context.Context) (string, error) {
			return sampleOutput, nil
		}

		got, err := DiskList()
		if err != nil {
			t.Fatalf("DiskList() error = %v", err)
		}
		want := []string{"rpool (zfs pool)", "tank (zfs pool)"}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("DiskList() = %#v, want %#v", got, want)
		}
	})

	t.Run("wildcard pools", func(t *testing.T) {
		setupZfsDiskTest(t)
		flags.IncludeMountpoints = ""
		flags.ZfsPools = "*"
		zpoolListRunner = func(context.Context) (string, error) {
			return sampleOutput, nil
		}

		got, err := DiskList()
		if err != nil {
			t.Fatalf("DiskList() error = %v", err)
		}
		want := []string{"rpool (zfs pool)", "tank (zfs pool)"}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("DiskList() = %#v, want %#v", got, want)
		}
	})

	t.Run("combined mountpoint and zfs pool", func(t *testing.T) {
		setupZfsDiskTest(t)
		flags.IncludeMountpoints = "/boot;/mnt/data"
		flags.ZfsPools = "rpool"
		zpoolListRunner = func(context.Context) (string, error) {
			return sampleOutput, nil
		}

		got, err := DiskList()
		if err != nil {
			t.Fatalf("DiskList() error = %v", err)
		}
		want := []string{"/boot", "/mnt/data", "rpool (zfs pool)"}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("DiskList() = %#v, want %#v", got, want)
		}
	})

	t.Run("runner error propagates", func(t *testing.T) {
		setupZfsDiskTest(t)
		flags.IncludeMountpoints = "/boot"
		flags.ZfsPools = "rpool"
		wantErr := errors.New("zpool unavailable")
		zpoolListRunner = func(context.Context) (string, error) {
			return "", wantErr
		}

		got, err := DiskList()
		if !errors.Is(err, wantErr) {
			t.Fatalf("DiskList() error = %v, want %v", err, wantErr)
		}
		want := []string{"/boot"}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("DiskList() partial list = %#v, want %#v", got, want)
		}
	})
}
