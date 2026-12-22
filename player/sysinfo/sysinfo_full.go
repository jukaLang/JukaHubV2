
package sysinfo

import (
	"time"

	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/disk"
	"github.com/shirou/gopsutil/v4/host"
	"github.com/shirou/gopsutil/v4/mem"
	gnet "github.com/shirou/gopsutil/v4/net"
	"github.com/shirou/gopsutil/v4/process"
)

// Process is gopsutil's process type in the normal build.
type Process = process.Process

// Processes lists all running processes.
func Processes() ([]*Process, error) { return process.Processes() }

// NewProcess opens one process by PID.
func NewProcess(pid int32) (*Process, error) { return process.NewProcess(pid) }

// VirtualMemory reads system memory.
func VirtualMemory() (*VirtualMemoryStat, error) {
	vm, err := mem.VirtualMemory()
	if err != nil || vm == nil {
		return nil, err
	}
	return &VirtualMemoryStat{Total: vm.Total, Available: vm.Available, Used: vm.Used, UsedPercent: vm.UsedPercent}, nil
}

// Uptime returns seconds since boot.
func Uptime() (uint64, error) { return host.Uptime() }

// HostInfo returns host facts.
func HostInfo() (*InfoStat, error) {
	hi, err := host.Info()
	if err != nil || hi == nil {
		return nil, err
	}
	return &InfoStat{
		Hostname: hi.Hostname, OS: hi.OS, Platform: hi.Platform,
		PlatformVersion: hi.PlatformVersion, KernelVersion: hi.KernelVersion,
		Uptime: hi.Uptime, BootTime: hi.BootTime, Procs: uint32(hi.Procs),
	}, nil
}

// CPUPercent reads CPU usage.
func CPUPercent(interval time.Duration, percpu bool) ([]float64, error) {
	return cpu.Percent(interval, percpu)
}

// CPUInfo returns CPU descriptions.
func CPUInfo() ([]CPUInfoStat, error) {
	ci, err := cpu.Info()
	if err != nil {
		return nil, err
	}
	out := make([]CPUInfoStat, 0, len(ci))
	for _, c := range ci {
		out = append(out, CPUInfoStat{ModelName: c.ModelName, Cores: c.Cores, Mhz: c.Mhz})
	}
	return out, nil
}

// DiskUsage reports one path's filesystem usage.
func DiskUsage(path string) (*DiskUsageStat, error) {
	u, err := disk.Usage(path)
	if err != nil || u == nil {
		return nil, err
	}
	return &DiskUsageStat{Total: u.Total, Free: u.Free, Used: u.Used, UsedPercent: u.UsedPercent}, nil
}

// DiskPartitions lists mounted filesystems.
func DiskPartitions(all bool) ([]DiskPartitionStat, error) {
	ps, err := disk.Partitions(all)
	if err != nil {
		return nil, err
	}
	out := make([]DiskPartitionStat, 0, len(ps))
	for _, p := range ps {
		out = append(out, DiskPartitionStat{Device: p.Device, Mountpoint: p.Mountpoint, Fstype: p.Fstype})
	}
	return out, nil
}

// IOCounters reads network counters.
func IOCounters(pernic bool) ([]IOCountersStat, error) {
	ns, err := gnet.IOCounters(pernic)
	if err != nil {
		return nil, err
	}
	out := make([]IOCountersStat, 0, len(ns))
	for _, n := range ns {
		out = append(out, IOCountersStat{Name: n.Name, BytesSent: n.BytesSent, BytesRecv: n.BytesRecv})
	}
	return out, nil
}
