// Package stats measures a stack's containers and the host they run on. The
// JSON of these types is the core API's StatsSnapshot (docs/plugins/core-api.md).
package stats

import (
	"context"
	"time"

	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/disk"
	"github.com/shirou/gopsutil/v4/mem"
)

// SampleEvent carries a Snapshot while anything watches stats.
const SampleEvent = "stats.sample"

type Snapshot struct {
	Time    time.Time `json:"time"`
	StackID string    `json:"stackId"`
	// Containers is empty when the stack is not running.
	Containers []Container `json:"containers"`
	Host       Host        `json:"host"`
}

type Container struct {
	Service   string `json:"service"`
	Container string `json:"container"`
	// CPUPercent is of one CPU, as docker stats reports it.
	CPUPercent       float64 `json:"cpuPercent"`
	MemoryBytes      uint64  `json:"memoryBytes"`
	MemoryLimitBytes uint64  `json:"memoryLimitBytes"`
	NetworkInBytes   uint64  `json:"networkInBytes"`
	NetworkOutBytes  uint64  `json:"networkOutBytes"`
	Restarts         int     `json:"restarts"`
}

type Host struct {
	// CPUPercent is of all CPUs.
	CPUPercent       float64 `json:"cpuPercent"`
	MemoryUsedBytes  uint64  `json:"memoryUsedBytes"`
	MemoryTotalBytes uint64  `json:"memoryTotalBytes"`
	DiskUsedBytes    uint64  `json:"diskUsedBytes"`
	DiskTotalBytes   uint64  `json:"diskTotalBytes"`
}

// cpuWindow is how long the host's CPU use is measured over.
const cpuWindow = 200 * time.Millisecond

// HostUsage measures the host's CPU and memory, and the disk holding path.
func HostUsage(ctx context.Context, path string) (Host, error) {
	cpuPercent, err := cpu.PercentWithContext(ctx, cpuWindow, false)
	if err != nil {
		return Host{}, err
	}
	memory, err := mem.VirtualMemoryWithContext(ctx)
	if err != nil {
		return Host{}, err
	}
	fs, err := disk.UsageWithContext(ctx, path)
	if err != nil {
		return Host{}, err
	}
	return Host{
		CPUPercent:       cpuPercent[0],
		MemoryUsedBytes:  memory.Used,
		MemoryTotalBytes: memory.Total,
		DiskUsedBytes:    fs.Used,
		DiskTotalBytes:   fs.Total,
	}, nil
}
