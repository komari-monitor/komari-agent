package cmd

import (
	"errors"
	"fmt"
	"log"
	"os/exec"
	"text/tabwriter"

	monitoring "github.com/komari-monitor/komari-agent/monitoring/unit"
	"github.com/shirou/gopsutil/v4/disk"
	"github.com/spf13/cobra"
)

var ListDiskCmd = &cobra.Command{
	Use:   "list-disk",
	Short: "List all physical disks",
	Long:  `List all physical disks`,
	Run: func(cmd *cobra.Command, args []string) {
		dl, err := disk.Partitions(true)
		if err != nil {
			log.Println("Failed to get disk partitions:", err)
			return
		}
		log.Println("All Disk Partitions:")
		w := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 0, 2, ' ', 0)
		fmt.Fprintln(w, "Mountpoint\tFstype")
		for _, part := range dl {
			fmt.Fprintf(w, "%s\t%s\n", part.Mountpoint, part.Fstype)
		}
		_ = w.Flush()
		if pools, zfsErr := monitoring.ZfsPoolList(); zfsErr == nil {
			if len(pools) > 0 {
				log.Println("All ZFS Pools:")
				zw := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 0, 2, ' ', 0)
				fmt.Fprintln(zw, "Pool\tSize\tAlloc\tFree")
				for _, pool := range pools {
					fmt.Fprintf(zw, "%s\t%d\t%d\t%d\n", pool.Name, pool.Size, pool.Alloc, pool.Free)
				}
				_ = zw.Flush()
			}
		} else if !errors.Is(zfsErr, exec.ErrNotFound) {
			log.Println("Failed to list ZFS pools:", zfsErr)
		}
		diskList, err := monitoring.DiskList()
		if err != nil {
			log.Println("Failed to get disk list:", err)
			return
		}
		log.Println("Monitoring Mountpoints:", diskList)
	},
}

func init() {
	RootCmd.AddCommand(ListDiskCmd)
}
